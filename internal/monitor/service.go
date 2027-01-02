package monitor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/engine"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/notify"
)

const (
	TrafficSettingsKey         = "traffic_settings"
	OutboundStrategySettingKey = "native_outbound_strategy"
	trafficSampleInterval      = 60 * time.Second
)

type Snapshot struct {
	Timestamp time.Time           `json:"timestamp"`
	CPU       float64             `json:"cpuPercent"`
	Memory    Memory              `json:"memory"`
	Disk      Disk                `json:"disk"`
	Network   Network             `json:"network"`
	Uptime    uint64              `json:"uptimeSeconds"`
	Load      []float64           `json:"load"`
	Services  Services            `json:"services"`
	Nodes     NodeSummary         `json:"nodes"`
	Events    []model.SystemEvent `json:"events"`
}

type Memory struct {
	Total   uint64  `json:"totalBytes"`
	Used    uint64  `json:"usedBytes"`
	Percent float64 `json:"percent"`
}

type Disk struct {
	Total   uint64  `json:"totalBytes"`
	Used    uint64  `json:"usedBytes"`
	Percent float64 `json:"percent"`
}

type Network struct {
	Interface        string `json:"interface,omitempty"`
	UploadRate       uint64 `json:"uploadBytesPerSecond"`
	DownloadRate     uint64 `json:"downloadBytesPerSecond"`
	UploadTotal      uint64 `json:"uploadTotalBytes"`
	DownloadTotal    uint64 `json:"downloadTotalBytes"`
	CycleUsedBytes   uint64 `json:"cycleUsedBytes"`
	CycleRxBytes     uint64 `json:"cycleRxBytes"`
	CycleTxBytes     uint64 `json:"cycleTxBytes"`
	CycleQuotaBytes  uint64 `json:"cycleQuotaBytes"`
	BillingMode      string `json:"billingMode"`
	ResetDay         int    `json:"resetDay"`
	CycleStart       string `json:"cycleStart"`
	CalibrationBytes uint64 `json:"calibrationBytes"`
	AllTimeRxBytes   uint64 `json:"allTimeRxBytes"`
	AllTimeTxBytes   uint64 `json:"allTimeTxBytes"`
}

type Services struct {
	JUI              string `json:"jui"`
	SingBox          string `json:"singBox"`
	Version          string `json:"singBoxVersion"`
	ConfigVersion    int64  `json:"configVersion"`
	OutboundStrategy string `json:"outboundStrategy"`
}

type NodeSummary struct {
	Total   int `json:"total"`
	Enabled int `json:"enabled"`
	Faulted int `json:"faulted"`
}

type Info struct {
	OS             string `json:"os"`
	Kernel         string `json:"kernel"`
	Arch           string `json:"arch"`
	CPUModel       string `json:"cpuModel,omitempty"`
	CPUCores       int    `json:"cpuCores,omitempty"`
	Hostname       string `json:"hostname"`
	IPv4           string `json:"ipv4,omitempty"`
	IPv6           string `json:"ipv6,omitempty"`
	CountryCode    string `json:"countryCode,omitempty"`
	Virtualization string `json:"virtualization"`
	TunAvailable   bool   `json:"tunAvailable"`
	MockMode       bool   `json:"mockMode"`
}

type trafficSettingsDoc struct {
	ResetDay         int    `json:"resetDay"`
	BillingMode      string `json:"billingMode"`
	QuotaBytes       uint64 `json:"quotaBytes"`
	CalibrationBytes uint64 `json:"calibrationBytes"`
	CalibrationCycle string `json:"calibrationCycle,omitempty"`
}

type Service struct {
	store          *database.Store
	engine         engine.Engine
	mu             sync.Mutex
	lastAt         time.Time
	lastCPU        cpuTimes
	lastRX         uint64
	lastTX         uint64
	lastSavedAt    time.Time
	trafficLoaded  bool
	trafficState   database.TrafficState
	versionOnce    sync.Once
	version        string
	cachedAt       time.Time
	cached         Snapshot
	nowFunc        func() time.Time
	readNetFunc    func() (string, uint64, uint64, error)
	notifier       *notify.Service
	stopOnce       sync.Once
	startOnce      sync.Once
	stopCh         chan struct{}
	doneCh         chan struct{}
	samplerRunning bool
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

func NewService(store *database.Store, proxyEngine engine.Engine) *Service {
	return &Service{
		store:       store,
		engine:      proxyEngine,
		nowFunc:     time.Now,
		readNetFunc: readPrimaryNetwork,
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
}

func (s *Service) Start() {
	s.startOnce.Do(func() {
		s.mu.Lock()
		s.samplerRunning = true
		s.mu.Unlock()
		go func() {
			defer close(s.doneCh)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = s.SampleTraffic(ctx)
			cancel()

			ticker := time.NewTicker(trafficSampleInterval)
			defer ticker.Stop()
			for {
				select {
				case <-s.stopCh:
					flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.SampleTraffic(flushCtx)
					flushCancel()
					return
				case <-ticker.C:
					sampleCtx, sampleCancel := context.WithTimeout(context.Background(), 10*time.Second)
					_ = s.SampleTraffic(sampleCtx)
					sampleCancel()
				}
			}
		}()
	})
}

func (s *Service) Close() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		running := s.samplerRunning
		s.mu.Unlock()
		close(s.stopCh)
		if running {
			<-s.doneCh
		}
	})
}

// SetNotifier 注入可选的告警通知服务，用于本机月流量配额预警。
func (s *Service) SetNotifier(notifier *notify.Service) {
	s.mu.Lock()
	s.notifier = notifier
	s.mu.Unlock()
}

func (s *Service) SampleTraffic(ctx context.Context) error {
	s.mu.Lock()
	iface, rx, tx, err := s.readNetFunc()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	now := s.nowFunc()
	state, settingsDoc, err := s.syncTrafficLocked(ctx, now, iface, rx, tx, true)
	notifier := s.notifier
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if notifier != nil && settingsDoc.QuotaBytes > 0 {
		calibration := settingsDoc.CalibrationBytes
		if settingsDoc.CalibrationCycle != "" && settingsDoc.CalibrationCycle != state.CycleKey {
			calibration = 0
		}
		used := computeCycleUsed(state.CycleRX, state.CycleTX, calibration, settingsDoc.BillingMode)
		label, _ := s.store.Setting(ctx, "server_name")
		if strings.TrimSpace(label) == "" {
			label = "本机主控"
		}
		notifier.EvaluateTrafficQuota("local", strings.TrimSpace(label), state.CycleKey, used, settingsDoc.QuotaBytes)
	}
	return nil
}

func (s *Service) TrafficSettings(ctx context.Context) (model.TrafficSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFunc()
	doc, err := s.loadTrafficSettingsLocked(ctx)
	if err != nil {
		return model.TrafficSettings{}, err
	}
	cycleKey := billingCycleKey(now, doc.ResetDay)
	calibration := doc.CalibrationBytes
	if doc.CalibrationCycle != "" && doc.CalibrationCycle != cycleKey {
		calibration = 0
	}
	return model.TrafficSettings{
		ResetDay:         doc.ResetDay,
		BillingMode:      doc.BillingMode,
		QuotaBytes:       doc.QuotaBytes,
		CalibrationBytes: calibration,
	}, nil
}

func (s *Service) UpdateTrafficSettings(ctx context.Context, input model.TrafficSettings, calibratedUsed *uint64) (model.TrafficSettings, error) {
	if input.ResetDay < 1 || input.ResetDay > 28 {
		return model.TrafficSettings{}, errors.New("resetDay must be between 1 and 28")
	}
	if !model.ValidTrafficBillingMode(input.BillingMode) {
		return model.TrafficSettings{}, errors.New("billingMode must be bidirectional, upload_only, or max")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFunc()
	existing, err := s.loadTrafficSettingsLocked(ctx)
	if err != nil {
		return model.TrafficSettings{}, err
	}
	cycleKey := billingCycleKey(now, input.ResetDay)
	doc := trafficSettingsDoc{
		ResetDay:         input.ResetDay,
		BillingMode:      input.BillingMode,
		QuotaBytes:       input.QuotaBytes,
		CalibrationBytes: existing.CalibrationBytes,
		CalibrationCycle: existing.CalibrationCycle,
	}
	if doc.CalibrationCycle != "" && doc.CalibrationCycle != cycleKey {
		doc.CalibrationBytes = 0
		doc.CalibrationCycle = cycleKey
	}

	iface, rx, tx, netErr := s.readNetFunc()
	if netErr == nil {
		if _, _, err := s.syncTrafficLocked(ctx, now, iface, rx, tx, false); err != nil {
			return model.TrafficSettings{}, err
		}
	}

	if calibratedUsed != nil {
		doc.CalibrationBytes = *calibratedUsed
		doc.CalibrationCycle = cycleKey
		s.trafficState.CycleKey = cycleKey
		s.trafficState.CycleRX = 0
		s.trafficState.CycleTX = 0
		if netErr == nil {
			s.trafficState.Interface = iface
			s.trafficState.LastRX = rx
			s.trafficState.LastTX = tx
		}
		s.trafficState.UpdatedAt = now.UTC()
		s.trafficLoaded = true
		if err := s.store.SaveTrafficState(ctx, s.trafficState); err != nil {
			return model.TrafficSettings{}, err
		}
		s.lastSavedAt = now
	}

	encoded, err := json.Marshal(doc)
	if err != nil {
		return model.TrafficSettings{}, err
	}
	if err := s.store.SetSetting(ctx, TrafficSettingsKey, string(encoded)); err != nil {
		return model.TrafficSettings{}, err
	}
	s.cachedAt = time.Time{}

	return model.TrafficSettings{
		ResetDay:         doc.ResetDay,
		BillingMode:      doc.BillingMode,
		QuotaBytes:       doc.QuotaBytes,
		CalibrationBytes: doc.CalibrationBytes,
	}, nil
}

func (s *Service) InvalidateCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cachedAt = time.Time{}
}

func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFunc()
	if !s.cachedAt.IsZero() && now.Sub(s.cachedAt) < 1500*time.Millisecond {
		return s.cached, nil
	}
	cpu, err := readCPU()
	if err != nil {
		return Snapshot{}, err
	}
	iface, rx, tx, err := s.readNetFunc()
	if err != nil {
		return Snapshot{}, err
	}
	state, settingsDoc, err := s.syncTrafficLocked(ctx, now, iface, rx, tx, false)
	if err != nil {
		return Snapshot{}, err
	}
	memory, err := readMemory()
	if err != nil {
		return Snapshot{}, err
	}
	disk, err := readDisk("/")
	if err != nil {
		return Snapshot{}, err
	}
	uptime, load, err := readUptimeAndLoad()
	if err != nil {
		return Snapshot{}, err
	}
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	configVersion, err := s.store.LatestConfigVersion(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	events, err := s.store.RecentEvents(ctx, 10)
	if err != nil {
		return Snapshot{}, err
	}
	outboundStrategy := s.loadOutboundStrategyLocked(ctx)

	engineHealthy := s.engine.Healthy(ctx)
	s.versionOnce.Do(func() {
		s.version = s.engine.Version(ctx)
	})

	calibration := settingsDoc.CalibrationBytes
	if settingsDoc.CalibrationCycle != "" && settingsDoc.CalibrationCycle != state.CycleKey {
		calibration = 0
	}
	cycleUsed := computeCycleUsed(state.CycleRX, state.CycleTX, calibration, settingsDoc.BillingMode)

	result := Snapshot{
		Timestamp: now.UTC(),
		Memory:    memory,
		Disk:      disk,
		Uptime:    uptime,
		Load:      load,
		Network: Network{
			Interface:        iface,
			UploadTotal:      tx,
			DownloadTotal:    rx,
			CycleUsedBytes:   cycleUsed,
			CycleRxBytes:     state.CycleRX,
			CycleTxBytes:     state.CycleTX,
			CycleQuotaBytes:  settingsDoc.QuotaBytes,
			BillingMode:      settingsDoc.BillingMode,
			ResetDay:         settingsDoc.ResetDay,
			CycleStart:       state.CycleKey,
			CalibrationBytes: calibration,
			AllTimeRxBytes:   state.TotalRX,
			AllTimeTxBytes:   state.TotalTX,
		},
		Services: Services{
			JUI:              "active",
			SingBox:          "inactive",
			Version:          s.version,
			ConfigVersion:    configVersion,
			OutboundStrategy: outboundStrategy,
		},
		Nodes:  NodeSummary{Total: len(nodes)},
		Events: events,
	}
	if engineHealthy {
		result.Services.SingBox = "active"
	}
	var enabledListeners []engine.Listener
	type listenerRange struct{ start, end int }
	ranges := make([]listenerRange, len(nodes))
	for index, node := range nodes {
		ranges[index].start = len(enabledListeners)
		if node.Enabled {
			enabledListeners = append(enabledListeners, nodeListeners(node)...)
		}
		ranges[index].end = len(enabledListeners)
	}
	var statuses []bool
	if engineHealthy && len(enabledListeners) > 0 {
		if bulk, ok := s.engine.(engine.BulkListenerChecker); ok {
			statuses, err = bulk.ListenerStatuses(ctx, enabledListeners)
			if err != nil {
				statuses = nil
			}
		}
	}
	for index, node := range nodes {
		if node.Enabled {
			result.Nodes.Enabled++
		}
		listenersHealthy := engineHealthy
		if node.Enabled && listenersHealthy {
			if _, ok := s.engine.(engine.BulkListenerChecker); ok {
				listenersHealthy = statuses != nil && allHealthy(statuses[ranges[index].start:ranges[index].end])
			} else {
				listenersHealthy = s.engine.ListenersHealthy(ctx, nodeListeners(node)) == nil
			}
		}
		if node.Enabled && !listenersHealthy {
			result.Nodes.Faulted++
		}
	}
	if !s.lastAt.IsZero() {
		result.CPU, result.Network.UploadRate, result.Network.DownloadRate =
			calculateRates(cpu, s.lastCPU, tx, s.lastTX, rx, s.lastRX, now.Sub(s.lastAt).Seconds())
	}
	s.lastAt, s.lastCPU, s.lastRX, s.lastTX = now, cpu, rx, tx
	s.cachedAt, s.cached = now, result
	return result, nil
}

func (s *Service) loadOutboundStrategyLocked(ctx context.Context) string {
	raw, err := s.store.Setting(ctx, OutboundStrategySettingKey)
	if err == nil && model.ValidOutboundStrategy(raw) {
		return raw
	}
	return model.OutboundStrategyPreferIPv4
}

func (s *Service) loadTrafficSettingsLocked(ctx context.Context) (trafficSettingsDoc, error) {
	doc := trafficSettingsDoc{
		ResetDay:    1,
		BillingMode: model.TrafficBillingBidirectional,
	}
	raw, err := s.store.Setting(ctx, TrafficSettingsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return doc, nil
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return trafficSettingsDoc{ResetDay: 1, BillingMode: model.TrafficBillingBidirectional}, nil
	}
	if doc.ResetDay < 1 || doc.ResetDay > 28 {
		doc.ResetDay = 1
	}
	if !model.ValidTrafficBillingMode(doc.BillingMode) {
		doc.BillingMode = model.TrafficBillingBidirectional
	}
	return doc, nil
}

func (s *Service) syncTrafficLocked(
	ctx context.Context,
	now time.Time,
	iface string,
	rx, tx uint64,
	forceSave bool,
) (database.TrafficState, trafficSettingsDoc, error) {
	settingsDoc, err := s.loadTrafficSettingsLocked(ctx)
	if err != nil {
		return database.TrafficState{}, trafficSettingsDoc{}, err
	}
	cycleKey := billingCycleKey(now, settingsDoc.ResetDay)

	if !s.trafficLoaded {
		stored, exists, err := s.store.TrafficState(ctx)
		if err != nil {
			return database.TrafficState{}, trafficSettingsDoc{}, err
		}
		if exists {
			s.trafficState = stored
		} else {
			// First sample on a fresh or newly upgraded DB: seed with the
			// current boot's counters so the cycle starts from observed usage.
			s.trafficState = database.TrafficState{
				Interface: iface,
				LastRX:    rx,
				LastTX:    tx,
				CycleKey:  cycleKey,
				CycleRX:   rx,
				CycleTX:   tx,
				TotalRX:   rx,
				TotalTX:   tx,
				UpdatedAt: now.UTC(),
			}
			forceSave = true
		}
		s.trafficLoaded = true
	}

	var deltaRX, deltaTX uint64
	if s.trafficState.Interface == "" || s.trafficState.Interface == iface {
		if rx >= s.trafficState.LastRX {
			deltaRX = rx - s.trafficState.LastRX
		} else {
			// Kernel counter reset (VPS reboot): add the full post-boot counter.
			deltaRX = rx
		}
		if tx >= s.trafficState.LastTX {
			deltaTX = tx - s.trafficState.LastTX
		} else {
			deltaTX = tx
		}
	}

	if s.trafficState.CycleKey != cycleKey {
		s.trafficState.CycleKey = cycleKey
		s.trafficState.CycleRX = 0
		s.trafficState.CycleTX = 0
		forceSave = true
	}

	s.trafficState.Interface = iface
	s.trafficState.LastRX = rx
	s.trafficState.LastTX = tx
	s.trafficState.CycleRX += deltaRX
	s.trafficState.CycleTX += deltaTX
	s.trafficState.TotalRX += deltaRX
	s.trafficState.TotalTX += deltaTX
	s.trafficState.UpdatedAt = now.UTC()

	if forceSave || s.lastSavedAt.IsZero() || now.Sub(s.lastSavedAt) >= trafficSampleInterval {
		if err := s.store.SaveTrafficState(ctx, s.trafficState); err != nil {
			return database.TrafficState{}, trafficSettingsDoc{}, err
		}
		s.lastSavedAt = now
	}
	return s.trafficState, settingsDoc, nil
}

func billingCycleKey(now time.Time, resetDay int) string {
	if resetDay < 1 || resetDay > 28 {
		resetDay = 1
	}
	utc := now.UTC()
	year, month, day := utc.Date()
	if day < resetDay {
		month--
		if month < time.January {
			month = time.December
			year--
		}
	}
	return time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func computeCycleUsed(rx, tx, calibration uint64, mode string) uint64 {
	var raw uint64
	switch mode {
	case model.TrafficBillingUploadOnly:
		raw = tx
	case model.TrafficBillingMax:
		if rx > tx {
			raw = rx
		} else {
			raw = tx
		}
	default:
		raw = rx + tx
	}
	return raw + calibration
}

func allHealthy(statuses []bool) bool {
	for _, healthy := range statuses {
		if !healthy {
			return false
		}
	}
	return true
}

func nodeListeners(node model.Node) []engine.Listener {
	networks := []string{"tcp"}
	switch node.Protocol {
	case model.ProtocolHysteria2, model.ProtocolTUIC:
		networks = []string{"udp"}
	}
	listeners := make([]engine.Listener, 0, len(networks))
	for _, network := range networks {
		listeners = append(listeners, engine.Listener{
			Network: network, Host: node.Listen, Port: node.Port,
		})
	}
	return listeners
}

func SystemInfo() Info {
	hostname, _ := os.Hostname()
	ipv4, ipv6 := interfaceAddresses()
	kernel := "unknown"
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(data))
	}
	osName := runtime.GOOS
	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				osName = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
			}
		}
	}
	cpuModel, cpuCores := readCPUInfo()
	return Info{
		OS: osName, Kernel: kernel, Arch: runtime.GOARCH,
		CPUModel: cpuModel, CPUCores: cpuCores, Hostname: hostname,
		IPv4: ipv4, IPv6: ipv6, CountryCode: countryCode(),
		Virtualization: virtualization(kernel), TunAvailable: tunAvailable(),
	}
}

func interfaceAddresses() (string, string) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", ""
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, address := range addrs {
		ip, _, err := net.ParseCIDR(address.String())
		if err == nil {
			ips = append(ips, ip)
		}
	}
	return selectAddresses(ips)
}

func selectAddresses(ips []net.IP) (string, string) {
	var ipv4, ipv6 net.IP
	for _, ip := range ips {
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			if ipv4 == nil || ipv4.IsPrivate() && !v4.IsPrivate() {
				ipv4 = append(net.IP(nil), v4...)
			}
			continue
		}
		if ipv6 == nil || ipv6.IsPrivate() && !ip.IsPrivate() {
			ipv6 = append(net.IP(nil), ip...)
		}
	}
	var ipv4Text, ipv6Text string
	if ipv4 != nil {
		ipv4Text = ipv4.String()
	}
	if ipv6 != nil {
		ipv6Text = ipv6.String()
	}
	return ipv4Text, ipv6Text
}

func countryCode() string {
	code := strings.ToUpper(strings.TrimSpace(os.Getenv("JUI_COUNTRY_CODE")))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return code
}

func tunAvailable() bool {
	info, err := os.Stat("/dev/net/tun")
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func readCPUInfo() (string, int) {
	cores := runtime.NumCPU()
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "", cores
	}
	var modelName string
	var counted int
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "processor":
			counted++
		case "model name", "Model Name", "Hardware":
			if modelName == "" && value != "" {
				modelName = strings.Join(strings.Fields(value), " ")
			}
		}
	}
	if counted > 0 {
		cores = counted
	}
	return modelName, cores
}

func virtualization(kernel string) string {
	if strings.Contains(strings.ToLower(kernel), "microsoft") {
		return "wsl"
	}
	data, _ := os.ReadFile("/proc/1/cgroup")
	value := strings.ToLower(string(data))
	switch {
	case strings.Contains(value, "docker"):
		return "docker"
	case strings.Contains(value, "kubepods"):
		return "kubernetes"
	case strings.Contains(value, "lxc"):
		return "lxc"
	}
	vendorData, _ := os.ReadFile("/sys/class/dmi/id/sys_vendor")
	productData, _ := os.ReadFile("/sys/class/dmi/id/product_name")
	dmi := strings.ToLower(strings.TrimSpace(string(vendorData) + " " + string(productData)))
	switch {
	case strings.Contains(dmi, "amazon ec2"), strings.Contains(dmi, "aws"):
		return "aws-ec2"
	case strings.Contains(dmi, "google"):
		return "gce"
	case strings.Contains(dmi, "vmware"):
		return "vmware"
	case strings.Contains(dmi, "virtualbox"):
		return "virtualbox"
	case strings.Contains(dmi, "microsoft"):
		return "hyper-v"
	case strings.Contains(dmi, "xen"):
		return "xen"
	case strings.Contains(dmi, "kvm"):
		return "kvm"
	case strings.Contains(dmi, "qemu"):
		return "qemu"
	default:
		return "unknown"
	}
}

func readCPU() (cpuTimes, error) {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}, err
	}
	defer file.Close()
	var line string
	if scanner := bufio.NewScanner(file); scanner.Scan() {
		line = scanner.Text()
	}
	return parseCPU(line)
}

func parseCPU(line string) (cpuTimes, error) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}, fmt.Errorf("unexpected /proc/stat")
	}
	var values []uint64
	for _, field := range fields[1:] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuTimes{}, err
		}
		values = append(values, value)
	}
	var total uint64
	for _, value := range values {
		total += value
	}
	return cpuTimes{total: total, idle: values[3] + valueAt(values, 4)}, nil
}

func readMemory() (Memory, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return Memory{}, err
	}
	return parseMemory(string(data))
}

func parseMemory(data string) (Memory, error) {
	values := map[string]uint64{}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			value, _ := strconv.ParseUint(fields[1], 10, 64)
			values[strings.TrimSuffix(fields[0], ":")] = value * 1024
		}
	}
	total, available := values["MemTotal"], values["MemAvailable"]
	if total == 0 || available > total {
		return Memory{}, errors.New("unexpected /proc/meminfo")
	}
	used := total - available
	return Memory{Total: total, Used: used, Percent: percent(used, total)}, nil
}

func readDisk(path string) (Disk, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return Disk{}, err
	}
	total := stat.Blocks * uint64(stat.Bsize)
	available := stat.Bavail * uint64(stat.Bsize)
	used := total - available
	return Disk{Total: total, Used: used, Percent: percent(used, total)}, nil
}

func readPrimaryNetwork() (string, uint64, uint64, error) {
	routeData, _ := os.ReadFile("/proc/net/route")
	preferred := parseDefaultRouteInterface(string(routeData))
	devData, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return "", 0, 0, err
	}
	return parseNetworkForInterface(string(devData), preferred)
}

func parseDefaultRouteInterface(routeData string) string {
	bestIface := ""
	bestMetric := int64(1<<62 - 1)
	for index, line := range strings.Split(routeData, "\n") {
		if index == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		iface := fields[0]
		if isVirtualInterface(iface) || fields[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 64)
		if err != nil || flags&0x1 == 0 {
			continue
		}
		metric, err := strconv.ParseInt(fields[6], 10, 64)
		if err != nil {
			metric = 0
		}
		if bestIface == "" || metric < bestMetric {
			bestIface = iface
			bestMetric = metric
		}
	}
	return bestIface
}

func isVirtualInterface(name string) bool {
	if name == "" || name == "lo" {
		return true
	}
	for _, prefix := range []string{
		"tun", "tap", "wg", "docker", "br-", "veth", "virbr", "tailscale", "utun", "cni", "flannel", "cali", "kube",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func parseNetwork(data string) (uint64, uint64, error) {
	_, rx, tx, err := parseNetworkForInterface(data, "")
	return rx, tx, err
}

func parseNetworkForInterface(data, preferred string) (string, uint64, uint64, error) {
	type counters struct {
		rx uint64
		tx uint64
	}
	byIface := make(map[string]counters)
	var order []string
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(strings.ReplaceAll(line, ":", " "))
		if len(fields) < 17 || isVirtualInterface(fields[0]) {
			continue
		}
		received, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return "", 0, 0, fmt.Errorf("parse receive bytes for %s: %w", fields[0], err)
		}
		transmitted, err := strconv.ParseUint(fields[9], 10, 64)
		if err != nil {
			return "", 0, 0, fmt.Errorf("parse transmit bytes for %s: %w", fields[0], err)
		}
		byIface[fields[0]] = counters{rx: received, tx: transmitted}
		order = append(order, fields[0])
	}
	if preferred != "" {
		if c, ok := byIface[preferred]; ok {
			return preferred, c.rx, c.tx, nil
		}
	}
	var rx, tx uint64
	for _, name := range order {
		rx += byIface[name].rx
		tx += byIface[name].tx
	}
	label := ""
	if len(order) == 1 {
		label = order[0]
	} else if len(order) > 1 {
		label = strings.Join(order, "+")
	}
	return label, rx, tx, nil
}

func calculateRates(currentCPU, previousCPU cpuTimes, tx, previousTX, rx, previousRX uint64, seconds float64) (float64, uint64, uint64) {
	var cpuPercent float64
	if currentCPU.total >= previousCPU.total && currentCPU.idle >= previousCPU.idle {
		totalDelta := currentCPU.total - previousCPU.total
		idleDelta := currentCPU.idle - previousCPU.idle
		if totalDelta > 0 && idleDelta <= totalDelta {
			cpuPercent = float64(totalDelta-idleDelta) / float64(totalDelta) * 100
		}
	}
	var upload, download uint64
	if seconds > 0 {
		if tx >= previousTX {
			upload = uint64(float64(tx-previousTX) / seconds)
		}
		if rx >= previousRX {
			download = uint64(float64(rx-previousRX) / seconds)
		}
	}
	return cpuPercent, upload, download
}

func readUptimeAndLoad() (uint64, []float64, error) {
	uptimeData, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, nil, err
	}
	var uptime float64
	if _, err := fmt.Sscanf(string(uptimeData), "%f", &uptime); err != nil {
		return 0, nil, err
	}
	loadData, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, nil, err
	}
	var one, five, fifteen float64
	if _, err := fmt.Sscanf(string(loadData), "%f %f %f", &one, &five, &fifteen); err != nil {
		return 0, nil, err
	}
	return uint64(uptime), []float64{one, five, fifteen}, nil
}

func valueAt(values []uint64, index int) uint64 {
	if index < len(values) {
		return values[index]
	}
	return 0
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}

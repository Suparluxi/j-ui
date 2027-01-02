// Package fleet 实现 J-UI 多机总控台：Agent 上报认证、内存快照、低写盘月流量
// 累计与业务心跳探针调度。
package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/monitor"
	"github.com/Suparluxi/j-ui/internal/notify"
	"github.com/Suparluxi/j-ui/internal/secure"
)

const (
	// OnlineTimeout 超过该时长未上报视为离线。
	OnlineTimeout = 45 * time.Second
	// FlushInterval 流量增量写回 SQLite 的周期，避免高频写盘。
	FlushInterval = 60 * time.Second
	// ProbeScanInterval 探针扫描周期。
	ProbeScanInterval = 10 * time.Second
	// MaxProbeConcurrency 探针最大并发数，避免 512M 主控突发内存。
	MaxProbeConcurrency = 4
	// DefaultIntervalSec 下发给 Agent 的默认上报间隔。
	DefaultIntervalSec = 15
	MinIntervalSec     = 5
	MaxIntervalSec     = 120
	MaxWatchUnits      = 20
	LocalServerMetaKey = "local_server_meta"
)

var (
	ErrUnauthorized = errors.New("invalid agent token")
	ErrValidation   = errors.New("validation failed")
	unitNamePattern = regexp.MustCompile(`^[a-zA-Z0-9@_.-]{1,128}$`)
)

func validationError(message string) error {
	return fmt.Errorf("%w: %s", ErrValidation, message)
}

type ServerInput struct {
	Name                string
	Role                string
	CountryCode         string
	Host                string
	Provider            string
	ProviderURL         string
	BillingMode         string
	ResetDay            int
	QuotaBytes          uint64
	ExpiresAt           string
	Notes               string
	CalibratedUsedBytes *uint64
}

type LocalMetaInput struct {
	Provider    string
	ProviderURL string
	ExpiresAt   string
	Notes       string
}

type MonitorInput struct {
	ServerID       int64
	Name           string
	Kind           string
	Target         string
	ExpectedStatus int
	IntervalSec    int
	TimeoutSec     int
	Enabled        bool
}

type trafficState struct {
	iface      string
	lastRX     uint64
	lastTX     uint64
	cycleKey   string
	cycleRX    uint64
	cycleTX    uint64
	totalRX    uint64
	totalTX    uint64
	lastSeenAt int64
}

type Service struct {
	store     *database.Store
	mockMode  bool
	nowFunc   func() time.Time
	mu        sync.Mutex
	runtime   map[int64]model.RemoteRuntime
	states    map[int64]*trafficState
	dirty     map[int64]bool
	stopCh    chan struct{}
	doneCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	probeSem  chan struct{}
	probeFn   func(ctx context.Context, monitor model.ServiceMonitor) ProbeResult
	systemctl func(ctx context.Context, unit string) (string, error)
	// httpTransport 允许测试注入信任自签证书的 Transport；生产保持 nil 使用默认校验。
	httpTransport http.RoundTripper
	notifier      *notify.Service
	startedAt     time.Time
	flushEvery    time.Duration
	scanEvery     time.Duration
	started       bool
}

func NewService(store *database.Store, mockMode bool) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now
	service := &Service{
		store:      store,
		mockMode:   mockMode,
		nowFunc:    now,
		runtime:    make(map[int64]model.RemoteRuntime),
		states:     make(map[int64]*trafficState),
		dirty:      make(map[int64]bool),
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
		ctx:        ctx,
		cancel:     cancel,
		probeSem:   make(chan struct{}, MaxProbeConcurrency),
		systemctl:  defaultSystemctl,
		startedAt:  now(),
		flushEvery: FlushInterval,
		scanEvery:  ProbeScanInterval,
	}
	service.probeFn = service.probe
	return service
}

// SetNotifier 注入可选的告警通知服务。
func (s *Service) SetNotifier(notifier *notify.Service) {
	s.mu.Lock()
	s.notifier = notifier
	s.mu.Unlock()
}

// Start 启动周期刷盘与探针调度；多次调用安全。
func (s *Service) Start() {
	s.startOnce.Do(func() {
		s.mu.Lock()
		s.started = true
		s.startedAt = s.nowFunc()
		s.mu.Unlock()
		go func() {
			defer close(s.doneCh)
			flushTicker := time.NewTicker(s.flushEvery)
			probeTicker := time.NewTicker(s.scanEvery)
			defer flushTicker.Stop()
			defer probeTicker.Stop()
			// 启动后立即扫描一次，让恢复后的监控尽快刷新状态。
			s.scanProbes()
			for {
				select {
				case <-s.stopCh:
					s.cancel()
					s.wg.Wait()
					flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.flush(flushCtx)
					cancel()
					return
				case <-flushTicker.C:
					flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.flush(flushCtx)
					cancel()
				case <-probeTicker.C:
					s.scanProbes()
					s.checkServerHealth()
				}
			}
		}()
	})
}

// Close 停止后台任务并强制把内存中的流量状态落盘一次。
func (s *Service) Close() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		started := s.started
		s.mu.Unlock()
		close(s.stopCh)
		if !started {
			s.cancel()
			flushCtx, flushCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = s.flush(flushCtx)
			flushCancel()
			return
		}
		select {
		case <-s.doneCh:
		case <-time.After(8 * time.Second):
			// 兜底：后台探针未及时退出时仍保证落盘。
			flushCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = s.flush(flushCtx)
			cancel()
		}
	})
}

// HandleReport 校验 Agent Token、更新内存快照与流量增量，并返回 watchUnits。
func (s *Service) HandleReport(ctx context.Context, token string, report model.AgentReport) (int, []string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, nil, ErrUnauthorized
	}
	server, err := s.store.RemoteServerByTokenHash(ctx, secure.HashToken(token))
	if err != nil {
		if database.IsNotFound(err) {
			return 0, nil, ErrUnauthorized
		}
		return 0, nil, err
	}
	now := s.nowFunc()
	s.mu.Lock()
	state := s.stateLocked(server)
	ApplyTrafficDelta(state, server.ResetDay, now, report.Network.Interface, report.Network.RXBytes, report.Network.TXBytes)
	state.lastSeenAt = now.Unix()
	s.dirty[server.ID] = true
	s.runtime[server.ID] = model.RemoteRuntime{
		Hostname:       report.Hostname,
		OS:             report.OS,
		Arch:           report.Arch,
		Kernel:         report.Kernel,
		CPUModel:       strings.TrimSpace(report.CPUModel),
		CPUCores:       report.CPUCores,
		Virtualization: strings.TrimSpace(report.Virtualization),
		IPv4:           strings.TrimSpace(report.IPv4),
		IPv6:           strings.TrimSpace(report.IPv6),
		AgentVersion:   report.AgentVersion,
		UptimeSeconds:  report.UptimeSeconds,
		CPUPercent:     report.CPUPercent,
		Load:           report.Load,
		Memory:         report.Memory,
		Disk:           report.Disk,
		Interface:      report.Network.Interface,
		RXRate:         report.Network.RXBytesPerSecond,
		TXRate:         report.Network.TXBytesPerSecond,
		SystemdUnits:   report.SystemdUnits,
		ReportedAt:     now.Unix(),
	}
	effective := server
	effective.CycleKey = state.cycleKey
	effective.CycleRX = state.cycleRX
	effective.CycleTX = state.cycleTX
	notifier := s.notifier
	s.mu.Unlock()

	if notifier != nil {
		notifier.Notify(notify.Alert{
			Key:      fmt.Sprintf("server:%d", server.ID),
			Category: notify.CategoryServerOffline,
			Level:    notify.LevelRecovery,
			Title:    "服务器已恢复在线",
			Target:   server.Name,
			Message:  fmt.Sprintf("主机 %s 已重新上报心跳", report.Hostname),
		})
		if server.QuotaBytes > 0 {
			_, _, _, used := effectiveCycle(effective, now)
			notifier.EvaluateTrafficQuota(
				fmt.Sprintf("server:%d", server.ID),
				server.Name,
				BillingCycleKey(now, server.ResetDay),
				used,
				server.QuotaBytes,
			)
		}
	}

	units, err := s.watchUnits(ctx, server.ID)
	if err != nil {
		return 0, nil, err
	}
	return DefaultIntervalSec, units, nil
}

// stateLocked 返回内存流量状态，首次访问时从持久化记录初始化。调用方需持有 s.mu。
func (s *Service) stateLocked(server model.RemoteServer) *trafficState {
	if state, ok := s.states[server.ID]; ok {
		return state
	}
	state := &trafficState{
		iface:      server.Iface,
		lastRX:     server.LastRX,
		lastTX:     server.LastTX,
		cycleKey:   server.CycleKey,
		cycleRX:    server.CycleRX,
		cycleTX:    server.CycleTX,
		totalRX:    server.TotalRX,
		totalTX:    server.TotalTX,
		lastSeenAt: server.LastSeenAt,
	}
	s.states[server.ID] = state
	return state
}

// ApplyTrafficDelta 复用主控的跨重启增量算法：cur >= prev 累加差值，cur < prev
// 视为内核计数器重置（重启）后累加完整 cur；账期按 reset_day 翻月清零当月计数。
func ApplyTrafficDelta(state *trafficState, resetDay int, now time.Time, iface string, rx, tx uint64) {
	cycleKey := BillingCycleKey(now, resetDay)
	var deltaRX, deltaTX uint64
	if state.iface == "" || state.iface == iface {
		if rx >= state.lastRX {
			deltaRX = rx - state.lastRX
		} else {
			deltaRX = rx
		}
		if tx >= state.lastTX {
			deltaTX = tx - state.lastTX
		} else {
			deltaTX = tx
		}
	}
	if state.cycleKey != cycleKey {
		state.cycleKey = cycleKey
		state.cycleRX = 0
		state.cycleTX = 0
	}
	state.iface = iface
	state.lastRX = rx
	state.lastTX = tx
	state.cycleRX += deltaRX
	state.cycleTX += deltaTX
	state.totalRX += deltaRX
	state.totalTX += deltaTX
}

// BillingCycleKey 返回当前账单周期的起始日期（UTC YYYY-MM-DD）。
func BillingCycleKey(now time.Time, resetDay int) string {
	return cycleStart(now, resetDay).Format("2006-01-02")
}

// NextResetTime 返回下一个账单重置日 00:00:00 UTC。
func NextResetTime(now time.Time, resetDay int) time.Time {
	return cycleStart(now, resetDay).AddDate(0, 1, 0)
}

func cycleStart(now time.Time, resetDay int) time.Time {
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
	return time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC)
}

// ComputeCycleUsed 按计费方式计算当月已用流量并叠加一次性校准值。
func ComputeCycleUsed(rx, tx, calibration uint64, mode string) uint64 {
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

func effectiveCycle(server model.RemoteServer, now time.Time) (cycleRX, cycleTX, calibration, used uint64) {
	cycleKey := BillingCycleKey(now, server.ResetDay)
	cycleRX, cycleTX = server.CycleRX, server.CycleTX
	if server.CycleKey != cycleKey {
		cycleRX, cycleTX = 0, 0
	}
	calibration = server.CalibrationBytes
	if server.CalibrationCycle != "" && server.CalibrationCycle != cycleKey {
		calibration = 0
	}
	used = ComputeCycleUsed(cycleRX, cycleTX, calibration, server.BillingMode)
	return
}

func (s *Service) flush(ctx context.Context) error {
	s.mu.Lock()
	batch := make([]model.RemoteServer, 0, len(s.dirty))
	for id := range s.dirty {
		state := s.states[id]
		if state == nil {
			continue
		}
		batch = append(batch, model.RemoteServer{
			ID:         id,
			Iface:      state.iface,
			LastRX:     state.lastRX,
			LastTX:     state.lastTX,
			CycleKey:   state.cycleKey,
			CycleRX:    state.cycleRX,
			CycleTX:    state.cycleTX,
			TotalRX:    state.totalRX,
			TotalTX:    state.totalTX,
			LastSeenAt: state.lastSeenAt,
		})
	}
	s.dirty = make(map[int64]bool)
	s.mu.Unlock()
	var firstErr error
	for _, server := range batch {
		if err := s.store.SaveRemoteServerTrafficState(ctx, server); err != nil {
			s.mu.Lock()
			s.dirty[server.ID] = true
			s.mu.Unlock()
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Service) watchUnits(ctx context.Context, serverID int64) ([]string, error) {
	monitors, err := s.store.ListServiceMonitors(ctx)
	if err != nil {
		return nil, err
	}
	units := make([]string, 0)
	seen := make(map[string]bool)
	for _, item := range monitors {
		if item.ServerID != serverID || item.Kind != model.MonitorKindSystemd || !item.Enabled {
			continue
		}
		if !ValidUnitName(item.Target) || seen[item.Target] {
			continue
		}
		seen[item.Target] = true
		units = append(units, item.Target)
		if len(units) >= MaxWatchUnits {
			break
		}
	}
	return units, nil
}

func ValidUnitName(value string) bool {
	return unitNamePattern.MatchString(value)
}

func validateProviderFields(provider, providerURL string) (string, string, error) {
	provider = strings.TrimSpace(provider)
	if len([]rune(provider)) > 64 || hasControl(provider) {
		return "", "", validationError("服务商名称不能超过 64 个字符")
	}
	providerURL = strings.TrimSpace(providerURL)
	if providerURL != "" {
		if len(providerURL) > 512 || hasControl(providerURL) {
			return "", "", validationError("服务商官网链接长度不能超过 512 个字符")
		}
		parsed, err := url.Parse(providerURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
			return "", "", validationError("服务商官网链接必须以 http:// 或 https:// 开头")
		}
	}
	return provider, providerURL, nil
}

func validateServerInput(input ServerInput, existing *model.RemoteServer) (ServerInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return input, validationError("服务器名称不能为空")
	}
	if len([]rune(input.Name)) > 64 {
		return input, validationError("服务器名称不能超过 64 个字符")
	}
	if hasControl(input.Name) {
		return input, validationError("服务器名称不能包含控制字符")
	}
	input.Role = strings.TrimSpace(input.Role)
	if len([]rune(input.Role)) > 32 || hasControl(input.Role) {
		return input, validationError("角色标签格式无效")
	}
	input.CountryCode = strings.ToUpper(strings.TrimSpace(input.CountryCode))
	if input.CountryCode != "" && (len(input.CountryCode) != 2 ||
		input.CountryCode[0] < 'A' || input.CountryCode[0] > 'Z' ||
		input.CountryCode[1] < 'A' || input.CountryCode[1] > 'Z') {
		return input, validationError("国家代码必须为两位 ISO 字母，例如 AU")
	}
	input.Host = strings.TrimSpace(input.Host)
	if len(input.Host) > 253 || strings.ContainsAny(input.Host, " \t\r\n/") || hasControl(input.Host) {
		return input, validationError("主机地址格式无效")
	}
	var err error
	input.Provider, input.ProviderURL, err = validateProviderFields(input.Provider, input.ProviderURL)
	if err != nil {
		return input, err
	}
	input.Notes = strings.TrimSpace(input.Notes)
	if len([]rune(input.Notes)) > 500 || hasControl(input.Notes) {
		return input, validationError("备注不能超过 500 个字符")
	}
	if input.BillingMode == "" {
		if existing != nil && existing.BillingMode != "" {
			input.BillingMode = existing.BillingMode
		} else {
			input.BillingMode = model.TrafficBillingBidirectional
		}
	}
	if !model.ValidTrafficBillingMode(input.BillingMode) {
		return input, validationError("billingMode 必须是 bidirectional、upload_only 或 max")
	}
	if input.ResetDay == 0 {
		input.ResetDay = 1
		if existing != nil {
			input.ResetDay = existing.ResetDay
		}
	}
	if input.ResetDay < 1 || input.ResetDay > 28 {
		return input, validationError("重置日必须在 1 到 28 之间")
	}
	input.ExpiresAt = strings.TrimSpace(input.ExpiresAt)
	if input.ExpiresAt != "" {
		if _, err := time.Parse("2006-01-02", input.ExpiresAt); err != nil {
			return input, validationError("到期日格式必须为 YYYY-MM-DD")
		}
	}
	return input, nil
}

// CreateServer 创建受控服务器并返回一次性明文 Agent Token。
func (s *Service) CreateServer(ctx context.Context, input ServerInput) (model.RemoteServer, string, error) {
	input, err := validateServerInput(input, nil)
	if err != nil {
		return model.RemoteServer{}, "", err
	}
	token, err := secure.RandomToken(32)
	if err != nil {
		return model.RemoteServer{}, "", err
	}
	created, err := s.store.CreateRemoteServer(ctx, model.RemoteServer{
		Name:        input.Name,
		Role:        input.Role,
		CountryCode: input.CountryCode,
		Host:        input.Host,
		Provider:    input.Provider,
		ProviderURL: input.ProviderURL,
		TokenHash:   secure.HashToken(token),
		BillingMode: input.BillingMode,
		ResetDay:    input.ResetDay,
		QuotaBytes:  input.QuotaBytes,
		ExpiresAt:   input.ExpiresAt,
		Notes:       input.Notes,
	})
	if err != nil {
		return model.RemoteServer{}, "", err
	}
	return created, token, nil
}

// UpdateServer 更新元信息/配额/重置日/到期日，并支持一次性流量校准。
func (s *Service) UpdateServer(ctx context.Context, id int64, input ServerInput) (model.RemoteServer, error) {
	existing, err := s.store.RemoteServer(ctx, id)
	if err != nil {
		return model.RemoteServer{}, err
	}
	input, err = validateServerInput(input, &existing)
	if err != nil {
		return model.RemoteServer{}, err
	}
	updated := existing
	updated.Name = input.Name
	updated.Role = input.Role
	updated.CountryCode = input.CountryCode
	updated.Host = input.Host
	updated.Provider = input.Provider
	updated.ProviderURL = input.ProviderURL
	updated.BillingMode = input.BillingMode
	updated.ResetDay = input.ResetDay
	updated.QuotaBytes = input.QuotaBytes
	updated.ExpiresAt = input.ExpiresAt
	updated.Notes = input.Notes

	now := s.nowFunc()
	if input.CalibratedUsedBytes != nil {
		cycleKey := BillingCycleKey(now, updated.ResetDay)
		updated.CalibrationBytes = *input.CalibratedUsedBytes
		updated.CalibrationCycle = cycleKey
		s.mu.Lock()
		state := s.stateLocked(existing)
		state.cycleKey = cycleKey
		state.cycleRX = 0
		state.cycleTX = 0
		s.dirty[id] = true
		s.mu.Unlock()
	}
	return s.store.UpdateRemoteServerMeta(ctx, updated)
}

// DeleteServer 删除受控服务器及其业务监控并清理内存状态。
func (s *Service) DeleteServer(ctx context.Context, id int64) error {
	monitors, _ := s.store.ListServiceMonitors(ctx)
	if err := s.store.DeleteRemoteServer(ctx, id); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.runtime, id)
	delete(s.states, id)
	delete(s.dirty, id)
	notifier := s.notifier
	s.mu.Unlock()
	if notifier != nil {
		notifier.ClearKey(fmt.Sprintf("server:%d", id))
		for _, item := range monitors {
			if item.ServerID == id {
				notifier.ClearKey(fmt.Sprintf("monitor:%d", item.ID))
				notifier.ClearKey(fmt.Sprintf("cert:%d", item.ID))
			}
		}
	}
	return nil
}

// RotateToken 生成新 Token 并立即让旧 Token 失效，返回新的明文 Token。
func (s *Service) RotateToken(ctx context.Context, id int64) (string, error) {
	if _, err := s.store.RemoteServer(ctx, id); err != nil {
		return "", err
	}
	token, err := secure.RandomToken(32)
	if err != nil {
		return "", err
	}
	if err := s.store.UpdateRemoteServerTokenHash(ctx, id, secure.HashToken(token)); err != nil {
		return "", err
	}
	return token, nil
}

func validateMonitorInput(input MonitorInput, existing *model.ServiceMonitor) (MonitorInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len([]rune(input.Name)) > 64 || hasControl(input.Name) {
		return input, validationError("监控名称不能为空且不能超过 64 个字符")
	}
	input.Target = strings.TrimSpace(input.Target)
	if input.Target == "" {
		return input, validationError("监控目标不能为空")
	}
	switch input.Kind {
	case model.MonitorKindHTTP:
		parsed, err := url.Parse(input.Target)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return input, validationError("HTTP 监控目标必须是 http:// 或 https:// 地址")
		}
		if input.ExpectedStatus < 0 || input.ExpectedStatus > 599 {
			return input, validationError("期望状态码必须在 0 到 599 之间")
		}
	case model.MonitorKindTCP:
		host, portText, err := net.SplitHostPort(input.Target)
		if err != nil || strings.TrimSpace(host) == "" {
			return input, validationError("TCP 监控目标必须为 host:port")
		}
		port, err := net.LookupPort("tcp", portText)
		if err != nil || port < 1 || port > 65535 {
			return input, validationError("TCP 端口必须在 1 到 65535 之间")
		}
		input.ExpectedStatus = 0
	case model.MonitorKindSystemd:
		if !ValidUnitName(input.Target) {
			return input, validationError("systemd 服务名称格式无效")
		}
		input.ExpectedStatus = 0
	default:
		return input, validationError("监控类型必须是 http、tcp 或 systemd")
	}
	if input.ServerID < 0 {
		return input, validationError("所属节点无效")
	}
	if input.IntervalSec == 0 {
		input.IntervalSec = 60
		if existing != nil {
			input.IntervalSec = existing.IntervalSec
		}
	}
	if input.IntervalSec < 30 || input.IntervalSec > 3600 {
		return input, validationError("检测间隔必须在 30 到 3600 秒之间")
	}
	if input.TimeoutSec == 0 {
		input.TimeoutSec = 8
		if existing != nil {
			input.TimeoutSec = existing.TimeoutSec
		}
	}
	if input.TimeoutSec < 2 || input.TimeoutSec > 30 {
		return input, validationError("超时必须在 2 到 30 秒之间")
	}
	return input, nil
}

func hasControl(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}

func (s *Service) CreateMonitor(ctx context.Context, input MonitorInput) (model.ServiceMonitor, error) {
	input, err := validateMonitorInput(input, nil)
	if err != nil {
		return model.ServiceMonitor{}, err
	}
	if input.ServerID > 0 {
		if _, err := s.store.RemoteServer(ctx, input.ServerID); err != nil {
			return model.ServiceMonitor{}, err
		}
	} else {
		input.ServerID = 0
	}
	return s.store.CreateServiceMonitor(ctx, model.ServiceMonitor{
		ServerID:       input.ServerID,
		Name:           input.Name,
		Kind:           input.Kind,
		Target:         input.Target,
		ExpectedStatus: input.ExpectedStatus,
		IntervalSec:    input.IntervalSec,
		TimeoutSec:     input.TimeoutSec,
		Enabled:        input.Enabled,
	})
}

func (s *Service) UpdateMonitor(ctx context.Context, id int64, input MonitorInput) (model.ServiceMonitor, error) {
	existing, err := s.store.ServiceMonitor(ctx, id)
	if err != nil {
		return model.ServiceMonitor{}, err
	}
	input, err = validateMonitorInput(input, &existing)
	if err != nil {
		return model.ServiceMonitor{}, err
	}
	if input.ServerID > 0 {
		if _, err := s.store.RemoteServer(ctx, input.ServerID); err != nil {
			return model.ServiceMonitor{}, err
		}
	} else {
		input.ServerID = 0
	}
	return s.store.UpdateServiceMonitor(ctx, model.ServiceMonitor{
		ID:             id,
		ServerID:       input.ServerID,
		Name:           input.Name,
		Kind:           input.Kind,
		Target:         input.Target,
		ExpectedStatus: input.ExpectedStatus,
		IntervalSec:    input.IntervalSec,
		TimeoutSec:     input.TimeoutSec,
		Enabled:        input.Enabled,
	})
}

func (s *Service) DeleteMonitor(ctx context.Context, id int64) error {
	if err := s.store.DeleteServiceMonitor(ctx, id); err != nil {
		return err
	}
	s.mu.Lock()
	notifier := s.notifier
	s.mu.Unlock()
	if notifier != nil {
		notifier.ClearKey(fmt.Sprintf("monitor:%d", id))
		notifier.ClearKey(fmt.Sprintf("cert:%d", id))
	}
	return nil
}

// CheckMonitor 立即执行一次探测并持久化最新结果。
func (s *Service) CheckMonitor(ctx context.Context, id int64) (model.ServiceMonitorView, error) {
	monitor, err := s.store.ServiceMonitor(ctx, id)
	if err != nil {
		return model.ServiceMonitorView{}, err
	}
	result := s.probeFn(ctx, monitor)
	if err := s.recordProbeResult(ctx, monitor, result); err != nil {
		return model.ServiceMonitorView{}, err
	}
	updated, err := s.store.ServiceMonitor(ctx, id)
	if err != nil {
		return model.ServiceMonitorView{}, err
	}
	view := model.ServiceMonitorView{ServiceMonitor: updated}
	if updated.ServerID > 0 {
		if server, serverErr := s.store.RemoteServer(ctx, updated.ServerID); serverErr == nil {
			view.ServerName = server.Name
		}
	}
	return view, nil
}

// Overview 返回本机简要信息、受控服务器实时视图与业务监控状态。
func (s *Service) Overview(ctx context.Context) (model.FleetOverview, error) {
	now := s.nowFunc()
	servers, err := s.store.ListRemoteServers(ctx)
	if err != nil {
		return model.FleetOverview{}, err
	}
	monitors, err := s.store.ListServiceMonitors(ctx)
	if err != nil {
		return model.FleetOverview{}, err
	}
	s.mu.Lock()
	runtimeSnapshot := make(map[int64]model.RemoteRuntime, len(s.runtime))
	for id, runtime := range s.runtime {
		runtimeSnapshot[id] = runtime
	}
	stateSnapshot := make(map[int64]trafficState, len(s.states))
	for id, state := range s.states {
		stateSnapshot[id] = *state
	}
	s.mu.Unlock()

	overview := model.FleetOverview{
		Local:       s.localSummary(ctx),
		Servers:     make([]model.RemoteServerView, 0, len(servers)),
		Monitors:    make([]model.ServiceMonitorView, 0, len(monitors)),
		GeneratedAt: now.Unix(),
	}
	names := make(map[int64]string, len(servers))
	for _, server := range servers {
		names[server.ID] = server.Name
		effective := server
		if state, ok := stateSnapshot[server.ID]; ok {
			effective.Iface = state.iface
			effective.LastRX = state.lastRX
			effective.LastTX = state.lastTX
			effective.CycleKey = state.cycleKey
			effective.CycleRX = state.cycleRX
			effective.CycleTX = state.cycleTX
			effective.TotalRX = state.totalRX
			effective.TotalTX = state.totalTX
			effective.LastSeenAt = state.lastSeenAt
		}
		cycleRX, cycleTX, _, used := effectiveCycle(effective, now)
		effective.CycleRX = cycleRX
		effective.CycleTX = cycleTX
		view := model.RemoteServerView{
			RemoteServer:    effective,
			CycleUsedBytes:  used,
			DaysUntilExpiry: DaysUntilExpiry(effective.ExpiresAt, now),
			ResetDaysLeft:   resetDaysLeft(now, effective.ResetDay),
		}
		if runtime, ok := runtimeSnapshot[server.ID]; ok {
			copied := runtime
			view.Runtime = &copied
			if now.Unix()-runtime.ReportedAt > int64(OnlineTimeout/time.Second) {
				view.State = "offline"
			} else {
				view.State = "online"
				view.Online = true
			}
		} else {
			view.State = "waiting"
		}
		overview.Servers = append(overview.Servers, view)
	}
	for _, item := range monitors {
		overview.Monitors = append(overview.Monitors, model.ServiceMonitorView{
			ServiceMonitor: item,
			ServerName:     names[item.ServerID],
		})
	}
	return overview, nil
}

// LocalMeta 读取本机主控的服务商、官网链接、到期日与备注信息。
func (s *Service) LocalMeta(ctx context.Context) model.LocalServerMeta {
	raw, err := s.store.Setting(ctx, LocalServerMetaKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return model.LocalServerMeta{}
	}
	var meta model.LocalServerMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return model.LocalServerMeta{}
	}
	return meta
}

// UpdateLocalMeta 校验并保存本机主控的服务商与账单元信息。
func (s *Service) UpdateLocalMeta(ctx context.Context, input LocalMetaInput) (model.FleetLocal, error) {
	provider, providerURL, err := validateProviderFields(input.Provider, input.ProviderURL)
	if err != nil {
		return model.FleetLocal{}, err
	}
	expiresAt := strings.TrimSpace(input.ExpiresAt)
	if expiresAt != "" {
		if _, parseErr := time.Parse("2006-01-02", expiresAt); parseErr != nil {
			return model.FleetLocal{}, validationError("到期日格式必须为 YYYY-MM-DD")
		}
	}
	notes := strings.TrimSpace(input.Notes)
	if len([]rune(notes)) > 500 || hasControl(notes) {
		return model.FleetLocal{}, validationError("备注不能超过 500 个字符")
	}
	encoded, err := json.Marshal(model.LocalServerMeta{
		Provider:    provider,
		ProviderURL: providerURL,
		ExpiresAt:   expiresAt,
		Notes:       notes,
	})
	if err != nil {
		return model.FleetLocal{}, err
	}
	if err := s.store.SetSetting(ctx, LocalServerMetaKey, string(encoded)); err != nil {
		return model.FleetLocal{}, err
	}
	return s.localSummary(ctx), nil
}

// LocalSummary 返回本机主控的完整概览（含服务商元信息、硬件参数与到期倒计时）。
func (s *Service) LocalSummary(ctx context.Context) model.FleetLocal {
	return s.localSummary(ctx)
}

func (s *Service) localSummary(ctx context.Context) model.FleetLocal {
	info := monitor.SystemInfo()
	meta := s.LocalMeta(ctx)
	name, _ := s.store.Setting(ctx, "server_name")
	if strings.TrimSpace(name) == "" {
		name = "J-UI"
	}
	host, _ := s.store.Setting(ctx, "public_host")
	country, _ := s.store.Setting(ctx, "country_code")
	if country == "" {
		country = info.CountryCode
	}
	return model.FleetLocal{
		Name:            strings.TrimSpace(name),
		Host:            strings.TrimSpace(host),
		Hostname:        info.Hostname,
		CountryCode:     strings.ToUpper(country),
		Provider:        meta.Provider,
		ProviderURL:     meta.ProviderURL,
		ExpiresAt:       meta.ExpiresAt,
		DaysUntilExpiry: DaysUntilExpiry(meta.ExpiresAt, s.nowFunc()),
		Notes:           meta.Notes,
		OS:              info.OS,
		Kernel:          info.Kernel,
		Arch:            info.Arch,
		CPUModel:        info.CPUModel,
		CPUCores:        info.CPUCores,
		Virtualization:  info.Virtualization,
		IPv4:            info.IPv4,
		IPv6:            info.IPv6,
	}
}

// DaysUntilExpiry 计算到期日剩余天数；空值或非法日期返回 nil。
func DaysUntilExpiry(expiresAt string, now time.Time) *int {
	value := strings.TrimSpace(expiresAt)
	if value == "" {
		return nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil
	}
	utc := now.UTC()
	today := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	days := int(parsed.Sub(today).Hours() / 24)
	return &days
}

func resetDaysLeft(now time.Time, resetDay int) int {
	utc := now.UTC()
	today := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	return int(NextResetTime(now, resetDay).Sub(today).Hours() / 24)
}

// InstallCommand 生成在受控机上执行的一键安装命令。
func InstallCommand(hubURL, token string) string {
	return fmt.Sprintf(
		"curl -fsSL https://github.com/Suparluxi/j-ui/releases/latest/download/j-ui-agent-install.sh | sudo bash -s -- --hub-url %s --token %s",
		shellSafe(hubURL), shellSafe(token),
	)
}

func shellSafe(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\r\n'\"\\$`;&|<>()") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// j-ui-agent 是运行在被控机上的极轻上报程序，仅依赖 Go 标准库，
// 常驻内存约 5–8 MB，通过单向 HTTPS 主动向 J-UI 主控上报系统与业务心跳。
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var Version = "2.1.0"

const (
	reportPath      = "/api/v1/agent/report"
	defaultInterval = 15 * time.Second
	minInterval     = 5 * time.Second
	maxInterval     = 120 * time.Second
	maxBackoff      = 60 * time.Second
	maxWatchUnits   = 20
	maxResponseSize = 64 << 10
)

var unitNamePattern = regexp.MustCompile(`^[a-zA-Z0-9@_.-]{1,128}$`)

// systemctlIsActive 使用固定参数数组调用 systemctl，禁止任何 shell 拼接。
var systemctlIsActive = func(ctx context.Context, unit string) (string, error) {
	output, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

type config struct {
	hubURL   string
	token    string
	interval time.Duration
	insecure bool
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

type memoryMetrics struct {
	UsedBytes  uint64  `json:"usedBytes"`
	TotalBytes uint64  `json:"totalBytes"`
	Percent    float64 `json:"percent"`
}

type diskMetrics struct {
	UsedBytes  uint64  `json:"usedBytes"`
	TotalBytes uint64  `json:"totalBytes"`
	Percent    float64 `json:"percent"`
}

type networkMetrics struct {
	Interface        string `json:"interface"`
	RXBytes          uint64 `json:"rxBytes"`
	TXBytes          uint64 `json:"txBytes"`
	RXBytesPerSecond uint64 `json:"rxBytesPerSecond"`
	TXBytesPerSecond uint64 `json:"txBytesPerSecond"`
}

type report struct {
	Hostname       string            `json:"hostname"`
	OS             string            `json:"os"`
	Arch           string            `json:"arch"`
	Kernel         string            `json:"kernel"`
	CPUModel       string            `json:"cpuModel,omitempty"`
	CPUCores       int               `json:"cpuCores,omitempty"`
	Virtualization string            `json:"virtualization,omitempty"`
	IPv4           string            `json:"ipv4,omitempty"`
	IPv6           string            `json:"ipv6,omitempty"`
	UptimeSeconds  uint64            `json:"uptimeSeconds"`
	AgentVersion   string            `json:"agentVersion"`
	CPUPercent     float64           `json:"cpuPercent"`
	Load           []float64         `json:"load"`
	Memory         memoryMetrics     `json:"memory"`
	Disk           diskMetrics       `json:"disk"`
	Network        networkMetrics    `json:"network"`
	SystemdUnits   map[string]string `json:"systemdUnits,omitempty"`
}

type reportResponse struct {
	OK              bool     `json:"ok"`
	NextIntervalSec int      `json:"nextIntervalSec"`
	WatchUnits      []string `json:"watchUnits"`
}

type collector struct {
	hasPrevCPU   bool
	prevCPU      cpuTimes
	hasPrevNet   bool
	prevRX       uint64
	prevTX       uint64
	prevAt       time.Time
	watchUnits   []string
	systemctlFn  func(ctx context.Context, unit string) (string, error)
	readFileFunc func(path string) ([]byte, error)
}

type agent struct {
	cfg       config
	client    *http.Client
	collector *collector
	out       io.Writer
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("j-ui-agent", flag.ContinueOnError)
	flags.SetOutput(stderr)
	hubURL := flags.String("hub-url", os.Getenv("JUI_AGENT_HUB_URL"), "J-UI 主控地址")
	token := flags.String("token", os.Getenv("JUI_AGENT_TOKEN"), "上报认证 Token")
	interval := flags.Duration("interval", defaultInterval, "上报间隔（5s-120s）")
	insecure := flags.Bool("insecure", false, "跳过 HTTPS 证书校验（仅测试环境）")
	showVersion := flags.Bool("version", false, "打印版本号并退出")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "j-ui-agent %s\n", Version)
		return 0
	}
	cfg := config{
		hubURL:   strings.TrimRight(strings.TrimSpace(*hubURL), "/"),
		token:    strings.TrimSpace(*token),
		interval: clampInterval(*interval),
		insecure: *insecure,
	}
	if err := validateConfig(cfg); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	client := newHTTPClient(cfg.insecure)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	instance := &agent{
		cfg:       cfg,
		client:    client,
		collector: &collector{systemctlFn: systemctlIsActive, readFileFunc: os.ReadFile},
		out:       stderr,
	}
	fmt.Fprintf(stderr, "j-ui-agent %s started, reporting to %s every %s\n", Version, cfg.hubURL, cfg.interval)
	if err := instance.run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "j-ui-agent stopped: %v\n", err)
		return 1
	}
	return 0
}

func validateConfig(cfg config) error {
	if cfg.hubURL == "" {
		return errors.New("hub-url is required (or set JUI_AGENT_HUB_URL)")
	}
	parsed, err := url.Parse(cfg.hubURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("hub-url must be an http:// or https:// address")
	}
	if cfg.token == "" {
		return errors.New("token is required (or set JUI_AGENT_TOKEN)")
	}
	return nil
}

func clampInterval(value time.Duration) time.Duration {
	if value < minInterval {
		return minInterval
	}
	if value > maxInterval {
		return maxInterval
	}
	return value
}

func newHTTPClient(insecure bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 4
	transport.MaxIdleConnsPerHost = 2
	transport.IdleConnTimeout = 90 * time.Second
	if insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: transport}
}

// backoffDelay 计算上报失败后的等待时间：base → 2×base → 4×base，封顶 60s。
func backoffDelay(failures int, normal time.Duration) time.Duration {
	if failures < 1 {
		failures = 1
	}
	base := clampInterval(normal)
	if base > maxBackoff {
		base = maxBackoff
	}
	delay := base
	for index := 1; index < failures; index++ {
		if delay >= maxBackoff {
			break
		}
		delay *= 2
	}
	if delay > maxBackoff {
		delay = maxBackoff
	}
	return delay
}

func sanitizeWatchUnits(units []string) []string {
	cleaned := make([]string, 0, maxWatchUnits)
	seen := make(map[string]bool)
	for _, unit := range units {
		if len(cleaned) >= maxWatchUnits {
			break
		}
		if !unitNamePattern.MatchString(unit) || seen[unit] {
			continue
		}
		seen[unit] = true
		cleaned = append(cleaned, unit)
	}
	return cleaned
}

func (a *agent) run(ctx context.Context) error {
	failures := 0
	for {
		started := time.Now()
		collected := a.collector.collect(started)
		response, err := a.send(ctx, collected)
		var delay time.Duration
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failures++
			a.logf("report failed: %s", singleLine(err.Error()))
			delay = backoffDelay(failures, a.cfg.interval)
		} else {
			failures = 0
			if response.NextIntervalSec > 0 {
				a.cfg.interval = clampInterval(time.Duration(response.NextIntervalSec) * time.Second)
			}
			a.collector.watchUnits = sanitizeWatchUnits(response.WatchUnits)
			delay = a.cfg.interval
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (a *agent) logf(format string, args ...any) {
	fmt.Fprintf(a.out, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func (a *agent) send(ctx context.Context, payload report) (reportResponse, error) {
	var response reportResponse
	body, err := json.Marshal(payload)
	if err != nil {
		return response, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.hubURL+reportPath, bytes.NewReader(body))
	if err != nil {
		return response, errors.New("invalid report request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+a.cfg.token)
	request.Header.Set("User-Agent", "j-ui-agent/"+Version)
	resp, err := a.client.Do(request)
	if err != nil {
		return response, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if resp.StatusCode != http.StatusOK {
		return response, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return response, errors.New("invalid response payload")
	}
	return response, nil
}

func (c *collector) readFile(path string) ([]byte, error) {
	if c.readFileFunc != nil {
		return c.readFileFunc(path)
	}
	return os.ReadFile(path)
}

func (c *collector) collect(now time.Time) report {
	hostname, _ := os.Hostname()
	kernel := "unknown"
	if data, err := c.readFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(data))
	}
	osName := "Linux"
	if data, err := c.readFile("/etc/os-release"); err == nil {
		osName = parseOSRelease(string(data))
	}
	var uptimeSeconds uint64
	if data, err := c.readFile("/proc/uptime"); err == nil {
		uptimeSeconds = parseUptime(string(data))
	}
	cpuModel, cpuCores := "", runtime.NumCPU()
	if data, err := c.readFile("/proc/cpuinfo"); err == nil {
		cpuModel, cpuCores = parseCPUInfo(string(data), cpuCores)
	}
	cgroupData, _ := c.readFile("/proc/1/cgroup")
	vendorData, _ := c.readFile("/sys/class/dmi/id/sys_vendor")
	productData, _ := c.readFile("/sys/class/dmi/id/product_name")
	virt := detectVirtualization(kernel, string(cgroupData), string(vendorData), string(productData))
	ipv4, ipv6 := interfaceAddresses()
	result := report{
		Hostname:       hostname,
		OS:             osName,
		Arch:           runtime.GOARCH,
		Kernel:         kernel,
		CPUModel:       cpuModel,
		CPUCores:       cpuCores,
		Virtualization: virt,
		IPv4:           ipv4,
		IPv6:           ipv6,
		UptimeSeconds:  uptimeSeconds,
		AgentVersion:   Version,
		Load:           []float64{0, 0, 0},
	}

	if data, err := c.readFile("/proc/stat"); err == nil {
		if scanner := bufio.NewScanner(bytes.NewReader(data)); scanner.Scan() {
			if current, parseErr := parseCPU(scanner.Text()); parseErr == nil {
				if c.hasPrevCPU && current.total >= c.prevCPU.total && current.idle >= c.prevCPU.idle {
					totalDelta := current.total - c.prevCPU.total
					idleDelta := current.idle - c.prevCPU.idle
					if totalDelta > 0 && idleDelta <= totalDelta {
						result.CPUPercent = float64(totalDelta-idleDelta) / float64(totalDelta) * 100
					}
				}
				c.prevCPU = current
				c.hasPrevCPU = true
			}
		}
	}
	if data, err := c.readFile("/proc/loadavg"); err == nil {
		if load, loadErr := parseLoadavg(string(data)); loadErr == nil {
			result.Load = load
		}
	}
	if data, err := c.readFile("/proc/meminfo"); err == nil {
		if memory, memErr := parseMemory(string(data)); memErr == nil {
			result.Memory = memory
		}
	}
	if disk, err := readDisk("/"); err == nil {
		result.Disk = disk
	}
	if data, err := c.readFile("/proc/net/route"); err == nil {
		preferred := parseDefaultRouteInterface(string(data))
		if deviceData, devErr := c.readFile("/proc/net/dev"); devErr == nil {
			iface, rx, tx, netErr := parseNetworkForInterface(string(deviceData), preferred)
			if netErr == nil {
				var rxRate, txRate uint64
				if c.hasPrevNet && !c.prevAt.IsZero() {
					seconds := now.Sub(c.prevAt).Seconds()
					if seconds > 0 {
						if rx >= c.prevRX {
							rxRate = uint64(float64(rx-c.prevRX) / seconds)
						}
						if tx >= c.prevTX {
							txRate = uint64(float64(tx-c.prevTX) / seconds)
						}
					}
				}
				c.prevRX, c.prevTX, c.prevAt, c.hasPrevNet = rx, tx, now, true
				result.Network = networkMetrics{
					Interface:        iface,
					RXBytes:          rx,
					TXBytes:          tx,
					RXBytesPerSecond: rxRate,
					TXBytesPerSecond: txRate,
				}
			}
		}
	}
	if len(c.watchUnits) > 0 {
		fn := c.systemctlFn
		if fn == nil {
			fn = systemctlIsActive
		}
		result.SystemdUnits = collectSystemdUnits(context.Background(), c.watchUnits, fn)
	}
	return result
}

func parseOSRelease(data string) string {
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "PRETTY_NAME=") {
			value := strings.TrimPrefix(strings.TrimSpace(line), "PRETTY_NAME=")
			value = strings.Trim(value, `"'`)
			if strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	return "Linux"
}

func parseCPUInfo(data string, fallbackCores int) (string, int) {
	var modelName string
	var counted int
	for _, line := range strings.Split(data, "\n") {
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
		return modelName, counted
	}
	return modelName, fallbackCores
}

func detectVirtualization(kernel, cgroup, vendor, product string) string {
	if strings.Contains(strings.ToLower(kernel), "microsoft") {
		return "wsl"
	}
	lowerCgroup := strings.ToLower(cgroup)
	switch {
	case strings.Contains(lowerCgroup, "docker"):
		return "docker"
	case strings.Contains(lowerCgroup, "kubepods"):
		return "kubernetes"
	case strings.Contains(lowerCgroup, "lxc"):
		return "lxc"
	}
	dmi := strings.ToLower(strings.TrimSpace(vendor + " " + product))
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
		return ""
	}
}

func interfaceAddresses() (string, string) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", ""
	}
	var ipv4, ipv6 net.IP
	for _, address := range addrs {
		ip, _, err := net.ParseCIDR(address.String())
		if err != nil || ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			if ipv4 == nil || (ipv4.IsPrivate() && !v4.IsPrivate()) {
				ipv4 = append(net.IP(nil), v4...)
			}
			continue
		}
		if ipv6 == nil || (ipv6.IsPrivate() && !ip.IsPrivate()) {
			ipv6 = append(net.IP(nil), ip...)
		}
	}
	var v4Text, v6Text string
	if ipv4 != nil {
		v4Text = ipv4.String()
	}
	if ipv6 != nil {
		v6Text = ipv6.String()
	}
	return v4Text, v6Text
}

func parseUptime(data string) uint64 {
	var uptime float64
	if _, err := fmt.Sscanf(strings.TrimSpace(data), "%f", &uptime); err != nil || uptime < 0 {
		return 0
	}
	return uint64(uptime)
}

func parseLoadavg(data string) ([]float64, error) {
	var one, five, fifteen float64
	if _, err := fmt.Sscanf(strings.TrimSpace(data), "%f %f %f", &one, &five, &fifteen); err != nil {
		return nil, err
	}
	return []float64{one, five, fifteen}, nil
}

func parseCPU(line string) (cpuTimes, error) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}, errors.New("unexpected /proc/stat")
	}
	values := make([]uint64, 0, len(fields)-1)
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
	idle := values[3]
	if len(values) > 4 {
		idle += values[4]
	}
	return cpuTimes{total: total, idle: idle}, nil
}

func parseMemory(data string) (memoryMetrics, error) {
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
		return memoryMetrics{}, errors.New("unexpected /proc/meminfo")
	}
	used := total - available
	return memoryMetrics{UsedBytes: used, TotalBytes: total, Percent: percent(used, total)}, nil
}

func readDisk(path string) (diskMetrics, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return diskMetrics{}, err
	}
	total := stat.Blocks * uint64(stat.Bsize)
	available := stat.Bavail * uint64(stat.Bsize)
	used := total - available
	return diskMetrics{UsedBytes: used, TotalBytes: total, Percent: percent(used, total)}, nil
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

func collectSystemdUnits(ctx context.Context, watch []string, run func(context.Context, string) (string, error)) map[string]string {
	units := make(map[string]string, len(watch))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, unit := range watch {
		if !unitNamePattern.MatchString(unit) {
			continue
		}
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			unitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			state, _ := run(unitCtx, name)
			cancel()
			state = strings.TrimSpace(state)
			if state == "" {
				state = "unknown"
			}
			mu.Lock()
			units[name] = state
			mu.Unlock()
		}(unit)
	}
	wg.Wait()
	return units
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}

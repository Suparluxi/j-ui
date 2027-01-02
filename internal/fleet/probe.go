package fleet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/notify"
)

// ProbeResult 是单次业务心跳探测的结果。
type ProbeResult struct {
	Status       string
	LatencyMs    int
	HTTPCode     int
	CertDaysLeft int
	Error        string
}

// scanProbes 扫描到期的启用监控项，使用容量为 4 的信号量限制并发。
func (s *Service) scanProbes() {
	if s.store == nil {
		return
	}
	readCtx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	monitors, err := s.store.ListServiceMonitors(readCtx)
	cancel()
	if err != nil {
		return
	}
	now := s.nowFunc().Unix()
	for _, item := range monitors {
		if !item.Enabled {
			continue
		}
		if item.LastCheckedAt > 0 && now-item.LastCheckedAt < int64(item.IntervalSec) {
			continue
		}
		if item.IntervalSec < 1 {
			item.IntervalSec = 60
		}
		select {
		case s.probeSem <- struct{}{}:
			s.wg.Add(1)
			go func(monitor model.ServiceMonitor) {
				defer s.wg.Done()
				defer func() { <-s.probeSem }()
				result := s.probeFn(s.ctx, monitor)
				updateCtx, updateCancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = s.recordProbeResult(updateCtx, monitor, result)
				updateCancel()
			}(item)
		default:
			// 并发已满：保留到期状态，下一轮扫描继续。
		}
	}
}

func (s *Service) recordProbeResult(ctx context.Context, monitor model.ServiceMonitor, result ProbeResult) error {
	if err := s.store.UpdateServiceMonitorResult(ctx, monitor.ID, result.Status, result.LatencyMs, result.HTTPCode,
		result.CertDaysLeft, result.Error, s.nowFunc().Unix()); err != nil {
		return err
	}
	s.mu.Lock()
	notifier := s.notifier
	s.mu.Unlock()
	if notifier == nil {
		return nil
	}
	monitorKey := fmt.Sprintf("monitor:%d", monitor.ID)
	if result.Status == model.MonitorStatusDown {
		message := result.Error
		if strings.TrimSpace(message) == "" {
			message = "探测未通过"
		}
		notifier.Notify(notify.Alert{
			Key:      monitorKey,
			Category: notify.CategoryMonitorDown,
			Level:    notify.LevelCritical,
			Title:    fmt.Sprintf("业务心跳故障：%s", monitor.Name),
			Target:   monitor.Target,
			Message:  message,
		})
	} else if result.Status == model.MonitorStatusUp || result.Status == model.MonitorStatusDegraded {
		notifier.Notify(notify.Alert{
			Key:      monitorKey,
			Category: notify.CategoryMonitorDown,
			Level:    notify.LevelRecovery,
			Title:    fmt.Sprintf("业务心跳恢复：%s", monitor.Name),
			Target:   monitor.Target,
			Message:  fmt.Sprintf("探测正常（耗时 %d ms）", result.LatencyMs),
		})
	}
	if monitor.Kind == model.MonitorKindHTTP {
		certKey := fmt.Sprintf("cert:%d", monitor.ID)
		if result.CertDaysLeft >= 0 && result.CertDaysLeft <= 7 {
			level := notify.LevelWarning
			if result.CertDaysLeft <= 1 {
				level = notify.LevelCritical
			}
			notifier.Notify(notify.Alert{
				Key:      certKey,
				Category: notify.CategoryCertExpiring,
				Level:    level,
				Title:    fmt.Sprintf("HTTPS 证书即将过期：%s", monitor.Name),
				Target:   monitor.Target,
				Message:  fmt.Sprintf("剩余 %d 天，请尽快检查续签任务", result.CertDaysLeft),
			})
		} else if result.CertDaysLeft > 7 {
			notifier.Notify(notify.Alert{
				Key:      certKey,
				Category: notify.CategoryCertExpiring,
				Level:    notify.LevelRecovery,
				Title:    fmt.Sprintf("HTTPS 证书已续签：%s", monitor.Name),
				Target:   monitor.Target,
				Message:  fmt.Sprintf("当前证书剩余 %d 天", result.CertDaysLeft),
			})
		}
	}
	return nil
}

// checkServerHealth 检查远程服务器心跳超时情况并推送离线告警（尊重启动宽限期）。
func (s *Service) checkServerHealth() {
	if s.store == nil {
		return
	}
	s.mu.Lock()
	notifier := s.notifier
	startedAt := s.startedAt
	s.mu.Unlock()
	if notifier == nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	servers, err := s.store.ListRemoteServers(ctx)
	cancel()
	if err != nil {
		return
	}
	now := s.nowFunc()
	onlineCutoff := int64(OnlineTimeout / time.Second)
	graceCutoff := int64(2 * OnlineTimeout / time.Second)
	s.mu.Lock()
	runtimeCopy := make(map[int64]model.RemoteRuntime, len(s.runtime))
	for id, rt := range s.runtime {
		runtimeCopy[id] = rt
	}
	s.mu.Unlock()

	for _, server := range servers {
		rt, hasRuntime := runtimeCopy[server.ID]
		if !hasRuntime && server.LastSeenAt == 0 {
			// 等待接入状态不发送离线告警。
			continue
		}
		if hasRuntime && now.Unix()-rt.ReportedAt > onlineCutoff {
			notifier.Notify(notify.Alert{
				Key:      fmt.Sprintf("server:%d", server.ID),
				Category: notify.CategoryServerOffline,
				Level:    notify.LevelCritical,
				Title:    fmt.Sprintf("服务器离线：%s", server.Name),
				Target:   server.Host,
				Message:  fmt.Sprintf("已超过 %d 秒未收到 Agent 心跳", now.Unix()-rt.ReportedAt),
			})
			continue
		}
		if !hasRuntime && server.LastSeenAt > 0 && now.Sub(startedAt) > 2*OnlineTimeout && now.Unix()-server.LastSeenAt > graceCutoff {
			notifier.Notify(notify.Alert{
				Key:      fmt.Sprintf("server:%d", server.ID),
				Category: notify.CategoryServerOffline,
				Level:    notify.LevelCritical,
				Title:    fmt.Sprintf("服务器离线：%s", server.Name),
				Target:   server.Host,
				Message:  fmt.Sprintf("主控启动后仍未收到心跳（距上次上报 %d 秒）", now.Unix()-server.LastSeenAt),
			})
		}
	}
}

func (s *Service) probe(ctx context.Context, monitor model.ServiceMonitor) ProbeResult {
	switch monitor.Kind {
	case model.MonitorKindHTTP:
		return s.probeHTTP(ctx, monitor)
	case model.MonitorKindTCP:
		return s.probeTCP(ctx, monitor)
	case model.MonitorKindSystemd:
		return s.probeSystemd(ctx, monitor)
	default:
		return ProbeResult{Status: model.MonitorStatusDown, CertDaysLeft: -1, Error: "不支持的监控类型"}
	}
}

func (s *Service) probeHTTP(ctx context.Context, monitor model.ServiceMonitor) ProbeResult {
	result := ProbeResult{Status: model.MonitorStatusDown, CertDaysLeft: -1}
	parsed, err := url.Parse(monitor.Target)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		result.Error = "HTTP 监控目标无效"
		return result
	}
	timeout := time.Duration(monitor.TimeoutSec) * time.Second
	if timeout < 2*time.Second {
		timeout = 8 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: s.httpTransport,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("重定向次数超过 3 次")
			}
			return nil
		},
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, monitor.Target, nil)
	if err != nil {
		result.Error = "HTTP 监控目标无效"
		return result
	}
	request.Header.Set("User-Agent", "J-UI-Probe/1")
	started := s.nowFunc()
	response, err := client.Do(request)
	result.LatencyMs = int(s.nowFunc().Sub(started).Milliseconds())
	if err != nil {
		result.Error = probeErrorMessage("请求失败", err)
		return result
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
	_ = response.Body.Close()
	result.HTTPCode = response.StatusCode
	if parsed.Scheme == "https" && response.TLS != nil && len(response.TLS.PeerCertificates) > 0 {
		leaf := response.TLS.PeerCertificates[0]
		days := int(leaf.NotAfter.Sub(s.nowFunc()).Hours() / 24)
		result.CertDaysLeft = days
	}
	matched := true
	if monitor.ExpectedStatus > 0 {
		matched = response.StatusCode == monitor.ExpectedStatus
		if !matched {
			result.Error = fmt.Sprintf("HTTP %d，期望 %d", response.StatusCode, monitor.ExpectedStatus)
		}
	} else {
		matched = response.StatusCode >= 200 && response.StatusCode < 400
		if !matched {
			result.Error = fmt.Sprintf("HTTP %d", response.StatusCode)
		}
	}
	if !matched {
		return result
	}
	result.Status = model.MonitorStatusUp
	if result.CertDaysLeft >= 0 && result.CertDaysLeft <= 7 {
		result.Status = model.MonitorStatusDegraded
		result.Error = fmt.Sprintf("HTTPS 证书即将过期（剩余 %d 天）", result.CertDaysLeft)
	}
	return result
}

func (s *Service) probeTCP(ctx context.Context, monitor model.ServiceMonitor) ProbeResult {
	result := ProbeResult{Status: model.MonitorStatusDown, CertDaysLeft: -1}
	host, port, err := net.SplitHostPort(monitor.Target)
	if err != nil || strings.TrimSpace(host) == "" || port == "" {
		result.Error = "TCP 监控目标无效"
		return result
	}
	timeout := time.Duration(monitor.TimeoutSec) * time.Second
	if timeout < 2*time.Second {
		timeout = 8 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	started := s.nowFunc()
	conn, err := dialer.DialContext(ctx, "tcp", monitor.Target)
	result.LatencyMs = int(s.nowFunc().Sub(started).Milliseconds())
	if err != nil {
		result.Error = probeErrorMessage("连接失败", err)
		return result
	}
	_ = conn.Close()
	result.Status = model.MonitorStatusUp
	return result
}

func (s *Service) probeSystemd(ctx context.Context, monitor model.ServiceMonitor) ProbeResult {
	result := ProbeResult{Status: model.MonitorStatusDown, CertDaysLeft: -1}
	unit := strings.TrimSpace(monitor.Target)
	if !ValidUnitName(unit) {
		result.Error = "systemd 服务名称格式无效"
		return result
	}
	if monitor.ServerID == 0 {
		if s.mockMode {
			result.Status = model.MonitorStatusUp
			return result
		}
		commandCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		started := s.nowFunc()
		output, _ := s.systemctl(commandCtx, unit)
		result.LatencyMs = int(s.nowFunc().Sub(started).Milliseconds())
		state := strings.TrimSpace(output)
		if state == "" {
			state = "unknown"
		}
		if state == "active" {
			result.Status = model.MonitorStatusUp
			return result
		}
		result.Error = "服务状态：" + state
		return result
	}
	runtime, online := s.onlineRuntime(monitor.ServerID)
	if !online {
		result.Error = "服务器离线"
		return result
	}
	state := strings.TrimSpace(runtime.SystemdUnits[unit])
	if state == "active" {
		result.Status = model.MonitorStatusUp
		return result
	}
	if state == "" {
		state = "未上报"
	}
	result.Error = "服务状态：" + state
	return result
}

// onlineRuntime 返回内存快照并判断是否仍在在线窗口内。
func (s *Service) onlineRuntime(serverID int64) (model.RemoteRuntime, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	runtime, ok := s.runtime[serverID]
	if !ok {
		return model.RemoteRuntime{}, false
	}
	if s.nowFunc().Unix()-runtime.ReportedAt > int64(OnlineTimeout/time.Second) {
		return model.RemoteRuntime{}, false
	}
	return runtime, true
}

func probeErrorMessage(prefix string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return prefix + "：超时"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return prefix + "：超时"
	}
	message := strings.TrimSpace(err.Error())
	if len(message) > 160 {
		message = message[:160]
	}
	if message == "" {
		return prefix
	}
	return prefix + "：" + message
}

func defaultSystemctl(ctx context.Context, unit string) (string, error) {
	output, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

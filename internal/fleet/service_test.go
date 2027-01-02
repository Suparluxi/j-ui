package fleet

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/notify"
	"github.com/Suparluxi/j-ui/internal/secure"
)

func newTestService(t *testing.T, mockMode bool) (*Service, *database.Store) {
	t.Helper()
	sealer, err := secure.NewSealer(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.Open(filepath.Join(t.TempDir(), "j-ui.db"), sealer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	service := NewService(store, mockMode)
	t.Cleanup(service.Close)
	return service, store
}

func TestAgentReportAuthenticationAndTokenRotation(t *testing.T) {
	service, store := newTestService(t, true)
	ctx := context.Background()
	server, token, err := service.CreateServer(ctx, ServerInput{
		Name: "Tokyo Edge", Role: "Web Edge", CountryCode: "AU",
		Host: "203.0.113.10", QuotaBytes: 3072 << 30, ExpiresAt: "2027-06-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || server.ID == 0 || server.TokenHash != secure.HashToken(token) {
		t.Fatalf("unexpected created server/token: %#v token=%q", server, token)
	}
	stored, err := store.RemoteServer(ctx, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TokenHash == token || strings.Contains(stored.TokenHash, token) {
		t.Fatal("agent token must only be stored as a hash")
	}

	report := model.AgentReport{
		Hostname: "edge-tokyo", OS: "Ubuntu 24.04", Arch: "arm64",
		CPUPercent: 10, Memory: model.AgentMemory{UsedBytes: 100, TotalBytes: 200, Percent: 50},
		Network: model.AgentNetwork{Interface: "ens5", RXBytes: 1000, TXBytes: 200},
	}
	next, units, err := service.HandleReport(ctx, token, report)
	if err != nil || next != DefaultIntervalSec || units == nil || len(units) != 0 {
		t.Fatalf("valid report: next=%d units=%v err=%v", next, units, err)
	}
	if _, _, err := service.HandleReport(ctx, "invalid-token", report); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("invalid token err = %v, want ErrUnauthorized", err)
	}

	// watchUnits 来自该服务器已启用的 systemd 监控。
	if _, err := service.CreateMonitor(ctx, MonitorInput{
		ServerID: server.ID, Name: "TG 机器人", Kind: model.MonitorKindSystemd,
		Target: "tg-bot.service", IntervalSec: 60, TimeoutSec: 8, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	_, units, err = service.HandleReport(ctx, token, report)
	if err != nil || len(units) != 1 || units[0] != "tg-bot.service" {
		t.Fatalf("watchUnits = %v err=%v", units, err)
	}

	rotated, err := service.RotateToken(ctx, server.ID)
	if err != nil || rotated == "" || rotated == token {
		t.Fatalf("rotate token = %q err=%v", rotated, err)
	}
	if _, _, err := service.HandleReport(ctx, token, report); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("old token after rotation err = %v, want ErrUnauthorized", err)
	}
	if _, _, err := service.HandleReport(ctx, rotated, report); err != nil {
		t.Fatalf("new token rejected: %v", err)
	}
}

func TestRemoteTrafficCrossRestartRolloverAndCalibration(t *testing.T) {
	service, store := newTestService(t, true)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	service.nowFunc = func() time.Time { return now }

	server, token, err := service.CreateServer(ctx, ServerInput{
		Name: "edge-tokyo", ResetDay: 1, QuotaBytes: 10000, BillingMode: model.TrafficBillingBidirectional,
	})
	if err != nil {
		t.Fatal(err)
	}
	report := func(rx, tx uint64) {
		t.Helper()
		if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
			Network: model.AgentNetwork{Interface: "ens5", RXBytes: rx, TXBytes: tx},
		}); err != nil {
			t.Fatal(err)
		}
	}
	overview := func() model.RemoteServerView {
		t.Helper()
		result, err := service.Overview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, view := range result.Servers {
			if view.ID == server.ID {
				return view
			}
		}
		t.Fatalf("server %d missing from overview", server.ID)
		return model.RemoteServerView{}
	}

	report(1000, 200)
	if view := overview(); view.CycleUsedBytes != 1200 || view.CycleRX != 1000 || view.CycleTX != 200 {
		t.Fatalf("first report view = %#v", view)
	}
	if view := overview(); view.State != "online" || !view.Online || view.Runtime == nil {
		t.Fatalf("server should be online: %#v", view)
	}
	report(1500, 400)
	if view := overview(); view.CycleUsedBytes != 1900 {
		t.Fatalf("delta accumulation used = %d, want 1900", view.CycleUsedBytes)
	}
	// 内核计数器回退视为 VPS 重启，累加完整 cur。
	report(100, 50)
	if view := overview(); view.CycleUsedBytes != 2050 {
		t.Fatalf("post-reboot accumulation used = %d, want 2050", view.CycleUsedBytes)
	}

	// 60s 刷盘周期写回 SQLite，重启后主控继续累计。
	if err := service.flush(ctx); err != nil {
		t.Fatal(err)
	}
	persisted, err := store.RemoteServer(ctx, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.CycleRX != 1600 || persisted.CycleTX != 450 || persisted.TotalRX != 1600 || persisted.TotalTX != 450 {
		t.Fatalf("persisted traffic = %#v", persisted)
	}

	// 模拟主控重启：新 Service 从数据库恢复状态。
	restarted := NewService(store, true)
	defer restarted.Close()
	restarted.nowFunc = func() time.Time { return now }
	restartedView := func() model.RemoteServerView {
		result, err := restarted.Overview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, view := range result.Servers {
			if view.ID == server.ID {
				return view
			}
		}
		t.Fatalf("server %d missing from restarted overview", server.ID)
		return model.RemoteServerView{}
	}
	if view := restartedView(); view.CycleUsedBytes != 2050 {
		t.Fatalf("restarted cycle used = %d, want 2050", view.CycleUsedBytes)
	}
	// 新实例收到递增的计数器只累加差值。
	if _, _, err := restarted.HandleReport(ctx, token, model.AgentReport{
		Network: model.AgentNetwork{Interface: "ens5", RXBytes: 200, TXBytes: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if view := restartedView(); view.CycleUsedBytes != 2200 {
		t.Fatalf("restarted delta used = %d, want 2200", view.CycleUsedBytes)
	}

	// 翻月：2 月第一次上报清零当月计数。
	now = time.Date(2026, 2, 2, 8, 0, 0, 0, time.UTC)
	if _, _, err := restarted.HandleReport(ctx, token, model.AgentReport{
		Network: model.AgentNetwork{Interface: "ens5", RXBytes: 300, TXBytes: 150},
	}); err != nil {
		t.Fatal(err)
	}
	if view := restartedView(); view.CycleUsedBytes != 150 || view.CycleKey != "2026-02-01" {
		t.Fatalf("rollover view cycle=(%d,%d) key=%s used=%d", view.CycleRX, view.CycleTX, view.CycleKey, view.CycleUsedBytes)
	}

	// 一次性校准：生效于当前周期并覆盖当月累计。
	calibrated := uint64(5000)
	if _, err := restarted.UpdateServer(ctx, server.ID, ServerInput{
		Name: "edge-tokyo", ResetDay: 1, QuotaBytes: 10000, BillingMode: model.TrafficBillingBidirectional,
		CalibratedUsedBytes: &calibrated,
	}); err != nil {
		t.Fatal(err)
	}
	if view := restartedView(); view.CycleUsedBytes != 5000 {
		t.Fatalf("calibrated used = %d, want 5000", view.CycleUsedBytes)
	}
	// 校准后继续按差值累加。
	if _, _, err := restarted.HandleReport(ctx, token, model.AgentReport{
		Network: model.AgentNetwork{Interface: "ens5", RXBytes: 400, TXBytes: 200},
	}); err != nil {
		t.Fatal(err)
	}
	if view := restartedView(); view.CycleUsedBytes != 5000+150 {
		t.Fatalf("post-calibration used = %d, want 5150", view.CycleUsedBytes)
	}
	// 校准值只匹配当时周期：下个账期不再叠加。
	now = time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	if _, _, err := restarted.HandleReport(ctx, token, model.AgentReport{
		Network: model.AgentNetwork{Interface: "ens5", RXBytes: 450, TXBytes: 200},
	}); err != nil {
		t.Fatal(err)
	}
	if view := restartedView(); view.CycleUsedBytes != 50 {
		t.Fatalf("next cycle used = %d, want 50 (calibration expired)", view.CycleUsedBytes)
	}
}

func TestOverviewOfflineAndWaitingStates(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	service.nowFunc = func() time.Time { return now }
	_, token, err := service.CreateServer(ctx, ServerInput{Name: "waiting-box"})
	if err != nil {
		t.Fatal(err)
	}
	overview, err := service.Overview(ctx)
	if err != nil || len(overview.Servers) != 1 || overview.Servers[0].State != "waiting" {
		t.Fatalf("waiting overview = %#v err=%v", overview.Servers, err)
	}
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{}); err != nil {
		t.Fatal(err)
	}
	overview, _ = service.Overview(ctx)
	if overview.Servers[0].State != "online" {
		t.Fatalf("expected online, got %s", overview.Servers[0].State)
	}
	now = now.Add(46 * time.Second)
	overview, _ = service.Overview(ctx)
	if overview.Servers[0].State != "offline" || overview.Servers[0].Online {
		t.Fatalf("expected offline after 45s, got %#v", overview.Servers[0])
	}
}

func TestHTTPProbeStatusTimeoutAndRedirectLimit(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer okServer.Close()
	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failServer.Close()

	result := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: okServer.URL + "/health", ExpectedStatus: 200, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusUp || result.HTTPCode != 200 || result.CertDaysLeft != -1 {
		t.Fatalf("healthy http probe = %#v", result)
	}
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: failServer.URL, ExpectedStatus: 200, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusDown || result.HTTPCode != 500 || !strings.Contains(result.Error, "500") {
		t.Fatalf("unexpected status probe = %#v", result)
	}
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: failServer.URL, ExpectedStatus: 500, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusUp {
		t.Fatalf("expected status 500 probe = %#v", result)
	}
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: okServer.URL + "/redirect", ExpectedStatus: 0, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusUp || result.HTTPCode != 200 {
		t.Fatalf("redirect probe = %#v", result)
	}
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: okServer.URL + "/loop", ExpectedStatus: 0, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusDown {
		t.Fatalf("redirect loop probe = %#v", result)
	}
	started := time.Now()
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: okServer.URL + "/slow", ExpectedStatus: 0, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusDown || !strings.Contains(result.Error, "超时") {
		t.Fatalf("timeout probe = %#v", result)
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("probe timeout took too long: %s", elapsed)
	}
}

func tlsServerWithExpiry(t *testing.T, notAfter time.Time) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func TestHTTPSProbeCertificateDaysAndDegradedWarning(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	longServer := tlsServerWithExpiry(t, time.Now().Add(90*24*time.Hour))
	service.httpTransport = longServer.Client().Transport
	result := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: longServer.URL, ExpectedStatus: 200, TimeoutSec: 4,
	})
	if result.Status != model.MonitorStatusUp {
		t.Fatalf("https probe = %#v", result)
	}
	if result.CertDaysLeft < 88 || result.CertDaysLeft > 90 {
		t.Fatalf("certDaysLeft = %d, want around 90", result.CertDaysLeft)
	}

	shortServer := tlsServerWithExpiry(t, time.Now().Add(3*24*time.Hour))
	service.httpTransport = shortServer.Client().Transport
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindHTTP, Target: shortServer.URL, ExpectedStatus: 200, TimeoutSec: 4,
	})
	if result.Status != model.MonitorStatusDegraded || result.CertDaysLeft < 2 || result.CertDaysLeft > 3 ||
		!strings.Contains(result.Error, "证书") {
		t.Fatalf("expiring cert probe = %#v", result)
	}
}

func TestTCPProbe(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	defer listener.Close()
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	result := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindTCP, Target: address, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusUp || result.CertDaysLeft != -1 || result.LatencyMs < 0 {
		t.Fatalf("tcp up probe = %#v", result)
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddress := closed.Addr().String()
	_ = closed.Close()
	result = service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindTCP, Target: closedAddress, TimeoutSec: 2,
	})
	if result.Status != model.MonitorStatusDown || result.Error == "" {
		t.Fatalf("tcp down probe = %#v", result)
	}
}

func TestSystemdProbeLocalRemoteAndValidation(t *testing.T) {
	service, _ := newTestService(t, false)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	service.nowFunc = func() time.Time { return now }

	// 非法 unit 名称在创建阶段与探测阶段都必须拒绝，防注入。
	if _, err := service.CreateMonitor(ctx, MonitorInput{
		Name: "bad", Kind: model.MonitorKindSystemd, Target: "miniflux.service; rm -rf /",
		IntervalSec: 60, TimeoutSec: 8, Enabled: true,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid unit validation err = %v", err)
	}
	invalid := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindSystemd, Target: "foo$(id)", TimeoutSec: 8,
	})
	if invalid.Status != model.MonitorStatusDown {
		t.Fatalf("invalid unit probe = %#v", invalid)
	}

	// 本机 systemd（非 mock）：固定参数数组调用 systemctl 桩。
	service.systemctl = func(_ context.Context, unit string) (string, error) {
		if unit == "miniflux.service" {
			return "active", nil
		}
		return "failed", errors.New("exit status 3")
	}
	localUp := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindSystemd, Target: "miniflux.service", TimeoutSec: 8,
	})
	if localUp.Status != model.MonitorStatusUp {
		t.Fatalf("local systemd up = %#v", localUp)
	}
	localDown := service.probe(ctx, model.ServiceMonitor{
		Kind: model.MonitorKindSystemd, Target: "broken.service", TimeoutSec: 8,
	})
	if localDown.Status != model.MonitorStatusDown || !strings.Contains(localDown.Error, "failed") {
		t.Fatalf("local systemd down = %#v", localDown)
	}

	// 远程 systemd：读取内存快照中的 systemdUnits；离线时降级为 down。
	server, token, err := service.CreateServer(ctx, ServerInput{Name: "edge-tokyo"})
	if err != nil {
		t.Fatal(err)
	}
	remote := model.ServiceMonitor{
		ServerID: server.ID, Kind: model.MonitorKindSystemd, Target: "tg-bot.service", TimeoutSec: 8,
	}
	offline := service.probe(ctx, remote)
	if offline.Status != model.MonitorStatusDown || offline.Error != "服务器离线" {
		t.Fatalf("offline remote probe = %#v", offline)
	}
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		SystemdUnits: map[string]string{"tg-bot.service": "active"},
	}); err != nil {
		t.Fatal(err)
	}
	if result := service.probe(ctx, remote); result.Status != model.MonitorStatusUp {
		t.Fatalf("remote active probe = %#v", result)
	}
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		SystemdUnits: map[string]string{"tg-bot.service": "failed"},
	}); err != nil {
		t.Fatal(err)
	}
	if result := service.probe(ctx, remote); result.Status != model.MonitorStatusDown {
		t.Fatalf("remote failed probe = %#v", result)
	}
	now = now.Add(60 * time.Second)
	if result := service.probe(ctx, remote); result.Status != model.MonitorStatusDown || result.Error != "服务器离线" {
		t.Fatalf("remote stale probe = %#v", result)
	}
}

func TestProbeSchedulerConcurrencyLimit(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	for index := 0; index < 8; index++ {
		if _, err := service.CreateMonitor(ctx, MonitorInput{
			Name: "svc", Kind: model.MonitorKindSystemd, Target: "unit-" + string(rune('a'+index)) + ".service",
			IntervalSec: 60, TimeoutSec: 8, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var active, maxActive, total atomic.Int32
	service.probeFn = func(_ context.Context, _ model.ServiceMonitor) ProbeResult {
		current := active.Add(1)
		for {
			previous := maxActive.Load()
			if current <= previous || maxActive.CompareAndSwap(previous, current) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		active.Add(-1)
		total.Add(1)
		return ProbeResult{Status: model.MonitorStatusUp, CertDaysLeft: -1}
	}
	service.scanProbes()
	service.scanProbes()
	service.wg.Wait()
	if maxActive.Load() > MaxProbeConcurrency {
		t.Fatalf("max concurrent probes = %d, want <= %d", maxActive.Load(), MaxProbeConcurrency)
	}
	if total.Load() < MaxProbeConcurrency {
		t.Fatalf("expected at least %d probes launched, got %d", MaxProbeConcurrency, total.Load())
	}
	// 下一轮扫描补齐因并发上限被跳过的监控项。
	service.scanProbes()
	service.wg.Wait()
	monitors, err := service.store.ListServiceMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range monitors {
		if item.LastStatus != model.MonitorStatusUp {
			t.Fatalf("monitor %s not checked: %#v", item.Name, item)
		}
	}
}

func TestManualCheckUpdatesMonitorResult(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	created, err := service.CreateMonitor(ctx, MonitorInput{
		Name: "Web API", Kind: model.MonitorKindHTTP, Target: server.URL,
		ExpectedStatus: 0, IntervalSec: 60, TimeoutSec: 4, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.CheckMonitor(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.LastStatus != model.MonitorStatusUp || view.LastHTTPCode != 204 || view.LastCheckedAt == 0 {
		t.Fatalf("manual check view = %#v", view)
	}
}

func TestFleetAlertsForMonitorCertOfflineRecoveryAndTraffic(t *testing.T) {
	service, store := newTestService(t, true)
	ctx := context.Background()

	var mu sync.Mutex
	var events []map[string]any
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var doc map[string]any
		_ = json.NewDecoder(r.Body).Decode(&doc)
		mu.Lock()
		events = append(events, doc)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	notifier := notify.NewService(store, "2.0.0")
	t.Cleanup(notifier.Close)
	if _, err := notifier.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, CooldownMinutes: 10, WebhookEnabled: true, WebhookURL: hook.URL,
		Events: model.AlertEventSettings{
			MonitorDown: true, CertExpiring: true, ServerOffline: true, TrafficQuota: true, OutboundFailure: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	notifier.Start()
	service.SetNotifier(notifier)

	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	service.nowFunc = func() time.Time { return now }
	service.startedAt = now

	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(events)
	}
	waitCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if count() >= want {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d alerts, got %d", want, count())
	}

	// 1. Monitor down -> recovery + cert expiring -> renewed
	mon, err := service.CreateMonitor(ctx, MonitorInput{
		Name: "Web API", Kind: model.MonitorKindHTTP, Target: "https://shop.example.com",
		ExpectedStatus: 200, IntervalSec: 60, TimeoutSec: 4, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.recordProbeResult(ctx, mon, ProbeResult{Status: model.MonitorStatusDown, CertDaysLeft: -1, Error: "HTTP 502"}); err != nil {
		t.Fatal(err)
	}
	waitCount(1)
	if err := service.recordProbeResult(ctx, mon, ProbeResult{Status: model.MonitorStatusDegraded, CertDaysLeft: 5, LatencyMs: 42}); err != nil {
		t.Fatal(err)
	}
	waitCount(3) // monitor recovery + cert expiring warning
	if err := service.recordProbeResult(ctx, mon, ProbeResult{Status: model.MonitorStatusUp, CertDaysLeft: 60, LatencyMs: 38}); err != nil {
		t.Fatal(err)
	}
	waitCount(4) // cert renewed recovery

	// 2. Server waiting -> no offline alert; active -> offline -> recovery + traffic quota 80%
	server, token, err := service.CreateServer(ctx, ServerInput{
		Name: "edge-tokyo", Host: "203.0.113.10", ResetDay: 1, QuotaBytes: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	service.checkServerHealth()
	time.Sleep(40 * time.Millisecond)
	if count() != 4 {
		t.Fatalf("waiting server must not trigger offline alert, got %d", count())
	}
	// First report starts at 0 baseline, second report pushes traffic over 80%.
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		Hostname: "edge-tokyo", Network: model.AgentNetwork{Interface: "ens5", RXBytes: 100, TXBytes: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		Hostname: "edge-tokyo", Network: model.AgentNetwork{Interface: "ens5", RXBytes: 500, TXBytes: 350},
	}); err != nil {
		t.Fatal(err)
	}
	waitCount(5) // traffic quota 80%

	// Advance past OnlineTimeout -> offline alert -> report recovery
	now = now.Add(OnlineTimeout + 10*time.Second)
	service.checkServerHealth()
	waitCount(6)
	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		Hostname: "edge-tokyo", Network: model.AgentNetwork{Interface: "ens5", RXBytes: 500, TXBytes: 350},
	}); err != nil {
		t.Fatal(err)
	}
	waitCount(7)

	// Cleanup clears keys without panic.
	if err := service.DeleteServer(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
}

func TestProviderFieldsLocalMetaAndHardwareReport(t *testing.T) {
	service, _ := newTestService(t, true)
	ctx := context.Background()
	service.nowFunc = func() time.Time { return time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC) }

	if _, _, err := service.CreateServer(ctx, ServerInput{
		Name: "bad-url-box", Provider: "AWS", ProviderURL: "javascript:alert(1)",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for javascript URL, got %v", err)
	}
	if _, _, err := service.CreateServer(ctx, ServerInput{
		Name: "bad-scheme-box", Provider: "AWS", ProviderURL: "ftp://example.com",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for ftp URL, got %v", err)
	}

	server, token, err := service.CreateServer(ctx, ServerInput{
		Name: "edge-sydney", Role: "Edge", CountryCode: "AU", Host: "198.51.100.20",
		Provider: "AWS Lightsail", ProviderURL: "https://lightsail.aws.amazon.com/ls/webapp/home/instances",
		ResetDay: 1, QuotaBytes: 3 << 40, ExpiresAt: "2027-06-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if server.Provider != "AWS Lightsail" || server.ProviderURL != "https://lightsail.aws.amazon.com/ls/webapp/home/instances" {
		t.Fatalf("created server provider fields = (%q, %q)", server.Provider, server.ProviderURL)
	}

	if _, _, err := service.HandleReport(ctx, token, model.AgentReport{
		Hostname: "edge-sydney-01", OS: "Ubuntu 24.04 LTS", Arch: "amd64", Kernel: "6.8.0-1024-aws",
		CPUModel: "Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz", CPUCores: 2,
		Virtualization: "aws-ec2", IPv4: "198.51.100.20", IPv6: "2001:db8::1",
		AgentVersion: "2.1.0", UptimeSeconds: 7200,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := service.UpdateLocalMeta(ctx, LocalMetaInput{
		Provider: "ExampleCloud", ProviderURL: "javascript:void(0)",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for local javascript URL, got %v", err)
	}
	local, err := service.UpdateLocalMeta(ctx, LocalMetaInput{
		Provider: "ExampleCloud", ProviderURL: "https://cloud.example.com/client",
		ExpiresAt: "2027-02-01", Notes: "Primary Hub",
	})
	if err != nil {
		t.Fatal(err)
	}
	if local.Provider != "ExampleCloud" || local.ProviderURL != "https://cloud.example.com/client" ||
		local.ExpiresAt != "2027-02-01" || local.DaysUntilExpiry == nil || *local.DaysUntilExpiry != 30 {
		t.Fatalf("updated local summary = %#v", local)
	}

	overview, err := service.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if overview.Local.Provider != "ExampleCloud" || overview.Local.ProviderURL != "https://cloud.example.com/client" {
		t.Fatalf("overview local meta = %#v", overview.Local)
	}
	if len(overview.Servers) != 1 || overview.Servers[0].Runtime == nil {
		t.Fatalf("overview servers = %#v", overview.Servers)
	}
	rt := overview.Servers[0].Runtime
	if rt.CPUModel != "Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz" || rt.CPUCores != 2 ||
		rt.Virtualization != "aws-ec2" || rt.IPv4 != "198.51.100.20" || rt.IPv6 != "2001:db8::1" {
		t.Fatalf("runtime hardware fields = %#v", rt)
	}
}

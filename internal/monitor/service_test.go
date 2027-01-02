package monitor

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/engine"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/notify"
	"github.com/Suparluxi/j-ui/internal/secure"
)

func TestMetricParsers(t *testing.T) {
	cpu, err := parseCPU("cpu  100 20 30 400 50 6 7 8 0 0")
	if err != nil {
		t.Fatal(err)
	}
	if cpu.total != 621 || cpu.idle != 450 {
		t.Fatalf("CPU = %#v", cpu)
	}
	memory, err := parseMemory("MemTotal: 1000 kB\nMemAvailable: 250 kB\n")
	if err != nil {
		t.Fatal(err)
	}
	if memory.Total != 1024000 || memory.Used != 768000 || memory.Percent != 75 {
		t.Fatalf("memory = %#v", memory)
	}
	devSample := "Inter-| Receive | Transmit\n" +
		" lo: 100 0 0 0 0 0 0 0 200 0 0 0 0 0 0 0\n" +
		"docker0: 999 0 0 0 0 0 0 0 888 0 0 0 0 0 0 0\n" +
		"tun0: 777 0 0 0 0 0 0 0 666 0 0 0 0 0 0 0\n" +
		"eth0: 1000 0 0 0 0 0 0 0 3000 0 0 0 0 0 0 0\n" +
		"eth1: 2000 0 0 0 0 0 0 0 4000 0 0 0 0 0 0 0\n"
	rx, tx, err := parseNetwork(devSample)
	if err != nil {
		t.Fatal(err)
	}
	if rx != 3000 || tx != 7000 {
		t.Fatalf("network totals (ignoring virtual ifaces) = %d, %d", rx, tx)
	}
	iface, rx0, tx0, err := parseNetworkForInterface(devSample, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	if iface != "eth0" || rx0 != 1000 || tx0 != 3000 {
		t.Fatalf("preferred interface = %q %d %d", iface, rx0, tx0)
	}
}

func TestParseDefaultRouteInterface(t *testing.T) {
	routeTable := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"eth1\t003CA8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"eth0\t00000000\t01606D52\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"tun0\t00000000\t00000000\t0003\t0\t0\t10\t00000000\t0\t0\t0\n"
	if got := parseDefaultRouteInterface(routeTable); got != "eth0" {
		t.Fatalf("default route interface = %q, want eth0", got)
	}
}

func TestPersistentTrafficSurvivesRebootCalibrationAndCycleReset(t *testing.T) {
	sealer, err := secure.NewSealer(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.Open(filepath.Join(t.TempDir(), "j-ui.db"), sealer)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	var curRX, curTX uint64 = 1000, 2000

	svc := NewService(store, &engine.Mock{})
	svc.nowFunc = func() time.Time { return now }
	svc.readNetFunc = func() (string, uint64, uint64, error) { return "eth0", curRX, curTX, nil }

	// Initial sample seeds cycle from current boot counters (1000 + 2000 = 3000).
	if err := svc.SampleTraffic(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Traffic increases by +500 RX / +700 TX.
	curRX, curTX = 1500, 2700
	if err := svc.SampleTraffic(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Simulated VPS reboot: kernel counters drop below last saved values.
	curRX, curTX = 300, 400
	if err := svc.SampleTraffic(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Reopen service from SQLite (simulating j-ui restart) and check totals persisted.
	svc2 := NewService(store, &engine.Mock{})
	svc2.nowFunc = func() time.Time { return now }
	svc2.readNetFunc = func() (string, uint64, uint64, error) { return "eth0", curRX, curTX, nil }
	snap, err := svc2.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Network.Interface != "eth0" || snap.Network.CycleRxBytes != 1800 || snap.Network.CycleTxBytes != 3100 || snap.Network.CycleUsedBytes != 4900 {
		t.Fatalf("unexpected post-reboot traffic snapshot: %#v", snap.Network)
	}

	// Calibrate current cycle to 10_000 bytes with resetDay=15 and quota=100_000.
	calibrated := uint64(10_000)
	if _, err := svc2.UpdateTrafficSettings(context.Background(), model.TrafficSettings{
		ResetDay:    15,
		BillingMode: model.TrafficBillingBidirectional,
		QuotaBytes:  100_000,
	}, &calibrated); err != nil {
		t.Fatal(err)
	}
	curRX, curTX = 350, 450 // +50 RX, +50 TX after calibration
	snap, err = svc2.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Network.CycleUsedBytes != 10_100 || snap.Network.CycleQuotaBytes != 100_000 || snap.Network.ResetDay != 15 || snap.Network.CycleStart != "2026-12-15" {
		t.Fatalf("unexpected calibrated snapshot: %#v", snap.Network)
	}

	// Advance into next billing cycle (2027-01-16) and verify cycle + old calibration reset.
	now = time.Date(2027, 1, 16, 0, 0, 0, 0, time.UTC)
	curRX, curTX = 400, 500 // +50 RX, +50 TX in new cycle
	svc2.InvalidateCache()
	snap, err = svc2.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Network.CycleStart != "2027-01-15" || snap.Network.CycleUsedBytes != 100 || snap.Network.CalibrationBytes != 0 {
		t.Fatalf("new billing cycle did not reset cleanly: %#v", snap.Network)
	}
}

func TestSelectAddressesPrefersPublicInterfaces(t *testing.T) {
	ipv4, ipv6 := selectAddresses([]net.IP{
		net.ParseIP("127.0.0.1"),
		net.ParseIP("10.0.0.8"),
		net.ParseIP("203.0.113.7"),
		net.ParseIP("fd00::8"),
		net.ParseIP("2001:db8::7"),
	})
	if ipv4 != "203.0.113.7" || ipv6 != "2001:db8::7" {
		t.Fatalf("addresses = %q, %q", ipv4, ipv6)
	}
}

func TestSOCKS5MonitoringOnlyChecksFixedTCPListener(t *testing.T) {
	listeners := nodeListeners(model.Node{
		Protocol: model.ProtocolSOCKS5, Listen: "127.0.0.1", Port: 1080,
	})
	if len(listeners) != 1 || listeners[0].Network != "tcp" {
		t.Fatalf("SOCKS5 listeners = %#v", listeners)
	}
}

func TestRateDeltasAndCounterReset(t *testing.T) {
	cpu, upload, download := calculateRates(
		cpuTimes{total: 1200, idle: 700}, cpuTimes{total: 1000, idle: 600},
		5000, 3000, 9000, 5000, 2,
	)
	if math.Abs(cpu-50) > 0.001 || upload != 1000 || download != 2000 {
		t.Fatalf("rates = %.2f, %d, %d", cpu, upload, download)
	}
	cpu, upload, download = calculateRates(
		cpuTimes{total: 10, idle: 5}, cpuTimes{total: 1000, idle: 600},
		10, 3000, 20, 5000, 2,
	)
	if cpu != 0 || upload != 0 || download != 0 {
		t.Fatalf("counter reset underflowed: %.2f, %d, %d", cpu, upload, download)
	}
}

func TestSampleTrafficTriggersQuotaAlerts(t *testing.T) {
	sealer, err := secure.NewSealer(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.Open(filepath.Join(t.TempDir(), "j-ui.db"), sealer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	var mu sync.Mutex
	var events []map[string]any
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var doc map[string]any
		_ = json.Unmarshal(raw, &doc)
		mu.Lock()
		events = append(events, doc)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	ctx := context.Background()
	notifier := notify.NewService(store, "2.0.0")
	t.Cleanup(notifier.Close)
	if _, err := notifier.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, CooldownMinutes: 10, WebhookEnabled: true, WebhookURL: hook.URL,
		Events: model.AlertEventSettings{TrafficQuota: true},
	}); err != nil {
		t.Fatal(err)
	}
	notifier.Start()

	svc := NewService(store, &engine.Mock{})
	svc.SetNotifier(notifier)
	svc.nowFunc = func() time.Time { return time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC) }
	rx, tx := uint64(0), uint64(0)
	svc.readNetFunc = func() (string, uint64, uint64, error) { return "eth0", rx, tx, nil }
	if _, err := svc.UpdateTrafficSettings(ctx, model.TrafficSettings{
		ResetDay: 1, BillingMode: model.TrafficBillingBidirectional, QuotaBytes: 1000,
	}, nil); err != nil {
		t.Fatal(err)
	}

	rx, tx = 450, 400 // 85%
	if err := svc.SampleTraffic(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(events) != 1 || events[0]["event"] != notify.CategoryTrafficQuota || events[0]["level"] != string(notify.LevelWarning) {
		mu.Unlock()
		t.Fatalf("expected 1 warning traffic alert, got %#v", events)
	}
	mu.Unlock()

	rx, tx = 500, 480 // 98%
	if err := svc.SampleTraffic(ctx); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(events) != 2 || events[1]["level"] != string(notify.LevelCritical) {
		mu.Unlock()
		t.Fatalf("expected critical traffic alert, got %#v", events)
	}
	mu.Unlock()
}

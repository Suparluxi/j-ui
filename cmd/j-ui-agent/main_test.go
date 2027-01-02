package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseCPU(t *testing.T) {
	times, err := parseCPU("cpu  100 0 50 1000 20 0 5 0 0 0")
	if err != nil {
		t.Fatal(err)
	}
	if times.total != 1175 || times.idle != 1020 {
		t.Fatalf("cpu times = %+v, want total=1175 idle=1020", times)
	}
	if _, err := parseCPU("cpu0 1 2 3"); err == nil {
		t.Fatal("expected error for non-aggregate cpu line")
	}
}

func TestParseMemory(t *testing.T) {
	data := "MemTotal:        2048000 kB\nMemFree:          512000 kB\nMemAvailable:    1024000 kB\n"
	memory, err := parseMemory(data)
	if err != nil {
		t.Fatal(err)
	}
	if memory.TotalBytes != 2048000*1024 || memory.UsedBytes != 1024000*1024 ||
		math.Abs(memory.Percent-50) > 0.001 {
		t.Fatalf("memory = %+v", memory)
	}
	if _, err := parseMemory("MemTotal: 100 kB\nMemAvailable: 200 kB\n"); err == nil {
		t.Fatal("expected error when available exceeds total")
	}
}

func TestParseDefaultRouteInterface(t *testing.T) {
	route := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
docker0	00000000	00000000	0001	0	0	0	00000000	0	0	0
eth0	00000000	0100000A	0003	0	0	100	00000000	0	0	0
ens5	00000000	0100A8C0	0003	0	0	50	00000000	0	0	0
ens5	0000A8C0	00000000	0001	0	0	0	00FFFFFF	0	0	0
`
	if got := parseDefaultRouteInterface(route); got != "ens5" {
		t.Fatalf("default route interface = %q, want ens5", got)
	}
	if got := parseDefaultRouteInterface("Iface\tDestination\n"); got != "" {
		t.Fatalf("empty route table = %q", got)
	}
}

func TestParseNetworkForInterface(t *testing.T) {
	data := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 1 0 0 0 0 0 0 1000 1 0 0 0 0 0 0
  eth0: 123456 10 0 0 0 0 0 0 654321 20 0 0 0 0 0 0
docker0: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0
`
	name, rx, tx, err := parseNetworkForInterface(data, "eth0")
	if err != nil {
		t.Fatal(err)
	}
	if name != "eth0" || rx != 123456 || tx != 654321 {
		t.Fatalf("network = %s %d %d", name, rx, tx)
	}
	name, rx, tx, err = parseNetworkForInterface(data, "ens5")
	if err != nil {
		t.Fatal(err)
	}
	if name != "eth0" || rx != 123456 || tx != 654321 {
		t.Fatalf("fallback network = %s %d %d", name, rx, tx)
	}
}

func TestParseOSReleaseUptimeAndLoadavg(t *testing.T) {
	osRelease := "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\n"
	if got := parseOSRelease(osRelease); got != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("os release = %q", got)
	}
	if got := parseOSRelease("ID=unknown\n"); got != "Linux" {
		t.Fatalf("fallback os release = %q", got)
	}
	if got := parseUptime("12345.67 999.00\n"); got != 12345 {
		t.Fatalf("uptime = %d", got)
	}
	load, err := parseLoadavg("0.15 0.42 0.31 2/300 12345\n")
	if err != nil || len(load) != 3 || load[0] != 0.15 || load[2] != 0.31 {
		t.Fatalf("loadavg = %v err=%v", load, err)
	}
}

func TestBackoffDelay(t *testing.T) {
	cases := []struct {
		failures int
		normal   time.Duration
		want     time.Duration
	}{
		{1, 15 * time.Second, 15 * time.Second},
		{2, 15 * time.Second, 30 * time.Second},
		{3, 15 * time.Second, 60 * time.Second},
		{4, 15 * time.Second, 60 * time.Second},
		{10, 15 * time.Second, 60 * time.Second},
		{1, 5 * time.Second, 5 * time.Second},
		{2, 5 * time.Second, 10 * time.Second},
		{4, 5 * time.Second, 40 * time.Second},
		{5, 5 * time.Second, 60 * time.Second},
		{2, 120 * time.Second, 60 * time.Second},
	}
	for _, item := range cases {
		if got := backoffDelay(item.failures, item.normal); got != item.want {
			t.Fatalf("backoffDelay(%d, %s) = %s, want %s", item.failures, item.normal, got, item.want)
		}
	}
}

func TestSanitizeWatchUnits(t *testing.T) {
	input := []string{"card-shop.service", "card-shop.service", "bad;unit", "tg-bot.service", ""}
	cleaned := sanitizeWatchUnits(input)
	if len(cleaned) != 2 || cleaned[0] != "card-shop.service" || cleaned[1] != "tg-bot.service" {
		t.Fatalf("sanitized units = %v", cleaned)
	}
	many := make([]string, 0, 30)
	for index := 0; index < 30; index++ {
		many = append(many, "unit-"+string(rune('a'+index))+".service")
	}
	if cleaned := sanitizeWatchUnits(many); len(cleaned) != maxWatchUnits {
		t.Fatalf("watch unit cap = %d, want %d", len(cleaned), maxWatchUnits)
	}
}

func TestCollectSystemdUnits(t *testing.T) {
	var active, maxActive atomic.Int32
	run := func(_ context.Context, unit string) (string, error) {
		current := active.Add(1)
		for {
			previous := maxActive.Load()
			if current <= previous || maxActive.CompareAndSwap(previous, current) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		active.Add(-1)
		if unit == "tg-bot.service" {
			return "active\n", nil
		}
		return "failed\n", errors.New("exit status 3")
	}
	units := collectSystemdUnits(context.Background(), []string{
		"card-shop.service", "tg-bot.service", "bad;unit", "unit-a.service", "unit-b.service", "unit-c.service",
	}, run)
	if len(units) != 5 {
		t.Fatalf("systemd units = %v", units)
	}
	if units["tg-bot.service"] != "active" || units["card-shop.service"] != "failed" {
		t.Fatalf("systemd unit states = %v", units)
	}
	if _, ok := units["bad;unit"]; ok {
		t.Fatal("invalid unit name must be skipped")
	}
	if maxActive.Load() > 4 {
		t.Fatalf("systemd unit concurrency = %d, want <= 4", maxActive.Load())
	}
}

func TestCollectorCollectsProcFiles(t *testing.T) {
	files := map[string]string{
		"/etc/os-release":            "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\n",
		"/proc/sys/kernel/osrelease": "6.1.0-test\n",
		"/proc/uptime":               "86400.5 100.0\n",
		"/proc/stat":                 "cpu  100 0 50 1000 20 0 0 0 0 0\n",
		"/proc/loadavg":              "0.10 0.20 0.30 1/100 123\n",
		"/proc/meminfo":              "MemTotal: 1048576 kB\nMemAvailable: 524288 kB\n",
		"/proc/net/route":            "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\nens5\t00000000\t0100A8C0\t0003\t0\t0\t50\t00000000\t0\t0\t0\n",
		"/proc/net/dev": "Inter-| Receive | Transmit\n face |bytes\n" +
			"  ens5: 1000 1 0 0 0 0 0 0 400 1 0 0 0 0 0 0\n",
	}
	c := &collector{
		readFileFunc: func(path string) ([]byte, error) {
			if value, ok := files[path]; ok {
				return []byte(value), nil
			}
			return nil, errors.New("not found")
		},
		systemctlFn: func(_ context.Context, unit string) (string, error) {
			if unit == "tg-bot.service" {
				return "active", nil
			}
			return "inactive", nil
		},
		watchUnits: []string{"tg-bot.service"},
	}
	first := c.collect(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if first.OS != "Debian GNU/Linux 12 (bookworm)" || first.Kernel != "6.1.0-test" ||
		first.UptimeSeconds != 86400 || first.AgentVersion != Version {
		t.Fatalf("first report basic fields = %+v", first)
	}
	if first.Memory.TotalBytes != 1048576*1024 || math.Abs(first.Memory.Percent-50) > 0.001 {
		t.Fatalf("first report memory = %+v", first.Memory)
	}
	if first.Network.Interface != "ens5" || first.Network.RXBytes != 1000 || first.Network.TXBytes != 400 {
		t.Fatalf("first report network = %+v", first.Network)
	}
	if first.SystemdUnits["tg-bot.service"] != "active" {
		t.Fatalf("first report systemd = %v", first.SystemdUnits)
	}

	files["/proc/stat"] = "cpu  200 0 100 1400 40 0 0 0 0 0\n"
	files["/proc/net/dev"] = "Inter-| Receive | Transmit\n face |bytes\n" +
		"  ens5: 3000 1 0 0 0 0 0 0 1400 1 0 0 0 0 0 0\n"
	second := c.collect(time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC))
	if math.Abs(second.CPUPercent-150.0/570.0*100) > 0.01 {
		t.Fatalf("second report cpuPercent = %f", second.CPUPercent)
	}
	if second.Network.RXBytesPerSecond != 200 || second.Network.TXBytesPerSecond != 100 {
		t.Fatalf("second report network rates = %+v", second.Network)
	}
}

func TestSendReport(t *testing.T) {
	var authorized atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/report" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		authorized.Store(r.Header.Get("Authorization") == "Bearer secret-token")
		var payload report
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"nextIntervalSec":20,"watchUnits":["card-shop.service"]}`))
	}))
	defer server.Close()

	instance := &agent{
		cfg:    config{hubURL: server.URL, token: "secret-token", interval: 15 * time.Second},
		client: server.Client(),
		out:    &strings.Builder{},
	}
	response, err := instance.send(context.Background(), report{Hostname: "edge-tokyo"})
	if err != nil {
		t.Fatal(err)
	}
	if !authorized.Load() {
		t.Fatal("agent report did not send Bearer token")
	}
	if !response.OK || response.NextIntervalSec != 20 || len(response.WatchUnits) != 1 {
		t.Fatalf("response = %+v", response)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer failing.Close()
	instance.cfg.hubURL = failing.URL
	if _, err := instance.send(context.Background(), report{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("unauthorized report err = %v", err)
	}
}

func TestParseCPUInfoAndDetectVirtualization(t *testing.T) {
	cpuinfo := "processor\t: 0\nmodel name\t: Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz\n\nprocessor\t: 1\nmodel name\t: Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz\n"
	model, cores := parseCPUInfo(cpuinfo, 1)
	if model != "Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz" || cores != 2 {
		t.Fatalf("parseCPUInfo = (%q, %d)", model, cores)
	}

	if got := detectVirtualization("6.8.0-1024-aws", "", "Amazon EC2", ""); got != "aws-ec2" {
		t.Fatalf("aws-ec2 virtualization = %q", got)
	}
	if got := detectVirtualization("6.8.0", "", "QEMU", "Standard PC (i440FX + PIIX, 1996)"); got != "qemu" {
		t.Fatalf("qemu virtualization = %q", got)
	}
	if got := detectVirtualization("6.8.0", "0::/docker/abcdef\n", "", ""); got != "docker" {
		t.Fatalf("docker virtualization = %q", got)
	}
}

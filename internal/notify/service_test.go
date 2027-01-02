package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/secure"
)

func newTestService(t *testing.T) (*Service, *database.Store) {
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
	svc := NewService(store, "2.0.0")
	t.Cleanup(svc.Close)
	return svc, store
}

func waitFor(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestSettingsEncryptionRetentionAndValidation(t *testing.T) {
	svc, store := newTestService(t)
	ctx := context.Background()

	defaults, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Enabled || defaults.CooldownMinutes != DefaultCooldownMinutes || !defaults.Events.MonitorDown {
		t.Fatalf("unexpected defaults: %#v", defaults)
	}

	// Reject enabling Telegram without credentials.
	_, err = svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, TelegramEnabled: true, CooldownMinutes: 10,
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error, got %v", err)
	}

	// Reject non-HTTP webhook URL.
	_, err = svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, WebhookEnabled: true, WebhookURL: "ftp://example.com/hook", CooldownMinutes: 10,
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("expected webhook validation error, got %v", err)
	}

	const rawToken = "123456:SECRET_BOT_TOKEN_DO_NOT_LEAK"
	const rawSecret = "whsec_SUPER_SECRET_KEY"
	saved, err := svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled:          true,
		CooldownMinutes:  5,
		TelegramEnabled:  true,
		TelegramBotToken: rawToken,
		TelegramChatID:   "99887766",
		WebhookEnabled:   true,
		WebhookURL:       "https://hooks.example.com/jui",
		WebhookSecret:    rawSecret,
		Events: model.AlertEventSettings{
			MonitorDown: true, CertExpiring: true, ServerOffline: true, TrafficQuota: true, OutboundFailure: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HasBotToken || !saved.HasWebhookSecret {
		t.Fatalf("expected has* flags true: %#v", saved)
	}
	encodedView, _ := json.Marshal(saved)
	if strings.Contains(string(encodedView), rawToken) || strings.Contains(string(encodedView), rawSecret) {
		t.Fatalf("view leaked secrets: %s", encodedView)
	}

	// Database stores ciphertext, never plaintext.
	rawDBValue, err := store.Setting(ctx, AlertSettingsKey)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawDBValue, rawToken) || strings.Contains(rawDBValue, rawSecret) {
		t.Fatal("alert settings stored plaintext secrets in SQLite")
	}

	// Updating with empty secret fields retains existing secrets.
	retained, err := svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, CooldownMinutes: 15, TelegramEnabled: true, TelegramChatID: "99887766",
		WebhookEnabled: true, WebhookURL: "https://hooks.example.com/jui",
		Events: saved.Events,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !retained.HasBotToken || !retained.HasWebhookSecret || retained.CooldownMinutes != 15 {
		t.Fatalf("expected secrets retained: %#v", retained)
	}

	// Clear secrets explicitly.
	cleared, err := svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: false, CooldownMinutes: 10, ClearBotToken: true, ClearWebhookSecret: true, Events: saved.Events,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.HasBotToken || cleared.HasWebhookSecret {
		t.Fatalf("expected secrets cleared: %#v", cleared)
	}
}

func TestTelegramAndWebhookDeliverySecurity(t *testing.T) {
	svc, store := newTestService(t)
	ctx := context.Background()
	_ = store.SetSetting(ctx, "server_name", "SG-Hub")

	const botToken = "999111:ULTRA_PRIVATE_BOT_TOKEN"
	const webhookSecret = "whsec_hmac_key"

	var mu sync.Mutex
	var tgPath string
	var tgBody map[string]any
	var hookBody []byte
	var hookEvent, hookSig string

	tgServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		tgPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &tgBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tgServer.Close()

	hookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hookBody, _ = io.ReadAll(r.Body)
		hookEvent = r.Header.Get("X-JUI-Event")
		hookSig = r.Header.Get("X-JUI-Signature-256")
		w.WriteHeader(http.StatusOK)
	}))
	defer hookServer.Close()

	svc.telegramAPIBase = tgServer.URL
	_, err := svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled:          false, // Test() must work even when master toggle is false
		CooldownMinutes:  10,
		TelegramEnabled:  true,
		TelegramBotToken: botToken,
		TelegramChatID:   "-10012345",
		WebhookEnabled:   true,
		WebhookURL:       hookServer.URL + "/alert",
		WebhookSecret:    webhookSecret,
		Events:           defaultConfig().Events,
	})
	if err != nil {
		t.Fatal(err)
	}

	results, err := svc.Test(ctx, "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || !results[0].OK || !results[1].OK {
		t.Fatalf("unexpected test results: %#v", results)
	}

	mu.Lock()
	if tgPath != "/bot"+botToken+"/sendMessage" || tgBody["chat_id"] != "-10012345" {
		t.Fatalf("unexpected telegram request: path=%q body=%#v", tgPath, tgBody)
	}
	if hookEvent != CategoryTest {
		t.Fatalf("unexpected webhook event header: %q", hookEvent)
	}
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	_, _ = mac.Write(hookBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if hookSig != wantSig {
		t.Fatalf("webhook signature = %q, want %q", hookSig, wantSig)
	}
	mu.Unlock()

	// Telegram network failure must never leak botToken in error message.
	tgServer.Close()
	results, err = svc.Test(ctx, "telegram")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].OK || strings.Contains(results[0].Error, botToken) {
		t.Fatalf("telegram failure leaked token or succeeded: %#v", results)
	}

	// Webhook redirect must be rejected (ErrUseLastResponse -> 302 treated as error).
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/never", http.StatusFound)
	}))
	defer redirectServer.Close()
	_, err = svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: false, CooldownMinutes: 10, WebhookEnabled: true, WebhookURL: redirectServer.URL, Events: defaultConfig().Events,
	})
	if err != nil {
		t.Fatal(err)
	}
	results, err = svc.Test(ctx, "webhook")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].OK || !strings.Contains(results[0].Error, "302") {
		t.Fatalf("expected 302 redirect failure, got %#v", results)
	}
}

func TestDedupeCooldownEscalationRecoveryAndTrafficQuota(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	svc.nowFunc = func() time.Time { return now }

	var mu sync.Mutex
	var received []map[string]any
	hookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var doc map[string]any
		_ = json.Unmarshal(raw, &doc)
		mu.Lock()
		received = append(received, doc)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hookServer.Close()

	_, err := svc.UpdateSettings(ctx, model.AlertSettingsInput{
		Enabled: true, CooldownMinutes: 10, WebhookEnabled: true, WebhookURL: hookServer.URL, Events: defaultConfig().Events,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start()

	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(received)
	}

	// Recovery without active alert is suppressed.
	svc.Notify(Alert{Key: "monitor:1", Category: CategoryMonitorDown, Level: LevelRecovery, Title: "恢复"})
	time.Sleep(40 * time.Millisecond)
	if count() != 0 {
		t.Fatalf("expected 0 alerts for inactive recovery, got %d", count())
	}

	// Warning -> duplicate warning suppressed within cooldown -> critical escalation bypasses cooldown.
	svc.Notify(Alert{Key: "cert:1", Category: CategoryCertExpiring, Level: LevelWarning, Title: "证书剩 6 天"})
	waitFor(t, time.Second, func() bool { return count() == 1 })
	now = now.Add(2 * time.Minute)
	svc.Notify(Alert{Key: "cert:1", Category: CategoryCertExpiring, Level: LevelWarning, Title: "证书剩 6 天"})
	now = now.Add(12 * time.Hour) // Still < 24h cert cooldown
	svc.Notify(Alert{Key: "cert:1", Category: CategoryCertExpiring, Level: LevelWarning, Title: "证书剩 5 天"})
	time.Sleep(40 * time.Millisecond)
	if count() != 1 {
		t.Fatalf("expected cert warning deduped within 24h, got %d", count())
	}
	svc.Notify(Alert{Key: "cert:1", Category: CategoryCertExpiring, Level: LevelCritical, Title: "证书剩 1 天"})
	waitFor(t, time.Second, func() bool { return count() == 2 })

	// Recovery bypasses cooldown immediately.
	now = now.Add(10 * time.Second)
	svc.Notify(Alert{Key: "cert:1", Category: CategoryCertExpiring, Level: LevelRecovery, Title: "证书已续签"})
	waitFor(t, time.Second, func() bool { return count() == 3 })

	// Traffic quota fires once per threshold per cycle, resets on drop < 80%.
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-01-01", 820, 1000)
	waitFor(t, time.Second, func() bool { return count() == 4 })
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-01-01", 850, 1000)
	time.Sleep(40 * time.Millisecond)
	if count() != 4 {
		t.Fatalf("expected 80%% alert once per cycle, got %d", count())
	}
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-01-01", 960, 1000)
	waitFor(t, time.Second, func() bool { return count() == 5 })
	// New cycle resets threshold state.
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-02-01", 810, 1000)
	waitFor(t, time.Second, func() bool { return count() == 6 })
	// Drop below 80% clears state so crossing 80% again alerts.
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-02-01", 100, 1000)
	svc.EvaluateTrafficQuota("local", "SG-Hub", "2027-02-01", 820, 1000)
	waitFor(t, time.Second, func() bool { return count() == 7 })
}

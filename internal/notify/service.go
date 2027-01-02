// Package notify 实现 J-UI 轻量告警推送引擎（Telegram Bot 与签名 Webhook），
// 所有凭据经实例密钥加密存储，绝不写入日志或对外返回。
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/model"
)

const (
	AlertSettingsKey       = "alert_settings_enc"
	DefaultCooldownMinutes = 10
	MinCooldownMinutes     = 1
	MaxCooldownMinutes     = 1440
	DefaultTelegramAPIBase = "https://api.telegram.org"

	CategoryMonitorDown     = "monitor_down"
	CategoryCertExpiring    = "cert_expiring"
	CategoryServerOffline   = "server_offline"
	CategoryTrafficQuota    = "traffic_quota"
	CategoryOutboundFailure = "outbound_failure"
	CategoryTest            = "test"
)

type Level string

const (
	LevelCritical Level = "critical"
	LevelWarning  Level = "warning"
	LevelRecovery Level = "recovery"
	LevelInfo     Level = "info"
)

var ErrValidation = errors.New("alert validation failed")

func validationError(message string) error {
	return fmt.Errorf("%w: %s", ErrValidation, message)
}

type Alert struct {
	Key        string            `json:"key"`
	Category   string            `json:"category"`
	Level      Level             `json:"level"`
	Title      string            `json:"title"`
	Message    string            `json:"message"`
	Target     string            `json:"target,omitempty"`
	OccurredAt time.Time         `json:"occurredAt"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

type storedConfig struct {
	Enabled          bool                     `json:"enabled"`
	CooldownMinutes  int                      `json:"cooldownMinutes"`
	TelegramEnabled  bool                     `json:"telegramEnabled"`
	TelegramBotToken string                   `json:"telegramBotToken"`
	TelegramChatID   string                   `json:"telegramChatId"`
	WebhookEnabled   bool                     `json:"webhookEnabled"`
	WebhookURL       string                   `json:"webhookUrl"`
	WebhookSecret    string                   `json:"webhookSecret"`
	Events           model.AlertEventSettings `json:"events"`
}

func defaultConfig() storedConfig {
	return storedConfig{
		Enabled:         false,
		CooldownMinutes: DefaultCooldownMinutes,
		Events: model.AlertEventSettings{
			MonitorDown:     true,
			CertExpiring:    true,
			ServerOffline:   true,
			TrafficQuota:    true,
			OutboundFailure: true,
		},
	}
}

type Service struct {
	store           *database.Store
	version         string
	nowFunc         func() time.Time
	httpClient      *http.Client
	telegramAPIBase string

	mu              sync.Mutex
	cfg             storedConfig
	cfgLoaded       bool
	active          map[string]Level
	lastSent        map[string]time.Time
	firedTraffic    map[string]bool
	lastDeliveryAt  int64
	lastDeliveryErr string

	queue     chan Alert
	stopCh    chan struct{}
	doneCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	started   bool
}

func NewService(store *database.Store, version string) *Service {
	if strings.TrimSpace(version) == "" {
		version = "2.1.0"
	}
	return &Service{
		store:           store,
		version:         version,
		nowFunc:         time.Now,
		telegramAPIBase: DefaultTelegramAPIBase,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		cfg:          defaultConfig(),
		active:       make(map[string]Level),
		lastSent:     make(map[string]time.Time),
		firedTraffic: make(map[string]bool),
		queue:        make(chan Alert, 32),
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
}

// Start 启动单协程异步发送 worker；多次调用安全。
func (s *Service) Start() {
	s.startOnce.Do(func() {
		s.mu.Lock()
		s.started = true
		s.mu.Unlock()
		go func() {
			defer close(s.doneCh)
			for {
				select {
				case alert := <-s.queue:
					ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
					s.deliverAsync(ctx, alert)
					cancel()
				case <-s.stopCh:
					drainDeadline := time.NewTimer(2 * time.Second)
					defer drainDeadline.Stop()
					for {
						select {
						case alert := <-s.queue:
							ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
							s.deliverAsync(ctx, alert)
							cancel()
						case <-drainDeadline.C:
							return
						default:
							return
						}
					}
				}
			}
		}()
	})
}

// Close 停止后台发送协程并尝试在短超时内排空队列。
func (s *Service) Close() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		started := s.started
		s.mu.Unlock()
		close(s.stopCh)
		if !started {
			return
		}
		select {
		case <-s.doneCh:
		case <-time.After(3 * time.Second):
		}
	})
}

// Settings 返回对外脱敏的告警配置视图。
func (s *Service) Settings(ctx context.Context) (model.AlertSettingsView, error) {
	cfg, err := s.ensureConfig(ctx)
	if err != nil {
		return model.AlertSettingsView{}, err
	}
	s.mu.Lock()
	lastSentAt := s.lastDeliveryAt
	lastErr := s.lastDeliveryErr
	s.mu.Unlock()
	return viewFromConfig(cfg, lastSentAt, lastErr), nil
}

// UpdateSettings 校验并加密保存告警配置；留空密钥字段保留原值，需清空时传 clear*。
func (s *Service) UpdateSettings(ctx context.Context, input model.AlertSettingsInput) (model.AlertSettingsView, error) {
	existing, err := s.ensureConfig(ctx)
	if err != nil {
		return model.AlertSettingsView{}, err
	}
	cooldown := input.CooldownMinutes
	if cooldown == 0 {
		cooldown = DefaultCooldownMinutes
	}
	if cooldown < MinCooldownMinutes || cooldown > MaxCooldownMinutes {
		return model.AlertSettingsView{}, validationError("冷却时间必须在 1 到 1440 分钟之间")
	}

	chatID := strings.TrimSpace(input.TelegramChatID)
	if len([]rune(chatID)) > 64 || hasControl(chatID) {
		return model.AlertSettingsView{}, validationError("Telegram Chat ID 格式无效")
	}

	botToken := strings.TrimSpace(input.TelegramBotToken)
	if len(botToken) > 256 || hasControlOrSpace(botToken) {
		return model.AlertSettingsView{}, validationError("Telegram Bot Token 格式无效")
	}
	effectiveToken := existing.TelegramBotToken
	if input.ClearBotToken {
		effectiveToken = ""
	} else if botToken != "" {
		effectiveToken = botToken
	}

	webhookURL := strings.TrimSpace(input.WebhookURL)
	if len(webhookURL) > 512 || hasControl(webhookURL) {
		return model.AlertSettingsView{}, validationError("Webhook URL 格式无效")
	}
	if webhookURL != "" || (input.Enabled && input.WebhookEnabled) {
		parsed, parseErr := url.Parse(webhookURL)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return model.AlertSettingsView{}, validationError("Webhook URL 必须是有效的 http:// 或 https:// 地址")
		}
	}

	webhookSecret := strings.TrimSpace(input.WebhookSecret)
	if len(webhookSecret) > 256 || hasControl(webhookSecret) {
		return model.AlertSettingsView{}, validationError("Webhook 签名密钥格式无效")
	}
	effectiveSecret := existing.WebhookSecret
	if input.ClearWebhookSecret {
		effectiveSecret = ""
	} else if webhookSecret != "" {
		effectiveSecret = webhookSecret
	}

	if input.Enabled && input.TelegramEnabled {
		if effectiveToken == "" || chatID == "" {
			return model.AlertSettingsView{}, validationError("启用 Telegram 告警需填写 Bot Token 与 Chat ID")
		}
	}
	if input.Enabled && input.WebhookEnabled {
		if webhookURL == "" {
			return model.AlertSettingsView{}, validationError("启用 Webhook 告警需填写 Webhook URL")
		}
	}

	next := storedConfig{
		Enabled:          input.Enabled,
		CooldownMinutes:  cooldown,
		TelegramEnabled:  input.TelegramEnabled,
		TelegramBotToken: effectiveToken,
		TelegramChatID:   chatID,
		WebhookEnabled:   input.WebhookEnabled,
		WebhookURL:       webhookURL,
		WebhookSecret:    effectiveSecret,
		Events:           input.Events,
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return model.AlertSettingsView{}, err
	}
	if err := s.store.SetSecretSetting(ctx, AlertSettingsKey, encoded); err != nil {
		return model.AlertSettingsView{}, err
	}
	s.mu.Lock()
	s.cfg = next
	s.cfgLoaded = true
	lastSentAt := s.lastDeliveryAt
	lastErr := s.lastDeliveryErr
	s.mu.Unlock()
	return viewFromConfig(next, lastSentAt, lastErr), nil
}

// ClearKey 在删除服务器/监控/出口时清理其告警状态与流量阈值标记。
func (s *Service) ClearKey(key string) {
	if key == "" {
		return
	}
	prefix := key + ":"
	s.mu.Lock()
	delete(s.active, key)
	delete(s.lastSent, key)
	for trafficKey := range s.firedTraffic {
		if trafficKey == key || strings.HasPrefix(trafficKey, prefix) {
			delete(s.firedTraffic, trafficKey)
		}
	}
	s.mu.Unlock()
}

// Notify 执行开关过滤、去重冷却与恢复判定后非阻塞入队。
func (s *Service) Notify(alert Alert) {
	if alert.Key == "" || alert.Category == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	cfg, err := s.ensureConfig(ctx)
	cancel()
	if err != nil || !cfg.Enabled || (!cfg.TelegramEnabled && !cfg.WebhookEnabled) {
		return
	}
	if !eventEnabled(cfg.Events, alert.Category) {
		return
	}
	now := s.nowFunc()
	if alert.OccurredAt.IsZero() {
		alert.OccurredAt = now
	}

	s.mu.Lock()
	if alert.Level == LevelRecovery {
		if _, wasActive := s.active[alert.Key]; !wasActive {
			s.mu.Unlock()
			return
		}
		delete(s.active, alert.Key)
		delete(s.lastSent, alert.Key)
	} else if alert.Level == LevelCritical || alert.Level == LevelWarning {
		cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute
		if cooldown < time.Minute {
			cooldown = DefaultCooldownMinutes * time.Minute
		}
		if alert.Category == CategoryCertExpiring && cooldown < 24*time.Hour {
			cooldown = 24 * time.Hour
		}
		if prev, exists := s.active[alert.Key]; exists {
			escalated := prev == LevelWarning && alert.Level == LevelCritical
			if !escalated && now.Sub(s.lastSent[alert.Key]) < cooldown {
				s.mu.Unlock()
				return
			}
		}
		s.active[alert.Key] = alert.Level
		s.lastSent[alert.Key] = now
	}
	s.mu.Unlock()

	select {
	case s.queue <- alert:
	default:
	}
}

// EvaluateTrafficQuota 在流量达到 80%（warning）或 95%（critical）时每个账期仅告警一次。
func (s *Service) EvaluateTrafficQuota(targetKey, targetName, cycleKey string, usedBytes, quotaBytes uint64) {
	if targetKey == "" || quotaBytes == 0 {
		return
	}
	percent := float64(usedBytes) * 100 / float64(quotaBytes)
	prefix := targetKey + ":"
	if percent < 80 {
		s.mu.Lock()
		for key := range s.firedTraffic {
			if strings.HasPrefix(key, prefix) {
				delete(s.firedTraffic, key)
			}
		}
		activePrefix := "traffic:" + targetKey + ":"
		for key := range s.active {
			if strings.HasPrefix(key, activePrefix) {
				delete(s.active, key)
				delete(s.lastSent, key)
			}
		}
		s.mu.Unlock()
		return
	}
	threshold := 80
	level := LevelWarning
	if percent >= 95 {
		threshold = 95
		level = LevelCritical
	}
	firedKey := fmt.Sprintf("%s:%s:%d", targetKey, cycleKey, threshold)
	cyclePrefix := fmt.Sprintf("%s:%s:", targetKey, cycleKey)

	s.mu.Lock()
	if s.firedTraffic[firedKey] {
		s.mu.Unlock()
		return
	}
	for key := range s.firedTraffic {
		if strings.HasPrefix(key, prefix) && !strings.HasPrefix(key, cyclePrefix) {
			delete(s.firedTraffic, key)
		}
	}
	s.firedTraffic[firedKey] = true
	s.mu.Unlock()

	if strings.TrimSpace(targetName) == "" {
		targetName = targetKey
	}
	s.Notify(Alert{
		Key:      fmt.Sprintf("traffic:%s:%s:%d", targetKey, cycleKey, threshold),
		Category: CategoryTrafficQuota,
		Level:    level,
		Title:    fmt.Sprintf("月流量已达 %d%%", threshold),
		Target:   targetName,
		Message:  fmt.Sprintf("当前已用 %s / %s（%.1f%%），账期 %s", formatBytes(usedBytes), formatBytes(quotaBytes), percent, cycleKey),
		Metadata: map[string]string{
			"cycle":     cycleKey,
			"threshold": fmt.Sprintf("%d", threshold),
		},
	})
}

// Test 同步发送测试通知；即使总开关关闭，只要目标渠道已启用并配置即可验证连通性。
func (s *Service) Test(ctx context.Context, channel string) ([]model.AlertTestResult, error) {
	channel = strings.ToLower(strings.TrimSpace(channel))
	if channel == "" {
		channel = "all"
	}
	if channel != "all" && channel != "telegram" && channel != "webhook" {
		return nil, validationError("channel 必须是 all、telegram 或 webhook")
	}
	cfg, err := s.ensureConfig(ctx)
	if err != nil {
		return nil, err
	}
	wantTelegram := (channel == "all" || channel == "telegram") && cfg.TelegramEnabled && cfg.TelegramBotToken != "" && cfg.TelegramChatID != ""
	wantWebhook := (channel == "all" || channel == "webhook") && cfg.WebhookEnabled && cfg.WebhookURL != ""
	if !wantTelegram && !wantWebhook {
		return nil, validationError("请先启用并保存至少一个告警渠道（Telegram 或 Webhook）")
	}

	hubName := s.hubName(ctx)
	alert := Alert{
		Key:        "test",
		Category:   CategoryTest,
		Level:      LevelInfo,
		Title:      "J-UI 告警测试通知",
		Target:     hubName,
		Message:    "告警推送渠道连通性测试正常。",
		OccurredAt: s.nowFunc(),
	}
	text := formatText(hubName, alert)
	results := make([]model.AlertTestResult, 0, 2)
	var failedMsgs []string
	anyOK := false

	if wantTelegram {
		sendErr := s.sendTelegram(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, text)
		res := model.AlertTestResult{Channel: "telegram", OK: sendErr == nil}
		if sendErr != nil {
			res.Error = sendErr.Error()
			failedMsgs = append(failedMsgs, "Telegram: "+res.Error)
		} else {
			anyOK = true
		}
		results = append(results, res)
	}
	if wantWebhook {
		sendErr := s.sendWebhook(ctx, cfg.WebhookURL, cfg.WebhookSecret, hubName, alert, text)
		res := model.AlertTestResult{Channel: "webhook", OK: sendErr == nil}
		if sendErr != nil {
			res.Error = sendErr.Error()
			failedMsgs = append(failedMsgs, "Webhook: "+res.Error)
		} else {
			anyOK = true
		}
		results = append(results, res)
	}

	s.recordDelivery(anyOK, strings.Join(failedMsgs, "；"))
	return results, nil
}

func (s *Service) deliverAsync(ctx context.Context, alert Alert) {
	cfg, err := s.ensureConfig(ctx)
	if err != nil || !cfg.Enabled {
		return
	}
	hubName := s.hubName(ctx)
	text := formatText(hubName, alert)
	var failedMsgs []string
	anyOK := false

	if cfg.TelegramEnabled && cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		if err := s.sendTelegram(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, text); err != nil {
			failedMsgs = append(failedMsgs, "Telegram: "+err.Error())
		} else {
			anyOK = true
		}
	}
	if cfg.WebhookEnabled && cfg.WebhookURL != "" {
		if err := s.sendWebhook(ctx, cfg.WebhookURL, cfg.WebhookSecret, hubName, alert, text); err != nil {
			failedMsgs = append(failedMsgs, "Webhook: "+err.Error())
		} else {
			anyOK = true
		}
	}

	errText := strings.Join(failedMsgs, "；")
	s.recordDelivery(anyOK, errText)
	if errText != "" && s.store != nil {
		eventMsg := fmt.Sprintf("告警推送失败（%s）：%s", alert.Title, errText)
		if len([]rune(eventMsg)) > 240 {
			eventMsg = string([]rune(eventMsg)[:240])
		}
		_ = s.store.RecordEvent(ctx, "warn", "alert_delivery_failed", eventMsg)
	}
}

func (s *Service) recordDelivery(anyOK bool, errText string) {
	s.mu.Lock()
	if anyOK {
		s.lastDeliveryAt = s.nowFunc().Unix()
	}
	s.lastDeliveryErr = errText
	s.mu.Unlock()
}

func (s *Service) ensureConfig(ctx context.Context) (storedConfig, error) {
	s.mu.Lock()
	if s.cfgLoaded {
		cfg := s.cfg
		s.mu.Unlock()
		return cfg, nil
	}
	s.mu.Unlock()

	if s.store == nil {
		return defaultConfig(), nil
	}
	plain, err := s.store.SecretSetting(ctx, AlertSettingsKey)
	cfg := defaultConfig()
	if err != nil {
		if !database.IsNotFound(err) {
			return storedConfig{}, err
		}
	} else if len(plain) > 0 {
		if unmarshalErr := json.Unmarshal(plain, &cfg); unmarshalErr != nil {
			cfg = defaultConfig()
		}
		if cfg.CooldownMinutes < MinCooldownMinutes || cfg.CooldownMinutes > MaxCooldownMinutes {
			cfg.CooldownMinutes = DefaultCooldownMinutes
		}
	}
	s.mu.Lock()
	if !s.cfgLoaded {
		s.cfg = cfg
		s.cfgLoaded = true
	} else {
		cfg = s.cfg
	}
	s.mu.Unlock()
	return cfg, nil
}

func (s *Service) hubName(ctx context.Context) string {
	if s.store == nil {
		return "J-UI"
	}
	name, err := s.store.Setting(ctx, "server_name")
	if err != nil || strings.TrimSpace(name) == "" {
		return "J-UI"
	}
	return strings.TrimSpace(name)
}

func (s *Service) sendTelegram(ctx context.Context, token, chatID, text string) error {
	payload, err := json.Marshal(map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return errors.New("Telegram 请求编码失败")
	}
	endpoint := strings.TrimRight(s.telegramAPIBase, "/") + "/bot" + token + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("Telegram 请求地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "J-UI-Alert/"+s.version)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		// 绝不透传 raw err.Error()，避免 *url.Error 泄漏包含 bot token 的 URL。
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			return errors.New("Telegram 请求超时")
		}
		return errors.New("Telegram 网络连接失败")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	var apiResp struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(body, &apiResp)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && apiResp.OK {
		return nil
	}
	desc := scrubSecret(strings.TrimSpace(apiResp.Description), token)
	if desc == "" {
		return fmt.Errorf("Telegram 返回 HTTP %d", resp.StatusCode)
	}
	if len(desc) > 160 {
		desc = desc[:160]
	}
	return fmt.Errorf("Telegram 接口拒绝：%s", desc)
}

func (s *Service) sendWebhook(ctx context.Context, webhookURL, secret, hubName string, alert Alert, text string) error {
	occurred := alert.OccurredAt
	if occurred.IsZero() {
		occurred = s.nowFunc()
	}
	payload, err := json.Marshal(map[string]any{
		"source":     "j-ui",
		"version":    s.version,
		"server":     hubName,
		"event":      alert.Category,
		"level":      string(alert.Level),
		"title":      alert.Title,
		"message":    alert.Message,
		"target":     alert.Target,
		"text":       text,
		"occurredAt": occurred.UTC().Format(time.RFC3339),
		"metadata":   alert.Metadata,
	})
	if err != nil {
		return errors.New("Webhook 请求编码失败")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(payload))
	if err != nil {
		return errors.New("Webhook URL 无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "J-UI-Alert/"+s.version)
	req.Header.Set("X-JUI-Event", alert.Category)
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(payload)
		req.Header.Set("X-JUI-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			return errors.New("Webhook 请求超时")
		}
		return errors.New("Webhook 网络连接失败")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("Webhook 返回 HTTP %d", resp.StatusCode)
}

func formatText(hubName string, alert Alert) string {
	var badge string
	switch alert.Level {
	case LevelCritical:
		badge = "🔴 故障"
	case LevelWarning:
		badge = "🟡 预警"
	case LevelRecovery:
		badge = "🟢 恢复"
	default:
		badge = "🔵 测试"
	}
	occurred := alert.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now()
	}
	lines := []string{
		fmt.Sprintf("%s [J-UI · %s] %s", badge, hubName, alert.Title),
	}
	if strings.TrimSpace(alert.Target) != "" {
		lines = append(lines, "目标："+strings.TrimSpace(alert.Target))
	}
	if strings.TrimSpace(alert.Message) != "" {
		lines = append(lines, "详情："+strings.TrimSpace(alert.Message))
	}
	lines = append(lines, "时间："+occurred.UTC().Format("2006-01-02 15:04:05 UTC"))
	return strings.Join(lines, "\n")
}

func viewFromConfig(cfg storedConfig, lastSentAt int64, lastErr string) model.AlertSettingsView {
	return model.AlertSettingsView{
		Enabled:          cfg.Enabled,
		CooldownMinutes:  cfg.CooldownMinutes,
		TelegramEnabled:  cfg.TelegramEnabled,
		TelegramChatID:   cfg.TelegramChatID,
		HasBotToken:      cfg.TelegramBotToken != "",
		WebhookEnabled:   cfg.WebhookEnabled,
		WebhookURL:       cfg.WebhookURL,
		HasWebhookSecret: cfg.WebhookSecret != "",
		Events:           cfg.Events,
		LastSentAt:       lastSentAt,
		LastError:        lastErr,
	}
}

func eventEnabled(events model.AlertEventSettings, category string) bool {
	switch category {
	case CategoryMonitorDown:
		return events.MonitorDown
	case CategoryCertExpiring:
		return events.CertExpiring
	case CategoryServerOffline:
		return events.ServerOffline
	case CategoryTrafficQuota:
		return events.TrafficQuota
	case CategoryOutboundFailure:
		return events.OutboundFailure
	default:
		return true
	}
}

func scrubSecret(text, secret string) string {
	if secret != "" && text != "" {
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
	}
	return text
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasControlOrSpace(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func formatBytes(bytes uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(bytes)
	index := 0
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	if index == 0 {
		return fmt.Sprintf("%.0f %s", value, units[index])
	}
	return fmt.Sprintf("%.1f %s", value, units[index])
}

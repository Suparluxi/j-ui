package model

import "time"

type Node struct {
	ID                 int64          `json:"id"`
	Name               string         `json:"name"`
	Protocol           string         `json:"protocol"`
	Listen             string         `json:"listen"`
	Port               int            `json:"port"`
	Enabled            bool           `json:"enabled"`
	PublicHostOverride string         `json:"publicHostOverride,omitempty"`
	ExternalAddress    string         `json:"externalAddress"`
	Transport          string         `json:"transport"`
	CurrentOutbound    string         `json:"currentOutbound"`
	OutboundID         *int64         `json:"outboundId,omitempty"`
	ListenerStatus     string         `json:"listenerStatus"`
	PublicConnectivity string         `json:"publicConnectivity"`
	Settings           map[string]any `json:"settings"`
	Secret             map[string]any `json:"-"`
	Status             string         `json:"status"`
	CreatedAt          time.Time      `json:"createdAt"`
	UpdatedAt          time.Time      `json:"updatedAt"`
}

type Outbound struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	Server        string     `json:"server"`
	Port          int        `json:"port"`
	Enabled       bool       `json:"enabled"`
	Username      string     `json:"-"`
	Password      string     `json:"-"`
	HasCredential bool       `json:"hasCredential"`
	ManagedKind   string     `json:"managedKind"`
	Status        string     `json:"status"`
	ObservedIP    string     `json:"observedIp,omitempty"`
	Country       string     `json:"country,omitempty"`
	ASN           string     `json:"asn,omitempty"`
	LastError     string     `json:"lastError,omitempty"`
	LastCheckedAt *time.Time `json:"lastCheckedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

const (
	OutboundStrategyAsIs       = "as_is"
	OutboundStrategyPreferIPv4 = "prefer_ipv4"
	OutboundStrategyIPv4Only   = "ipv4_only"
)

func ValidOutboundStrategy(strategy string) bool {
	switch strategy {
	case OutboundStrategyAsIs, OutboundStrategyPreferIPv4, OutboundStrategyIPv4Only:
		return true
	default:
		return false
	}
}

const (
	TrafficBillingBidirectional = "bidirectional"
	TrafficBillingUploadOnly    = "upload_only"
	TrafficBillingMax           = "max"
)

func ValidTrafficBillingMode(mode string) bool {
	switch mode {
	case TrafficBillingBidirectional, TrafficBillingUploadOnly, TrafficBillingMax:
		return true
	default:
		return false
	}
}

type TrafficSettings struct {
	ResetDay         int    `json:"resetDay"`
	BillingMode      string `json:"billingMode"`
	QuotaBytes       uint64 `json:"quotaBytes"`
	CalibrationBytes uint64 `json:"calibrationBytes"`
}

type SubscriptionRules struct {
	DirectDomains []string `json:"directDomains"`
	ProxyDomains  []string `json:"proxyDomains"`
	BlockQUIC     bool     `json:"blockQuic"`
}

const (
	OutboundSOCKS5 = "socks5"
	OutboundHTTP   = "http"
)

func SupportedOutbound(outboundType string) bool {
	return outboundType == OutboundSOCKS5 || outboundType == OutboundHTTP
}

type Client struct {
	ID         int64          `json:"id"`
	NodeID     int64          `json:"nodeId"`
	UserID     int64          `json:"userId"`
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Credential map[string]any `json:"-"`
	CreatedAt  time.Time      `json:"createdAt"`
}

type Session struct {
	TokenHash string
	CSRFToken string
	ExpiresAt time.Time
}

type User struct {
	ID                    int64
	Name                  string
	SubscriptionTokenHash string
	SubscriptionTokenEnc  string
}

type SystemEvent struct {
	ID        int64     `json:"id"`
	Level     string    `json:"level"`
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// RemoteServer 是被控机（j-ui-agent 上报端）的持久化记录与累计流量状态。
// TokenHash 只在数据库与内部使用，绝不序列化到任何接口响应。
type RemoteServer struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Role             string    `json:"role"`
	CountryCode      string    `json:"countryCode"`
	Host             string    `json:"host"`
	Provider         string    `json:"provider"`
	ProviderURL      string    `json:"providerUrl"`
	TokenHash        string    `json:"-"`
	BillingMode      string    `json:"billingMode"`
	ResetDay         int       `json:"resetDay"`
	QuotaBytes       uint64    `json:"quotaBytes"`
	CalibrationBytes uint64    `json:"calibrationBytes"`
	CalibrationCycle string    `json:"calibrationCycle,omitempty"`
	ExpiresAt        string    `json:"expiresAt"`
	Notes            string    `json:"notes"`
	Iface            string    `json:"iface"`
	LastRX           uint64    `json:"lastRx"`
	LastTX           uint64    `json:"lastTx"`
	CycleKey         string    `json:"cycleKey"`
	CycleRX          uint64    `json:"cycleRx"`
	CycleTX          uint64    `json:"cycleTx"`
	TotalRX          uint64    `json:"totalRx"`
	TotalTX          uint64    `json:"totalTx"`
	LastSeenAt       int64     `json:"lastSeenAt"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// AgentReport 是 j-ui-agent 单次上报的精简指标（< 1 KB）。
type AgentReport struct {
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
	Memory         AgentMemory       `json:"memory"`
	Disk           AgentDisk         `json:"disk"`
	Network        AgentNetwork      `json:"network"`
	SystemdUnits   map[string]string `json:"systemdUnits"`
}

type AgentMemory struct {
	UsedBytes  uint64  `json:"usedBytes"`
	TotalBytes uint64  `json:"totalBytes"`
	Percent    float64 `json:"percent"`
}

type AgentDisk struct {
	UsedBytes  uint64  `json:"usedBytes"`
	TotalBytes uint64  `json:"totalBytes"`
	Percent    float64 `json:"percent"`
}

type AgentNetwork struct {
	Interface        string `json:"interface"`
	RXBytes          uint64 `json:"rxBytes"`
	TXBytes          uint64 `json:"txBytes"`
	RXBytesPerSecond uint64 `json:"rxBytesPerSecond"`
	TXBytesPerSecond uint64 `json:"txBytesPerSecond"`
}

// RemoteRuntime 是主控内存中保存的最近一次 Agent 指标快照。
type RemoteRuntime struct {
	Hostname       string            `json:"hostname,omitempty"`
	OS             string            `json:"os,omitempty"`
	Arch           string            `json:"arch,omitempty"`
	Kernel         string            `json:"kernel,omitempty"`
	CPUModel       string            `json:"cpuModel,omitempty"`
	CPUCores       int               `json:"cpuCores,omitempty"`
	Virtualization string            `json:"virtualization,omitempty"`
	IPv4           string            `json:"ipv4,omitempty"`
	IPv6           string            `json:"ipv6,omitempty"`
	AgentVersion   string            `json:"agentVersion,omitempty"`
	UptimeSeconds  uint64            `json:"uptimeSeconds"`
	CPUPercent     float64           `json:"cpuPercent"`
	Load           []float64         `json:"load,omitempty"`
	Memory         AgentMemory       `json:"memory"`
	Disk           AgentDisk         `json:"disk"`
	Interface      string            `json:"interface,omitempty"`
	RXRate         uint64            `json:"rxBytesPerSecond"`
	TXRate         uint64            `json:"txBytesPerSecond"`
	SystemdUnits   map[string]string `json:"systemdUnits,omitempty"`
	ReportedAt     int64             `json:"reportedAt"`
}

// ServiceMonitor 是业务心跳探针定义及最近一次检测结果。
type ServiceMonitor struct {
	ID             int64     `json:"id"`
	ServerID       int64     `json:"serverId"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Target         string    `json:"target"`
	ExpectedStatus int       `json:"expectedStatus"`
	IntervalSec    int       `json:"intervalSec"`
	TimeoutSec     int       `json:"timeoutSec"`
	Enabled        bool      `json:"enabled"`
	LastStatus     string    `json:"lastStatus"`
	LastLatencyMs  int       `json:"lastLatencyMs"`
	LastHTTPCode   int       `json:"lastHttpCode"`
	CertDaysLeft   int       `json:"certDaysLeft"`
	LastError      string    `json:"lastError"`
	LastCheckedAt  int64     `json:"lastCheckedAt"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

const (
	MonitorKindHTTP    = "http"
	MonitorKindTCP     = "tcp"
	MonitorKindSystemd = "systemd"

	MonitorStatusUp       = "up"
	MonitorStatusDown     = "down"
	MonitorStatusDegraded = "degraded"
	MonitorStatusUnknown  = "unknown"
)

// RemoteServerView 合并数据库记录、内存实时快照与计算后的月流量/到期信息。
type RemoteServerView struct {
	RemoteServer
	State           string         `json:"state"` // online | offline | waiting
	Online          bool           `json:"online"`
	Runtime         *RemoteRuntime `json:"runtime,omitempty"`
	CycleUsedBytes  uint64         `json:"cycleUsedBytes"`
	DaysUntilExpiry *int           `json:"daysUntilExpiry,omitempty"`
	ResetDaysLeft   int            `json:"resetDaysLeft"`
}

// ServiceMonitorView 附带所属节点名称，便于前端直接展示。
type ServiceMonitorView struct {
	ServiceMonitor
	ServerName string `json:"serverName"`
}

type LocalServerMeta struct {
	Provider    string `json:"provider"`
	ProviderURL string `json:"providerUrl"`
	ExpiresAt   string `json:"expiresAt"`
	Notes       string `json:"notes"`
}

type FleetLocal struct {
	Name            string `json:"name"`
	Host            string `json:"host"`
	Hostname        string `json:"hostname"`
	CountryCode     string `json:"countryCode"`
	Provider        string `json:"provider"`
	ProviderURL     string `json:"providerUrl"`
	ExpiresAt       string `json:"expiresAt"`
	DaysUntilExpiry *int   `json:"daysUntilExpiry,omitempty"`
	Notes           string `json:"notes"`
	OS              string `json:"os"`
	Kernel          string `json:"kernel,omitempty"`
	Arch            string `json:"arch"`
	CPUModel        string `json:"cpuModel,omitempty"`
	CPUCores        int    `json:"cpuCores,omitempty"`
	Virtualization  string `json:"virtualization,omitempty"`
	IPv4            string `json:"ipv4,omitempty"`
	IPv6            string `json:"ipv6,omitempty"`
	UptimeSeconds   uint64 `json:"uptimeSeconds"`
}

type FleetOverview struct {
	Local       FleetLocal           `json:"local"`
	Servers     []RemoteServerView   `json:"servers"`
	Monitors    []ServiceMonitorView `json:"monitors"`
	GeneratedAt int64                `json:"generatedAt"`
}

// AlertEventSettings 控制哪些核心事件触发外部告警推送。
type AlertEventSettings struct {
	MonitorDown     bool `json:"monitorDown"`
	CertExpiring    bool `json:"certExpiring"`
	ServerOffline   bool `json:"serverOffline"`
	TrafficQuota    bool `json:"trafficQuota"`
	OutboundFailure bool `json:"outboundFailure"`
}

// AlertSettingsView 是对外返回的脱敏告警配置，绝不包含 Bot Token 或 Webhook 密钥明文。
type AlertSettingsView struct {
	Enabled          bool               `json:"enabled"`
	CooldownMinutes  int                `json:"cooldownMinutes"`
	TelegramEnabled  bool               `json:"telegramEnabled"`
	TelegramChatID   string             `json:"telegramChatId"`
	HasBotToken      bool               `json:"hasBotToken"`
	WebhookEnabled   bool               `json:"webhookEnabled"`
	WebhookURL       string             `json:"webhookUrl"`
	HasWebhookSecret bool               `json:"hasWebhookSecret"`
	Events           AlertEventSettings `json:"events"`
	LastSentAt       int64              `json:"lastSentAt,omitempty"`
	LastError        string             `json:"lastError,omitempty"`
}

// AlertSettingsInput 是更新告警配置时的写入请求；密钥留空保留原值，需清空时显式传 clear*。
type AlertSettingsInput struct {
	Enabled            bool               `json:"enabled"`
	CooldownMinutes    int                `json:"cooldownMinutes"`
	TelegramEnabled    bool               `json:"telegramEnabled"`
	TelegramBotToken   string             `json:"telegramBotToken"`
	ClearBotToken      bool               `json:"clearBotToken"`
	TelegramChatID     string             `json:"telegramChatId"`
	WebhookEnabled     bool               `json:"webhookEnabled"`
	WebhookURL         string             `json:"webhookUrl"`
	WebhookSecret      string             `json:"webhookSecret"`
	ClearWebhookSecret bool               `json:"clearWebhookSecret"`
	Events             AlertEventSettings `json:"events"`
}

// AlertTestResult 描述单条测试告警渠道的投递结果。
type AlertTestResult struct {
	Channel string `json:"channel"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

const (
	ProtocolVLESSReality     = "vless_reality"
	ProtocolVLESSH2Reality   = "vless_h2_reality"
	ProtocolVLESSGRPCReality = "vless_grpc_reality"
	ProtocolVLESSWSTLS       = "vless_ws_tls"
	ProtocolVLESSArgo        = "vless_argo"
	ProtocolTrojanTLS        = "trojan_tls"
	ProtocolHysteria2        = "hysteria2"
	ProtocolTUIC             = "tuic"
	ProtocolAnyTLS           = "anytls"
	ProtocolAnyTLSReality    = "anytls_reality"
	ProtocolSOCKS5           = "socks5"
)

func SupportedProtocol(protocol string) bool {
	switch protocol {
	case ProtocolVLESSReality, ProtocolVLESSGRPCReality,
		ProtocolVLESSWSTLS, ProtocolVLESSArgo, ProtocolTrojanTLS, ProtocolHysteria2,
		ProtocolTUIC, ProtocolAnyTLS, ProtocolAnyTLSReality:
		return true
	default:
		return false
	}
}

// CloudflareHTTPSPort reports whether Cloudflare's HTTP proxy accepts HTTPS
// traffic on port. VLESS-WS uses this restricted set so a proxied DNS record
// never receives a sequential but unreachable listener port.
func CloudflareHTTPSPort(port int) bool {
	switch port {
	case 443, 2053, 2083, 2087, 2096, 8443:
		return true
	default:
		return false
	}
}

func CloudflareHTTPSPorts() []int {
	return []int{8443, 2053, 2083, 2087, 2096, 443}
}

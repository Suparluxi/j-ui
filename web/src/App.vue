<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import QrcodeVue from "qrcode.vue";
import { download, request, setCSRF, type ApiError } from "./api";
import CommonNodesModal from "./components/CommonNodesModal.vue";
import DropdownField from "./components/DropdownField.vue";
import CountryFlag from "./components/CountryFlag.vue";
import { ISO_COUNTRY_CODES } from "./countries";
import NodeFormModal from "./components/NodeFormModal.vue";
import LandingPanel from "./components/LandingPanel.vue";
import type { FleetOverview, RemoteServerView, ServiceMonitorView } from "./fleet";

interface Session { username: string; csrfToken: string; setupRequired: boolean; adminPath: string; defaultCredentials: boolean }
interface NodePortSettings { startPort: number; nextPort: number }
interface ProtocolPrerequisites {
  httpsIngressEnabled: boolean;
  httpsIngressDomain: string;
  httpsIngressVerifiedAt?: string;
  cloudflareTunnelEnabled: boolean;
  cloudflareTunnelDomain: string;
  cloudflareTunnelOriginPort?: number;
  cloudflareTunnelVerifiedAt?: string;
  certificateMode: "auto" | "manual";
  certificatePath?: string;
  certificateKeyPath?: string;
  certificateReady: boolean;
  certificateServerName?: string;
}
interface NodeRecord {
  id: number; name: string; protocol: string; listen: string; port: number;
  enabled: boolean; status: string; publicHostOverride?: string; settings: Record<string, unknown>;
  listenerStatus: string; publicConnectivity: string; externalAddress: string; currentOutbound: string;
  outboundId?: number;
}
interface OutboundRecord {
  id: number; name: string; type: "socks5" | "http"; server: string; port: number;
  enabled: boolean; hasCredential: boolean; status: string; observedIp?: string;
  country?: string; asn?: string; lastError?: string; lastCheckedAt?: string;
  managedKind: string;
}
type SubscriptionFormat = "auto" | "base64" | "v2rayn" | "shadowrocket" | "clash" | "singbox";
type ClashSubscriptionProfile = "split" | "global";
type OutboundStrategy = "prefer_ipv4" | "ipv4_only" | "as_is";
type TrafficBillingMode = "bidirectional" | "upload_only" | "max";
type Language = "zh-CN" | "en";
type ModalKey = "" | "qr" | "preview" | "settings" | "logs" | "server" | "monitor" | "install" | "calibrate" | "rulesBulk" | "residential";
type RoutingTab = "rules" | "proxy" | "landing";
type QuickSubscribeChoice = "auto" | "clash-split" | "clash-global" | "v2rayn" | "shadowrocket" | "singbox";

interface SubscriptionInfo {
  token: string;
  autoPath?: string;
  base64Path: string;
  v2rayNPath: string;
  shadowrocketPath: string;
  clashPath: string;
  clashGlobalPath?: string;
  singBoxPath: string;
}
interface AlertEventSettings {
  monitorDown: boolean;
  certExpiring: boolean;
  serverOffline: boolean;
  trafficQuota: boolean;
  outboundFailure: boolean;
}
interface AlertSettingsView {
  enabled: boolean;
  cooldownMinutes: number;
  telegramEnabled: boolean;
  telegramChatId: string;
  hasBotToken: boolean;
  webhookEnabled: boolean;
  webhookUrl: string;
  hasWebhookSecret: boolean;
  events: AlertEventSettings;
  lastSentAt?: number;
  lastError?: string;
}
interface AlertTestResult {
  channel: string;
  ok: boolean;
  error?: string;
}
interface TrafficSettings {
  resetDay: number;
  billingMode: TrafficBillingMode;
  quotaBytes: number;
  calibrationBytes: number;
}
interface SubscriptionRules {
  directDomains: string[];
  proxyDomains: string[];
  blockQuic: boolean;
}
interface SubscriptionPreview {
  format: string;
  valid: boolean;
  items: number;
  content: string;
}
interface Status {
  cpuPercent: number;
  memory: { usedBytes: number; totalBytes: number; percent: number };
  disk: { usedBytes: number; totalBytes: number; percent: number };
  network: {
    interface?: string;
    uploadBytesPerSecond: number;
    downloadBytesPerSecond: number;
    uploadTotalBytes: number;
    downloadTotalBytes: number;
    cycleUsedBytes?: number;
    cycleRxBytes?: number;
    cycleTxBytes?: number;
    cycleQuotaBytes?: number;
    billingMode?: TrafficBillingMode;
    resetDay?: number;
    cycleStart?: string;
    calibrationBytes?: number;
    allTimeRxBytes?: number;
    allTimeTxBytes?: number;
  };
  uptimeSeconds: number;
  load: number[];
  services: {
    jui: string;
    singBox: string;
    singBoxVersion: string;
    configVersion: number;
    outboundStrategy?: OutboundStrategy;
  };
  nodes: { total: number; enabled: number; faulted: number };
  events?: { id: number; level: string; code: string; message: string; createdAt: string }[];
}

interface BootstrapDashboard {
  nodes: NodeRecord[];
  outbounds: OutboundRecord[];
  status?: Status;
  subscription?: SubscriptionInfo;
  systemInfo?: Record<string, string | number | boolean>;
  serverName?: string;
  publicHost?: string;
  nodePortSettings?: NodePortSettings;
  protocolPrerequisites?: ProtocolPrerequisites;
  trafficSettings?: TrafficSettings;
  outboundStrategy?: OutboundStrategy;
  subscriptionRules?: SubscriptionRules;
  fleetOverview?: FleetOverview;
  landing?: { enabled: boolean };
}
interface BootstrapResponse {
  language?: Language;
  authenticated: boolean;
  session?: Session;
  dashboard?: BootstrapDashboard;
}

const BYTES_PER_GIB = 1024 * 1024 * 1024;

const loading = ref(true);
const argoGuideUrl = "https://github.com/Suparluxi/j-ui/blob/main/docs/argo-quickstart.zh-CN.md";
const language = ref<Language>("zh-CN");
const session = ref<Session | null>(null);
const error = ref("");
const notice = ref("");
const residentialError = ref("");
const activeModal = ref<ModalKey>("");
const routingTab = ref<RoutingTab>("rules");
const calibrateTarget = ref<string>("local");
const showServerModal = ref(false);
const editingServerId = ref<number | null>(null);
const serverSaving = ref(false);
const serverFormError = ref("");
const serverForm = reactive({
  name: "", role: "", countryCode: "", host: "", provider: "", providerUrl: "",
  billingMode: "bidirectional", resetDay: 1, quotaGB: 0, expiresAt: "", notes: "", calibratedUsedGB: ""
});
const detailTarget = ref<"local" | number | null>(null);
const showLocalMetaModal = ref(false);
const localMetaSaving = ref(false);
const localMetaError = ref("");
const localMetaForm = reactive({
  provider: "", providerUrl: "", expiresAt: "", notes: ""
});
const issuedCommands = reactive<Record<number, string>>({});
const showInstallModal = ref(false);
const installInfo = ref<{ command: string; name: string } | null>(null);
const installCopied = ref(false);
let installCopyTimer: number | null = null;
const showMonitorModal = ref(false);
const editingMonitorId = ref<number | null>(null);
const monitorSaving = ref(false);
const monitorFormError = ref("");
const monitorForm = reactive({
  serverId: 0, name: "", kind: "http" as "http" | "tcp" | "systemd", target: "",
  expectedStatus: 200, intervalSec: 60, timeoutSec: 8, enabled: true
});
const recheckingAll = ref(false);
const qrSubscriptionFormat = ref<SubscriptionFormat>("auto");
const clashSubscriptionProfile = ref<ClashSubscriptionProfile>("split");
const login = reactive({ username: "", password: "" });
const serverName = ref("");
const serverNameDraft = ref("");
const countryCodeDraft = ref("");
const publicHost = ref("");
const nodeStartPort = ref(8881);
const nodeStartPortDraft = ref(8881);
const nextNodePort = ref(8881);
const protocolPrerequisites = reactive<ProtocolPrerequisites>({
  httpsIngressEnabled: false, httpsIngressDomain: "",
  cloudflareTunnelEnabled: false, cloudflareTunnelDomain: "", cloudflareTunnelOriginPort: 0,
  certificateMode: "auto", certificatePath: "", certificateKeyPath: "", certificateReady: false, certificateServerName: ""
});
const protocolPrerequisitesDraft = reactive<ProtocolPrerequisites>({
  httpsIngressEnabled: false, httpsIngressDomain: "",
  cloudflareTunnelEnabled: false, cloudflareTunnelDomain: "", cloudflareTunnelOriginPort: 0,
  certificateMode: "auto", certificatePath: "", certificateKeyPath: "", certificateReady: false, certificateServerName: ""
});
const nodes = ref<NodeRecord[]>([]);
const outbounds = ref<OutboundRecord[]>([]);
const checkingOutboundId = ref<number | null>(null);
const residentialCreating = ref(false);
const residentialForm = reactive({
  nodeId: 0,
  type: "socks5" as "socks5" | "http",
  server: "",
  port: 1080,
  username: "",
  password: ""
});
const outboundStrategy = ref<OutboundStrategy>("prefer_ipv4");
const outboundStrategyDraft = ref<OutboundStrategy>("prefer_ipv4");
const trafficForm = reactive({
  resetDay: 1,
  billingMode: "bidirectional" as TrafficBillingMode,
  quotaGB: 0,
  calibratedUsedGB: ""
});
const trafficError = ref("");
const trafficSaving = ref(false);
const alertSettings = ref<AlertSettingsView | null>(null);
const alertForm = reactive({
  enabled: false,
  cooldownMinutes: 10,
  telegramEnabled: false,
  telegramBotToken: "",
  clearBotToken: false,
  telegramChatId: "",
  webhookEnabled: false,
  webhookUrl: "",
  webhookSecret: "",
  clearWebhookSecret: false,
  events: {
    monitorDown: true,
    certExpiring: true,
    serverOffline: true,
    trafficQuota: true,
    outboundFailure: true
  } as AlertEventSettings
});
const alertError = ref("");
const alertSaving = ref(false);
const alertTesting = ref(false);
const subscriptionRules = reactive<SubscriptionRules>({
  directDomains: [],
  proxyDomains: [],
  blockQuic: true
});
const rulesForm = reactive({
  directText: "",
  proxyText: "",
  blockQuic: true
});
const rulesError = ref("");
const rulesSaving = ref(false);
const clashPreviewLoading = ref(false);
const clashPreviewContent = ref("");
const clashPreviewError = ref("");
const clashPreviewCopied = ref(false);

const status = ref<Status | null>(null);
const fleetOverview = ref<FleetOverview | null>(null);
const fleetServers = computed<RemoteServerView[]>(() => fleetOverview.value?.servers ?? []);
const fleetMonitors = computed<ServiceMonitorView[]>(() => fleetOverview.value?.monitors ?? []);
const systemInfo = ref<Record<string, string | number | boolean>>({});
const subscription = ref<SubscriptionInfo | null>(null);
const copiedSubscriptionFormat = ref<SubscriptionFormat | null>(null);
const showNodeForm = ref(false);
const showCommonNodes = ref(false);
const settingsCategory = ref<"basic" | "traffic" | "security" | "alerts" | "ops">("basic");
const quickDomain = ref("");
const landingEnabled = ref(false);
const quickSubscribeChoice = ref<QuickSubscribeChoice>("auto");
const checkingMonitorId = ref<number | null>(null);
const commonNodesSubmitting = ref(false);
const commonNodesError = ref("");
const editingNodeId = ref<number | null>(null);
const nodeSubmitting = ref(false);
const logs = ref("");
const passwordForm = reactive({ currentPassword: "", newPassword: "" });
const eventsConnected = ref(false);
interface NetworkSample { down: number; up: number }
const NETWORK_HISTORY_SIZE = 24;
const networkHistory = ref<NetworkSample[]>([]);
const eventsHealthKnown = ref(false);
const publicAddressBlurred = ref(readAddressBlurPreference());
const theme = ref<"light" | "dark">(readThemePreference());

const regularNodes = computed(() => nodes.value.filter(node => !temporarySource(node)));
const residentialEligibleNodes = computed(() => regularNodes.value.filter(node => node.protocol !== "vless_argo"));
const temporaryNodes = computed(() => nodes.value.filter(node => Boolean(temporarySource(node))));
const residentialNodeOptions = computed(() => residentialEligibleNodes.value.map(node => ({
  value: node.id, label: `${node.name} · ${protocolLabel(node.protocol)} · ${node.port}`
})));
const proxyTypeOptions = [
  { value: "socks5", label: "SOCKS5" },
  { value: "http", label: "HTTP CONNECT" }
];
const languageOptions = [
  { value: "zh-CN", label: "简体中文" },
  { value: "en", label: "English" }
];
const outboundStrategyOptions = computed(() => [
  { value: "prefer_ipv4", label: tr("优先 IPv4（推荐，避免 IPv6 漂移）", "Prefer IPv4 (Recommended)") },
  { value: "ipv4_only", label: tr("仅 IPv4（彻底屏蔽出站 IPv6）", "IPv4 Only") },
  { value: "as_is", label: tr("系统默认双栈", "System Default (Dual-Stack)") }
]);
const trafficBillingModeOptions = computed(() => [
  { value: "bidirectional", label: tr("双向合计（入站 + 出站）", "Bidirectional (In + Out)") },
  { value: "upload_only", label: tr("仅统计出站上传", "Upload Only (Outbound)") },
  { value: "max", label: tr("取入站/出站较大值", "Max of In / Out") }
]);

const countryNamesZh: Record<string, string> = {
  AR: "阿根廷", AU: "澳大利亚", AT: "奥地利", BE: "比利时", BR: "巴西", CA: "加拿大",
  CL: "智利", CN: "中国", CO: "哥伦比亚", CZ: "捷克", DK: "丹麦", FI: "芬兰", FR: "法国",
  DE: "德国", GR: "希腊", HK: "中国香港", HU: "匈牙利", IN: "印度", ID: "印度尼西亚",
  IE: "爱尔兰", IL: "以色列", IT: "意大利", JP: "日本", KR: "韩国", MY: "马来西亚",
  MX: "墨西哥", NL: "荷兰", NZ: "新西兰", NO: "挪威", PH: "菲律宾", PL: "波兰", PT: "葡萄牙",
  RO: "罗马尼亚", RU: "俄罗斯", SG: "新加坡", SK: "斯洛伐克", ZA: "南非", ES: "西班牙",
  SE: "瑞典", CH: "瑞士", TW: "中国台湾", TH: "泰国", TR: "土耳其", UA: "乌克兰", AE: "阿联酋",
  GB: "英国", US: "美国", VN: "越南"
};
function displayDateTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(language.value);
}

const countryOptions = computed(() => {
  const names = new Intl.DisplayNames([language.value], { type: "region" });
  const namesChinese = new Intl.DisplayNames(["zh-CN"], { type: "region" });
  const namesEnglish = new Intl.DisplayNames(["en"], { type: "region" });
  return ISO_COUNTRY_CODES.map(code => {
    const fullName = names.of(code) || (language.value === "zh-CN" ? countryNamesZh[code] : code) || code;
    return {
      value: code,
      label: `${code} · ${fullName}`,
      flagCode: code,
      searchText: `${namesChinese.of(code) || ""} ${namesEnglish.of(code) || ""}`
    };
  });
});

const subscriptionProfiles = computed<Array<{
  format: SubscriptionFormat; label: string; description: string
}>>(() => [
  { format: "auto", label: tr("自动适配", "Auto"), description: tr("一条链接按客户端自动返回最佳格式", "One URL adapts automatically to each client") },
  { format: "base64", label: tr("普通订阅", "Standard"), description: tr("包含所有可导出的节点订阅链接", "Contains all exportable node links") },
  { format: "v2rayn", label: "v2rayN", description: tr("适用于 Windows 版 v2rayN", "For v2rayN on Windows") },
  { format: "shadowrocket", label: "Shadowrocket", description: tr("适用于 iPhone、iPad 和 macOS", "For iPhone, iPad, and macOS") },
  {
    format: "clash",
    label: "Clash",
    description: clashSubscriptionProfile.value === "global"
      ? tr("Mihomo / Clash 极简全局配置", "Mihomo / Clash minimal global YAML")
      : tr("Mihomo / FlClash 防 DNS 泄露分流配置", "Mihomo / FlClash anti-DNS-leak split YAML")
  },
  { format: "singbox", label: "sing-box", description: tr("sing-box JSON 配置", "sing-box JSON configuration") }
]);

const countryCode = computed(() => String(systemInfo.value.countryCode || "").toUpperCase());

const publicAddresses = computed(() => {
  const configured = publicHost.value.trim().replace(/^\[|\]$/g, "");
  let ipv4 = String(systemInfo.value.ipv4 || "");
  let ipv6 = String(systemInfo.value.ipv6 || "");
  let hostname = "";
  const ipv4Parts = configured.split(".");
  const configuredIsIPv4 = ipv4Parts.length === 4 &&
    ipv4Parts.every(part => /^\d{1,3}$/.test(part) && Number(part) <= 255);
  if (configuredIsIPv4) ipv4 = configured;
  else if (configured.includes(":")) ipv6 = configured;
  else hostname = configured;
  return [
    hostname ? { label: tr("主机", "Host"), value: hostname } : null,
    ipv4 ? { label: "IPv4", value: ipv4 } : null,
    ipv6 ? { label: "IPv6", value: ipv6 } : null
  ].filter((entry): entry is { label: string; value: string } => entry !== null);
});

const cycleRxBytes = computed(() => status.value?.network.cycleRxBytes ?? status.value?.network.downloadTotalBytes ?? 0);
const cycleTxBytes = computed(() => status.value?.network.cycleTxBytes ?? status.value?.network.uploadTotalBytes ?? 0);
const cycleUsedBytes = computed(() => {
  if (status.value?.network.cycleUsedBytes !== undefined) return status.value.network.cycleUsedBytes;
  return cycleRxBytes.value + cycleTxBytes.value;
});
const cycleQuotaBytes = computed(() => status.value?.network.cycleQuotaBytes ?? 0);
const trafficQuotaPercent = computed(() => {
  if (cycleQuotaBytes.value <= 0) return 0;
  return (cycleUsedBytes.value / cycleQuotaBytes.value) * 100;
});
const trafficSummaryDetail = computed(() => {
  const used = bytes(cycleUsedBytes.value);
  const start = status.value?.network.cycleStart || "";
  const parts: string[] = [];
  if (cycleQuotaBytes.value > 0) {
    parts.push(`${used} / ${bytes(cycleQuotaBytes.value)}`);
  } else {
    parts.push(used);
  }
  if (start) {
    parts.push(tr(`周期起 ${start}`, `Since ${start}`));
  }
  return parts.join(" · ");
});
const trafficUsageHeadline = computed(() => {
  if (cycleQuotaBytes.value > 0) return `${trafficQuotaPercent.value.toFixed(1)}%`;
  return bytes(cycleUsedBytes.value);
});
const trafficUsageLine = computed(() => {
  if (cycleQuotaBytes.value > 0) return `${bytes(cycleUsedBytes.value)} / ${bytes(cycleQuotaBytes.value)}`;
  return bytes(cycleUsedBytes.value);
});
const trafficBreakdownTitle = computed(() => {
  const start = status.value?.network.cycleStart || "";
  return `${tr("本月 (入 | 出)", "Monthly (In | Out)")}：${bytes(cycleRxBytes.value)} | ${bytes(cycleTxBytes.value)}${start ? ` · ${tr("周期起", "Since")} ${start}` : ""}`;
});
const allTimeTotalBytes = computed(() => {
  const network = status.value?.network;
  if (!network) return 0;
  const rx = network.allTimeRxBytes ?? network.downloadTotalBytes ?? 0;
  const tx = network.allTimeTxBytes ?? network.uploadTotalBytes ?? 0;
  return rx + tx;
});
const ioRxPercent = computed(() => {
  const total = cycleRxBytes.value + cycleTxBytes.value;
  return total > 0 ? Math.min(100, (cycleRxBytes.value / total) * 100) : 0;
});
const ioTxPercent = computed(() => {
  const total = cycleRxBytes.value + cycleTxBytes.value;
  return total > 0 ? Math.min(100, (cycleTxBytes.value / total) * 100) : 0;
});
const networkTrend = computed(() => {
  const firstSample = {
    down: Math.max(0, Number(status.value?.network.downloadBytesPerSecond) || 0),
    up: Math.max(0, Number(status.value?.network.uploadBytesPerSecond) || 0)
  };
  const raw = networkHistory.value.length ? networkHistory.value.slice(-NETWORK_HISTORY_SIZE) : [firstSample];
  const series = raw.length >= NETWORK_HISTORY_SIZE
    ? raw
    : [...Array.from({ length: NETWORK_HISTORY_SIZE - raw.length }, () => raw[0]), ...raw];
  const peak = Math.max(...series.map(point => Math.max(point.down, point.up)), 0);
  const scale = Math.max(peak, 1);
  const width = 360;
  const height = 72;
  const padLeft = 4;
  const padRight = 4;
  const padTop = 8;
  const padBottom = 6;
  const plotWidth = width - padLeft - padRight;
  const plotHeight = height - padTop - padBottom;
  const baseline = height - padBottom;
  const toPoints = (key: "down" | "up") => series.map((point, index) => ({
    x: padLeft + (plotWidth * index) / (series.length - 1),
    y: baseline - (Math.max(0, point[key]) / scale) * plotHeight
  }));
  const downPoints = toPoints("down");
  const upPoints = toPoints("up");
  const linePath = (points: Array<{ x: number; y: number }>) => {
    if (!points.length) return "";
    let d = `M ${points[0].x.toFixed(1)} ${points[0].y.toFixed(1)}`;
    for (let index = 1; index < points.length; index++) {
      const previous = points[index - 1];
      const current = points[index];
      const controlX = ((previous.x + current.x) / 2).toFixed(1);
      d += ` C ${controlX} ${previous.y.toFixed(1)} ${controlX} ${current.y.toFixed(1)} ${current.x.toFixed(1)} ${current.y.toFixed(1)}`;
    }
    return d;
  };
  const downLine = linePath(downPoints);
  const upLine = linePath(upPoints);
  const first = downPoints[0];
  const lastDown = downPoints[downPoints.length - 1];
  const lastUp = upPoints[upPoints.length - 1];
  const downArea = `${downLine} L ${lastDown.x.toFixed(1)} ${baseline} L ${first.x.toFixed(1)} ${baseline} Z`;
  return { downLine, upLine, downArea, downLast: lastDown, upLast: lastUp, peak };
});
const fleetTotalDownloadRate = computed(() => (Number(status.value?.network.downloadBytesPerSecond) || 0) + fleetServers.value.reduce((sum, server) => sum + (Number(server.runtime?.rxBytesPerSecond) || 0), 0));
const fleetTotalUploadRate = computed(() => (Number(status.value?.network.uploadBytesPerSecond) || 0) + fleetServers.value.reduce((sum, server) => sum + (Number(server.runtime?.txBytesPerSecond) || 0), 0));
const fleetTotalUsedBytes = computed(() => cycleUsedBytes.value + fleetServers.value.reduce((sum, server) => sum + (Number(server.cycleUsedBytes) || 0), 0));
const fleetTotalQuotaBytes = computed(() => cycleQuotaBytes.value + fleetServers.value.reduce((sum, server) => sum + (Number(server.quotaBytes) || 0), 0));
const fleetNearestExpiryDays = computed<number | null>(() => {
  const days = [
    fleetOverview.value?.local.daysUntilExpiry,
    ...fleetServers.value.map(server => server.daysUntilExpiry)
  ].filter((value): value is number => typeof value === "number" && Number.isFinite(value));
  return days.length ? Math.min(...days) : null;
});
const coreVersionLabel = computed(() => {
  const raw = String(status.value?.services.singBoxVersion || "").trim();
  if (!raw || raw.toLowerCase() === "mock") return systemInfo.value.mockMode ? "mock" : "sing-box";
  return `sing-box ${raw.startsWith("v") ? raw : `v${raw}`}`;
});
const outboundStrategyText = computed(() => outboundQuickOptions.value.find(option => option.value === outboundStrategy.value)?.label ?? outboundStrategy.value);
interface ActivityRow { id: string; level: "info" | "warn" | "error"; message: string; time: string; title: string }
const activityRows = computed<ActivityRow[]>(() => {
  const rows: ActivityRow[] = [];
  const events = Array.isArray(status.value?.events) ? status.value.events : [];
  for (const event of events) {
    if (rows.length >= 3) break;
    const rawLevel = String(event.level || "info").toLowerCase();
    const level: ActivityRow["level"] = rawLevel === "error" || rawLevel === "err" ? "error" : rawLevel === "warn" || rawLevel === "warning" ? "warn" : "info";
    const message = String(event.message || event.code || "");
    rows.push({ id: `event-${event.id}`, level, message, time: relativeTimeLabel(event.createdAt), title: event.createdAt ? `${message} · ${event.createdAt}` : message });
  }
  if (rows.length < 3) {
    const serviceState = status.value?.services.singBox === "active" ? tr("运行中", "running") : String(status.value?.services.singBox || tr("未知", "unknown"));
    const configVersion = status.value?.services.configVersion ?? 0;
    const message = tr(`核心服务 · sing-box ${serviceState} · 配置 #${configVersion}`, `Core · sing-box ${serviceState} · config #${configVersion}`);
    rows.push({ id: "fallback-core", level: status.value?.services.singBox === "active" ? "info" : "warn", message, time: tr("实时", "Live"), title: message });
  }
  if (rows.length < 3) {
    const os = String(systemInfo.value.os || "Linux");
    const arch = String(systemInfo.value.arch || "amd64");
    const iface = status.value?.network.interface || "—";
    const message = tr(`主机环境 · ${os} · ${arch} · 网卡 ${iface}`, `Host · ${os} · ${arch} · iface ${iface}`);
    rows.push({ id: "fallback-host", level: "info", message, time: tr("实时", "Live"), title: message });
  }
  if (rows.length < 3) {
    const message = tr(`出站策略 · ${outboundStrategyText.value}`, `Outbound · ${outboundStrategyText.value}`);
    rows.push({ id: "fallback-outbound", level: "info", message, time: tr("实时", "Live"), title: message });
  }
  return rows;
});
const enabledNodeCount = computed(() => regularNodes.value.filter(node => node.enabled).length);
const nodesFooterSummary = computed(() => {
  if (!regularNodes.value.length) return tr("推荐部署 Reality + Hysteria2 双协议", "Recommended: Reality + Hysteria2");
  const labels = Array.from(new Set(regularNodes.value.map(node => protocolLabel(node.protocol))));
  return labels.join(" · ");
});
const nodesFooterMeta = computed(() => {
  if (!regularNodes.value.length) return tr("0 个节点", "0 nodes");
  if (regularNodes.value.length > 2) return tr(`共 ${regularNodes.value.length} 个 · 可滚动`, `${regularNodes.value.length} total · scroll`);
  return tr("端口 ", "Ports ") + regularNodes.value.map(node => node.port).join(" / ");
});
const monitorsFooterSummary = computed(() => {
  if (!fleetMonitors.value.length) return tr("支持 HTTP / TCP / systemd", "HTTP / TCP / systemd");
  if (abnormalMonitors.value.length > 0) {
    return tr(`共 ${fleetMonitors.value.length} 项 · ${abnormalMonitors.value.length} 项异常`, `${fleetMonitors.value.length} checks · ${abnormalMonitors.value.length} alert`);
  }
  return tr(`共 ${fleetMonitors.value.length} 项 · 全部正常`, `${fleetMonitors.value.length} checks · all healthy`);
});
const monitorsAverageLatency = computed<number | null>(() => {
  const samples = fleetMonitors.value.filter(monitor => monitor.lastStatus === "up" && monitor.lastCheckedAt > 0 && monitor.lastLatencyMs > 0);
  if (!samples.length) return null;
  const total = samples.reduce((sum, monitor) => sum + monitor.lastLatencyMs, 0);
  return Math.round(total / samples.length);
});
const sortedMonitors = computed(() => {
  const rank = (status: string) => status === "down" ? 0 : status === "degraded" ? 1 : status === "unknown" ? 2 : 3;
  return [...fleetMonitors.value].sort((left, right) => rank(left.lastStatus) - rank(right.lastStatus));
});
const remoteOnlineCount = computed(() => fleetServers.value.filter(server => server.online).length);
const BUILTIN_DIRECT_DOMAINS = new Set([
  "spaceship.com", "spaceship-cdn.com", "namecheap.com", "porkbun.com", "dynadot.com", "namesilo.com", "wise.com"
]);
const directCustomDomains = computed(() => subscriptionRules.directDomains.filter(domain => !BUILTIN_DIRECT_DOMAINS.has(domain)));
const proxyCustomDomains = computed(() => [...subscriptionRules.proxyDomains]);
const quickSubscribeOptions = computed<Array<{ value: QuickSubscribeChoice; label: string; title?: string }>>(() => [
  { value: "auto", label: tr("自动", "Auto"), title: tr("一条链接按客户端自动适配", "Auto-detect client format") },
  { value: "clash-split", label: "Clash" },
  { value: "clash-global", label: tr("全局", "Global") },
  { value: "shadowrocket", label: tr("小火箭", "Rocket"), title: "Shadowrocket" },
  { value: "v2rayn", label: "v2rayN" },
  { value: "singbox", label: "sing-box" }
]);
const primaryAddress = computed(() => publicAddresses.value[0]?.value ?? "");
const upMonitorCount = computed(() => fleetMonitors.value.filter(monitor => monitor.lastStatus === "up").length);
const abnormalMonitors = computed(() => fleetMonitors.value.filter(monitor => monitor.lastStatus === "down" || monitor.lastStatus === "degraded"));

const outboundQuickOptions = computed<Array<{ value: OutboundStrategy; label: string }>>(() => [
  { value: "prefer_ipv4", label: tr("优先 IPv4", "Prefer IPv4") },
  { value: "ipv4_only", label: tr("仅 IPv4", "IPv4 Only") },
  { value: "as_is", label: tr("双栈默认", "Dual-Stack") }
]);

let lastEventAt = 0;
let eventSource: EventSource | null = null;
let eventWatchdog: number | null = null;
let noticeTimer: number | null = null;
let subscriptionCopyTimer: number | null = null;
let previewCopyTimer: number | null = null;

watch(notice, value => {
  if (noticeTimer !== null) window.clearTimeout(noticeTimer);
  noticeTimer = null;
  if (!value) return;
  const currentNotice = value;
  noticeTimer = window.setTimeout(() => {
    if (notice.value === currentNotice) notice.value = "";
    noticeTimer = null;
  }, 3000);
});

applyTheme(theme.value);

function readAddressBlurPreference(): boolean {
  try {
    return window.localStorage.getItem("jui-public-address-visible") !== "true";
  } catch {
    return true;
  }
}

function readThemePreference(): "light" | "dark" {
  try {
    const saved = window.localStorage.getItem("jui-theme");
    if (saved === "light" || saved === "dark") return saved;
    return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  } catch {
    return "light";
  }
}

function tr(chinese: string, english: string) {
  return language.value === "en" ? english : chinese;
}

function applyLanguage(value: Language) {
  language.value = value;
  document.documentElement.lang = value;
}

function applyTheme(mode: "light" | "dark") {
  document.documentElement.dataset.theme = mode;
}

function toggleTheme() {
  theme.value = theme.value === "light" ? "dark" : "light";
  applyTheme(theme.value);
  try {
    window.localStorage.setItem("jui-theme", theme.value);
  } catch {
    // Theme switching remains available when storage is unavailable.
  }
}

function togglePublicAddressVisibility() {
  publicAddressBlurred.value = !publicAddressBlurred.value;
  try {
    window.localStorage.setItem("jui-public-address-visible", String(!publicAddressBlurred.value));
  } catch {
    // Privacy state still works for this session when storage is unavailable.
  }
}

function openModal(key: Exclude<ModalKey, "">) {
  activeModal.value = key;
}

function closeModal() {
  activeModal.value = "";
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key !== "Escape") return;
  if (showNodeForm.value) {
    closeNodeForm();
    return;
  }
  if (showCommonNodes.value) {
    showCommonNodes.value = false;
    return;
  }
  if (showLocalMetaModal.value) {
    showLocalMetaModal.value = false;
    return;
  }
  if (showServerModal.value) {
    showServerModal.value = false;
    return;
  }
  if (showMonitorModal.value) {
    showMonitorModal.value = false;
    return;
  }
  if (showInstallModal.value) {
    showInstallModal.value = false;
    return;
  }
  if (detailTarget.value !== null) {
    detailTarget.value = null;
    return;
  }
  if (activeModal.value) closeModal();
}

function openPreviewModal() {
  activeModal.value = "preview";
  void loadClashPreview(clashSubscriptionProfile.value);
}

function openBulkRulesModal() {
  rulesForm.directText = subscriptionRules.directDomains.join("\n");
  rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
  rulesForm.blockQuic = subscriptionRules.blockQuic;
  openModal("rulesBulk");
}

async function setQuickOutboundStrategy(strategy: OutboundStrategy) {
  if (outboundStrategy.value === strategy) return;
  await act(async () => {
    const result = await request<{ strategy: OutboundStrategy }>("/api/v1/settings/outbound-strategy", {
      method: "PUT",
      body: JSON.stringify({ strategy })
    });
    outboundStrategy.value = result.strategy;
    outboundStrategyDraft.value = result.strategy;
    await loadStatus().catch(() => undefined);
    notice.value = tr("原生出站 IP 策略已生效", "Native outbound IP strategy applied");
  });
}

async function addQuickDomain(kind: "direct" | "proxy") {
  const domain = quickDomain.value.trim().toLowerCase();
  if (!domain) {
    notice.value = tr("请输入要添加的域名，例如 zhihu.com", "Enter a domain to add, e.g. zhihu.com");
    return;
  }
  await act(async () => {
    const directDomains = [...subscriptionRules.directDomains];
    const proxyDomains = [...subscriptionRules.proxyDomains];
    const target = kind === "direct" ? directDomains : proxyDomains;
    if (!target.includes(domain)) target.push(domain);
    const updated = await request<SubscriptionRules>("/api/v1/settings/subscription-rules", {
      method: "PUT",
      body: JSON.stringify({ directDomains, proxyDomains, blockQuic: subscriptionRules.blockQuic })
    });
    subscriptionRules.directDomains = updated.directDomains ?? [];
    subscriptionRules.proxyDomains = updated.proxyDomains ?? [];
    subscriptionRules.blockQuic = updated.blockQuic;
    rulesForm.directText = subscriptionRules.directDomains.join("\n");
    rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
    rulesForm.blockQuic = subscriptionRules.blockQuic;
    quickDomain.value = "";
    notice.value = kind === "direct"
      ? tr(`已添加直连域名：${domain}`, `Direct domain added: ${domain}`)
      : tr(`已添加代理域名：${domain}`, `Proxy domain added: ${domain}`);
  });
}

function fleetServerTraffic(server: RemoteServerView) {
  if (server.quotaBytes > 0) return `${bytes(server.cycleUsedBytes)} / ${bytes(server.quotaBytes)}`;
  return bytes(server.cycleUsedBytes);
}

function serverTrafficPercent(server: RemoteServerView) {
  if (server.quotaBytes <= 0) return 0;
  return Math.min(100, server.cycleUsedBytes / server.quotaBytes * 100);
}

function fleetServerExpiry(server: RemoteServerView) {
  if (server.daysUntilExpiry !== undefined && server.daysUntilExpiry !== null) {
    return server.daysUntilExpiry < 0
      ? tr(`已过期 ${Math.abs(server.daysUntilExpiry)} 天`, `Expired ${Math.abs(server.daysUntilExpiry)}d`)
      : tr(`剩 ${server.daysUntilExpiry} 天`, `${server.daysUntilExpiry}d left`);
  }
  return tr(`重置 ${server.resetDaysLeft} 天`, `Reset in ${server.resetDaysLeft}d`);
}

function localServerExpiry() {
  const days = fleetOverview.value?.local.daysUntilExpiry;
  if (days !== undefined && days !== null) {
    return days < 0
      ? tr(`已过期 ${Math.abs(days)} 天`, `Expired ${Math.abs(days)}d`)
      : tr(`剩 ${days} 天`, `${days}d left`);
  }
  return tr("本机", "Local");
}

function safeExternalURL(raw?: string): string {
  const trimmed = (raw || "").trim();
  if (!trimmed) return "";
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
      return parsed.toString();
    }
  } catch {
    // Reject malformed or non-HTTP(S) URLs.
  }
  return "";
}

function billingModeLabel(mode?: string) {
  if (mode === "upload_only") return tr("仅出站上传", "Upload Only");
  if (mode === "max") return tr("取入站/出站较大值", "Max of In / Out");
  return tr("双向合计", "Bidirectional");
}

function countryLabel(code?: string) {
  const upper = (code || "").trim().toUpperCase();
  if (!upper) return "—";
  const matched = countryOptions.value.find(item => item.value === upper);
  return matched ? matched.label : upper;
}

interface ServerDetailView {
  isLocal: boolean;
  server?: RemoteServerView;
  name: string;
  role: string;
  countryCode: string;
  state: "online" | "offline" | "waiting";
  stateLabel: string;
  provider: string;
  providerUrl: string;
  safeProviderUrl: string;
  host: string;
  hostname: string;
  ipv4: string;
  ipv6: string;
  expiresAt: string;
  daysUntilExpiry?: number;
  notes: string;
  os: string;
  kernel: string;
  arch: string;
  virtualization: string;
  cpuModel: string;
  cpuCores: number;
  versionLabel: string;
  cpuPercent: number;
  load: number[];
  memoryUsed: number;
  memoryTotal: number;
  memoryPercent: number;
  diskUsed: number;
  diskTotal: number;
  diskPercent: number;
  uptimeSeconds: number;
  iface: string;
  rxRate: number;
  txRate: number;
  cycleUsedBytes: number;
  quotaBytes: number;
  quotaPercent: number;
  billingMode: string;
  resetDay: number;
  resetDaysLeft?: number;
  cycleRx: number;
  cycleTx: number;
  totalRx: number;
  totalTx: number;
  lastSeenAt?: number;
  systemdUnits: Array<{ name: string; state: string }>;
  monitors: ServiceMonitorView[];
}

const detailView = computed<ServerDetailView | null>(() => {
  if (detailTarget.value === null) return null;
  if (detailTarget.value === "local") {
    const local = fleetOverview.value?.local;
    const provider = local?.provider || "";
    const providerUrl = local?.providerUrl || "";
    const online = status.value?.services.singBox === "active";
    const info = systemInfo.value;
    const localMonitors = fleetMonitors.value.filter(item => item.serverId === 0);
    const units: Array<{ name: string; state: string }> = [];
    if (status.value?.services.jui) units.push({ name: "j-ui.service", state: status.value.services.jui });
    if (status.value?.services.singBox) units.push({ name: "j-ui-sing-box.service", state: status.value.services.singBox });
    return {
      isLocal: true,
      name: serverName.value || local?.name || "J-UI",
      role: tr("主控", "Hub"),
      countryCode: countryCode.value || local?.countryCode || "",
      state: online ? "online" : "offline",
      stateLabel: online ? tr("在线", "Online") : tr("异常", "Degraded"),
      provider,
      providerUrl,
      safeProviderUrl: safeExternalURL(providerUrl),
      host: publicHost.value || local?.host || "",
      hostname: local?.hostname || String(info.hostname || ""),
      ipv4: local?.ipv4 || String(info.ipv4 || ""),
      ipv6: local?.ipv6 || String(info.ipv6 || ""),
      expiresAt: local?.expiresAt || "",
      daysUntilExpiry: local?.daysUntilExpiry,
      notes: local?.notes || "",
      os: local?.os || String(info.os || ""),
      kernel: local?.kernel || String(info.kernel || ""),
      arch: local?.arch || String(info.arch || ""),
      virtualization: local?.virtualization || String(info.virtualization || ""),
      cpuModel: local?.cpuModel || String(info.cpuModel || ""),
      cpuCores: local?.cpuCores || Number(info.cpuCores || 0),
      versionLabel: coreVersionLabel.value,
      cpuPercent: status.value?.cpuPercent ?? 0,
      load: status.value?.load ?? [],
      memoryUsed: status.value?.memory.usedBytes ?? 0,
      memoryTotal: status.value?.memory.totalBytes ?? 0,
      memoryPercent: status.value?.memory.percent ?? 0,
      diskUsed: status.value?.disk.usedBytes ?? 0,
      diskTotal: status.value?.disk.totalBytes ?? 0,
      diskPercent: status.value?.disk.percent ?? 0,
      uptimeSeconds: status.value?.uptimeSeconds ?? local?.uptimeSeconds ?? 0,
      iface: status.value?.network.interface || "",
      rxRate: status.value?.network.downloadBytesPerSecond ?? 0,
      txRate: status.value?.network.uploadBytesPerSecond ?? 0,
      cycleUsedBytes: cycleUsedBytes.value,
      quotaBytes: cycleQuotaBytes.value,
      quotaPercent: cycleQuotaBytes.value > 0 ? Math.min(100, trafficQuotaPercent.value) : 0,
      billingMode: status.value?.network.billingMode || trafficForm.billingMode,
      resetDay: status.value?.network.resetDay ?? trafficForm.resetDay ?? 1,
      cycleRx: cycleRxBytes.value,
      cycleTx: cycleTxBytes.value,
      totalRx: status.value?.network.allTimeRxBytes ?? status.value?.network.downloadTotalBytes ?? 0,
      totalTx: status.value?.network.allTimeTxBytes ?? status.value?.network.uploadTotalBytes ?? 0,
      systemdUnits: units,
      monitors: localMonitors
    };
  }
  const server = fleetServers.value.find(item => item.id === detailTarget.value);
  if (!server) return null;
  const rt = server.runtime;
  const units = Object.entries(rt?.systemdUnits ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, state]) => ({ name, state }));
  return {
    isLocal: false,
    server,
    name: server.name,
    role: server.role,
    countryCode: server.countryCode,
    state: server.state,
    stateLabel: server.state === "online" ? tr("在线", "Online") : server.state === "waiting" ? tr("待接入", "Waiting") : tr("离线", "Offline"),
    provider: server.provider || "",
    providerUrl: server.providerUrl || "",
    safeProviderUrl: safeExternalURL(server.providerUrl),
    host: server.host || "",
    hostname: rt?.hostname || "",
    ipv4: rt?.ipv4 || "",
    ipv6: rt?.ipv6 || "",
    expiresAt: server.expiresAt || "",
    daysUntilExpiry: server.daysUntilExpiry,
    notes: server.notes || "",
    os: rt?.os || "",
    kernel: rt?.kernel || "",
    arch: rt?.arch || "",
    virtualization: rt?.virtualization || "",
    cpuModel: rt?.cpuModel || "",
    cpuCores: rt?.cpuCores || 0,
    versionLabel: rt?.agentVersion ? `j-ui-agent v${rt.agentVersion}` : "—",
    cpuPercent: rt?.cpuPercent ?? 0,
    load: rt?.load ?? [],
    memoryUsed: rt?.memory.usedBytes ?? 0,
    memoryTotal: rt?.memory.totalBytes ?? 0,
    memoryPercent: rt?.memory.percent ?? 0,
    diskUsed: rt?.disk.usedBytes ?? 0,
    diskTotal: rt?.disk.totalBytes ?? 0,
    diskPercent: rt?.disk.percent ?? 0,
    uptimeSeconds: rt?.uptimeSeconds ?? 0,
    iface: rt?.interface || server.iface || "",
    rxRate: rt?.rxBytesPerSecond ?? 0,
    txRate: rt?.txBytesPerSecond ?? 0,
    cycleUsedBytes: server.cycleUsedBytes,
    quotaBytes: server.quotaBytes,
    quotaPercent: serverTrafficPercent(server),
    billingMode: server.billingMode || "bidirectional",
    resetDay: server.resetDay || 1,
    resetDaysLeft: server.resetDaysLeft,
    cycleRx: server.cycleRx,
    cycleTx: server.cycleTx,
    totalRx: server.totalRx,
    totalTx: server.totalTx,
    lastSeenAt: server.lastSeenAt,
    systemdUnits: units,
    monitors: fleetMonitors.value.filter(item => item.serverId === server.id)
  };
});

function openServerDetail(target: "local" | number) {
  detailTarget.value = target;
}

function closeServerDetail() {
  detailTarget.value = null;
}

async function copyDetailField(label: string, value: string) {
  if (!value) return;
  await act(async () => {
    await writeClipboardText(value);
    notice.value = tr(`已复制${label}`, `${label} copied`);
  });
}

function openLocalMetaModal() {
  const local = fleetOverview.value?.local;
  localMetaError.value = "";
  localMetaForm.provider = local?.provider ?? "";
  localMetaForm.providerUrl = local?.providerUrl ?? "";
  localMetaForm.expiresAt = local?.expiresAt ?? "";
  localMetaForm.notes = local?.notes ?? "";
  showLocalMetaModal.value = true;
}

async function saveLocalMetaModal() {
  localMetaError.value = "";
  localMetaSaving.value = true;
  try {
    const result = await request<{ local: FleetOverview["local"] }>("/api/v1/fleet/local", {
      method: "PUT",
      body: JSON.stringify({
        provider: localMetaForm.provider,
        providerUrl: localMetaForm.providerUrl,
        expiresAt: localMetaForm.expiresAt,
        notes: localMetaForm.notes
      })
    });
    if (fleetOverview.value) {
      fleetOverview.value = { ...fleetOverview.value, local: result.local };
    } else {
      await loadFleetOverview().catch(() => undefined);
    }
    showLocalMetaModal.value = false;
    notice.value = tr("本机信息已更新", "Local server info updated");
  } catch (caught) {
    localMetaError.value = apiErrorMessage(caught, tr("保存本机信息失败", "Failed to save local server info"));
  } finally {
    localMetaSaving.value = false;
  }
}

function editCurrentDetailServer() {
  const current = detailView.value;
  if (!current) return;
  if (current.isLocal) {
    openLocalMetaModal();
    return;
  }
  if (current.server) {
    openEditServerModal(current.server);
  }
}

function monitorServerLabelFor(monitor: ServiceMonitorView) {
  if (monitor.serverId === 0) return tr("本机", "Local");
  return monitor.serverName || `#${monitor.serverId}`;
}

async function toggleQuicBlock() {
  await act(async () => {
    const updated = await request<SubscriptionRules>("/api/v1/settings/subscription-rules", {
      method: "PUT",
      body: JSON.stringify({
        directDomains: subscriptionRules.directDomains,
        proxyDomains: subscriptionRules.proxyDomains,
        blockQuic: !subscriptionRules.blockQuic
      })
    });
    subscriptionRules.blockQuic = updated.blockQuic;
    rulesForm.blockQuic = updated.blockQuic;
    notice.value = updated.blockQuic ? tr("已开启 QUIC 拦截", "QUIC blocking enabled") : tr("已关闭 QUIC 拦截", "QUIC blocking disabled");
  });
}

function monitorKindTag(monitor: ServiceMonitorView) {
  if (monitor.kind === "http") return monitor.target.startsWith("https://") ? "HTTPS" : "HTTP";
  if (monitor.kind === "tcp") return "TCP";
  return "systemd";
}

function monitorHomeStatus(monitor: ServiceMonitorView) {
  if (monitor.lastStatus === "down") {
    return monitor.lastError ? `${monitor.lastError}${monitor.lastCheckedAt ? ` · ${monitor.lastLatencyMs} ms` : ""}` : tr("异常", "Down");
  }
  if (monitor.lastStatus === "degraded") {
    return monitor.lastError || tr("证书即将过期", "Certificate expiring");
  }
  const parts: string[] = [];
  if (monitor.lastCheckedAt) parts.push(`${monitor.lastLatencyMs} ms`);
  if (monitor.certDaysLeft >= 0) parts.push(tr(`证书剩 ${monitor.certDaysLeft} 天`, `cert ${monitor.certDaysLeft}d`));
  return parts.length ? parts.join(" · ") : tr("未检测", "Unchecked");
}

function relativeTimeLabel(value: string) {
  const time = Date.parse(value);
  if (!Number.isFinite(time)) return "";
  const diff = Math.max(0, Date.now() - time);
  if (diff < 60_000) return tr("刚刚", "now");
  if (diff < 3_600_000) return tr(`${Math.floor(diff / 60_000)}分前`, `${Math.floor(diff / 60_000)}m ago`);
  if (diff < 86_400_000) return tr(`${Math.floor(diff / 3_600_000)}小时前`, `${Math.floor(diff / 3_600_000)}h ago`);
  return tr(`${Math.floor(diff / 86_400_000)}天前`, `${Math.floor(diff / 86_400_000)}d ago`);
}

function monitorRowStatus(monitor: ServiceMonitorView) {
  if (monitor.lastStatus === "down") return tr("检测失败", "Check failed");
  if (monitor.lastStatus === "degraded") return monitor.lastError || tr("证书即将过期", "Certificate expiring");
  const parts: string[] = [];
  if (monitor.lastCheckedAt) parts.push(`${monitor.lastLatencyMs} ms`);
  if (monitor.certDaysLeft >= 0) parts.push(tr(`证 ${monitor.certDaysLeft}天`, `cert ${monitor.certDaysLeft}d`));
  return parts.length ? parts.join(" · ") : tr("未检测", "Unchecked");
}

function outboundName(node: NodeRecord) {
  return outbounds.value.find(item => item.id === node.outboundId)?.name ?? tr("VPS 原生", "Native VPS");
}

async function copyHomeClash() {
  if (!subscription.value) return;
  await act(async () => {
    clashSubscriptionProfile.value = "split";
    await writeClipboardText(subscriptionURL("clash"));
    notice.value = tr("已复制 Clash 订阅链接", "Clash subscription link copied");
  });
}

async function toggleIPv4Preference() {
  await setQuickOutboundStrategy(outboundStrategy.value === "prefer_ipv4" ? "as_is" : "prefer_ipv4");
}

function monitorPillMetric(monitor: ServiceMonitorView) {
  if (monitor.certDaysLeft >= 0) return tr(`证书 ${monitor.certDaysLeft} 天`, `Cert ${monitor.certDaysLeft}d`);
  if (monitor.lastCheckedAt && monitor.lastLatencyMs > 0) return `${monitor.lastLatencyMs} ms`;
  if (monitor.lastStatus === "down") return tr("异常", "Down");
  if (monitor.lastStatus === "unknown") return tr("未检测", "Unchecked");
  return `${monitor.lastLatencyMs} ms`;
}

function shortUptime(value = 0) {
  const days = Math.floor(value / 86400);
  const hours = Math.floor((value % 86400) / 3600);
  return language.value === "en" ? `${days}d ${hours}h` : `${days}天 ${hours}小时`;
}

async function loadLandingSummary() {
  try {
    const landing = await request<{ enabled: boolean }>("/api/v1/landing");
    landingEnabled.value = Boolean(landing.enabled);
  } catch {
    landingEnabled.value = false;
  }
}

async function removeQuickDomain(kind: "direct" | "proxy", domain: string) {
  await act(async () => {
    const directDomains = kind === "direct"
      ? subscriptionRules.directDomains.filter(item => item !== domain)
      : [...subscriptionRules.directDomains];
    const proxyDomains = kind === "proxy"
      ? subscriptionRules.proxyDomains.filter(item => item !== domain)
      : [...subscriptionRules.proxyDomains];
    const updated = await request<SubscriptionRules>("/api/v1/settings/subscription-rules", {
      method: "PUT",
      body: JSON.stringify({ directDomains, proxyDomains, blockQuic: subscriptionRules.blockQuic })
    });
    subscriptionRules.directDomains = updated.directDomains ?? [];
    subscriptionRules.proxyDomains = updated.proxyDomains ?? [];
    subscriptionRules.blockQuic = updated.blockQuic;
    rulesForm.directText = subscriptionRules.directDomains.join("\n");
    rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
    notice.value = tr(`已删除域名：${domain}`, `Domain removed: ${domain}`);
  });
}

function selectQuickSubscribe(choice: QuickSubscribeChoice) {
  quickSubscribeChoice.value = choice;
  if (choice === "clash-split") clashSubscriptionProfile.value = "split";
  else if (choice === "clash-global") clashSubscriptionProfile.value = "global";
}

function quickSubscribeFormat(): SubscriptionFormat {
  switch (quickSubscribeChoice.value) {
  case "auto":
    return "auto";
  case "clash-split":
    clashSubscriptionProfile.value = "split";
    return "clash";
  case "clash-global":
    clashSubscriptionProfile.value = "global";
    return "clash";
  case "shadowrocket":
    return "shadowrocket";
  case "v2rayn":
    return "v2rayn";
  default:
    return "singbox";
  }
}

async function copyQuickSubscription() {
  if (!subscription.value) return;
  await act(async () => {
    const format = quickSubscribeFormat();
    await writeClipboardText(subscriptionURL(format));
    notice.value = tr("订阅链接已复制", "Subscription link copied");
  });
}

function showQuickSubscriptionQR() {
  const format = quickSubscribeFormat();
  qrSubscriptionFormat.value = format;
  openModal("qr");
}

function openFleetServerAction(server: RemoteServerView, action: "edit" | "install") {
  if (action === "edit") openEditServerModal(server);
  else void showInstallForServer(server);
}

function fillServerForm(server: RemoteServerView | null) {
  serverForm.name = server?.name ?? "";
  serverForm.role = server?.role ?? "";
  serverForm.countryCode = server?.countryCode ?? "";
  serverForm.host = server?.host ?? "";
  serverForm.provider = server?.provider ?? "";
  serverForm.providerUrl = server?.providerUrl ?? "";
  serverForm.billingMode = server?.billingMode || "bidirectional";
  serverForm.resetDay = server?.resetDay || 1;
  serverForm.quotaGB = server && server.quotaBytes > 0 ? Number((server.quotaBytes / BYTES_PER_GIB).toFixed(2)) : 0;
  serverForm.expiresAt = server?.expiresAt ?? "";
  serverForm.notes = server?.notes ?? "";
  serverForm.calibratedUsedGB = "";
}

function openCreateServerModal() {
  serverFormError.value = "";
  editingServerId.value = null;
  fillServerForm(null);
  showServerModal.value = true;
}

function openEditServerModal(server: RemoteServerView) {
  serverFormError.value = "";
  editingServerId.value = server.id;
  fillServerForm(server);
  showServerModal.value = true;
}

function showInstallInfo(command: string, name: string) {
  installInfo.value = { command, name };
  installCopied.value = false;
  showInstallModal.value = true;
}

async function saveServerModal() {
  serverFormError.value = "";
  const quotaGB = Number(serverForm.quotaGB);
  if (!Number.isFinite(quotaGB) || quotaGB < 0) {
    serverFormError.value = tr("月配额不能为负数", "Monthly quota cannot be negative");
    return;
  }
  const resetDay = Math.trunc(Number(serverForm.resetDay));
  if (!Number.isFinite(resetDay) || resetDay < 1 || resetDay > 28) {
    serverFormError.value = tr("账单重置日必须在 1 到 28 之间", "Billing reset day must be between 1 and 28");
    return;
  }
  const payload: Record<string, unknown> = {
    name: serverForm.name, role: serverForm.role, countryCode: serverForm.countryCode, host: serverForm.host,
    provider: serverForm.provider, providerUrl: serverForm.providerUrl,
    billingMode: serverForm.billingMode, resetDay, quotaBytes: Math.round(quotaGB * BYTES_PER_GIB),
    expiresAt: serverForm.expiresAt, notes: serverForm.notes
  };
  if (editingServerId.value !== null) {
    const trimmed = String(serverForm.calibratedUsedGB ?? "").trim();
    if (trimmed !== "") {
      const calibratedGB = Number(trimmed);
      if (!Number.isFinite(calibratedGB) || calibratedGB < 0) {
        serverFormError.value = tr("校准流量必须是非负数字", "Calibrated traffic must be a non-negative number");
        return;
      }
      payload.calibratedUsedBytes = Math.round(calibratedGB * BYTES_PER_GIB);
    }
  }
  serverSaving.value = true;
  try {
    if (editingServerId.value !== null) {
      await request(`/api/v1/fleet/servers/${editingServerId.value}`, { method: "PUT", body: JSON.stringify(payload) });
      await loadFleetOverview().catch(() => undefined);
      showServerModal.value = false;
      notice.value = tr("服务器已更新", "Server updated");
    } else {
      const created = await request<{ server: RemoteServerView; agentToken: string; installCommand: string }>(
        "/api/v1/fleet/servers", { method: "POST", body: JSON.stringify(payload) }
      );
      issuedCommands[created.server.id] = created.installCommand;
      await loadFleetOverview().catch(() => undefined);
      showServerModal.value = false;
      showInstallInfo(created.installCommand, created.server.name);
      notice.value = tr("服务器已创建，请复制安装命令到目标 VPS", "Server created; copy the install command to the target VPS");
    }
  } catch (caught) {
    serverFormError.value = apiErrorMessage(caught, tr("保存服务器失败", "Failed to save server"));
  } finally {
    serverSaving.value = false;
  }
}

async function rotateServerToken() {
  if (editingServerId.value === null) return;
  const server = fleetServers.value.find(item => item.id === editingServerId.value);
  if (!confirm(tr("重置 Agent Token？旧 Token 会立即失效，需要重新安装或更新目标 VPS 配置。", "Reset the agent token? The old token stops working immediately."))) return;
  try {
    const result = await request<{ agentToken: string; installCommand: string }>(
      `/api/v1/fleet/servers/${editingServerId.value}/rotate-token`, { method: "POST" }
    );
    issuedCommands[editingServerId.value] = result.installCommand;
    showServerModal.value = false;
    showInstallInfo(result.installCommand, server?.name || "");
    notice.value = tr("Agent Token 已重置", "Agent token reset");
    await loadFleetOverview().catch(() => undefined);
  } catch (caught) {
    serverFormError.value = apiErrorMessage(caught, tr("重置 Token 失败", "Failed to reset token"));
  }
}

async function showInstallForServer(server: RemoteServerView) {
  if (issuedCommands[server.id]) {
    showInstallInfo(issuedCommands[server.id], server.name);
    return;
  }
  if (!confirm(tr("Token 仅在创建或重置时展示一次。是否重置 Token 并生成新的安装命令？", "The token is only shown once when created or reset. Reset the token to generate a new install command?"))) return;
  try {
    const result = await request<{ agentToken: string; installCommand: string }>(
      `/api/v1/fleet/servers/${server.id}/rotate-token`, { method: "POST" }
    );
    issuedCommands[server.id] = result.installCommand;
    showInstallInfo(result.installCommand, server.name);
    await loadFleetOverview().catch(() => undefined);
  } catch (caught) {
    error.value = apiErrorMessage(caught, tr("重置 Token 失败", "Failed to reset token"));
  }
}

async function copyInstallCommand() {
  if (!installInfo.value) return;
  await writeClipboardText(installInfo.value.command);
  if (installCopyTimer !== null) window.clearTimeout(installCopyTimer);
  installCopied.value = true;
  installCopyTimer = window.setTimeout(() => { installCopied.value = false; installCopyTimer = null; }, 1600);
  notice.value = tr("安装命令已复制", "Install command copied");
}

async function deleteServerConfirm(server: RemoteServerView) {
  if (!confirm(tr(`删除“${server.name}”及其全部业务监控？`, `Delete “${server.name}” and all of its monitors?`))) return;
  error.value = "";
  try {
    await request(`/api/v1/fleet/servers/${server.id}`, { method: "DELETE" });
    delete issuedCommands[server.id];
    await loadFleetOverview().catch(() => undefined);
    notice.value = tr("服务器已删除", "Server deleted");
  } catch (caught) {
    error.value = apiErrorMessage(caught, tr("删除服务器失败", "Failed to delete server"));
  }
}

function openCreateMonitorModal() {
  monitorFormError.value = "";
  editingMonitorId.value = null;
  monitorForm.serverId = 0;
  monitorForm.name = "";
  monitorForm.kind = "http";
  monitorForm.target = "";
  monitorForm.expectedStatus = 200;
  monitorForm.intervalSec = 60;
  monitorForm.timeoutSec = 8;
  monitorForm.enabled = true;
  showMonitorModal.value = true;
}

function openEditMonitorModal(monitor: ServiceMonitorView) {
  monitorFormError.value = "";
  editingMonitorId.value = monitor.id;
  monitorForm.serverId = monitor.serverId;
  monitorForm.name = monitor.name;
  monitorForm.kind = monitor.kind;
  monitorForm.target = monitor.target;
  monitorForm.expectedStatus = monitor.expectedStatus;
  monitorForm.intervalSec = monitor.intervalSec;
  monitorForm.timeoutSec = monitor.timeoutSec;
  monitorForm.enabled = monitor.enabled;
  showMonitorModal.value = true;
}

async function saveMonitorModal() {
  monitorFormError.value = "";
  monitorSaving.value = true;
  const payload = {
    serverId: Number(monitorForm.serverId) || 0,
    name: monitorForm.name,
    kind: monitorForm.kind,
    target: monitorForm.target,
    expectedStatus: monitorForm.kind === "http" ? Math.trunc(Number(monitorForm.expectedStatus)) || 0 : 0,
    intervalSec: Math.trunc(Number(monitorForm.intervalSec)),
    timeoutSec: Math.trunc(Number(monitorForm.timeoutSec)),
    enabled: Boolean(monitorForm.enabled)
  };
  try {
    if (editingMonitorId.value !== null) {
      await request(`/api/v1/fleet/monitors/${editingMonitorId.value}`, { method: "PUT", body: JSON.stringify(payload) });
      notice.value = tr("业务监控已更新", "Monitor updated");
    } else {
      await request("/api/v1/fleet/monitors", { method: "POST", body: JSON.stringify(payload) });
      notice.value = tr("业务监控已创建", "Monitor created");
    }
    showMonitorModal.value = false;
    await loadFleetOverview().catch(() => undefined);
  } catch (caught) {
    monitorFormError.value = apiErrorMessage(caught, tr("保存业务监控失败", "Failed to save monitor"));
  } finally {
    monitorSaving.value = false;
  }
}

async function deleteMonitorConfirm(monitor: ServiceMonitorView) {
  if (!confirm(tr(`删除业务监控“${monitor.name}”？`, `Delete monitor “${monitor.name}”?`))) return;
  error.value = "";
  try {
    await request(`/api/v1/fleet/monitors/${monitor.id}`, { method: "DELETE" });
    await loadFleetOverview().catch(() => undefined);
    notice.value = tr("业务监控已删除", "Monitor deleted");
  } catch (caught) {
    error.value = apiErrorMessage(caught, tr("删除业务监控失败", "Failed to delete monitor"));
  }
}

async function recheckAllMonitors() {
  if (recheckingAll.value) return;
  recheckingAll.value = true;
  try {
    const targets = fleetMonitors.value.filter(monitor => monitor.enabled);
    await Promise.all(targets.map(monitor =>
      request(`/api/v1/fleet/monitors/${monitor.id}/check`, { method: "POST" }).catch(() => undefined)
    ));
    await loadFleetOverview().catch(() => undefined);
    notice.value = tr("已完成全部业务心跳检测", "All service heartbeats rechecked");
  } finally {
    recheckingAll.value = false;
  }
}

async function checkOverviewMonitor(monitor: ServiceMonitorView) {
  if (checkingMonitorId.value !== null) return;
  checkingMonitorId.value = monitor.id;
  error.value = "";
  try {
    const updated = await request<ServiceMonitorView>(`/api/v1/fleet/monitors/${monitor.id}/check`, { method: "POST" });
    await loadFleetOverview().catch(() => undefined);
    notice.value = updated.lastStatus === "up"
      ? tr(`“${monitor.name}”检测正常`, `“${monitor.name}” is healthy`)
      : tr(`“${monitor.name}”检测结果：${monitorPillMetric(updated)}`, `“${monitor.name}” result: ${monitorPillMetric(updated)}`);
  } catch (caught) {
    error.value = apiErrorMessage(caught, tr("检测失败", "Check failed"));
  } finally {
    checkingMonitorId.value = null;
  }
}

onMounted(() => {
  window.addEventListener("keydown", handleKeydown);
  void bootstrap();
});
onBeforeUnmount(() => {
  window.removeEventListener("keydown", handleKeydown);
  if (installCopyTimer !== null) window.clearTimeout(installCopyTimer);
  eventSource?.close();
  if (eventWatchdog !== null) window.clearInterval(eventWatchdog);
  if (noticeTimer !== null) window.clearTimeout(noticeTimer);
  if (subscriptionCopyTimer !== null) window.clearTimeout(subscriptionCopyTimer);
  if (previewCopyTimer !== null) window.clearTimeout(previewCopyTimer);
});

function applyDashboardPayload(data: BootstrapDashboard) {
  nodes.value = data.nodes ?? [];
  if (!residentialEligibleNodes.value.some(node => node.id === residentialForm.nodeId)) {
    residentialForm.nodeId = residentialEligibleNodes.value[0]?.id ?? 0;
  }
  outbounds.value = data.outbounds ?? [];
  if (data.outboundStrategy) {
    outboundStrategy.value = data.outboundStrategy;
    outboundStrategyDraft.value = data.outboundStrategy;
  }
  if (data.status) {
    const next = normalizeStatus(data.status);
    status.value = next;
    pushNetworkSample(next);
  }
  if (data.subscription) {
    subscription.value = data.subscription;
  }
  if (data.systemInfo) {
    systemInfo.value = data.systemInfo;
    countryCodeDraft.value = String(data.systemInfo.countryCode || "").toUpperCase();
  }
  if (data.serverName !== undefined) {
    serverName.value = data.serverName;
    serverNameDraft.value = data.serverName;
  }
  if (data.publicHost !== undefined) {
    publicHost.value = data.publicHost;
  }
  if (data.nodePortSettings) {
    nodeStartPort.value = data.nodePortSettings.startPort;
    nodeStartPortDraft.value = data.nodePortSettings.startPort;
    nextNodePort.value = data.nodePortSettings.nextPort;
  }
  if (data.protocolPrerequisites) {
    Object.assign(protocolPrerequisites, data.protocolPrerequisites);
    Object.assign(protocolPrerequisitesDraft, data.protocolPrerequisites);
  }
  if (data.trafficSettings) {
    applyTrafficSettingsToForm(data.trafficSettings);
  }
  if (data.subscriptionRules) {
    subscriptionRules.directDomains = data.subscriptionRules.directDomains ?? [];
    subscriptionRules.proxyDomains = data.subscriptionRules.proxyDomains ?? [];
    subscriptionRules.blockQuic = data.subscriptionRules.blockQuic;
    rulesForm.directText = subscriptionRules.directDomains.join("\n");
    rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
    rulesForm.blockQuic = subscriptionRules.blockQuic;
  }
  if (data.fleetOverview) {
    fleetOverview.value = data.fleetOverview;
  }
  if (data.landing) {
    landingEnabled.value = Boolean(data.landing.enabled);
  }
}

async function bootstrap() {
  try {
    try {
      const boot = await request<BootstrapResponse>("/api/v1/bootstrap");
      applyLanguage(boot.language === "en" ? "en" : "zh-CN");
      if (boot.authenticated && boot.session) {
        session.value = boot.session;
        setCSRF(boot.session.csrfToken);
        if (!boot.session.setupRequired) {
          if (boot.dashboard) {
            applyDashboardPayload(boot.dashboard);
          } else {
            try {
              await refreshAll();
            } catch (caught) {
              const apiError = caught as ApiError;
              error.value = apiError.message ?? tr("部分页面数据加载失败，请重试", "Some page data failed to load; please retry");
            }
          }
          connectEvents();
        }
      } else {
        session.value = null;
      }
      return;
    } catch (caught) {
      const code = (caught as Partial<ApiError> | null)?.code;
      if (code && code !== "not_found") {
        applyLanguage("zh-CN");
        session.value = null;
        return;
      }
    }
    try {
      const result = await request<{ language: Language }>("/api/v1/settings/language");
      applyLanguage(result.language);
    } catch {
      applyLanguage("zh-CN");
    }
    try {
      const current = await request<Session>("/api/v1/auth/session");
      await acceptSession(current);
    } catch {
      session.value = null;
    }
  } finally {
    loading.value = false;
  }
}

async function updateLanguage(value: string | number) {
  await act(async () => {
    const result = await request<{ language: Language }>("/api/v1/settings/language", {
      method: "PUT", body: JSON.stringify({ language: String(value) })
    });
    applyLanguage(result.language);
    notice.value = tr("全局界面语言已更新", "Global interface language updated");
  });
}

async function acceptSession(current: Session) {
  session.value = current;
  setCSRF(current.csrfToken);
  if (!current.setupRequired) {
    try {
      await refreshAll();
    } catch (caught) {
      const apiError = caught as ApiError;
      error.value = apiError.message ?? tr("部分页面数据加载失败，请重试", "Some page data failed to load; please retry");
    }
    connectEvents();
  }
}

async function submitLogin() {
  await act(async () => {
    const current = await request<Session>("/api/v1/auth/login", {
      method: "POST", body: JSON.stringify(login)
    });
    login.password = "";
    await acceptSession(current);
  });
}

async function finishSetup() {
  await act(async () => {
    await request("/api/v1/settings/public-host", {
      method: "PUT", body: JSON.stringify({ publicHost: publicHost.value })
    });
    if (session.value) session.value.setupRequired = false;
    await refreshAll();
    connectEvents();
    notice.value = tr("初始化完成", "Setup complete");
  });
}

async function refreshAll() {
  try {
    const boot = await request<BootstrapResponse>("/api/v1/bootstrap");
    if (boot.authenticated && boot.dashboard) {
      if (boot.language === "en" || boot.language === "zh-CN") {
        applyLanguage(boot.language);
      }
      if (boot.session) {
        session.value = boot.session;
        setCSRF(boot.session.csrfToken);
      }
      applyDashboardPayload(boot.dashboard);
      return;
    }
  } catch (caught) {
    const code = (caught as Partial<ApiError> | null)?.code;
    if (code && code !== "not_found") {
      throw caught;
    }
  }
  const results = await Promise.allSettled([
    loadNodes(), loadOutbounds(), loadStatus(), loadSubscription(), loadSystemInfo(),
    loadServerName(), loadPublicHost(), loadNodePortSettings(), loadProtocolPrerequisites(),
    loadTrafficSettings().catch(() => undefined),
    loadOutboundStrategy().catch(() => undefined),
    loadSubscriptionRules().catch(() => undefined),
    loadFleetOverview().catch(() => undefined),
    loadLandingSummary()
  ]);
  const failed = results.find(result => result.status === "rejected");
  if (failed?.status === "rejected") throw failed.reason;
}

async function retryRefresh() {
  await act(async () => {
    await refreshAll();
    notice.value = tr("页面数据已刷新", "Page data refreshed");
  });
}

async function loadNodes() {
  nodes.value = await request<NodeRecord[]>("/api/v1/nodes");
  if (!residentialEligibleNodes.value.some(node => node.id === residentialForm.nodeId)) {
    residentialForm.nodeId = residentialEligibleNodes.value[0]?.id ?? 0;
  }
}

async function loadOutbounds() {
  outbounds.value = await request<OutboundRecord[]>("/api/v1/outbounds");
}

function changeManualProxyType(value: string | number) {
  residentialForm.type = value === "http" ? "http" : "socks5";
  residentialForm.port = residentialForm.type === "socks5" ? 1080 : 8080;
}

function normalizeManualProxyEndpoint() {
  const value = residentialForm.server.trim();
  const bracketed = value.match(/^\[([^\]]+)\]:(\d+)$/);
  const hostPort = bracketed ?? value.match(/^([^:[\]]+):(\d+)$/);
  if (!hostPort) return;
  const port = Number(hostPort[2]);
  if (!Number.isInteger(port) || port < 1 || port > 65535) return;
  residentialForm.server = hostPort[1].trim();
  residentialForm.port = port;
}

function openResidentialModal() {
  residentialError.value = "";
  if (!residentialForm.nodeId && residentialEligibleNodes.value.length) {
    residentialForm.nodeId = residentialEligibleNodes.value[0].id;
  }
  openModal("residential");
}

async function createResidentialNode() {
  residentialError.value = "";
  error.value = "";
  notice.value = "";
  residentialCreating.value = true;
  try {
    normalizeManualProxyEndpoint();
    await request("/api/v1/residential-nodes/manual", {
      method: "POST",
      body: JSON.stringify({
        nodeId: residentialForm.nodeId,
        type: residentialForm.type,
        server: residentialForm.server,
        port: residentialForm.port,
        username: residentialForm.username,
        password: residentialForm.password
      })
    });
    residentialForm.server = "";
    residentialForm.username = "";
    residentialForm.password = "";
    const refreshResults = await Promise.allSettled([
      loadNodes(), loadOutbounds(), loadNodePortSettings()
    ]);
    if (refreshResults.some(result => result.status === "rejected")) {
      notice.value = tr(
        "静态代理节点已创建，但部分列表刷新失败；请点击刷新查看最新状态",
        "Static proxy node created, but some lists could not refresh; use Refresh to check the latest state"
      );
    } else {
      notice.value = tr("静态代理节点已创建；可直接复制节点链接导入客户端", "Static proxy node created; copy its link directly into your client");
    }
    if (activeModal.value === "residential") closeModal();
  } catch (caught) {
    if (isNetworkFetchError(caught)) {
      residentialError.value = tr(
        "管理端连接暂时中断；任务可能已经提交到 VPS 后台，请刷新页面确认，避免立即重复创建。",
        "The management connection was interrupted. The task may already be running on the VPS; refresh to verify before trying again."
      );
    } else {
      const apiError = caught as ApiError;
      residentialError.value = apiError.message ?? tr("静态代理节点创建失败", "Failed to create static proxy node");
    }
  } finally {
    residentialCreating.value = false;
  }
}

async function checkOutbound(outboundId: number) {
  checkingOutboundId.value = outboundId;
  try {
    await act(async () => {
      const checked = await request<OutboundRecord>(`/api/v1/outbounds/${outboundId}/check`, { method: "POST" });
      await loadOutbounds();
      notice.value = checked.observedIp
        ? tr(`出口检测正常：${checked.observedIp}`, `Exit healthy: ${checked.observedIp}`)
        : tr("出口检测完成", "Exit check completed");
    });
  } finally {
    checkingOutboundId.value = null;
  }
}

async function shareNode(node: NodeRecord) {
  await act(async () => {
    const result = await request<{ uri: string }>(`/api/v1/nodes/${node.id}/export`);
    await writeClipboardText(result.uri);
    notice.value = tr("节点链接已复制", "Node link copied");
  });
}

async function copyTemporaryNode(node: NodeRecord) {
  await act(async () => {
    const result = await request<{ uri: string }>(`/api/v1/nodes/${node.id}/export`);
    await writeClipboardText(result.uri);
    notice.value = tr("节点链接已复制", "Node link copied");
  });
}

async function deleteTemporaryNode(node: NodeRecord) {
  if (!confirm(language.value === "en" ? `Delete static proxy node “${node.name}” and its dedicated exit?` : `删除静态代理节点“${node.name}”并清理其独占出口？`)) return;
  await act(async () => {
    await request(`/api/v1/residential-nodes/${node.id}`, { method: "DELETE" });
    await Promise.all([loadNodes(), loadOutbounds(), loadNodePortSettings()]);
    notice.value = tr("静态代理节点及独占出口已删除", "Static proxy node and dedicated exit deleted");
  });
}

function temporarySource(node: NodeRecord) {
  const source = node.settings.jui_temporary_source;
  return source === "manual" ? source : "";
}

function pushNetworkSample(next: Status) {
  const down = Math.max(0, Number(next.network?.downloadBytesPerSecond) || 0);
  const up = Math.max(0, Number(next.network?.uploadBytesPerSecond) || 0);
  if (!networkHistory.value.length) {
    networkHistory.value = Array.from({ length: NETWORK_HISTORY_SIZE }, () => ({ down, up }));
    return;
  }
  networkHistory.value = [...networkHistory.value.slice(-(NETWORK_HISTORY_SIZE - 1)), { down, up }];
}

async function loadStatus() {
  const next = normalizeStatus(await request<Status>("/api/v1/system/status"));
  status.value = next;
  pushNetworkSample(next);
}

async function loadFleetOverview() {
  fleetOverview.value = await request<FleetOverview>("/api/v1/fleet/overview");
}

function normalizeStatus(value: Status): Status {
  return {
    ...value,
    services: {
      ...value.services,
      outboundStrategy: value.services.outboundStrategy ?? outboundStrategy.value
    }
  };
}

async function loadSubscription() {
  subscription.value = await request("/api/v1/subscription");
}

async function loadSystemInfo() {
  systemInfo.value = await request("/api/v1/system/info");
  countryCodeDraft.value = String(systemInfo.value.countryCode || "").toUpperCase();
}

async function loadPublicHost() {
  const result = await request<{ publicHost: string }>("/api/v1/settings/public-host");
  publicHost.value = result.publicHost;
}

async function loadServerName() {
  const result = await request<{ serverName: string }>("/api/v1/settings/server-name");
  serverName.value = result.serverName;
  serverNameDraft.value = result.serverName;
}

async function loadNodePortSettings() {
  const result = await request<NodePortSettings>("/api/v1/settings/node-start-port");
  nodeStartPort.value = result.startPort;
  nodeStartPortDraft.value = result.startPort;
  nextNodePort.value = result.nextPort;
}

async function loadProtocolPrerequisites() {
  const result = await request<ProtocolPrerequisites>("/api/v1/settings/protocol-prerequisites");
  Object.assign(protocolPrerequisites, result);
  Object.assign(protocolPrerequisitesDraft, result);
}

function applyTrafficSettingsToForm(settings: TrafficSettings) {
  trafficForm.resetDay = settings.resetDay || 1;
  trafficForm.billingMode = settings.billingMode || "bidirectional";
  trafficForm.quotaGB = settings.quotaBytes > 0 ? Number((settings.quotaBytes / BYTES_PER_GIB).toFixed(2)) : 0;
  trafficForm.calibratedUsedGB = "";
}

async function loadTrafficSettings() {
  const result = await request<TrafficSettings>("/api/v1/settings/traffic");
  applyTrafficSettingsToForm(result);
}

async function openTrafficCalibration() {
  trafficError.value = "";
  calibrateTarget.value = "local";
  await loadTrafficSettings().catch(() => undefined);
  openModal("calibrate");
}

async function applyCalibrateTarget() {
  trafficError.value = "";
  if (calibrateTarget.value === "local") {
    await loadTrafficSettings().catch(() => undefined);
    return;
  }
  const server = fleetServers.value.find(item => String(item.id) === calibrateTarget.value);
  if (!server) return;
  trafficForm.resetDay = server.resetDay || 1;
  trafficForm.billingMode = (server.billingMode || "bidirectional") as TrafficBillingMode;
  trafficForm.quotaGB = server.quotaBytes > 0 ? Number((server.quotaBytes / BYTES_PER_GIB).toFixed(2)) : 0;
  trafficForm.calibratedUsedGB = "";
}

async function openRemoteCalibration(server: RemoteServerView) {
  calibrateTarget.value = String(server.id);
  await applyCalibrateTarget();
  openModal("calibrate");
}

async function submitCalibration() {
  if (calibrateTarget.value === "local") {
    await saveTrafficSettings();
    return;
  }
  trafficError.value = "";
  const server = fleetServers.value.find(item => String(item.id) === calibrateTarget.value);
  if (!server) {
    trafficError.value = tr("未找到要校准的服务器", "Server not found");
    return;
  }
  const resetDay = Math.trunc(Number(trafficForm.resetDay));
  const quotaGB = Number(trafficForm.quotaGB);
  if (!Number.isFinite(resetDay) || resetDay < 1 || resetDay > 28) {
    trafficError.value = tr("账单重置日必须在 1 到 28 之间", "Billing reset day must be between 1 and 28");
    return;
  }
  if (!Number.isFinite(quotaGB) || quotaGB < 0) {
    trafficError.value = tr("月配额不能为负数", "Monthly quota cannot be negative");
    return;
  }
  const payload: Record<string, unknown> = {
    name: server.name,
    role: server.role,
    countryCode: server.countryCode,
    host: server.host,
    provider: server.provider,
    providerUrl: server.providerUrl,
    billingMode: trafficForm.billingMode,
    resetDay,
    quotaBytes: Math.round(quotaGB * BYTES_PER_GIB),
    expiresAt: server.expiresAt,
    notes: server.notes
  };
  const trimmed = String(trafficForm.calibratedUsedGB ?? "").trim();
  if (trimmed !== "") {
    const calibratedGB = Number(trimmed);
    if (!Number.isFinite(calibratedGB) || calibratedGB < 0) {
      trafficError.value = tr("校准流量必须是非负数字", "Calibrated traffic must be a non-negative number");
      return;
    }
    payload.calibratedUsedBytes = Math.round(calibratedGB * BYTES_PER_GIB);
  }
  trafficSaving.value = true;
  try {
    await request(`/api/v1/fleet/servers/${server.id}`, { method: "PUT", body: JSON.stringify(payload) });
    await loadFleetOverview().catch(() => undefined);
    notice.value = tr("流量配额已校准", "Traffic quota calibrated");
    closeModal();
  } catch (caught) {
    trafficError.value = apiErrorMessage(caught, tr("校准流量失败", "Failed to calibrate traffic"));
  } finally {
    trafficSaving.value = false;
  }
}

async function saveTrafficSettings() {
  trafficError.value = "";
  trafficSaving.value = true;
  try {
    const resetDay = Math.trunc(Number(trafficForm.resetDay));
    if (!Number.isFinite(resetDay) || resetDay < 1 || resetDay > 28) {
      trafficError.value = tr("账单重置日必须在 1 到 28 之间", "Billing reset day must be between 1 and 28");
      return;
    }
    const quotaGB = Number(trafficForm.quotaGB);
    if (!Number.isFinite(quotaGB) || quotaGB < 0) {
      trafficError.value = tr("月配额不能为负数", "Monthly quota cannot be negative");
      return;
    }
    const payload: {
      resetDay: number;
      billingMode: TrafficBillingMode;
      quotaBytes: number;
      calibratedUsedBytes?: number;
    } = {
      resetDay,
      billingMode: trafficForm.billingMode,
      quotaBytes: Math.round(quotaGB * BYTES_PER_GIB)
    };
    const trimmedCalibration = String(trafficForm.calibratedUsedGB ?? "").trim();
    if (trimmedCalibration !== "") {
      const calibratedGB = Number(trimmedCalibration);
      if (!Number.isFinite(calibratedGB) || calibratedGB < 0) {
        trafficError.value = tr("校准流量必须是非负数字", "Calibrated traffic must be a non-negative number");
        return;
      }
      payload.calibratedUsedBytes = Math.round(calibratedGB * BYTES_PER_GIB);
    }
    const updated = await request<TrafficSettings>("/api/v1/settings/traffic", {
      method: "PUT",
      body: JSON.stringify(payload)
    });
    applyTrafficSettingsToForm(updated);
    await loadStatus().catch(() => undefined);
    if (activeModal.value === "calibrate") closeModal();
    notice.value = tr("月流量统计与校准设置已保存", "Monthly traffic settings saved");
  } catch (caught) {
    trafficError.value = apiErrorMessage(caught, tr("保存流量设置失败", "Failed to save traffic settings"));
  } finally {
    trafficSaving.value = false;
  }
}

async function loadOutboundStrategy() {
  const result = await request<{ strategy: OutboundStrategy }>("/api/v1/settings/outbound-strategy");
  outboundStrategy.value = result.strategy;
  outboundStrategyDraft.value = result.strategy;
}

async function updateOutboundStrategy() {
  await act(async () => {
    const result = await request<{ strategy: OutboundStrategy }>("/api/v1/settings/outbound-strategy", {
      method: "PUT",
      body: JSON.stringify({ strategy: outboundStrategyDraft.value })
    });
    outboundStrategy.value = result.strategy;
    outboundStrategyDraft.value = result.strategy;
    await loadStatus().catch(() => undefined);
    notice.value = tr("原生出站 IP 策略已生效", "Native outbound IP strategy applied");
  });
}

async function loadSubscriptionRules() {
  const result = await request<SubscriptionRules>("/api/v1/settings/subscription-rules");
  subscriptionRules.directDomains = result.directDomains ?? [];
  subscriptionRules.proxyDomains = result.proxyDomains ?? [];
  subscriptionRules.blockQuic = result.blockQuic;
  rulesForm.directText = subscriptionRules.directDomains.join("\n");
  rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
  rulesForm.blockQuic = subscriptionRules.blockQuic;
}


function parseDomainLines(text: string): string[] {
  return text
    .split(/[\r\n,]+/)
    .map(item => item.trim())
    .filter(Boolean);
}

async function saveSubscriptionRules() {
  rulesError.value = "";
  rulesSaving.value = true;
  try {
    const updated = await request<SubscriptionRules>("/api/v1/settings/subscription-rules", {
      method: "PUT",
      body: JSON.stringify({
        directDomains: parseDomainLines(rulesForm.directText),
        proxyDomains: parseDomainLines(rulesForm.proxyText),
        blockQuic: rulesForm.blockQuic
      })
    });
    subscriptionRules.directDomains = updated.directDomains ?? [];
    subscriptionRules.proxyDomains = updated.proxyDomains ?? [];
    subscriptionRules.blockQuic = updated.blockQuic;
    rulesForm.directText = subscriptionRules.directDomains.join("\n");
    rulesForm.proxyText = subscriptionRules.proxyDomains.join("\n");
    rulesForm.blockQuic = subscriptionRules.blockQuic;
    await loadClashPreview(clashSubscriptionProfile.value);
    if (activeModal.value === "rulesBulk") closeModal();
    notice.value = tr("订阅分流规则已更新，下次拉取订阅即时生效", "Subscription routing rules updated");
  } catch (caught) {
    rulesError.value = apiErrorMessage(caught, tr("保存订阅规则失败", "Failed to save subscription rules"));
  } finally {
    rulesSaving.value = false;
  }
}

async function loadClashPreview(profile = clashSubscriptionProfile.value) {
  clashPreviewError.value = "";
  clashPreviewLoading.value = true;
  try {
    const preview = await request<SubscriptionPreview>(
      `/api/v1/subscription/preview?format=clash&profile=${encodeURIComponent(profile)}`
    );
    clashPreviewContent.value = preview.content;
  } catch (caught) {
    clashPreviewError.value = apiErrorMessage(caught, tr("加载 Clash 配置预览失败", "Failed to load Clash preview"));
  } finally {
    clashPreviewLoading.value = false;
  }
}


async function switchClashPreviewProfile(profile: ClashSubscriptionProfile) {
  clashSubscriptionProfile.value = profile;
  await loadClashPreview(profile);
}

async function copyClashPreview() {
  if (!clashPreviewContent.value) return;
  await writeClipboardText(clashPreviewContent.value);
  if (previewCopyTimer !== null) window.clearTimeout(previewCopyTimer);
  clashPreviewCopied.value = true;
  previewCopyTimer = window.setTimeout(() => {
    clashPreviewCopied.value = false;
    previewCopyTimer = null;
  }, 1600);
}

function connectEvents() {
  eventSource?.close();
  lastEventAt = Date.now();
  eventsConnected.value = false;
  eventsHealthKnown.value = false;
  eventSource = new EventSource("/api/v1/events");
  eventSource.addEventListener("status", event => {
    const next = normalizeStatus(JSON.parse((event as MessageEvent).data) as Status);
    status.value = next;
    pushNetworkSample(next);
    lastEventAt = Date.now();
    eventsConnected.value = true;
    eventsHealthKnown.value = true;
  });
  eventSource.addEventListener("fleet", event => {
    fleetOverview.value = JSON.parse((event as MessageEvent).data) as FleetOverview;
  });
  eventSource.onerror = () => {
    eventsConnected.value = false;
    eventsHealthKnown.value = true;
  };
  if (eventWatchdog !== null) window.clearInterval(eventWatchdog);
  eventWatchdog = window.setInterval(() => {
    if (lastEventAt && Date.now() - lastEventAt >= 5000) {
      eventsConnected.value = false;
      eventsHealthKnown.value = true;
    }
  }, 1000);
}

async function submitNode(payload: Record<string, unknown>) {
  const wasEditing = editingNodeId.value !== null;
  nodeSubmitting.value = true;
  try {
    await act(async () => {
      const path = editingNodeId.value ? `/api/v1/nodes/${editingNodeId.value}` : "/api/v1/nodes";
      await request(path, {
        method: editingNodeId.value ? "PUT" : "POST",
        body: JSON.stringify(payload)
      });
      showNodeForm.value = false;
      editingNodeId.value = null;
      await Promise.all([loadNodes(), loadNodePortSettings()]);
      notice.value = wasEditing ? tr("节点更新成功", "Node updated") : tr("节点创建成功", "Node created");
    });
  } finally {
    nodeSubmitting.value = false;
  }
}

function openCreateNode() {
  error.value = "";
  editingNodeId.value = null;
  showNodeForm.value = true;
}

function openCommonNodes() {
  commonNodesError.value = "";
  showCommonNodes.value = true;
}

async function submitCommonNodes(payloads: Record<string, unknown>[]) {
  commonNodesSubmitting.value = true;
  commonNodesError.value = "";
  const createdIds: number[] = [];
  try {
    const existingProtocols = new Set(nodes.value.map(node => node.protocol));
    const missingPayloads = payloads.filter(payload =>
      typeof payload.protocol === "string" && !existingProtocols.has(payload.protocol)
    );
    if (!missingPayloads.length) {
      showCommonNodes.value = false;
      notice.value = tr("常用节点已齐全，无需重复创建", "All common nodes already exist");
      return;
    }
    for (const payload of missingPayloads) {
      const created = await request<NodeRecord>("/api/v1/nodes", {
        method: "POST", body: JSON.stringify(payload)
      });
      createdIds.push(created.id);
    }
    showCommonNodes.value = false;
    await Promise.all([loadNodes(), loadNodePortSettings()]);
    notice.value = language.value === "en"
      ? `${createdIds.length} missing nodes created and validated`
      : `${createdIds.length} 个缺失节点已补全并通过配置校验`;
  } catch (caught) {
    let rollbackFailed = false;
    for (const id of createdIds.reverse()) {
      try {
        await request(`/api/v1/nodes/${id}`, { method: "DELETE" });
      } catch {
        rollbackFailed = true;
      }
    }
    await Promise.all([loadNodes(), loadNodePortSettings()]).catch(() => undefined);
    const message = (caught as ApiError).message ?? tr("常用节点创建失败", "Failed to create common nodes");
    commonNodesError.value = rollbackFailed
      ? `${message}${tr("；部分节点自动清理失败，请检查节点列表", "; some nodes could not be cleaned up automatically; check the node list")}`
      : `${message}${tr("；本批次已自动回滚", "; this batch was rolled back automatically")}`;
  } finally {
    commonNodesSubmitting.value = false;
  }
}

function editNode(node: NodeRecord) {
  error.value = "";
  editingNodeId.value = node.id;
  showNodeForm.value = true;
}

function closeNodeForm() {
  showNodeForm.value = false;
  editingNodeId.value = null;
  error.value = "";
}

async function toggleNode(node: NodeRecord) {
  await act(async () => {
    await request(`/api/v1/nodes/${node.id}/${node.enabled ? "disable" : "enable"}`, { method: "POST" });
    await loadNodes();
  });
}

function nodeStateLabel(node: NodeRecord) {
  if (!node.enabled) return tr("已停用", "Disabled");
  return node.status === "running" ? tr("运行中", "Running") : node.status === "faulted" ? tr("异常", "Faulted") : tr("已启用", "Enabled");
}

async function cloneNode(node: NodeRecord) {
  await act(async () => {
    await request(`/api/v1/nodes/${node.id}/clone`, { method: "POST" });
    await Promise.all([loadNodes(), loadNodePortSettings()]);
    notice.value = tr("副本已创建并保持停用", "Clone created and left disabled");
  });
}

async function deleteNode(node: NodeRecord) {
  if (!confirm(language.value === "en" ? `Delete “${node.name}”? Related credentials and firewall rules will also be removed.` : `删除“${node.name}”？相关凭据和防火墙规则也会被清理。`)) return;
  await act(async () => {
    await request(`/api/v1/nodes/${node.id}`, { method: "DELETE" });
    await Promise.all([loadNodes(), loadNodePortSettings()]);
  });
}

async function resetToken() {
  if (!confirm(tr("重置后旧订阅链接会立即失效，继续吗？", "Resetting immediately invalidates old subscription links. Continue?"))) return;
  await act(async () => {
    const result = await request<{ token: string }>("/api/v1/subscription/reset", { method: "POST" });
    await loadSubscription();
    notice.value = `${tr("新 Token", "New token")}：${result.token}`;
  });
}

async function changePassword() {
  await act(async () => {
    await request("/api/v1/auth/password", {
      method: "POST", body: JSON.stringify(passwordForm)
    });
    location.reload();
  });
}

async function updatePublicHost() {
  await act(async () => {
    const result = await request<{ publicHost: string }>("/api/v1/settings/public-host", {
      method: "PUT", body: JSON.stringify({ publicHost: publicHost.value })
    });
    publicHost.value = result.publicHost;
    await Promise.all([loadNodes(), loadSubscription()]);
    notice.value = tr("公网地址已更新；新导出链接和订阅已生效", "Public address updated; new export links and subscriptions are active");
  });
}

async function updateServerName() {
  await act(async () => {
    const result = await request<{ serverName: string }>("/api/v1/settings/server-name", {
      method: "PUT", body: JSON.stringify({ serverName: serverNameDraft.value })
    });
    serverName.value = result.serverName;
    serverNameDraft.value = result.serverName;
    notice.value = tr("服务器名称已更新；新建节点将使用该名称", "Server name updated; new nodes will use this name");
  });
}

async function updateCountry(value?: string | number) {
  if (value !== undefined) countryCodeDraft.value = String(value);
  await act(async () => {
    const result = await request<{ countryCode: string }>("/api/v1/settings/country", {
      method: "PUT", body: JSON.stringify({ countryCode: countryCodeDraft.value })
    });
    countryCodeDraft.value = result.countryCode;
    systemInfo.value = { ...systemInfo.value, countryCode: result.countryCode };
    notice.value = tr("国家已更新", "Country updated");
  });
}

async function updateNodeStartPort() {
  await act(async () => {
    const result = await request<NodePortSettings>("/api/v1/settings/node-start-port", {
      method: "PUT", body: JSON.stringify({ startPort: Number(nodeStartPortDraft.value) })
    });
    nodeStartPort.value = result.startPort;
    nodeStartPortDraft.value = result.startPort;
    nextNodePort.value = result.nextPort;
    await Promise.all([loadNodes(), loadSubscription()]);
    notice.value = language.value === "en"
      ? nodes.value.length
        ? `Starting port updated to ${result.startPort}; ${nodes.value.length} nodes remapped`
        : `Starting port updated to ${result.startPort}`
      : nodes.value.length
        ? `起始端口已更新为 ${result.startPort}，${nodes.value.length} 个节点已重新匹配端口`
        : `起始端口已更新为 ${result.startPort}`;
  });
}

function applyAlertSettingsToForm(view: AlertSettingsView) {
  alertSettings.value = view;
  alertForm.enabled = Boolean(view.enabled);
  alertForm.cooldownMinutes = view.cooldownMinutes || 10;
  alertForm.telegramEnabled = Boolean(view.telegramEnabled);
  alertForm.telegramBotToken = "";
  alertForm.clearBotToken = false;
  alertForm.telegramChatId = view.telegramChatId || "";
  alertForm.webhookEnabled = Boolean(view.webhookEnabled);
  alertForm.webhookUrl = view.webhookUrl || "";
  alertForm.webhookSecret = "";
  alertForm.clearWebhookSecret = false;
  alertForm.events = {
    monitorDown: view.events?.monitorDown ?? true,
    certExpiring: view.events?.certExpiring ?? true,
    serverOffline: view.events?.serverOffline ?? true,
    trafficQuota: view.events?.trafficQuota ?? true,
    outboundFailure: view.events?.outboundFailure ?? true
  };
}

async function loadAlertSettings() {
  alertError.value = "";
  const result = await request<AlertSettingsView>("/api/v1/settings/alerts");
  applyAlertSettingsToForm(result);
}

async function saveAlertSettings() {
  alertError.value = "";
  alertSaving.value = true;
  try {
    const saved = await request<AlertSettingsView>("/api/v1/settings/alerts", {
      method: "PUT",
      body: JSON.stringify({
        enabled: alertForm.enabled,
        cooldownMinutes: Math.trunc(Number(alertForm.cooldownMinutes)) || 10,
        telegramEnabled: alertForm.telegramEnabled,
        telegramBotToken: alertForm.telegramBotToken,
        clearBotToken: alertForm.clearBotToken,
        telegramChatId: alertForm.telegramChatId,
        webhookEnabled: alertForm.webhookEnabled,
        webhookUrl: alertForm.webhookUrl,
        webhookSecret: alertForm.webhookSecret,
        clearWebhookSecret: alertForm.clearWebhookSecret,
        events: { ...alertForm.events }
      })
    });
    applyAlertSettingsToForm(saved);
    notice.value = tr("告警配置已保存", "Alert settings saved");
  } catch (caught) {
    alertError.value = apiErrorMessage(caught, tr("告警配置保存失败", "Failed to save alert settings"));
  } finally {
    alertSaving.value = false;
  }
}

async function testAlertSettings() {
  alertError.value = "";
  alertTesting.value = true;
  try {
    const resp = await request<{ results: AlertTestResult[] }>("/api/v1/settings/alerts/test", {
      method: "POST",
      body: JSON.stringify({ channel: "all" })
    });
    const failed = (resp.results ?? []).filter(item => !item.ok);
    if (failed.length) {
      alertError.value = failed.map(item => `${item.channel}: ${item.error || tr("失败", "failed")}`).join("；");
    } else {
      notice.value = tr("测试告警已发送", "Test alert sent");
    }
    await loadAlertSettings().catch(() => undefined);
  } catch (caught) {
    alertError.value = apiErrorMessage(caught, tr("发送测试告警失败", "Failed to send test alert"));
  } finally {
    alertTesting.value = false;
  }
}

function openSystemSettings() {
  settingsCategory.value = "basic";
  Object.assign(protocolPrerequisitesDraft, protocolPrerequisites);
  outboundStrategyDraft.value = outboundStrategy.value;
  trafficError.value = "";
  alertError.value = "";
  void loadAlertSettings().catch(() => undefined);
  if (!protocolPrerequisitesDraft.cloudflareTunnelOriginPort) {
    protocolPrerequisitesDraft.cloudflareTunnelOriginPort = 2080;
  }
  if (systemInfo.value.mockMode) {
    if (!protocolPrerequisitesDraft.httpsIngressDomain) {
      protocolPrerequisitesDraft.httpsIngressDomain = "ws.demo.jui.test";
    }
    if (!protocolPrerequisitesDraft.cloudflareTunnelDomain) {
      protocolPrerequisitesDraft.cloudflareTunnelDomain = "argo.demo.jui.test";
    }
  }
  openModal("settings");
}

async function verifyProtocolPrerequisite(target: "https" | "cloudflare") {
  await act(async () => {
    const domain = target === "https"
      ? protocolPrerequisitesDraft.httpsIngressDomain
      : protocolPrerequisitesDraft.cloudflareTunnelDomain;
    const result = await request<ProtocolPrerequisites>("/api/v1/settings/protocol-prerequisites", {
      method: "PUT", body: JSON.stringify({
        target, action: "verify", domain,
        originPort: target === "cloudflare" ? protocolPrerequisitesDraft.cloudflareTunnelOriginPort : undefined
      })
    });
    Object.assign(protocolPrerequisites, result);
    Object.assign(protocolPrerequisitesDraft, result);
    const label = target === "https" ? tr("HTTPS 入口", "HTTPS ingress") : "Cloudflare Tunnel";
    notice.value = systemInfo.value.mockMode
      ? `${label}${tr("模拟检测已通过", " simulated verification passed")}`
      : `${label}${tr("检测已通过", " verification passed")}`;
  });
}

async function clearProtocolPrerequisite(target: "https" | "cloudflare") {
  await act(async () => {
    const result = await request<ProtocolPrerequisites>("/api/v1/settings/protocol-prerequisites", {
      method: "PUT", body: JSON.stringify({ target, action: "clear" })
    });
    Object.assign(protocolPrerequisites, result);
    Object.assign(protocolPrerequisitesDraft, result);
    notice.value = `${target === "https" ? tr("HTTPS 入口", "HTTPS ingress") : "Cloudflare Tunnel"}${tr("配置已清除", " configuration cleared")}`;
  });
}

async function logout() {
  await act(async () => {
    await request("/api/v1/auth/logout", { method: "POST" });
    location.reload();
  });
}

async function restartService() {
  if (!confirm(tr("仅重启 J-UI 面板服务，不会重启服务器。当前页面会短暂断开，继续吗？", "This restarts only the J-UI panel, not the server. The page will disconnect briefly. Continue?"))) return;
  await act(async () => {
    await request("/api/v1/system/restart", { method: "POST" });
    notice.value = tr("面板重启命令已提交", "Panel restart requested");
  });
}

async function createBackup() {
  await act(async () => {
    await download("/api/v1/system/backup", "j-ui-backup.tar.gz");
    notice.value = tr("备份已下载", "Backup downloaded");
  });
}

async function startUpdate() {
  if (!confirm(tr("下载并安装最新稳定版 J-UI？更新前会自动备份。", "Download and install the latest stable J-UI? A backup is created first."))) return;
  await act(async () => {
    await request("/api/v1/system/update", { method: "POST" });
    notice.value = tr("更新任务已提交", "Update requested");
  });
}

async function loadLogs() {
  await act(async () => {
    const result = await request<{ logs: string }>("/api/v1/system/logs?limit=200");
    logs.value = result.logs;
    openModal("logs");
  });
}

function absoluteURL(value: string) {
  return new URL(value, location.origin).toString();
}

function subscriptionURL(format: SubscriptionFormat) {
  if (!subscription.value) return "";
  const clashPath = clashSubscriptionProfile.value === "global"
    ? (subscription.value.clashGlobalPath || `${subscription.value.clashPath}&profile=global`)
    : subscription.value.clashPath;
  const paths: Record<SubscriptionFormat, string> = {
    auto: subscription.value.autoPath || `/sub/${subscription.value.token}`,
    base64: subscription.value.base64Path,
    v2rayn: subscription.value.v2rayNPath,
    shadowrocket: subscription.value.shadowrocketPath,
    clash: clashPath,
    singbox: subscription.value.singBoxPath
  };
  return absoluteURL(paths[format]);
}

async function writeClipboardText(value: string) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(value);
      return;
    } catch {
      // Public HTTP pages cannot normally access the asynchronous Clipboard API.
    }
  }
  const textarea = document.createElement("textarea");
  textarea.value = value;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.left = "-9999px";
  textarea.style.opacity = "0";
  document.body.append(textarea);
  textarea.select();
  try {
    if (!document.execCommand?.("copy")) throw new Error("clipboard copy was rejected");
  } finally {
    textarea.remove();
  }
}

async function copySubscription(format: SubscriptionFormat) {
  if (!subscription.value) return;
  await writeClipboardText(subscriptionURL(format));
  if (subscriptionCopyTimer !== null) window.clearTimeout(subscriptionCopyTimer);
  copiedSubscriptionFormat.value = format;
  subscriptionCopyTimer = window.setTimeout(() => {
    copiedSubscriptionFormat.value = null;
    subscriptionCopyTimer = null;
  }, 1600);
  const profile = subscriptionProfiles.value.find(item => item.format === format);
  notice.value = `${profile?.label ?? tr("订阅", "Subscription")}${tr("链接已复制", " link copied")}`;
}


function openSubscriptionQR() {
  qrSubscriptionFormat.value = "base64";
  openModal("qr");
}

async function act(action: () => Promise<void>) {
  error.value = "";
  notice.value = "";
  try {
    await action();
  } catch (caught) {
    error.value = apiErrorMessage(caught, tr("操作失败", "Operation failed"));
  }
}

function isNetworkFetchError(caught: unknown): boolean {
  const message = caught instanceof Error
    ? caught.message
    : String((caught as Partial<ApiError> | null)?.message ?? caught ?? "");
  return /failed to fetch|networkerror|network request failed/i.test(message);
}

function apiErrorMessage(caught: unknown, fallback: string): string {
  if (isNetworkFetchError(caught)) {
    return tr(
      "管理端连接暂时中断，请检查网络后重试；后台任务可能仍在运行。",
      "The management connection was interrupted. Check the network and retry; a background task may still be running."
    );
  }
  return (caught as Partial<ApiError> | null)?.message ?? fallback;
}

function bytes(value = 0) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let index = 0;
  while (value >= 1024 && index < units.length - 1) { value /= 1024; index++; }
  return `${value.toFixed(index ? 1 : 0)} ${units[index]}`;
}

function uptime(value = 0) {
  const days = Math.floor(value / 86400);
  const hours = Math.floor((value % 86400) / 3600);
  return language.value === "en" ? `${days}d ${hours}h` : `${days}天 ${hours}小时`;
}

function outboundStrategyLabel(strategy?: string) {
  if (strategy === "ipv4_only") return tr("仅 IPv4", "IPv4 Only");
  if (strategy === "as_is") return tr("双栈默认", "Dual-Stack");
  return tr("优先 IPv4", "Prefer IPv4");
}

function protocolLabel(protocol: string) {
  return ({
    vless_reality: "Reality",
    vless_grpc_reality: "gRPC+Reality", vless_ws_tls: "VLESS-WS",
    vless_argo: "Argo", trojan_tls: "Trojan TLS",
    hysteria2: "Hysteria2", tuic: "TUIC", anytls: "AnyTLS",
    anytls_reality: "AnyTLS+Reality", socks5: tr("已弃用 SOCKS5", "Deprecated SOCKS5")
  } as Record<string, string>)[protocol] ?? protocol;
}

function outboundForNode(node: NodeRecord): OutboundRecord | undefined {
  return outbounds.value.find(outbound => outbound.id === node.outboundId);
}

function residentialNodeFaulted(node: NodeRecord): boolean {
  return outboundForNode(node)?.status === "unhealthy";
}

function outboundGeoSubtitle(node: NodeRecord): string {
  const outbound = outboundForNode(node);
  if (!outbound) return "";
  return [outbound.country, outbound.asn].filter(Boolean).join(" · ");
}
</script>

<template>
  <div v-if="loading" class="center-screen"><div class="loader"></div></div>

  <main v-else-if="!session" class="auth-shell">
    <form class="auth-card" @submit.prevent="submitLogin">
      <div class="auth-brand"><div class="brand-mark">J</div><div><strong>J-UI</strong><span>{{ tr("轻量代理与多机总控台", "Lightweight proxy & fleet console") }}</span></div></div>
      <h2>{{ tr("登录控制台", "Sign in") }}</h2>
      <p v-if="error" class="alert error">{{ error }}</p>
      <label>{{ tr("用户名", "Username") }}<input v-model="login.username" autocomplete="username" required></label>
      <label>{{ tr("密码", "Password") }}<input v-model="login.password" type="password" autocomplete="current-password" required></label>
      <button class="btn-primary auth-submit" type="submit">{{ tr("登录控制台", "Sign in") }}</button>
    </form>
  </main>

  <main v-else-if="session.setupRequired" class="setup-shell">
    <form class="auth-card setup-card" @submit.prevent="finishSetup">
      <div class="auth-brand"><div class="brand-mark">J</div><div><strong>J-UI</strong><span>{{ tr("首次初始化", "First-time setup") }}</span></div></div>
      <h2>{{ tr("设置公网地址", "Set Public Address") }}</h2>
      <p>{{ tr("该地址会写入节点链接与订阅，可填写域名或公网 IP，不要包含协议或端口。", "This address is used in node links and subscriptions. Enter a domain or public IP without a scheme or port.") }}</p>
      <label>{{ tr("域名或 IP", "Domain or IP") }}<input v-model="publicHost" placeholder="node.example.com" required></label>
      <p v-if="error" class="alert error">{{ error }}</p>
      <button class="btn-primary auth-submit" type="submit">{{ tr("完成初始化", "Finish Setup") }}</button>
    </form>
  </main>

  <div v-else class="app">
    <header class="topbar">
      <div class="topbar-inner">
        <div class="brand-group">
          <div class="brand-mark">J</div>
          <span class="status-dot" :class="{ err: !eventsConnected || status?.services.singBox !== 'active' }" :title="eventsConnected ? tr('实时监控中', 'Live') : tr('状态重连中', 'Retrying')"></span>
          <CountryFlag :code="countryCode" />
          <span class="server-name" :title="serverName || 'J-UI'">{{ serverName || "J-UI" }}</span>
          <span class="host-capsule" :class="{ masked: publicAddressBlurred }" data-testid="public-address" :title="primaryAddress || tr('未设置', 'Not set')">
            <span class="host-text">{{ primaryAddress || tr("未设置", "Not set") }}</span>
            <button class="btn-icon host-toggle" type="button" :aria-label="publicAddressBlurred ? tr('显示 IP 地址', 'Show IP addresses') : tr('模糊 IP 地址', 'Blur IP addresses')" :title="publicAddressBlurred ? tr('显示 IP 地址', 'Show IP addresses') : tr('模糊 IP 地址', 'Blur IP addresses')" @click="togglePublicAddressVisibility">
              <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/><path v-if="!publicAddressBlurred" d="m4 4 16 16"/></svg>
            </button>
          </span>
        </div>

        <div class="top-metrics" aria-label="本机实时状态">
          <div class="metric-seg" :title="`CPU ${(status?.cpuPercent ?? 0).toFixed(1)}% · ${tr('负载', 'Load')} ${(status?.load ?? [0, 0, 0]).map(value => value.toFixed(2)).join(' / ')}`">
            <span class="metric-label">CPU</span>
            <span class="mini-track"><i :style="{ width: Math.min(100, status?.cpuPercent ?? 0) + '%' }"></i></span>
            <span class="metric-value num">{{ (status?.cpuPercent ?? 0).toFixed(0) }}%</span>
          </div>
          <div class="metric-seg" :title="`${tr('内存', 'Memory')} ${bytes(status?.memory.usedBytes)} / ${bytes(status?.memory.totalBytes)}`">
            <span class="metric-label">{{ tr("内存", "Mem") }}</span>
            <span class="mini-track"><i class="ok" :style="{ width: Math.min(100, status?.memory.percent ?? 0) + '%' }"></i></span>
            <span class="metric-value num">{{ (status?.memory.percent ?? 0).toFixed(0) }}%</span>
          </div>
          <div class="metric-seg" :title="`${tr('磁盘', 'Disk')} ${bytes(status?.disk.usedBytes)} / ${bytes(status?.disk.totalBytes)}`">
            <span class="metric-label">{{ tr("磁盘", "Disk") }}</span>
            <span class="mini-track"><i class="warn-fill" :style="{ width: Math.min(100, status?.disk.percent ?? 0) + '%' }"></i></span>
            <span class="metric-value num">{{ (status?.disk.percent ?? 0).toFixed(0) }}%</span>
          </div>
          <div class="metric-seg metric-net" :title="trafficBreakdownTitle">
            <span class="net-down num">↓ {{ bytes(status?.network.downloadBytesPerSecond) }}/s</span>
            <span class="net-up num">↑ {{ bytes(status?.network.uploadBytesPerSecond) }}/s</span>
          </div>
          <div class="metric-seg metric-uptime num" :title="tr('运行时长', 'Uptime')">{{ shortUptime(status?.uptimeSeconds) }}</div>
        </div>

        <div class="top-ops">
          <button class="btn-icon" type="button" :title="tr('系统日志', 'System Logs')" :aria-label="tr('系统日志', 'System Logs')" data-op="logs" @click="loadLogs"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h5"/></svg></button>
          <button class="btn-icon" type="button" :title="tr('下载备份', 'Download Backup')" :aria-label="tr('下载备份', 'Download Backup')" data-op="backup" @click="createBackup"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg></button>
          <button class="btn-icon" type="button" :title="tr('系统设置', 'System Settings')" :aria-label="tr('系统设置', 'System Settings')" data-op="settings" @click="openSystemSettings"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg></button>
          <button class="btn-text" type="button" :title="tr('重启面板', 'Restart Panel')" :aria-label="tr('重启面板', 'Restart Panel')" data-op="restart" @click="restartService"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/></svg>{{ tr("重启", "Restart") }}</button>
          <span class="top-divider"></span>
          <button class="btn-icon" type="button" :title="theme === 'light' ? tr('切换为夜间模式', 'Switch to dark mode') : tr('切换为日间模式', 'Switch to light mode')" :aria-label="theme === 'light' ? tr('切换为夜间模式', 'Switch to dark mode') : tr('切换为日间模式', 'Switch to light mode')" @click="toggleTheme"><template v-if="theme === 'light'"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg></template><template v-else><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8Z"/></svg></template></button>
          <button class="btn-icon" type="button" :title="tr('刷新状态', 'Refresh')" :aria-label="tr('刷新页面数据', 'Refresh data')" @click="retryRefresh"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg></button>
          <button class="btn-icon logout-button" type="button" :title="tr('退出登录', 'Sign out')" :aria-label="tr('退出登录', 'Sign out')" @click="logout"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/></svg></button>
        </div>
      </div>
    </header>

    <main class="workspace">
      <div class="dashboard-grid">
        <article class="card traffic-card" data-card="traffic-subscription">
          <div class="card-head">
            <div class="card-title">{{ tr("流量与订阅", "Traffic & Subscription") }}</div>
            <div class="card-actions">
              <button class="btn-text" type="button" title="校准流量" aria-label="校准流量" data-op="calibrate" @click="openTrafficCalibration"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 18a8 8 0 1 1 16 0"/><path d="m12 14 4-4"/><circle cx="12" cy="14" r="1"/></svg>{{ tr("校准", "Calibrate") }}</button>
            </div>
          </div>
          <div class="card-body traffic-body">
            <div class="traffic-ring-row">
              <div class="ring-wrap" :title="trafficBreakdownTitle">
                <svg class="flow-ring" viewBox="0 0 64 64" width="60" height="60" aria-hidden="true">
                  <circle class="ring-track" cx="32" cy="32" r="26" />
                  <circle class="ring-fill" :class="{ warn: trafficQuotaPercent >= 80 && trafficQuotaPercent < 95, err: trafficQuotaPercent >= 95 }" cx="32" cy="32" r="26" pathLength="100" :stroke-dasharray="`${cycleQuotaBytes > 0 ? Math.min(100, trafficQuotaPercent) : 0} 100`" />
                </svg>
                <span class="ring-label num" :class="{ warn: trafficQuotaPercent >= 80 && trafficQuotaPercent < 95, err: trafficQuotaPercent >= 95 }">{{ cycleQuotaBytes > 0 ? `${Math.round(trafficQuotaPercent)}%` : "—" }}</span>
              </div>
              <div class="traffic-summary">
                <span class="traffic-label">{{ tr("本月流量", "Monthly Traffic") }}</span>
                <div class="traffic-main-line"><strong class="traffic-used num">{{ bytes(cycleUsedBytes) }}</strong><span class="traffic-quota num">/ {{ cycleQuotaBytes > 0 ? bytes(cycleQuotaBytes) : "∞" }}</span></div>
                <span class="traffic-meta num">{{ cycleQuotaBytes > 0 ? tr(`每月 ${status?.network.resetDay ?? 1} 日重置`, `Day ${status?.network.resetDay ?? 1} reset`) : tr("未设置配额", "No quota") }} · <span class="net-down">↓ {{ bytes(status?.network.downloadBytesPerSecond) }}/s</span> <span class="net-up">↑ {{ bytes(status?.network.uploadBytesPerSecond) }}/s</span></span>
              </div>
            </div>
            <div class="sub-pills" role="tablist" aria-label="订阅客户端">
              <button v-for="option in quickSubscribeOptions" :key="option.value" type="button" class="sub-pill" :class="{ active: quickSubscribeChoice === option.value }" :title="option.title || option.label" :aria-pressed="quickSubscribeChoice === option.value" :data-subscribe-choice="option.value" @click="selectQuickSubscribe(option.value)">{{ option.label }}</button>
            </div>
            <div class="subscription-actions">
              <button class="btn-primary sub-copy-btn" type="button" :disabled="!subscription" @click="copyQuickSubscription"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>{{ tr("复制订阅", "Copy Subscription") }}</button>
              <button class="btn-text" type="button" title="扫码导入" aria-label="扫码导入" data-op="qr" :disabled="!subscription" @click="showQuickSubscriptionQR"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/><rect x="3" y="14" width="7" height="7"/><path d="M14 14h3v3h-3zm4 4h3v3h-3zm-4 0h1v3h-1z"/></svg>{{ tr("扫码", "QR") }}</button>
              <button class="btn-text" type="button" title="Clash YAML 预览" aria-label="Clash YAML 预览" data-op="preview" @click="openPreviewModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="m8 6-6 6 6 6M16 6l6 6-6 6"/><path d="m14 4-4 16"/></svg>{{ tr("YAML", "YAML") }}</button>
              <button class="btn-text" type="button" title="重置订阅密钥" aria-label="重置订阅密钥" data-op="reset-token" @click="resetToken"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><circle cx="7.5" cy="15.5" r="4.5"/><path d="m10.7 12.3 8.8-8.8M16 7l3 3M13 10l2 2"/></svg>{{ tr("重置密钥", "Reset Key") }}</button>
            </div>
          </div>
        </article>

        <article class="card nodes-card" data-card="my-nodes">
          <div class="card-head">
            <div class="card-title">{{ tr("我的节点", "My Nodes") }} <span class="count-badge num">{{ enabledNodeCount }} / {{ nodes.length }}</span></div>
            <div class="card-actions">
              <button class="btn-text" type="button" title="一键创建常用节点" aria-label="一键创建常用节点" data-op="common-nodes" @click="openCommonNodes"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M13 2 4 14h7l-1 8 9-12h-7l1-8Z"/></svg>{{ tr("一键常用", "Quick Set") }}</button>
              <button class="btn-icon" type="button" title="新建节点" aria-label="新建节点" data-op="new-node" @click="openCreateNode"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg></button>
            </div>
          </div>
          <div v-if="!regularNodes.length" class="card-body nodes-empty">
            <button class="btn-primary" type="button" @click="openCommonNodes">{{ tr("一键创建常用节点", "Create Common Nodes") }}</button>
            <p class="nodes-empty-hint">{{ tr("默认生成 Reality 与 Hysteria2", "Creates Reality and Hysteria2") }}</p>
          </div>
          <div v-else class="node-list scroll-list">
            <div v-for="node in regularNodes" :key="node.id" class="node-row">
              <div class="node-main">
                <span class="status-dot" :class="{ err: node.enabled && node.status === 'faulted', wait: !node.enabled }"></span>
                <CountryFlag :code="countryCode" />
                <div class="node-copy">
                  <span class="row-name" :title="node.name">{{ node.name }}</span>
                  <span class="node-proto">{{ protocolLabel(node.protocol) }} · :{{ node.port }}</span>
                </div>
                <span v-if="node.outboundId" class="node-exit-dot" title="静态出口"></span>
              </div>
              <div class="row-actions node-actions">
                <button class="switch node-switch" type="button" role="switch" :aria-checked="node.enabled" :aria-label="`${node.enabled ? tr('停用', 'Disable') : tr('启用', 'Enable')} ${node.name}`" @click="toggleNode(node)"></button>
                <button class="btn-icon" type="button" title="复制节点链接" :aria-label="`复制节点 ${node.name}`" @click="shareNode(node)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                <button class="btn-icon" type="button" title="编辑节点" :aria-label="`编辑节点 ${node.name}`" @click="editNode(node)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>
                <button class="btn-icon btn-icon-danger" type="button" title="删除节点" :aria-label="`删除节点 ${node.name}`" @click="deleteNode(node)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/></svg></button>
              </div>
            </div>
          </div>
          <div class="card-footer nodes-footer" data-testid="nodes-footer">
            <span class="card-footer-sum">{{ nodesFooterSummary }}</span>
            <span class="card-footer-meta num">{{ nodesFooterMeta }}</span>
          </div>
        </article>

        <article class="card fleet-card" data-card="servers">
          <div class="card-head">
            <div class="card-title">{{ tr("服务器机群", "Server Fleet") }} <span class="count-badge num">{{ remoteOnlineCount + 1 }} {{ tr("台在线", "online") }}</span></div>
            <div class="card-actions">
              <button class="btn-icon" type="button" title="添加服务器" aria-label="添加服务器" data-op="add-server" @click="openCreateServerModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg></button>
            </div>
          </div>
          <div class="fleet-table">
            <div class="fleet-list scroll-list">
              <div class="fleet-head" aria-hidden="true">
                <span>{{ tr("状态 / 服务器", "Status / Server") }}</span>
                <span>CPU</span>
                <span>{{ tr("内存", "Memory") }}</span>
                <span>{{ tr("月流量", "Traffic") }}</span>
                <span>{{ tr("到期", "Expiry") }}</span>
                <span>{{ tr("操作", "Actions") }}</span>
              </div>
              <div class="fleet-row" data-server="local">
                <button class="fleet-main fleet-main-trigger" type="button" data-op="server-detail" :title="tr('查看本机详细信息', 'View local server details')" @click="openServerDetail('local')">
                  <span class="status-dot" :class="{ err: status?.services.singBox !== 'active' }"></span>
                  <CountryFlag :code="countryCode" />
                  <span class="row-name" :title="serverName || 'J-UI'">{{ serverName || "J-UI" }}</span>
                  <span class="role-tag">{{ tr("主控", "Hub") }}</span>
                </button>
                <div class="mini-metric" :title="`CPU ${(status?.cpuPercent ?? 0).toFixed(1)}%`">
                  <div class="mini-head"><span class="mini-mobile-label">CPU</span><b class="num">{{ (status?.cpuPercent ?? 0).toFixed(0) }}%</b></div>
                  <div class="bar-track"><div class="bar-fill" :style="{ width: Math.min(100, status?.cpuPercent ?? 0) + '%' }"></div></div>
                </div>
                <div class="mini-metric" :title="`${tr('内存', 'Mem')} ${bytes(status?.memory.usedBytes)} / ${bytes(status?.memory.totalBytes)}`">
                  <div class="mini-head"><span class="mini-mobile-label">{{ tr("内存", "Mem") }}</span><b class="num">{{ (status?.memory.percent ?? 0).toFixed(0) }}%</b></div>
                  <div class="bar-track"><div class="bar-fill ok" :style="{ width: Math.min(100, status?.memory.percent ?? 0) + '%' }"></div></div>
                </div>
                <div class="mini-metric" :title="trafficBreakdownTitle">
                  <div class="mini-head"><span class="mini-mobile-label">{{ tr("流量", "Traffic") }}</span><b class="num">{{ bytes(cycleUsedBytes) }} / {{ cycleQuotaBytes > 0 ? bytes(cycleQuotaBytes) : "∞" }}</b></div>
                  <div class="bar-track"><div class="bar-fill" :style="{ width: cycleQuotaBytes > 0 ? Math.min(100, trafficQuotaPercent) + '%' : '0%' }"></div></div>
                </div>
                <span class="expiry-text" :class="{ warn: fleetOverview?.local.daysUntilExpiry !== undefined && fleetOverview?.local.daysUntilExpiry !== null && fleetOverview.local.daysUntilExpiry <= 14 && fleetOverview.local.daysUntilExpiry > 3, danger: fleetOverview?.local.daysUntilExpiry !== undefined && fleetOverview?.local.daysUntilExpiry !== null && fleetOverview.local.daysUntilExpiry <= 3 }">{{ localServerExpiry() }}</span>
                <div class="row-actions">
                  <button class="btn-text" type="button" title="校准流量" aria-label="校准流量" @click="openTrafficCalibration"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 18a8 8 0 1 1 16 0"/><path d="m12 14 4-4"/><circle cx="12" cy="14" r="1"/></svg>{{ tr("校准", "Calibrate") }}</button>
                </div>
              </div>
              <div v-for="server in fleetServers" :key="server.id" class="fleet-row" :class="{ 'is-offline': server.state === 'offline' }" :data-server="server.id">
                <button class="fleet-main fleet-main-trigger" type="button" data-op="server-detail" :title="tr('查看服务器详细信息', 'View server details')" @click="openServerDetail(server.id)">
                  <span class="status-dot" :class="{ err: server.state === 'offline', warn: server.state === 'waiting' }" :title="server.state"></span>
                  <CountryFlag :code="server.countryCode" />
                  <span class="row-name" :title="server.name">{{ server.name }}</span>
                  <span v-if="server.role" class="role-tag" :title="server.role">{{ server.role }}</span>
                </button>
                <div class="mini-metric" :title="`CPU ${(server.runtime?.cpuPercent ?? 0).toFixed(1)}%`">
                  <div class="mini-head"><span class="mini-mobile-label">CPU</span><b class="num">{{ (server.runtime?.cpuPercent ?? 0).toFixed(0) }}%</b></div>
                  <div class="bar-track"><div class="bar-fill" :style="{ width: Math.min(100, server.runtime?.cpuPercent ?? 0) + '%' }"></div></div>
                </div>
                <div class="mini-metric" :title="`${tr('内存', 'Mem')} ${bytes(server.runtime?.memory.usedBytes)} / ${bytes(server.runtime?.memory.totalBytes)}`">
                  <div class="mini-head"><span class="mini-mobile-label">{{ tr("内存", "Mem") }}</span><b class="num">{{ (server.runtime?.memory.percent ?? 0).toFixed(0) }}%</b></div>
                  <div class="bar-track"><div class="bar-fill ok" :style="{ width: Math.min(100, server.runtime?.memory.percent ?? 0) + '%' }"></div></div>
                </div>
                <div class="mini-metric" :title="fleetServerTraffic(server)">
                  <div class="mini-head"><span class="mini-mobile-label">{{ tr("流量", "Traffic") }}</span><b class="num">{{ bytes(server.cycleUsedBytes) }} / {{ server.quotaBytes > 0 ? bytes(server.quotaBytes) : "∞" }}</b></div>
                  <div class="bar-track"><div class="bar-fill" :style="{ width: serverTrafficPercent(server) + '%' }"></div></div>
                </div>
                <span class="expiry-text" :class="{ warn: server.daysUntilExpiry !== undefined && server.daysUntilExpiry !== null && server.daysUntilExpiry <= 14 && server.daysUntilExpiry > 3, danger: server.daysUntilExpiry !== undefined && server.daysUntilExpiry !== null && server.daysUntilExpiry <= 3 }">{{ fleetServerExpiry(server) }}</span>
                <div class="row-actions">
                  <button class="btn-text" type="button" title="安装命令" :aria-label="`安装命令 ${server.name}`" @click="openFleetServerAction(server, 'install')"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="m4 17 6-6-6-6"/><path d="M12 19h8"/></svg>{{ tr("安装命令", "Install") }}</button>
                  <button class="btn-icon" type="button" title="编辑服务器" :aria-label="`编辑服务器 ${server.name}`" @click="openEditServerModal(server)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>
                  <button class="btn-icon btn-icon-danger" type="button" title="删除服务器" :aria-label="`删除服务器 ${server.name}`" @click="deleteServerConfirm(server)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/></svg></button>
                </div>
              </div>
              <div v-if="!fleetServers.length" class="empty-line">{{ tr("尚未接入远程服务器", "No remote servers yet") }}</div>
            </div>
          </div>
          <div class="fleet-footer" data-testid="fleet-footer">
            <span class="fleet-footer-sum num">
              {{ tr("合计", "Total") }} {{ fleetServers.length + 1 }} {{ tr("台", "servers") }} · {{ tr("总流量", "Traffic") }} {{ bytes(fleetTotalUsedBytes) }}{{ fleetTotalQuotaBytes > 0 ? ` / ${bytes(fleetTotalQuotaBytes)}` : "" }}<template v-if="fleetNearestExpiryDays !== null"> · {{ fleetNearestExpiryDays < 0 ? tr(`已过期 ${Math.abs(fleetNearestExpiryDays)} 天`, `Expired ${Math.abs(fleetNearestExpiryDays)}d`) : tr(`最近到期 ${fleetNearestExpiryDays} 天`, `Nearest expiry ${fleetNearestExpiryDays}d`) }}</template>
            </span>
            <span class="fleet-footer-net num"><span class="net-down">↓ {{ bytes(fleetTotalDownloadRate) }}/s</span> · <span class="net-up">↑ {{ bytes(fleetTotalUploadRate) }}/s</span></span>
          </div>
        </article>

        <article class="card monitors-card" data-card="heartbeats">
          <div class="card-head">
            <div class="card-title">
              {{ tr("业务心跳", "Service Heartbeats") }}
              <span class="count-badge num">{{ upMonitorCount }} {{ tr("正常", "up") }}</span>
              <span v-if="abnormalMonitors.length" class="count-badge err num">{{ abnormalMonitors.length }} {{ tr("异常", "down") }}</span>
            </div>
            <div class="card-actions">
              <button class="btn-icon" type="button" title="全部重测" aria-label="全部重测" data-op="recheck-all" :disabled="recheckingAll" @click="recheckAllMonitors"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg></button>
              <button class="btn-icon" type="button" title="添加监控" aria-label="添加监控" data-op="add-monitor" @click="openCreateMonitorModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg></button>
            </div>
          </div>
          <div class="monitor-list scroll-list">
            <div v-if="!fleetMonitors.length" class="empty-line">{{ tr("暂无业务心跳监控", "No heartbeats yet") }}</div>
            <div v-for="monitor in sortedMonitors" :key="monitor.id" class="monitor-row" :class="{ 'is-down': monitor.lastStatus === 'down' || monitor.lastStatus === 'degraded' }" :data-monitor-id="monitor.id">
              <div class="monitor-main">
                <span class="status-dot" :class="{ err: monitor.lastStatus === 'down', warn: monitor.lastStatus === 'degraded' || monitor.lastStatus === 'unknown' }"></span>
                <div class="monitor-copy">
                  <span class="row-name" :title="monitor.name">{{ monitor.name }}</span>
                  <span class="monitor-tags"><span class="monitor-tag">{{ monitorKindTag(monitor) }}</span><span class="monitor-tag">{{ monitorServerLabelFor(monitor) }}</span></span>
                </div>
              </div>
              <span class="monitor-meta num" :class="{ err: monitor.lastStatus === 'down', warn: monitor.lastStatus !== 'down' && monitor.lastLatencyMs >= 500 }" :title="monitorHomeStatus(monitor)">{{ monitorRowStatus(monitor) }}</span>
              <div class="row-actions">
                <button class="btn-icon" type="button" title="立即检测" aria-label="立即检测" :disabled="checkingMonitorId === monitor.id" @click="checkOverviewMonitor(monitor)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg></button>
                <button class="btn-icon" type="button" title="编辑监控" aria-label="编辑监控" @click="openEditMonitorModal(monitor)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>
                <button class="btn-icon btn-icon-danger" type="button" title="删除监控" aria-label="删除监控" @click="deleteMonitorConfirm(monitor)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/></svg></button>
              </div>
            </div>
          </div>
          <div class="card-footer monitors-footer" data-testid="monitors-footer">
            <span class="card-footer-sum">{{ monitorsFooterSummary }}</span>
            <span class="card-footer-meta num">{{ monitorsAverageLatency !== null ? tr(`均延 ${monitorsAverageLatency} ms`, `Avg ${monitorsAverageLatency} ms`) : "—" }}</span>
          </div>
        </article>

        <article class="card routing-card" data-card="routing">
          <div class="card-head">
            <div class="card-title">{{ tr("分流与出口", "Routing & Exits") }}</div>
          </div>
          <div class="routing-body">
            <div class="routing-tabs" role="tablist" aria-label="网络分流与出口">
              <button type="button" role="tab" data-routing-tab="rules" :aria-selected="routingTab === 'rules'" :class="{ active: routingTab === 'rules' }" @click="routingTab = 'rules'">{{ tr("分流规则", "Routing") }}</button>
              <button type="button" role="tab" data-routing-tab="proxy" :aria-selected="routingTab === 'proxy'" :class="{ active: routingTab === 'proxy' }" @click="routingTab = 'proxy'">{{ tr("住宅出口", "Residential") }} <span class="tab-count num">{{ temporaryNodes.length }}</span></button>
              <button type="button" role="tab" data-routing-tab="landing" :aria-selected="routingTab === 'landing'" :class="{ active: routingTab === 'landing' }" @click="routingTab = 'landing'">{{ tr("AI 落地", "AI Landing") }}</button>
            </div>

            <div v-if="routingTab === 'rules'" class="routing-view rules-view">
              <div class="routing-row">
                <span class="routing-label">{{ tr("出站 IP", "Outbound IP") }}</span>
                <div class="segmented outbound-segmented" role="group" :aria-label="tr('原生出站 IP 策略', 'Outbound IP Strategy')">
                  <button v-for="option in outboundQuickOptions" :key="option.value" type="button" class="segmented-button" :class="{ active: outboundStrategy === option.value }" :aria-pressed="outboundStrategy === option.value" :data-strategy="option.value" @click="setQuickOutboundStrategy(option.value)">{{ option.label }}</button>
                </div>
              </div>
              <div class="routing-row">
                <span class="routing-label" title="阻断代理通道 UDP 443 避免卡顿">{{ tr("拦截 QUIC", "Block QUIC") }}</span>
                <button class="switch quic-switch" type="button" role="switch" :aria-checked="subscriptionRules.blockQuic" :aria-label="tr('拦截代理通道 QUIC', 'Block proxy QUIC')" title="拦截代理通道 QUIC (UDP 443)" data-op="quic-switch" @click="toggleQuicBlock"></button>
              </div>
              <p v-if="rulesError" class="alert error">{{ rulesError }}</p>
              <form class="input-group domain-input-group" @submit.prevent="addQuickDomain('direct')">
                <label class="sr-only" for="quick-domain-input">{{ tr("输入网站域名", "Website domain") }}</label>
                <input id="quick-domain-input" v-model="quickDomain" class="text-input" type="text" autocomplete="off" spellcheck="false" :placeholder="tr('输入域名（如 claude.ai）', 'Domain (e.g. claude.ai)')">
                <button class="btn-soft btn-sm" type="button" @click="addQuickDomain('direct')">{{ tr("直连", "Direct") }}</button>
                <button class="btn-soft btn-sm" type="button" @click="addQuickDomain('proxy')">{{ tr("代理", "Proxy") }}</button>
              </form>
              <div class="rules-list scroll-list">
                <div class="rule-group">
                  <div class="rule-group-head">
                    <span>{{ tr("强制直连", "Direct") }} ({{ directCustomDomains.length }})</span>
                    <button class="btn-icon" type="button" title="批量编辑规则" aria-label="批量编辑规则" data-op="bulk-rules" @click="openBulkRulesModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>
                  </div>
                  <div class="chip-row compact-chips">
                    <span v-if="!directCustomDomains.length" class="empty-line">—</span>
                    <span v-for="domain in directCustomDomains" :key="'d:' + domain" class="rule-chip"><span class="dot-tag"></span>{{ domain }}<button type="button" :aria-label="`移除 ${domain}`" title="移除" @click="removeQuickDomain('direct', domain)">×</button></span>
                  </div>
                </div>
                <div class="rule-group">
                  <div class="rule-group-head"><span>{{ tr("强制代理", "Proxy") }} ({{ proxyCustomDomains.length }})</span></div>
                  <div class="chip-row compact-chips">
                    <span v-if="!proxyCustomDomains.length" class="empty-line">—</span>
                    <span v-for="domain in proxyCustomDomains" :key="'p:' + domain" class="rule-chip proxy"><span class="dot-tag"></span>{{ domain }}<button type="button" :aria-label="`移除 ${domain}`" title="移除" @click="removeQuickDomain('proxy', domain)">×</button></span>
                  </div>
                </div>
              </div>
            </div>

            <div v-else-if="routingTab === 'proxy'" class="routing-view proxy-view">
              <div class="sub-header">
                <span class="sub-label">{{ tr("已绑定住宅出口", "Bound Static Exits") }} <span class="count-badge num">{{ temporaryNodes.length }}</span></span>
                <button class="btn-text" type="button" data-op="add-residential" :disabled="!residentialEligibleNodes.length" @click="openResidentialModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>{{ tr("绑定住宅出口", "Bind Exit") }}</button>
              </div>
              <div v-if="!temporaryNodes.length" class="proxy-empty">
                <p>{{ residentialEligibleNodes.length ? tr("将任意常规节点绑定至 SOCKS5 / HTTP 静态住宅代理，适合运营号独立出口。", "Bind any regular node to a SOCKS5 / HTTP static residential proxy for isolated exits.") : tr("请先在「我的节点」创建至少一个常规节点后再绑定。", "Create at least one regular node in My Nodes first.") }}</p>
                <button class="btn-primary" type="button" :disabled="!residentialEligibleNodes.length" @click="openResidentialModal">{{ tr("绑定住宅出口", "Bind Residential Exit") }}</button>
              </div>
              <div v-else class="static-exit-list scroll-list">
                <div v-for="node in temporaryNodes" :key="node.id" class="static-exit-row">
                  <span class="status-dot" :class="{ err: residentialNodeFaulted(node) }"></span>
                  <div class="static-exit-copy">
                    <strong :title="node.name">{{ node.name }}</strong>
                    <small>{{ outboundForNode(node)?.observedIp || "—" }} · {{ outboundGeoSubtitle(node) || "—" }} · :{{ node.port }}</small>
                  </div>
                  <div class="row-actions">
                    <button v-if="node.outboundId" class="btn-icon" type="button" title="检测出口" aria-label="检测出口" :disabled="checkingOutboundId === node.outboundId" @click="checkOutbound(node.outboundId)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg></button>
                    <button class="btn-icon" type="button" title="复制节点链接" aria-label="复制节点链接" @click="copyTemporaryNode(node)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                    <button class="btn-icon btn-icon-danger" type="button" title="解绑并删除" aria-label="解绑并删除" @click="deleteTemporaryNode(node)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/></svg></button>
                  </div>
                </div>
              </div>
            </div>

            <div v-else class="routing-view landing-view">
              <div id="landing-section" class="landing-panel-wrap">
                <LandingPanel class="panel" :language="language" :preview="systemInfo.demoPreview === true" />
              </div>
            </div>
          </div>
        </article>

        <article class="card network-trend-card" data-card="network-trend">
          <div class="card-head">
            <div class="card-title">{{ tr("实时网络趋势", "Live Network") }}</div>
            <div class="trend-legend">
              <span class="legend-item down"><i></i>{{ tr("下行", "Down") }}</span>
              <span class="legend-item up"><i></i>{{ tr("上行", "Up") }}</span>
              <span class="legend-peak num">{{ tr("峰值", "Peak") }} {{ bytes(networkTrend.peak) }}/s</span>
            </div>
          </div>
          <div class="card-body trend-body">
            <svg class="net-sparkline" viewBox="0 0 360 72" preserveAspectRatio="none" role="img" :aria-label="tr('实时网络速率趋势', 'Live network throughput trend')">
              <g class="net-grid" aria-hidden="true">
                <line x1="4" y1="20" x2="356" y2="20" />
                <line x1="4" y1="38" x2="356" y2="38" />
                <line x1="4" y1="56" x2="356" y2="56" />
                <line class="baseline" x1="4" y1="66" x2="356" y2="66" />
              </g>
              <path class="net-area-down" :d="networkTrend.downArea" />
              <path class="net-line-down" :d="networkTrend.downLine" />
              <path class="net-line-up" :d="networkTrend.upLine" />
              <circle class="net-dot-down" :cx="networkTrend.downLast.x" :cy="networkTrend.downLast.y" r="2.8" />
              <circle class="net-dot-up" :cx="networkTrend.upLast.x" :cy="networkTrend.upLast.y" r="2.8" />
            </svg>
            <div class="io-split">
              <div class="io-split-head">
                <span class="io-item"><i class="rx"></i>{{ tr("入站", "In") }} <strong class="num">{{ bytes(cycleRxBytes) }}</strong></span>
                <span class="io-item"><i class="tx"></i>{{ tr("出站", "Out") }} <strong class="num">{{ bytes(cycleTxBytes) }}</strong></span>
                <span class="io-total num">{{ tr("累计", "Total") }} {{ bytes(allTimeTotalBytes) }}</span>
              </div>
              <div class="io-track" aria-hidden="true">
                <span class="io-fill rx" :style="{ width: ioRxPercent + '%' }"></span>
                <span class="io-fill tx" :style="{ width: ioTxPercent + '%' }"></span>
              </div>
            </div>
          </div>
        </article>

        <article class="card activity-card" data-card="activity">
          <div class="card-head">
            <div class="card-title">{{ tr("运行动态", "Activity") }}</div>
            <div class="card-actions">
              <span class="activity-version" :title="coreVersionLabel">{{ coreVersionLabel }}</span>
              <button class="btn-icon" type="button" :title="tr('打开系统日志', 'Open logs')" :aria-label="tr('打开系统日志', 'Open logs')" data-op="logs" @click="loadLogs"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h5"/></svg></button>
            </div>
          </div>
          <div class="card-body activity-body">
            <div v-for="row in activityRows" :key="row.id" class="activity-row" :class="`level-${row.level}`">
              <span class="activity-dot" :class="row.level"></span>
              <span class="activity-message" :title="row.title">{{ row.message }}</span>
              <span class="activity-time num">{{ row.time }}</span>
            </div>
          </div>
        </article>
      </div>
    </main>

    <div class="toast-stack">
      <p v-if="systemInfo.demoPreview" class="alert warning toast show" role="status">{{ tr("本地界面演示：节点和规则均为示例，操作不会应用到 VPS。", "Local UI preview: nodes and rules are samples. Changes do not reach a VPS.") }}</p>
      <p v-if="session.defaultCredentials" class="alert warning default-password-warning toast show">{{ tr("当前密码为默认密码，请及时修改！", "The current password is the default password. Change it immediately!") }}</p>
      <p v-if="error" class="alert error toast show" role="alert">{{ error }} <button class="btn-link danger-link" type="button" @click="retryRefresh">{{ tr("重试", "Retry") }}</button></p>
      <p v-if="notice" class="alert success toast show" role="status">{{ notice }}</p>
      <p v-if="eventsHealthKnown && !eventsConnected" class="alert warning toast show">{{ tr("实时状态连接已中断；当前指标可能已经过期。", "The live status connection was interrupted; displayed metrics may be stale.") }}</p>
    </div>

    <!-- Modals -->
    <div v-if="detailView" class="modal-backdrop" @click.self="closeServerDetail">
      <section class="modal modal-lg server-detail-modal" role="dialog" aria-modal="true" aria-labelledby="server-detail-title" data-testid="server-detail-modal">
        <div class="modal-head detail-modal-head">
          <div class="detail-title-group">
            <CountryFlag :code="detailView.countryCode" />
            <h2 id="server-detail-title">{{ detailView.name }}</h2>
            <span v-if="detailView.role" class="role-tag">{{ detailView.role }}</span>
            <span class="status-pill" :class="{ muted: detailView.state === 'waiting', err: detailView.state === 'offline' }">{{ detailView.stateLabel }}</span>
          </div>
          <div class="modal-head-actions">
            <a
              v-if="detailView.safeProviderUrl"
              class="btn-primary detail-provider-link"
              :href="detailView.safeProviderUrl"
              target="_blank"
              rel="noopener noreferrer"
              data-testid="server-provider-link"
            >
              <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/></svg>
              {{ detailView.provider ? tr(`打开 ${detailView.provider}`, `Open ${detailView.provider}`) : tr("打开官网", "Open Website") }}
            </a>
            <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeServerDetail"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
          </div>
        </div>

        <div class="detail-metrics-strip">
          <div class="detail-metric-box">
            <span class="detail-metric-label">CPU</span>
            <strong class="num">{{ detailView.cpuPercent.toFixed(1) }}%</strong>
            <div class="bar-track"><div class="bar-fill" :style="{ width: Math.min(100, detailView.cpuPercent) + '%' }"></div></div>
          </div>
          <div class="detail-metric-box">
            <span class="detail-metric-label">{{ tr("内存", "Memory") }}</span>
            <strong class="num">{{ detailView.memoryPercent.toFixed(0) }}% <small v-if="detailView.memoryTotal > 0">{{ bytes(detailView.memoryUsed) }} / {{ bytes(detailView.memoryTotal) }}</small></strong>
            <div class="bar-track"><div class="bar-fill ok" :style="{ width: Math.min(100, detailView.memoryPercent) + '%' }"></div></div>
          </div>
          <div class="detail-metric-box">
            <span class="detail-metric-label">{{ tr("磁盘", "Disk") }}</span>
            <strong class="num">{{ detailView.diskPercent.toFixed(0) }}% <small v-if="detailView.diskTotal > 0">{{ bytes(detailView.diskUsed) }} / {{ bytes(detailView.diskTotal) }}</small></strong>
            <div class="bar-track"><div class="bar-fill warn" :style="{ width: Math.min(100, detailView.diskPercent) + '%' }"></div></div>
          </div>
          <div class="detail-metric-box">
            <span class="detail-metric-label">{{ tr("实时网速", "Network") }}</span>
            <strong class="num detail-rate-pair"><span class="net-down">↓ {{ bytes(detailView.rxRate) }}/s</span><span class="net-up">↑ {{ bytes(detailView.txRate) }}/s</span></strong>
            <span class="detail-metric-sub num">{{ tr("运行时长", "Uptime") }} {{ uptime(detailView.uptimeSeconds) }}</span>
          </div>
        </div>

        <div class="detail-sections-grid">
          <div class="detail-section">
            <h3>{{ tr("服务商与接入", "Provider & Access") }}</h3>
            <div class="detail-kv-list">
              <div class="detail-kv">
                <span>{{ tr("服务商", "Provider") }}</span>
                <strong>{{ detailView.provider || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("官网 / 控制台", "Website") }}</span>
                <span class="detail-kv-actions">
                  <template v-if="detailView.safeProviderUrl">
                    <a class="detail-inline-link" :href="detailView.safeProviderUrl" target="_blank" rel="noopener noreferrer">{{ detailView.safeProviderUrl }}</a>
                    <button class="btn-icon" type="button" :title="tr('复制链接', 'Copy URL')" :aria-label="tr('复制链接', 'Copy URL')" @click="copyDetailField(tr('官网链接', 'Website URL'), detailView.safeProviderUrl)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                  </template>
                  <button v-else class="btn-text detail-add-link" type="button" @click="editCurrentDetailServer">{{ tr("添加官网链接", "Add website link") }}</button>
                </span>
              </div>
              <div class="detail-kv">
                <span>{{ tr("主机地址", "Host") }}</span>
                <span class="detail-kv-actions">
                  <strong class="num">{{ detailView.host || "—" }}</strong>
                  <button v-if="detailView.host" class="btn-icon" type="button" :title="tr('复制地址', 'Copy host')" :aria-label="tr('复制地址', 'Copy host')" @click="copyDetailField(tr('主机地址', 'Host'), detailView.host)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                </span>
              </div>
              <div class="detail-kv">
                <span>IPv4</span>
                <span class="detail-kv-actions">
                  <strong class="num">{{ detailView.ipv4 || "—" }}</strong>
                  <button v-if="detailView.ipv4" class="btn-icon" type="button" :title="tr('复制 IPv4', 'Copy IPv4')" :aria-label="tr('复制 IPv4', 'Copy IPv4')" @click="copyDetailField('IPv4', detailView.ipv4)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                </span>
              </div>
              <div v-if="detailView.ipv6" class="detail-kv">
                <span>IPv6</span>
                <span class="detail-kv-actions">
                  <strong class="num">{{ detailView.ipv6 }}</strong>
                  <button class="btn-icon" type="button" :title="tr('复制 IPv6', 'Copy IPv6')" :aria-label="tr('复制 IPv6', 'Copy IPv6')" @click="copyDetailField('IPv6', detailView.ipv6)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg></button>
                </span>
              </div>
              <div class="detail-kv">
                <span>{{ tr("主机名", "Hostname") }}</span>
                <strong class="num">{{ detailView.hostname || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("国家 / 地区", "Country") }}</span>
                <strong>{{ countryLabel(detailView.countryCode) }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("到期时间", "Expiry") }}</span>
                <strong class="num">
                  <template v-if="detailView.expiresAt">
                    {{ detailView.expiresAt }}
                    <span v-if="detailView.daysUntilExpiry !== undefined && detailView.daysUntilExpiry !== null" class="detail-expiry-note" :class="{ warn: detailView.daysUntilExpiry <= 14 && detailView.daysUntilExpiry > 3, danger: detailView.daysUntilExpiry <= 3 }">
                      ({{ detailView.daysUntilExpiry < 0 ? tr(`已过期 ${Math.abs(detailView.daysUntilExpiry)} 天`, `Expired ${Math.abs(detailView.daysUntilExpiry)}d`) : tr(`剩 ${detailView.daysUntilExpiry} 天`, `${detailView.daysUntilExpiry}d left`) }})
                    </span>
                  </template>
                  <template v-else>—</template>
                </strong>
              </div>
              <div v-if="detailView.notes" class="detail-kv detail-kv-notes">
                <span>{{ tr("备注", "Notes") }}</span>
                <strong>{{ detailView.notes }}</strong>
              </div>
            </div>
          </div>

          <div class="detail-section">
            <h3>{{ tr("系统与硬件", "System & Hardware") }}</h3>
            <div class="detail-kv-list">
              <div class="detail-kv">
                <span>{{ tr("操作系统", "OS") }}</span>
                <strong>{{ detailView.os || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("内核", "Kernel") }}</span>
                <strong class="num">{{ detailView.kernel || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>CPU</span>
                <strong>{{ detailView.cpuModel || "—" }}<template v-if="detailView.cpuCores > 0"> ({{ detailView.cpuCores }} vCPU)</template></strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("架构 / 虚拟化", "Arch / Virt") }}</span>
                <strong class="num">{{ [detailView.arch, detailView.virtualization].filter(Boolean).join(" · ") || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("系统负载", "Load Avg") }}</span>
                <strong class="num">{{ detailView.load.length ? detailView.load.map(v => v.toFixed(2)).join(" / ") : "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ tr("主网卡", "Interface") }}</span>
                <strong class="num">{{ detailView.iface || "—" }}</strong>
              </div>
              <div class="detail-kv">
                <span>{{ detailView.isLocal ? tr("核心版本", "Core Version") : tr("探针版本", "Agent Version") }}</span>
                <strong class="num">{{ detailView.versionLabel }}</strong>
              </div>
              <div v-if="!detailView.isLocal && detailView.lastSeenAt" class="detail-kv">
                <span>{{ tr("最近上报", "Last Report") }}</span>
                <strong class="num">{{ displayDateTime(new Date(detailView.lastSeenAt * 1000).toISOString()) }}</strong>
              </div>
            </div>
          </div>

          <div class="detail-section detail-section-wide">
            <h3>{{ tr("流量与账单", "Traffic & Billing") }}</h3>
            <div class="detail-traffic-summary">
              <div class="detail-traffic-head">
                <strong class="num">{{ bytes(detailView.cycleUsedBytes) }} / {{ detailView.quotaBytes > 0 ? bytes(detailView.quotaBytes) : "∞" }}</strong>
                <span class="num">{{ billingModeLabel(detailView.billingMode) }} · {{ tr(`每月 ${detailView.resetDay} 日重置`, `Resets day ${detailView.resetDay}`) }}<template v-if="detailView.resetDaysLeft !== undefined"> · {{ tr(`距重置 ${detailView.resetDaysLeft} 天`, `Reset in ${detailView.resetDaysLeft}d`) }}</template></span>
              </div>
              <div v-if="detailView.quotaBytes > 0" class="bar-track"><div class="bar-fill" :class="{ warn: detailView.quotaPercent >= 80 && detailView.quotaPercent < 95, err: detailView.quotaPercent >= 95 }" :style="{ width: detailView.quotaPercent + '%' }"></div></div>
              <div class="detail-traffic-grid num">
                <span>{{ tr("本月入站", "Cycle RX") }}: <strong>{{ bytes(detailView.cycleRx) }}</strong></span>
                <span>{{ tr("本月出站", "Cycle TX") }}: <strong>{{ bytes(detailView.cycleTx) }}</strong></span>
                <span>{{ tr("累计入站", "Total RX") }}: <strong>{{ bytes(detailView.totalRx) }}</strong></span>
                <span>{{ tr("累计出站", "Total TX") }}: <strong>{{ bytes(detailView.totalTx) }}</strong></span>
              </div>
            </div>
          </div>

          <div v-if="detailView.systemdUnits.length || detailView.monitors.length" class="detail-section detail-section-wide">
            <h3>{{ tr("关联服务与心跳", "Services & Heartbeats") }}</h3>
            <div v-if="detailView.systemdUnits.length" class="detail-unit-pills">
              <span v-for="unit in detailView.systemdUnits" :key="unit.name" class="detail-unit-pill" :class="{ ok: unit.state === 'active', err: unit.state !== 'active' }">
                <span class="status-dot" :class="{ err: unit.state !== 'active' }"></span>
                <span class="num">{{ unit.name }}</span>
                <small>{{ unit.state }}</small>
              </span>
            </div>
            <div v-if="detailView.monitors.length" class="detail-monitor-list">
              <div v-for="monitor in detailView.monitors" :key="monitor.id" class="detail-monitor-item">
                <span class="status-dot" :class="{ err: monitor.lastStatus === 'down', warn: monitor.lastStatus === 'degraded' || monitor.lastStatus === 'unknown' }"></span>
                <strong>{{ monitor.name }}</strong>
                <span class="monitor-tag">{{ monitorKindTag(monitor) }}</span>
                <span class="detail-monitor-target num">{{ monitor.target }}</span>
                <span class="monitor-meta num" :class="{ err: monitor.lastStatus === 'down' }">{{ monitorRowStatus(monitor) }}</span>
              </div>
            </div>
          </div>
        </div>

        <div class="modal-footer-actions">
          <button v-if="!detailView.isLocal && detailView.server" class="btn-soft modal-secondary-left" type="button" @click="showInstallForServer(detailView.server)">{{ tr("安装命令", "Install Command") }}</button>
          <button v-if="detailView.isLocal" class="btn-soft modal-secondary-left" type="button" @click="openTrafficCalibration">{{ tr("校准流量", "Calibrate Traffic") }}</button>
          <button class="btn-soft" type="button" @click="editCurrentDetailServer">{{ detailView.isLocal ? tr("编辑本机信息", "Edit Local Info") : tr("编辑服务器", "Edit Server") }}</button>
          <button class="btn-ghost" type="button" @click="closeServerDetail">{{ tr("关闭", "Close") }}</button>
        </div>
      </section>
    </div>

    <div v-if="showLocalMetaModal" class="modal-backdrop" @click.self="showLocalMetaModal = false">
      <section class="modal modal-sm" role="dialog" aria-modal="true" aria-labelledby="local-meta-modal-title">
        <div class="modal-head">
          <h2 id="local-meta-modal-title">{{ tr("编辑本机信息", "Edit Local Server Info") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="showLocalMetaModal = false"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <p v-if="localMetaError" class="alert error">{{ localMetaError }}</p>
        <form @submit.prevent="saveLocalMetaModal">
          <div class="form-grid">
            <div class="field"><label for="local-provider">{{ tr("服务商", "Provider") }}</label><input id="local-provider" v-model.trim="localMetaForm.provider" maxlength="64" :placeholder="tr('如 DataWave / AWS', 'e.g. DataWave / AWS')"></div>
            <div class="field"><label for="local-expires">{{ tr("到期日", "Expiry Date") }}</label><input id="local-expires" v-model.trim="localMetaForm.expiresAt" type="date"></div>
          </div>
          <div class="field"><label for="local-provider-url">{{ tr("服务商官网 / 控制台链接", "Provider Website / Console URL") }}</label><input id="local-provider-url" v-model.trim="localMetaForm.providerUrl" type="url" maxlength="512" placeholder="https://example.com/console"></div>
          <div class="field"><label for="local-notes">{{ tr("备注", "Notes") }}</label><input id="local-notes" v-model.trim="localMetaForm.notes" maxlength="500" :placeholder="tr('如 续费价格、用途说明', 'e.g. renewal price, usage notes')"></div>
          <div class="modal-footer-actions">
            <button class="btn-ghost" type="button" @click="showLocalMetaModal = false">{{ tr("取消", "Cancel") }}</button>
            <button class="btn-primary" type="submit" :disabled="localMetaSaving">{{ localMetaSaving ? tr("保存中…", "Saving…") : tr("保存本机信息", "Save Info") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="showServerModal" class="modal-backdrop" @click.self="showServerModal = false">
      <section class="modal modal-sm" role="dialog" aria-modal="true" aria-labelledby="server-modal-title">
        <div class="modal-head">
          <h2 id="server-modal-title">{{ editingServerId ? tr("编辑服务器", "Edit Server") : tr("添加服务器", "Add Server") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="showServerModal = false"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <p v-if="serverFormError" class="alert error">{{ serverFormError }}</p>
        <form @submit.prevent="saveServerModal">
          <div class="form-grid">
            <div class="field"><label for="server-name">{{ tr("名称", "Name") }}</label><input id="server-name" v-model.trim="serverForm.name" required maxlength="64" :placeholder="tr('如 Tokyo-Edge', 'e.g. Tokyo-Edge')"></div>
            <div class="field"><label for="server-role">{{ tr("角色标签", "Role") }}</label><input id="server-role" v-model.trim="serverForm.role" maxlength="32" :placeholder="tr('如 应用 / 边缘节点', 'e.g. App / Edge')"></div>
            <div class="field"><label for="server-country">{{ tr("国家 / 地区", "Country / Region") }}</label><DropdownField v-model="serverForm.countryCode" :options="countryOptions" :theme="theme" :language="language" input-id="server-country" menu-id="server-country-menu" :placeholder="tr('搜索国家或代码（如 AU）', 'Search country or code (e.g. AU)')" :trigger-label="tr('国家', 'country')" leading-flag searchable /></div>
            <div class="field"><label for="server-host">{{ tr("主机地址", "Host") }}</label><input id="server-host" v-model.trim="serverForm.host" maxlength="253" placeholder="203.0.113.10"></div>
            <div class="field"><label for="server-provider">{{ tr("服务商", "Provider") }}</label><input id="server-provider" v-model.trim="serverForm.provider" maxlength="64" :placeholder="tr('如 AWS Lightsail / Vultr', 'e.g. AWS Lightsail / Vultr')"></div>
            <div class="field"><label for="server-provider-url">{{ tr("服务商官网 / 控制台", "Provider Website") }}</label><input id="server-provider-url" v-model.trim="serverForm.providerUrl" type="url" maxlength="512" placeholder="https://lightsail.aws.amazon.com"></div>
            <div class="field"><label for="server-quota">{{ tr("月流量配额", "Monthly Quota") }} (GB)</label><input id="server-quota" v-model.number="serverForm.quotaGB" type="number" min="0" step="0.1"></div>
            <div class="field"><label for="server-reset-day">{{ tr("账单重置日", "Reset Day") }} (1-28)</label><input id="server-reset-day" v-model.number="serverForm.resetDay" type="number" min="1" max="28" required></div>
            <div class="field"><label for="server-expires">{{ tr("到期日", "Expiry Date") }}</label><input id="server-expires" v-model.trim="serverForm.expiresAt" type="date"></div>
            <div class="field"><label for="server-billing">{{ tr("计费方式", "Billing Mode") }}</label>
              <select id="server-billing" v-model="serverForm.billingMode">
                <option value="bidirectional">{{ tr("双向合计", "Bidirectional") }}</option>
                <option value="upload_only">{{ tr("仅出站上传", "Upload Only") }}</option>
                <option value="max">{{ tr("取较大值", "Max of In / Out") }}</option>
              </select>
            </div>
          </div>
          <div class="field"><label for="server-notes">{{ tr("备注", "Notes") }}</label><input id="server-notes" v-model.trim="serverForm.notes" maxlength="500"></div>
          <div v-if="editingServerId" class="field"><label for="server-calibrated">{{ tr("校准当前周期已用", "Calibrate Current Used") }} (GB)</label><input id="server-calibrated" v-model.trim="serverForm.calibratedUsedGB" type="number" min="0" step="0.01" :placeholder="tr('留空则保持当前累计值', 'Leave empty to keep current total')"></div>
          <div class="modal-footer-actions">
            <button v-if="editingServerId" class="btn-soft modal-secondary-left" type="button" @click="rotateServerToken">{{ tr("重置 Agent Token", "Reset Agent Token") }}</button>
            <button class="btn-ghost" type="button" @click="showServerModal = false">{{ tr("取消", "Cancel") }}</button>
            <button class="btn-primary" type="submit" :disabled="serverSaving">{{ serverSaving ? tr("保存中…", "Saving…") : tr("保存服务器", "Save Server") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="showInstallModal && installInfo" class="modal-backdrop" @click.self="showInstallModal = false">
      <section class="modal modal-sm fleet-install-modal" role="dialog" aria-modal="true" aria-label="一键安装命令">
        <div class="modal-head">
          <h2>{{ tr("一键安装探针命令", "One-click Agent Install") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="showInstallModal = false"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <p class="fleet-token-warning">{{ tr("在目标 VPS 以 sudo 执行以下命令。Token 仅展示这一次，关闭后无法再次查看；如遗失请在编辑服务器中重置 Token。", "Run this with sudo on the target VPS. The token is shown only once; reset it from Edit Server if lost.") }}</p>
        <div class="code-box" data-testid="fleet-install-command">{{ installInfo.command }}</div>
        <div class="modal-footer-actions">
          <button class="btn-primary" type="button" @click="copyInstallCommand"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>{{ installCopied ? tr("已复制 ✓", "Copied ✓") : tr("复制命令", "Copy Command") }}</button>
          <button class="btn-ghost" type="button" @click="showInstallModal = false">{{ tr("关闭", "Close") }}</button>
        </div>
      </section>
    </div>

    <div v-if="showMonitorModal" class="modal-backdrop" @click.self="showMonitorModal = false">
      <section class="modal modal-sm" role="dialog" aria-modal="true" aria-labelledby="monitor-modal-title">
        <div class="modal-head">
          <h2 id="monitor-modal-title">{{ editingMonitorId ? tr("编辑业务监控", "Edit Monitor") : tr("添加业务监控", "Add Monitor") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="showMonitorModal = false"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <p v-if="monitorFormError" class="alert error">{{ monitorFormError }}</p>
        <form @submit.prevent="saveMonitorModal">
          <div class="form-grid">
            <div class="field"><label for="monitor-name">{{ tr("名称", "Name") }}</label><input id="monitor-name" v-model.trim="monitorForm.name" required maxlength="64" :placeholder="tr('如 官网 HTTPS / 核心服务', 'e.g. Website HTTPS / Core Service')"></div>
            <div class="field"><label for="monitor-server">{{ tr("所属节点", "Server") }}</label>
              <select id="monitor-server" v-model.number="monitorForm.serverId">
                <option :value="0">{{ tr("本机主控", "Local Hub") }}</option>
                <option v-for="server in fleetServers" :key="server.id" :value="server.id">{{ server.name }}</option>
              </select>
            </div>
            <div class="field"><label for="monitor-kind">{{ tr("类型", "Kind") }}</label>
              <select id="monitor-kind" v-model="monitorForm.kind">
                <option value="http">HTTP / HTTPS</option>
                <option value="tcp">TCP</option>
                <option value="systemd">systemd</option>
              </select>
            </div>
            <div class="field"><label for="monitor-target">{{ tr("目标", "Target") }}</label><input id="monitor-target" v-model.trim="monitorForm.target" required :placeholder="monitorForm.kind === 'http' ? 'https://example.com' : monitorForm.kind === 'tcp' ? 'host:port' : 'nginx.service'"></div>
            <div v-if="monitorForm.kind === 'http'" class="field"><label for="monitor-expected">{{ tr("期望状态码 (0 接受 200-399)", "Expected Status (0 = 200-399)") }}</label><input id="monitor-expected" v-model.number="monitorForm.expectedStatus" type="number" min="0" max="599"></div>
            <div class="field"><label for="monitor-interval">{{ tr("检测间隔", "Interval") }} (s, 30-3600)</label><input id="monitor-interval" v-model.number="monitorForm.intervalSec" type="number" min="30" max="3600" required></div>
            <div class="field"><label for="monitor-timeout">{{ tr("超时", "Timeout") }} (s, 2-30)</label><input id="monitor-timeout" v-model.number="monitorForm.timeoutSec" type="number" min="2" max="30" required></div>
          </div>
          <label class="toggle-row"><input v-model="monitorForm.enabled" type="checkbox"><span><strong>{{ tr("启用自动检测", "Enable scheduled checks") }}</strong></span></label>
          <div class="modal-footer-actions">
            <button class="btn-primary" type="submit" :disabled="monitorSaving">{{ monitorSaving ? tr("保存中…", "Saving…") : tr("保存业务监控", "Save Monitor") }}</button>
            <button class="btn-ghost" type="button" @click="showMonitorModal = false">{{ tr("取消", "Cancel") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="activeModal === 'qr'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-qr" role="dialog" aria-modal="true" aria-label="订阅二维码">
        <div class="modal-head">
          <h2>{{ tr("手机扫码一键导入", "Scan to Import") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <div class="qr-format-tabs">
          <button v-for="profile in subscriptionProfiles" :key="profile.format" type="button" :class="{ active: qrSubscriptionFormat === profile.format }" @click="qrSubscriptionFormat = profile.format">{{ profile.label }}</button>
        </div>
        <div v-if="subscription" class="qr-code-surface qr-modal-surface">
          <QrcodeVue :value="subscriptionURL(qrSubscriptionFormat)" :size="196" level="M" render-as="svg" background="#ffffff" foreground="#111827"/>
        </div>
        <button class="btn-primary qr-copy-btn" type="button" :disabled="!subscription" @click="copySubscription(qrSubscriptionFormat)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>{{ tr("复制订阅链接", "Copy Subscription Link") }}</button>
      </section>
    </div>

    <div v-if="activeModal === 'preview'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-lg preview-modal" role="dialog" aria-modal="true" aria-label="Clash 实时预览">
        <div class="modal-head">
          <h2>{{ tr("Clash 实时预览", "Live Clash Preview") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <div class="preview-head-tools">
          <div class="clash-profile-tabs preview-profile-tabs">
            <button type="button" :class="{ active: clashSubscriptionProfile === 'split' }" @click="switchClashPreviewProfile('split')">{{ tr("智能分流", "Anti-leak Split") }}</button>
            <button type="button" :class="{ active: clashSubscriptionProfile === 'global' }" @click="switchClashPreviewProfile('global')">{{ tr("全局极简", "Minimal Global") }}</button>
          </div>
          <div class="row-actions preview-actions">
            <button class="btn-soft" type="button" :disabled="clashPreviewLoading" @click="loadClashPreview(clashSubscriptionProfile)"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg>{{ tr("刷新", "Refresh") }}</button>
            <button class="btn-soft" type="button" :disabled="!clashPreviewContent" @click="copyClashPreview"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>{{ clashPreviewCopied ? tr("已复制 ✓", "Copied ✓") : tr("复制 YAML", "Copy YAML") }}</button>
          </div>
        </div>
        <p v-if="clashPreviewError" class="alert error">{{ clashPreviewError }}</p>
        <pre class="logs preview-yaml">{{ clashPreviewLoading ? tr("正在生成预览…", "Loading preview…") : (clashPreviewContent || tr("暂无可预览节点", "No exportable nodes")) }}</pre>
      </section>
    </div>

    <div v-if="activeModal === 'calibrate'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-sm" role="dialog" aria-modal="true" aria-label="校准本月流量配额">
        <div class="modal-head">
          <h2>{{ tr("校准本月流量配额", "Calibrate Traffic Quota") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <div class="field">
          <label for="calibrate-target">{{ tr("校准对象", "Target") }}</label>
          <select id="calibrate-target" v-model="calibrateTarget" class="text-input" @change="applyCalibrateTarget">
            <option value="local">{{ tr("本机主控", "Local Hub") }}</option>
            <option v-for="server in fleetServers" :key="server.id" :value="String(server.id)">{{ server.name }}</option>
          </select>
        </div>
        <p v-if="trafficError" class="alert error">{{ trafficError }}</p>
        <form class="calibrate-form" @submit.prevent="submitCalibration">
          <div class="form-grid">
            <div class="field"><label for="calibrate-quota">{{ tr("月总配额", "Monthly Quota") }} (GB)</label><input id="calibrate-quota" v-model.number="trafficForm.quotaGB" type="number" min="0" step="0.1" required></div>
            <div class="field"><label for="calibrate-reset-day">{{ tr("每月重置日", "Reset Day") }} (1-28)</label><input id="calibrate-reset-day" v-model.number="trafficForm.resetDay" type="number" min="1" max="28" required></div>
            <div class="field"><label for="calibrate-billing">{{ tr("计费方向", "Billing Mode") }}</label>
              <select id="calibrate-billing" v-model="trafficForm.billingMode" class="text-input">
                <option value="bidirectional">{{ tr("双向合计", "Bidirectional") }}</option>
                <option value="upload_only">{{ tr("仅出站上传", "Upload Only") }}</option>
                <option value="max">{{ tr("取较大值", "Max of In / Out") }}</option>
              </select>
            </div>
            <div class="field"><label for="calibrate-used">{{ tr("当前已用同步", "Current Used") }} (GB)</label><input id="calibrate-used" v-model.trim="trafficForm.calibratedUsedGB" type="number" min="0" step="0.01" :placeholder="tr('留空保持累计', 'Leave empty to keep')"></div>
          </div>
          <div class="modal-footer-actions">
            <button class="btn-primary" type="submit" :disabled="trafficSaving">{{ trafficSaving ? tr("保存中…", "Saving…") : tr("保存校准", "Save Calibration") }}</button>
            <button class="btn-ghost" type="button" @click="closeModal">{{ tr("取消", "Cancel") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="activeModal === 'residential'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-sm residential-modal" role="dialog" aria-modal="true" aria-label="绑定住宅出口">
        <div class="modal-head">
          <h2>{{ tr("绑定住宅出口", "Bind Residential Exit") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <form class="proxy-form" @submit.prevent="createResidentialNode">
          <div class="field">
            <label>{{ tr("绑定当前节点", "Bind Node") }}</label>
            <DropdownField v-model="residentialForm.nodeId" :options="residentialNodeOptions" :theme="theme" :language="language" menu-id="residential-node-menu" :placeholder="tr('请选择节点', 'Select a node')" required :trigger-label="tr('节点', 'node')" />
          </div>
          <div class="form-grid proxy-form-grid">
            <label>{{ tr("代理类型", "Proxy Type") }}
              <DropdownField :model-value="residentialForm.type" :options="proxyTypeOptions" :theme="theme" :language="language" menu-id="manual-proxy-type-menu" :trigger-label="tr('代理类型', 'proxy type')" @update:model-value="changeManualProxyType" />
            </label>
            <label>{{ tr("代理端口", "Proxy Port") }}<input v-model.number="residentialForm.port" type="number" min="1" max="65535" required></label>
            <label class="field-wide">{{ tr("代理 IP / 域名", "Proxy IP / Domain") }}<input v-model.trim="residentialForm.server" placeholder="198.51.100.10" required @blur="normalizeManualProxyEndpoint"></label>
            <label>{{ tr("用户名", "Username") }}<input v-model="residentialForm.username" autocomplete="off" :placeholder="tr('可选', 'Optional')"></label>
            <label>{{ tr("密码", "Password") }}<input v-model="residentialForm.password" type="password" autocomplete="new-password" :placeholder="tr('可选', 'Optional')"></label>
          </div>
          <p v-if="residentialError" class="residential-form-error" role="alert">{{ residentialError }}</p>
          <div class="modal-footer-actions">
            <button class="btn-ghost" type="button" @click="closeModal">{{ tr("取消", "Cancel") }}</button>
            <button class="btn-primary" type="submit" :disabled="residentialCreating || !residentialEligibleNodes.length">{{ residentialCreating ? tr("创建中…", "Creating…") : tr("创建静态代理节点", "Create Static Proxy Node") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="activeModal === 'rulesBulk'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-md" role="dialog" aria-modal="true" aria-label="批量编辑分流规则">
        <div class="modal-head">
          <h2>{{ tr("批量编辑分流规则", "Bulk Edit Routing Rules") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
        <p v-if="rulesError" class="alert error">{{ rulesError }}</p>
        <form @submit.prevent="saveSubscriptionRules">
          <div class="form-grid">
            <label class="field">{{ tr("强制直连（每行一个）", "Direct (one per line)") }}<textarea v-model="rulesForm.directText" rows="7" placeholder="example.cn"></textarea></label>
            <label class="field">{{ tr("强制代理（每行一个）", "Proxy (one per line)") }}<textarea v-model="rulesForm.proxyText" rows="7" placeholder="claude.ai"></textarea></label>
          </div>
          <div class="modal-footer-actions">
            <button class="btn-primary" type="submit" :disabled="rulesSaving">{{ rulesSaving ? tr("保存中…", "Saving…") : tr("保存规则", "Save Rules") }}</button>
            <button class="btn-ghost" type="button" @click="closeModal">{{ tr("取消", "Cancel") }}</button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="activeModal === 'settings'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-lg settings-modal" role="dialog" aria-modal="true" aria-label="系统设置">
        <div class="modal-head">
          <h2>{{ tr("系统设置", "System Settings") }}</h2>
          <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
        </div>
      <div class="settings-layout">
        <nav class="settings-nav" role="tablist" :aria-label="tr('系统设置分类', 'Settings categories')">
          <button type="button" role="tab" data-category="basic" :aria-selected="settingsCategory === 'basic'" :class="{ active: settingsCategory === 'basic' }" @click="settingsCategory = 'basic'">{{ tr("基础信息", "General") }}</button>
          <button type="button" role="tab" data-category="traffic" :aria-selected="settingsCategory === 'traffic'" :class="{ active: settingsCategory === 'traffic' }" @click="settingsCategory = 'traffic'">{{ tr("流量与出站", "Traffic & Outbound") }}</button>
          <button type="button" role="tab" data-category="security" :aria-selected="settingsCategory === 'security'" :class="{ active: settingsCategory === 'security' }" @click="settingsCategory = 'security'">{{ tr("协议与安全", "Protocols & Security") }}</button>
          <button type="button" role="tab" data-category="alerts" :aria-selected="settingsCategory === 'alerts'" :class="{ active: settingsCategory === 'alerts' }" @click="settingsCategory = 'alerts'">{{ tr("告警通知", "Alerts") }}</button>
          <button type="button" role="tab" data-category="ops" :aria-selected="settingsCategory === 'ops'" :class="{ active: settingsCategory === 'ops' }" @click="settingsCategory = 'ops'">{{ tr("运维与更新", "Operations & Updates") }}</button>
        </nav>
        <div class="settings-content">
          <section v-if="settingsCategory === 'basic'" class="settings-pane" data-pane="basic">
            <h3>{{ tr("基础信息", "General") }}</h3>
            <div class="settings-subsection account-country-subsection">
              <h4 class="account-id-heading">{{ tr("账号 ID", "Account ID") }}：<strong>{{ session?.username }}</strong></h4>
              <div class="settings-basic-top">
                <div class="country-setting">
                  <label><span>{{ tr("国家", "Country") }}</span><DropdownField v-model="countryCodeDraft" :options="countryOptions" :theme="theme" :language="language" menu-id="country-setting-menu" :trigger-label="tr('国家', 'country')" leading-flag searchable required @change="updateCountry" /></label>
                </div>
                <div class="settings-language">
                  <span>{{ tr("界面语言", "Language") }}</span>
                  <DropdownField :model-value="language" :options="languageOptions" :theme="theme" :language="language" menu-id="global-language-menu" :trigger-label="tr('语言', 'language')" @change="updateLanguage" />
                </div>
              </div>
              <p>{{ tr("国家根据公网 IP 自动识别，也可手动覆盖。", "Country is detected from public IP and can be overridden.") }}</p>
            </div>
            <form class="settings-subsection" @submit.prevent="updateServerName">
              <h4>{{ tr("服务器名称", "Server Name") }}</h4>
              <p>{{ tr("用于标题及后续新建节点的默认名称。", "Used for the title and default names of future nodes.") }}</p>
              <div class="settings-inline-row">
                <input v-model.trim="serverNameDraft" :aria-label="tr('服务器名称', 'Server Name')" maxlength="64" required>
                <button class="primary compact" type="submit">{{ tr("保存名称", "Save Name") }}</button>
              </div>
            </form>
            <form class="settings-subsection" @submit.prevent="updatePublicHost">
              <h4>{{ tr("公网地址", "Public Address") }}</h4>
              <p>{{ tr("写入节点 URI 和订阅，不含协议、端口或路径。", "Used in node URIs and subscriptions; no scheme, port, or path.") }}</p>
              <div class="settings-inline-row">
                <input v-model="publicHost" :aria-label="tr('域名或 IP', 'Domain or IP')" required>
                <button class="primary compact" type="submit">{{ tr("保存并更新", "Save & Update") }}</button>
              </div>
            </form>
            <form class="settings-subsection" @submit.prevent="updateNodeStartPort">
              <h4>{{ tr("节点起始端口", "Starting Node Port") }}</h4>
              <p>{{ tr("当前起始", "Current") }} {{ nodeStartPort }} · {{ tr("下一可用", "Next") }} {{ nextNodePort }}（{{ tr("修改后普通节点按顺序重配", "regular nodes remap in order") }}）</p>
              <div class="settings-inline-row">
                <input v-model.number="nodeStartPortDraft" :aria-label="tr('起始端口', 'Starting Port')" type="number" min="1" max="65535" required>
                <button class="primary compact" type="submit">{{ tr("保存并重配", "Save & Remap") }}</button>
              </div>
            </form>
          </section>

          <section v-else-if="settingsCategory === 'traffic'" class="settings-pane" data-pane="traffic">
            <h3>{{ tr("流量与出站", "Traffic & Outbound") }}</h3>
            <form class="settings-subsection" @submit.prevent="saveTrafficSettings">
              <h4>{{ tr("月流量统计与校准", "Monthly Traffic & Calibration") }}</h4>
              <p>{{ tr("按主公网网卡持久化累计月度流量，重启不丢数据；可填入服务商后台数值同步校准。", "Persists monthly traffic on the primary public interface across reboots, with optional provider calibration.") }}</p>
              <p v-if="trafficError" class="alert error">{{ trafficError }}</p>
              <div class="form-grid">
                <label>{{ tr("重置日 (1-28)", "Reset Day (1-28)") }}<input v-model.number="trafficForm.resetDay" type="number" min="1" max="28" required></label>
                <label>{{ tr("月配额 (GB)", "Monthly Quota (GB)") }}<input v-model.number="trafficForm.quotaGB" type="number" min="0" step="0.1" required></label>
              </div>
              <label>{{ tr("计费方式", "Billing Mode") }}
                <DropdownField v-model="trafficForm.billingMode" :options="trafficBillingModeOptions" :theme="theme" :language="language" menu-id="settings-traffic-billing-menu" :trigger-label="tr('计费方式', 'billing mode')" />
              </label>
              <label>{{ tr("校准当前已用 (GB，可选)", "Calibrate Used (GB, optional)") }}<input v-model.trim="trafficForm.calibratedUsedGB" type="number" min="0" step="0.01" :placeholder="tr('留空则不改动当前累计值', 'Leave empty to keep current value')"></label>
              <button class="primary compact" type="submit" :disabled="trafficSaving">{{ trafficSaving ? tr("保存中…", "Saving…") : tr("保存流量设置", "Save Traffic Settings") }}</button>
            </form>
            <form class="settings-subsection" @submit.prevent="updateOutboundStrategy">
              <h4>{{ tr("原生出站 IP 策略", "Native Outbound IP Strategy") }}</h4>
              <p>{{ tr("控制 VPS 原生出站的域名解析策略。推荐使用「优先 IPv4」避免双栈 IPv6 漂移导致平台风控，修改后将自动校验并热重载 sing-box。", "Controls domain resolution for the native VPS outbound. Prefer IPv4 avoids dual-stack IPv6 drift and reloads sing-box atomically.") }}</p>
              <label>{{ tr("解析策略", "Resolution Strategy") }}
                <DropdownField v-model="outboundStrategyDraft" :options="outboundStrategyOptions" :theme="theme" :language="language" menu-id="outbound-strategy-menu" :trigger-label="tr('出站策略', 'outbound strategy')" />
              </label>
              <button class="primary compact" type="submit">{{ tr("应用出站策略", "Apply Outbound Strategy") }}</button>
            </form>
          </section>

          <section v-else-if="settingsCategory === 'security'" class="settings-pane" data-pane="security">
            <h3>{{ tr("协议与安全", "Protocols & Security") }}</h3>
            <div class="settings-subsection protocol-prerequisites">
              <h4>{{ tr("协议前置配置", "Protocol Prerequisites") }}</h4>
              <p v-if="systemInfo.mockMode" class="inline-notice">{{ tr("当前为测试模式，所有协议均已解锁：填写假域名后执行模拟检测，不会修改 DNS、申请真实证书或启动 cloudflared。", "Test mode unlocks all protocols. Demo-domain checks are simulated and do not change DNS, issue certificates, or start cloudflared.") }}</p>
              <p v-else>{{ tr("HTTPS 入口可在此检测；Argo 由 VPS 中的 j-ui 管理菜单逐步部署，此处只展示真实状态。", "HTTPS ingress can be verified here. Deploy Argo step by step from the j-ui management menu on the VPS; this page only shows its actual status.") }}</p>
              <p v-if="!systemInfo.mockMode" class="inline-notice">{{ protocolPrerequisites.certificateReady
                ? tr(`节点 SSL 证书可用：${protocolPrerequisites.certificateServerName}`, `Node SSL certificate ready: ${protocolPrerequisites.certificateServerName}`)
                : tr("节点 SSL 证书不可用，请运行 j-ui ssl 重新申请。", "Node SSL certificate unavailable; run j-ui ssl to issue it again.") }}</p>
              <form class="prerequisite-card" @submit.prevent="verifyProtocolPrerequisite('https')">
                <div class="prerequisite-head">
                  <div><strong>{{ tr("HTTPS 入口", "HTTPS Ingress") }}</strong><small>{{ tr("用于 VLESS-WS 的域名入口；橙云域名会自动使用 Cloudflare 支持的 HTTPS 端口。", "Domain ingress for VLESS-WS. Proxied domains automatically use a Cloudflare-supported HTTPS port.") }}</small></div>
                  <span class="status-pill" :class="{ muted: !protocolPrerequisites.httpsIngressEnabled || protocolPrerequisitesDraft.httpsIngressDomain !== protocolPrerequisites.httpsIngressDomain }">
                    {{ protocolPrerequisites.httpsIngressEnabled
                      ? protocolPrerequisitesDraft.httpsIngressDomain === protocolPrerequisites.httpsIngressDomain ? tr("已验证", "Verified") : tr("待重新检测", "Recheck Required")
                      : tr("未配置", "Not Configured") }}
                  </span>
                </div>
                <label>{{ tr("HTTPS 公网域名", "HTTPS Public Domain") }}
                  <input v-model.trim="protocolPrerequisitesDraft.httpsIngressDomain" placeholder="ws.example.com" required>
                  <small>{{ systemInfo.mockMode ? tr("测试模式可使用假域名。", "A demo domain may be used in test mode.") : tr("请将域名解析到当前 VPS；检测时会自动申请匹配证书，需确保 TCP 80 可访问。", "Point the domain to this VPS. Verification will issue a matching certificate and requires public TCP 80 access.") }}</small>
                </label>
                <div class="prerequisite-actions">
                  <button class="primary compact" type="submit">{{ systemInfo.mockMode ? tr("模拟检测并保存", "Simulate, Verify & Save") : tr("检测并保存", "Verify & Save") }}</button>
                  <button v-if="protocolPrerequisites.httpsIngressEnabled" class="header-button" type="button" @click="clearProtocolPrerequisite('https')">{{ tr("清除配置", "Clear") }}</button>
                </div>
              </form>
              <form v-if="systemInfo.mockMode" class="prerequisite-card" @submit.prevent="verifyProtocolPrerequisite('cloudflare')">
                <div class="prerequisite-head">
                  <div><strong>Cloudflare Tunnel</strong><small>{{ tr("用于 Argo 的固定域名 WebSocket 公网入口。", "Provides a fixed-domain WebSocket ingress for Argo.") }}</small></div>
                  <span class="status-pill" :class="{ muted: !protocolPrerequisites.cloudflareTunnelEnabled || protocolPrerequisitesDraft.cloudflareTunnelDomain !== protocolPrerequisites.cloudflareTunnelDomain }">
                    {{ protocolPrerequisites.cloudflareTunnelEnabled
                      ? protocolPrerequisitesDraft.cloudflareTunnelDomain === protocolPrerequisites.cloudflareTunnelDomain ? tr("已验证", "Verified") : tr("待重新检测", "Recheck Required")
                      : tr("未配置", "Not Configured") }}
                  </span>
                </div>
                <label>{{ tr("Tunnel 公网域名", "Tunnel Public Domain") }}
                  <input v-model.trim="protocolPrerequisitesDraft.cloudflareTunnelDomain" placeholder="argo.example.com" required>
                  <small>{{ tr("测试模式仅模拟验证；正式环境请在 VPS 运行 j-ui argo 自动配置。", "Verification is simulated in test mode. Run j-ui argo on the VPS for automatic production setup.") }}</small>
                </label>
                <label>{{ tr("本机入口端口", "Local Origin Port") }}
                  <input v-model.number="protocolPrerequisitesDraft.cloudflareTunnelOriginPort" type="number" min="1" max="65535" required>
                  <small>{{ tr("正式环境中，J-UI 会自动把固定 Tunnel 回源到该端口，例如 http://127.0.0.1:2080。", "In production, J-UI automatically points the fixed Tunnel to this origin, for example http://127.0.0.1:2080.") }}</small>
                </label>
                <p v-if="protocolPrerequisites.cloudflareTunnelEnabled && protocolPrerequisites.cloudflareTunnelOriginPort" class="detected-origin">
                  {{ tr("已检测本机入口", "Detected local ingress") }}：127.0.0.1:{{ protocolPrerequisites.cloudflareTunnelOriginPort }}，{{ tr("新建 Argo 将自动使用该端口。", "New Argo nodes will use this port automatically.") }}
                </p>
                <div class="prerequisite-actions">
                  <button class="primary compact" type="submit">{{ systemInfo.mockMode ? tr("模拟检测并保存", "Simulate, Verify & Save") : tr("检测并保存", "Verify & Save") }}</button>
                  <button v-if="protocolPrerequisites.cloudflareTunnelEnabled" class="header-button" type="button" @click="clearProtocolPrerequisite('cloudflare')">{{ tr("清除配置", "Clear") }}</button>
                  <a class="primary compact argo-guide-link" :href="argoGuideUrl" target="_blank" rel="noopener noreferrer">📖 {{ tr("跳转 GitHub 查看教程", "Open GitHub Tutorial") }}</a>
                </div>
              </form>
              <div v-else class="prerequisite-card">
                <div class="prerequisite-head">
                  <div><strong>Cloudflare Tunnel</strong><small>{{ tr("用于 Argo 的固定域名 WebSocket 公网入口。", "Provides a fixed-domain WebSocket ingress for Argo.") }}</small></div>
                  <span class="status-pill" :class="{ muted: !protocolPrerequisites.cloudflareTunnelEnabled }">
                    {{ protocolPrerequisites.cloudflareTunnelEnabled ? tr("已验证", "Verified") : tr("未部署", "Not Deployed") }}
                  </span>
                </div>
                <div v-if="protocolPrerequisites.cloudflareTunnelEnabled" class="detail-list compact-details argo-status-details">
                  <p><span>{{ tr("公网域名", "Public Domain") }}</span>{{ protocolPrerequisites.cloudflareTunnelDomain }}</p>
                  <p><span>{{ tr("本机入口", "Local Origin") }}</span>127.0.0.1:{{ protocolPrerequisites.cloudflareTunnelOriginPort }}</p>
                  <p><span>{{ tr("上次验证", "Last Verified") }}</span>{{ displayDateTime(protocolPrerequisites.cloudflareTunnelVerifiedAt || "") }}</p>
                </div>
                <p v-else class="inline-notice">{{ tr("请登录 VPS 运行 j-ui argo，输入受限 Cloudflare API Token 和固定子域名；J-UI 会自动创建 Tunnel、DNS 与回源规则。", "Run j-ui argo on the VPS and provide a scoped Cloudflare API token plus a fixed subdomain. J-UI creates the Tunnel, DNS, and origin route automatically.") }}</p>
                <div class="prerequisite-actions">
                  <button v-if="protocolPrerequisites.cloudflareTunnelEnabled" class="primary compact" type="button" @click="verifyProtocolPrerequisite('cloudflare')">{{ tr("重新进行端到端检测", "Run End-to-End Check Again") }}</button>
                  <a class="primary compact argo-guide-link" :href="argoGuideUrl" target="_blank" rel="noopener noreferrer">📖 {{ tr("跳转 GitHub 查看教程", "Open GitHub Tutorial") }}</a>
                </div>
              </div>
            </div>
            <form class="settings-subsection security-password" @submit.prevent="changePassword">
              <h4>{{ tr("修改密码", "Change Password") }}</h4>
              <div class="security-password-fields">
                <label>{{ tr("当前密码", "Current Password") }}<input v-model="passwordForm.currentPassword" type="password" required></label>
                <label>{{ tr("新密码", "New Password") }}<input v-model="passwordForm.newPassword" type="password" required></label>
              </div>
              <button class="primary compact" type="submit">{{ tr("更新并退出所有会话", "Update and Sign Out All Sessions") }}</button>
            </form>
          </section>

          <section v-else-if="settingsCategory === 'alerts'" class="settings-pane" data-pane="alerts">
            <div class="alerts-head">
              <h3>{{ tr("告警通知", "Alert Notifications") }}</h3>
              <span class="status-pill" :class="{ muted: !alertForm.enabled }">{{ alertForm.enabled ? tr("已启用", "Enabled") : tr("未启用", "Disabled") }}</span>
            </div>
            <p v-if="alertSettings?.lastSentAt || alertSettings?.lastError" class="inline-notice alerts-meta">
              <span v-if="alertSettings.lastSentAt">{{ tr("最近发送：", "Last sent: ") }}{{ displayDateTime(new Date(alertSettings.lastSentAt * 1000).toISOString()) }}</span>
              <span v-if="alertSettings.lastError" class="alerts-last-err">{{ tr("最近错误：", "Last error: ") }}{{ alertSettings.lastError }}</span>
            </p>
            <p v-if="alertError" class="alert error" role="alert">{{ alertError }}</p>
            <form class="alerts-form" @submit.prevent="saveAlertSettings">
              <div class="settings-subsection">
                <div class="alerts-master-row">
                  <label class="alerts-check"><input v-model="alertForm.enabled" type="checkbox"><span><strong>{{ tr("启用告警推送", "Enable alert notifications") }}</strong></span></label>
                  <label class="alerts-cooldown"><span>{{ tr("冷却时间 (分钟)", "Cooldown (min)") }}</span><input v-model.number="alertForm.cooldownMinutes" type="number" min="1" max="1440" required></label>
                </div>
                <p>{{ tr("故障持续期间按冷却时间去重，恢复时立即推送；HTTPS 证书警告默认 24 小时去重一次。", "Repeats are deduplicated by cooldown; recoveries send immediately. Certificate warnings deduplicate for 24h.") }}</p>
              </div>
              <div class="settings-subsection">
                <div class="alerts-channel-head">
                  <label class="alerts-check"><input v-model="alertForm.telegramEnabled" type="checkbox"><span><strong>Telegram Bot</strong></span></label>
                  <span v-if="alertSettings?.hasBotToken && !alertForm.clearBotToken" class="status-pill">{{ tr("Token 已保存", "Token saved") }}</span>
                </div>
                <div class="form-grid">
                  <label>{{ tr("Bot Token", "Bot Token") }}
                    <div class="settings-inline-row">
                      <input v-model="alertForm.telegramBotToken" type="password" autocomplete="new-password" :placeholder="alertSettings?.hasBotToken && !alertForm.clearBotToken ? tr('留空保持已有 Token', 'Leave empty to keep saved token') : '123456:ABC...'">
                      <button v-if="alertSettings?.hasBotToken && !alertForm.clearBotToken" class="btn-text" type="button" @click="alertForm.clearBotToken = true">{{ tr("清除", "Clear") }}</button>
                    </div>
                  </label>
                  <label>{{ tr("Chat ID", "Chat ID") }}
                    <input v-model.trim="alertForm.telegramChatId" autocomplete="off" placeholder="-1001234567890">
                  </label>
                </div>
              </div>
              <div class="settings-subsection">
                <div class="alerts-channel-head">
                  <label class="alerts-check"><input v-model="alertForm.webhookEnabled" type="checkbox"><span><strong>Webhook</strong></span></label>
                  <span v-if="alertSettings?.hasWebhookSecret && !alertForm.clearWebhookSecret" class="status-pill">{{ tr("签名密钥已保存", "Secret saved") }}</span>
                </div>
                <div class="form-grid">
                  <label>{{ tr("Webhook URL", "Webhook URL") }}
                    <input v-model.trim="alertForm.webhookUrl" type="url" autocomplete="off" placeholder="https://example.com/hooks/j-ui">
                  </label>
                  <label>{{ tr("签名密钥（可选）", "Signing Secret (optional)") }}
                    <div class="settings-inline-row">
                      <input v-model="alertForm.webhookSecret" type="password" autocomplete="new-password" :placeholder="alertSettings?.hasWebhookSecret && !alertForm.clearWebhookSecret ? tr('留空保持已有密钥', 'Leave empty to keep saved secret') : tr('用于 X-JUI-Signature-256 验签', 'Used for X-JUI-Signature-256')">
                      <button v-if="alertSettings?.hasWebhookSecret && !alertForm.clearWebhookSecret" class="btn-text" type="button" @click="alertForm.clearWebhookSecret = true">{{ tr("清除", "Clear") }}</button>
                    </div>
                  </label>
                </div>
              </div>
              <div class="settings-subsection">
                <h4>{{ tr("告警事件", "Alert Events") }}</h4>
                <div class="alert-events-grid">
                  <label class="alerts-check"><input v-model="alertForm.events.monitorDown" type="checkbox"><span>{{ tr("业务心跳故障 / 恢复", "Monitor down / recovery") }}</span></label>
                  <label class="alerts-check"><input v-model="alertForm.events.certExpiring" type="checkbox"><span>{{ tr("HTTPS 证书 ≤ 7 天", "HTTPS cert ≤ 7 days") }}</span></label>
                  <label class="alerts-check"><input v-model="alertForm.events.serverOffline" type="checkbox"><span>{{ tr("远程服务器离线 / 恢复", "Server offline / recovery") }}</span></label>
                  <label class="alerts-check"><input v-model="alertForm.events.trafficQuota" type="checkbox"><span>{{ tr("月流量达 80% / 95%", "Traffic quota 80% / 95%") }}</span></label>
                  <label class="alerts-check"><input v-model="alertForm.events.outboundFailure" type="checkbox"><span>{{ tr("住宅出口探活失败 / 恢复", "Residential exit failure") }}</span></label>
                </div>
              </div>
              <div class="modal-footer-actions">
                <button class="btn-soft modal-secondary-left" type="button" data-op="test-alerts" :disabled="alertTesting || alertSaving" @click="testAlertSettings">{{ alertTesting ? tr("发送中…", "Sending…") : tr("发送测试通知", "Send Test Alert") }}</button>
                <button class="btn-primary" type="submit" data-op="save-alerts" :disabled="alertSaving">{{ alertSaving ? tr("保存中…", "Saving…") : tr("保存告警配置", "Save Alert Settings") }}</button>
              </div>
            </form>
          </section>

          <section v-else class="settings-pane" data-pane="ops">
            <h3>{{ tr("运维与更新", "Operations & Updates") }}</h3>
            <div class="settings-subsection">
              <h4>{{ tr("维护与备份", "Maintenance & Backup") }}</h4>
              <p>{{ tr("下载包含数据库与实例密钥的完整备份，或查看日志、更新、重启面板服务。", "Download a full backup including the database and instance key, or view logs, update, or restart the panel service.") }}</p>
              <div class="system-actions">
                <button class="ghost" type="button" @click="createBackup">{{ tr("下载备份", "Download Backup") }}</button>
                <button class="ghost" type="button" @click="loadLogs">{{ tr("读取日志", "View Logs") }}</button>
                <button class="ghost" type="button" @click="startUpdate">{{ tr("更新", "Update") }}</button>
                <button class="danger-link" type="button" @click="restartService">{{ tr("重启面板", "Restart Panel") }}</button>
              </div>
            </div>
          </section>
        </div>
      </div>
      </section>
    </div>

    <div v-if="activeModal === 'logs'" class="modal-backdrop" @click.self="closeModal">
      <section class="modal modal-lg logs-modal" role="dialog" aria-modal="true" aria-label="系统日志">
        <div class="modal-head">
          <h2>{{ tr("系统与核心日志", "System Logs") }}</h2>
          <div class="modal-head-actions">
            <button class="btn-soft" type="button" @click="loadLogs"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg>{{ tr("刷新日志", "Refresh Logs") }}</button>
            <button class="btn-icon" type="button" :title="tr('关闭', 'Close')" :aria-label="tr('关闭', 'Close')" @click="closeModal"><svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button>
          </div>
        </div>
        <pre class="logs-output">{{ logs || tr("暂无日志", "No logs available") }}</pre>
      </section>
    </div>

  <NodeFormModal
    v-if="showNodeForm"
    :node="nodes.find(node => node.id === editingNodeId) ?? null"
    :error="error"
    :submitting="nodeSubmitting"
    :host-name="String(serverName || 'J-UI')"
    :public-host="publicHost"
    :next-port="nextNodePort"
    :used-ports="nodes.map(node => node.port)"
    :mock-mode="Boolean(systemInfo.mockMode)"
    :https-ingress-enabled="protocolPrerequisites.httpsIngressEnabled"
    :https-ingress-domain="protocolPrerequisites.httpsIngressDomain"
    :cloudflare-tunnel-enabled="protocolPrerequisites.cloudflareTunnelEnabled"
    :cloudflare-tunnel-domain="protocolPrerequisites.cloudflareTunnelDomain"
    :cloudflare-tunnel-origin-port="protocolPrerequisites.cloudflareTunnelOriginPort || 0"
    :certificate-mode-default="protocolPrerequisites.certificateMode"
    :certificate-path-default="protocolPrerequisites.certificatePath || ''"
    :certificate-key-path-default="protocolPrerequisites.certificateKeyPath || ''"
    :certificate-ready="protocolPrerequisites.certificateReady"
    :certificate-server-name="protocolPrerequisites.certificateServerName || ''"
    :theme="theme"
    :language="language"
    @close="closeNodeForm"
    @submit="submitNode"
  />

  <CommonNodesModal
    v-if="showCommonNodes"
    :server-name="String(serverName || 'J-UI')"
    :public-host="publicHost"
    :certificate-server-name="protocolPrerequisites.certificateServerName || ''"
    :certificate-mode="protocolPrerequisites.certificateMode"
    :certificate-path="protocolPrerequisites.certificatePath || ''"
    :certificate-key-path="protocolPrerequisites.certificateKeyPath || ''"
    :existing-protocols="regularNodes.map(node => node.protocol)"
    :next-port="nextNodePort"
    :error="commonNodesError"
    :submitting="commonNodesSubmitting"
    :theme="theme"
    :language="language"
    @close="showCommonNodes = false"
    @submit="submitCommonNodes"
  />
  </div>
</template>

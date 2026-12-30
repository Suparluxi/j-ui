<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import QrcodeVue from "qrcode.vue";
import { download, request, setCSRF, type ApiError } from "./api";
import CommonNodesModal from "./components/CommonNodesModal.vue";
import DropdownField from "./components/DropdownField.vue";
import NodeFormModal from "./components/NodeFormModal.vue";
import LandingPanel from "./components/LandingPanel.vue";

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
type SubscriptionFormat = "base64" | "v2rayn" | "shadowrocket" | "clash" | "singbox";
type ClashSubscriptionProfile = "split" | "global";
type OutboundStrategy = "prefer_ipv4" | "ipv4_only" | "as_is";
type TrafficBillingMode = "bidirectional" | "upload_only" | "max";
type Language = "zh-CN" | "en";

interface SubscriptionInfo {
  token: string;
  base64Path: string;
  v2rayNPath: string;
  shadowrocketPath: string;
  clashPath: string;
  clashGlobalPath?: string;
  singBoxPath: string;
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
}

const BYTES_PER_GIB = 1024 * 1024 * 1024;

const loading = ref(true);
const argoGuideUrl = "https://github.com/Suparluxi/j-ui/blob/main/docs/argo-quickstart.zh-CN.md";
const language = ref<Language>("zh-CN");
const session = ref<Session | null>(null);
const error = ref("");
const notice = ref("");
const residentialError = ref("");
const showSystemSettings = ref(false);
const showTrafficModal = ref(false);
const showLogs = ref(false);
const showSubscriptionLinks = ref(false);
const showSubscriptionQR = ref(false);
const showSubscriptionRules = ref(false);
const showClashPreview = ref(false);
const qrSubscriptionFormat = ref<SubscriptionFormat>("base64");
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
const systemInfo = ref<Record<string, string | boolean>>({});
const subscription = ref<SubscriptionInfo | null>(null);
const copiedSubscriptionFormat = ref<SubscriptionFormat | null>(null);
const showNodeForm = ref(false);
const showCommonNodes = ref(false);
const showLanding = ref(false);
const commonNodesSubmitting = ref(false);
const commonNodesError = ref("");
const editingNodeId = ref<number | null>(null);
const nodeSubmitting = ref(false);
const logs = ref("");
const passwordForm = reactive({ currentPassword: "", newPassword: "" });
const eventsConnected = ref(false);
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
const isoCountryCodes = `AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW`.split(" ");

function flagEmoji(code: string) {
  return String.fromCodePoint(...Array.from(code, letter => 127397 + letter.charCodeAt(0)));
}

function displayDateTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(language.value);
}

const countryOptions = computed(() => {
  const names = new Intl.DisplayNames([language.value], { type: "region" });
  const namesChinese = new Intl.DisplayNames(["zh-CN"], { type: "region" });
  const namesEnglish = new Intl.DisplayNames(["en"], { type: "region" });
  return isoCountryCodes.map(code => {
    const fullName = names.of(code) || (language.value === "zh-CN" ? countryNamesZh[code] : code) || code;
    return {
      value: code,
      label: `${code} · ${fullName}`,
      iconText: flagEmoji(code),
      iconAlt: flagEmoji(code),
      searchText: `${namesChinese.of(code) || ""} ${namesEnglish.of(code) || ""}`
    };
  });
});

const subscriptionProfiles = computed<Array<{
  format: SubscriptionFormat; icon: string; label: string; description: string
}>>(() => [
  { format: "base64", icon: "🔗", label: tr("普通订阅", "Standard"), description: tr("包含所有可导出的节点订阅链接", "Contains all exportable node links") },
  { format: "v2rayn", icon: "🪟", label: "v2rayN", description: tr("适用于 Windows 版 v2rayN", "For v2rayN on Windows") },
  { format: "shadowrocket", icon: "🚀", label: "Shadowrocket", description: tr("适用于 iPhone、iPad 和 macOS", "For iPhone, iPad, and macOS") },
  {
    format: "clash",
    icon: "🧷",
    label: "Clash",
    description: clashSubscriptionProfile.value === "global"
      ? tr("Mihomo / Clash 极简全局配置", "Mihomo / Clash minimal global YAML")
      : tr("Mihomo / FlClash 防 DNS 泄露分流配置", "Mihomo / FlClash anti-DNS-leak split YAML")
  },
  { format: "singbox", icon: "📦", label: "sing-box", description: tr("sing-box JSON 配置", "sing-box JSON configuration") }
]);

const countryCode = computed(() => String(systemInfo.value.countryCode || "").toUpperCase());
const countryFlag = computed(() => {
  const code = countryCode.value;
  if (!/^[A-Z]{2}$/.test(code)) return "🌐";
  return flagEmoji(code);
});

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

function scrollToTop() {
  const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  window.scrollTo({ top: 0, behavior: reducedMotion ? "auto" : "smooth" });
}

onMounted(() => {
  void bootstrap();
});
onBeforeUnmount(() => {
  eventSource?.close();
  if (eventWatchdog !== null) window.clearInterval(eventWatchdog);
  if (noticeTimer !== null) window.clearTimeout(noticeTimer);
  if (subscriptionCopyTimer !== null) window.clearTimeout(subscriptionCopyTimer);
  if (previewCopyTimer !== null) window.clearTimeout(previewCopyTimer);
});

async function bootstrap() {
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
  const results = await Promise.allSettled([
    loadNodes(), loadOutbounds(), loadStatus(), loadSubscription(), loadSystemInfo(),
    loadServerName(), loadPublicHost(), loadNodePortSettings(), loadProtocolPrerequisites(),
    loadTrafficSettings().catch(() => undefined),
    loadOutboundStrategy().catch(() => undefined),
    loadSubscriptionRules().catch(() => undefined)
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

async function loadStatus() {
  status.value = normalizeStatus(await request<Status>("/api/v1/system/status"));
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
  await loadTrafficSettings().catch(() => undefined);
  showTrafficModal.value = true;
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
    showTrafficModal.value = false;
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

async function openSubscriptionRules() {
  rulesError.value = "";
  await loadSubscriptionRules().catch(() => undefined);
  showSubscriptionRules.value = true;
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
    showSubscriptionRules.value = false;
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

async function openClashPreview() {
  clashPreviewCopied.value = false;
  showClashPreview.value = true;
  await loadClashPreview(clashSubscriptionProfile.value);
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
    status.value = normalizeStatus(JSON.parse((event as MessageEvent).data) as Status);
    lastEventAt = Date.now();
    eventsConnected.value = true;
    eventsHealthKnown.value = true;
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

function openSystemSettings() {
  Object.assign(protocolPrerequisitesDraft, protocolPrerequisites);
  outboundStrategyDraft.value = outboundStrategy.value;
  trafficError.value = "";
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
  showSystemSettings.value = true;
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
    showLogs.value = true;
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

function openSubscriptionLinks() {
  showSubscriptionLinks.value = true;
}

function openSubscriptionQR() {
  qrSubscriptionFormat.value = "base64";
  showSubscriptionQR.value = true;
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
    vless_reality: "XTLS+Reality",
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
    <section class="auth-copy" :class="{ 'auth-copy-english': language === 'en' }">
      <div class="brand"><span>J</span> J-UI</div>
      <h1>{{ tr("轻松订阅", "Easy subscription") }}<br><em>{{ tr("简单掌控", "Easy management") }}</em></h1>
    </section>
    <form class="auth-card" @submit.prevent="submitLogin">
      <h2>{{ tr("欢迎回来", "Welcome back") }}</h2>
      <label>{{ tr("用户名", "Username") }}<input v-model="login.username" autocomplete="username" required></label>
      <label>{{ tr("密码", "Password") }}<input v-model="login.password" type="password" autocomplete="current-password" required></label>
      <p v-if="error" class="alert error">{{ error }}</p>
      <button class="primary" type="submit">{{ tr("登录控制台", "Sign in") }}</button>
    </form>
  </main>

  <main v-else-if="session.setupRequired" class="setup-shell">
    <form class="auth-card setup-card" @submit.prevent="finishSetup">
      <h2>{{ tr("设置公网地址", "Set Public Address") }}</h2>
      <p>{{ tr("该地址会写入节点链接与订阅，可填写域名或公网 IP，不要包含协议或端口。", "This address is used in node links and subscriptions. Enter a domain or public IP without a scheme or port.") }}</p>
      <label>{{ tr("域名或 IP", "Domain or IP") }}<input v-model="publicHost" placeholder="node.example.com" required></label>
      <p v-if="error" class="alert error">{{ error }}</p>
      <button class="primary" type="submit">{{ tr("完成初始化", "Finish Setup") }}</button>
    </form>
  </main>

  <div v-else class="app-shell kui-shell">
    <section class="workspace">
      <header class="kui-header">
        <div class="header-module brand-module">
          <div class="header-brand"><div class="brand"><span>J</span> J-UI</div></div>
          <span class="header-divider" aria-hidden="true"></span>
          <a class="top-action fixed-action" href="https://github.com/Suparluxi/j-ui" target="_blank" rel="noreferrer" :aria-label="tr('GitHub 仓库', 'GitHub')"><span class="action-icon" aria-hidden="true">🐙</span><span class="action-label">{{ tr("GitHub 仓库", "GitHub") }}</span></a>
        </div>
        <div class="header-module monitor-module">
          <span class="top-action fixed-action live-chip" :aria-label="eventsConnected ? tr('实时监控中', 'Live') : tr('状态重连中', 'Retrying')"><i class="status-pulse" :class="{ reconnecting: !eventsConnected }" aria-hidden="true"></i><span class="action-label">{{ eventsConnected ? tr("实时监控中", "Live") : tr("状态重连中", "Retrying") }}</span></span>
        </div>
        <div class="header-module header-actions">
          <button class="top-action" type="button" :aria-label="tr('显示订阅链接', 'Show subscription links')" :disabled="!subscription" @click="openSubscriptionLinks"><span class="action-icon" aria-hidden="true">🔗</span><span class="action-label">{{ tr("订阅链接", "Subscriptions") }}</span></button>
          <button class="top-action" type="button" :aria-label="tr('显示订阅二维码', 'Show subscription QR codes')" :disabled="!subscription" @click="openSubscriptionQR"><span class="action-icon" aria-hidden="true">📱</span><span class="action-label">{{ tr("二维码", "QR Codes") }}</span></button>
          <button class="top-action" type="button" :aria-label="theme === 'light' ? tr('切换为夜间模式', 'Switch to dark mode') : tr('切换为日间模式', 'Switch to light mode')" @click="toggleTheme"><span class="action-icon" aria-hidden="true">{{ theme === "light" ? "☀️" : "🌙" }}</span><span class="action-label">{{ theme === "light" ? tr("日间", "Light") : tr("夜间", "Dark") }}</span></button>
          <button class="top-action" type="button" :aria-label="tr('刷新页面数据', 'Refresh page data')" @click="retryRefresh"><span class="action-icon" aria-hidden="true">🔄</span><span class="action-label">{{ tr("刷新", "Refresh") }}</span></button>
          <button class="top-action settings-button" type="button" :aria-label="tr('系统设置', 'System Settings')" @click="openSystemSettings"><span class="action-icon" aria-hidden="true">⚙️</span><span class="action-label">{{ tr("系统设置", "Settings") }}</span></button>
          <button class="top-action logout-button" type="button" :aria-label="tr('退出', 'Sign out')" @click="logout"><span class="action-icon" aria-hidden="true">🚪</span><span class="action-label">{{ tr("退出", "Sign out") }}</span></button>
        </div>
      </header>

      <p v-if="systemInfo.demoPreview" class="alert warning" role="status">{{ tr("本地界面演示：节点和规则均为示例，操作不会应用到 VPS。请勿在这里填写真实节点链接。", "Local UI preview: nodes and rules are samples. Changes do not reach a VPS. Do not enter real node links here.") }}</p>

      <p v-if="session.defaultCredentials" class="alert warning default-password-warning">{{ tr("当前密码为默认密码，请及时修改！", "The current password is the default password. Change it immediately!") }}</p>
      <p v-if="error && !showSystemSettings" class="alert error">{{ error }} <button class="danger-link" type="button" @click="retryRefresh">{{ tr("重试加载", "Retry") }}</button></p>
      <p v-if="notice && !showSystemSettings" class="alert success">{{ notice }}</p>
      <p v-if="eventsHealthKnown && !eventsConnected" class="alert warning">{{ tr("实时状态连接已中断；当前指标可能已经过期。", "The live status connection was interrupted; displayed metrics may be stale.") }}</p>

      <div v-if="status" id="system-status-section" class="page dashboard-section">
        <div class="section-heading"><div><h2>{{ tr("系统状态", "System Status") }}</h2></div><p>{{ tr("系统资源、持久化月流量与服务指标每两秒自动更新。", "System resources, persistent monthly traffic, and services update every two seconds.") }}</p></div>
        <section class="system-status-card">
          <div class="server-status-body">
            <div class="server-identity">
              <div class="server-title">
                <span class="server-dot" :class="{ danger: status.services.singBox !== 'active' }"
                  :title="status.services.singBox === 'active' ? tr('服务运行正常', 'Service is healthy') : tr('服务运行异常', 'Service is unhealthy')"></span>
                <span class="country-flag country-flag-fallback" role="img" :aria-label="countryCode ? `${countryCode} ${tr('国旗', 'flag')}` : tr('国家未知', 'Unknown country')" :title="countryCode || tr('国家未知', 'Unknown country')">{{ countryFlag }}</span>
                <h3>{{ serverName || "J-UI" }}</h3>
              </div>
              <div class="address-block">
                <div data-testid="public-address" class="address-values" :class="{ blurred: publicAddressBlurred }">
                  <strong v-for="address in publicAddresses" :key="address.label">{{ address.label }}: <span>{{ address.value }}</span></strong>
                  <strong v-if="!publicAddresses.length">{{ tr("地址", "Address") }}: <span>{{ tr("未设置", "Not set") }}</span></strong>
                </div>
                <button class="address-visibility" type="button"
                  :aria-label="publicAddressBlurred ? tr('显示 IP 地址', 'Show IP addresses') : tr('模糊 IP 地址', 'Blur IP addresses')"
                  :title="publicAddressBlurred ? tr('显示 IP 地址', 'Show IP addresses') : tr('模糊 IP 地址', 'Blur IP addresses')"
                  @click="togglePublicAddressVisibility">
                  <svg aria-hidden="true" viewBox="0 0 24 24">
                    <path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6Z"/>
                    <circle cx="12" cy="12" r="2.5"/>
                    <path v-if="publicAddressBlurred" d="m4 4 16 16"/>
                  </svg>
                </button>
              </div>
              <dl class="server-facts">
                <div><dt>{{ tr("在线节点", "Online Nodes") }}</dt><dd>{{ status.nodes.enabled }} / {{ status.nodes.total }} · {{ status.nodes.faulted }} {{ tr("个异常", "faulted") }}</dd></div>
                <div><dt>{{ tr("运行时间", "Uptime") }}</dt><dd>{{ uptime(status.uptimeSeconds) }}</dd></div>
                <div><dt>{{ tr("系统负载", "System Load") }}</dt><dd>{{ status.load.map(v => v.toFixed(2)).join(" / ") }}</dd></div>
                <div><dt>{{ tr("系统", "System") }}</dt><dd>{{ systemInfo.os || "Linux" }} · {{ systemInfo.arch || "—" }}</dd></div>
                <div><dt>sing-box</dt><dd>{{ status.services.singBox }} · {{ status.services.singBoxVersion }}</dd></div>
                <div><dt>{{ tr("配置版本", "Config Version") }}</dt><dd>#{{ status.services.configVersion }}</dd></div>
                <div><dt>{{ tr("出站策略", "Outbound Strategy") }}</dt><dd>{{ outboundStrategyLabel(status.services.outboundStrategy) }}</dd></div>
                <div><dt>{{ tr("主网卡", "Primary Interface") }}</dt><dd>{{ status.network.interface || "—" }}</dd></div>
              </dl>
            </div>

            <div class="resource-panel">
              <div class="resource-row">
                <div><span>CPU <small>{{ tr("当前系统处理器占用", "Current processor usage") }}</small></span><strong>{{ status.cpuPercent.toFixed(1) }}%</strong></div>
                <progress class="bar" max="100" :value="status.cpuPercent"></progress>
              </div>
              <div class="resource-row">
                <div><span>{{ tr("内存", "Memory") }} <small>{{ bytes(status.memory.usedBytes) }} / {{ bytes(status.memory.totalBytes) }}</small></span><strong>{{ status.memory.percent.toFixed(1) }}%</strong></div>
                <progress class="bar memory-bar" max="100" :value="status.memory.percent"></progress>
              </div>
              <div class="resource-row">
                <div><span>{{ tr("磁盘", "Disk") }} <small>{{ bytes(status.disk.usedBytes) }} / {{ bytes(status.disk.totalBytes) }}</small></span><strong>{{ status.disk.percent.toFixed(1) }}%</strong></div>
                <progress class="bar disk-bar" max="100" :value="status.disk.percent"></progress>
              </div>
              <div class="resource-row traffic-row">
                <div>
                  <span>{{ tr("本月流量", "Monthly Traffic") }} <small>{{ trafficSummaryDetail }}</small></span>
                  <div class="traffic-row-actions">
                    <strong>{{ trafficUsageHeadline }}</strong>
                    <button class="ghost traffic-calibrate-button" type="button" @click="openTrafficCalibration">{{ tr("校准", "Calibrate") }}</button>
                  </div>
                </div>
                <progress v-if="cycleQuotaBytes > 0" class="bar traffic-bar" :class="{ warn: trafficQuotaPercent >= 80 && trafficQuotaPercent < 95, danger: trafficQuotaPercent >= 95 }" max="100" :value="Math.min(100, trafficQuotaPercent)"></progress>
              </div>
              <div class="network-facts">
                <div><span>↓ {{ tr("实时下载", "Download") }}</span><strong class="download-value">{{ bytes(status.network.downloadBytesPerSecond) }}/s</strong></div>
                <div class="total-traffic">
                  <span>{{ tr("本月流量 (入 | 出)", "Monthly (In | Out)") }}</span>
                  <strong><b>{{ bytes(cycleRxBytes) }}</b><i>|</i><b>{{ bytes(cycleTxBytes) }}</b></strong>
                </div>
                <div><span>↑ {{ tr("实时上传", "Upload") }}</span><strong class="upload-value">{{ bytes(status.network.uploadBytesPerSecond) }}/s</strong></div>
              </div>
            </div>
          </div>
        </section>
      </div>

      <div id="nodes-section" class="page">
        <div class="section-heading"><div><h2>{{ tr("节点管理", "Node Management") }}</h2></div><div class="node-create-actions"><button class="primary compact" @click="openCommonNodes">{{ tr("一键创建常用节点", "Create Common Nodes") }}</button><button class="ghost compact" @click="openCreateNode">＋ {{ tr("自定义节点", "Custom Node") }}</button></div></div>
        <section class="panel table-panel">
          <div v-if="!regularNodes.length" class="empty"><strong>{{ tr("还没有节点", "No nodes yet") }}</strong><p>{{ tr("创建第一个节点后，配置会经过验证再安全加载。", "Your first node will be validated before its configuration is loaded safely.") }}</p></div>
          <div v-for="node in regularNodes" :key="node.id" class="node-row">
            <div><strong>{{ node.name }}</strong><small>{{ protocolLabel(node.protocol) }} · {{ node.listen }}:{{ node.port }} · {{ tr("出口", "Exit") }} {{ outbounds.find(item => item.id === node.outboundId)?.name ?? tr("VPS 原生", "Native VPS") }} · {{ node.listenerStatus === "listening" ? tr("端口已监听", "Listening") : tr("端口未监听", "Not listening") }}</small></div>
            <div class="node-enable-control">
              <span class="node-live-state" :class="{ faulted: node.enabled && node.status === 'faulted', muted: !node.enabled }">{{ nodeStateLabel(node) }}</span>
              <button class="node-switch" type="button" role="switch" :aria-checked="node.enabled" :aria-label="`${node.enabled ? tr('停用', 'Disable') : tr('启用', 'Enable')} ${node.name}`" @click="toggleNode(node)"><span aria-hidden="true"></span></button>
            </div>
            <div class="row-actions"><button class="ghost" @click="editNode(node)">{{ tr("编辑", "Edit") }}</button><button class="ghost" @click="cloneNode(node)">{{ tr("复制", "Copy") }}</button><button class="danger-link" @click="deleteNode(node)">{{ tr("删除", "Delete") }}</button></div>
          </div>
        </section>
      </div>

      <div id="landing-section" class="page">
        <div class="section-heading"><div><h2>{{ tr("配置落地机", "Landing Routing") }}</h2></div>
          <button class="ghost compact" type="button" :aria-expanded="showLanding" @click="showLanding = !showLanding">{{ showLanding ? tr("收起", "Collapse") : tr("配置", "Configure") }}</button>
        </div>
        <LandingPanel v-if="showLanding" class="panel" :language="language" :preview="systemInfo.demoPreview === true" />
      </div>

      <div id="outbounds-section" class="page">
        <div class="section-heading">
          <div><h2>{{ tr("静态代理出口", "Static Proxy Exits") }}</h2></div>
          <p>{{ tr("选择一个现有节点作为协议模板，绑定独立的 SOCKS5 / HTTP 上游代理并生成专用端口与节点链接。", "Use an existing node as a protocol template and bind a dedicated SOCKS5 or HTTP upstream proxy on its own port.") }}</p>
        </div>
        <form class="panel residential-builder" @submit.prevent="createResidentialNode">
          <div class="form-grid residential-core-fields single-column">
            <label>{{ tr("绑定当前节点", "Bind Existing Node") }}
              <DropdownField v-model="residentialForm.nodeId" :options="residentialNodeOptions" :theme="theme" :language="language" menu-id="residential-node-menu" :placeholder="tr('请选择节点', 'Select a node')" required :trigger-label="tr('节点', 'node')" />
              <small>{{ tr("Argo 使用固定 Tunnel 入口，不能复制为独立端口的静态代理节点。", "Argo uses a fixed Tunnel ingress and cannot be cloned as a dedicated-port static proxy node.") }}</small>
            </label>
          </div>
          <div class="toolbar residential-toolbar">
            <div>
              <h3>{{ tr("配置上游代理", "Configure Upstream Proxy") }}</h3>
              <p>{{ tr("填写正在运行的 SOCKS5 或 HTTP CONNECT 上游代理（支持静态住宅或专线代理），凭据会使用实例密钥加密存储。", "Enter a running SOCKS5 or HTTP CONNECT upstream proxy (such as a static residential or dedicated proxy). Credentials are encrypted with the instance key.") }}</p>
            </div>
          </div>
          <div class="form-grid">
            <label>{{ tr("代理类型", "Proxy Type") }}
              <DropdownField :model-value="residentialForm.type" :options="proxyTypeOptions" :theme="theme" :language="language" menu-id="manual-proxy-type-menu" :trigger-label="tr('代理类型', 'proxy type')" @update:model-value="changeManualProxyType" />
            </label>
            <label>{{ tr("代理 IP / 域名", "Proxy IP / Domain") }}<input v-model.trim="residentialForm.server" placeholder="198.51.100.10" required @blur="normalizeManualProxyEndpoint"></label>
            <label>{{ tr("代理端口", "Proxy Port") }}<input v-model.number="residentialForm.port" type="number" min="1" max="65535" required></label>
            <label>{{ tr("用户名", "Username") }}<input v-model="residentialForm.username" autocomplete="off" :placeholder="tr('可选', 'Optional')"></label>
            <label>{{ tr("密码", "Password") }}<input v-model="residentialForm.password" type="password" autocomplete="new-password" :placeholder="tr('可选', 'Optional')"></label>
          </div>
          <p class="security-note">{{ tr("创建前会通过该上游代理核验真实出口 IP；检测失败通常表示端口未开放或凭据错误。该代理永久绑定新建节点，故障时阻断流量，绝不回退到 VPS 原生出口。", "Before creation, J-UI verifies the real exit IP through this upstream. It is permanently bound to the new node and fails closed without falling back to the VPS native exit.") }}</p>

          <div class="residential-submit-row">
            <button class="primary compact residential-submit" type="submit" :disabled="residentialCreating || !residentialEligibleNodes.length">
              {{ residentialCreating
                ? tr("正在验证上游代理并创建节点…", "Verifying upstream proxy and creating node…")
                : tr("创建静态代理节点", "Create Static Proxy Node") }}
            </button>
            <p v-if="residentialError" class="residential-form-error" role="alert">{{ residentialError }}</p>
          </div>
        </form>

        <section class="panel table-panel temporary-nodes-panel">
          <div class="temporary-list-heading"><div><h3>{{ tr("已绑定静态代理节点", "Static Proxy Nodes") }}</h3></div><span>{{ temporaryNodes.length }} {{ tr("个", "") }}</span></div>
          <div v-if="!temporaryNodes.length" class="empty"><strong>{{ tr("还没有静态代理节点", "No static proxy nodes") }}</strong><p>{{ tr("选择绑定节点并填写上游代理后，系统会自动分配独立端口并生成单节点链接。", "Choose a template node and upstream proxy to allocate a dedicated port and single-node link.") }}</p></div>
          <div v-for="node in temporaryNodes" :key="node.id" class="temporary-node-row">
            <div class="temporary-node-main">
              <div class="temporary-node-title-line">
                <strong>{{ node.name }}</strong>
                <small>{{ protocolLabel(node.protocol) }} · :{{ node.port }} · {{ outboundForNode(node) ? `${outboundForNode(node)!.type.toUpperCase()} ${outboundForNode(node)!.server}:${outboundForNode(node)!.port}` : tr("静态代理", "Static proxy") }}</small>
              </div>
            </div>
            <div class="temporary-proxy-ip" :class="{ faulted: residentialNodeFaulted(node) }">
              <span>{{ tr("出口 IP", "Exit IP") }}</span>
              <strong>{{ outboundForNode(node)?.observedIp || "—" }}</strong>
              <small v-if="residentialNodeFaulted(node)">{{ outboundForNode(node)?.lastError }}</small>
              <small v-else-if="outboundGeoSubtitle(node)" class="exit-geo">{{ outboundGeoSubtitle(node) }}</small>
            </div>
            <div class="temporary-countdown" :class="{ faulted: residentialNodeFaulted(node) }">
              <span>{{ tr("出口状态", "Exit Status") }}</span>
              <strong>{{ residentialNodeFaulted(node) ? tr("故障", "Faulted") : tr("正常", "Healthy") }}</strong>
            </div>
            <div class="row-actions">
              <button v-if="node.outboundId" class="ghost" type="button" :disabled="checkingOutboundId === node.outboundId" @click="checkOutbound(node.outboundId)">{{ checkingOutboundId === node.outboundId ? tr("检测中…", "Checking…") : tr("检测", "Check") }}</button>
              <button class="ghost" type="button" @click="copyTemporaryNode(node)">{{ tr("复制", "Copy") }}</button>
              <button class="danger-link" type="button" @click="deleteTemporaryNode(node)">{{ tr("删除", "Delete") }}</button>
            </div>
          </div>
        </section>
      </div>

    </section>
    <button class="back-to-top" type="button" :aria-label="tr('返回顶部', 'Back to top')" :title="tr('返回顶部', 'Back to top')" @click="scrollToTop">
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 19V5M6.5 10.5 12 5l5.5 5.5" />
      </svg>
    </button>
  </div>

  <div v-if="showSubscriptionLinks && subscription" class="modal-backdrop subscription-links-backdrop" @click.self="showSubscriptionLinks = false">
    <section class="modal subscription-links-modal" role="dialog" aria-modal="true" aria-labelledby="subscription-links-title">
      <div class="modal-head">
        <div><h2 id="subscription-links-title">{{ tr("订阅链接", "Subscription Links") }}</h2></div>
        <button class="header-button" type="button" @click="showSubscriptionLinks = false">{{ tr("关闭", "Close") }}</button>
      </div>
      <p>{{ tr("选择对应客户端的链接。所有链接共用当前 Token，重置后旧链接会立即失效。", "Choose the link for your client. All links share the current token; resetting it invalidates every old link immediately.") }}</p>
      <div class="subscription-link-list">
        <article v-for="profile in subscriptionProfiles" :key="profile.format" class="subscription-link-item">
          <div><strong><span aria-hidden="true">{{ profile.icon }}</span>{{ profile.label }}</strong><small>{{ profile.description }}</small></div>
          <div v-if="profile.format === 'clash'" class="clash-profile-tabs" :aria-label="tr('Clash 订阅模式', 'Clash subscription profile')">
            <button type="button" :class="{ active: clashSubscriptionProfile === 'split' }" @click="clashSubscriptionProfile = 'split'">{{ tr("智能分流防泄露", "Anti-leak Split") }}</button>
            <button type="button" :class="{ active: clashSubscriptionProfile === 'global' }" @click="clashSubscriptionProfile = 'global'">{{ tr("全局极简", "Minimal Global") }}</button>
          </div>
          <div class="copy-field"><code>{{ subscriptionURL(profile.format) }}</code><button type="button" :class="{ copied: copiedSubscriptionFormat === profile.format }" aria-live="polite" @click="copySubscription(profile.format)">{{ copiedSubscriptionFormat === profile.format ? tr("已复制 ✓", "Copied ✓") : tr("复制", "Copy") }}</button></div>
        </article>
      </div>
      <div class="subscription-modal-footer">
        <div class="subscription-utility-actions">
          <button class="ghost" type="button" @click="openSubscriptionRules">{{ tr("自定义分流规则", "Custom Routing Rules") }}</button>
          <button class="ghost" type="button" @click="openClashPreview">{{ tr("预览 Clash 配置", "Preview Clash YAML") }}</button>
        </div>
        <button class="danger-link subscription-reset-button" type="button" @click="resetToken">{{ tr("重置订阅 Token", "Reset Subscription Token") }}</button>
      </div>
    </section>
  </div>

  <div v-if="showSubscriptionRules" class="modal-backdrop rules-backdrop" @click.self="showSubscriptionRules = false">
    <section class="modal rules-modal" role="dialog" aria-modal="true" aria-labelledby="subscription-rules-title">
      <div class="modal-head">
        <div><h2 id="subscription-rules-title">{{ tr("自定义 Clash 分流规则", "Custom Clash Routing Rules") }}</h2></div>
        <button class="header-button" type="button" @click="showSubscriptionRules = false">{{ tr("关闭", "Close") }}</button>
      </div>
      <p>{{ tr("在此添加的域名会优先注入 Clash 智能分流规则，并自动同步至 Fake-IP 过滤与 DNS 策略。", "Domains added here take priority in Clash split routing and automatically sync to fake-ip-filter and nameserver-policy.") }}</p>
      <p v-if="rulesError" class="alert error">{{ rulesError }}</p>
      <form @submit.prevent="saveSubscriptionRules">
        <label>{{ tr("强制直连域名（每行一个，如 example.cn）", "Force Direct Domains (one per line)") }}
          <textarea v-model="rulesForm.directText" rows="5" placeholder="example.cn&#10;internal.company.com"></textarea>
        </label>
        <label>{{ tr("强制代理域名（每行一个，如 claude.ai）", "Force Proxy Domains (one per line)") }}
          <textarea v-model="rulesForm.proxyText" rows="5" placeholder="claude.ai&#10;openai.com"></textarea>
        </label>
        <label class="toggle-row">
          <input v-model="rulesForm.blockQuic" type="checkbox">
          <span>
            <strong>{{ tr("拦截代理通道 QUIC (UDP 443)", "Block QUIC (UDP 443) on proxy path") }}</strong>
            <small>{{ tr("推荐开启：避免浏览器 QUIC 流量在部分网络下卡顿或绕过 TCP 分流，自动回退 HTTPS/TCP。", "Recommended: avoids QUIC stalls and falls back cleanly to TCP/HTTPS.") }}</small>
          </span>
        </label>
        <div class="modal-footer-actions">
          <button class="primary compact" type="submit" :disabled="rulesSaving">{{ rulesSaving ? tr("保存中…", "Saving…") : tr("保存规则", "Save Rules") }}</button>
          <button class="header-button" type="button" @click="showSubscriptionRules = false">{{ tr("取消", "Cancel") }}</button>
        </div>
      </form>
    </section>
  </div>

  <div v-if="showClashPreview" class="modal-backdrop preview-backdrop" @click.self="showClashPreview = false">
    <section class="modal preview-modal" role="dialog" aria-modal="true" aria-labelledby="clash-preview-title">
      <div class="modal-head">
        <div><h2 id="clash-preview-title">{{ tr("Clash 订阅预览", "Clash Subscription Preview") }}</h2></div>
        <div class="modal-head-actions">
          <button class="ghost" type="button" :disabled="!clashPreviewContent" @click="copyClashPreview">{{ clashPreviewCopied ? tr("已复制 ✓", "Copied ✓") : tr("复制 YAML", "Copy YAML") }}</button>
          <button class="header-button" type="button" @click="showClashPreview = false">{{ tr("关闭", "Close") }}</button>
        </div>
      </div>
      <div class="clash-profile-tabs preview-profile-tabs">
        <button type="button" :class="{ active: clashSubscriptionProfile === 'split' }" @click="switchClashPreviewProfile('split')">{{ tr("智能分流防泄露", "Anti-leak Split") }}</button>
        <button type="button" :class="{ active: clashSubscriptionProfile === 'global' }" @click="switchClashPreviewProfile('global')">{{ tr("全局极简", "Minimal Global") }}</button>
      </div>
      <p v-if="clashPreviewError" class="alert error">{{ clashPreviewError }}</p>
      <pre class="logs preview-yaml">{{ clashPreviewLoading ? tr("正在生成预览…", "Loading preview…") : (clashPreviewContent || tr("暂无可预览节点", "No exportable nodes")) }}</pre>
    </section>
  </div>

  <div v-if="showTrafficModal" class="modal-backdrop traffic-backdrop" @click.self="showTrafficModal = false">
    <section class="modal traffic-modal" role="dialog" aria-modal="true" aria-labelledby="traffic-modal-title">
      <div class="modal-head">
        <div><h2 id="traffic-modal-title">{{ tr("月流量统计与校准", "Monthly Traffic & Calibration") }}</h2></div>
        <button class="header-button" type="button" @click="showTrafficModal = false">{{ tr("关闭", "Close") }}</button>
      </div>
      <p>{{ tr("J-UI 每分钟持久化记录主网卡增量，重启 VPS 不会清零。你也可以填入服务商后台当前已用流量（GB）一次性校准本周期基线。", "J-UI persists primary interface deltas every minute so reboots never reset counters. Enter your provider's current cycle usage (GB) to calibrate this cycle.") }}</p>
      <p v-if="trafficError" class="alert error">{{ trafficError }}</p>
      <form @submit.prevent="saveTrafficSettings">
        <div class="form-grid">
          <label>{{ tr("账单重置日 (1-28)", "Billing Reset Day (1-28)") }}
            <input v-model.number="trafficForm.resetDay" type="number" min="1" max="28" required>
          </label>
          <label>{{ tr("月流量配额 (GB，0 为不限)", "Monthly Quota (GB, 0 = unlimited)") }}
            <input v-model.number="trafficForm.quotaGB" type="number" min="0" step="0.1" required>
          </label>
        </div>
        <label>{{ tr("计费方式", "Billing Mode") }}
          <DropdownField v-model="trafficForm.billingMode" :options="trafficBillingModeOptions" :theme="theme" :language="language" menu-id="traffic-modal-billing-menu" :trigger-label="tr('计费方式', 'billing mode')" />
        </label>
        <label>{{ tr("校准当前周期已用 (GB，可选)", "Calibrate Current Used (GB, optional)") }}
          <input v-model.trim="trafficForm.calibratedUsedGB" type="number" min="0" step="0.01" :placeholder="tr('留空则保持当前累计值', 'Leave empty to keep current total')">
        </label>
        <div class="modal-footer-actions">
          <button class="primary compact" type="submit" :disabled="trafficSaving">{{ trafficSaving ? tr("保存中…", "Saving…") : tr("保存流量设置", "Save Traffic Settings") }}</button>
          <button class="header-button" type="button" @click="showTrafficModal = false">{{ tr("取消", "Cancel") }}</button>
        </div>
      </form>
    </section>
  </div>

  <div v-if="showSubscriptionQR && subscription" class="modal-backdrop qr-backdrop" @click.self="showSubscriptionQR = false">
    <section class="modal subscription-qr-modal" role="dialog" aria-modal="true" aria-labelledby="subscription-qr-title">
      <div class="modal-head">
        <div><h2 id="subscription-qr-title">{{ tr("订阅二维码", "Subscription QR Codes") }}</h2></div>
        <button class="header-button" type="button" @click="showSubscriptionQR = false">{{ tr("关闭", "Close") }}</button>
      </div>
      <p>{{ tr("二维码仅在当前浏览器本地生成，不会把订阅 Token 发送给第三方。", "QR codes are generated locally in this browser. Subscription tokens are never sent to third parties.") }}</p>
      <div class="qr-format-tabs" :aria-label="tr('二维码订阅格式', 'QR subscription format')">
        <button v-for="profile in subscriptionProfiles" :key="profile.format" type="button" :class="{ active: qrSubscriptionFormat === profile.format }" @click="qrSubscriptionFormat = profile.format">{{ profile.icon }} {{ profile.label }}</button>
      </div>
      <div v-if="qrSubscriptionFormat === 'clash'" class="clash-profile-tabs qr-clash-profile-tabs" :aria-label="tr('Clash 二维码模式', 'Clash QR profile')">
        <button type="button" :class="{ active: clashSubscriptionProfile === 'split' }" @click="clashSubscriptionProfile = 'split'">{{ tr("智能分流防泄露", "Anti-leak Split") }}</button>
        <button type="button" :class="{ active: clashSubscriptionProfile === 'global' }" @click="clashSubscriptionProfile = 'global'">{{ tr("全局极简", "Minimal Global") }}</button>
      </div>
      <div class="qr-code-surface">
        <QrcodeVue :value="subscriptionURL(qrSubscriptionFormat)" :size="240" level="M" render-as="svg" background="#ffffff" foreground="#111827"/>
      </div>
    </section>
  </div>

  <div v-if="showSystemSettings" class="modal-backdrop settings-backdrop" @click.self="showSystemSettings = false">
    <section class="modal settings-modal" role="dialog" aria-modal="true" aria-labelledby="system-settings-title">
      <div class="modal-head">
        <div><h2 id="system-settings-title">{{ tr("系统设置", "System Settings") }}</h2></div>
        <button class="header-button" type="button" @click="showSystemSettings = false">{{ tr("关闭", "Close") }}</button>
      </div>
      <p v-if="error" class="alert error">{{ error }}</p>
      <p v-if="notice" class="alert success">{{ notice }}</p>
      <div class="settings-grid">
        <section class="panel settings-actions-panel">
          <div class="settings-actions-copy"><h3>{{ tr("系统操作", "System Operations") }}</h3></div>
          <div class="settings-language">
            <span>{{ tr("语言", "Language") }}</span>
            <DropdownField :model-value="language" :options="languageOptions" :theme="theme" :language="language" menu-id="global-language-menu" :trigger-label="tr('语言', 'language')" @change="updateLanguage" />
          </div>
          <div class="system-actions">
            <button class="ghost" @click="createBackup">{{ tr("下载备份", "Download Backup") }}</button>
            <button class="ghost" @click="loadLogs">{{ tr("读取日志", "View Logs") }}</button>
            <button class="ghost" @click="startUpdate">{{ tr("更新", "Update") }}</button>
            <button class="danger-link" @click="restartService">{{ tr("重启面板", "Restart Panel") }}</button>
          </div>
        </section>
        <section class="panel settings-group">
          <h3>{{ tr("基础配置", "General Settings") }}</h3>
          <div class="settings-subsection account-country-subsection">
            <h4 class="account-id-heading">{{ tr("账号 ID", "Account ID") }}：<strong>{{ session?.username }}</strong></h4>
            <div class="country-setting">
              <label><span>{{ tr("国家", "Country") }}</span><DropdownField v-model="countryCodeDraft" :options="countryOptions" :theme="theme" :language="language" menu-id="country-setting-menu" :trigger-label="tr('国家', 'country')" searchable required @change="updateCountry" /></label>
            </div>
            <p>{{ tr("系统会根据公网 IP 自动识别；也可使用两位 ISO 国家代码覆盖。", "Detected from the public IP; you can override it with a two-letter ISO country code.") }}</p>
          </div>
          <form class="settings-subsection" @submit.prevent="updateServerName">
            <h4>{{ tr("服务器名称", "Server Name") }}</h4>
            <p>{{ tr("用于系统状态标题以及后续新建节点的默认名称；不会重命名已有节点。", "Used for the status title and default names of future nodes. Existing nodes are not renamed.") }}</p>
            <label>{{ tr("服务器名称", "Server Name") }}<input v-model.trim="serverNameDraft" maxlength="64" required></label>
            <button class="primary compact" type="submit">{{ tr("保存服务器名称", "Save Server Name") }}</button>
          </form>
          <form class="settings-subsection" @submit.prevent="updatePublicHost">
            <h4>{{ tr("公网地址", "Public Address") }}</h4>
            <p>{{ tr("用于节点 URI 和订阅，不包含协议、端口或路径。", "Used in node URIs and subscriptions; do not include a scheme, port, or path.") }}</p>
            <label>{{ tr("域名或 IP", "Domain or IP") }}<input v-model="publicHost" required></label>
            <button class="primary compact" type="submit">{{ tr("保存并更新导出", "Save and Update Exports") }}</button>
          </form>
          <form class="settings-subsection" @submit.prevent="updateNodeStartPort">
            <h4>{{ tr("节点起始端口", "Starting Node Port") }}</h4>
            <p>{{ tr("修改后，普通节点会按创建顺序重新分配；VLESS-WS 保持 Cloudflare HTTPS 专用端口，Argo 保持 Tunnel 入口端口。", "Regular nodes are reassigned by creation order. VLESS-WS keeps a Cloudflare HTTPS port, while Argo keeps its Tunnel origin port.") }}</p>
            <label>{{ tr("起始端口", "Starting Port") }}<input v-model.number="nodeStartPortDraft" type="number" min="1" max="65535" required></label>
            <div class="detail-list compact-details">
              <p><span>{{ tr("当前起始端口", "Current Starting Port") }}</span>{{ nodeStartPort }}</p>
              <p><span>{{ tr("下一个可用端口", "Next Available Port") }}</span>{{ nextNodePort }}</p>
            </div>
            <button class="primary compact" type="submit">{{ tr("保存并重新匹配节点", "Save and Remap Nodes") }}</button>
          </form>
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
        </section>
        <section class="panel settings-group security-settings-group">
          <h3>{{ tr("协议与安全", "Protocols & Security") }}</h3>
          <form class="settings-subsection" @submit.prevent="updateOutboundStrategy">
            <h4>{{ tr("原生出站 IP 策略", "Native Outbound IP Strategy") }}</h4>
            <p>{{ tr("控制 VPS 原生出站的域名解析策略。推荐使用「优先 IPv4」避免双栈 IPv6 漂移导致平台风控，修改后将自动校验并热重载 sing-box。", "Controls domain resolution for the native VPS outbound. Prefer IPv4 avoids dual-stack IPv6 drift and reloads sing-box atomically.") }}</p>
            <label>{{ tr("解析策略", "Resolution Strategy") }}
              <DropdownField v-model="outboundStrategyDraft" :options="outboundStrategyOptions" :theme="theme" :language="language" menu-id="outbound-strategy-menu" :trigger-label="tr('出站策略', 'outbound strategy')" />
            </label>
            <button class="primary compact" type="submit">{{ tr("应用出站策略", "Apply Outbound Strategy") }}</button>
          </form>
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
      </div>
    </section>
  </div>

  <div v-if="showLogs" class="modal-backdrop logs-backdrop" @click.self="showLogs = false">
    <section class="modal logs-modal" role="dialog" aria-modal="true" aria-labelledby="system-logs-title">
      <div class="modal-head">
        <div><h2 id="system-logs-title">{{ tr("系统日志", "System Logs") }}</h2></div>
        <div class="modal-head-actions"><button class="ghost" type="button" @click="loadLogs">{{ tr("刷新日志", "Refresh Logs") }}</button><button class="header-button" type="button" @click="showLogs = false">{{ tr("关闭", "Close") }}</button></div>
      </div>
      <pre class="logs">{{ logs || tr("暂无日志", "No logs available") }}</pre>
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

</template>

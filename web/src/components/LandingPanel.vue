<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { request } from "../api";

const props = defineProps<{ language: "zh-CN" | "en"; preview?: boolean }>();
const tr = (zh: string, en: string) => props.language === "en" ? en : zh;
type Landing = { enabled: boolean; inboundId: number; configured: boolean };
type Rules = { source: string; sourceUrl?: string; updatedAt?: string; base: { rules: Array<{ domain: string[]; domain_suffix: string[]; domain_regex: string[] }> }; include: string[]; exclude: string[] };
const suggestedRulesURL = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geosite/category-ai-!cn.json";
const tab = ref<"guide" | "rules">("guide");
const landing = ref<Landing | null>(null);
const rules = ref<Rules | null>(null);
const details = ref("");
const setupScript = ref("");
const generatedScript = ref("");
const enabled = ref(false);
const includeText = ref("");
const excludeText = ref("");
const filter = ref("");
const sourceURL = ref(suggestedRulesURL);
const publicAddress = ref("");
const publicPort = ref("14443");
const listenPort = ref("14443");
const sni = ref("www.microsoft.com");
const busy = ref(false);
const error = ref("");
const notice = ref("");
const baseDomains = computed(() => {
  const base = rules.value?.base.rules[0];
  return base ? [...base.domain_suffix, ...base.domain, ...base.domain_regex].filter(value => value.includes(filter.value.trim().toLowerCase())) : [];
});
const validPort = (value: string) => /^\d+$/.test(value) && Number(value) >= 1 && Number(value) <= 65535;
const validIPv4 = (value: string) => !value || (/^(?:\d{1,3}\.){3}\d{1,3}$/.test(value) && value.split(".").every(octet => Number(octet) <= 255));
const validSNI = (value: string) => /^(?=.{1,253}$)(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/.test(value);
const portGuideError = computed(() => {
  if (!validIPv4(publicAddress.value.trim())) return tr("公网 IPv4 地址格式不正确。", "Enter a valid public IPv4 address.");
  if (!validPort(publicPort.value)) return tr("公网端口必须是 1 到 65535 的数字。", "Public port must be a number from 1 to 65535.");
  if (!validPort(listenPort.value)) return tr("本机监听端口必须是 1 到 65535 的数字。", "Local listen port must be a number from 1 to 65535.");
  if (!validSNI(sni.value.trim())) return tr("Reality SNI 必须是有效的主机名。", "Reality SNI must be a valid hostname.");
  return "";
});
const shellQuote = (value: string) => `'${value.replaceAll("'", "'\\''")}'`;
function generateScript() {
  if (portGuideError.value || !setupScript.value) return;
  const assignments = [
    publicAddress.value.trim() ? `export LANDING_ADDR=${shellQuote(publicAddress.value.trim())}` : "",
    `export LANDING_PORT=${shellQuote(publicPort.value)}`,
    `export LANDING_LISTEN_PORT=${shellQuote(listenPort.value)}`,
    `export LANDING_SNI=${shellQuote(sni.value.trim())}`
  ].filter(Boolean);
  const body = setupScript.value.replace(/^#![^\r\n]*(?:\r?\n|$)/, "");
  generatedScript.value = `#!/usr/bin/env bash\n${assignments.join("\n")}\n\n${body}`;
  notice.value = tr("一键脚本已生成，请审查后在落地机运行", "One-click script generated; review and run it on the landing VPS");
}
function clearGeneratedScript() { generatedScript.value = ""; notice.value = ""; }

async function load() {
  try {
    const [state, list, setup] = await Promise.all([
      request<Landing>("/api/v1/landing"), request<Rules>("/api/v1/landing/rules"),
      request<{ script: string }>("/api/v1/landing/script")
    ]);
    landing.value = state;
    rules.value = list;
    sourceURL.value = list.sourceUrl || suggestedRulesURL;
    setupScript.value = setup.script;
    enabled.value = state.enabled;
    includeText.value = list.include.join("\n");
    excludeText.value = list.exclude.join("\n");
  } catch (caught) { error.value = String((caught as Error).message); }
}

async function saveLanding() {
  busy.value = true; error.value = ""; notice.value = "";
  try {
    landing.value = await request<Landing>("/api/v1/landing", {
      method: "PUT", body: JSON.stringify({ enabled: enabled.value, details: details.value.trim() })
    });
    details.value = "";
    notice.value = props.preview ? tr("演示状态已更新，未应用到 VPS", "Preview updated; no VPS was changed") : tr("配置已应用", "Configuration applied");
  } catch (caught) { enabled.value = landing.value?.enabled ?? false; error.value = String((caught as Error).message); }
  finally { busy.value = false; }
}

async function copyScript() {
  if (!generatedScript.value) return;
  try {
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(generatedScript.value);
        notice.value = tr("一键脚本已复制", "One-click script copied");
        return;
      } catch { /* Fall back for restricted browser contexts. */ }
    }
    const textarea = document.createElement("textarea");
    textarea.value = generatedScript.value;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.left = "-9999px";
    document.body.append(textarea);
    textarea.select();
    try {
      if (!document.execCommand?.("copy")) throw new Error("clipboard copy was rejected");
    } finally { textarea.remove(); }
    notice.value = tr("一键脚本已复制", "One-click script copied");
  } catch { error.value = tr("复制失败，请手动选择脚本文本", "Copy failed; select the script text manually"); }
}

async function saveRules() {
  busy.value = true; error.value = ""; notice.value = "";
  try {
    const lines = (text: string) => text.split(/\r?\n/).map(line => line.trim()).filter(Boolean);
    rules.value = await request<Rules>("/api/v1/landing/rules", {
      method: "PUT", body: JSON.stringify({ include: lines(includeText.value), exclude: lines(excludeText.value) })
    });
    notice.value = props.preview ? tr("演示规则已更新，未应用到 VPS", "Preview rules updated; no VPS was changed") : tr("规则已应用", "Rules applied");
  } catch (caught) { error.value = String((caught as Error).message); }
  finally { busy.value = false; }
}

async function refreshRules(restore = false) {
  busy.value = true; error.value = ""; notice.value = "";
  try {
    const list = await request<Rules>("/api/v1/landing/rules/refresh", {
      method: "POST", body: JSON.stringify({ sourceUrl: restore ? "" : sourceURL.value.trim() })
    });
    rules.value = list;
    sourceURL.value = list.sourceUrl || suggestedRulesURL;
    notice.value = props.preview ? tr("演示规则来源已更新，未连接 VPS", "Preview source updated; no VPS was changed") : tr("规则基线已检查并应用", "Rule baseline validated and applied");
  } catch (caught) { error.value = String((caught as Error).message); }
  finally { busy.value = false; }
}

onMounted(load);
</script>

<template>
  <div class="landing-panel">
    <p v-if="preview" class="landing-preview-note">{{ tr("演示模式 · 不连接 VPS", "Preview mode · no VPS connection") }}</p>
    <div class="landing-tabs" role="tablist">
      <button type="button" role="tab" :aria-selected="tab === 'guide'" :class="{ active: tab === 'guide' }" @click="tab = 'guide'">{{ tr("配置引导", "Configuration") }}</button>
      <button type="button" role="tab" :aria-selected="tab === 'rules'" :class="{ active: tab === 'rules' }" @click="tab = 'rules'">{{ tr("规则集管理", "Rules") }}</button>
    </div>
    <p v-if="error" class="alert error" role="alert">{{ error }}</p>
    <p v-if="notice" class="alert success" role="status">{{ notice }}</p>
    <form v-if="tab === 'guide' && landing" class="landing-form" @submit.prevent="saveLanding">
      <p class="landing-state" role="status">{{ landing.enabled ? tr("AI 分流：已启用", "AI routing: enabled") : tr("AI 分流：未启用", "AI routing: disabled") }} · {{ landing.configured ? tr("落地出口：已配置", "Landing exit: configured") : tr("落地出口：未配置", "Landing exit: not configured") }}</p>
      <p class="landing-scope">{{ tr("适用于本机所有已启用的常规入口协议（住宅出口保留原路由）。", "Applies to all enabled regular inbounds (residential exits keep their routes).") }}</p>
      <p v-if="landing.enabled && landing.inboundId" class="landing-migration-note" role="status">{{ tr("现有配置仍只作用于旧入口。保存并应用后才扩展到所有常规入口。", "Existing routing still applies only to the previous inbound. Save and apply to expand it to all regular inbounds.") }}</p>
      <details class="landing-port-guide">
        <summary>{{ tr("端口映射与一键脚本生成", "Port mapping & script generator") }}</summary>
        <p class="landing-tip">{{ tr("公网 VPS 默认 TCP 14443；NAT 机分别填写服务商公网端口和本机监听端口。", "Public VPS defaults to TCP 14443; NAT VPS fills public and local listen ports separately.") }}</p>
        <div class="landing-port-fields">
          <label for="landing-public-address">{{ tr("公网 IPv4（可选）", "Public IPv4 (optional)") }}
            <input id="landing-public-address" v-model="publicAddress" type="text" inputmode="decimal" autocomplete="off" placeholder="203.0.113.10" :aria-invalid="Boolean(publicAddress && !validIPv4(publicAddress.trim()))" @input="clearGeneratedScript" />
            <small>{{ tr("留空时由脚本自动检测。", "Leave empty to detect automatically.") }}</small>
          </label>
          <label for="landing-public-port">{{ tr("公网映射端口", "Public mapped port") }}
            <input id="landing-public-port" v-model="publicPort" type="text" inputmode="numeric" autocomplete="off" :aria-invalid="!validPort(publicPort)" @input="clearGeneratedScript" />
            <small>{{ tr("中转机实际连接的端口。", "Port connected by the relay.") }}</small>
          </label>
          <label for="landing-listen-port">{{ tr("本机监听端口", "Local listen port") }}
            <input id="landing-listen-port" v-model="listenPort" type="text" inputmode="numeric" autocomplete="off" :aria-invalid="!validPort(listenPort)" @input="clearGeneratedScript" />
            <small>{{ tr("落地机 sing-box 监听端口。", "Local sing-box TCP port on the landing VPS.") }}</small>
          </label>
          <label for="landing-sni">{{ tr("Reality SNI", "Reality SNI") }}
            <input id="landing-sni" v-model="sni" type="text" autocomplete="off" :aria-invalid="!validSNI(sni.trim())" @input="clearGeneratedScript" />
            <small>{{ tr("例如 www.microsoft.com。", "e.g. www.microsoft.com.") }}</small>
          </label>
        </div>
        <p v-if="portGuideError" class="landing-port-error" role="alert">{{ portGuideError }}</p>
        <button class="primary compact" type="button" @click="generateScript" :disabled="Boolean(portGuideError) || !setupScript">{{ tr("生成一键脚本", "Generate one-click script") }}</button>
      </details>
      <details v-if="generatedScript" class="landing-script" open>
        <summary>{{ tr("审查已生成的一键脚本", "Review generated one-click script") }}</summary>
        <div class="landing-script-actions"><button type="button" @click="copyScript" :title="tr('复制一键脚本', 'Copy one-click script')">{{ tr("复制一键脚本", "Copy one-click script") }}</button></div>
        <textarea :value="generatedScript" readonly rows="10" :aria-label="tr('已生成的一键脚本', 'Generated one-click script')" />
        <p class="landing-tip">{{ tr("保存为 landing-setup.sh 并以 root 执行，将输出的六行连接信息粘贴到下方。", "Save as landing-setup.sh, run as root, and paste the six lines below.") }}</p>
      </details>
      <label class="landing-details-label">Landing connection details
        <textarea v-model="details" rows="3" autocomplete="off" spellcheck="false" :placeholder="preview ? 'No real details in preview' : 'ADDR=...\nPORT=...\nUUID=...\nPUBLIC_KEY=...\nSHORT_ID=...\nSNI=...'" :disabled="preview" :required="enabled && !landing.configured" />
        <small>{{ tr("粘贴脚本返回的六行连接信息；留空保持已有配置。", "Paste the six lines from the setup script; leave blank to keep existing.") }}</small>
      </label>
      <div class="landing-submit-row">
        <label class="landing-toggle"><input v-model="enabled" type="checkbox" /><span>{{ tr("启用 AI 分流", "Enable AI routing") }}</span></label>
        <button class="primary compact" type="submit" :disabled="busy">{{ tr("保存并应用", "Save and apply") }}</button>
      </div>
    </form>
    <div v-if="tab === 'rules' && rules">
      <div class="landing-source-settings">
        <label for="landing-source-url">{{ tr("规则集来源 (GitHub Raw sing-box JSON)", "Rule source (GitHub Raw sing-box JSON)") }}</label>
        <input id="landing-source-url" v-model="sourceURL" type="url" autocomplete="off" spellcheck="false" />
        <div class="landing-source-actions">
          <button type="button" class="primary compact" :disabled="busy || !sourceURL.trim()" @click="refreshRules()">{{ tr("更新规则集", "Update rule set") }}</button>
          <button type="button" :disabled="busy || !rules.sourceUrl" @click="refreshRules(true)">{{ tr("恢复内置规则", "Restore bundled rules") }}</button>
        </div>
        <small>{{ tr("仅手动更新；来源校验失败或配置应用失败时保留旧规则。", "Manual updates only; failed downloads or apply checks keep the previous rules.") }}</small>
        <p class="landing-source">{{ rules.sourceUrl || tr("当前：内置快照", "Current: bundled snapshot") }} · {{ rules.source }}<span v-if="rules.updatedAt"> · {{ rules.updatedAt }}</span></p>
      </div>
      <input v-model="filter" type="search" :placeholder="tr('搜索基线域名', 'Search base domains')" :aria-label="tr('搜索基线域名', 'Search base domains')" />
      <div class="landing-domain-list" role="list"><span v-for="domain in baseDomains" :key="domain" role="listitem">{{ domain }}</span></div>
      <form @submit.prevent="saveRules">
        <div class="landing-overrides">
          <label>{{ tr("强制落地（每行一个域名后缀）", "Force landing (one domain suffix per line)") }}<textarea v-model="includeText" rows="5" /></label>
          <label>{{ tr("强制香港（优先于 AI 基线）", "Force Hong Kong (overrides AI baseline)") }}<textarea v-model="excludeText" rows="5" /></label>
        </div>
        <button class="primary compact" type="submit" :disabled="busy">{{ tr("保存规则", "Save rules") }}</button>
      </form>
    </div>
  </div>
</template>

<style scoped>
.landing-panel {
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
  color: var(--text-primary);
}
.landing-preview-note {
  margin: 0;
  color: var(--warn-text);
  font-size: 12px;
  font-weight: 500;
}
.landing-tabs {
  display: flex;
  gap: 4px;
  border-bottom: 1px solid var(--border);
}
.landing-tabs button {
  height: 28px;
  padding: 0 8px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  border-radius: var(--radius-md) var(--radius-md) 0 0;
}
.landing-tabs button:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}
.landing-tabs button.active {
  color: var(--accent);
  border-bottom: 2px solid var(--accent);
  background: transparent;
  font-weight: 600;
}
.landing-form {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.landing-panel p {
  margin: 0;
  line-height: 1.5;
  font-size: 12px;
  color: var(--text-secondary);
}
.landing-state {
  color: var(--text-primary);
  font-weight: 600;
}
.landing-scope,
.landing-tip {
  color: var(--text-muted);
}
.landing-migration-note {
  color: var(--warn-text);
  font-weight: 500;
}
.landing-port-guide,
.landing-script {
  max-width: 100%;
  margin: 0;
  padding: 6px 10px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.landing-port-guide summary,
.landing-script summary {
  width: fit-content;
  cursor: pointer;
  color: var(--accent);
  font-size: 12px;
  font-weight: 500;
}
.landing-port-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-top: 8px;
}
.landing-port-fields label,
.landing-details-label,
.landing-overrides label {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-secondary);
}
.landing-port-fields input,
.landing-source-settings input {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
}
.landing-port-fields input[aria-invalid="true"] {
  border-color: var(--err);
}
.landing-port-fields small,
.landing-details-label small,
.landing-source-settings small {
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 400;
  line-height: 1.4;
}
.landing-port-error {
  color: var(--err);
  font-size: 12px;
}
.landing-script-actions,
.landing-source-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.landing-script-actions button,
.landing-source-actions button:not(.primary) {
  height: 28px;
  padding: 0 10px;
  color: var(--text-secondary);
  background: var(--bg-surface);
  border: 0;
  border-radius: var(--radius-md);
  font-size: 12px;
  font-weight: 500;
}
.landing-script-actions button:hover,
.landing-source-actions button:not(.primary):hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}
.landing-script textarea,
.landing-panel label > textarea {
  width: 100%;
  min-height: 52px;
  padding: 6px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.4;
  resize: vertical;
}
.landing-script textarea {
  min-height: 140px;
  white-space: pre;
  overflow: auto;
}
.landing-submit-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 2px;
}
.landing-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-primary);
  cursor: pointer;
}
.landing-toggle input {
  width: 16px;
  height: 16px;
  margin: 0;
  flex: 0 0 auto;
  accent-color: var(--accent);
}
.landing-source-settings {
  max-width: 100%;
  display: grid;
  gap: 6px;
  margin-bottom: 8px;
}
.landing-source-settings label {
  font-size: 12px;
  font-weight: 500;
  color: var(--text-secondary);
}
.landing-source {
  font-size: 11px;
  color: var(--text-muted);
  overflow-wrap: anywhere;
}
.landing-domain-list {
  display: flex;
  flex-wrap: wrap;
  align-content: flex-start;
  gap: 4px 8px;
  max-height: 110px;
  overflow: auto;
  margin: 8px 0;
  font-size: 12px;
}
.landing-domain-list span {
  color: var(--text-secondary);
}
.landing-overrides {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 8px;
}
.landing-overrides textarea {
  min-height: 84px;
}
@media (max-width: 600px) {
  .landing-overrides,
  .landing-port-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>

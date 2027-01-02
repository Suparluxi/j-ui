<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive } from "vue";
import { defaultRealityTarget, realityTargets } from "../realityTargets";
import DropdownField from "./DropdownField.vue";

const props = defineProps<{
  serverName: string;
  publicHost: string;
  certificateServerName: string;
  certificateMode: "auto" | "manual";
  certificatePath: string;
  certificateKeyPath: string;
  existingProtocols: string[];
  nextPort: number;
  error: string;
  submitting: boolean;
  theme: "light" | "dark";
  language: "zh-CN" | "en";
}>();
const emit = defineEmits<{ close: []; submit: [payloads: Record<string, unknown>[]] }>();

const protocolMissing = (protocol: string) => !props.existingProtocols.includes(protocol);

const initialPorts = (() => {
  let cursor = props.nextPort;
  return {
    reality: protocolMissing("vless_reality") ? cursor++ : undefined,
    hysteria: protocolMissing("hysteria2") ? cursor++ : undefined
  };
})();

const form = reactive({
  serverName: props.serverName || "J-UI",
  realityPort: initialPorts.reality,
  hysteriaPort: initialPorts.hysteria,
  certificateDomain: props.certificateServerName || props.publicHost || "",
  realityTarget: defaultRealityTarget,
  enabled: true
});

const existingProtocolSet = computed(() => new Set(props.existingProtocols));
const presets = computed(() => [
  { id: "vless_reality", label: "Reality", port: form.realityPort ?? "—", name: `${form.serverName.trim()}丨XTLS-Reality_${form.realityPort ?? "—"}`, network: "TCP" },
  { id: "hysteria2", label: "Hysteria2", port: form.hysteriaPort ?? "—", name: `${form.serverName.trim()}丨Hysteria2_${form.hysteriaPort ?? "—"}`, network: "UDP" }
].map(preset => ({ ...preset, exists: existingProtocolSet.value.has(preset.id) })));
const missingCount = computed(() => presets.value.filter(preset => !preset.exists).length);
const tr = (chinese: string, english: string) => props.language === "en" ? english : chinese;

function onKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") emit("close");
}
onMounted(() => window.addEventListener("keydown", onKeydown));
onBeforeUnmount(() => window.removeEventListener("keydown", onKeydown));

function submit() {
  const serverName = form.serverName.trim();
  const certificate = {
    server_name: form.certificateDomain.trim(),
    certificate_mode: props.certificateMode,
    ...(props.certificateMode === "manual" ? {
      certificate_path: props.certificatePath,
      key_path: props.certificateKeyPath
    } : {})
  };
  const payloads = [
    {
      name: `${serverName}丨XTLS-Reality_${form.realityPort}`,
      protocol: "vless_reality", listen: "0.0.0.0", port: Number(form.realityPort),
      enabled: form.enabled, clientName: "default", publicHostOverride: "",
      settings: {
        handshake_server: form.realityTarget.trim(), handshake_port: 443,
        server_name: form.realityTarget.trim()
      },
      outboundId: null
    },
    {
      name: `${serverName}丨Hysteria2_${form.hysteriaPort}`,
      protocol: "hysteria2", listen: "0.0.0.0", port: Number(form.hysteriaPort),
      enabled: form.enabled, clientName: "default", publicHostOverride: "",
      settings: { ...certificate }, outboundId: null
    }
  ].filter(payload => !existingProtocolSet.value.has(payload.protocol));
  if (payloads.length) emit("submit", payloads);
}
</script>

<template>
  <div class="preset-backdrop" :class="`theme-${theme}`" @click.self="emit('close')">
    <form class="preset-modal" role="dialog" aria-modal="true" aria-labelledby="common-nodes-title" @submit.prevent="submit">
      <header class="preset-header">
        <div class="preset-heading">
          <h2 id="common-nodes-title">{{ tr("一键创建常用节点", "Create Common Nodes") }}</h2>
          <p>{{ tr("一次生成 Reality 与 Hysteria2。", "Create Reality and Hysteria2 in one batch.") }}</p>
        </div>
        <button class="preset-close" type="button" :aria-label="tr('关闭', 'Close')" :title="tr('关闭', 'Close')" @click="emit('close')">
          <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12" /></svg>
        </button>
      </header>

      <div class="preset-body">
        <section class="preset-config">
          <span class="section-label">{{ tr("基础配置", "Basic") }}</span>
          <div class="preset-grid">
            <label class="preset-field">{{ tr("服务器名", "Server Name") }}<input v-model="form.serverName" placeholder="J-UI" required></label>
            <label class="preset-field">{{ tr("证书域名 / SNI", "Certificate Domain / SNI") }}<input v-model="form.certificateDomain" placeholder="node.example.com" required></label>
          </div>

          <div class="port-grid">
            <label class="preset-field">
              <span class="port-label">Reality <span class="net-tag">TCP</span><span v-if="existingProtocolSet.has('vless_reality')" class="existing-badge">{{ tr("已有", "Existing") }}</span></span>
              <input v-model.number="form.realityPort" type="number" min="1" max="65535" :disabled="existingProtocolSet.has('vless_reality')" :required="!existingProtocolSet.has('vless_reality')" :placeholder="existingProtocolSet.has('vless_reality') ? tr('已有', 'Existing') : ''">
            </label>
            <label class="preset-field">
              <span class="port-label">Hysteria2 <span class="net-tag">UDP</span><span v-if="existingProtocolSet.has('hysteria2')" class="existing-badge">{{ tr("已有", "Existing") }}</span></span>
              <input v-model.number="form.hysteriaPort" type="number" min="1" max="65535" :disabled="existingProtocolSet.has('hysteria2')" :required="!existingProtocolSet.has('hysteria2')" :placeholder="existingProtocolSet.has('hysteria2') ? tr('已有', 'Existing') : ''">
            </label>
          </div>

          <label class="preset-field">
            <span>{{ tr("Reality 伪装目标", "Reality Target") }}</span>
            <DropdownField v-model="form.realityTarget" :options="realityTargets" :theme="theme" :language="language" menu-id="common-reality-target-menu" :placeholder="defaultRealityTarget" editable required menu-placement="top" :menu-note="tr('也可以直接输入其他目标域名', 'You may also enter another target domain')" :trigger-label="tr('常用 Reality 目标', 'common Reality targets')" />
          </label>

          <div class="cert-hint">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></svg>
            <span>{{ tr("Hysteria2 使用当前域名的 Let's Encrypt 证书；演示环境自动生成校验用自签证书，正式部署不会静默生成假证书。", "Hysteria2 uses the current domain's Let's Encrypt certificate; the demo environment generates a self-signed certificate for validation only, and production never silently creates a fake certificate.") }}</span>
          </div>

          <label class="preset-toggle">
            <span class="preset-toggle-label">{{ tr("创建后立即启用全部节点", "Enable all nodes after creation") }}</span>
            <input v-model="form.enabled" type="checkbox">
          </label>
        </section>

        <aside class="preset-preview">
          <div class="preset-preview-head">
            <h3>{{ missingCount ? (language === "en" ? `${missingCount} nodes will be created` : `将创建 ${missingCount} 个节点`) : tr("常用节点已齐全", "All common nodes exist") }}</h3>
            <span class="preset-count" :class="{ complete: !missingCount }">{{ missingCount }} / 2</span>
          </div>
          <div v-for="preset in presets" :key="preset.id" class="preset-item" :class="{ skipped: preset.exists }">
            <div class="preset-item-top">
              <span class="preset-protocol">{{ preset.label }}</span>
              <span class="preset-net">{{ preset.network }}</span>
              <span class="preset-status" :class="preset.exists ? 'skip' : 'wait'">{{ preset.exists ? tr("已存在，将跳过", "Already exists; skipped") : tr("等待创建", "Pending") }}</span>
            </div>
            <strong>{{ preset.name }}</strong>
          </div>
          <p v-if="missingCount" class="preset-note rollback-note">{{ tr("任一节点失败时，J-UI 会删除本批次已经创建的节点。", "If any node fails, J-UI deletes nodes already created in this batch.") }}</p>
          <p v-else class="preset-note complete-note">{{ tr("Reality 与 Hysteria2 均已存在，无需重复创建。", "Reality and Hysteria2 already exist.") }}</p>
        </aside>
      </div>

      <footer class="preset-footer">
        <p v-if="error" class="preset-footer-note error">{{ error }}</p>
        <p v-else class="preset-footer-note">{{ tr("节点命名：服务器名丨协议名_端口", "Node naming: Server丨Protocol_Port") }}</p>
        <div class="preset-actions">
          <button class="preset-cancel" type="button" @click="emit('close')">{{ tr("取消", "Cancel") }}</button>
          <button class="deploy" type="submit" :disabled="submitting || !missingCount">{{ submitting ? tr("正在创建并校验…", "Creating and validating…") : missingCount ? (language === "en" ? `Create ${missingCount} missing nodes` : `创建 ${missingCount} 个缺失节点`) : tr("无需创建", "Nothing to create") }}</button>
        </div>
      </footer>
    </form>
  </div>
</template>

<style scoped>
.preset-backdrop {
  position: fixed;
  inset: 0;
  z-index: 85;
  display: grid;
  place-items: center;
  overflow-y: auto;
  padding: 24px;
  background: rgba(15, 23, 42, .48);
}
.preset-modal {
  width: min(760px, 100%);
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-modal);
  overflow: visible;
  color: var(--text-primary);
}
.preset-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 24px;
  border-bottom: 1px solid var(--border-subtle);
}
.preset-heading { min-width: 0; }
.preset-heading h2 { margin: 0; font-size: 16px; font-weight: 600; line-height: 1.3; color: var(--text-primary); }
.preset-heading p { margin: 4px 0 0; font-size: 12px; color: var(--text-muted); }
.preset-close {
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  padding: 0;
  border: 0;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-secondary);
  display: grid;
  place-items: center;
}
.preset-close:hover { background: var(--bg-hover); color: var(--text-primary); }
.preset-close svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 1.75; stroke-linecap: round; stroke-linejoin: round; }

.preset-body { display: grid; grid-template-columns: minmax(0, 1.3fr) 268px; align-items: stretch; }
.preset-config {
  padding: 20px 24px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}
.section-label { font-size: 12px; font-weight: 600; color: var(--text-secondary); }
.preset-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.port-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.preset-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 0;
  min-width: 0;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-secondary);
}
.port-label { display: inline-flex; align-items: center; gap: 4px; min-width: 0; white-space: nowrap; }
.net-tag {
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
  padding: 1px 4px;
  line-height: 1.4;
}
.existing-badge {
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-radius: var(--radius-pill);
  padding: 1px 6px;
  line-height: 1.4;
}
.preset-modal .preset-field input {
  width: 100%;
  min-width: 0;
  height: 34px;
  padding: 0 10px;
  font-size: 13px;
  font-weight: 400;
  font-variant-numeric: tabular-nums;
  color: var(--text-primary);
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.preset-modal .preset-field input:focus { border-color: var(--accent); }
.preset-modal .preset-field input:disabled {
  background: var(--bg-subtle);
  color: var(--text-muted);
  cursor: not-allowed;
  opacity: 1;
}
.preset-modal .preset-field input::placeholder { color: var(--text-muted); }
.preset-modal :deep(.dropdown-field input) {
  height: 34px;
  padding: 0 40px 0 10px;
  font-size: 13px;
  font-weight: 400;
  color: var(--text-primary);
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.preset-modal :deep(.dropdown-field input:focus) { border-color: var(--accent); }

.cert-hint {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-secondary);
}
.cert-hint svg {
  width: 15px;
  height: 15px;
  flex: 0 0 15px;
  margin-top: 2px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.cert-hint span { min-width: 0; }

.preset-toggle {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  cursor: pointer;
}
.preset-toggle-label { font-size: 13px; font-weight: 500; color: var(--text-primary); }
.preset-toggle input {
  width: 16px;
  height: 16px;
  min-height: 0;
  flex: 0 0 16px;
  margin: 0;
  accent-color: var(--accent);
}

.preset-preview {
  padding: 20px;
  background: var(--bg-subtle);
  border-left: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}
.preset-preview-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.preset-preview-head h3 { margin: 0; font-size: 13px; font-weight: 600; color: var(--text-primary); }
.preset-count {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}
.preset-count.complete { background: var(--ok-soft); color: var(--ok); }
.preset-item {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.preset-item.skipped { opacity: .6; }
.preset-item-top { display: flex; align-items: center; gap: 6px; min-width: 0; }
.preset-protocol { font-size: 13px; font-weight: 600; color: var(--text-primary); white-space: nowrap; }
.preset-net {
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
  padding: 1px 4px;
  line-height: 1.4;
}
.preset-status {
  margin-left: auto;
  font-size: 11px;
  font-weight: 500;
  border-radius: var(--radius-pill);
  padding: 1px 6px;
  line-height: 1.4;
  white-space: nowrap;
}
.preset-status.wait { background: var(--ok-soft); color: var(--ok); }
.preset-status.skip { background: var(--bg-subtle); color: var(--text-muted); }
.preset-item strong {
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}
.preset-note {
  margin-top: auto;
  margin-bottom: 0;
  border: 0;
  border-radius: var(--radius-md);
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.5;
}
.preset-note.rollback-note { background: var(--warn-soft); color: var(--warn-text); }
.preset-note.complete-note { background: var(--ok-soft); color: var(--ok); }

.preset-footer {
  padding: 12px 24px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-radius: 0 0 var(--radius-card) var(--radius-card);
}
.preset-footer-note { margin: 0; min-width: 0; font-size: 12px; color: var(--text-muted); }
.preset-footer-note.error { color: var(--err); }
.preset-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-shrink: 0; }
.preset-cancel {
  height: 34px;
  padding: 0 12px;
  border: 0;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
}
.preset-cancel:hover { background: var(--bg-hover); color: var(--text-primary); }
.deploy {
  height: 34px;
  padding: 0 16px;
  border: 0;
  border-radius: var(--radius-md);
  background: var(--btn-primary-bg);
  color: var(--btn-primary-text);
  font-size: 13px;
  font-weight: 500;
}
.deploy:hover { background: var(--btn-primary-hover); }
.deploy:disabled { opacity: .5; cursor: not-allowed; }

@media (max-width: 760px) {
  .preset-backdrop { padding: 12px; }
  .preset-body { grid-template-columns: minmax(0, 1fr); }
  .preset-config { padding: 16px; }
  .preset-preview { padding: 16px; border-left: 0; border-top: 1px solid var(--border-subtle); }
  .preset-header, .preset-footer { padding-left: 16px; padding-right: 16px; }
  .preset-footer { align-items: stretch; flex-direction: column; }
  .preset-actions { margin-left: 0; justify-content: flex-end; }
}
@media (max-width: 560px) {
  .preset-grid, .port-grid { grid-template-columns: minmax(0, 1fr); }
}
</style>

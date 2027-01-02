import { createApp, nextTick, type App as VueApp } from "vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App.vue";

let mountedApp: VueApp<Element> | null = null;

class FakeEventSource {
  onerror: (() => void) | null = null;
  static latest: FakeEventSource | null = null;
  private listeners = new Map<string, Array<(event: MessageEvent) => void>>();
  constructor(_url: string) { FakeEventSource.latest = this; }
  addEventListener(name: string, listener: EventListener): void {
    const list = this.listeners.get(name) ?? [];
    list.push(listener as (event: MessageEvent) => void);
    this.listeners.set(name, list);
  }
  emit(name: string, data: unknown): void {
    for (const listener of this.listeners.get(name) ?? []) {
      listener({ data: JSON.stringify(data) } as MessageEvent);
    }
  }
  close(): void {}
}

afterEach(() => {
  mountedApp?.unmount();
  mountedApp = null;
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.useRealTimers();
  window.localStorage.clear();
  window.location.hash = "";
  delete document.documentElement.dataset.theme;
});

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" }
  });
}

async function settle(): Promise<void> {
  for (let index = 0; index < 16; index++) {
    await Promise.resolve();
    await nextTick();
  }
}

function baseNode(id: number, overrides: Record<string, unknown> = {}) {
  return {
    id, name: `节点 ${id}`, protocol: "vless_reality", listen: "0.0.0.0", port: 8880 + id,
    enabled: true, status: "running", settings: {}, listenerStatus: "listening",
    publicConnectivity: "reachable", externalAddress: `203.0.149.210:${8880 + id}`, currentOutbound: "native",
    ...overrides
  };
}

function baseMonitor(id: number, overrides: Record<string, unknown> = {}) {
  return {
    id, serverId: 0, serverName: "", name: `服务 ${id}`, kind: "http",
    target: "https://shop.example.com", expectedStatus: 200, intervalSec: 60, timeoutSec: 8, enabled: true,
    lastStatus: "up", lastLatencyMs: 68, lastHttpCode: 200, certDaysLeft: 74, lastError: "",
    lastCheckedAt: 100, createdAt: "2026-12-30T00:00:00Z", updatedAt: "2026-12-30T00:00:00Z",
    ...overrides
  };
}

function createFetchStub(state: {
  nodes: ReturnType<typeof baseNode>[];
  servers: Array<Record<string, unknown>>;
  monitors: ReturnType<typeof baseMonitor>[];
  rules?: { directDomains: string[]; proxyDomains: string[]; blockQuic: boolean };
  strategy?: string;
  events?: Array<{ id: number; level: string; code: string; message: string; createdAt: string }>;
  calls?: Array<{ path: string; method: string; body?: Record<string, unknown> }>;
}) {
  const calls = state.calls ?? [];
  state.calls = calls;
  let strategy = state.strategy ?? "prefer_ipv4";
  let rules = state.rules ?? { directDomains: ["corp.cn"], proxyDomains: [] as string[], blockQuic: true };
  let trafficSettings = { resetDay: 1, billingMode: "bidirectional", quotaBytes: 1099511627776, calibrationBytes: 0 };
  let alertSettings = {
    enabled: false,
    cooldownMinutes: 10,
    telegramEnabled: false,
    telegramChatId: "",
    hasBotToken: false,
    webhookEnabled: false,
    webhookUrl: "",
    hasWebhookSecret: false,
    events: {
      monitorDown: true,
      certExpiring: true,
      serverOffline: true,
      trafficQuota: true,
      outboundFailure: true
    }
  };
  const statusPayload = () => ({
    cpuPercent: 2.4, memory: { usedBytes: 2 * 1024 ** 3, totalBytes: 8 * 1024 ** 3, percent: 25 },
    disk: { usedBytes: 10 * 1024 ** 3, totalBytes: 60 * 1024 ** 3, percent: 16.7 },
    network: {
      interface: "eth0", uploadBytesPerSecond: 1024, downloadBytesPerSecond: 2048,
      uploadTotalBytes: 1, downloadTotalBytes: 1, cycleUsedBytes: 356 * 1024 ** 3,
      cycleRxBytes: 200 * 1024 ** 3, cycleTxBytes: 156 * 1024 ** 3,
      cycleQuotaBytes: trafficSettings.quotaBytes, billingMode: trafficSettings.billingMode,
      resetDay: trafficSettings.resetDay, cycleStart: "2026-12-01"
    },
    uptimeSeconds: 123456, load: [0.09, 0.02, 0.01],
    services: { jui: "active", singBox: "active", singBoxVersion: "1.14.6", configVersion: 1, outboundStrategy: strategy },
    nodes: { total: state.nodes.length, enabled: state.nodes.filter(node => node.enabled).length, faulted: 0 },
    events: state.events ?? []
  });
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) as Record<string, unknown> : undefined;
    calls.push({ path, method, body });
    if (path.startsWith("/api/v1/subscription/preview")) {
      return json({ format: "clash", valid: true, items: 1, content: "proxies: []\nrules:\n  - DOMAIN-SUFFIX,corp.cn,DIRECT\n  - MATCH,PROXY\n" });
    }
    switch (path) {
    case "/api/v1/settings/language":
      return json({ language: "zh-CN" });
    case "/api/v1/auth/session":
      return json({ username: "admin", csrfToken: "csrf", setupRequired: false, adminPath: "manage-test", defaultCredentials: false });
    case "/api/v1/nodes":
      return json(state.nodes);
    case "/api/v1/outbounds":
      return json([]);
    case "/api/v1/system/status":
      return json(statusPayload());
    case "/api/v1/system/info":
      return json({ hostname: "test", os: "Linux", kernel: "test", arch: "amd64", ipv4: "203.0.149.210", countryCode: "SG", mockMode: true });
    case "/api/v1/subscription":
      return json({
        token: "token", autoPath: "/sub/token", base64Path: "/sub/token?format=base64", v2rayNPath: "/sub/token?format=v2rayn",
        shadowrocketPath: "/sub/token?format=shadowrocket", clashPath: "/sub/token?format=clash",
        clashGlobalPath: "/sub/token?format=clash&profile=global", singBoxPath: "/sub/token?format=singbox"
      });
    case "/api/v1/settings/public-host":
      return json({ publicHost: "203.0.149.210" });
    case "/api/v1/settings/server-name":
      return json({ serverName: "SG-原生主控" });
    case "/api/v1/settings/node-start-port":
      return json({ startPort: 8881, nextPort: 8885 });
    case "/api/v1/settings/protocol-prerequisites":
      return json({ httpsIngressEnabled: false, httpsIngressDomain: "", cloudflareTunnelEnabled: false, cloudflareTunnelDomain: "", certificateMode: "auto", certificateReady: true });
    case "/api/v1/settings/traffic":
      if (method === "PUT") {
        trafficSettings = {
          resetDay: Number(body?.resetDay) || 1,
          billingMode: String(body?.billingMode || "bidirectional"),
          quotaBytes: Number(body?.quotaBytes) || 0,
          calibrationBytes: Number(body?.calibratedUsedBytes) || 0
        };
      }
      return json(trafficSettings);
    case "/api/v1/settings/outbound-strategy":
      if (method === "PUT") strategy = String(body?.strategy || strategy);
      return json({ strategy });
    case "/api/v1/settings/subscription-rules":
      if (method === "PUT") {
        rules = {
          directDomains: (body?.directDomains as string[]) ?? [],
          proxyDomains: (body?.proxyDomains as string[]) ?? [],
          blockQuic: Boolean(body?.blockQuic)
        };
      }
      return json(rules);
    case "/api/v1/settings/alerts":
      if (method === "PUT") {
        alertSettings = {
          enabled: Boolean(body?.enabled),
          cooldownMinutes: Number(body?.cooldownMinutes) || 10,
          telegramEnabled: Boolean(body?.telegramEnabled),
          telegramChatId: String(body?.telegramChatId ?? ""),
          hasBotToken: body?.clearBotToken ? false : (Boolean(body?.telegramBotToken) || alertSettings.hasBotToken),
          webhookEnabled: Boolean(body?.webhookEnabled),
          webhookUrl: String(body?.webhookUrl ?? ""),
          hasWebhookSecret: body?.clearWebhookSecret ? false : (Boolean(body?.webhookSecret) || alertSettings.hasWebhookSecret),
          events: (body?.events as typeof alertSettings.events) ?? alertSettings.events
        };
      }
      return json(alertSettings);
    case "/api/v1/settings/alerts/test":
      return json({ results: [{ channel: "webhook", ok: true }] });
    case "/api/v1/fleet/overview":
      return json({
        local: { name: "SG-原生主控", host: "203.0.149.210", hostname: "sg", countryCode: "SG", os: "Linux", arch: "amd64", uptimeSeconds: 1 },
        servers: state.servers, monitors: state.monitors, generatedAt: 1
      });
    case "/api/v1/landing":
      return json({ enabled: true, inboundId: 1, configured: true });
    case "/api/v1/landing/script":
      return json({ script: "#!/usr/bin/env bash\necho ok\n" });
    case "/api/v1/landing/rules":
      return json({ source: "builtin", base: { rules: [{ domain: ["ai.google.dev"], domain_suffix: [], domain_regex: [] }] }, include: [], exclude: [] });
    case "/api/v1/system/logs?limit=200":
      return json({ logs: "j-ui test log line" });
    default:
      break;
    }
    if (path.startsWith("/api/v1/nodes/") && path.endsWith("/export")) {
      return json({ uri: "vless://test-node" });
    }
    if (path.startsWith("/api/v1/nodes/")) {
      const id = Number(path.split("/")[4]);
      const action = path.split("/")[5];
      if (method === "POST" && (action === "enable" || action === "disable")) {
        state.nodes = state.nodes.map(node => node.id === id ? { ...node, enabled: action === "enable" } : node);
        return json({});
      }
      if (method === "DELETE") {
        state.nodes = state.nodes.filter(node => node.id !== id);
        return new Response(null, { status: 204 });
      }
    }
    if (path.startsWith("/api/v1/fleet/monitors/") && path.endsWith("/check")) {
      const id = Number(path.split("/")[5]);
      state.monitors = state.monitors.map(monitor => monitor.id === id
        ? { ...monitor, lastStatus: "up", lastLatencyMs: 12, lastError: "", certDaysLeft: 80, lastCheckedAt: 200 }
        : monitor);
      return json(state.monitors.find(monitor => monitor.id === id));
    }
    if (path === "/api/v1/subscription/reset" && method === "POST") {
      return json({ token: "newtok" });
    }
    if (/^\/api\/v1\/fleet\/servers\/\d+\/rotate-token$/.test(path) && method === "POST") {
      return json({ agentToken: "tok_rotated_456", installCommand: "curl -fsSL https://example.com/j-ui-agent-install.sh | sudo bash -s -- --hub-url https://sg.example.com --token tok_rotated_456" });
    }
    if (path === "/api/v1/fleet/servers" && method === "POST") {
      const created = {
        id: 7, name: body?.name, role: body?.role, countryCode: body?.countryCode, host: body?.host,
        billingMode: body?.billingMode, resetDay: body?.resetDay, quotaBytes: body?.quotaBytes,
        calibrationBytes: 0, expiresAt: body?.expiresAt, notes: body?.notes, iface: "", cycleRx: 0, cycleTx: 0,
        totalRx: 0, totalTx: 0, lastSeenAt: 0, state: "waiting", online: false, cycleUsedBytes: 0,
        resetDaysLeft: 20, createdAt: "2026-12-30T00:00:00Z", updatedAt: "2026-12-30T00:00:00Z"
      };
      state.servers = [...state.servers, created];
      return json({ server: created, agentToken: "tok_once_123", installCommand: "curl -fsSL https://example.com/j-ui-agent-install.sh | sudo bash -s -- --hub-url https://sg.example.com --token tok_once_123" }, 201);
    }
    if (/^\/api\/v1\/fleet\/servers\/\d+$/.test(path) && method === "DELETE") {
      const id = Number(path.split("/")[5]);
      state.servers = state.servers.filter(server => server.id !== id);
      return new Response(null, { status: 204 });
    }
    if (path.startsWith("/api/v1/fleet/servers/") && method === "PUT") {
      const id = Number(path.split("/")[5]);
      state.servers = state.servers.map(server => server.id === id ? { ...server, ...body, calibrationBytes: body?.calibratedUsedBytes ?? server.calibrationBytes } : server);
      return json({ server: state.servers.find(server => server.id === id) });
    }
    if (/^\/api\/v1\/fleet\/monitors\/\d+$/.test(path) && method === "DELETE") {
      const id = Number(path.split("/")[5]);
      state.monitors = state.monitors.filter(monitor => monitor.id !== id);
      return new Response(null, { status: 204 });
    }
    if (/^\/api\/v1\/fleet\/monitors\/\d+$/.test(path) && method === "PUT") {
      const id = Number(path.split("/")[5]);
      state.monitors = state.monitors.map(monitor => monitor.id === id ? { ...monitor, ...body } : monitor);
      return json(state.monitors.find(monitor => monitor.id === id));
    }
    if (path === "/api/v1/fleet/monitors" && method === "POST") {
      const created = baseMonitor(9, {
        serverId: Number(body?.serverId) || 0, name: String(body?.name), kind: String(body?.kind), target: String(body?.target),
        lastStatus: "unknown", lastCheckedAt: 0, lastLatencyMs: 0, lastHttpCode: 0, certDaysLeft: -1, lastError: ""
      });
      state.monitors = [...state.monitors, created];
      return json(created, 201);
    }
    throw new Error(`unexpected fetch: ${method} ${path}`);
  }));
  return { calls, getStrategy: () => strategy, getRules: () => rules };
}

async function mountApp() {
  const root = document.createElement("div");
  document.body.append(root);
  mountedApp = createApp(App);
  mountedApp.mount(root);
  await settle();
  return root;
}

function buttonByText(root: ParentNode, text: string): HTMLButtonElement {
  const button = Array.from(root.querySelectorAll<HTMLButtonElement>("button")).find(item => item.textContent?.includes(text));
  if (!button) throw new Error(`button not found: ${text}`);
  return button;
}

function byAria(root: ParentNode, label: string): HTMLButtonElement {
  const button = root.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);
  if (!button) throw new Error(`aria button not found: ${label}`);
  return button;
}

function setInput(input: HTMLInputElement | HTMLTextAreaElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

describe("J-UI single-page 3-column console", () => {
  it("renders the unified minimal login card", async () => {
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = String(input);
      if (path === "/api/v1/settings/language") return json({ language: "en" });
      if (path === "/api/v1/auth/session") return json({ code: "unauthenticated", message: "Unauthorized" }, 401);
      throw new Error(`unexpected fetch: ${path}`);
    }));
    const root = await mountApp();
    const card = root.querySelector(".auth-card");
    expect(card?.querySelector(".brand-mark")?.textContent).toBe("J");
    expect(card?.querySelector("h2")?.textContent).toBe("Sign in");
    expect(card?.querySelector(".auth-submit")?.textContent).toBe("Sign in");
    expect(root.querySelector(".auth-copy")).toBeNull();
  });

  it("renders three full-height columns in place with no drawers or hash routes, and drives traffic, subscription, modals and nodes", async () => {
    vi.stubGlobal("EventSource", FakeEventSource);
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal("navigator", { ...window.navigator, clipboard: { writeText } });
    const state = {
      nodes: [baseNode(1), baseNode(2), baseNode(3), baseNode(4, { outboundId: 9 })],
      servers: [{
        id: 5, name: "Tokyo Edge", role: "Web Edge", countryCode: "AU", host: "203.0.113.10", billingMode: "bidirectional",
        resetDay: 1, quotaBytes: 3072 * 1024 ** 3, calibrationBytes: 0, expiresAt: "2027-06-30", notes: "", iface: "ens5",
        cycleRx: 100, cycleTx: 50, totalRx: 100, totalTx: 50, lastSeenAt: 1, state: "online", online: true, cycleUsedBytes: 150,
        daysUntilExpiry: 181, resetDaysLeft: 20, createdAt: "", updatedAt: "",
        runtime: { os: "Ubuntu", arch: "arm64", uptimeSeconds: 3600, cpuPercent: 8, memory: { usedBytes: 1, totalBytes: 2, percent: 50 }, disk: { usedBytes: 1, totalBytes: 2, percent: 50 }, rxBytesPerSecond: 1024, txBytesPerSecond: 512, reportedAt: 1 }
      }],
      monitors: [
        baseMonitor(1, { name: "Web API", lastStatus: "down", lastError: "请求超时", lastLatencyMs: 8000 }),
        baseMonitor(2, { name: "Miniflux", kind: "systemd", target: "miniflux.service", certDaysLeft: 74, lastLatencyMs: 12 })
      ],
      events: [{ id: 1, level: "warn", code: "test_event", message: "测试运行动态告警", createdAt: new Date().toISOString() }],
      calls: [] as Array<{ path: string; method: string; body?: Record<string, unknown> }>
    };
    createFetchStub(state);
    const root = await mountApp();

    // No drawer, no secondary navigation, no hash routing
    expect(root.querySelector(".drawer, .drawer-backdrop, [data-drawer], .summary-row, .deck-row, .app-sidebar")).toBeNull();
    expect(window.location.hash).toBe("");

    // 46px topbar: identity + privacy mask + 4 compact metrics + icon-only ops
    expect(root.querySelector(".topbar .server-name")?.textContent).toBe("SG-原生主控");
    expect(root.querySelectorAll(".top-metrics .metric-seg")).toHaveLength(5);
    expect(root.querySelector(".top-metrics")?.textContent).toContain("CPU");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("2%");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("25%");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("17%");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("↓ 2.0 KB/s");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("↑ 1.0 KB/s");
    expect(root.querySelector(".top-metrics")?.textContent).toContain("1天 10小时");
    expect(root.querySelectorAll(".top-ops [data-op]")).toHaveLength(4);
    const address = root.querySelector("[data-testid='public-address']");
    expect(address?.classList.contains("masked")).toBe(true);
    byAria(root, "显示 IP 地址").click();
    await nextTick();
    expect(address?.classList.contains("masked")).toBe(false);

    // Locked 3-row 12-column grid: 7 direct cards, zero stack-column wrappers
    expect(root.querySelectorAll(".dashboard-grid > .card")).toHaveLength(7);
    expect(root.querySelectorAll(".stack-column")).toHaveLength(0);
    expect(Array.from(root.querySelectorAll("[data-card]")).map(card => card.getAttribute("data-card")))
      .toEqual(["traffic-subscription", "my-nodes", "servers", "heartbeats", "routing", "network-trend", "activity"]);
    expect(root.querySelector("[data-testid='nodes-footer']")?.textContent).toContain("Reality");
    expect(root.querySelector("[data-testid='nodes-footer']")?.textContent).toContain("共 4 个");
    expect(root.querySelector("[data-testid='monitors-footer']")?.textContent).toContain("共 2 项");
    expect(root.querySelector("[data-testid='monitors-footer']")?.textContent).toContain("均延 12 ms");

    // Live network trend SVG + IO split + fleet footer
    const trendCard = root.querySelector("[data-card='network-trend']")!;
    expect(trendCard.querySelector(".net-sparkline")?.getAttribute("viewBox")).toBe("0 0 360 72");
    expect(trendCard.querySelector(".net-grid")?.querySelectorAll("line")).toHaveLength(4);
    expect(trendCard.querySelector(".net-line-down")?.getAttribute("d")).toContain("M ");
    expect(trendCard.querySelector(".net-line-up")?.getAttribute("d")).toContain("M ");
    expect(trendCard.querySelector(".net-area-down")?.getAttribute("d")).toContain("Z");
    expect(trendCard.querySelectorAll(".net-sparkline circle")).toHaveLength(2);
    expect(trendCard.querySelector(".io-split")?.textContent).toContain("入站");
    expect(trendCard.querySelector(".io-split")?.textContent).toContain("出站");
    expect(trendCard.querySelector(".io-split")?.textContent).toContain("累计");
    expect(trendCard.querySelector(".io-fill.rx")).not.toBeNull();
    expect(trendCard.querySelector(".io-fill.tx")).not.toBeNull();
    const fleetFooter = root.querySelector("[data-testid='fleet-footer']")!;
    expect(fleetFooter.textContent).toContain("合计 2 台");
    expect(fleetFooter.textContent).toContain("最近到期 181 天");
    expect(fleetFooter.querySelector(".net-down")?.textContent).toContain("↓");
    expect(fleetFooter.querySelector(".net-up")?.textContent).toContain("↑");

    // Traffic ring + summary
    const trafficCard = root.querySelector("[data-card='traffic-subscription']")!;
    expect(trafficCard.querySelector(".flow-ring .ring-fill")?.getAttribute("stroke-dasharray")).toContain("34.");
    expect(trafficCard.querySelector(".ring-label")?.textContent).toBe("35%");
    expect(trafficCard.textContent).toContain("356.0 GB");
    expect(trafficCard.textContent).toContain("/ 1.0 TB");
    expect(trafficCard.textContent).toContain("每月 1 日重置");
    expect(trafficCard.querySelector("[data-op='calibrate']")).not.toBeNull();

    // Subscription pills (6) + auto default copy + clash/global copy + QR modal + YAML preview modal + reset token
    const pills = trafficCard.querySelectorAll("[data-subscribe-choice]");
    expect(pills).toHaveLength(6);
    expect(Array.from(pills).map(pill => pill.textContent?.trim())).toEqual(["自动", "Clash", "全局", "小火箭", "v2rayN", "sing-box"]);
    buttonByText(trafficCard, "复制订阅").click();
    await settle();
    expect(writeText).toHaveBeenCalledWith(expect.stringMatching(/\/sub\/token$/));
    (trafficCard.querySelector("[data-subscribe-choice='clash-split']") as HTMLButtonElement).click();
    await nextTick();
    writeText.mockClear();
    buttonByText(trafficCard, "复制订阅").click();
    await settle();
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("format=clash"));
    (trafficCard.querySelector("[data-subscribe-choice='clash-global']") as HTMLButtonElement).click();
    await nextTick();
    writeText.mockClear();
    buttonByText(trafficCard, "复制订阅").click();
    await settle();
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("profile=global"));

    (trafficCard.querySelector("[data-op='qr']") as HTMLButtonElement).click();
    await settle();
    expect(root.querySelector(".modal-qr .qr-code-surface svg")).not.toBeNull();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await nextTick();
    expect(root.querySelector(".modal-qr")).toBeNull();
    expect(window.location.hash).toBe("");

    (trafficCard.querySelector("[data-op='preview']") as HTMLButtonElement).click();
    await settle();
    expect(root.querySelector(".preview-modal .preview-yaml")?.textContent).toContain("DOMAIN-SUFFIX,corp.cn,DIRECT");
    (root.querySelector(".preview-modal .modal-head button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();
    expect(root.querySelector(".preview-modal")).toBeNull();
    // backdrop close
    (trafficCard.querySelector("[data-op='qr']") as HTMLButtonElement).click();
    await settle();
    (root.querySelector(".modal-backdrop") as HTMLElement).dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await nextTick();
    expect(root.querySelector(".modal-qr")).toBeNull();

    const confirmSpy = vi.fn(() => true);
    vi.stubGlobal("confirm", confirmSpy);
    (trafficCard.querySelector("[data-op='reset-token']") as HTMLButtonElement).click();
    await settle();
    expect(confirmSpy).toHaveBeenCalled();
    expect(state.calls.some(call => call.path === "/api/v1/subscription/reset" && call.method === "POST")).toBe(true);

    // Nodes: all rows visible in place with switch, copy, edit, delete
    const nodesCard = root.querySelector("[data-card='my-nodes']")!;
    const nodeRows = nodesCard.querySelectorAll(".node-row");
    expect(nodeRows).toHaveLength(4);
    expect(nodeRows[3].querySelector(".node-exit-dot")).not.toBeNull();
    expect(nodesCard.textContent).toContain("4 / 4");
    expect(nodesCard.querySelectorAll(".node-row .btn-icon")).toHaveLength(12);
    const firstSwitch = nodesCard.querySelector<HTMLButtonElement>("[role='switch']")!;
    firstSwitch.click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/nodes/1/disable" && call.method === "POST")).toBe(true);
    expect(nodesCard.querySelector<HTMLButtonElement>("[role='switch']")?.getAttribute("aria-checked")).toBe("false");
    writeText.mockClear();
    byAria(nodesCard, "复制节点 节点 1").click();
    await settle();
    expect(writeText).toHaveBeenCalledWith("vless://test-node");
    expect(root.querySelector(".toast-stack .alert.success")?.textContent).toContain("节点链接已复制");
    byAria(nodesCard, "删除节点 节点 4").click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/nodes/4" && call.method === "DELETE")).toBe(true);
    expect(nodesCard.querySelectorAll(".node-row")).toHaveLength(3);

    // Activity: real event first, supplemented by real status/env rows to 3; log icon opens logs modal
    const activityCard = root.querySelector("[data-card='activity']")!;
    const activityRows = activityCard.querySelectorAll(".activity-row");
    expect(activityRows).toHaveLength(3);
    expect(activityRows[0].textContent).toContain("测试运行动态告警");
    expect(activityRows[0].querySelector(".activity-dot.warn")).not.toBeNull();
    expect(activityCard.textContent).toContain("核心服务 · sing-box 运行中 · 配置 #1");
    expect(activityCard.textContent).toContain("主机环境 · Linux · amd64");
    expect(activityCard.querySelector(".activity-version")?.textContent).toContain("sing-box v1.14.6");
    expect(activityCard.querySelector("[data-op='logs']")).not.toBeNull();

    // Fleet: local + remote blocks, each with 3 mini metrics
    const serversCard = root.querySelector("[data-card='servers']")!;
    const serverBlocks = serversCard.querySelectorAll(".fleet-row");
    expect(serverBlocks).toHaveLength(2);
    expect(serverBlocks[1].querySelectorAll(".mini-metric")).toHaveLength(3);
    expect(serversCard.textContent).toContain("Tokyo Edge");
    expect(serversCard.textContent).toContain("剩 181 天");

    // Heartbeats: abnormal first with error background; instant check; recheck all
    const monitorsCard = root.querySelector("[data-card='heartbeats']")!;
    const monitorRows = monitorsCard.querySelectorAll(".monitor-row");
    expect(monitorRows).toHaveLength(2);
    expect(monitorRows[0].textContent).toContain("Web API");
    expect(monitorRows[0].classList.contains("is-down")).toBe(true);
    expect(monitorRows[0].querySelector(".monitor-meta")?.getAttribute("title")).toContain("请求超时");
    expect(monitorRows[0].querySelector(".monitor-meta")?.textContent).toContain("检测失败");
    expect(monitorRows[1].textContent).toContain("12 ms");
    expect(monitorRows[1].querySelector(".monitor-meta")?.textContent).toContain("证 74天");
    expect(monitorRows[1].querySelector(".monitor-meta")?.getAttribute("title")).toContain("证书剩 74 天");
    (monitorRows[0].querySelector("button[title='立即检测']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/fleet/monitors/1/check" && call.method === "POST")).toBe(true);
    expect(monitorsCard.querySelectorAll(".monitor-row")[0].textContent).toContain("12 ms");
    (monitorsCard.querySelector("[data-op='recheck-all']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.filter(call => call.path.endsWith("/check") && call.method === "POST").length).toBeGreaterThanOrEqual(3);

    // Theme toggle
    byAria(root, "切换为夜间模式").click();
    await nextTick();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });

  it("switches routing tabs in place and supports rules, residential exits, landing, calibrate, settings and logs modals, plus server/monitor CRUD modals", async () => {
    vi.stubGlobal("EventSource", FakeEventSource);
    const confirmSpy = vi.fn(() => true);
    vi.stubGlobal("confirm", confirmSpy);
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal("navigator", { ...window.navigator, clipboard: { writeText } });
    const state = {
      nodes: [baseNode(1)],
      servers: [] as Array<Record<string, unknown>>,
      monitors: [] as ReturnType<typeof baseMonitor>[],
      calls: [] as Array<{ path: string; method: string; body?: Record<string, unknown> }>
    };
    const stub = createFetchStub(state);
    const root = await mountApp();

    // Activity falls back to real status/env rows when no backend events exist
    const fallbackActivity = root.querySelector("[data-card='activity']")!;
    expect(fallbackActivity.querySelectorAll(".activity-row")).toHaveLength(3);
    expect(fallbackActivity.textContent).toContain("核心服务 · sing-box 运行中 · 配置 #1");
    expect(fallbackActivity.textContent).toContain("主机环境 · Linux · amd64 · 网卡 eth0");
    expect(fallbackActivity.textContent).toContain("出站策略 · 优先 IPv4");

    // Right column routing tabs live inside the card: 3 tabs, default rules
    const routingCard = root.querySelector("[data-card='routing']")!;
    expect(routingCard.querySelectorAll(".routing-tabs [role='tab']")).toHaveLength(3);
    expect(routingCard.querySelector("[data-routing-tab='rules']")?.classList.contains("active")).toBe(true);
    expect(window.location.hash).toBe("");

    // 3-segment outbound selector: active highlight moves and persists via API
    const segButtons = routingCard.querySelectorAll<HTMLButtonElement>(".outbound-segmented [data-strategy]");
    expect(segButtons).toHaveLength(3);
    expect(routingCard.querySelector("[data-strategy='prefer_ipv4']")?.getAttribute("aria-pressed")).toBe("true");
    expect(routingCard.querySelector("[data-strategy='ipv4_only']")?.classList.contains("active")).toBe(false);
    (routingCard.querySelector("[data-strategy='ipv4_only']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/settings/outbound-strategy" && call.method === "PUT" && call.body?.strategy === "ipv4_only")).toBe(true);
    expect(routingCard.querySelector("[data-strategy='ipv4_only']")?.classList.contains("active")).toBe(true);
    expect(routingCard.querySelector("[data-strategy='prefer_ipv4']")?.classList.contains("active")).toBe(false);

    // QUIC switch in place
    const quicSwitch = routingCard.querySelector<HTMLButtonElement>("[data-op='quic-switch']")!;
    expect(quicSwitch.getAttribute("aria-checked")).toBe("true");
    quicSwitch.click();
    await settle();
    expect(stub.getRules().blockQuic).toBe(false);
    expect(quicSwitch.getAttribute("aria-checked")).toBe("false");

    // Domain add direct/proxy + chip delete
    const input = root.querySelector<HTMLInputElement>("#quick-domain-input")!;
    setInput(input, "claude.ai");
    buttonByText(routingCard, "代理").click();
    await settle();
    expect(stub.getRules().proxyDomains).toContain("claude.ai");
    expect(routingCard.querySelector(".rule-chip.proxy")?.textContent).toContain("claude.ai");
    setInput(input, "jd.com");
    buttonByText(routingCard, "直连").click();
    await settle();
    expect(stub.getRules().directDomains).toContain("jd.com");
    expect(routingCard.querySelector(".rules-list")?.textContent).toContain("jd.com");
    byAria(routingCard, "移除 jd.com").click();
    await settle();
    expect(stub.getRules().directDomains).not.toContain("jd.com");

    // Bulk edit modal (multi-line textareas)
    (routingCard.querySelector("[data-op='bulk-rules']") as HTMLButtonElement).click();
    await nextTick();
    const bulkModal = root.querySelector(".modal")!;
    expect(bulkModal.textContent).toContain("批量编辑分流规则");
    const areas = bulkModal.querySelectorAll<HTMLTextAreaElement>("textarea");
    expect(areas).toHaveLength(2);
    expect(areas[0].value).toContain("corp.cn");
    setInput(areas[0], "corp.cn\nmybank.cn");
    buttonByText(bulkModal, "保存规则").click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/settings/subscription-rules" && call.method === "PUT" && (call.body?.directDomains as string[])?.includes("mybank.cn"))).toBe(true);
    expect(root.querySelector(".modal")).toBeNull();

    // Residential exits tab: compact list + button opening modal
    (routingCard.querySelector("[data-routing-tab='proxy']") as HTMLButtonElement).click();
    await nextTick();
    expect(routingCard.querySelector("[data-routing-tab='proxy']")?.getAttribute("aria-selected")).toBe("true");
    expect(routingCard.querySelector(".proxy-view")).not.toBeNull();
    (routingCard.querySelector("[data-op='add-residential']") as HTMLButtonElement).click();
    await nextTick();
    const resModal = root.querySelector(".residential-modal")!;
    expect(resModal).not.toBeNull();
    expect(resModal.querySelector(".proxy-form")).not.toBeNull();
    expect(resModal.querySelectorAll(".proxy-form-grid input")).toHaveLength(5);
    expect(resModal.querySelector(".proxy-form-grid .field-wide")).not.toBeNull();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await nextTick();
    expect(root.querySelector(".residential-modal")).toBeNull();

    // AI landing tab
    (routingCard.querySelector("[data-routing-tab='landing']") as HTMLButtonElement).click();
    await settle();
    expect(routingCard.querySelector(".landing-view #landing-section .landing-panel")?.textContent).toContain("AI 分流：已启用");
    expect(window.location.hash).toBe("");

    // Calibrate modal (local) opens from traffic card icon and saves
    (root.querySelector("[data-card='traffic-subscription'] [data-op='calibrate']") as HTMLButtonElement).click();
    await settle();
    expect(root.querySelector(".modal[aria-label='校准本月流量配额']")).not.toBeNull();
    (root.querySelector(".modal .calibrate-form") as HTMLFormElement).dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/settings/traffic" && call.method === "PUT")).toBe(true);
    expect(root.querySelector(".modal")).toBeNull();

    // Settings modal: 5 category tabs including alerts save & test
    (root.querySelector(".top-ops [data-op='settings']") as HTMLButtonElement).click();
    await settle();
    const settingsModal = root.querySelector(".settings-modal")!;
    expect(settingsModal.querySelectorAll(".settings-nav [role='tab']")).toHaveLength(5);
    expect(Array.from(settingsModal.querySelectorAll(".settings-nav [role='tab']")).map(tab => tab.textContent?.trim())).toEqual(["基础信息", "流量与出站", "协议与安全", "告警通知", "运维与更新"]);
    expect(settingsModal.querySelector("[data-pane='basic']")?.textContent).toContain("服务器名称");
    (settingsModal.querySelector(".settings-nav [data-category='traffic']") as HTMLButtonElement).click();
    await nextTick();
    expect(settingsModal.querySelector("[data-pane='traffic']")?.textContent).toContain("原生出站 IP 策略");
    (settingsModal.querySelector(".settings-nav [data-category='alerts']") as HTMLButtonElement).click();
    await nextTick();
    const alertsPane = settingsModal.querySelector("[data-pane='alerts']")!;
    expect(alertsPane.textContent).toContain("Telegram Bot");
    expect(alertsPane.textContent).toContain("Webhook");
    const alertCheckboxes = alertsPane.querySelectorAll<HTMLInputElement>("input[type='checkbox']");
    alertCheckboxes[0].checked = true;
    alertCheckboxes[0].dispatchEvent(new Event("change", { bubbles: true }));
    const webhookCheckbox = alertsPane.querySelectorAll<HTMLInputElement>(".alerts-channel-head input[type='checkbox']")[1];
    webhookCheckbox.checked = true;
    webhookCheckbox.dispatchEvent(new Event("change", { bubbles: true }));
    const webhookUrlInput = alertsPane.querySelector<HTMLInputElement>("input[type='url']")!;
    setInput(webhookUrlInput, "https://hooks.example.com/j-ui");
    (alertsPane.querySelector("[data-op='save-alerts']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/settings/alerts" && call.method === "PUT" && call.body?.webhookUrl === "https://hooks.example.com/j-ui")).toBe(true);
    (alertsPane.querySelector("[data-op='test-alerts']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/settings/alerts/test" && call.method === "POST")).toBe(true);
    (settingsModal.querySelector(".settings-nav [data-category='ops']") as HTMLButtonElement).click();
    await nextTick();
    expect(settingsModal.querySelector("[data-pane='ops']")?.textContent).toContain("下载备份");
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await nextTick();
    expect(root.querySelector(".settings-modal")).toBeNull();

    // Logs modal
    (root.querySelector(".top-ops [data-op='logs']") as HTMLButtonElement).click();
    await settle();
    expect(root.querySelector(".logs-modal .logs-output")?.textContent).toContain("j-ui test log line");
    (root.querySelector(".logs-modal .modal-head button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();
    expect(root.querySelector(".logs-modal")).toBeNull();

    // Add server modal -> create -> one-click install command modal
    const serversCard = root.querySelector("[data-card='servers']")!;
    (serversCard.querySelector("[data-op='add-server']") as HTMLButtonElement).click();
    await nextTick();
    const serverModal = root.querySelector(".modal")!;
    expect(serverModal.textContent).toContain("添加服务器");
    const nameInput = Array.from(serverModal.querySelectorAll("label")).find(label => label.textContent?.includes("名称"))?.parentElement?.querySelector("input")!;
    setInput(nameInput, "edge-tokyo");
    buttonByText(serverModal, "保存服务器").click();
    await settle();
    const installModal = root.querySelector(".fleet-install-modal")!;
    expect(installModal.querySelector("[data-testid='fleet-install-command']")?.textContent).toContain("--token tok_once_123");
    writeText.mockClear();
    buttonByText(installModal, "复制命令").click();
    await settle();
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("--token tok_once_123"));
    (installModal.querySelector("button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();
    expect(root.querySelector(".fleet-install-modal")).toBeNull();
    expect(serversCard.querySelectorAll(".fleet-row")).toHaveLength(2);
    expect(serversCard.textContent).toContain("edge-tokyo");

    // Remote server actions: install command (cached), calibrate target, edit + reset token, delete
    byAria(serversCard, "安装命令 edge-tokyo").click();
    await settle();
    expect(root.querySelector(".fleet-install-modal [data-testid='fleet-install-command']")?.textContent).toContain("--token tok_once_123");
    (root.querySelector(".fleet-install-modal button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();

    (root.querySelector("[data-card='traffic-subscription'] [data-op='calibrate']") as HTMLButtonElement).click();
    await settle();
    const calSelect = root.querySelector<HTMLSelectElement>(".modal[aria-label='校准本月流量配额'] select")!;
    calSelect.value = "7";
    calSelect.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    (root.querySelector(".modal .calibrate-form") as HTMLFormElement).dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/fleet/servers/7" && call.method === "PUT")).toBe(true);
    expect(root.querySelector(".modal")).toBeNull();

    byAria(serversCard, "编辑服务器 edge-tokyo").click();
    await nextTick();
    const editModal = root.querySelector(".modal")!;
    expect(editModal.textContent).toContain("编辑服务器");
    buttonByText(editModal, "重置 Agent Token").click();
    await settle();
    expect(root.querySelector(".fleet-install-modal [data-testid='fleet-install-command']")?.textContent).toContain("--token tok_rotated_456");
    (root.querySelector(".fleet-install-modal button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();
    expect(root.querySelector(".modal")).toBeNull();

    byAria(serversCard, "删除服务器 edge-tokyo").click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/fleet/servers/7" && call.method === "DELETE")).toBe(true);
    expect(serversCard.querySelectorAll(".fleet-row")).toHaveLength(1);

    // Add monitor modal -> created row -> edit -> delete; remote target list gone so use local
    const monitorsCard = root.querySelector("[data-card='heartbeats']")!;
    (monitorsCard.querySelector("[data-op='add-monitor']") as HTMLButtonElement).click();
    await nextTick();
    const monitorModal = root.querySelector(".modal")!;
    expect(monitorModal.textContent).toContain("添加业务监控");
    const monitorName = Array.from(monitorModal.querySelectorAll("label")).find(label => label.textContent?.includes("名称"))?.parentElement?.querySelector("input")!;
    const monitorTarget = Array.from(monitorModal.querySelectorAll("label")).filter(label => label.textContent?.trim() === "目标")[0]?.parentElement?.querySelector("input")!;
    setInput(monitorName, "Web API");
    setInput(monitorTarget, "https://shop.example.com");
    buttonByText(monitorModal, "保存业务监控").click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/fleet/monitors" && call.method === "POST")).toBe(true);
    expect(root.querySelector(".modal")).toBeNull();
    expect(monitorsCard.querySelectorAll(".monitor-row")).toHaveLength(1);
    const createdRow = monitorsCard.querySelector(".monitor-row")!;
    (createdRow.querySelector("button[title='编辑监控']") as HTMLButtonElement).click();
    await nextTick();
    expect(root.querySelector(".modal")?.textContent).toContain("编辑业务监控");
    buttonByText(root.querySelector(".modal")!, "取消").click();
    await nextTick();
    await new Promise(resolve => setTimeout(resolve, 0));
    (monitorsCard.querySelector(".monitor-row button[title='删除监控']") as HTMLButtonElement).click();
    await settle();
    expect(state.calls.some(call => call.path === "/api/v1/fleet/monitors/9" && call.method === "DELETE")).toBe(true);
    expect(monitorsCard.querySelectorAll(".monitor-row")).toHaveLength(0);
  });

  it("hydrates dashboard in 1 request via /api/v1/bootstrap and shows VPS detail modal with provider website link", async () => {
    const calls: Array<{ path: string; method: string; body?: Record<string, unknown> }> = [];
    let localMeta = {
      name: "SG-Hub", host: "sg.example.com", hostname: "sg-node", countryCode: "SG",
      provider: "ExampleCloud", providerUrl: "https://cloud.example.com/client",
      expiresAt: "2027-06-30", daysUntilExpiry: 179, notes: "Primary Hub",
      os: "Ubuntu 24.04 LTS", kernel: "6.8.0", arch: "amd64",
      cpuModel: "AMD EPYC 7763", cpuCores: 1, virtualization: "kvm",
      ipv4: "203.0.113.10", ipv6: "", uptimeSeconds: 86400
    };
    const remoteServer = {
      id: 42, name: "edge-sydney", role: "Edge", countryCode: "AU", host: "198.51.100.20",
      provider: "AWS Lightsail", providerUrl: "https://lightsail.aws.amazon.com/ls/webapp/home/instances",
      billingMode: "bidirectional", resetDay: 1, quotaBytes: 3 * 1024 ** 4, calibrationBytes: 0,
      expiresAt: "2027-06-30", notes: "Edge Node", iface: "ens5",
      cycleRx: 4 * 1024 ** 3, cycleTx: 3 * 1024 ** 3, totalRx: 4 * 1024 ** 3, totalTx: 3 * 1024 ** 3,
      lastSeenAt: 1798880000, state: "online", online: true,
      cycleUsedBytes: 7 * 1024 ** 3, daysUntilExpiry: 179, resetDaysLeft: 29,
      createdAt: "2027-01-01T00:00:00Z", updatedAt: "2027-01-02T00:00:00Z",
      runtime: {
        hostname: "edge-sydney-01", os: "Ubuntu 24.04 LTS", arch: "amd64", kernel: "6.8.0-1024-aws",
        cpuModel: "Intel(R) Xeon(R) Platinum 8259CL CPU @ 2.50GHz", cpuCores: 2, virtualization: "aws-ec2",
        ipv4: "198.51.100.20", ipv6: "", agentVersion: "2.1.0", uptimeSeconds: 172800, cpuPercent: 1.5,
        load: [0.05, 0.04, 0.01],
        memory: { usedBytes: 512 * 1024 ** 2, totalBytes: 2 * 1024 ** 3, percent: 25 },
        disk: { usedBytes: 4 * 1024 ** 3, totalBytes: 60 * 1024 ** 3, percent: 6.7 },
        interface: "ens5", rxBytesPerSecond: 1024, txBytesPerSecond: 512,
        systemdUnits: { "nginx.service": "active" }, reportedAt: 1798880000
      }
    };

    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(String(init.body)) as Record<string, unknown> : undefined;
      calls.push({ path, method, body });
      if (path === "/api/v1/bootstrap" && method === "GET") {
        return json({
          language: "zh-CN",
          authenticated: true,
          session: { username: "admin", csrfToken: "csrf-boot", setupRequired: false, adminPath: "manage-test", defaultCredentials: false },
          dashboard: {
            nodes: [baseNode(1)],
            outbounds: [],
            status: {
              cpuPercent: 3, memory: { usedBytes: 160 * 1024 ** 2, totalBytes: 469 * 1024 ** 2, percent: 34 },
              disk: { usedBytes: 4 * 1024 ** 3, totalBytes: 10 * 1024 ** 3, percent: 40 },
              network: { interface: "eth0", uploadBytesPerSecond: 512, downloadBytesPerSecond: 1024, uploadTotalBytes: 1024, downloadTotalBytes: 2048, cycleUsedBytes: 10 * 1024 ** 3, cycleQuotaBytes: 1024 ** 4, resetDay: 1, billingMode: "bidirectional" },
              uptimeSeconds: 86400, load: [0.02, 0.01, 0.0],
              services: { jui: "active", singBox: "active", singBoxVersion: "1.14.6", configVersion: 1, outboundStrategy: "prefer_ipv4" },
              nodes: { total: 1, enabled: 1, faulted: 0 }, events: []
            },
            subscription: {
              token: "tok", autoPath: "/sub/tok", base64Path: "/sub/tok?format=base64",
              v2rayNPath: "/sub/tok?format=v2rayn", shadowrocketPath: "/sub/tok?format=shadowrocket",
              clashPath: "/sub/tok?format=clash", clashGlobalPath: "/sub/tok?format=clash&profile=global",
              singBoxPath: "/sub/tok?format=singbox"
            },
            systemInfo: { hostname: "sg-node", os: "Ubuntu 24.04 LTS", kernel: "6.8.0", arch: "amd64", cpuModel: "AMD EPYC 7763", cpuCores: 1, virtualization: "kvm", ipv4: "203.0.113.10", countryCode: "SG", mockMode: true },
            serverName: "SG-Hub",
            publicHost: "sg.example.com",
            nodePortSettings: { startPort: 8881, nextPort: 8882 },
            protocolPrerequisites: { httpsIngressEnabled: false, httpsIngressDomain: "", cloudflareTunnelEnabled: false, cloudflareTunnelDomain: "", certificateMode: "auto", certificateReady: false },
            trafficSettings: { resetDay: 1, billingMode: "bidirectional", quotaBytes: 1024 ** 4, calibrationBytes: 0 },
            outboundStrategy: "prefer_ipv4",
            subscriptionRules: { directDomains: [], proxyDomains: [], blockQuic: true },
            fleetOverview: { local: localMeta, servers: [remoteServer], monitors: [], generatedAt: 1798880000 },
            landing: { enabled: false }
          }
        });
      }
      if (path === "/api/v1/fleet/local" && method === "PUT") {
        localMeta = { ...localMeta, provider: String(body?.provider ?? ""), providerUrl: String(body?.providerUrl ?? ""), expiresAt: String(body?.expiresAt ?? ""), notes: String(body?.notes ?? "") };
        return json({ local: localMeta });
      }
      return json({ code: "not_found", message: "not found" }, 404);
    }));

    const root = document.createElement("div");
    document.body.appendChild(root);
    mountedApp = createApp(App);
    mountedApp.mount(root);
    await settle();

    // Only 1 HTTP request on initial page load!
    expect(calls.map(c => c.path)).toEqual(["/api/v1/bootstrap"]);

    // Click remote server row -> opens VPS detail modal with hardware specs + provider direct link.
    const remoteTrigger = root.querySelector<HTMLButtonElement>("[data-server='42'] [data-op='server-detail']")!;
    remoteTrigger.click();
    await nextTick();
    const detailModal = root.querySelector("[data-testid='server-detail-modal']")!;
    expect(detailModal).not.toBeNull();
    expect(detailModal.textContent).toContain("AWS Lightsail");
    expect(detailModal.textContent).toContain("Intel(R) Xeon(R) Platinum 8259CL");
    expect(detailModal.textContent).toContain("2 vCPU");
    expect(detailModal.textContent).toContain("aws-ec2");
    expect(detailModal.textContent).toContain("nginx.service");
    const link = detailModal.querySelector<HTMLAnchorElement>("[data-testid='server-provider-link']")!;
    expect(link.getAttribute("href")).toBe("https://lightsail.aws.amazon.com/ls/webapp/home/instances");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");

    (detailModal.querySelector(".modal-head button[aria-label='关闭']") as HTMLButtonElement).click();
    await nextTick();

    // Click local hub row -> opens detail modal -> click Edit Local Info -> save PUT /api/v1/fleet/local.
    const localTrigger = root.querySelector<HTMLButtonElement>("[data-server='local'] [data-op='server-detail']")!;
    localTrigger.click();
    await nextTick();
    const localDetail = root.querySelector("[data-testid='server-detail-modal']")!;
    expect(localDetail.textContent).toContain("ExampleCloud");
    expect(localDetail.textContent).toContain("AMD EPYC 7763");
    const editBtn = Array.from(localDetail.querySelectorAll("button")).find(btn => btn.textContent?.includes("编辑本机信息"))!;
    editBtn.click();
    await nextTick();
    const providerInput = root.querySelector<HTMLInputElement>("#local-provider")!;
    providerInput.value = "ExampleCloud SG";
    providerInput.dispatchEvent(new Event("input", { bubbles: true }));
    const localForm = root.querySelector<HTMLFormElement>("#local-provider")!.closest("form")!;
    localForm.dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(calls.some(c => c.path === "/api/v1/fleet/local" && c.method === "PUT" && c.body?.provider === "ExampleCloud SG")).toBe(true);
    expect(root.querySelector("[data-testid='server-detail-modal']")?.textContent).toContain("ExampleCloud SG");
  });
});

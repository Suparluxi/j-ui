import { createApp, nextTick, type App as VueApp } from "vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App.vue";

let mountedApp: VueApp<Element> | null = null;

class FakeEventSource {
  onerror: (() => void) | null = null;
  constructor(_url: string) {}
  addEventListener(_name: string, _listener: EventListener): void {}
  close(): void {}
}

afterEach(() => {
  mountedApp?.unmount();
  mountedApp = null;
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.useRealTimers();
  window.localStorage.clear();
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

describe("App bootstrap", () => {
  it("uses the installed language on the login page and leaves the server-specific account blank", async () => {
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = String(input);
      if (path === "/api/v1/settings/language") return json({ language: "en" });
      if (path === "/api/v1/auth/session") return json({ code: "unauthenticated", message: "Unauthorized" }, 401);
      throw new Error(`unexpected fetch: ${path}`);
    }));
    const root = document.createElement("div");
    document.body.append(root);
    mountedApp = createApp(App);
    mountedApp.mount(root);
    await settle();

    expect(root.querySelector(".auth-copy h1")?.textContent).toContain("Easy subscriptionEasy management");
    expect(root.querySelector(".auth-copy h1")?.textContent).not.toMatch(/[,.，。]/);
    expect(root.querySelector(".auth-copy")?.classList.contains("auth-copy-english")).toBe(true);
    expect(root.querySelector(".auth-copy > p")).toBeNull();
    expect(root.querySelector<HTMLInputElement>('input[autocomplete="username"]')?.value).toBe("");
  });

  it("keeps the shell usable, supports persistent traffic calibration, outbound strategy, and custom subscription rules", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("EventSource", FakeEventSource);
    const copyCommand = vi.fn(() => true);
    vi.stubGlobal("navigator", { ...window.navigator, clipboard: undefined });
    Object.defineProperty(document, "execCommand", { configurable: true, value: copyCommand });
    vi.stubGlobal("confirm", vi.fn(() => false));

    let currentStrategy = "prefer_ipv4";
    let trafficSettings = {
      resetDay: 1,
      billingMode: "bidirectional",
      quotaBytes: 1099511627776, // 1024 GiB = 1 TB
      calibrationBytes: 0
    };
    let cycleUsedBytes = 3221225472; // 3.0 GB
    let savedRules = {
      directDomains: ["corp.cn"],
      proxyDomains: ["claude.ai"],
      blockQuic: true
    };
    const putTrafficCalls: unknown[] = [];
    const putStrategyCalls: unknown[] = [];
    const putRulesCalls: unknown[] = [];

    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path.startsWith("/api/v1/subscription/preview")) {
        const profile = new URL(path, "http://localhost").searchParams.get("profile") || "split";
        return json({
          format: "clash",
          valid: true,
          items: 1,
          content: `# profile=${profile}\nrules:\n  - DOMAIN-SUFFIX,corp.cn,DIRECT\n  - MATCH,PROXY\n`
        });
      }
      switch (path) {
      case "/api/v1/settings/language":
        return json({ language: init?.method === "PUT" ? "en" : "zh-CN" });
      case "/api/v1/auth/session":
        return json({ username: "admin", csrfToken: "csrf", setupRequired: false, adminPath: "manage-test", defaultCredentials: true });
      case "/api/v1/nodes":
        return json({ code: "internal_error", message: "节点加载失败" }, 500);
      case "/api/v1/outbounds":
        return json([]);
      case "/api/v1/system/status":
        return json({
          cpuPercent: 1,
          memory: { usedBytes: 1, totalBytes: 2, percent: 50 },
          disk: { usedBytes: 1, totalBytes: 2, percent: 50 },
          network: {
            interface: "eth0",
            uploadBytesPerSecond: 0,
            downloadBytesPerSecond: 0,
            uploadTotalBytes: 2147483648,
            downloadTotalBytes: 1073741824,
            cycleUsedBytes,
            cycleRxBytes: 1073741824,
            cycleTxBytes: 2147483648,
            cycleQuotaBytes: trafficSettings.quotaBytes,
            billingMode: trafficSettings.billingMode,
            resetDay: trafficSettings.resetDay,
            cycleStart: "2026-12-01",
            calibrationBytes: trafficSettings.calibrationBytes
          },
          uptimeSeconds: 1,
          load: [0, 0, 0],
          services: {
            jui: "active",
            singBox: "active",
            singBoxVersion: "1.14.6",
            configVersion: 1,
            outboundStrategy: currentStrategy
          },
          nodes: { total: 0, enabled: 0, faulted: 0 },
          events: []
        });
      case "/api/v1/settings/traffic":
        if (init?.method === "PUT") {
          const body = JSON.parse(String(init.body)) as {
            resetDay: number; billingMode: string; quotaBytes: number; calibratedUsedBytes?: number;
          };
          putTrafficCalls.push(body);
          trafficSettings = {
            resetDay: body.resetDay,
            billingMode: body.billingMode,
            quotaBytes: body.quotaBytes,
            calibrationBytes: body.calibratedUsedBytes ?? 0
          };
          if (body.calibratedUsedBytes !== undefined) cycleUsedBytes = body.calibratedUsedBytes;
        }
        return json(trafficSettings);
      case "/api/v1/settings/outbound-strategy":
        if (init?.method === "PUT") {
          const body = JSON.parse(String(init.body)) as { strategy: string };
          putStrategyCalls.push(body);
          currentStrategy = body.strategy;
        }
        return json({ strategy: currentStrategy });
      case "/api/v1/settings/subscription-rules":
        if (init?.method === "PUT") {
          const body = JSON.parse(String(init.body)) as {
            directDomains: string[]; proxyDomains: string[]; blockQuic: boolean;
          };
          putRulesCalls.push(body);
          savedRules = body;
        }
        return json(savedRules);
      case "/api/v1/subscription":
        return json({
          token: "token",
          base64Path: "/sub/token?format=base64",
          v2rayNPath: "/sub/token?format=v2rayn",
          shadowrocketPath: "/sub/token?format=shadowrocket",
          clashPath: "/sub/token?format=clash",
          clashGlobalPath: "/sub/token?format=clash&profile=global",
          singBoxPath: "/sub/token?format=singbox"
        });
      case "/api/v1/system/info":
        return json({
          hostname: "test", os: "Linux", kernel: "test", arch: "amd64",
          ipv4: "10.0.0.8", ipv6: "2001:db8::8", countryCode: "CN", mockMode: true
        });
      case "/api/v1/settings/public-host":
        return json({ publicHost: "node.example.com" });
      case "/api/v1/settings/server-name":
        return json({ serverName: "云悠SG" });
      case "/api/v1/settings/country": {
        const body = init?.body ? JSON.parse(String(init.body)) as { countryCode: string } : { countryCode: "CN" };
        return json({ countryCode: body.countryCode.toUpperCase() });
      }
      case "/api/v1/settings/node-start-port":
        return json({ startPort: 8881, nextPort: 8882 });
      case "/api/v1/settings/protocol-prerequisites":
        return json({
          httpsIngressEnabled: false, httpsIngressDomain: "",
          cloudflareTunnelEnabled: false, cloudflareTunnelDomain: ""
        });
      case "/api/v1/system/logs?limit=200":
        return json({ logs: "j-ui test log" });
      default:
        throw new Error(`unexpected fetch: ${path}`);
      }
    }));

    const root = document.createElement("div");
    document.body.append(root);
    mountedApp = createApp(App);
    mountedApp.mount(root);
    await settle();

    // Header & status card
    expect(root.querySelector(".kui-shell")).not.toBeNull();
    expect(root.querySelector(".back-to-top svg path")).not.toBeNull();
    expect(root.querySelector(".alert.error")?.textContent).toContain("节点加载失败");
    expect(root.querySelector(".default-password-warning")?.textContent).toContain("当前密码为默认密码");
    expect(root.querySelector("#system-status-section h2")?.textContent).toBe("系统状态");
    expect(root.querySelector(".server-title > h3")?.textContent).toBe("云悠SG");
    expect(root.querySelector(".server-facts")?.textContent).toContain("优先 IPv4");
    expect(root.querySelector(".server-facts")?.textContent).toContain("eth0");
    expect(root.querySelector(".server-facts")?.textContent).not.toContain("VPNGate");
    expect(root.querySelector(".server-facts")?.textContent).not.toContain("OpenVPN");
    expect(root.querySelector(".traffic-row")?.textContent).toContain("本月流量");
    expect(root.querySelector(".traffic-row")?.textContent).toContain("3.0 GB / 1.0 TB");
    expect(root.querySelector(".traffic-bar")).not.toBeNull();
    expect(root.querySelector(".network-facts")?.textContent).toContain("本月流量 (入 | 出)");
    expect(root.querySelector(".total-traffic")?.textContent).toContain("1.0 GB");
    expect(root.querySelector(".total-traffic")?.textContent).toContain("2.0 GB");

    // Traffic calibration modal from status card
    (root.querySelector(".traffic-calibrate-button") as HTMLButtonElement).click();
    await settle();
    const trafficModal = root.querySelector(".traffic-modal");
    expect(trafficModal?.textContent).toContain("月流量统计与校准");
    const calInput = trafficModal?.querySelector<HTMLInputElement>("input[step='0.01']");
    expect(calInput).toBeTruthy();
    calInput!.value = "356.15";
    calInput!.dispatchEvent(new Event("input", { bubbles: true }));
    trafficModal?.querySelector<HTMLFormElement>("form")?.dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(putTrafficCalls).toHaveLength(1);
    expect((putTrafficCalls[0] as { calibratedUsedBytes?: number }).calibratedUsedBytes).toBeGreaterThan(350 * 1024 * 1024 * 1024);
    expect(root.querySelector(".traffic-modal")).toBeNull();
    expect(root.querySelector(".traffic-row")?.textContent).toContain("356.2 GB");

    // Static proxy exits section (no VPNGate)
    expect(root.querySelector("#outbounds-section h2")?.textContent).toBe("静态代理出口");
    expect(root.querySelector("#outbounds-section")?.textContent).not.toContain("VPNGate");
    expect(root.querySelector(".residential-source-switch")).toBeNull();
    const manualProxyLabels = Array.from(root.querySelectorAll<HTMLLabelElement>("#outbounds-section label"));
    const manualProxyServer = manualProxyLabels.find(label => label.textContent?.includes("代理 IP / 域名"))
      ?.querySelector<HTMLInputElement>("input");
    const manualProxyPort = manualProxyLabels.find(label => label.textContent?.includes("代理端口"))
      ?.querySelector<HTMLInputElement>("input");
    manualProxyServer!.value = "103.11.122.244:443";
    manualProxyServer!.dispatchEvent(new Event("input", { bubbles: true }));
    manualProxyServer!.dispatchEvent(new FocusEvent("blur", { bubbles: true }));
    await nextTick();
    expect(manualProxyServer!.value).toBe("103.11.122.244");
    expect(manualProxyPort!.value).toBe("443");

    // Public address blur toggle
    const publicAddress = root.querySelector("[data-testid='public-address']");
    expect(publicAddress?.classList.contains("blurred")).toBe(true);
    (root.querySelector("[aria-label='显示 IP 地址']") as HTMLButtonElement).click();
    await nextTick();
    expect(publicAddress?.classList.contains("blurred")).toBe(false);

    // Subscription links modal + custom rules + preview
    (root.querySelector("[aria-label='显示订阅链接']") as HTMLButtonElement).click();
    await nextTick();
    const linkModal = root.querySelector(".subscription-links-modal");
    expect(linkModal?.querySelectorAll(".subscription-link-item")).toHaveLength(5);
    const clashProfileButtons = Array.from(linkModal?.querySelectorAll<HTMLButtonElement>(".clash-profile-tabs button") ?? []);
    clashProfileButtons[1]?.click();
    await nextTick();
    expect(Array.from(linkModal?.querySelectorAll("code") ?? []).map(element => element.textContent)[3]).toBe(
      new URL("/sub/token?format=clash&profile=global", location.origin).toString()
    );
    clashProfileButtons[0]?.click();
    await nextTick();

    // Open Custom Routing Rules modal
    const customRulesBtn = Array.from(linkModal?.querySelectorAll<HTMLButtonElement>("button") ?? [])
      .find(button => button.textContent?.includes("自定义分流规则"));
    customRulesBtn?.click();
    await settle();
    const rulesModal = root.querySelector(".rules-modal");
    expect(rulesModal?.textContent).toContain("自定义 Clash 分流规则");
    const textareas = rulesModal?.querySelectorAll<HTMLTextAreaElement>("textarea") ?? [];
    expect(textareas).toHaveLength(2);
    expect(textareas[0]?.value).toBe("corp.cn");
    textareas[0]!.value = "corp.cn\nmybank.cn";
    textareas[0]!.dispatchEvent(new Event("input", { bubbles: true }));
    rulesModal?.querySelector<HTMLFormElement>("form")?.dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(putRulesCalls).toHaveLength(1);
    expect(putRulesCalls[0]).toEqual({
      directDomains: ["corp.cn", "mybank.cn"],
      proxyDomains: ["claude.ai"],
      blockQuic: true
    });
    expect(root.querySelector(".rules-modal")).toBeNull();

    // Open Clash YAML Preview modal
    const previewBtn = Array.from(linkModal?.querySelectorAll<HTMLButtonElement>("button") ?? [])
      .find(button => button.textContent?.includes("预览 Clash 配置"));
    previewBtn?.click();
    await settle();
    const previewModal = root.querySelector(".preview-modal");
    expect(previewModal?.querySelector(".preview-yaml")?.textContent).toContain("DOMAIN-SUFFIX,corp.cn,DIRECT");
    (previewModal?.querySelector(".header-button") as HTMLButtonElement).click();
    await nextTick();
    (linkModal?.querySelector(".header-button") as HTMLButtonElement).click();
    await nextTick();

    // Theme switch
    const themeButton = root.querySelector("[aria-label='切换为夜间模式']") as HTMLButtonElement;
    themeButton.click();
    await nextTick();
    expect(document.documentElement.dataset.theme).toBe("dark");

    // System settings modal: outbound strategy & traffic settings
    (root.querySelector("[aria-label='系统设置']") as HTMLButtonElement).click();
    await nextTick();
    const settingsModal = root.querySelector(".settings-modal");
    expect(settingsModal?.textContent).toContain("原生出站 IP 策略");
    expect(settingsModal?.textContent).toContain("月流量统计与校准");
    const basicSettingsHeadings = Array.from(settingsModal?.querySelectorAll(".settings-group")[0]?.querySelectorAll(".settings-subsection h4") ?? [])
      .map(heading => heading.textContent?.trim());
    expect(basicSettingsHeadings).toEqual(["账号 ID：admin", "服务器名称", "公网地址", "节点起始端口", "月流量统计与校准"]);

    (settingsModal?.querySelector("[aria-label='展开出站策略']") as HTMLButtonElement).click();
    await nextTick();
    (settingsModal?.querySelector("#outbound-strategy-menu [data-value='ipv4_only']") as HTMLButtonElement).click();
    await nextTick();
    const applyStrategyBtn = Array.from(settingsModal?.querySelectorAll<HTMLButtonElement>("button") ?? [])
      .find(button => button.textContent?.includes("应用出站策略"));
    applyStrategyBtn?.closest("form")?.dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();
    expect(putStrategyCalls).toEqual([{ strategy: "ipv4_only" }]);
    expect(root.querySelector(".server-facts")?.textContent).toContain("仅 IPv4");

    // Language switch
    (settingsModal?.querySelector(".settings-language .dropdown-trigger") as HTMLButtonElement).click();
    await nextTick();
    (settingsModal?.querySelector(".settings-language [data-value='en']") as HTMLButtonElement).click();
    await settle();
    expect(document.documentElement.lang).toBe("en");
    expect(root.querySelector("#system-settings-title")?.textContent).toBe("System Settings");
  });

  it("creates, checks, copies, and deletes a static proxy node", async () => {
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal("confirm", vi.fn(() => true));
    const regularNode = {
      id: 1, name: "SG丨XTLS-Reality_8881", protocol: "vless_reality", listen: "0.0.0.0", port: 8881,
      enabled: true, status: "running", settings: {}, listenerStatus: "listening", publicConnectivity: "reachable",
      externalAddress: "82.109.96.76:8881", currentOutbound: "native"
    };
    const staticNode = {
      id: 2, name: "SG丨Static_8882", protocol: "vless_reality", listen: "0.0.0.0", port: 8882,
      enabled: true, status: "running", settings: { jui_temporary_source: "manual" },
      listenerStatus: "listening", publicConnectivity: "reachable", externalAddress: "82.109.96.76:8882",
      currentOutbound: "manual-1", outboundId: 10
    };
    let created = false;
    let checkCalls = 0;

    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path === "/api/v1/settings/language") return json({ language: "zh-CN" });
      if (path === "/api/v1/auth/session") {
        return json({ username: "admin", csrfToken: "csrf", setupRequired: false, adminPath: "manage-test", defaultCredentials: false });
      }
      if (path === "/api/v1/nodes") return json(created ? [regularNode, staticNode] : [regularNode]);
      if (path === "/api/v1/outbounds") {
        return json(created ? [{
          id: 10, name: "manual-1", type: "socks5", server: "203.0.113.9", port: 1080,
          enabled: true, hasCredential: true, status: "healthy", observedIp: "203.0.113.9",
          country: "SG", asn: "AS12345", managedKind: "manual"
        }] : []);
      }
      if (path === "/api/v1/residential-nodes/manual" && init?.method === "POST") {
        created = true;
        return json({ node: staticNode, uri: "vless://static" }, 201);
      }
      if (path === "/api/v1/outbounds/10/check" && init?.method === "POST") {
        checkCalls += 1;
        return json({
          id: 10, name: "manual-1", type: "socks5", server: "203.0.113.9", port: 1080,
          enabled: true, hasCredential: true, status: "healthy", observedIp: "203.0.113.9",
          country: "SG", asn: "AS12345", managedKind: "manual"
        });
      }
      if (path === "/api/v1/residential-nodes/2" && init?.method === "DELETE") {
        created = false;
        return new Response(null, { status: 204 });
      }
      if (path === "/api/v1/system/status") {
        return json({
          cpuPercent: 1, memory: { usedBytes: 1, totalBytes: 2, percent: 50 }, disk: { usedBytes: 1, totalBytes: 2, percent: 50 },
          network: { interface: "eth0", uploadBytesPerSecond: 0, downloadBytesPerSecond: 0, uploadTotalBytes: 1, downloadTotalBytes: 1, cycleUsedBytes: 2, cycleRxBytes: 1, cycleTxBytes: 1, cycleQuotaBytes: 0, cycleStart: "2026-12-01" },
          uptimeSeconds: 1, load: [0, 0, 0],
          services: { jui: "active", singBox: "active", singBoxVersion: "1.14.6", configVersion: 1, outboundStrategy: "prefer_ipv4" },
          nodes: { total: 1, enabled: 1, faulted: 0 }, events: []
        });
      }
      if (path === "/api/v1/subscription") return json({ token: "token", base64Path: "/sub/token?format=base64", v2rayNPath: "/sub/token?format=v2rayn", shadowrocketPath: "/sub/token?format=shadowrocket", clashPath: "/sub/token?format=clash", singBoxPath: "/sub/token?format=singbox" });
      if (path === "/api/v1/system/info") return json({ hostname: "test", os: "Linux", kernel: "test", arch: "amd64", ipv4: "82.109.96.76", ipv6: "", countryCode: "SG", mockMode: true });
      if (path === "/api/v1/settings/public-host") return json({ publicHost: "82.109.96.76" });
      if (path === "/api/v1/settings/server-name") return json({ serverName: "SG" });
      if (path === "/api/v1/settings/country") return json({ countryCode: "SG" });
      if (path === "/api/v1/settings/node-start-port") return json({ startPort: 8881, nextPort: 8883 });
      if (path === "/api/v1/settings/protocol-prerequisites") return json({ httpsIngressEnabled: false, httpsIngressDomain: "", cloudflareTunnelEnabled: false, cloudflareTunnelDomain: "", certificateMode: "auto", certificateReady: true });
      if (path === "/api/v1/settings/traffic") return json({ resetDay: 1, billingMode: "bidirectional", quotaBytes: 0, calibrationBytes: 0 });
      if (path === "/api/v1/settings/outbound-strategy") return json({ strategy: "prefer_ipv4" });
      if (path === "/api/v1/settings/subscription-rules") return json({ directDomains: [], proxyDomains: [], blockQuic: true });
      throw new Error(`unexpected fetch: ${path}`);
    }));

    const root = document.createElement("div");
    document.body.append(root);
    mountedApp = createApp(App);
    mountedApp.mount(root);
    await settle();

    const serverInput = root.querySelector<HTMLInputElement>("#outbounds-section input[placeholder='198.51.100.10']")!;
    serverInput.value = "203.0.113.9";
    serverInput.dispatchEvent(new Event("input", { bubbles: true }));
    root.querySelector<HTMLFormElement>("form.residential-builder")?.dispatchEvent(new Event("submit", { bubbles: true }));
    await settle();

    const row = root.querySelector(".temporary-node-row");
    expect(row?.textContent).toContain("203.0.113.9");
    expect(row?.textContent).toContain("SG · AS12345");
    expect(row?.textContent).toContain("正常");

    const checkBtn = Array.from(row?.querySelectorAll<HTMLButtonElement>("button") ?? [])
      .find(button => button.textContent?.includes("检测"));
    checkBtn?.click();
    await settle();
    expect(checkCalls).toBe(1);
    expect(root.querySelector(".alert.success")?.textContent).toContain("203.0.113.9");

    const deleteBtn = Array.from(row?.querySelectorAll<HTMLButtonElement>("button") ?? [])
      .find(button => button.textContent?.includes("删除"));
    deleteBtn?.click();
    await settle();
    expect(root.querySelector(".temporary-node-row")).toBeNull();
  });
});

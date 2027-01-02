import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";

const baseURL = process.env.JUI_E2E_BASE_URL;
const adminPath = process.env.JUI_E2E_ADMIN_PATH;
const password = process.env.JUI_E2E_PASSWORD;
const nodePort = Number(process.env.JUI_E2E_NODE_PORT || "18082");
const browserPath = process.env.JUI_E2E_BROWSER_PATH;
const shotDir = process.env.JUI_E2E_SHOT_DIR || join(tmpdir(), "j-ui-e2e-shots");
const modalShotDir = process.env.JUI_E2E_MODAL_SHOT_DIR || join(tmpdir(), "j-ui-e2e-modal-shots");
const viewports = [
  { width: 1280, height: 680 },
  { width: 1440, height: 900 },
  { width: 1920, height: 1080 }
];

if (!baseURL || !adminPath || !password) throw new Error("JUI_E2E_BASE_URL, JUI_E2E_ADMIN_PATH, and JUI_E2E_PASSWORD are required");
await mkdir(shotDir, { recursive: true });
await mkdir(modalShotDir, { recursive: true });

const browser = await chromium.launch({ headless: true, ...(browserPath ? { executablePath: browserPath } : {}) });
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  permissions: ["clipboard-read", "clipboard-write"]
});
const page = await context.newPage();
page.on("dialog", dialog => dialog.accept().catch(() => undefined));
const browserErrors = [];
const trackErrors = target => {
  target.on("pageerror", error => browserErrors.push(error.message));
  target.on("console", message => { if (message.type() === "error") browserErrors.push(message.text()); });
};
trackErrors(page);

let csrf = "";
async function api(path, method = "GET", body) {
  const result = await page.evaluate(async ({ path, method, body, csrf }) => {
    const headers = {};
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (method !== "GET" && csrf) headers["X-CSRF-Token"] = csrf;
    const response = await fetch(path, { method, headers, credentials: "same-origin", body: body === undefined ? undefined : JSON.stringify(body) });
    const text = await response.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch { data = text; }
    return { ok: response.ok, status: response.status, data };
  }, { path, method, body, csrf });
  if (!result.ok) throw new Error(`API ${method} ${path} failed: ${result.status} ${JSON.stringify(result.data)}`);
  return result.data;
}

async function login(target) {
  await target.goto(`${baseURL}/${adminPath}/`, { waitUntil: "networkidle" });
  await target.getByLabel("用户名").fill("admin");
  await target.getByLabel("密码").fill(password);
  await target.getByRole("button", { name: "登录控制台" }).click();
  await target.waitForFunction(() => Boolean(document.querySelector(".workspace") || document.querySelector(".setup-card")));
  if (await target.getByRole("heading", { name: "设置公网地址" }).isVisible().catch(() => false)) {
    await target.getByLabel("域名或 IP").fill("127.0.0.1");
    await target.getByRole("button", { name: "完成初始化" }).click();
  }
  await target.locator(".workspace .dashboard-grid").waitFor();
  await target.waitForTimeout(300);
}

async function reloadDashboard() {
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.locator(".workspace .dashboard-grid").waitFor();
  await page.waitForTimeout(300);
}

async function measureViewport(viewport) {
  await page.setViewportSize(viewport);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.waitForTimeout(200);
  return page.evaluate(() => {
    const workspace = document.querySelector(".workspace");
    const cards = Array.from(document.querySelectorAll(".card"));
    const maxBottom = cards.length ? Math.max(...cards.map(card => card.getBoundingClientRect().bottom)) : 0;
    return {
      innerWidth: window.innerWidth,
      innerHeight: window.innerHeight,
      scrollWidth: document.documentElement.scrollWidth,
      scrollHeight: document.documentElement.scrollHeight,
      workspaceHeight: workspace ? workspace.getBoundingClientRect().height : 0,
      maxCardBottom: maxBottom
    };
  });
}

async function assertCardOverflow() {
  const offenders = await page.evaluate(() => {
    const results = [];
    for (const card of document.querySelectorAll(".card")) {
      if (card.scrollWidth > card.clientWidth + 1 || card.scrollHeight > card.clientHeight + 1) {
        results.push({ card: card.dataset.card || card.className, sw: card.scrollWidth, cw: card.clientWidth, sh: card.scrollHeight, ch: card.clientHeight });
      }
      const box = card.getBoundingClientRect();
      for (const child of card.querySelectorAll("*")) {
        const rect = child.getBoundingClientRect();
        if (rect.width === 0 && rect.height === 0) continue;
        if (rect.left < box.left - 1 || rect.right > box.right + 1) {
          results.push({ card: card.dataset.card || card.className, child: `${child.tagName}.${(child.className?.toString?.() ?? "").slice(0, 40)}`, left: Math.round(rect.left), right: Math.round(rect.right), cardLeft: Math.round(box.left), cardRight: Math.round(box.right) });
          break;
        }
      }
    }
    return results;
  });
  assert.deepEqual(offenders, [], `card overflow detected: ${JSON.stringify(offenders)}`);
}

async function assertNoVoid() {
  const results = await page.evaluate(() => Array.from(document.querySelectorAll(".card")).map(card => {
    const rect = card.getBoundingClientRect();
    const style = getComputedStyle(card);
    const padBottom = parseFloat(style.paddingBottom) || 0;
    const visibleChildren = Array.from(card.children).filter(child => {
      const childStyle = getComputedStyle(child);
      const childRect = child.getBoundingClientRect();
      return childStyle.display !== "none" && childStyle.visibility !== "hidden" && childRect.height > 0;
    });
    const last = visibleChildren[visibleChildren.length - 1];
    const contentHeight = last ? last.getBoundingClientRect().bottom - rect.top + padBottom : 0;
    return { card: card.dataset.card || "card", clientHeight: card.clientHeight, contentHeight: Math.round(contentHeight * 10) / 10, gap: Math.round((card.clientHeight - contentHeight) * 10) / 10 };
  }));
  assert.equal(results.length, 7, "dashboard should render seven cards");
  const bad = results.filter(item => item.gap > 24);
  assert.deepEqual(bad, [], `card inner void detected (>24px): ${JSON.stringify(bad)}`);
  return results;
}

async function assertFlags() {
  const flags = await page.evaluate(() => Array.from(document.querySelectorAll(".country-flag")).map(flag => ({
    text: (flag.textContent || "").trim(),
    hasSvg: Boolean(flag.querySelector("svg")),
    aria: flag.getAttribute("aria-label") || "",
    width: Math.round(flag.getBoundingClientRect().width),
    height: Math.round(flag.getBoundingClientRect().height)
  })));
  assert.ok(flags.length >= 4, "country flags should render in topbar, fleet and nodes");
  for (const flag of flags) {
    assert.equal(flag.hasSvg, true, `flag missing inline svg: ${JSON.stringify(flag)}`);
    assert.equal(flag.text, "", `flag position must not render letter country code text: ${JSON.stringify(flag)}`);
    assert.ok(flag.width > 0 && flag.height > 0, `flag should be visible: ${JSON.stringify(flag)}`);
  }
  assert.equal(await page.locator(".server-flag, .country-flag-fallback").count(), 0, "legacy letter flag elements should be removed");
  return flags.length;
}

async function assertDarkContrast() {
  const results = await page.evaluate(() => {
    const parse = value => {
      const match = value.match(/rgba?\(([^)]+)\)/);
      if (!match) return [0, 0, 0, 0];
      const parts = match[1].split(",").map(Number);
      return [parts[0], parts[1], parts[2], parts.length > 3 ? parts[3] : 1];
    };
    const luminance = ([r, g, b]) => {
      const channel = value => { const v = value / 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
      return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
    };
    const backgroundOf = element => {
      const layers = [];
      let node = element;
      while (node) {
        const color = parse(getComputedStyle(node).backgroundColor);
        if (color[3] > 0.01) layers.push(color);
        if (color[3] >= 0.999) break;
        node = node.parentElement;
      }
      let base = [11, 13, 18];
      for (let index = layers.length - 1; index >= 0; index--) {
        const [r, g, b, a] = layers[index];
        base = [r * a + base[0] * (1 - a), g * a + base[1] * (1 - a), b * a + base[2] * (1 - a)];
      }
      return [...base, 1];
    };
    const ratio = (foreground, background) => {
      const first = Math.max(luminance(foreground), luminance(background));
      const second = Math.min(luminance(foreground), luminance(background));
      return (first + 0.05) / (second + 0.05);
    };
    const selectors = [
      ".server-name", ".host-text", ".metric-label", ".metric-value", ".metric-uptime", ".net-down", ".net-up",
      ".card-title", ".count-badge", ".count-badge.err", ".traffic-label", ".traffic-used", ".traffic-quota", ".traffic-meta",
      ".ring-label", ".sub-pill:not(.active)", ".sub-pill.active", ".btn-primary", ".btn-text", ".btn-icon", ".row-name",
      ".role-tag", ".fleet-head span", ".mini-head b", ".expiry-text", ".node-proto", ".monitor-tag", ".monitor-meta",
      ".monitor-meta.err", ".monitor-row.is-down .row-name", ".routing-tabs button:not(.active)", ".routing-tabs button.active",
      ".routing-label", ".segmented-button:not(.active)", ".segmented-button.active", ".rule-group-head", ".rule-chip", ".rule-chip.proxy", ".tab-count",
      ".trend-legend .legend-item", ".legend-peak", ".io-item strong", ".io-total", ".activity-message", ".activity-time", ".activity-version",
      ".fleet-footer-sum", ".fleet-footer-net",
      ".nodes-footer .card-footer-sum", ".nodes-footer .card-footer-meta",
      ".monitors-footer .card-footer-sum", ".monitors-footer .card-footer-meta"
    ];
    return selectors.map(selector => {
      const element = document.querySelector(selector);
      if (!element) return { selector, missing: true, ratio: 99 };
      const style = getComputedStyle(element);
      const background = backgroundOf(element);
      return { selector, missing: false, ratio: ratio(parse(style.color), background), color: style.color, background: `rgb(${background.slice(0, 3).join(",")})` };
    });
  });
  const missing = results.filter(item => item.missing).map(item => item.selector);
  assert.deepEqual(missing, [], `dark contrast selectors missing: ${missing.join(", ")}`);
  for (const item of results) {
    assert.ok(item.ratio >= 4.5, `dark contrast too low for ${item.selector}: ${item.ratio.toFixed(2)} (${item.color} on ${item.background})`);
  }
  return { count: results.length, min: Math.min(...results.map(item => item.ratio)) };
}

async function assertModalContrast() {
  const selectors = [
    ".preset-modal h2", ".preset-heading p", ".section-label", ".preset-field", ".preset-field input:not(:disabled)",
    ".preset-modal .dropdown-field input", ".cert-hint", ".preset-toggle-label", ".preset-preview-head h3",
    ".preset-count", ".preset-item:not(.skipped) .preset-protocol", ".preset-item:not(.skipped) strong",
    ".preset-status.wait", ".preset-note.rollback-note", ".preset-footer-note", ".preset-cancel", ".deploy", ".preset-close"
  ];
  const results = await page.evaluate((selectors) => {
    const parse = value => {
      const match = value.match(/rgba?\(([^)]+)\)/);
      if (!match) return [0, 0, 0, 0];
      const parts = match[1].split(",").map(Number);
      return [parts[0], parts[1], parts[2], parts.length > 3 ? parts[3] : 1];
    };
    const luminance = ([r, g, b]) => {
      const channel = value => { const v = value / 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
      return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
    };
    const backgroundOf = element => {
      const layers = [];
      let node = element;
      while (node) {
        const color = parse(getComputedStyle(node).backgroundColor);
        if (color[3] > 0.01) layers.push(color);
        if (color[3] >= 0.999) break;
        node = node.parentElement;
      }
      let base = [11, 13, 18];
      for (let index = layers.length - 1; index >= 0; index--) {
        const [r, g, b, a] = layers[index];
        base = [r * a + base[0] * (1 - a), g * a + base[1] * (1 - a), b * a + base[2] * (1 - a)];
      }
      return [...base, 1];
    };
    const ratio = (foreground, background) => {
      const first = Math.max(luminance(foreground), luminance(background));
      const second = Math.min(luminance(foreground), luminance(background));
      return (first + 0.05) / (second + 0.05);
    };
    return selectors.map(selector => {
      const element = document.querySelector(selector);
      if (!element) return { selector, missing: true, ratio: 99 };
      const style = getComputedStyle(element);
      const background = backgroundOf(element);
      return { selector, missing: false, ratio: ratio(parse(style.color), background), color: style.color, background: `rgb(${background.slice(0, 3).join(",")})` };
    });
  }, selectors);
  const missing = results.filter(item => item.missing).map(item => item.selector);
  assert.deepEqual(missing, [], `modal contrast selectors missing: ${missing.join(", ")}`);
  for (const item of results) {
    assert.ok(item.ratio >= 4.5, `modal dark contrast too low for ${item.selector}: ${item.ratio.toFixed(2)} (${item.color} on ${item.background})`);
  }
  return { count: results.length, min: Math.min(...results.map(item => item.ratio)) };
}

async function assertRowAlignment() {
  const info = await page.evaluate(() => {
    const cards = Array.from(document.querySelectorAll(".card")).map(card => {
      const head = card.querySelector(".card-head");
      return { card: card.dataset.card, headHeight: head ? Math.round(head.getBoundingClientRect().height) : 0 };
    });
    const rows = Array.from(document.querySelectorAll(".node-row, .fleet-row, .monitor-row")).map(row => ({
      cls: row.className,
      height: Math.round(row.getBoundingClientRect().height),
      opsWidth: Math.round(row.querySelector(".row-actions")?.getBoundingClientRect().width || 0),
      opsOverflow: (() => { const ops = row.querySelector(".row-actions"); return ops ? ops.scrollWidth > ops.clientWidth + 1 : false; })(),
      paddingLeft: getComputedStyle(row).paddingLeft,
      paddingRight: getComputedStyle(row).paddingRight
    }));
    return { cards, rows };
  });
  for (const card of info.cards) {
    assert.equal(card.headHeight, 44, `card head should be 44px: ${JSON.stringify(card)}`);
  }
  for (const row of info.rows) {
    const expectedOps = row.cls.includes("monitor-row") ? 96 : 148;
    const expectedHeight = row.cls.includes("node-row") ? 52 : 40;
    assert.equal(row.height, expectedHeight, `list row should be ${expectedHeight}px high: ${JSON.stringify(row)}`);
    assert.equal(row.opsWidth, expectedOps, `list row action area should be ${expectedOps}px wide: ${JSON.stringify(row)}`);
    assert.equal(row.opsOverflow, false, `row action buttons should not overflow: ${JSON.stringify(row)}`);
  }
  return info.rows.length;
}

async function assertTelemetryCards(dataset) {
  const data = await page.evaluate(() => ({
    gridLines: document.querySelectorAll("[data-card='network-trend'] .net-grid line").length,
    area: document.querySelector("[data-card='network-trend'] .net-area-down")?.getAttribute("d") || "",
    down: document.querySelector("[data-card='network-trend'] .net-line-down")?.getAttribute("d") || "",
    up: document.querySelector("[data-card='network-trend'] .net-line-up")?.getAttribute("d") || "",
    dots: document.querySelectorAll("[data-card='network-trend'] .net-sparkline circle").length,
    ioText: document.querySelector("[data-card='network-trend'] .io-split")?.textContent || "",
    ioFills: document.querySelectorAll("[data-card='network-trend'] .io-fill").length,
    activityRows: document.querySelectorAll("[data-card='activity'] .activity-row").length,
    activityText: document.querySelector("[data-card='activity']")?.textContent || "",
    version: document.querySelector("[data-card='activity'] .activity-version")?.textContent || "",
    footer: document.querySelector("[data-testid='fleet-footer']")?.textContent || ""
  }));
  assert.equal(data.gridLines, 4, `[${dataset}] sparkline needs dashed grid + baseline`);
  assert.ok(data.area.endsWith("Z") && data.area.length > 20, `[${dataset}] sparkline down area path missing: ${data.area}`);
  assert.ok(data.down.startsWith("M ") && data.up.startsWith("M "), `[${dataset}] sparkline curves missing`);
  assert.equal(data.dots, 2, `[${dataset}] sparkline needs realtime endpoint dots`);
  assert.ok(data.ioText.includes("入站") && data.ioText.includes("出站") && data.ioText.includes("累计"), `[${dataset}] io split labels missing`);
  assert.equal(data.ioFills, 2, `[${dataset}] io split needs RX/TX bars`);
  assert.ok(data.activityRows >= 2 && data.activityRows <= 3, `[${dataset}] activity rows should be 2-3: ${data.activityRows}`);
  assert.ok(data.activityText.includes("核心服务") || data.activityText.includes("配置"), `[${dataset}] activity should render real state rows`);
  assert.ok(data.version.length > 0, `[${dataset}] activity version badge missing`);
  assert.ok(data.footer.includes("合计") && data.footer.includes("总流量"), `[${dataset}] fleet footer aggregate missing: ${data.footer}`);
  assert.ok(data.footer.includes("最近到期"), `[${dataset}] fleet footer nearest expiry missing: ${data.footer}`);
  assert.ok(data.footer.includes("↓") && data.footer.includes("↑"), `[${dataset}] fleet footer rates missing`);
  return { activityRows: data.activityRows, version: data.version };
}

async function getCardRects() {
  return page.evaluate(() => Object.fromEntries(Array.from(document.querySelectorAll(".dashboard-grid > .card")).map(card => {
    const rect = card.getBoundingClientRect();
    return [card.dataset.card, {
      top: Math.round(rect.top * 10) / 10,
      bottom: Math.round(rect.bottom * 10) / 10,
      height: Math.round(rect.height * 10) / 10
    }];
  })));
}

const datasetCardRects = { small: {}, large: {} };

async function captureDataset(dataset) {
  const fits = {};
  const telemetry = await assertTelemetryCards(dataset);
  for (const size of viewports) {
    const metrics = await measureViewport(size);
    const key = `${size.width}x${size.height}`;
    fits[key] = metrics;
    assert.ok(metrics.scrollHeight <= metrics.innerHeight, `[${dataset}] ${key} vertical scroll: scrollHeight=${metrics.scrollHeight} innerHeight=${metrics.innerHeight}`);
    assert.ok(metrics.scrollWidth <= metrics.innerWidth, `[${dataset}] ${key} horizontal overflow: scrollWidth=${metrics.scrollWidth} innerWidth=${metrics.innerWidth}`);
    assert.ok(metrics.workspaceHeight >= metrics.innerHeight - 60, `[${dataset}] ${key} workspace should fill viewport: ${metrics.workspaceHeight} < ${metrics.innerHeight - 60}`);
    assert.ok(metrics.maxCardBottom <= metrics.innerHeight - 8, `[${dataset}] ${key} cards clipped at viewport bottom: ${metrics.maxCardBottom} > ${metrics.innerHeight - 8}`);
    await assertCardOverflow();
    const voids = await assertNoVoid();
    if (size.width === 1280 || size.width === 1440) {
      const rects = await getCardRects();
      datasetCardRects[dataset][key] = rects;
      const near = (a, b, label) => assert.ok(Math.abs(a - b) <= 1, `[${dataset}] ${key} alignment mismatch (${label}): ${a} vs ${b}`);
      near(rects["traffic-subscription"].top, rects["my-nodes"].top, "row1 traffic/nodes top");
      near(rects["traffic-subscription"].top, rects["heartbeats"].top, "row1 traffic/heartbeats top");
      near(rects["traffic-subscription"].bottom, rects["my-nodes"].bottom, "row1 traffic/nodes bottom");
      near(rects["traffic-subscription"].bottom, rects["heartbeats"].bottom, "row1 traffic/heartbeats bottom");
      near(rects["servers"].top, rects["routing"].top, "row2 servers/routing top");
      near(rects["network-trend"].bottom, rects["activity"].bottom, "row3 trend/activity bottom");
      near(rects["activity"].bottom, rects["routing"].bottom, "row3 activity/routing bottom");
    }
    if (size.width === 1280) {
      console.log(`No-void [${dataset}]: ${voids.map(item => `${item.card}:${item.gap}px`).join(", ")}`);
      const compact = await page.evaluate(() => {
        const lists = Object.fromEntries([".node-list", ".fleet-list", ".monitor-list", ".rules-list"].map(selector => {
          const el = document.querySelector(selector);
          return [selector, { sh: el.scrollHeight, ch: el.clientHeight }];
        }));
        const metas = Array.from(document.querySelectorAll(".monitor-row .monitor-meta")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth }));
        const tags = Array.from(document.querySelectorAll(".monitor-row .monitor-tag")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth }));
        const names = Array.from(document.querySelectorAll(".monitor-row .monitor-copy .row-name")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth }));
        const fleetHead = document.querySelector(".fleet-head")?.getBoundingClientRect();
        const fleetRow = document.querySelector(".fleet-row")?.getBoundingClientRect();
        const fleetHeaderAlign = fleetHead && fleetRow ? Math.abs(fleetHead.right - fleetRow.right) : 0;
        return { lists, metas, tags, names, fleetHeaderAlign };
      });
      if (dataset === "small") {
        for (const selector of [".node-list", ".fleet-list", ".monitor-list", ".rules-list"]) {
          assert.ok(compact.lists[selector].sh <= compact.lists[selector].ch + 1, `small ${selector} should not clip at 1280x680: ${JSON.stringify(compact.lists[selector])}`);
        }
      } else {
        for (const selector of [".node-list", ".fleet-list", ".monitor-list", ".rules-list"]) {
          assert.ok(compact.lists[selector].sh > compact.lists[selector].ch, `large ${selector} should scroll internally at 1280x680: ${JSON.stringify(compact.lists[selector])}`);
        }
        assert.ok(compact.fleetHeaderAlign <= 1, `sticky .fleet-head right edge must match .fleet-row when scrollable: diff=${compact.fleetHeaderAlign}`);
      }
      for (const item of [...compact.metas, ...compact.tags, ...compact.names]) {
        assert.ok(item.sw <= item.cw + 1, `[${dataset}] monitor text should not be truncated at 1280x680: ${JSON.stringify(item)}`);
      }
    }
    await page.screenshot({ path: join(shotDir, `${dataset}-${key}-light.png`), fullPage: false });
  }
  const flagCount = await assertFlags();
  const rowCount = await assertRowAlignment();
  console.log(`Flags [${dataset}]: ${flagCount} SVG flags, zero letter-code text; alignment: ${rowCount} rows at 40px / heads 44px / ops 148px(96px monitor); telemetry: ${telemetry.activityRows} activity rows, ${telemetry.version}`);

  await measureViewport({ width: 1280, height: 680 });
  await page.getByRole("button", { name: "切换为夜间模式" }).click();
  await page.waitForTimeout(250);
  assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
  const contrast = await assertDarkContrast();
  await assertCardOverflow();
  await assertNoVoid();
  await page.screenshot({ path: join(shotDir, `${dataset}-1280x680-dark.png`), fullPage: false });
  console.log(`Dark contrast [${dataset}]: ${contrast.count} selectors >= 4.5 (min ${contrast.min.toFixed(2)})`);
  await page.getByRole("button", { name: "切换为日间模式" }).click();
  await page.waitForTimeout(150);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForTimeout(150);
  console.log(`Dataset fit [${dataset}]: ${viewports.map(size => `${size.width}x${size.height} sh=${fits[`${size.width}x${size.height}`].scrollHeight}/${fits[`${size.width}x${size.height}`].innerHeight} sw=${fits[`${size.width}x${size.height}`].scrollWidth}/${fits[`${size.width}x${size.height}`].innerWidth}`).join("; ")}`);
}

const isClosed = selector => page.waitForFunction(sel => !document.querySelector(sel), selector);

function setInput(input, value) {
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

try {
  await login(page);
  browserErrors.length = 0;
  const session = await api("/api/v1/auth/session");
  csrf = session.csrfToken;
  await api("/api/v1/settings/country", "PUT", { countryCode: "SG" });
  assert.equal(await page.locator(".drawer, .drawer-backdrop, [data-drawer], .app-sidebar, .summary-row, .deck-row, .back-to-top").count(), 0, "no drawers or legacy layout classes");
  assert.equal(page.url().includes("#/"), false, "single page should not use hash routes");

  // ---------- 1. Topbar 52px: identity, segmented metrics, icon ops ----------
  const topbarBox = await page.locator(".topbar").boundingBox();
  assert.ok(topbarBox && Math.abs(topbarBox.height - 52) <= 1, `topbar should be 52px high (got ${topbarBox?.height})`);
  assert.equal(await page.locator(".top-metrics .metric-seg").count(), 5, "topbar should show CPU/Mem/Disk/Net/Uptime segments");
  assert.ok((await page.locator(".top-metrics").textContent()).includes("小时"), "uptime should use 天/小时 format");
  assert.equal(await page.locator(".top-ops [data-op]").count(), 4);
  for (const op of ["logs", "backup", "settings", "restart"]) {
    assert.equal(await page.locator(`.top-ops [data-op='${op}']`).count(), 1, `missing topbar op ${op}`);
  }
  assert.ok((await page.locator(".top-ops [data-op='restart']").textContent()).includes("重启"), "restart must keep short text");
  const columns = await page.locator(".dashboard-grid").evaluate(element => getComputedStyle(element).gridTemplateColumns.split(" ").length);
  assert.equal(columns, 12, "desktop layout should use a 12-column grid");
  assert.deepEqual(await page.locator(".dashboard-grid > .card").evaluateAll(cards => cards.map(card => card.dataset.card)),
    ["traffic-subscription", "my-nodes", "servers", "heartbeats", "routing", "network-trend", "activity"]);
  assert.equal(await page.locator(".dashboard-grid > .stack-column").count(), 0, "locked grid should have no stack-column wrappers");

  const address = page.getByTestId("public-address");
  assert.equal(await address.evaluate(element => element.classList.contains("masked")), true, "address should start masked");
  await page.getByRole("button", { name: "显示 IP 地址" }).click();
  assert.equal(await address.evaluate(element => element.classList.contains("masked")), false, "eye toggle should reveal host");
  await page.getByRole("button", { name: "模糊 IP 地址" }).click();

  // ---------- 2. Traffic + subscription: ring, copy, QR modal, YAML preview modal ----------
  const trafficCard = page.locator("[data-card='traffic-subscription']");
  assert.equal(await trafficCard.locator(".flow-ring .ring-fill").count(), 1, "traffic card should render SVG ring");
  assert.equal(await trafficCard.locator(".sub-pill").count(), 6);
  assert.deepEqual(await trafficCard.locator(".sub-pill").evaluateAll(items => items.map(item => item.textContent?.trim())), ["自动", "Clash", "全局", "小火箭", "v2rayN", "sing-box"]);
  const pillRowMetrics = await trafficCard.locator(".sub-pills").evaluate(el => {
    const pills = Array.from(el.querySelectorAll(".sub-pill")).map(item => item.getBoundingClientRect());
    const tops = new Set(pills.map(rect => Math.round(rect.top)));
    return { rows: tops.size, sw: el.scrollWidth, cw: el.clientWidth };
  });
  assert.equal(pillRowMetrics.rows, 1, `subscription pills must stay on a single row: ${JSON.stringify(pillRowMetrics)}`);
  assert.ok((await trafficCard.locator("[data-op='calibrate']").textContent()).includes("校准"), "calibrate must keep short text");
  assert.ok((await trafficCard.locator("[data-op='qr']").textContent()).includes("扫码"), "QR action must keep short text");
  assert.ok((await trafficCard.locator("[data-op='reset-token']").textContent()).includes("重置密钥"), "reset token must keep short text");

  await trafficCard.getByRole("button", { name: "复制订阅" }).click();
  await page.getByText("订阅链接已复制", { exact: true }).waitFor();
  const copiedAuto = await page.evaluate(() => navigator.clipboard.readText());
  assert.ok(copiedAuto.includes("/sub/") && !copiedAuto.includes("format="), `default auto subscription copy should omit format=: ${copiedAuto}`);
  await trafficCard.locator("[data-subscribe-choice='clash-split']").click();
  await trafficCard.getByRole("button", { name: "复制订阅" }).click();
  await page.waitForTimeout(150);
  const copiedClash = await page.evaluate(() => navigator.clipboard.readText());
  assert.ok(copiedClash.includes("format=clash") && copiedClash.includes("/sub/"), `unexpected copied subscription: ${copiedClash}`);
  await trafficCard.locator("[data-subscribe-choice='clash-global']").click();
  await trafficCard.getByRole("button", { name: "复制订阅" }).click();
  await page.waitForTimeout(150);
  assert.ok((await page.evaluate(() => navigator.clipboard.readText())).includes("format=clash&profile=global"), "global profile subscription copy");
  await trafficCard.locator("[data-subscribe-choice='auto']").click();

  await trafficCard.locator("[data-op='qr']").click();
  const qrModal = page.locator(".modal-qr");
  await qrModal.waitFor();
  await qrModal.locator(".qr-code-surface svg").waitFor();
  assert.equal(await qrModal.locator(".qr-format-tabs button").count(), 6);
  await page.keyboard.press("Escape");
  await isClosed(".modal-qr");

  await trafficCard.locator("[data-op='preview']").click();
  const previewModal = page.locator(".preview-modal");
  await previewModal.waitFor();
  await page.waitForFunction(() => (document.querySelector(".preview-modal .preview-yaml")?.textContent ?? "").includes("proxies"), null, { timeout: 10000 });
  await previewModal.locator(".modal-head button[aria-label='关闭']").click();
  await isClosed(".preview-modal");

  // ---------- 3. My nodes: create custom node, switch, copy (in place) ----------
  const nodesCard = page.locator("[data-card='my-nodes']");
  assert.ok((await nodesCard.locator("[data-op='common-nodes']").textContent()).includes("一键常用"), "quick nodes must keep short text");
  await nodesCard.locator("[data-op='new-node']").click();
  await page.getByRole("heading", { name: "自定义节点" }).waitFor();
  assert.equal(await page.locator(".node-form .close-button svg").count(), 1, "NodeFormModal close button should use inline SVG");
  await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
  await page.waitForTimeout(150);
  const nodeFormDarkBg = await page.evaluate(() => {
    const form = document.querySelector(".node-form");
    const foot = document.querySelector(".node-form-foot");
    return { form: getComputedStyle(form).backgroundColor, foot: getComputedStyle(foot).backgroundColor };
  });
  assert.equal(nodeFormDarkBg.foot, nodeFormDarkBg.form, `NodeFormModal dark footer must match form surface: ${JSON.stringify(nodeFormDarkBg)}`);
  await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });
  await page.waitForTimeout(100);
  await page.getByRole("button", { name: "展开节点协议" }).click();
  await page.locator("#node-protocol-menu .dropdown-option[data-value='vless_reality']").click();
  await page.getByRole("button", { name: "确定", exact: true }).click();
  await page.getByRole("heading", { name: "高级配置" }).waitFor();
  const customName = page.locator(".field-grid label").filter({ hasText: "节点名称" }).locator("input").first();
  await page.getByRole("button", { name: "修改", exact: true }).click();
  await customName.fill("E2E Local Reality");
  await page.getByLabel("监听端口").fill(String(nodePort));
  await page.getByRole("button", { name: "验证并部署" }).click();
  await page.getByText("节点创建成功").waitFor();
  await page.waitForFunction(() => document.querySelectorAll("[data-card='my-nodes'] .node-row").length === 1);
  await page.waitForFunction(() => !document.querySelector(".node-form-backdrop"));

  // CommonNodesModal: 1 existing Reality node, 2-column redesigned dialog, light/dark screenshots + Escape close
  await page.setViewportSize({ width: 1280, height: 680 });
  await page.waitForTimeout(150);
  await nodesCard.locator("[data-op='common-nodes']").click();
  const presetModal = page.locator(".preset-modal");
  await presetModal.waitFor();
  await page.waitForTimeout(200);
  const modalMetrics = await page.evaluate(() => {
    const modal = document.querySelector(".preset-modal");
    const body = modal.querySelector(".preset-body");
    const section = modal.querySelector("section");
    const aside = modal.querySelector("aside");
    const rollback = modal.querySelector(".rollback-note");
    const inputs = Array.from(modal.querySelectorAll("input:not([type='checkbox'])"));
    const ports = Array.from(modal.querySelectorAll(".port-grid input"));
    const overflow = [modal, section, aside, rollback].map(el => el ? { cls: el.className, sw: el.scrollWidth, cw: el.clientWidth } : { cls: "missing", sw: 0, cw: 0 });
    return {
      sectionPad: [parseFloat(getComputedStyle(section).paddingLeft), parseFloat(getComputedStyle(section).paddingRight)],
      asidePad: [parseFloat(getComputedStyle(aside).paddingLeft), parseFloat(getComputedStyle(aside).paddingRight)],
      bodyColumns: getComputedStyle(body).gridTemplateColumns.split(" ").length,
      overflow,
      weights: inputs.map(input => Number(getComputedStyle(input).fontWeight)),
      portsDisabled: ports.map(input => input.disabled),
      portValues: ports.map(input => input.value),
      existingBadges: modal.querySelectorAll(".existing-badge").length,
      skippedCards: modal.querySelectorAll(".preset-item.skipped").length,
      pendingCards: modal.querySelectorAll(".preset-item:not(.skipped)").length,
      heading: modal.querySelector(".preset-preview-head h3")?.textContent?.trim() || "",
      countText: modal.querySelector(".preset-count")?.textContent?.trim() || "",
      rollbackBorder: rollback ? getComputedStyle(rollback).borderTopWidth : "0px",
      rollbackBg: rollback ? getComputedStyle(rollback).backgroundColor : "",
      closeSvg: Boolean(modal.querySelector(".preset-close svg")),
      backdropFixed: getComputedStyle(modal.parentElement).position
    };
  });
  assert.ok(modalMetrics.sectionPad.every(value => value >= 16), `config section horizontal padding must be >=16px: ${JSON.stringify(modalMetrics.sectionPad)}`);
  assert.ok(modalMetrics.asidePad.every(value => value >= 16), `preview aside horizontal padding must be >=16px: ${JSON.stringify(modalMetrics.asidePad)}`);
  assert.equal(modalMetrics.bodyColumns, 2, "CommonNodesModal body should be a two-column layout");
  assert.equal(modalMetrics.backdropFixed, "fixed");
  for (const item of modalMetrics.overflow) assert.ok(item.sw <= item.cw + 1, `modal element overflows horizontally: ${JSON.stringify(item)}`);
  assert.ok(modalMetrics.weights.length >= 4 && modalMetrics.weights.every(weight => weight <= 500), `modal inputs must not be bold: ${JSON.stringify(modalMetrics.weights)}`);
  assert.deepEqual(modalMetrics.portsDisabled, [true, false], "existing protocol port must be disabled, missing protocol editable");
  const numericPorts = modalMetrics.portValues.filter(Boolean);
  assert.equal(new Set(numericPorts).size, numericPorts.length, `editable ports must not duplicate existing values: ${JSON.stringify(modalMetrics.portValues)}`);
  assert.equal(modalMetrics.existingBadges, 1, "existing protocol should show one 已有 badge");
  assert.equal(modalMetrics.skippedCards, 1, "existing protocol preview card should be marked skipped");
  assert.equal(modalMetrics.pendingCards, 1, "one missing protocol card should be pending");
  assert.ok(modalMetrics.heading.includes("将创建 1 个节点"), `preview heading mismatch: ${modalMetrics.heading}`);
  assert.equal(modalMetrics.countText, "1 / 2");
  assert.equal((await presetModal.textContent())?.includes("TUIC"), false, "CommonNodesModal should no longer include TUIC");
  assert.equal(modalMetrics.rollbackBorder, "0px", "rollback note should not have a thick border");
  assert.equal(modalMetrics.closeSvg, true, "close control should use an inline SVG icon");
  await page.screenshot({ path: join(modalShotDir, "common-nodes-light.png"), fullPage: false });

  await page.evaluate(() => document.querySelector('button[aria-label="切换为夜间模式"]')?.click());
  await page.waitForTimeout(250);
  assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
  const modalContrast = await assertModalContrast();
  await page.screenshot({ path: join(modalShotDir, "common-nodes-dark.png"), fullPage: false });
  console.log(`Modal dark contrast: ${modalContrast.count} selectors >= 4.5 (min ${modalContrast.min.toFixed(2)})`);
  await page.evaluate(() => document.querySelector('button[aria-label="切换为日间模式"]')?.click());
  await page.waitForTimeout(150);
  await page.keyboard.press("Escape");
  await page.locator(".preset-modal").waitFor({ state: "detached" });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForTimeout(150);

  const homeSwitch = nodesCard.locator(".node-row").first().locator("[role='switch']");
  await homeSwitch.click();
  await page.waitForFunction(() => document.querySelector("[data-card='my-nodes'] .node-row [role='switch']")?.getAttribute("aria-checked") === "false");
  await homeSwitch.click();
  await page.waitForFunction(() => document.querySelector("[data-card='my-nodes'] .node-row [role='switch']")?.getAttribute("aria-checked") === "true");
  await nodesCard.locator(".node-row").first().locator("button[aria-label^='复制节点']").click();
  await page.getByText("节点链接已复制", { exact: true }).waitFor();
  assert.ok((await page.evaluate(() => navigator.clipboard.readText())).startsWith("vless://"), "home node copy should copy node URI");

  // ---------- 4. Fleet: add server modal + install command modal ----------
  const fleetCard = page.locator("[data-card='servers']");
  await fleetCard.locator("[data-op='add-server']").click();
  const serverModal = page.locator(".modal").filter({ hasText: "添加服务器" });
  await serverModal.waitFor();
  await serverModal.getByLabel("名称").fill("Sydney Edge");
  await serverModal.getByLabel("角色标签").fill("应用服务");
  await serverModal.getByLabel("国家 / 地区").fill("AU");
  await page.locator("#server-country-menu .dropdown-option[data-value='AU']").click();
  await serverModal.getByLabel("主机地址").fill("203.0.113.10");
  await serverModal.getByLabel("服务商", { exact: true }).fill("AWS Lightsail");
  await serverModal.getByLabel("服务商官网 / 控制台").fill("https://lightsail.aws.amazon.com");
  await serverModal.getByLabel("月流量配额").fill("3072");
  await serverModal.getByLabel("到期日").fill("2027-06-30");
  await serverModal.getByRole("button", { name: "保存服务器" }).click();
  const installModal = page.locator(".fleet-install-modal");
  await installModal.waitFor();
  assert.ok((await installModal.locator("[data-testid='fleet-install-command']").textContent())?.includes("--token "), "install command should include token");
  await installModal.getByRole("button", { name: /复制命令/ }).click();
  await page.getByText("安装命令已复制", { exact: true }).waitFor();
  assert.ok((await page.evaluate(() => navigator.clipboard.readText())).includes("--token "), "install command should copy");
  await installModal.locator("button[aria-label='关闭']").click();
  await isClosed(".fleet-install-modal");
  await page.waitForFunction(() => document.querySelectorAll("[data-card='servers'] .fleet-row").length === 2);
  assert.ok((await fleetCard.locator(".fleet-row").nth(1).textContent()).includes("Sydney Edge"));
  assert.ok((await fleetCard.locator(".fleet-row").nth(1).locator("button[aria-label^='安装命令']").textContent()).includes("安装命令"), "install command keeps short text");
  assert.equal(await fleetCard.locator(".fleet-row").nth(1).locator(".mini-metric").count(), 3);
  await fleetCard.locator(".fleet-row").nth(1).locator("[data-op='server-detail']").click();
  const detailModal = page.locator("[data-testid='server-detail-modal']");
  await detailModal.waitFor();
  assert.ok((await detailModal.textContent())?.includes("AWS Lightsail"), "detail modal should show server provider");
  const providerLink = detailModal.locator("[data-testid='server-provider-link']");
  assert.equal(await providerLink.getAttribute("href"), "https://lightsail.aws.amazon.com/");
  assert.equal(await providerLink.getAttribute("target"), "_blank");
  await detailModal.locator(".modal-head button[aria-label='关闭']").click();
  await isClosed("[data-testid='server-detail-modal']");

  // ---------- 5. Heartbeats: add monitor + immediate check ----------
  const monitorsCard = page.locator("[data-card='heartbeats']");
  await monitorsCard.locator("[data-op='add-monitor']").click();
  const monitorModal = page.locator(".modal").filter({ hasText: "添加业务监控" });
  await monitorModal.waitFor();
  await monitorModal.getByLabel("名称").fill("Miniflux");
  await monitorModal.getByLabel("类型").selectOption("systemd");
  await monitorModal.getByLabel("目标").fill("miniflux.service");
  await monitorModal.getByRole("button", { name: "保存业务监控" }).click();
  await isClosed(".modal");
  const monitorRow = monitorsCard.locator(".monitor-row").filter({ hasText: "Miniflux" });
  await monitorRow.waitFor();
  await Promise.all([
    page.waitForResponse(response => response.url().includes("/api/v1/fleet/monitors/") && response.url().endsWith("/check") && response.status() === 200),
    monitorRow.locator("button[title='立即检测']").click()
  ]);
  await page.waitForTimeout(250);
  assert.ok((await monitorRow.locator(".monitor-meta").textContent())?.length, "monitor row should show latency/certificate");

  // ---------- 6. Routing: 3 tabs in place, segments, QUIC, domains, bulk, residential, landing ----------
  const routingCard = page.locator("[data-card='routing']");
  assert.equal(await routingCard.locator(".routing-tabs [role='tab']").count(), 3);
  assert.equal(await routingCard.locator("[data-routing-tab='rules']").getAttribute("aria-selected"), "true");
  const ipv4Only = routingCard.locator("[data-strategy='ipv4_only']");
  await ipv4Only.click();
  await page.getByText("原生出站 IP 策略已生效", { exact: true }).waitFor();
  assert.equal(await ipv4Only.evaluate(element => element.classList.contains("active")), true);
  assert.equal(await ipv4Only.getAttribute("aria-pressed"), "true");
  assert.equal(await routingCard.locator("[data-strategy='prefer_ipv4']").evaluate(element => element.classList.contains("active")), false);
  const segmentColors = await routingCard.locator(".outbound-segmented .segmented-button.active").evaluate(element => {
    const active = getComputedStyle(element);
    const idle = getComputedStyle(document.querySelector(".outbound-segmented .segmented-button:not(.active)"));
    return { activeColor: active.color, activeBg: active.backgroundColor, idleColor: idle.color, idleBg: idle.backgroundColor };
  });
  assert.notEqual(segmentColors.activeBg, segmentColors.idleBg, "active segment background must differ");
  assert.notEqual(segmentColors.activeColor, segmentColors.idleColor, "active segment text must differ");
  await routingCard.locator("[data-strategy='prefer_ipv4']").click();
  await page.waitForFunction(() => document.querySelector("[data-strategy='prefer_ipv4']")?.classList.contains("active"));

  const quicSwitch = routingCard.locator("[data-op='quic-switch']");
  const quicBefore = await quicSwitch.getAttribute("aria-checked");
  await quicSwitch.click();
  await page.waitForFunction(before => document.querySelector("[data-op='quic-switch']")?.getAttribute("aria-checked") !== before, quicBefore);
  await quicSwitch.click();
  await page.waitForFunction(before => document.querySelector("[data-op='quic-switch']")?.getAttribute("aria-checked") === before, quicBefore);

  const domainInput = page.locator("#quick-domain-input");
  await domainInput.fill("claude.ai");
  await routingCard.getByRole("button", { name: "代理", exact: true }).click();
  await page.getByText("已添加代理域名：claude.ai", { exact: true }).waitFor();
  await routingCard.locator(".rule-chip.proxy").filter({ hasText: "claude.ai" }).waitFor();
  await domainInput.fill("jd.com");
  await routingCard.getByRole("button", { name: "直连", exact: true }).click();
  await page.getByText("已添加直连域名：jd.com", { exact: true }).waitFor();
  await routingCard.getByRole("button", { name: "移除 jd.com" }).click();
  await page.getByText("已删除域名：jd.com", { exact: true }).waitFor();
  assert.equal(await routingCard.locator(".rule-chip").count(), 1);

  await routingCard.locator("[data-op='bulk-rules']").click();
  const bulkModal = page.locator(".modal").filter({ hasText: "批量编辑分流规则" });
  await bulkModal.waitFor();
  const routingAreas = bulkModal.locator("textarea");
  assert.equal(await routingAreas.count(), 2);
  assert.ok((await routingAreas.nth(1).inputValue()).includes("claude.ai"));
  await bulkModal.getByRole("button", { name: /保存规则/ }).click();
  await page.getByText("订阅分流规则已更新，下次拉取订阅即时生效", { exact: true }).waitFor();
  await isClosed(".modal");

  await routingCard.locator("[data-routing-tab='proxy']").click();
  assert.equal(await routingCard.locator("[data-routing-tab='proxy']").getAttribute("aria-selected"), "true");
  await routingCard.locator("[data-op='add-residential']").click();
  const residentialModal = page.locator(".residential-modal");
  await residentialModal.waitFor();
  const proxyForm = residentialModal.locator(".proxy-form");
  await proxyForm.waitFor();
  assert.equal(await proxyForm.locator(".proxy-form-grid input").count(), 5);
  await proxyForm.getByLabel("代理 IP / 域名").fill("127.0.0.1:bad");
  await proxyForm.getByLabel("代理端口").fill("19080");
  await proxyForm.getByRole("button", { name: "创建静态代理节点" }).click();
  await proxyForm.locator(".residential-form-error").waitFor();
  await proxyForm.getByLabel("代理 IP / 域名").fill("127.0.0.1:19080");
  await proxyForm.getByLabel("代理 IP / 域名").press("Tab");
  await proxyForm.getByRole("button", { name: "创建静态代理节点" }).click();
  await page.getByText("静态代理节点已创建；可直接复制节点链接导入客户端", { exact: true }).waitFor();
  await isClosed(".residential-modal");
  const tempRow = routingCard.locator(".static-exit-row").first();
  await tempRow.waitFor();
  const staticRowBox = await tempRow.boundingBox();
  assert.ok(staticRowBox && Math.abs(staticRowBox.height - 40) <= 1, `static exit row should be 40px high: ${JSON.stringify(staticRowBox)}`);
  await tempRow.locator("button[aria-label='复制节点链接']").click();
  await page.getByText("节点链接已复制", { exact: true }).waitFor();
  await tempRow.locator("button[aria-label='解绑并删除']").click();
  await tempRow.waitFor({ state: "detached" });

  await routingCard.locator("[data-routing-tab='landing']").click();
  const landing = routingCard.locator("#landing-section .landing-panel");
  await landing.waitFor();
  await page.waitForFunction(() => (document.querySelector("[data-card='routing'] #landing-section .landing-panel .landing-state")?.textContent ?? "").includes("AI 分流"), null, { timeout: 10000 });
  await routingCard.locator("[data-routing-tab='rules']").click();
  assert.equal(page.url().includes("#/"), false, "routing tabs should stay in place");

  // ---------- 7. Calibrate, settings and logs modals ----------
  await page.locator("[data-card='traffic-subscription'] [data-op='calibrate']").click();
  const calibrateModal = page.locator(".modal[aria-label='校准本月流量配额']");
  await calibrateModal.waitFor();
  assert.ok((await calibrateModal.locator("select option").allTextContents()).some(text => text.includes("Sydney Edge")), "calibrate modal should support remote targets");
  await page.keyboard.press("Escape");
  await isClosed(".modal[aria-label='校准本月流量配额']");

  // Verify universal subscription UA adaptation + browser HTML status card
  const subPath = new URL(copiedAuto).pathname;
  const subClashRes = await fetch(`${baseURL}${subPath}`, { headers: { "User-Agent": "clash-verge/v2.0.3" } });
  assert.equal(subClashRes.status, 200);
  assert.ok((subClashRes.headers.get("content-type") || "").includes("yaml"), "auto sub clash UA should return YAML");
  assert.ok(subClashRes.headers.get("profile-title")?.startsWith("base64:"), "auto sub should send Profile-Title");
  const subSbRes = await fetch(`${baseURL}${subPath}`, { headers: { "User-Agent": "SFA/1.11.0 (sing-box 1.11.0)" } });
  assert.equal(subSbRes.status, 200);
  assert.ok((subSbRes.headers.get("content-type") || "").includes("json"), "auto sub sing-box UA should return JSON");
  const subSrRes = await fetch(`${baseURL}${subPath}`, { headers: { "User-Agent": "Shadowrocket/2390" } });
  assert.equal(subSrRes.status, 200);
  assert.ok((subSrRes.headers.get("content-type") || "").includes("text/plain"), "auto sub Shadowrocket UA should return text/plain");

  const statusPage = await context.newPage();
  const statusErrors = [];
  statusPage.on("pageerror", err => statusErrors.push(err.message));
  statusPage.on("console", msg => { if (msg.type() === "error") statusErrors.push(msg.text()); });
  await statusPage.goto(`${baseURL}${subPath}`, { waitUntil: "networkidle" });
  await statusPage.getByRole("button", { name: "复制万能订阅链接" }).waitFor();
  assert.ok((await statusPage.locator("body").textContent())?.includes("本月已用流量"), "browser status card should render monthly traffic");
  assert.deepEqual(statusErrors, [], `browser status page console/CSP errors: ${statusErrors.join(" | ")}`);
  await statusPage.close();

  await page.locator(".top-ops [data-op='settings']").click();
  const settingsModal = page.locator(".settings-modal");
  await settingsModal.waitFor();
  assert.equal(await settingsModal.locator(".settings-nav [role='tab']").count(), 5);
  assert.deepEqual(await settingsModal.locator(".settings-nav [role='tab']").evaluateAll(tabs => tabs.map(tab => tab.textContent?.trim())), ["基础信息", "流量与出站", "协议与安全", "告警通知", "运维与更新"]);
  assert.ok((await settingsModal.locator("[data-pane='basic']").textContent()).includes("服务器名称"));
  assert.equal(await settingsModal.locator(".settings-nav [data-category='basic']").count(), 1);
  const countryFlag = settingsModal.locator(".country-setting .country-flag");
  assert.equal(await countryFlag.count(), 1, "country selector should use CountryFlag component");
  assert.equal(await countryFlag.locator("svg").count(), 1);
  await settingsModal.locator(".country-setting .dropdown-trigger").click();
  const optionFlags = settingsModal.locator(".dropdown-menu .country-flag");
  assert.equal(await optionFlags.count(), 249, "country dropdown options should render all 249 ISO flags");
  await page.waitForFunction(() => document.querySelectorAll(".settings-modal .dropdown-menu .country-flag[data-flag-fallback='true']").length === 0);
  assert.equal(await settingsModal.locator(".dropdown-menu .country-flag[data-flag-fallback='true']").count(), 0, "no ISO country option should fall back to unknown globe icon");
  assert.equal(await settingsModal.locator(".dropdown-menu .country-flag").first().textContent(), "", "country option flags must not show letter codes");
  for (const code of ["GM", "GN", "GP", "GQ", "GS"]) {
    const sampleFlag = settingsModal.locator(`.dropdown-menu .dropdown-option[data-value='${code}'] .country-flag`);
    assert.equal(await sampleFlag.count(), 1, `country option ${code} should render a CountryFlag`);
    assert.equal(await sampleFlag.locator("svg").count(), 1, `country option ${code} should render an inline SVG flag`);
    assert.equal(await sampleFlag.getAttribute("data-flag-fallback"), null, `country option ${code} must not fall back to globe icon`);
  }
  await settingsModal.locator(".settings-nav [data-category='traffic']").click();
  assert.ok((await settingsModal.locator("[data-pane='traffic']").textContent()).includes("原生出站 IP 策略"));
  await settingsModal.locator(".settings-nav [data-category='security']").click();
  assert.ok((await settingsModal.locator("[data-pane='security']").textContent()).includes("修改密码"));
  await settingsModal.locator(".settings-nav [data-category='alerts']").click();
  const alertsPane = settingsModal.locator("[data-pane='alerts']");
  await alertsPane.waitFor();
  const hookSecret = "e2e_whsec_secret";
  let receivedHook = null;
  const hookServer = createServer((req, res) => {
    const chunks = [];
    req.on("data", chunk => chunks.push(chunk));
    req.on("end", () => {
      receivedHook = {
        raw: Buffer.concat(chunks),
        event: req.headers["x-jui-event"],
        sig: req.headers["x-jui-signature-256"]
      };
      res.writeHead(200);
      res.end("ok");
    });
  });
  const hookBind = process.env.JUI_E2E_WEBHOOK_BIND || "127.0.0.1";
  await new Promise(resolve => hookServer.listen(0, hookBind, resolve));
  try {
    const hookPort = hookServer.address().port;
    const hookHost = process.env.JUI_E2E_WEBHOOK_HOST || "127.0.0.1";
    await alertsPane.locator(".alerts-channel-head").nth(1).locator("input[type='checkbox']").check();
    await alertsPane.locator("input[type='url']").fill(`http://${hookHost}:${hookPort}/alert`);
    await alertsPane.locator("input[type='password']").nth(1).fill(hookSecret);
    await alertsPane.locator("[data-op='save-alerts']").click();
    await page.getByText("告警配置已保存", { exact: true }).waitFor();
    await alertsPane.locator("[data-op='test-alerts']").click();
    await page.getByText("测试告警已发送", { exact: true }).waitFor();
    assert.ok(receivedHook, "local webhook server must receive test alert");
    assert.equal(receivedHook.event, "test");
    const wantSig = "sha256=" + createHmac("sha256", hookSecret).update(receivedHook.raw).digest("hex");
    assert.equal(receivedHook.sig, wantSig, "webhook HMAC signature mismatch");
  } finally {
    await new Promise(resolve => hookServer.close(resolve));
  }
  await settingsModal.locator(".settings-nav [data-category='ops']").click();
  assert.ok((await settingsModal.locator("[data-pane='ops']").textContent()).includes("下载备份"));
  await settingsModal.locator(".modal-head button[aria-label='关闭']").click();
  await isClosed(".settings-modal");

  await page.locator(".top-ops [data-op='logs']").click();
  const logsModal = page.locator(".logs-modal");
  await logsModal.waitFor();
  assert.ok((await logsModal.locator(".logs-output").textContent())?.length > 0);
  await logsModal.getByRole("button", { name: "刷新日志" }).click();
  await page.waitForTimeout(150);
  await logsModal.locator(".modal-head button[aria-label='关闭']").click();
  await isClosed(".logs-modal");

  // ---------- Seed + verify SMALL dataset: 2 nodes (Reality + Hysteria2) / 1 remote server / 3 monitors / 4 domains ----------
  await api("/api/v1/nodes", "POST", {
    name: "E2E Local Hysteria2", protocol: "hysteria2", listen: "0.0.0.0", port: nodePort + 1,
    enabled: true, clientName: "default", publicHostOverride: "",
    settings: { server_name: "127.0.0.1", certificate_mode: "auto" },
    outboundId: null
  });
  const overviewBeforeSeed = await api("/api/v1/fleet/overview");
  const remoteServerId = overviewBeforeSeed.servers[0].id;
  const downMonitor = await api("/api/v1/fleet/monitors", "POST", { serverId: remoteServerId, name: "Web API HTTPS", kind: "http", target: "https://127.0.0.1:1/", expectedStatus: 200, intervalSec: 60, timeoutSec: 2, enabled: true });
  const upMonitor = await api("/api/v1/fleet/monitors", "POST", { serverId: 0, name: "管理面板", kind: "http", target: `http://127.0.0.1:18081/${adminPath}/`, expectedStatus: 200, intervalSec: 60, timeoutSec: 2, enabled: true });
  const currentMonitors = await api("/api/v1/fleet/overview");
  for (const monitor of currentMonitors.monitors) {
    await api(`/api/v1/fleet/monitors/${monitor.id}/check`, "POST");
  }
  const currentRules = await api("/api/v1/settings/subscription-rules");
  await api("/api/v1/settings/subscription-rules", "PUT", {
    directDomains: ["corp.cn", "jd.com"],
    proxyDomains: ["claude.ai", "openai.com"],
    blockQuic: Boolean(currentRules.blockQuic)
  });
  await reloadDashboard();
  assert.equal(await page.locator("[data-card='my-nodes'] .node-row").count(), 2, "small dataset should have 2 nodes");
  assert.equal(await page.locator("[data-card='servers'] .fleet-row").count(), 2, "small dataset should have 1 local + 1 remote server");
  assert.equal(await page.locator("[data-card='heartbeats'] .monitor-row").count(), 3, "small dataset should have 3 monitors");
  assert.equal(await page.locator("[data-card='routing'] .rule-chip").count(), 4, "small dataset should have 4 domains");
  assert.equal(await page.locator("[data-card='heartbeats'] .monitor-row").first().evaluate(row => row.classList.contains("is-down")), true, "abnormal monitor should sort first with error background");
  assert.equal(await page.locator("[data-card='heartbeats'] .monitor-row").first().locator(".monitor-meta").evaluate(el => el.classList.contains("err")), true, "down monitor metric should be error colored");
  assert.ok((await page.locator("[data-card='traffic-subscription'] [data-op='preview']").textContent()).includes("YAML"), "preview action should keep YAML short text");
  const domainRow = await page.evaluate(() => {
    const card = document.querySelector("[data-card='routing']");
    const input = card.querySelector("#quick-domain-input").getBoundingClientRect();
    const buttons = Array.from(card.querySelectorAll(".domain-input-group .btn-soft")).map(button => ({ text: button.textContent.trim(), rect: button.getBoundingClientRect().toJSON() }));
    const list = card.querySelector(".rules-list");
    return { input: input.toJSON(), buttons, list: { sh: list.scrollHeight, ch: list.clientHeight } };
  });
  for (const button of domainRow.buttons) {
    assert.ok(Math.abs(domainRow.input.top - button.rect.top) <= 4, `domain controls should share one horizontal row: input=${domainRow.input.top} ${button.text}=${button.rect.top}`);
  }
  assert.ok(domainRow.list.sh <= domainRow.list.ch + 1, `small dataset rules-list should not clip: ${JSON.stringify(domainRow.list)}`);
  const smallProto = await page.evaluate(() => Array.from(document.querySelectorAll("[data-card='my-nodes'] .node-proto")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth })));
  for (const item of smallProto) assert.ok(item.sw <= item.cw + 1, `node protocol/port should not be truncated: ${JSON.stringify(item)}`);
  const downRow = page.locator("[data-card='heartbeats'] .monitor-row").first();
  assert.ok((await downRow.locator(".monitor-tags").textContent()).includes("HTTPS"), "down monitor should be tagged HTTPS");
  assert.ok((await downRow.locator(".monitor-tags").textContent()).includes("Sydney Edge"), "down monitor should show its remote server name");
  const longMonitor = await page.evaluate(() => {
    const row = document.querySelector("[data-card='heartbeats'] .monitor-row");
    return Array.from(row.querySelectorAll(".row-name, .monitor-tag, .monitor-meta")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth }));
  });
  for (const item of longMonitor) assert.ok(item.sw <= item.cw + 1, `long monitor text should not truncate at 1440x900: ${JSON.stringify(item)}`);
  // Activity log icon opens logs modal
  await page.locator("[data-card='activity'] [data-op='logs']").click();
  await page.locator(".logs-modal").waitFor();
  assert.ok((await page.locator(".logs-modal .logs-output").textContent())?.length > 0);
  await page.locator(".logs-modal .modal-head button[aria-label='关闭']").click();
  await isClosed(".logs-modal");
  await page.waitForTimeout(200);
  await captureDataset("small");

  // ---------- Grow to LARGE dataset: 8 nodes / 5 remote servers / 10 monitors / 20 domains ----------
  const existingNodes = await api("/api/v1/nodes");
  for (let index = 0; index < 6; index++) {
    await api("/api/v1/nodes", "POST", {
      name: `Large Node ${index + 3}`, protocol: "vless_reality", listen: "0.0.0.0", port: 19010 + index,
      enabled: true, clientName: "default", publicHostOverride: "",
      settings: { handshake_server: "www.microsoft.com", handshake_port: 443, server_name: "www.microsoft.com" },
      outboundId: null
    });
  }
  const extraServers = [
    ["Tokyo Edge", "应用服务", "JP", "203.0.113.21", "2027-08-15"],
    ["HK Relay", "中转", "HK", "203.0.113.22", "2027-05-01"],
    ["SG Backup", "备用", "SG", "203.0.113.23", "2027-06-01"],
    ["Frankfurt Core", "业务", "DE", "203.0.113.24", "2027-09-30"]
  ];
  for (const [name, role, countryCode, host, expiresAt] of extraServers) {
    await api("/api/v1/fleet/servers", "POST", {
      name, role, countryCode, host, billingMode: "bidirectional", resetDay: 1,
      quotaBytes: 512 * 1024 ** 3, expiresAt, notes: ""
    });
  }
  for (let index = 0; index < 7; index++) {
    const isDown = index === 0;
    await api("/api/v1/fleet/monitors", "POST", {
      serverId: 0,
      name: `监控 ${index + 4}`,
      kind: "http",
      target: isDown ? "http://127.0.0.1:2/" : `http://127.0.0.1:18081/${adminPath}/`,
      expectedStatus: 200, intervalSec: 60, timeoutSec: 2, enabled: true
    });
  }
  const overview = await api("/api/v1/fleet/overview");
  const monitored = overview.monitors.find(monitor => monitor.target === "http://127.0.0.1:2/");
  if (monitored) await api(`/api/v1/fleet/monitors/${monitored.id}/check`, "POST");
  const directDomains = Array.from({ length: 10 }, (_, index) => `direct-${index + 1}.example.cn`);
  const proxyDomains = Array.from({ length: 10 }, (_, index) => `proxy-${index + 1}.example.ai`);
  await api("/api/v1/settings/subscription-rules", "PUT", {
    directDomains, proxyDomains, blockQuic: Boolean(currentRules.blockQuic)
  });
  await reloadDashboard();
  assert.equal(await page.locator("[data-card='my-nodes'] .node-row").count(), 8, "large dataset should have 8 nodes");
  assert.equal(await page.locator("[data-card='servers'] .fleet-row").count(), 6, "large dataset should have 5 remote servers + local");
  assert.equal(await page.locator("[data-card='heartbeats'] .monitor-row").count(), 10, "large dataset should have 10 monitors");
  assert.equal(await page.locator("[data-card='routing'] .rule-chip").count(), 20, "large dataset should have 20 domains");
  const scrollInfo = await page.evaluate(() => Object.fromEntries([".node-list", ".fleet-list", ".monitor-list", ".rules-list"].map(selector => {
    const el = document.querySelector(selector);
    return [selector, { sh: el.scrollHeight, ch: el.clientHeight }];
  })));
  for (const [selector, info] of Object.entries(scrollInfo)) {
    assert.ok(info.sh > info.ch, `large dataset list should scroll internally: ${selector} ${JSON.stringify(info)}`);
  }
  const largeProto = await page.evaluate(() => Array.from(document.querySelectorAll("[data-card='my-nodes'] .node-proto")).map(el => ({ text: el.textContent.trim(), sw: el.scrollWidth, cw: el.clientWidth })));
  for (const item of largeProto) assert.ok(item.sw <= item.cw + 1, `large node protocol/port should not be truncated at 1280: ${JSON.stringify(item)}`);
  console.log(`Large internal scroll: ${JSON.stringify(scrollInfo)}`);
  await captureDataset("large");
  for (const key of ["1280x680", "1440x900"]) {
    const smallRects = datasetCardRects.small[key];
    const largeRects = datasetCardRects.large[key];
    for (const [card, smallRect] of Object.entries(smallRects)) {
      const largeRect = largeRects[card];
      assert.ok(Math.abs(largeRect.height - smallRect.height) <= 1, `locked height violated at ${key} for ${card}: small=${smallRect.height} large=${largeRect.height}`);
    }
  }
  console.log(`Locked-geometry invariant verified: all 7 cards match within <=1px between small and large at 1280x680 and 1440x900`);

  // ---------- Narrow split-screen desktop 960x720: nodes card stays locked ----------
  await page.setViewportSize({ width: 960, height: 720 });
  await page.waitForTimeout(200);
  const narrowMetrics = await page.evaluate(() => {
    const nodesCard = document.querySelector("[data-card='my-nodes']");
    const nodeList = nodesCard?.querySelector(".node-list");
    const fleetCard = document.querySelector("[data-card='servers']");
    const fleetList = fleetCard?.querySelector(".fleet-list");
    const monitorsCard = document.querySelector("[data-card='heartbeats']");
    const monitorList = monitorsCard?.querySelector(".monitor-list");
    return {
      sw: document.documentElement.scrollWidth,
      iw: window.innerWidth,
      cardHeight: nodesCard ? Math.round(nodesCard.getBoundingClientRect().height * 10) / 10 : 0,
      sh: nodeList ? nodeList.scrollHeight : 0,
      ch: nodeList ? nodeList.clientHeight : 0,
      fleetCardHeight: fleetCard ? Math.round(fleetCard.getBoundingClientRect().height * 10) / 10 : 0,
      fleetSh: fleetList ? fleetList.scrollHeight : 0,
      fleetCh: fleetList ? fleetList.clientHeight : 0,
      monitorsCardHeight: monitorsCard ? Math.round(monitorsCard.getBoundingClientRect().height * 10) / 10 : 0,
      monitorsSh: monitorList ? monitorList.scrollHeight : 0,
      monitorsCh: monitorList ? monitorList.clientHeight : 0
    };
  });
  assert.ok(narrowMetrics.sw <= narrowMetrics.iw, `narrow 960x720 horizontal overflow: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(Math.abs(narrowMetrics.cardHeight - 208) <= 1, `narrow 960x720 my-nodes card must stay locked at 208px: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(narrowMetrics.sh > narrowMetrics.ch, `narrow 960x720 node-list must scroll internally: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(Math.abs(narrowMetrics.fleetCardHeight - 368) <= 1, `narrow 960x720 servers card must stay locked at 368px: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(narrowMetrics.fleetSh > narrowMetrics.fleetCh, `narrow 960x720 fleet-list must scroll internally: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(Math.abs(narrowMetrics.monitorsCardHeight - 248) <= 1, `narrow 960x720 heartbeats card must stay locked at 248px: ${JSON.stringify(narrowMetrics)}`);
  assert.ok(narrowMetrics.monitorsSh > narrowMetrics.monitorsCh, `narrow 960x720 monitor-list must scroll internally: ${JSON.stringify(narrowMetrics)}`);
  await page.screenshot({ path: join(shotDir, "narrow-960x720-light.png"), fullPage: false });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForTimeout(150);

  // ---------- Mobile 390x844: zero horizontal overflow ----------
  const mobile = await context.newPage();
  trackErrors(mobile);
  await mobile.setViewportSize({ width: 390, height: 844 });
  await mobile.goto(`${baseURL}/${adminPath}/`, { waitUntil: "domcontentloaded" });
  await mobile.locator(".workspace .dashboard-grid").waitFor();
  await mobile.waitForTimeout(300);
  const mobileFits = async label => {
    const result = await mobile.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth }));
    assert.ok(result.sw <= result.iw, `mobile ${label} horizontal overflow: scrollWidth=${result.sw} innerWidth=${result.iw}`);
  };
  await mobileFits("single page");
  const mobileNodesMetrics = await mobile.evaluate(() => {
    const nodesCard = document.querySelector("[data-card='my-nodes']");
    const nodeList = nodesCard?.querySelector(".node-list");
    const fleetCard = document.querySelector("[data-card='servers']");
    const fleetList = fleetCard?.querySelector(".fleet-list");
    const monitorsCard = document.querySelector("[data-card='heartbeats']");
    const monitorList = monitorsCard?.querySelector(".monitor-list");
    return {
      cardHeight: nodesCard ? Math.round(nodesCard.getBoundingClientRect().height * 10) / 10 : 0,
      sh: nodeList ? nodeList.scrollHeight : 0,
      ch: nodeList ? nodeList.clientHeight : 0,
      fleetCardHeight: fleetCard ? Math.round(fleetCard.getBoundingClientRect().height * 10) / 10 : 0,
      fleetSh: fleetList ? fleetList.scrollHeight : 0,
      fleetCh: fleetList ? fleetList.clientHeight : 0,
      monitorsCardHeight: monitorsCard ? Math.round(monitorsCard.getBoundingClientRect().height * 10) / 10 : 0,
      monitorsSh: monitorList ? monitorList.scrollHeight : 0,
      monitorsCh: monitorList ? monitorList.clientHeight : 0
    };
  });
  assert.ok(Math.abs(mobileNodesMetrics.cardHeight - 208) <= 1, `mobile my-nodes card must stay locked at 208px: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.ok(mobileNodesMetrics.sh > mobileNodesMetrics.ch, `mobile node-list must scroll internally: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.ok(Math.abs(mobileNodesMetrics.fleetCardHeight - 368) <= 1, `mobile servers card must stay locked at 368px: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.ok(mobileNodesMetrics.fleetSh > mobileNodesMetrics.fleetCh, `mobile fleet-list must scroll internally: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.ok(Math.abs(mobileNodesMetrics.monitorsCardHeight - 248) <= 1, `mobile heartbeats card must stay locked at 248px: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.ok(mobileNodesMetrics.monitorsSh > mobileNodesMetrics.monitorsCh, `mobile monitor-list must scroll internally: ${JSON.stringify(mobileNodesMetrics)}`);
  assert.equal(await mobile.locator(".drawer, .drawer-backdrop, [data-drawer]").count(), 0);
  assert.equal(await mobile.locator(".dashboard-grid .card").count(), 7, "mobile should stack all seven cards");
  const mobileColumns = await mobile.locator(".dashboard-grid").evaluate(element => getComputedStyle(element).gridTemplateColumns.split(" ").length);
  assert.equal(mobileColumns, 1, "mobile should stack into one column");
  const mobileFleet = await mobile.evaluate(() => Array.from(document.querySelectorAll(".fleet-row")).map(row => {
    const metrics = row.querySelectorAll(".mini-metric");
    const traffic = metrics[2];
    const value = traffic?.querySelector(".mini-head b");
    return {
      cols: getComputedStyle(row).gridTemplateColumns.split(" ").length,
      trafficSpan: traffic ? Math.round(traffic.getBoundingClientRect().width) : 0,
      rowWidth: Math.round(row.getBoundingClientRect().width),
      text: value?.textContent?.trim() || "",
      sw: value?.scrollWidth || 0,
      cw: value?.clientWidth || 0,
      labelDisplay: getComputedStyle(metrics[0]?.querySelector(".mini-mobile-label")).display
    };
  }));
  for (const item of mobileFleet) {
    assert.equal(item.cols, 2, `mobile fleet metrics should use two columns: ${JSON.stringify(item)}`);
    assert.ok(item.labelDisplay !== "none", `mobile fleet metric labels should be visible: ${JSON.stringify(item)}`);
    assert.ok(item.sw <= item.cw + 1, `mobile monthly traffic value should not truncate: ${JSON.stringify(item)}`);
    assert.ok(item.trafficSpan >= item.rowWidth - 32, `mobile traffic metric should span the full row: ${JSON.stringify(item)}`);
  }
  await mobile.screenshot({ path: join(shotDir, "mobile-390x844-light.png"), fullPage: false });
  await mobile.locator("[data-card='traffic-subscription'] [data-op='qr']").click();
  await mobile.locator(".modal-qr").waitFor();
  await mobileFits("qr modal");
  const qrBox = await mobile.locator(".modal-qr").boundingBox();
  assert.ok(qrBox && qrBox.x >= 0 && qrBox.x + qrBox.width <= 390, `mobile QR modal should fit viewport: ${JSON.stringify(qrBox)}`);
  await mobile.locator(".modal-qr .modal-head button[aria-label='关闭']").click();
  await mobile.locator(".modal-qr").waitFor({ state: "detached" });
  await mobile.close();

  // ---------- Language switch + logout -> minimal login card ----------
  await page.locator(".top-ops [data-op='settings']").click();
  await page.locator(".settings-modal").waitFor();
  await page.locator(".settings-modal .settings-nav [data-category='basic']").click();
  await page.locator(".settings-modal .settings-language .dropdown-trigger").click();
  await page.locator("#global-language-menu [data-value='en']").click();
  await page.waitForTimeout(300);
  await page.locator(".settings-modal .modal-head button[aria-label='Close']").click();
  await isClosed(".settings-modal");
  await page.locator(".logout-button").click();
  const loginCard = page.locator(".auth-card");
  await loginCard.waitFor();
  assert.equal(await loginCard.locator("h2").textContent(), "Sign in");
  browserErrors.length = 0;

  assert.deepEqual(browserErrors, [], `browser errors: ${browserErrors.join(" | ")}`);
  console.log("J-UI v1.8 locked-geometry single-page browser smoke passed");
  console.log(`Screenshots: small/large × 1280x680,1440x900,1920x1080 light + 1280x680 dark + mobile-390x844-light in ${shotDir}`);
  console.log(`Modal screenshots: common-nodes-light.png, common-nodes-dark.png in ${modalShotDir}`);
} catch (caught) {
  await page.screenshot({ path: join(shotDir, "failure.png"), fullPage: true }).catch(() => undefined);
  console.error(`Browser smoke failed at ${page.url()}`);
  throw caught;
} finally {
  await context.close();
  await browser.close();
}

import { createApp, nextTick, type App as VueApp } from "vue";
import { afterEach, describe, expect, it } from "vitest";
import CountryFlag from "./CountryFlag.vue";
import {
  ensureAllCountryFlags,
  ISO_COUNTRY_CODES,
  isAllCountryFlagsLoaded,
  resolveCountryFlag
} from "../countries";

let mountedApp: VueApp<Element> | null = null;

afterEach(() => {
  mountedApp?.unmount();
  mountedApp = null;
  document.body.innerHTML = "";
});

async function mountFlag(code?: string): Promise<HTMLElement> {
  const host = document.createElement("div");
  document.body.appendChild(host);
  mountedApp = createApp(CountryFlag, { code });
  mountedApp.mount(host);
  await nextTick();
  const el = host.querySelector(".country-flag");
  if (!(el instanceof HTMLElement)) {
    throw new Error("expected .country-flag element");
  }
  return el;
}

describe("CountryFlag", () => {
  it("renders common VPS flags synchronously before the lazy full pack loads", async () => {
    for (const code of ["SG", "AU", "US", "GB", "JP", "CN", "HK", "TW", "DE"]) {
      const flag = resolveCountryFlag(code);
      expect(flag.isFallback, `${code} should be inlined synchronously`).toBe(false);
    }
    const el = await mountFlag("SG");
    expect(el.hasAttribute("data-flag-fallback")).toBe(false);
    expect(el.querySelector("svg")?.children.length ?? 0).toBeGreaterThan(0);
  });

  it("lazy-loads uncommon regions and resolves all 249 ISO country codes to CSP-safe SVGs", async () => {
    const gmEl = await mountFlag("GM");
    await ensureAllCountryFlags();
    await nextTick();
    expect(isAllCountryFlagsLoaded()).toBe(true);
    expect(gmEl.hasAttribute("data-flag-fallback")).toBe(false);
    expect(gmEl.querySelector("svg")?.children.length ?? 0).toBeGreaterThan(0);

    expect(ISO_COUNTRY_CODES).toHaveLength(249);
    const forbidden = /\bstyle\s*=|<style\b|\bid\s*=|url\(#|<script\b|<text\b/i;

    for (const code of ISO_COUNTRY_CODES) {
      const flag = resolveCountryFlag(code);
      expect(flag.isFallback, `${code} should not fall back`).toBe(false);
      const parts = flag.viewBox.trim().split(/\s+/).map(Number);
      expect(parts, `${code} viewBox should have 4 numbers`).toHaveLength(4);
      expect(parts.every(Number.isFinite), `${code} viewBox values should be finite`).toBe(true);
      expect(parts[2], `${code} viewBox width should be positive`).toBeGreaterThan(0);
      expect(parts[3], `${code} viewBox height should be positive`).toBeGreaterThan(0);
      expect(flag.body.trim().length, `${code} body should not be empty`).toBeGreaterThan(0);
      expect(forbidden.test(flag.body), `${code} body must be CSP/ID safe`).toBe(false);
    }
  });

  it("renders representative flags including previously missing regions", async () => {
    await ensureAllCountryFlags();
    const samples = [
      "GM", "GN", "GP", "GQ", "GS", "GR",
      "SG", "AU", "CN", "US", "GB", "NO",
      "DK", "FI", "MO", "HK", "TW"
    ];

    for (const code of samples) {
      const el = await mountFlag(code);
      expect(el.getAttribute("aria-label")).toBe(`${code} flag`);
      expect(el.hasAttribute("data-flag-fallback")).toBe(false);
      expect(el.textContent?.trim()).toBe("");
      const svg = el.querySelector("svg");
      expect(svg, `${code} should render svg`).not.toBeNull();
      expect(svg?.children.length ?? 0, `${code} svg should have child shapes`).toBeGreaterThan(0);
      mountedApp?.unmount();
      mountedApp = null;
      document.body.innerHTML = "";
    }
  });

  it("normalizes whitespace and casing and safely falls back for invalid keys", async () => {
    expect(resolveCountryFlag(" sg ")).toEqual(resolveCountryFlag("SG"));

    for (const bad of ["", "ZZ", "default", "__esModule", "toString", "constructor"]) {
      const resolved = resolveCountryFlag(bad);
      expect(resolved.isFallback, `${JSON.stringify(bad)} should fall back`).toBe(true);

      const el = await mountFlag(bad);
      expect(el.getAttribute("data-flag-fallback")).toBe("true");
      expect(el.querySelector("svg")).not.toBeNull();
      mountedApp?.unmount();
      mountedApp = null;
      document.body.innerHTML = "";
    }
  });
});

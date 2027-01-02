<script setup lang="ts">
import { computed } from "vue";

const props = defineProps<{ code?: string }>();

const BG = (fill: string) => `<rect width="24" height="18" fill="${fill}"/>`;
const H = (...colors: string[]) => colors.map((color, index) =>
  `<rect y="${(18 / colors.length * index).toFixed(2)}" width="24" height="${(18 / colors.length + 0.05).toFixed(2)}" fill="${color}"/>`).join("");
const V = (...colors: string[]) => colors.map((color, index) =>
  `<rect x="${(24 / colors.length * index).toFixed(2)}" y="0" width="${(24 / colors.length + 0.05).toFixed(2)}" height="18" fill="${color}"/>`).join("");
const C = (cx: number, cy: number, r: number, fill: string) => `<circle cx="${cx}" cy="${cy}" r="${r}" fill="${fill}"/>`;
const UNION = `<rect width="12" height="9" fill="#012169"/><path d="M0 0l12 9M12 0L0 9" stroke="#ffffff" stroke-width="2"/><path d="M0 0l12 9M12 0L0 9" stroke="#c8102e" stroke-width="1"/><path d="M6 0v9M0 4.5h12" stroke="#ffffff" stroke-width="2.6"/><path d="M6 0v9M0 4.5h12" stroke="#c8102e" stroke-width="1.3"/>`;
const STRIPES_US = Array.from({ length: 13 }, (_, index) =>
  `<rect y="${(index * 18 / 13).toFixed(2)}" width="24" height="${(18 / 13 + 0.05).toFixed(2)}" fill="${index % 2 ? "#ffffff" : "#b22234"}"/>`).join("");

const FLAGS: Record<string, string> = {
  SG: `${BG("#ffffff")}${H("#ed2939", "#ffffff")}${C(6, 4.5, 2.7, "#ffffff")}${C(7.2, 4.5, 2.3, "#ed2939")}${C(8.6, 2.9, 0.42, "#ffffff")}${C(9.8, 4, 0.42, "#ffffff")}${C(9.4, 5.3, 0.42, "#ffffff")}${C(7.7, 5.8, 0.42, "#ffffff")}${C(8.2, 3.9, 0.42, "#ffffff")}`,
  AU: `${BG("#00247d")}${UNION}${C(6, 13.6, 1.2, "#ffffff")}${C(18, 3.8, 0.9, "#ffffff")}${C(20.4, 7, 0.9, "#ffffff")}${C(18, 10.6, 0.9, "#ffffff")}${C(15.8, 13.6, 0.7, "#ffffff")}${C(19.6, 12.4, 0.55, "#ffffff")}`,
  US: `${STRIPES_US}<rect width="10.5" height="9.7" fill="#3c3b6e"/>${[2.2, 4.4, 6.6, 8.8].map(x => [1.8, 3.6, 5.4, 7.2].map(y => C(x, y, 0.42, "#ffffff")).join("")).join("")}`,
  GB: `${BG("#012169")}<path d="M0 0l24 18M24 0L0 18" stroke="#ffffff" stroke-width="4"/><path d="M0 0l24 18M24 0L0 18" stroke="#c8102e" stroke-width="2"/><path d="M12 0v18M0 9h24" stroke="#ffffff" stroke-width="6"/><path d="M12 0v18M0 9h24" stroke="#c8102e" stroke-width="3.4"/>`,
  JP: `${BG("#ffffff")}${C(12, 9, 5, "#bc002d")}`,
  CN: `${BG("#de2910")}${C(4.6, 4.4, 1.6, "#ffde00")}${C(8.2, 2.2, 0.5, "#ffde00")}${C(9.6, 4.2, 0.5, "#ffde00")}${C(9.4, 6.4, 0.5, "#ffde00")}${C(8, 8, 0.5, "#ffde00")}`,
  HK: `${BG("#de2910")}${C(12, 9, 2, "#ffffff")}${C(12, 5.4, 1.5, "#ffffff")}${C(15.4, 7.4, 1.5, "#ffffff")}${C(14.1, 11.4, 1.5, "#ffffff")}${C(9.9, 11.4, 1.5, "#ffffff")}${C(8.6, 7.4, 1.5, "#ffffff")}`,
  TW: `${BG("#fe0000")}<rect width="12" height="9" fill="#000095"/>${C(6, 4.5, 2.4, "#ffffff")}${C(6, 4.5, 1.3, "#000095")}`,
  DE: H("#000000", "#dd0000", "#ffce00"),
  FR: V("#002395", "#ffffff", "#ed2939"),
  NL: H("#ae1c28", "#ffffff", "#21468b"),
  CA: `${V("#d80621", "#ffffff", "#d80621")}<path d="M12 4l1 2.2 2.2-.6-.8 2.4 2 1.4-2.2.5.3 2.3L12 11.2 9.5 12.2l.3-2.3-2.2-.5 2-1.4-.8-2.4 2.2.6z" fill="#d80621"/>`,
  KR: `${BG("#ffffff")}${C(12, 9, 3, "#cd2e3a")}<path d="M9 9a3 3 0 0 0 6 0 3 3 0 0 1-6 0Z" fill="#0047a0"/><path d="M4.2 4.6l3 2M5 3.2l3 2M18.8 13.4l-3-2M19 14.8l-3-2M5 13.4l3-2M4.2 14.8l3-2M18.8 3.2l-3 2M19 4.6l-3 2" stroke="#000000" stroke-width="0.8"/>`,
  IN: `${H("#ff9933", "#ffffff", "#138808")}${C(12, 9, 1.9, "none")}<circle cx="12" cy="9" r="1.8" fill="none" stroke="#000080" stroke-width="0.7"/>${C(12, 9, 0.5, "#000080")}`,
  ID: H("#ce1126", "#ffffff"),
  MY: `${BG("#ffffff")}${Array.from({ length: 7 }, (_, index) => `<rect y="${(index * 18 / 14).toFixed(2)}" width="24" height="${(18 / 14 + 0.05).toFixed(2)}" fill="#cc0001"/>`).join("")}<rect width="12" height="9.7" fill="#010066"/>${C(5.4, 4.8, 2.2, "#ffcc00")}${C(6.4, 4.8, 1.8, "#010066")}${C(8.8, 4.8, 0.9, "#ffcc00")}`,
  TH: `${BG("#a51931")}<rect y="3" width="24" height="3" fill="#f4f5f8"/><rect y="6" width="24" height="6" fill="#2d2a4a"/><rect y="12" width="24" height="3" fill="#f4f5f8"/>`,
  VN: `${BG("#da251d")}${C(12, 9, 2.6, "#ffff00")}`,
  PH: `${BG("#0038a8")}<rect y="9" width="24" height="9" fill="#ce1126"/><polygon points="0,0 10,9 0,18" fill="#ffffff"/>${C(3.4, 9, 1, "#fcd116")}`,
  RU: H("#ffffff", "#0039a6", "#d52b1e"),
  TR: `${BG("#e30a17")}${C(9.6, 9, 3.4, "#ffffff")}${C(10.8, 9, 2.8, "#e30a17")}${C(16, 9, 1, "#ffffff")}`,
  BR: `${BG("#009c3b")}<polygon points="12,2.5 22,9 12,15.5 2,9" fill="#ffdf00"/>${C(12, 9, 2.8, "#002776")}`,
  AE: `${BG("#00732f")}<rect y="6" width="24" height="6" fill="#ffffff"/><rect y="12" width="24" height="6" fill="#000000"/><rect width="6" height="18" fill="#ff0000"/>`,
  CH: `${BG("#d52b1e")}<rect x="10.4" y="4" width="3.2" height="10" fill="#ffffff"/><rect x="7" y="7.4" width="10" height="3.2" fill="#ffffff"/>`,
  SE: `${BG("#006aa7")}<rect x="7" width="3" height="18" fill="#fecc00"/><rect y="7.5" width="24" height="3" fill="#fecc00"/>`,
  NZ: `${BG("#00247d")}${UNION}${C(18, 4.2, 0.8, "#cc142b")}${C(20.6, 7, 0.8, "#cc142b")}${C(18, 10.4, 0.8, "#cc142b")}${C(15.6, 13.5, 0.7, "#cc142b")}`,
  IT: V("#009246", "#ffffff", "#ce2b37"),
  ES: `${H("#aa151b", "#f1bf00", "#aa151b")}`,
  PL: H("#ffffff", "#dc143c"),
  UA: H("#0057b7", "#ffd700"),
  IL: `${BG("#ffffff")}<rect y="2.4" width="24" height="2.2" fill="#0038b8"/><rect y="13.4" width="24" height="2.2" fill="#0038b8"/><circle cx="12" cy="9" r="2.6" fill="none" stroke="#0038b8" stroke-width="0.9"/>`,
  IE: V("#169b62", "#ffffff", "#ff883e"),
  PT: `${V("#006600", "#ff0000")}${C(9.6, 9, 2.2, "#ffff00")}`,
  BE: V("#000000", "#fdda24", "#ef3340"),
  AT: H("#ed2939", "#ffffff", "#ed2939"),
  CZ: `${BG("#ffffff")}<rect y="9" width="24" height="9" fill="#d7141a"/><polygon points="0,0 11,9 0,18" fill="#11457e"/>`,
  RO: V("#002b7f", "#fcd116", "#ce1126"),
  GR: `${BG("#0d5eaf")}${Array.from({ length: 9 }, (_, index) => index % 2 === 1 ? `<rect y="${(index * 2).toFixed(2)}" width="24" height="2" fill="#ffffff"/>` : "").join("")}<rect width="10" height="10" fill="#0d5eaf"/><rect x="4.2" width="1.6" height="10" fill="#ffffff"/><rect y="4.2" width="10" height="1.6" fill="#ffffff"/>`,
  ZA: `${BG("#ffffff")}<rect width="24" height="6" fill="#de3831"/><rect y="12" width="24" height="6" fill="#002395"/><rect y="7" width="24" height="4" fill="#007a4d"/><polygon points="0,0 9,9 0,18" fill="#000000"/>`,
  MX: `${V("#006847", "#ffffff", "#ce1126")}${C(12, 9, 1.8, "#8b5a2b")}`,
  AR: H("#74acdf", "#ffffff", "#74acdf") + C(12, 9, 1.5, "#f6b40e"),
  CL: `${BG("#ffffff")}<rect y="9" width="24" height="9" fill="#d52b1e"/><rect width="9" height="9" fill="#0039a6"/>${C(4.5, 4.5, 1.3, "#ffffff")}`,
  CO: H("#fcd116", "#fcd116", "#003893", "#ce1126"),
  EG: H("#ce1126", "#ffffff", "#000000") + C(12, 9, 1.2, "#c09300"),
  NG: V("#008751", "#ffffff", "#008751"),
  KE: `${BG("#000000")}<rect y="6" width="24" height="1.5" fill="#ffffff"/><rect y="7" width="24" height="4" fill="#bb0000"/><rect y="11" width="24" height="1.5" fill="#ffffff"/><rect y="12" width="24" height="6" fill="#006600"/>${C(12, 9, 2, "#bb0000")}`,
  PK: `${BG("#01411c")}<rect width="6" height="18" fill="#ffffff"/>${C(13.4, 9, 3.4, "#ffffff")}${C(14.8, 9, 2.7, "#01411c")}${C(18, 6.4, 0.8, "#ffffff")}`,
  BD: `${BG("#006a4e")}${C(11.4, 9, 4, "#f42a41")}`,
  MM: `${H("#fecb00", "#34b233", "#ea2839")}${C(12, 9, 2.4, "#ffffff")}`,
  KH: `${H("#032ea1", "#e00025", "#032ea1")}${C(12, 9, 2.4, "#ffffff")}`,
  LA: `${H("#ce1126", "#002868", "#ce1126")}${C(12, 9, 2.6, "#ffffff")}`,
  MN: `${V("#c4272f", "#015197", "#c4272f")}${C(6, 9, 1.5, "#f9cf02")}`,
  KZ: `${BG("#00afca")}${C(12, 9, 2.4, "#fec50c")}`,
  IR: `${H("#239f40", "#ffffff", "#da0000")}${C(12, 9, 1.4, "#da0000")}`,
  SA: `${BG("#006c35")}${C(12, 10, 2.2, "#ffffff")}`,
  QA: `${BG("#ffffff")}<path d="M8 0h16v18H8l3-2-3-2 3-2-3-2 3-2-3-2 3-2z" fill="#8a1538"/>`,
  KW: `${H("#007a3d", "#ffffff", "#ce1126")}<polygon points="0,0 7,0 7,18 0,18" fill="#000000"/>`,
  JO: `${H("#000000", "#ffffff", "#007a3d")}<polygon points="0,0 9,9 0,18" fill="#ce1126"/>${C(3, 9, 0.9, "#ffffff")}`,
  LB: `${H("#ed1c24", "#ffffff", "#ed1c24")}<path d="M12 5l2.4 4h-1.4l1.6 3.4h-5.2L11 9h-1.4z" fill="#00a651"/>`,
  CY: `${BG("#ffffff")}<path d="M7 10c2-4 8-4 10 0-2 4-8 4-10 0z" fill="#d57800"/>`,
  MT: V("#ffffff", "#cf142b"),
  IS: `${BG("#02529c")}<rect x="7" width="4" height="18" fill="#ffffff"/><rect y="7" width="24" height="4" fill="#ffffff"/><rect x="8" width="2" height="18" fill="#dc1e35"/><rect y="8" width="24" height="2" fill="#dc1e35"/>`,
  EE: H("#0072ce", "#000000", "#ffffff"),
  LV: H("#9e3039", "#ffffff", "#9e3039"),
  LT: H("#fdb913", "#006a44", "#c1272d"),
  SK: `${H("#ffffff", "#0b4ea2", "#ee1c25")}${C(8.4, 7.4, 2, "#ee1c25")}`,
  HU: H("#ce2939", "#ffffff", "#477050"),
  BG: H("#ffffff", "#00966e", "#d62612"),
  HR: `${H("#ff0000", "#ffffff", "#171796")}${C(12, 9, 2, "#ff0000")}`,
  SI: `${H("#ffffff", "#0000ff", "#ff0000")}${C(8.4, 7.4, 1.5, "#ffffff")}`,
  RS: `${H("#c6363c", "#0c4076", "#ffffff")}${C(9, 7.2, 1.8, "#c6363c")}`,
  BA: `${BG("#002395")}<polygon points="9,0 24,18 9,18" fill="#fecb00"/>${C(5.5, 3.5, 0.6, "#ffffff")}${C(5.5, 7, 0.6, "#ffffff")}${C(5.5, 10.5, 0.6, "#ffffff")}${C(5.5, 14, 0.6, "#ffffff")}`,
  AL: `${BG("#e41e20")}${C(12, 9, 3, "#000000")}`,
  MK: `${BG("#d20000")}${C(12, 9, 2.6, "#ffe600")}<path d="M12 9L1 3M12 9l11-6M12 9L1 15M12 9l11 6M12 9H0M12 9h12" stroke="#ffe600" stroke-width="1.1"/>`,
  MD: `${V("#0046ae", "#ffd200", "#cc092f")}${C(12, 9, 1.8, "#7a4b1e")}`,
  GE: `${BG("#ffffff")}<path d="M12 0v18M0 9h24" stroke="#ff0000" stroke-width="3"/><rect x="9.5" y="2" width="5" height="2" fill="#ff0000"/><rect x="9.5" y="14" width="5" height="2" fill="#ff0000"/><rect x="2" y="6.5" width="5" height="2" fill="#ff0000"/><rect x="17" y="6.5" width="5" height="2" fill="#ff0000"/>`,
  AM: H("#d90012", "#0033a0", "#f2a800"),
  AZ: `${H("#00b5e2", "#ef3340", "#509e2f")}${C(8.4, 9, 2.2, "#ffffff")}${C(9.4, 9, 1.8, "#ef3340")}`,
  UZ: `${H("#0099b5", "#ffffff", "#1eb53a")}<rect y="5.8" width="24" height="0.7" fill="#ce1126"/><rect y="11.5" width="24" height="0.7" fill="#ce1126"/>${C(4, 3, 1.2, "#ffffff")}`
};

const FALLBACK = `<rect width="24" height="18" fill="#e8ecf2"/><circle cx="12" cy="9" r="5.2" fill="none" stroke="#64748b" stroke-width="1.3"/><path d="M6.8 9h10.4M12 3.8c2.4 2.8 2.4 7.6 0 10.4M12 3.8c-2.4 2.8-2.4 7.6 0 10.4" fill="none" stroke="#64748b" stroke-width="1"/>`;

const normalized = computed(() => (props.code || "").trim().toUpperCase());
const markup = computed(() => FLAGS[normalized.value] || FALLBACK);
</script>

<template>
  <span class="country-flag" role="img" :aria-label="normalized ? `${normalized} flag` : 'unknown flag'">
    <svg viewBox="0 0 24 18" aria-hidden="true" focusable="false" v-html="markup"></svg>
  </span>
</template>

<style scoped>
.country-flag {
  display: inline-flex;
  flex: 0 0 auto;
  width: 16px;
  height: 12px;
  overflow: hidden;
  border-radius: 2px;
  box-shadow: 0 0 0 1px rgba(15, 23, 42, 0.14);
  background: #e8ecf2;
}
.country-flag svg { display: block; width: 100%; height: 100%; }
</style>

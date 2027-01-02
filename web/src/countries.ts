import * as rawFlagSvgs from "country-flag-icons/string/3x2";

export const ISO_COUNTRY_CODES: readonly string[] =
  "AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW".split(" ");

export interface ParsedCountryFlag {
  viewBox: string;
  body: string;
  isFallback: boolean;
}

const REGION_CODE_RE = /^[A-Z]{2}(?:-[A-Z0-9]{2,3})?$/;
const SVG_RE = /^<svg\b[^>]*\bviewBox="([^"]+)"[^>]*>([\s\S]*)<\/svg>\s*$/i;

const FALLBACK_FLAG: ParsedCountryFlag = {
  viewBox: "0 0 24 16",
  body: '<rect width="24" height="16" fill="#e8ecf2"/><circle cx="12" cy="8" r="4.8" fill="none" stroke="#64748b" stroke-width="1.2"/><path d="M7.2 8h9.6M12 3.2c2.2 2.6 2.2 7 0 9.6M12 3.2c-2.2 2.6-2.2 7 0 9.6" fill="none" stroke="#64748b" stroke-width="1"/>',
  isFallback: true
};

const flagMap = rawFlagSvgs as Readonly<Record<string, unknown>>;
const parsedCache = new Map<string, ParsedCountryFlag>();

export function resolveCountryFlag(code?: string): ParsedCountryFlag {
  const normalized = (code || "").trim().toUpperCase();
  if (!normalized || !REGION_CODE_RE.test(normalized)) {
    return FALLBACK_FLAG;
  }
  const cached = parsedCache.get(normalized);
  if (cached) {
    return cached;
  }
  if (!Object.prototype.hasOwnProperty.call(flagMap, normalized)) {
    return FALLBACK_FLAG;
  }
  const raw = flagMap[normalized];
  if (typeof raw !== "string") {
    return FALLBACK_FLAG;
  }
  const match = raw.match(SVG_RE);
  if (!match || !match[2].trim()) {
    return FALLBACK_FLAG;
  }
  const parsed: ParsedCountryFlag = {
    viewBox: match[1],
    body: match[2],
    isFallback: false
  };
  parsedCache.set(normalized, parsed);
  return parsed;
}

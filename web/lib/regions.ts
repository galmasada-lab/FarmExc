import { COUNTRIES } from "./countries";
import type { OfficialSeries } from "./official";

// Food index and country pages: the farm-region point used for each country's weather, the
// exchange products that match official commodities, and helpers that group official series.

/** A farming region (or the capital where farming surrounds it) per country, for the weather card. */
export const FARM_POINTS: Record<string, { place: string; lat: string; lon: string }> = {
  // WFP price countries (marketintel defaultWFP)
  KE: { place: "Nakuru", lat: "-0.30", lon: "36.07" },
  NG: { place: "Kano", lat: "12.00", lon: "8.52" },
  ET: { place: "Adama", lat: "8.54", lon: "39.27" },
  UG: { place: "Mbale", lat: "1.08", lon: "34.18" },
  TZ: { place: "Dodoma", lat: "-6.16", lon: "35.75" },
  GH: { place: "Tamale", lat: "9.40", lon: "-0.84" },
  SN: { place: "Kaolack", lat: "14.15", lon: "-16.07" },
  ML: { place: "Ségou", lat: "13.43", lon: "-6.26" },
  BF: { place: "Bobo-Dioulasso", lat: "11.18", lon: "-4.30" },
  NE: { place: "Maradi", lat: "13.50", lon: "7.10" },
  SD: { place: "Wad Madani", lat: "14.40", lon: "33.52" },
  SO: { place: "Baidoa", lat: "3.11", lon: "43.65" },
  MZ: { place: "Nampula", lat: "-15.12", lon: "39.27" },
  MW: { place: "Lilongwe", lat: "-13.96", lon: "33.79" },
  ZM: { place: "Lusaka", lat: "-15.39", lon: "28.32" },
  ZW: { place: "Harare", lat: "-17.83", lon: "31.05" },
  MG: { place: "Antsirabe", lat: "-19.87", lon: "47.03" },
  BD: { place: "Bogura", lat: "24.85", lon: "89.37" },
  PK: { place: "Faisalabad", lat: "31.42", lon: "73.08" },
  AF: { place: "Kunduz", lat: "36.73", lon: "68.86" },
  NP: { place: "Chitwan", lat: "27.53", lon: "84.35" },
  LK: { place: "Anuradhapura", lat: "8.31", lon: "80.40" },
  MM: { place: "Mandalay", lat: "21.96", lon: "96.08" },
  PH: { place: "Nueva Ecija", lat: "15.58", lon: "121.00" },
  ID: { place: "Central Java", lat: "-7.15", lon: "110.14" },
  HT: { place: "Artibonite", lat: "19.17", lon: "-72.42" },
  GT: { place: "Chimaltenango", lat: "14.66", lon: "-90.82" },
  HN: { place: "Comayagua", lat: "14.45", lon: "-87.64" },
  CO: { place: "Tolima", lat: "4.44", lon: "-75.23" },
  YE: { place: "Sana'a", lat: "15.37", lon: "44.19" },
  SY: { place: "Aleppo", lat: "36.20", lon: "37.16" },
  LB: { place: "Bekaa Valley", lat: "33.85", lon: "35.90" },
  JO: { place: "Irbid", lat: "32.56", lon: "35.85" },
  IQ: { place: "Mosul", lat: "36.34", lon: "43.13" },
  UA: { place: "Poltava", lat: "49.59", lon: "34.55" },
  // EU member states (eu-agrifood)
  AT: { place: "Lower Austria", lat: "48.20", lon: "15.63" },
  BE: { place: "Gembloux", lat: "50.56", lon: "4.69" },
  BG: { place: "Pleven", lat: "43.42", lon: "24.61" },
  HR: { place: "Osijek", lat: "45.55", lon: "18.69" },
  CY: { place: "Nicosia", lat: "35.17", lon: "33.36" },
  CZ: { place: "Hradec Králové", lat: "50.21", lon: "15.83" },
  DK: { place: "Odense", lat: "55.40", lon: "10.39" },
  EE: { place: "Tartu", lat: "58.38", lon: "26.72" },
  FI: { place: "Seinäjoki", lat: "62.79", lon: "22.84" },
  FR: { place: "Beauce", lat: "48.30", lon: "1.60" },
  DE: { place: "Magdeburg", lat: "52.13", lon: "11.63" },
  GR: { place: "Larissa", lat: "39.64", lon: "22.42" },
  HU: { place: "Szeged", lat: "46.25", lon: "20.15" },
  IE: { place: "Kilkenny", lat: "52.65", lon: "-7.25" },
  IT: { place: "Po Valley", lat: "45.07", lon: "9.70" },
  LV: { place: "Jelgava", lat: "56.65", lon: "23.72" },
  LT: { place: "Šiauliai", lat: "55.93", lon: "23.31" },
  LU: { place: "Ettelbruck", lat: "49.85", lon: "6.10" },
  MT: { place: "Rabat (Malta)", lat: "35.88", lon: "14.40" },
  NL: { place: "Flevoland", lat: "52.53", lon: "5.60" },
  PL: { place: "Poznań", lat: "52.41", lon: "16.93" },
  PT: { place: "Santarém", lat: "39.24", lon: "-8.69" },
  RO: { place: "Bărăgan", lat: "44.56", lon: "27.36" },
  SK: { place: "Nitra", lat: "48.31", lon: "18.09" },
  SI: { place: "Murska Sobota", lat: "46.66", lon: "16.17" },
  ES: { place: "Valladolid", lat: "41.65", lon: "-4.72" },
  SE: { place: "Skåne", lat: "55.70", lon: "13.40" },
  // Other large producers and pilot countries
  US: { place: "Des Moines, Iowa", lat: "41.59", lon: "-93.62" },
  IN: { place: "Pune", lat: "18.52", lon: "73.86" },
  IL: { place: "Hula Valley", lat: "33.10", lon: "35.61" },
  BR: { place: "Sorriso, Mato Grosso", lat: "-12.55", lon: "-55.71" },
  AR: { place: "Pergamino", lat: "-33.89", lon: "-60.57" },
  CN: { place: "Zhengzhou", lat: "34.75", lon: "113.63" },
  AU: { place: "Wagga Wagga", lat: "-35.12", lon: "147.37" },
  CA: { place: "Regina", lat: "50.45", lon: "-104.61" },
  MX: { place: "Culiacán", lat: "24.81", lon: "-107.39" },
  ZA: { place: "Bothaville", lat: "-27.39", lon: "26.62" },
  EG: { place: "Nile Delta", lat: "30.80", lon: "31.00" },
  MA: { place: "Meknès", lat: "33.90", lon: "-5.55" },
  TR: { place: "Konya", lat: "37.87", lon: "32.48" },
  RU: { place: "Krasnodar", lat: "45.04", lon: "38.98" },
  KZ: { place: "Kostanay", lat: "53.21", lon: "63.62" },
  GB: { place: "Lincolnshire", lat: "53.10", lon: "-0.20" },
  VN: { place: "Mekong Delta", lat: "10.03", lon: "105.78" },
  TH: { place: "Suphan Buri", lat: "14.47", lon: "100.12" },
  RW: { place: "Musanze", lat: "-1.50", lon: "29.63" },
  CI: { place: "Bouaké", lat: "7.69", lon: "-5.03" },
  CM: { place: "Bafoussam", lat: "5.48", lon: "10.42" },
};

/** FarmExc exchange products and the official commodity each one trades. */
export const PRODUCT_COMMODITY: Record<string, string[]> = {
  WHT: ["wheat", "wheat_flour"],
  CRN: ["maize"],
  SOY: ["soybeans", "soybean_oil"],
  RCE: ["rice"],
  BRL: ["barley"],
  CNL: ["canola"],
  KCA: ["coffee"],
  CCO: ["cocoa"],
  SGR: ["sugar"],
  CTN: ["cotton"],
  OLV: ["olive_oil"],
  OJC: ["oranges"],
  LCT: ["beef"],
  FCT: ["beef"],
  LHG: ["pork"],
  MLK: ["milk"],
  URE: ["fertilizer"],
  POT: ["fertilizer"],
};

/** Exchange products matching any of the commodities, in exchange order. */
export function productsFor(commodities: Iterable<string>): string[] {
  const set = new Set(commodities);
  return Object.entries(PRODUCT_COMMODITY)
    .filter(([, cs]) => cs.some((c) => set.has(c)))
    .map(([p]) => p);
}

const NAMES = new Map(COUNTRIES.map(([c, n]) => [c, n] as const));

/** A country's name in the reader's language, falling back to the English ISO name. */
export function countryName(code: string, lang = "en"): string {
  const c = code.toUpperCase();
  if (c === "WLD") return lang === "en" ? "World" : (countryName.world[lang] ?? "World");
  try {
    const dn = new Intl.DisplayNames([lang], { type: "region" });
    const n = dn.of(c);
    if (n && n !== c) return n;
  } catch {
    // Older browsers: English name below.
  }
  return NAMES.get(c) ?? c;
}
countryName.world = { sw: "Dunia", fr: "Monde", he: "עולם", ar: "العالم", es: "Mundo", pt: "Mundo" } as Record<string, string>;

/** Valid ISO 3166-1 alpha-2 code from a query value, or "". */
export function countryParam(v: string | null | undefined): string {
  const c = (v ?? "").trim().toUpperCase();
  return NAMES.has(c) ? c : "";
}

/** Series grouped by commodity, commodities in order of how many series they have. */
export function byCommodity(series: OfficialSeries[]): { commodity: string; series: OfficialSeries[] }[] {
  const m = new Map<string, OfficialSeries[]>();
  for (const s of series) {
    const k = s.commodity || "other";
    m.set(k, [...(m.get(k) ?? []), s]);
  }
  return Array.from(m, ([commodity, list]) => ({ commodity, series: list })).sort(
    (a, b) => b.series.length - a.series.length || a.commodity.localeCompare(b.commodity),
  );
}

/** Change in tenths of a percent between the newest point and the one 12 months earlier. */
export function yearChangePermille(points: { period: string; value: number }[]): number | null {
  const last = points[points.length - 1];
  if (!last) return null;
  const d = new Date(`${last.period}T00:00:00Z`);
  d.setUTCFullYear(d.getUTCFullYear() - 1);
  const want = d.toISOString().slice(0, 10);
  const prev = points.find((p) => p.period === want);
  if (!prev || prev.value === 0) return null;
  return Math.round(((last.value - prev.value) * 1000) / Math.abs(prev.value));
}

/**
 * Series that moved most since their previous figure, rises then falls, at most n each. Only
 * monthly or weekly prices with a previous figure no more than 70 days older count, so a stale
 * comparison never shows as a jump.
 */
export function biggestMoves(series: OfficialSeries[], n = 8): { rises: OfficialSeries[]; falls: OfficialSeries[] } {
  const pm = (s: OfficialSeries) => ((s.latest.value - s.previous!.value) * 1000) / Math.abs(s.previous!.value);
  const ok = series.filter((s) => {
    if (!s.previous || s.previous.value === 0 || (s.freq !== "M" && s.freq !== "W")) return false;
    const gap = (Date.parse(s.latest.period) - Date.parse(s.previous.period)) / 86_400_000;
    return gap > 0 && gap <= 70;
  });
  const rises = ok.filter((s) => pm(s) > 0).sort((a, b) => pm(b) - pm(a)).slice(0, n);
  const falls = ok.filter((s) => pm(s) < 0).sort((a, b) => pm(a) - pm(b)).slice(0, n);
  return { rises, falls };
}

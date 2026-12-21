import { call, type Fetch } from "./api";

// Official market data (server/internal/marketintel, api/marketintel.go): world reference prices,
// local market prices, crop condition and world supply from FAO, WFP, the World Bank, the
// European Commission, USDA and India's Agmarknet. Values arrive in hundredths of the unit
// (integers, D3).

export interface OfficialPoint {
  period: string; // YYYY-MM-DD
  value: number; // hundredths
}

export interface OfficialSeries {
  source: string;
  country: string;
  market?: string;
  commodity: string;
  item: string;
  stage?: string;
  unit: string;
  currency?: string;
  freq: "D" | "W" | "M" | "Y";
  latest: OfficialPoint;
  previous?: OfficialPoint;
  since: string;
  points: number;
  attribution: string;
  fao?: number; // FAOSTAT item code of the product page
  name?: string; // English product name when fao is set; item stays the publisher's own name
  /** Trade level (producer | wholesale | retail) when the publisher's stage says it. */
  level?: "producer" | "wholesale" | "retail";
  /** Kilograms in the publisher's unit; absent when the unit is not a weight. */
  kgPerUnit?: number;
}

export interface OfficialCommodity {
  id: string;
  series: number;
  latest: string;
  sources: number;
}

export interface OfficialSource {
  id: string;
  name: string;
  provides: string;
  on: boolean;
  needs: string;
  license: string;
  attribution: string;
  url: string;
}

export interface SyncStatus {
  source: string;
  okMs: number;
  triedMs: number;
  rows: number;
  problem?: string;
}

/** "26365" hundredths → "263.65"; thousands grouped; no floating point. */
export function hundredths(v: number): string {
  const neg = v < 0;
  const a = Math.abs(Math.trunc(v));
  const whole = Math.floor(a / 100).toLocaleString("en-US");
  const frac = String(a % 100).padStart(2, "0");
  return `${neg ? "-" : ""}${whole}.${frac}`;
}

/** Change from previous to latest in tenths of a percent, rounded; null when there is no previous. */
export function changePermille(s: Pick<OfficialSeries, "latest" | "previous">): number | null {
  if (!s.previous || s.previous.value === 0) return null;
  return Math.round(((s.latest.value - s.previous.value) * 1000) / Math.abs(s.previous.value));
}

export function changeLabel(pm: number | null): string {
  if (pm === null) return "";
  const sign = pm > 0 ? "+" : pm < 0 ? "−" : "";
  const a = Math.abs(pm);
  return `${sign}${Math.floor(a / 10)}.${a % 10}%`;
}

export const FREQ: Record<OfficialSeries["freq"], string> = { D: "daily", W: "weekly", M: "monthly", Y: "yearly" };

/** "palm_oil" → "Palm oil". */
export const commodityLabel = (id: string) => (id === "food_index" ? "Food price index" : id.charAt(0).toUpperCase() + id.slice(1).replace(/_/g, " "));

export const unitLabel = (s: Pick<OfficialSeries, "unit" | "currency">) => (s.currency ? `${s.currency}/${s.unit}` : s.unit);

export const seriesKey = (s: OfficialSeries) => [s.source, s.country, s.market ?? "", s.item, s.stage ?? "", s.unit].join("|");

export const getOfficialCommodities = (f?: Fetch) => call<OfficialCommodity[]>("/api/v1/official/commodities", {}, f);
export const getOfficialSources = (f?: Fetch) => call<{ sources: OfficialSource[]; sync: SyncStatus[] | null }>("/api/v1/official/sources", {}, f);
export const getOfficialPrices = (commodity: string, f?: Fetch) =>
  call<OfficialSeries[]>(`/api/v1/official/prices?commodity=${encodeURIComponent(commodity)}&limit=300`, {}, f);
export function getOfficialHistory(s: OfficialSeries, f?: Fetch) {
  const q = new URLSearchParams({ source: s.source, country: s.country, market: s.market ?? "", item: s.item, stage: s.stage ?? "", unit: s.unit, limit: "240" });
  return call<OfficialPoint[]>(`/api/v1/official/history?${q.toString()}`, {}, f);
}

export interface CountryCover {
  country: string; // ISO alpha-2, or WLD for world figures
  series: number;
  sources: string[];
  latest: string;
}

/** Countries with official data, the most series first. */
export const getOfficialCountries = (f?: Fetch) => call<CountryCover[]>("/api/v1/official/countries", {}, f);

/** Latest figures of every commodity for a source or a country (food index, country pages). */
export function getOfficialLatest(
  by: { source?: string; country?: string; commodity?: string; fao?: number; freq?: OfficialSeries["freq"] },
  limit = 300,
  f?: Fetch,
) {
  const q = new URLSearchParams({ limit: String(limit) });
  for (const [k, v] of Object.entries(by)) if (v) q.set(k, String(v));
  return call<OfficialSeries[]>(`/api/v1/official/prices?${q.toString()}`, {}, f);
}

/** Short publisher names for tables. */
export const SOURCE_SHORT: Record<string, string> = {
  "eu-agrifood": "European Commission",
  wfp: "WFP",
  "fao-ffpi": "FAO",
  "worldbank-pink": "World Bank",
  "usda-nass": "USDA NASS",
  "usda-psd": "USDA FAS",
  agmarknet: "Agmarknet (India)",
  "usda-mmn": "USDA Market News",
  "tw-moa": "Taiwan MOA",
  "my-pricecatcher": "PriceCatcher (Malaysia)",
  "hk-afcd": "AFCD (Hong Kong)",
  "kr-kamis": "KAMIS (Korea)",
  "tr-izmir": "Izmir market (Turkey)",
  "uk-defra": "DEFRA (UK)",
};

/** Countries with daily official prices (newest within 14 days). */
export interface DailyCoverage {
  countries: { country: string; products: number; series: number; latest: string; sources: string[] }[];
  products: number;
  series: number;
}
export const getOfficialDaily = (f?: Fetch) => call<DailyCoverage>("/api/v1/official/daily", {}, f);

/** Merges series lists without repeats: daily first, then the newest. */
export function mergeSeries(...lists: OfficialSeries[][]): OfficialSeries[] {
  const seen = new Set<string>();
  const out: OfficialSeries[] = [];
  for (const l of lists) for (const s of l) if (!seen.has(seriesKey(s)) && seen.add(seriesKey(s))) out.push(s);
  const rank = (s: OfficialSeries) => (s.freq === "D" ? 0 : s.freq === "W" ? 1 : 2);
  return out.sort((a, b) => rank(a) - rank(b) || b.latest.period.localeCompare(a.latest.period));
}

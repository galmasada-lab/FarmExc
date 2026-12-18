import { call, type Fetch } from "./api";

// Outside agricultural data (server/internal/agdata, api/agdata.go): free weather forecasts and
// observations, crop risk signals, satellite field mapping and open African-language data.
// Temperatures arrive in tenths of a degree C and rain in tenths of a mm (integers, D3).

export interface Day {
  date: string;
  tmaxDeciC: number | null;
  tminDeciC: number | null;
  rainDeciMm: number | null;
}

export type SignalKind = "frost" | "heat" | "heavy_rain" | "dry_spell" | "drought";

export interface Signal {
  kind: SignalKind;
  date?: string;
  severity: "watch" | "warning";
  detail: string;
}

export interface WeatherReport {
  position: { lat: string; lon: string };
  forecast: Day[] | null;
  africaForecast: Day[] | null;
  recent: Day[] | null;
  rain30dDeciMm: number | null;
  normal30dDeciMm: number | null;
  signals: Signal[] | null;
  attribution: string[] | null;
  problems?: string[];
}

export interface FieldClass {
  type: string;
  count: number;
  areaM2: number;
}

export interface Fields {
  position: { lat: string; lon: string };
  available: boolean;
  note?: string;
  dataVersion?: string;
  fieldCount: number;
  fieldAreaM2: number;
  byType: FieldClass[] | null;
  crops: { crop: string; fields: number; areaM2: number }[] | null;
  capturedAt?: string;
  attribution: string[] | null;
}

export interface Language {
  code: string;
  name: string;
  speech: boolean;
  text: boolean;
  datasets: string[];
  commercialOk: boolean;
}

export interface Dataset {
  id: string;
  name: string;
  kind: "speech" | "text";
  license: string;
  commercialOk: boolean;
  url: string;
  note: string;
}

export interface Source {
  id: string;
  name: string;
  provides: string;
  on: boolean;
  needs: string;
  license: string;
  attribution: string;
  url: string;
}

const q = (lat: string, lon: string) => `lat=${encodeURIComponent(lat)}&lon=${encodeURIComponent(lon)}`;

export const getWeather = (lat: string, lon: string, f?: Fetch) => call<WeatherReport>(`/api/v1/agdata/weather?${q(lat, lon)}`, {}, f);
export const getFields = (lat: string, lon: string, f?: Fetch) => call<Fields>(`/api/v1/agdata/fields?${q(lat, lon)}`, {}, f);
export const getLanguages = (f?: Fetch) => call<{ languages: Language[]; datasets: Dataset[] }>("/api/v1/agdata/languages", {}, f);
export const getSources = (f?: Fetch) => call<Source[]>("/api/v1/agdata/sources", {}, f);

/** Places farmers on FarmExc often ask about, for a one-click start. */
export const PLACES: { name: string; lat: string; lon: string }[] = [
  { name: "Nairobi, Kenya", lat: "-1.29", lon: "36.82" },
  { name: "Kano, Nigeria", lat: "12.00", lon: "8.52" },
  { name: "Bogura, Bangladesh", lat: "24.85", lon: "89.37" },
  { name: "Pune, India", lat: "18.52", lon: "73.86" },
  { name: "Lusaka, Zambia", lat: "-15.39", lon: "28.32" },
  { name: "Hula Valley, Israel", lat: "33.10", lon: "35.61" },
];

/** Formats tenths as a decimal ("-1.5"); null as an en dash. */
export function deci(v: number | null | undefined): string {
  if (v === null || v === undefined) return "–";
  const neg = v < 0;
  const a = Math.abs(v);
  return `${neg ? "-" : ""}${Math.floor(a / 10)}.${a % 10}`;
}

/** Hectares, one decimal, from square metres. */
export function hectares(m2: number): string {
  return deci(Math.round(m2 / 1000));
}

/** Rain over the last 30 days as a share of the normal, in whole percent; null without a normal. */
export function rainShare(r: Pick<WeatherReport, "rain30dDeciMm" | "normal30dDeciMm">): number | null {
  if (r.rain30dDeciMm == null || !r.normal30dDeciMm) return null;
  return Math.round((r.rain30dDeciMm * 100) / r.normal30dDeciMm);
}

export const SIGNAL_LABEL: Record<SignalKind, string> = {
  frost: "Frost",
  heat: "Heat stress",
  heavy_rain: "Heavy rain",
  dry_spell: "Dry spell",
  drought: "Drought",
};

/** The forecast to show: the Africa-specific one where it has a value for the day. */
export function mergedForecast(r: WeatherReport): Day[] {
  const out = (r.forecast ?? []).map((d) => ({ ...d }));
  const idx = new Map(out.map((d, i) => [d.date, i]));
  for (const a of r.africaForecast ?? []) {
    const i = idx.get(a.date);
    if (i === undefined) {
      out.push({ ...a });
      continue;
    }
    const d = out[i]!;
    if (a.tmaxDeciC != null) d.tmaxDeciC = a.tmaxDeciC;
    if (a.tminDeciC != null) d.tminDeciC = a.tminDeciC;
    if (a.rainDeciMm != null) d.rainDeciMm = a.rainDeciMm;
  }
  return out.sort((a, b) => a.date.localeCompare(b.date));
}

/** Validates a typed coordinate like the server: at most 4 decimals, in range. */
export function validCoord(lat: string, lon: string): boolean {
  const re = /^[+-]?\d{1,3}(\.\d{1,4})?$/;
  if (!re.test(lat.trim()) || !re.test(lon.trim())) return false;
  const a = Number(lat);
  const b = Number(lon);
  return a >= -90 && a <= 90 && b >= -180 && b <= 180;
}

/** Rounds a browser position to 2 decimals (about 1 km), as the server does before any outside call. */
export function roundPosition(lat: number, lon: number): { lat: string; lon: string } {
  return { lat: lat.toFixed(2), lon: lon.toFixed(2) };
}

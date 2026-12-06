// Typical monthly price pattern per product, from free public monthly prices (real-world
// reference data, NOT FarmExc's simulated prices). Integer arithmetic only: prices are integer
// hundredths, the pattern is in basis points of each year's average (10,000 = the year's average).
import { SERIES, type PriceSeries } from "./seasonalityData";

export const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const;
export const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;

/** Which public series stands for which FarmExc product; `proxy` explains a close-but-different series. */
export const PRODUCT_SERIES: Record<string, { series: string; proxy?: string }> = {
  WHT: { series: "PWHEAMTUSDM" },
  CRN: { series: "PMAIZMTUSDM" },
  SOY: { series: "PSOYBUSDM" },
  RCE: { series: "PRICENPQUSDM", proxy: "Thai milled rice export price, used as a reference for rough rice" },
  BRL: { series: "PBARLUSDM" },
  KCA: { series: "PCOFFOTMUSDM" },
  CCO: { series: "PCOCOUSDM" },
  SGR: { series: "PSUGAISAUSDM" },
  CTN: { series: "PCOTTINDUSDM" },
  OLV: { series: "POLVOILUSDM" },
  LHG: { series: "PPORKUSDM", proxy: "US swine price, used as a reference for lean hogs" },
};

export interface Seasonality {
  series: PriceSeries;
  proxy?: string;
  years: number;
  /** Per month: median, lower and upper quartile across years, in basis points of the year's average. */
  median: number[];
  low: number[];
  high: number[];
  /** Per month: in how many years the month was above the year's average. */
  aboveAverage: number[];
}

/** a/b rounded half away from zero, for positive integers. */
function divRound(a: number, b: number): number {
  return Math.floor((2 * a + b) / (2 * b));
}

/** Median of integers; for an even count the lower-rounded mean of the middle pair. */
export function median(xs: number[]): number {
  const s = [...xs].sort((a, b) => a - b);
  const n = s.length;
  if (!n) throw new Error("median of nothing");
  return n % 2 ? s[(n - 1) / 2]! : Math.floor((s[n / 2 - 1]! + s[n / 2]!) / 2);
}

/** Nearest-rank percentile (p in 1..99) of integers. */
export function percentile(xs: number[], p: number): number {
  const s = [...xs].sort((a, b) => a - b);
  const rank = Math.max(1, Math.ceil((p * s.length) / 100));
  return s[rank - 1]!;
}

/**
 * Ratio-to-yearly-average seasonal pattern: each month's price in basis points of its own
 * calendar year's average, then the median across years (robust to one odd year such as a
 * data break). Removing each year's level first stops long trends from posing as seasons.
 */
export function seasonalPattern(series: PriceSeries): Omit<Seasonality, "series" | "proxy"> {
  const years = series.lastYear - series.firstYear + 1;
  if (series.hundredths.length !== years * 12) throw new Error(`${series.id}: ${series.hundredths.length} values for ${years} years`);
  const ratios: number[][] = MONTHS.map(() => []);
  for (let y = 0; y < years; y++) {
    const row = series.hundredths.slice(y * 12, y * 12 + 12);
    const sum = row.reduce((a, b) => a + b, 0);
    if (sum <= 0 || row.some((v) => v <= 0 || !Number.isSafeInteger(v)))
      throw new Error(`${series.id}: bad prices in year ${series.firstYear + y}`);
    // price / (sum / 12) in basis points.
    row.forEach((v, m) => ratios[m]!.push(divRound(v * 12 * 10000, sum)));
  }
  return {
    years,
    median: ratios.map(median),
    low: ratios.map((r) => percentile(r, 25)),
    high: ratios.map((r) => percentile(r, 75)),
    aboveAverage: ratios.map((r) => r.filter((x) => x > 10000).length),
  };
}

const cache = new Map<string, Seasonality | null>();

/** The pattern for a product code (e.g. "WHT"), or null when no public series is mapped. */
export function seasonalityFor(code: string): Seasonality | null {
  if (cache.has(code)) return cache.get(code)!;
  const map = PRODUCT_SERIES[code];
  const series = map ? SERIES[map.series] : undefined;
  const result = series ? { series, proxy: map!.proxy, ...seasonalPattern(series) } : null;
  cache.set(code, result);
  return result;
}

/** Product code of a FarmExc symbol: "FX-WHT-Z26" → "WHT". */
export function productOf(symbol: string): string | null {
  return /^FX-([A-Z0-9]{3})-/.exec(symbol)?.[1] ?? null;
}

/** Basis points versus the yearly average as signed percent text: 10230 → "+2.3%", 9870 → "−1.3%". */
export function formatVsAverage(bp: number): string {
  const d = bp - 10000;
  if (d === 0) return "±0.0%";
  const abs = Math.abs(d);
  const tenths = divRound(abs, 10); // tenths of a percent
  const text = `${Math.floor(tenths / 10)}.${tenths % 10}%`;
  if (tenths === 0) return "±0.0%";
  return d > 0 ? `+${text}` : `−${text}`;
}

/** Plain-English sentence for one month. */
export function describeMonth(s: Seasonality, month: number): string {
  const bp = s.median[month]!;
  const name = MONTH_NAMES[month]!;
  const v = formatVsAverage(bp);
  const where = v === "±0.0%" ? "close to its yearly average" : `${v.slice(1)} ${bp > 10000 ? "above" : "below"} its yearly average`;
  return `In ${name}, this reference price was typically ${where} (median of ${s.years} years, ${s.series.firstYear}–${s.series.lastYear}); it was above average in ${s.aboveAverage[month]} of ${s.years} years.`;
}

export function fredURL(seriesId: string): string {
  return `https://fred.stlouisfed.org/series/${seriesId}`;
}

/** Half-height of the chart in basis points: the largest deviation shown, rounded up to 2.5/5/10/20/30%. */
export function chartRange(s: Pick<Seasonality, "low" | "high" | "median">): number {
  let max = 0;
  for (const arr of [s.low, s.high, s.median]) for (const v of arr) max = Math.max(max, Math.abs(v - 10000));
  for (const step of [250, 500, 1000, 2000, 3000, 5000]) if (max <= step) return step;
  return Math.ceil(max / 1000) * 1000;
}

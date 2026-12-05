// Pure helpers for the Canvas price chart: candle merging and an integer price scale. Prices are
// integer cents per unit (D3); pixels are the only fractional numbers here.

/** One OHLCV bar as streamed on `ohlcv:<symbol>:<interval>` (time in seconds, prices in cents). */
export interface Candle {
  time: number;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
  trades: number;
}

export const INTERVALS = ["1m", "5m", "1h", "1d"] as const;
export type Interval = (typeof INTERVALS)[number];
export const INTERVAL_LABELS: Record<Interval, string> = { "1m": "1 min", "5m": "5 min", "1h": "1 hour", "1d": "1 day" };

/** A candle with integer fields and a consistent range, or null. */
export function validCandle(c: unknown): Candle | null {
  if (!c || typeof c !== "object") return null;
  const o = c as Record<string, unknown>;
  const keys = ["time", "open", "high", "low", "close", "volume", "trades"] as const;
  if (!keys.every((k) => Number.isSafeInteger(o[k]))) return null;
  const v = o as unknown as Candle;
  if (v.low > v.high || v.open < v.low || v.open > v.high || v.close < v.low || v.close > v.high) return null;
  return { time: v.time, open: v.open, high: v.high, low: v.low, close: v.close, volume: v.volume, trades: v.trades };
}

/** Adds or replaces bars by time; keeps them in time order and at most `max` long. Invalid bars are dropped. */
export function mergeCandles(list: Candle[], add: unknown[], max = 500): Candle[] {
  const m = new Map(list.map((c) => [c.time, c]));
  let changed = false;
  for (const a of add) {
    const c = validCandle(a);
    if (!c) continue;
    m.set(c.time, c);
    changed = true;
  }
  if (!changed) return list;
  return [...m.values()].sort((a, b) => a.time - b.time).slice(-max);
}

/** A "nice" grid step in cents (1, 2 or 5 × 10^k, at least the tick) giving about `target` lines. */
export function niceStep(rangeCents: number, target: number, tickCents = 1): number {
  const raw = Math.max(1, Math.ceil(rangeCents / Math.max(1, target)));
  let pow = 1;
  while (pow * 10 <= raw) pow *= 10;
  for (const m of [1, 2, 5, 10]) {
    const s = m * pow;
    if (s >= raw) {
      // Keep grid lines on the tick grid.
      return Math.ceil(s / tickCents) * tickCents;
    }
  }
  return Math.ceil((10 * pow) / tickCents) * tickCents;
}

export interface Scale {
  lo: number;
  hi: number;
  step: number;
}

/** Price range covering the bars (and an optional reference price), padded to whole grid steps. */
export function priceScale(candles: Candle[], target = 5, tickCents = 1, ref?: number): Scale | null {
  const prices = candles.flatMap((c) => [c.low, c.high]);
  if (ref !== undefined) prices.push(ref);
  if (!prices.length) return null;
  let lo = Math.min(...prices);
  let hi = Math.max(...prices);
  if (hi === lo) {
    lo -= tickCents * 4;
    hi += tickCents * 4;
  }
  const step = niceStep(hi - lo, target, tickCents);
  lo = Math.floor(lo / step) * step;
  hi = Math.ceil(hi / step) * step;
  if (hi === lo) hi = lo + step;
  return { lo: Math.max(0, lo), hi, step };
}

/** Grid prices from lo to hi inclusive. */
export function gridLines(s: Scale): number[] {
  const out: number[] = [];
  for (let p = s.lo; p <= s.hi && out.length < 50; p += s.step) out.push(p);
  return out;
}

/** Axis label for a bar time: HH:MM for intraday intervals, DD Mon for daily bars (UTC). */
export function timeLabel(sec: number, iv: Interval): string {
  const d = new Date(sec * 1000);
  if (iv === "1d") return `${d.getUTCDate()} ${["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][d.getUTCMonth()]}`;
  return d.toISOString().slice(11, 16);
}

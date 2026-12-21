import { convertMinor, minorDigits, type FxRates } from "./fx";
import type { OfficialSeries } from "./official";

// Research comparison of official prices across countries. Unlike a deal on the Buy & sell
// board (which keeps its own currency, unit, Incoterm and quality, unnormalised), research
// brings each published price to one kilo in one currency and compares only the same trade
// level. Tax, grade and market terms stay as the publisher gives them.

export type Level = "producer" | "wholesale" | "retail" | "other";
export const LEVELS: Level[] = ["producer", "wholesale", "retail", "other"];

export interface CompareRow {
  series: OfficialSeries;
  level: Level;
  /** Published price per kilo, in minor units of the publisher's currency. */
  localMinorPerKg: number;
  /** The same in minor units of the reader's currency; null when no rate is known. */
  minorPerKg: number | null;
}

/** Rows for every series priced by weight in a known currency, by level, cheapest first. */
export function compareRows(series: OfficialSeries[], to: string, fx: FxRates | null | undefined): Record<Level, CompareRow[]> {
  const out: Record<Level, CompareRow[]> = { producer: [], wholesale: [], retail: [], other: [] };
  for (const s of series) {
    const cur = s.currency?.toUpperCase();
    if (!s.kgPerUnit || s.kgPerUnit <= 0 || !cur || !/^[A-Z]{3}$/.test(cur) || !(s.latest.value > 0)) continue;
    // value is hundredths of the currency's major unit per publisher unit.
    const localMinorPerKg = Math.round((s.latest.value * 10 ** minorDigits(cur)) / 100 / s.kgPerUnit);
    const level: Level = s.level ?? "other";
    out[level].push({ series: s, level, localMinorPerKg, minorPerKg: convertMinor(localMinorPerKg, cur, to, fx) });
  }
  for (const l of LEVELS) out[l].sort((a, b) => (a.minorPerKg ?? Infinity) - (b.minorPerKg ?? Infinity));
  return out;
}

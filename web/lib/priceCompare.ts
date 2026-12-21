import { convertMinor, minorDigits, type FxRates } from "./fx";
import type { OfficialSeries } from "./official";
import { vatOnPrice, withoutVat, type VatKind, type VatOnPrice } from "./vat";

// Research comparison of official prices across countries. Unlike a deal on the Buy & sell
// board (which keeps its own currency, unit, Incoterm and quality, unnormalised), research
// brings each published price to one kilo in one currency and compares only the same trade
// level. With net, VAT a price holds is taken out (an estimate, from lib/vat.ts) so countries meet on
// one basis; grade and market terms stay as the publisher gives them.

export type Level = "producer" | "wholesale" | "retail" | "other";
export const LEVELS: Level[] = ["producer", "wholesale", "retail", "other"];

export interface CompareRow {
  series: OfficialSeries;
  level: Level;
  /** Published price per kilo, in minor units of the publisher's currency. */
  localMinorPerKg: number;
  /** The compared price per kilo (without VAT when asked) in minor units of the reader's currency; null when no rate is known. */
  minorPerKg: number | null;
  /** The VAT the published price holds for this product. */
  vat: VatOnPrice;
}

/** Rows for every series priced by weight in a known currency, by level, cheapest first. With
 * net, VAT a price holds for a product of this kind is removed before converting. */
export function compareRows(series: OfficialSeries[], to: string, fx: FxRates | null | undefined, opt: { kind?: VatKind | null; net?: boolean } = {}): Record<Level, CompareRow[]> {
  const out: Record<Level, CompareRow[]> = { producer: [], wholesale: [], retail: [], other: [] };
  for (const s of series) {
    const cur = s.currency?.toUpperCase();
    if (!s.kgPerUnit || s.kgPerUnit <= 0 || !cur || !/^[A-Z]{3}$/.test(cur) || !(s.latest.value > 0)) continue;
    // value is hundredths of the currency's major unit per publisher unit.
    const localMinorPerKg = Math.round((s.latest.value * 10 ** minorDigits(cur)) / 100 / s.kgPerUnit);
    const level: Level = s.level ?? "other";
    const vat = vatOnPrice(s.source, s.country, level, opt.kind ?? null);
    const base = opt.net ? withoutVat(localMinorPerKg, vat) : localMinorPerKg;
    out[level].push({ series: s, level, localMinorPerKg, minorPerKg: convertMinor(base, cur, to, fx), vat });
  }
  for (const l of LEVELS) out[l].sort((a, b) => (a.minorPerKg ?? Infinity) - (b.minorPerKg ?? Infinity));
  return out;
}

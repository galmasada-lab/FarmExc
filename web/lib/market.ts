// Turns the instrument list into what the public pages show: one headline quote per product (the
// front month, or spot for spot-only products), heat levels for the heatmap, and the contract
// directory. Integer cents and basis points only (D3).

import type { Instrument } from "./api";
import { changeBps } from "./money";
import { PRODUCTS, type Group, type Product } from "./products";

export interface Quote {
  symbol: string;
  /** Last trade, else the settlement price; null when the contract has neither. */
  priceCents: number | null;
  /** Last trade versus settlement in basis points; null without both. */
  changeBps: number | null;
  /** True when priceCents is a trade, false when it is only the settlement price. */
  traded: boolean;
  halted: boolean;
}

export function quoteOf(i: Instrument): Quote {
  const last = i.lastCents ?? null;
  const settle = i.settlementCents ?? null;
  return {
    symbol: i.symbol,
    priceCents: last ?? settle,
    changeBps: last !== null && settle !== null && settle > 0 ? changeBps(settle, last) : null,
    traded: last !== null,
    halted: i.status === "halted",
  };
}

/** Contract label: "Spot" or "Mar 2027" from "2027-03". */
export function monthLabel(i: Pick<Instrument, "month">): string {
  if (!i.month) return "Spot";
  const [y, m] = i.month.split("-");
  const names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  const idx = Number(m) - 1;
  return `${names[idx] ?? m} ${y}`;
}

/** Contracts still trading on `today` (YYYY-MM-DD, UTC): spot, or last trading day not passed. */
export function live(list: Instrument[], today: string): Instrument[] {
  return list.filter((i) => !i.lastTradingDay || i.lastTradingDay >= today);
}

/** A product's contracts: spot first, then futures by month. */
export function contractsOf(list: Instrument[], code: string): Instrument[] {
  return list
    .filter((i) => i.product === code)
    .sort((a, b) => (a.month ?? "").localeCompare(b.month ?? "") || a.symbol.localeCompare(b.symbol));
}

/**
 * The headline contract of a product: the nearest futures month still trading, or spot when the
 * product has no futures (dates, water). Undefined when nothing is listed.
 */
export function frontContract(list: Instrument[], code: string, today: string): Instrument | undefined {
  const mine = contractsOf(live(list, today), code);
  return mine.find((i) => i.month) ?? mine.find((i) => !i.month);
}

export interface Headline {
  product: Product;
  contract?: Instrument;
  quote?: Quote;
}

/** One headline per product, in the order of ARCHITECTURE.md §1. */
export function headlines(list: Instrument[], today: string, group?: Group): Headline[] {
  return PRODUCTS.filter((p) => !group || p.group === group).map((product) => {
    const contract = frontContract(list, product.code, today);
    return {
      product,
      contract,
      quote: contract ? quoteOf(contract) : undefined,
    };
  });
}

/**
 * Heat level from -3 (strong fall) to +3 (strong rise); 0 for unchanged or unknown. Thresholds in
 * basis points: under 25 is flat, 25–99 mild, 100–299 clear, 300 and more strong.
 */
export function heatLevel(bps: number | null | undefined): -3 | -2 | -1 | 0 | 1 | 2 | 3 {
  if (bps === null || bps === undefined) return 0;
  const a = Math.abs(bps);
  const lvl = a >= 300 ? 3 : a >= 100 ? 2 : a >= 25 ? 1 : 0;
  return (bps < 0 && lvl > 0 ? -lvl : lvl) as -3 | -2 | -1 | 0 | 1 | 2 | 3;
}

/** Products matching a directory filter: group (or all) and free text on code or name. */
export function filterProducts(group: Group | "all", query: string): Product[] {
  const q = query.trim().toLowerCase().replace(/^fx-/, "");
  return PRODUCTS.filter(
    (p) =>
      (group === "all" || p.group === group) &&
      (!q || p.code.toLowerCase().includes(q) || p.name.toLowerCase().includes(q)),
  );
}

/** Today's date in UTC as YYYY-MM-DD. */
export function todayUTC(now: Date = new Date()): string {
  return now.toISOString().slice(0, 10);
}

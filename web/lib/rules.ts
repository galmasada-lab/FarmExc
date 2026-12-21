import { call, type Fetch } from "./api";

// The exchange rulebook and minimum-price put quotes: server/internal/api/rules.go
// (ARCHITECTURE.md §1a). Everything is simulated (D1).

export interface PositionLimits {
  spotMonth: number;
  oneMonth: number;
  allMonths: number;
  report: number;
}

export interface Grade {
  name: string;
  adjustmentCents: number;
  spec: string;
}

export interface DeliveryPoint {
  name: string;
  country: string;
  differentialCents: number;
}

export interface ProductRules {
  product: string;
  name: string;
  group: string;
  hours: string;
  limitBps: number;
  positionLimits: PositionLimits;
  delivery: {
    grades: Grade[] | null;
    points: DeliveryPoint[] | null;
    note?: string;
  };
  spreadFamily?: string[];
  optionVolPct: number;
}

export interface Rulebook {
  products: ProductRules[];
  holidays: { date: string; name: string }[];
  settlementMethodology: string;
  minVwapQty: number;
  lastDayCloseUtc: string;
  limitExpansionPct: number;
  optionRatePct: number;
  tradingHoursActive: boolean;
  simulated: boolean;
}

export interface PutQuote {
  symbol: string;
  expiry: string;
  futuresCents: number;
  strikeCents: number;
  premiumCents: number;
  premiumPerContractCents: number;
  floorCents: number;
  delta: number;
  volPct: number;
  moneynessPct: number;
  daysToExpiry: number;
}

export interface PutChain {
  quotes: PutQuote[];
  unit: string;
  size: number;
  note: string;
}

export function getRules(signal?: AbortSignal, f?: Fetch) {
  return call<Rulebook>("/api/v1/rules", { signal }, f);
}

export function getPuts(symbol: string, signal?: AbortSignal, f?: Fetch) {
  return call<PutChain>(`/api/v1/options/puts?symbol=${encodeURIComponent(symbol)}`, { signal }, f).then((c) => ({
    ...c,
    quotes: c.quotes ?? [],
  }));
}

/** Basis points as a percentage, e.g. 1100 → "11%", 950 → "9.5%". */
export function bpsPct(bps: number): string {
  return `${bps % 100 === 0 ? bps / 100 : (bps / 100).toFixed(1)}%`;
}

/** Whole cents as dollars without floats: 21175 → "$211.75", -5 → "-$0.05". */
export function dollars(cents: number): string {
  const a = Math.abs(cents);
  return `${cents < 0 ? "-" : ""}$${Math.floor(a / 100).toLocaleString("en-US")}.${String(a % 100).padStart(2, "0")}`;
}

/** Signed adjustment per unit: 0 → "par", -800 → "-$8.00", 500 → "+$5.00". */
export function adjustment(cents: number): string {
  if (cents === 0) return "par";
  return cents > 0 ? `+${dollars(cents)}` : dollars(cents);
}

export interface BasisRow {
  country: string;
  market?: string;
  source: string;
  item: string;
  stage?: string;
  period: string;
  freq: string;
  localValue: number;
  currency: string;
  unit: string;
  cashCents: number;
  basisCents: number;
  futuresCents: number;
}

export interface BasisTable {
  product: string;
  futures: string;
  futuresCents: number;
  rows: BasisRow[];
  fxUpdated?: string;
  attributions: string[] | null;
  note: string;
}

/** Products with official cash prices mapped for the basis board (server/internal/basis). */
export const BASIS_PRODUCTS: [string, string][] = [
  ["WHT", "Wheat"],
  ["CRN", "Maize (corn)"],
  ["SOY", "Soybeans"],
  ["RCE", "Rice"],
  ["BRL", "Barley"],
  ["CNL", "Canola / rapeseed"],
  ["KCA", "Coffee"],
  ["CCO", "Cocoa"],
  ["SGR", "Sugar"],
  ["CTN", "Cotton"],
  ["OLV", "Olive oil"],
];

export function getBasis(product: string, signal?: AbortSignal, f?: Fetch) {
  return call<BasisTable>(`/api/v1/basis?product=${encodeURIComponent(product)}`, { signal }, f).then((t) => ({
    ...t,
    rows: t.rows ?? [],
    attributions: t.attributions ?? [],
  }));
}

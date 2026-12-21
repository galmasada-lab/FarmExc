import { call, type Fetch } from "./api";
import { ACCOUNT_TYPES, type AccountType } from "./compliance";

// Public market reports (BACKLOG G4 settlement prices, G5 warehouse stock report) and the G3
// verified-participant lookup: server/internal/api/reports.go. Everything here is simulated (D1).

export interface Settlement {
  symbol: string;
  product: string;
  productName: string;
  unit: string;
  month?: string;
  settlementCents: number;
  /** How the price was found (server/internal/session/settle.go). Empty for closes before 21 Dec 2026. */
  method?: string;
  ts: string;
}

export interface SettlementDay {
  date: string;
  dates: string[];
  rows: Settlement[];
  methodology: string;
  simulated: boolean;
}

export interface StockRow {
  product: string;
  productName: string;
  unit: string;
  grade: string;
  location: string;
  receipts: number;
  units: number;
  encumbered: number;
}

export interface StockReport {
  week: string;
  asOf: string;
  rows: StockRow[];
  simulated: boolean;
}

export function getSettlements(date: string, signal?: AbortSignal, f?: Fetch) {
  const q = date ? `?date=${encodeURIComponent(date)}` : "";
  return call<SettlementDay>(`/api/v1/settlements${q}`, { signal }, f).then((d) => ({ ...d, dates: d.dates ?? [], rows: d.rows ?? [] }));
}

export function getStocks(signal?: AbortSignal, f?: Fetch) {
  return call<StockReport>("/api/v1/reports/stocks", { signal }, f).then((d) => ({ ...d, rows: d.rows ?? [] }));
}

/** Account → participant type, for the accounts whose identity review was approved. */
export function getVerified(token: string, accounts: string[], f?: Fetch) {
  const uniq = [...new Set(accounts.filter(Boolean))].slice(0, 100);
  if (!uniq.length) return Promise.resolve({} as Record<string, string>);
  const q = uniq.map(encodeURIComponent).join(",");
  return call<{ verified: Record<string, string> | null }>(`/api/v1/participants/verified?accounts=${q}`, { token }, f).then(
    (d) => d.verified ?? {},
  );
}

/** "Farmer or producer" for a known type, else the raw type. */
export function typeLabel(t: string): string {
  return ACCOUNT_TYPES.find((x) => x.value === (t as AccountType))?.label ?? t;
}

/** Badge text. It never claims real-world verification while the exchange is simulated (D1). */
export function badgeText(t: string): string {
  return `Verified (simulated) · ${typeLabel(t)}`;
}

/** Cents as a plain decimal string with 2 places, for CSV. */
export function centsDecimal(c: number): string {
  const neg = c < 0;
  const a = Math.abs(c);
  return `${neg ? "-" : ""}${Math.floor(a / 100)}.${String(a % 100).padStart(2, "0")}`;
}

/** Table columns, shared by the page and the CSV so the two cannot drift. */
export const SETTLEMENT_COLUMNS = ["Contract", "Product", "Delivery month", "Unit", "Method", "Settlement (USD)"] as const;

/** Plain names of the settlement hierarchy's rules. */
export const SETTLEMENT_METHODS: Record<string, string> = {
  vwap: "1. Session VWAP",
  mid: "2. Close bid/offer midpoint",
  thin_vwap: "3. VWAP, thin volume",
  spread: "4. Calendar spread",
  prior: "5. Prior settlement",
};

export function settlementMethod(m: string | undefined): string {
  return (m && SETTLEMENT_METHODS[m]) || "Last trade";
}

export function settlementCells(r: Settlement): string[] {
  return [r.symbol, r.productName || r.product, r.month || "Spot", r.unit, settlementMethod(r.method), centsDecimal(r.settlementCents)];
}

function csvCell(v: string): string {
  return /[",\n\r]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
}

/** The day's table as CSV, built from the same rows and columns the page shows. */
export function settlementsCsv(day: Pick<SettlementDay, "date" | "rows">): string {
  const lines = [["Date", ...SETTLEMENT_COLUMNS], ...day.rows.map((r) => [day.date, ...settlementCells(r)])];
  return lines.map((l) => l.map(csvCell).join(",")).join("\n") + "\n";
}

/** Units of receipts outstanding, summed per product (for the stock report's totals). */
export function stockTotals(rows: StockRow[]): { product: string; productName: string; unit: string; units: number }[] {
  const m = new Map<string, { product: string; productName: string; unit: string; units: number }>();
  for (const r of rows) {
    const t = m.get(r.product) ?? { product: r.product, productName: r.productName || r.product, unit: r.unit, units: 0 };
    t.units += r.units;
    m.set(r.product, t);
  }
  return [...m.values()];
}

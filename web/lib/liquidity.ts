import { call, type Fetch } from "./api";

// Liquidity dashboard (BACKLOG G6) and the order-book opening rule (ARCHITECTURE.md D11):
// server/internal/api/liquidity.go. Simulated market makers never count towards these figures.

export type BookState = "building" | "live";
export type BookMode = "auto" | "open" | "closed";

export interface BookStatus {
  product: string;
  name: string;
  state: BookState;
  sinceMs: number;
}

export interface LiquidityRow {
  product: string;
  name: string;
  deals: number;
  dealQty: number;
  mmSharePct: number;
  traders: number;
  participants: number;
  orders: number;
  /** -1 = no data */
  fillRatePermille: number;
  medianSpreadBps: number;
  medianMatchSecs: number;
  flowSinceMs: number;
  state: BookState;
  mode: BookMode;
  effective: BookState;
  sinceMs: number;
  reason?: string;
}

/** The rule's thresholds (server/internal/liquidity/rule.go DefaultRule). */
export const RULE = { openParticipants: 5, openDeals: 3, closeParticipants: 2 };

export function getMarketsStatus(signal?: AbortSignal, f?: Fetch) {
  return call<BookStatus[]>("/api/v1/markets/status", { signal }, f);
}

export function getLiquidity(token: string, f?: Fetch) {
  return call<LiquidityRow[]>("/api/v1/admin/liquidity", { token }, f);
}

export function evaluateLiquidity(token: string, f?: Fetch) {
  return call<LiquidityRow[]>("/api/v1/admin/liquidity/evaluate", { method: "POST", token }, f);
}

export function setBookMode(token: string, product: string, mode: BookMode, reason: string, f?: Fetch) {
  return call<BookStatus>(
    `/api/v1/admin/liquidity/${encodeURIComponent(product)}/mode`,
    { method: "POST", token, body: JSON.stringify({ mode, reason }) },
    f,
  );
}

/** "83.3%", or "—" when there is no data. */
export function formatPermille(p: number): string {
  return p < 0 ? "—" : `${(p / 10).toFixed(1)}%`;
}

/** Basis points as a percentage: 25 → "0.25%"; "—" for no data. */
export function formatBps(bps: number): string {
  return bps < 0 ? "—" : `${(bps / 100).toFixed(2)}%`;
}

/** Seconds as "45 s", "12 min", "3.5 h"; "—" for no data. */
export function formatSecs(s: number): string {
  if (s < 0) return "—";
  if (s < 120) return `${s} s`;
  if (s < 7200) return `${Math.round(s / 60)} min`;
  return `${(s / 3600).toFixed(1)} h`;
}

/** What a building book still needs to open, in words; "" when it meets the rule. */
export function toOpen(r: Pick<LiquidityRow, "participants" | "deals">): string {
  const need: string[] = [];
  const p = RULE.openParticipants - r.participants;
  const d = RULE.openDeals - r.deals;
  if (p > 0) need.push(`${p} more participant${p === 1 ? "" : "s"}`);
  if (d > 0) need.push(`${d} more deal${d === 1 ? "" : "s"}`);
  return need.join(" and ");
}

/** A reason for an operator override: one line, 1–200 characters. */
export function reasonProblem(reason: string): string | null {
  const r = reason.trim();
  if (!r) return "Give a reason: it is kept in the audit log.";
  if (r.length > 200 || /[\r\n]/.test(r)) return "Keep the reason to one line of at most 200 characters.";
  return null;
}

// Portfolio figures derived from the account, positions and spot escrows. Money stays in integer
// cents (D3); ratios are integer basis points.
import type { Account, Escrow, Instrument, Position } from "./api";

export type HealthLevel = "flat" | "healthy" | "watch" | "call";

export interface MarginHealth {
  level: HealthLevel;
  /** Initial margin as basis points of equity (10,000 = all equity used); null when equity ≤ 0. */
  usedBp: number | null;
  /** Equity above the maintenance margin; negative under a margin call. */
  bufferCents: number;
}

/** Above this share of equity used by initial margin the account is shown as "watch". */
export const WATCH_BP = 7000;

/** a × 10,000 / b, truncated, without losing precision on large amounts. */
function bp(a: number, b: number): number {
  return Number((BigInt(a) * 10000n) / BigInt(b));
}

export function marginHealth(a: Account): MarginHealth {
  const bufferCents = a.equityCents - a.maintenanceMarginCents;
  const usedBp = a.equityCents > 0 ? bp(a.initialMarginCents, a.equityCents) : null;
  let level: HealthLevel;
  if (a.marginCall || a.equityCents <= 0 || bufferCents < 0) level = "call";
  else if (a.initialMarginCents === 0 && a.maintenanceMarginCents === 0) level = "flat";
  else if (usedBp !== null && usedBp >= WATCH_BP) level = "watch";
  else level = "healthy";
  return { level, usedBp, bufferCents };
}

export const HEALTH_TEXT: Record<HealthLevel, { title: string; detail: string }> = {
  flat: { title: "No margin in use", detail: "No open positions or orders that need margin." },
  healthy: { title: "Healthy", detail: "Equity comfortably covers the margin of positions and open orders." },
  watch: {
    title: "Watch",
    detail: "Most of the equity is committed as initial margin; new orders that add risk may be refused.",
  },
  call: {
    title: "Margin call",
    detail:
      "Equity is below the maintenance margin. New risk is refused and positions are closed automatically until the account is healthy (paper money).",
  },
};

/** Basis points as a percent with one decimal, truncated: 4567 → "45.6%". */
export function formatBp(v: number): string {
  const neg = v < 0;
  const a = Math.abs(v);
  return `${neg ? "-" : ""}${Math.trunc(a / 100)}.${Math.trunc((a % 100) / 10)}%`;
}

export interface PositionRow {
  symbol: string;
  name: string;
  qty: number;
  side: "Long" | "Short";
  markCents: number;
  unrealizedCents: number;
  /** |qty| × contract size × mark. */
  notionalCents: number;
  unit: string;
  size: number;
  spot: boolean;
}

function safeMul(...xs: number[]): number {
  const v = xs.reduce((a, b) => a * BigInt(b), 1n);
  const n = Number(v);
  if (!Number.isSafeInteger(n)) throw new RangeError("amount out of range");
  return n;
}

/** Open positions with names and notional value, largest exposure first. */
export function positionRows(positions: Position[], instruments: Instrument[]): PositionRow[] {
  const by = new Map(instruments.map((i) => [i.symbol, i]));
  return positions
    .filter((p) => p.netQty !== 0)
    .map((p) => {
      const i = by.get(p.symbol);
      const size = i?.size ?? 0;
      return {
        symbol: p.symbol,
        name: i?.name ?? p.symbol,
        qty: p.netQty,
        side: p.netQty > 0 ? ("Long" as const) : ("Short" as const),
        markCents: p.markCents,
        unrealizedCents: p.unrealizedCents,
        notionalCents: safeMul(Math.abs(p.netQty), size, p.markCents),
        unit: i?.unit ?? "",
        size,
        spot: p.symbol.endsWith("-SPOT"),
      };
    })
    .sort((a, b) => b.notionalCents - a.notionalCents || a.symbol.localeCompare(b.symbol));
}

export interface PositionTotals {
  longCents: number;
  shortCents: number;
  unrealizedCents: number;
}

export function positionTotals(rows: PositionRow[]): PositionTotals {
  let longCents = 0;
  let shortCents = 0;
  let unrealizedCents = 0;
  for (const r of rows) {
    if (r.qty > 0) longCents += r.notionalCents;
    else shortCents += r.notionalCents;
    unrealizedCents += r.unrealizedCents;
  }
  return { longCents, shortCents, unrealizedCents };
}

// ---- Spot delivery (escrow) tracker -------------------------------------------------------------

/** The normal path of a delivery, in order. */
export const DELIVERY_STEPS = [
  { state: "funded", label: "Paid into escrow" },
  { state: "goods_in_transit", label: "Goods shipped" },
  { state: "inspected", label: "Inspected" },
  { state: "released", label: "Completed" },
] as const;

export const STATE_LABEL: Record<string, string> = {
  funded: "Paid into escrow",
  goods_in_transit: "Goods shipped",
  inspected: "Inspected",
  released: "Completed",
  disputed: "In dispute",
  refunded: "Refunded",
};

/** Index of the last completed step on the normal path; disputes keep the step they reached. */
export function stepIndex(e: Pick<Escrow, "state" | "receiptId">): number {
  const i = DELIVERY_STEPS.findIndex((s) => s.state === e.state);
  if (i >= 0) return i;
  if (e.state === "refunded") return 0;
  // Disputed: shipped if a receipt was attached, else still only paid.
  return e.receiptId ? 1 : 0;
}

export function isActive(e: Pick<Escrow, "state">): boolean {
  return e.state !== "released" && e.state !== "refunded";
}

export function roleOf(e: Pick<Escrow, "buyer" | "seller">, account: string): "buyer" | "seller" | null {
  return e.buyer === account ? "buyer" : e.seller === account ? "seller" : null;
}

/** "2 days 4 h", "5 h 12 min", "12 min"; under a minute is "under a minute". */
export function formatDuration(ms: number): string {
  const min = Math.floor(ms / 60_000);
  if (min < 1) return "under a minute";
  const d = Math.floor(min / 1440);
  const h = Math.floor((min % 1440) / 60);
  const m = min % 60;
  if (d > 0) return `${d} day${d === 1 ? "" : "s"}${h ? ` ${h} h` : ""}`;
  if (h > 0) return `${h} h${m ? ` ${m} min` : ""}`;
  return `${m} min`;
}

/** What happens next, from this account's side. */
export function nextStep(e: Escrow, account: string, nowMs: number): string {
  const role = roleOf(e, account);
  const left = Date.parse(e.deadline) - nowMs;
  const due = Number.isNaN(left) ? "" : left > 0 ? ` (due in ${formatDuration(left)})` : " (deadline passed)";
  switch (e.state) {
    case "funded":
      return role === "seller"
        ? `Ship a warehouse receipt for ${e.units} units${due}.`
        : `Waiting for the seller to ship${due}. If nothing is shipped by the deadline, the delivery goes to dispute.`;
    case "goods_in_transit":
      return "Waiting for the exchange's inspector to check the goods.";
    case "inspected":
      return role === "buyer"
        ? "Inspection passed: accept the goods or raise a dispute."
        : "Inspection passed: waiting for the buyer to accept.";
    case "disputed":
      return "Under review by the exchange operator.";
    case "released":
      return role === "buyer"
        ? "Completed: the receipt is yours and the seller was paid."
        : "Completed: you were paid and the receipt passed to the buyer.";
    case "refunded":
      return role === "buyer" ? "Refunded: the money returned to your cash." : "Refunded to the buyer; the receipt returned to you.";
    default:
      return "";
  }
}

/** Active deliveries first (nearest deadline first), then finished ones. */
export function sortEscrows(list: Escrow[]): Escrow[] {
  return [...list].sort((a, b) => {
    const aa = isActive(a) ? 0 : 1;
    const bb = isActive(b) ? 0 : 1;
    if (aa !== bb) return aa - bb;
    return a.deadline.localeCompare(b.deadline) || a.id.localeCompare(b.id);
  });
}

/** Paper money this account has paid into escrows that are still open. */
export function heldInEscrow(list: Escrow[], account: string): number {
  return list.filter((e) => isActive(e) && e.buyer === account).reduce((s, e) => s + e.notionalCents, 0);
}

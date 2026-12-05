// Order-ticket rules: turns what the trader typed into an order request, or explains what is
// wrong, with the same rules the exchange applies (tick grid, daily price limits, whole
// contracts). Integer cents only (D3).

import type { Instrument, OrderRequest, OrderType, Side, TIF } from "./api";
import { formatPrice, parsePriceToCents } from "./money";

export interface TicketInput {
  side: Side;
  type: OrderType;
  tif: TIF;
  price: string;
  stopPrice: string;
  qty: string;
}

export const MAX_QTY = 10_000;

export const TYPE_LABELS: Record<OrderType, string> = {
  limit: "Limit",
  market: "Market",
  stop: "Stop",
  stop_limit: "Stop limit",
};

export const TIF_LABELS: Record<TIF, string> = {
  gtc: "Until cancelled",
  day: "Today only",
  ioc: "Fill now, cancel rest",
  fok: "All now or none",
};

export const needsPrice = (t: OrderType) => t === "limit" || t === "stop_limit";
export const needsStop = (t: OrderType) => t === "stop" || t === "stop_limit";

/** The band limit prices must lie in: settlement ± daily limit (null without a settlement price). */
export function priceBand(i: Pick<Instrument, "settlementCents" | "limitCents">): { lo: number; hi: number } | null {
  if (i.settlementCents === undefined || i.settlementCents === null) return null;
  return { lo: Math.max(0, i.settlementCents - i.limitCents), hi: i.settlementCents + i.limitCents };
}

export type TicketResult =
  | { ok: true; req: OrderRequest }
  | { ok: false; errors: Partial<Record<"price" | "stopPrice" | "qty", string>> };

function checkPrice(
  raw: string,
  i: Pick<Instrument, "tickCents" | "settlementCents" | "limitCents">,
  what: string,
): { cents: number } | { error: string } {
  if (!raw.trim()) return { error: `Enter a ${what}.` };
  const cents = parsePriceToCents(raw);
  if (cents === null || cents <= 0) return { error: `Enter a ${what} such as ${formatPrice(i.settlementCents ?? 10000)}.` };
  if (cents % i.tickCents !== 0)
    return { error: `The ${what} must be a multiple of the ${formatPrice(i.tickCents)} tick.` };
  const band = priceBand(i);
  if (band && (cents < band.lo || cents > band.hi))
    return { error: `Today's limits are ${formatPrice(band.lo)} to ${formatPrice(band.hi)}.` };
  return { cents };
}

/** Validates the ticket for an instrument. */
export function buildOrder(i: Instrument, t: TicketInput): TicketResult {
  const errors: Partial<Record<"price" | "stopPrice" | "qty", string>> = {};
  const req: OrderRequest = { symbol: i.symbol, side: t.side, type: t.type, tif: t.tif, qty: 0 };
  const q = t.qty.trim();
  if (!/^\d+$/.test(q) || Number(q) < 1) errors.qty = "Enter a whole number of contracts (1 or more).";
  else if (Number(q) > MAX_QTY) errors.qty = `At most ${MAX_QTY.toLocaleString("en-US")} contracts per order.`;
  else req.qty = Number(q);
  if (needsPrice(t.type)) {
    const r = checkPrice(t.price, i, "limit price");
    if ("error" in r) errors.price = r.error;
    else req.priceCents = r.cents;
  }
  if (needsStop(t.type)) {
    const r = checkPrice(t.stopPrice, i, "stop price");
    if ("error" in r) errors.stopPrice = r.error;
    else req.stopPriceCents = r.cents;
  }
  if (Object.keys(errors).length) return { ok: false, errors };
  return { ok: true, req };
}

/** Contract value in cents: price × size × qty (null when it cannot be computed exactly). */
export function notionalCents(priceCents: number, size: number, qty: number): number | null {
  const n = priceCents * size * qty;
  return Number.isSafeInteger(n) ? n : null;
}

/** Steps a typed price by n ticks (from the settlement price when the box is empty). */
export function stepPrice(raw: string, i: Pick<Instrument, "tickCents" | "settlementCents">, n: number): string {
  const cur = parsePriceToCents(raw) ?? i.settlementCents ?? 0;
  const snapped = Math.round(cur / i.tickCents) * i.tickCents;
  return formatPrice(Math.max(i.tickCents, snapped + n * i.tickCents)).replace(/,/g, "");
}

export interface EventSummary {
  tone: "ok" | "warn" | "error";
  text: string;
}

/** Plain-English summary of the caller's events after a request (fills, acceptance, rejection). */
export function summarise(
  events: { type: string; qty?: number; priceCents?: number; orderId?: number; reason?: string }[],
): EventSummary {
  const rej = events.find((e) => e.type === "rejected");
  if (rej) return { tone: "error", text: `Rejected: ${rej.reason || "the exchange refused the order"}.` };
  const fills = events.filter((e) => e.type === "trade");
  const filled = fills.reduce((s, e) => s + (e.qty ?? 0), 0);
  const parts: string[] = [];
  if (filled) {
    const prices = [...new Set(fills.map((e) => e.priceCents ?? 0))].sort((a, b) => a - b);
    const at = prices.length === 1 ? formatPrice(prices[0]!) : `${formatPrice(prices[0]!)}–${formatPrice(prices.at(-1)!)}`;
    parts.push(`Filled ${filled} at ${at}`);
  }
  const acc = events.find((e) => e.type === "accepted");
  const cancelled = events.find((e) => e.type === "cancelled");
  const amended = events.find((e) => e.type === "amended");
  if (amended) parts.push(`Order ${amended.orderId} amended`);
  if (cancelled && !filled && !acc) parts.push(`Order ${cancelled.orderId} cancelled`);
  else if (cancelled) parts.push(`rest cancelled${cancelled.reason ? ` (${cancelled.reason})` : ""}`);
  else if (acc && !filled) parts.push(`Order ${acc.orderId} is working`);
  else if (acc && filled && (acc.qty === undefined || filled < acc.qty)) parts.push("rest is working");
  if (events.some((e) => e.type === "triggered")) parts.push("stop triggered");
  if (!parts.length) return { tone: "warn", text: "The exchange sent no confirmation; check your open orders." };
  const text = parts.join("; ");
  return { tone: "ok", text: text.charAt(0).toUpperCase() + text.slice(1) + "." };
}

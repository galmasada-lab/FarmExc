// Typed access to the farmexcd REST API (ARCHITECTURE.md §3a). The site is served from the same
// origin as the API (Caddy proxies /api/*), so paths are relative. Every response must carry
// "mode":"simulation" (D1); anything else is treated as an error and never shown as real data.

/** One listed contract as returned by GET /api/v1/instruments. Prices are integer cents per unit. */
export interface Instrument {
  symbol: string;
  product: string;
  name: string;
  group: string;
  size: number;
  unit: string;
  tickCents: number;
  limitCents: number;
  match: string;
  settlement: string;
  month?: string; // YYYY-MM; absent for spot
  lastTradingDay?: string; // YYYY-MM-DD
  status: "open" | "halted" | string;
  lastCents?: number;
  settlementCents?: number;
  bidCents?: number;
  askCents?: number;
}

export interface Session {
  token: string;
  account: string;
  role: string;
  expires: string; // RFC 3339
}

export interface Position {
  symbol: string;
  netQty: number;
  markCents: number;
  unrealizedCents: number;
}

export interface Account {
  account: string;
  currency: string;
  cashCents: number;
  settlementCents: number;
  unrealizedCents: number;
  equityCents: number;
  maintenanceMarginCents: number;
  initialMarginCents: number;
  spotReserveCents: number;
  availableCents: number;
  marginCall: boolean;
  positions: Position[];
}

/** An API call failed. `status` is 0 when the server could not be reached at all. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    /** Order events sent with a refusal (422), e.g. the rejection with its reason. */
    readonly events?: OrderEvent[],
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export type Fetch = typeof fetch;

const CENT_FIELDS = /Cents$/;

/** Rejects any non-integer amount, so a float can never reach the money formatting (D3). */
export function checkIntegers(v: unknown, path = "data"): void {
  if (Array.isArray(v)) {
    v.forEach((x, i) => checkIntegers(x, `${path}[${i}]`));
  } else if (v && typeof v === "object") {
    for (const [k, x] of Object.entries(v)) {
      if (CENT_FIELDS.test(k) && x !== undefined && !Number.isSafeInteger(x)) {
        throw new ApiError(502, `invalid amount in response: ${path}.${k}`);
      }
      checkIntegers(x, `${path}.${k}`);
    }
  }
}

/** Calls the API and unwraps {"mode":"simulation","data"|"error"}. */
export async function call<T>(
  path: string,
  init: RequestInit & { token?: string } = {},
  fetchImpl: Fetch = fetch,
): Promise<T> {
  const { token, headers, ...rest } = init;
  const h: Record<string, string> = {
    Accept: "application/json",
    ...(headers as Record<string, string>),
  };
  if (rest.body !== undefined) h["Content-Type"] = "application/json";
  if (token) h["Authorization"] = `Bearer ${token}`;
  let res: Response;
  try {
    res = await fetchImpl(path, { ...rest, headers: h });
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") throw e;
    throw new ApiError(0, "The exchange server could not be reached.");
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    throw new ApiError(
      res.status || 502,
      res.ok ? "The exchange server sent an unreadable reply." : `The exchange server answered ${res.status}.`,
    );
  }
  const b = body as { mode?: unknown; data?: unknown; error?: unknown };
  if (b?.mode !== "simulation") {
    throw new ApiError(502, "The server did not mark its reply as simulated; it is not shown.");
  }
  if (!res.ok) {
    const events = (b.data as { events?: unknown } | undefined)?.events;
    let evs: OrderEvent[] | undefined;
    if (Array.isArray(events)) {
      checkIntegers(events, "data.events");
      evs = events as OrderEvent[];
    }
    const reason = evs?.find((e) => e.reason)?.reason;
    throw new ApiError(
      res.status,
      typeof b.error === "string" && b.error
        ? b.error
        : reason
          ? reason
          : `The exchange server answered ${res.status}.`,
      evs,
    );
  }
  checkIntegers(b.data);
  return b.data as T;
}

export function getInstruments(signal?: AbortSignal, fetchImpl?: Fetch): Promise<Instrument[]> {
  return call<Instrument[] | null>("/api/v1/instruments", { signal }, fetchImpl).then((d) => d ?? []);
}

/**
 * POST /api/v1/session. `create` registers a new account with this password (Argon2id on the
 * server); otherwise the password is checked. Wrong passwords answer 401, a taken name 409, too
 * many attempts 429.
 */
export function openSession(account: string, password: string, create: boolean, fetchImpl?: Fetch): Promise<Session> {
  const body = create ? { account, password, create: true } : { account, password };
  return call<Session>("/api/v1/session", { method: "POST", body: JSON.stringify(body) }, fetchImpl);
}

export function getAccount(token: string, signal?: AbortSignal, fetchImpl?: Fetch): Promise<Account> {
  return call<Account>("/api/v1/account", { token, signal }, fetchImpl);
}

// --- trading (terminal) ---

export type Side = "buy" | "sell";
export type OrderType = "limit" | "market" | "stop" | "stop_limit";
export type TIF = "gtc" | "day" | "ioc" | "fok";

/** Body of POST /api/v1/orders and /api/v1/orders/preview. Prices are integer cents per unit. */
export interface OrderRequest {
  symbol: string;
  side: Side;
  type: OrderType;
  tif: TIF;
  priceCents?: number;
  stopPriceCents?: number;
  qty: number;
}

/** One of the caller's own order events (accepted, trade, cancelled, amended, rejected, …). */
export interface OrderEvent {
  type: string;
  seq: number;
  symbol: string;
  orderId?: number;
  role?: "taker" | "maker";
  side?: Side;
  qty?: number;
  priceCents?: number;
  tradeId?: number;
  reason?: string;
}

export interface MarginFigures {
  equityCents: number;
  initialMarginCents: number;
  maintenanceMarginCents: number;
  spotReserveCents: number;
  availableCents: number;
}

/** POST /api/v1/orders/preview: the account before and after the order, and the pre-trade decision. */
export interface OrderPreview {
  symbol: string;
  accepted: boolean;
  reason?: string;
  notionalCents: number;
  maxFeeCents: number;
  before: MarginFigures;
  after: MarginFigures;
}

export interface OpenOrder {
  symbol: string;
  orderId: number;
  side: Side;
  type: OrderType;
  priceCents?: number;
  qty: number;
  filledQty: number;
}

export interface Level {
  priceCents: number;
  qty: number;
  orders: number;
}

export interface Trade {
  id: number;
  timeMs: number;
  priceCents: number;
  qty: number;
  aggressor: Side;
}

/**
 * Sends an order-changing request. A 422 is the exchange refusing the order (risk check or engine
 * rejection); it still carries the events, so it is returned rather than thrown.
 */
async function orderCall(
  path: string,
  method: string,
  token: string,
  body: unknown,
  fetchImpl: Fetch = fetch,
): Promise<OrderEvent[]> {
  try {
    const d = await call<{ events: OrderEvent[] }>(
      path,
      { method, token, body: body === undefined ? undefined : JSON.stringify(body) },
      fetchImpl,
    );
    return d?.events ?? [];
  } catch (e) {
    if (e instanceof ApiError && e.status === 422 && e.events) return e.events;
    throw e;
  }
}

export function placeOrder(token: string, req: OrderRequest, fetchImpl?: Fetch): Promise<OrderEvent[]> {
  return orderCall("/api/v1/orders", "POST", token, req, fetchImpl);
}

export function amendOrder(
  token: string,
  symbol: string,
  orderId: number,
  priceCents: number,
  qty: number,
  fetchImpl?: Fetch,
): Promise<OrderEvent[]> {
  return orderCall(
    `/api/v1/orders/${encodeURIComponent(symbol)}/${orderId}`,
    "PATCH",
    token,
    { priceCents, qty },
    fetchImpl,
  );
}

export function cancelOrder(token: string, symbol: string, orderId: number, fetchImpl?: Fetch): Promise<OrderEvent[]> {
  return orderCall(`/api/v1/orders/${encodeURIComponent(symbol)}/${orderId}`, "DELETE", token, undefined, fetchImpl);
}

export function previewOrder(
  token: string,
  req: OrderRequest,
  signal?: AbortSignal,
  fetchImpl?: Fetch,
): Promise<OrderPreview> {
  return call<OrderPreview>("/api/v1/orders/preview", { method: "POST", token, signal, body: JSON.stringify(req) }, fetchImpl);
}

export function getOpenOrders(token: string, signal?: AbortSignal, fetchImpl?: Fetch): Promise<OpenOrder[]> {
  return call<OpenOrder[] | null>("/api/v1/orders", { token, signal }, fetchImpl).then((d) => d ?? []);
}

/** A digital warehouse receipt held by the account (ARCHITECTURE.md §6). `units` are tonnes etc. */
export interface Receipt {
  id: number;
  product: string;
  grade: string;
  units: number;
  location: string;
  warehouse: string;
  owner: string;
  status: "free" | "encumbered" | "split" | "cancelled" | string;
  parent?: number;
}

export type EscrowState = "funded" | "goods_in_transit" | "inspected" | "released" | "disputed" | "refunded";

/** Physical settlement of one spot trade: paper money held until the goods are delivered and accepted. */
export interface Escrow {
  id: string;
  symbol: string;
  product: string;
  buyer: string;
  seller: string;
  qty: number;
  units: number;
  priceCents: number;
  notionalCents: number;
  /** Exchange trading fees each side was charged when the trade executed (taker/maker, per contract). */
  buyerFeeCents?: number;
  sellerFeeCents?: number;
  state: EscrowState | string;
  receiptId?: number;
  deadline: string; // RFC 3339
}

export function getEscrows(token: string, signal?: AbortSignal, fetchImpl?: Fetch): Promise<Escrow[]> {
  return call<Escrow[] | null>("/api/v1/escrows", { token, signal }, fetchImpl).then((d) => d ?? []);
}

export function getReceipts(token: string, signal?: AbortSignal, fetchImpl?: Fetch): Promise<Receipt[]> {
  return call<Receipt[] | null>("/api/v1/receipts", { token, signal }, fetchImpl).then((d) => d ?? []);
}

/** The seller delivers a free warehouse receipt for the trade (funded → goods shipped). */
export function shipEscrow(token: string, id: string, receiptId: number, fetchImpl?: Fetch): Promise<Escrow> {
  return call<Escrow>(`/api/v1/escrows/${encodeURIComponent(id)}/ship`, { method: "POST", token, body: JSON.stringify({ receiptId }) }, fetchImpl);
}

/** The buyer accepts inspected goods (inspected → completed). */
export function acceptEscrow(token: string, id: string, fetchImpl?: Fetch): Promise<Escrow> {
  return call<Escrow>(`/api/v1/escrows/${encodeURIComponent(id)}/accept`, { method: "POST", token, body: "{}" }, fetchImpl);
}

/** The buyer disputes shipped or inspected goods; the exchange operator then decides. */
export function disputeEscrow(token: string, id: string, reason: string, fetchImpl?: Fetch): Promise<Escrow> {
  return call<Escrow>(`/api/v1/escrows/${encodeURIComponent(id)}/dispute`, { method: "POST", token, body: JSON.stringify({ reason }) }, fetchImpl);
}

/** One of the account's own trades (GET /api/v1/fills). The counterparty is never disclosed. */
export interface Fill {
  id: string; // s<shard>:t<trade>; a spot trade's delivery has the same id
  timeMs: number;
  symbol: string;
  side: "buy" | "sell";
  liquidity: "taker" | "maker";
  priceCents: number;
  qty: number;
  notionalCents: number;
  feeCents: number;
}

export interface FillsPage {
  fills: Fill[];
  /** Pass as `before` for the next (older) page; absent on the last page. */
  next?: string;
}

export function getFills(
  token: string,
  opts: { symbol?: string; limit?: number; before?: string } = {},
  signal?: AbortSignal,
  fetchImpl?: Fetch,
): Promise<FillsPage> {
  const q = new URLSearchParams();
  if (opts.symbol) q.set("symbol", opts.symbol);
  if (opts.limit) q.set("limit", String(opts.limit));
  if (opts.before) q.set("before", opts.before);
  const qs = q.toString();
  return call<FillsPage>(`/api/v1/fills${qs ? `?${qs}` : ""}`, { token, signal }, fetchImpl).then((d) => ({
    fills: d?.fills ?? [],
    next: d?.next || undefined,
  }));
}

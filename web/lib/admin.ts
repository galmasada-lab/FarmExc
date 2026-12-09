// Operator (admin) desk: token handling and the admin endpoints (ARCHITECTURE.md §3a, §6, §8).
// An operator token is printed on the server by `farmexc-admin-token`; it is kept only for this
// browser tab (sessionStorage) and checked by the server on every call.
import { call, type Escrow, type Fetch, type Receipt } from "./api";
import type { Payout, Split, Totals } from "./fees";

export const OPERATOR_KEY = "farmexc-operator";

export interface Operator {
  token: string;
  name: string;
  expiresMs: number;
}

function b64urlJson(part: string): unknown {
  const b64 = part.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((part.length + 3) % 4);
  const bin = atob(b64);
  const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
  return JSON.parse(new TextDecoder().decode(bytes));
}

/**
 * Reads the claims of a pasted operator token without trusting them (the server verifies the
 * signature on every call). Returns the operator or a plain-English problem.
 */
export function parseOperatorToken(raw: string, nowMs: number): Operator | { problem: string } {
  const token = raw.trim();
  const parts = token.split(".");
  if (parts.length !== 3 || parts.some((p) => !/^[A-Za-z0-9_-]+$/.test(p)))
    return { problem: "That is not an operator token. Run `farmexc-admin-token` on the server and paste the first line it prints." };
  let c: { sub?: unknown; role?: unknown; exp?: unknown; mode?: unknown };
  try {
    c = b64urlJson(parts[1]!) as typeof c;
  } catch {
    return { problem: "That token cannot be read. Paste the whole first line printed by `farmexc-admin-token`." };
  }
  if (c.mode !== "simulation") return { problem: "The token is not a simulation-mode token." };
  if (c.role !== "admin") return { problem: "This is a trader token, not an operator token." };
  if (typeof c.sub !== "string" || typeof c.exp !== "number" || !Number.isSafeInteger(c.exp))
    return { problem: "That token cannot be read. Paste the whole first line printed by `farmexc-admin-token`." };
  if (c.exp * 1000 <= nowMs) return { problem: "The token has expired. Print a new one with `farmexc-admin-token`." };
  return { token, name: c.sub, expiresMs: c.exp * 1000 };
}

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

function tabStorage(): Store | null {
  try {
    return typeof window === "undefined" ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

export function saveOperator(token: string, store: Store | null = tabStorage()): void {
  try {
    store?.setItem(OPERATOR_KEY, token);
  } catch {
    /* blocked storage: the sign-in lasts for this page only */
  }
}

export function loadOperator(nowMs: number, store: Store | null = tabStorage()): Operator | null {
  try {
    const raw = store?.getItem(OPERATOR_KEY);
    if (!raw) return null;
    const op = parseOperatorToken(raw, nowMs);
    return "problem" in op ? null : op;
  } catch {
    return null;
  }
}

export function clearOperator(store: Store | null = tabStorage()): void {
  try {
    store?.removeItem(OPERATOR_KEY);
  } catch {
    /* nothing to clear */
  }
}

// ---- API ------------------------------------------------------------------------------------------

export function haltInstrument(token: string, symbol: string, reason: string, f?: Fetch) {
  return call<{ symbol: string; status: string }>(
    `/api/v1/admin/instruments/${encodeURIComponent(symbol)}/halt`,
    { method: "POST", token, body: JSON.stringify({ reason }) },
    f,
  );
}

export function resumeInstrument(token: string, symbol: string, f?: Fetch) {
  return call<{ symbol: string; status: string }>(`/api/v1/admin/instruments/${encodeURIComponent(symbol)}/resume`, { method: "POST", token, body: "{}" }, f);
}

export function getAllEscrows(token: string, state = "", f?: Fetch): Promise<Escrow[]> {
  const q = state ? `?state=${encodeURIComponent(state)}` : "";
  return call<Escrow[] | null>(`/api/v1/admin/escrows${q}`, { token }, f).then((d) => d ?? []);
}

export interface InspectionInput {
  passed: boolean;
  grade: string;
  notes: string;
  reportSha256: string;
}

export function inspectEscrow(token: string, id: string, i: InspectionInput, f?: Fetch): Promise<Escrow> {
  return call<Escrow>(`/api/v1/admin/escrows/${encodeURIComponent(id)}/inspect`, { method: "POST", token, body: JSON.stringify(i) }, f);
}

export function resolveEscrow(token: string, id: string, outcome: "release" | "refund", note: string, f?: Fetch): Promise<Escrow> {
  return call<Escrow>(`/api/v1/admin/escrows/${encodeURIComponent(id)}/resolve`, { method: "POST", token, body: JSON.stringify({ outcome, note }) }, f);
}

export interface ReceiptInput {
  product: string;
  grade: string;
  units: number;
  location: string;
  warehouse: string;
  owner: string;
}

export function issueReceipt(token: string, r: ReceiptInput, f?: Fetch): Promise<Receipt> {
  return call<Receipt>("/api/v1/admin/receipts", { method: "POST", token, body: JSON.stringify(r) }, f);
}

// ---- Helpers --------------------------------------------------------------------------------------

/** Hex SHA-256 of a file's bytes (the lab report stays in the browser; only its fingerprint is sent). */
export async function sha256Hex(data: ArrayBuffer): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", data);
  return Array.from(new Uint8Array(d), (b) => b.toString(16).padStart(2, "0")).join("");
}

export const SHA_RE = /^[0-9a-f]{64}$/;

/** The server's free-text rule (grade, notes, location, warehouse, dispute reasons). */
export const TEXT_RE = /^[\p{L}\p{N} .,:;()/'&+_-]{1,80}$/u;

export function textProblem(label: string, v: string, required = true): string | null {
  const t = v.trim();
  if (!t) return required ? `${label} is required.` : null;
  if ([...t].length > 80) return `${label}: 80 characters at most.`;
  if (!TEXT_RE.test(t)) return `${label}: letters, digits, spaces and basic punctuation only.`;
  return null;
}

/** The operator's work, most urgent first: disputes, then goods waiting for inspection. */
export const QUEUES = [
  { state: "disputed", label: "Disputes" },
  { state: "goods_in_transit", label: "Awaiting inspection" },
  { state: "funded", label: "Awaiting shipment" },
  { state: "inspected", label: "Awaiting buyer" },
  { state: "", label: "All" },
] as const;

/** Whether the operator can resolve a dispute by releasing payment (goods were delivered). */
export function canRelease(e: Pick<Escrow, "state" | "receiptId">): boolean {
  return e.state === "disputed" && !!e.receiptId;
}

export function haltReasonProblem(reason: string): string | null {
  const r = reason.trim();
  const n = [...r].length;
  if (n < 3) return "Give a reason of at least 3 characters (it is recorded in the journal).";
  if (n > 120) return "Keep the reason to 120 characters.";
  if (/[<>\n\r]/.test(r)) return "Use plain text on one line.";
  return null;
}

// ---- simulated market maker (server/internal/marketmaker) ------------------------------------------

export interface MarketMakerSettings {
  enabled: boolean;
  flow: boolean;
  spreadBps: number;
  levels: number;
  sizeLots: number;
  volPct: number;
  maxPosLots: number;
  paused: string[];
}

export interface MarketMakerBook {
  symbol: string;
  product: string;
  quoting: boolean;
  fairCents: number;
  orders: number;
  positionLots: number;
}

export interface MarketMakerStatus {
  settings: MarketMakerSettings;
  accounts: string[];
  flowTrades: number;
  lastTick?: string;
  books: MarketMakerBook[] | null;
}

/** Same limits as the server's Settings.Validate; null when acceptable. */
export function marketMakerProblem(s: MarketMakerSettings): string | null {
  const whole = (n: number) => Number.isInteger(n);
  if (!whole(s.spreadBps) || s.spreadBps < 2 || s.spreadBps > 2000) return "Spread must be a whole number from 2 to 2,000 basis points.";
  if (!whole(s.levels) || s.levels < 1 || s.levels > 5) return "Levels must be 1 to 5.";
  if (!whole(s.sizeLots) || s.sizeLots < 1 || s.sizeLots > 100) return "Size must be 1 to 100 lots.";
  if (!whole(s.volPct) || s.volPct < 0 || s.volPct > 500) return "Volatility must be 0 to 500% of the seasonal default.";
  if (!whole(s.maxPosLots) || s.maxPosLots < 1 || s.maxPosLots > 10_000) return "Position limit must be 1 to 10,000 lots.";
  return null;
}

export function getMarketMaker(token: string, f?: Fetch) {
  return call<MarketMakerStatus>("/api/v1/admin/market-maker", { token }, f);
}

export function updateMarketMaker(token: string, s: MarketMakerSettings, f?: Fetch) {
  return call<MarketMakerStatus>("/api/v1/admin/market-maker", { method: "PUT", token, body: JSON.stringify(s) }, f);
}

// ---- contract wizard (server/internal/api/contracts.go) --------------------------------------------

export interface ListableMonth {
  symbol: string;
  month: string;
  lastTradingDay: string;
  suggestedCents: number;
}

export interface ContractSpec {
  product: string;
  name: string;
  size: number;
  unit: string;
  tickCents: number;
  tickValueCents: number;
  limitCents: number;
  match: string;
  settlement: string;
  listed: string[];
  listable: ListableMonth[];
}

export function getContractSpec(token: string, product: string, f?: Fetch) {
  return call<ContractSpec>(`/api/v1/admin/contracts/${encodeURIComponent(product)}`, { token }, f);
}

export function listContract(token: string, symbol: string, openingCents: number, f?: Fetch) {
  return call<ListableMonth>("/api/v1/admin/contracts", { method: "POST", token, body: JSON.stringify({ symbol, openingCents }) }, f);
}

/** A deal escrow of the provider layer (server/internal/escrow): sandbox until a licensed partner is chosen. */
export interface DealEscrow {
  id: string;
  provider: string;
  reference: { kind: string; dealId: string; orderId?: string };
  buyer: string;
  seller: string;
  amountMinor: number;
  currency: string;
  split: Split;
  payouts: Payout[] | null;
  totals: Totals;
  status: string;
  dispute?: string;
  resolution?: string;
}

export function getDealEscrows(token: string, f?: Fetch): Promise<DealEscrow[]> {
  return call<DealEscrow[] | null>("/api/v1/admin/deal-escrows", { token }, f).then((d) => d ?? []);
}

export type DealAction =
  | { action: "partial-release"; amountMinor: number; note?: string }
  | { action: "release"; note?: string }
  | { action: "refund"; reason: string }
  | { action: "resolve"; outcome: "release" | "refund" | "settle"; amountMinor?: number; note: string };

export function dealEscrowAction(token: string, id: string, a: DealAction, f?: Fetch): Promise<DealEscrow> {
  const { action, ...body } = a;
  return call<DealEscrow>(`/api/v1/admin/deal-escrows/${encodeURIComponent(id)}/${action}`, { method: "POST", token, body: JSON.stringify(body) }, f);
}

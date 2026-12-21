import { call, type Fetch } from "./api";
import { formatMoney } from "./fx";

// Farm inputs, input vouchers and input credit (server/internal/inputs, api/inputs.go). Money is
// integer minor units of one currency per offer, order, voucher and request. Simulation: nothing
// is paid or lent.

export const CATEGORY_LABELS: Record<string, string> = {
  seed: "Seed",
  fertiliser: "Fertiliser",
  crop_protection: "Crop protection",
  feed: "Animal feed",
  veterinary: "Veterinary",
  equipment_hire: "Equipment hire",
  irrigation: "Irrigation",
  packaging: "Packaging",
  services: "Services",
};

export const UNIT_LABELS: Record<string, string> = {
  kg: "kg",
  t: "tonne",
  l: "litre",
  bag25: "25 kg bag",
  bag50: "50 kg bag",
  unit: "unit",
  hour: "hour",
  day: "day",
  ha: "hectare",
};

export const MAX_ADVANCE_PCT = 60;

export interface InputOffer {
  id: string;
  supplier: string;
  mine?: boolean;
  category: string;
  name: string;
  brand?: string;
  countries: string[];
  unit: string;
  currency: string;
  priceMinor: number;
  minQty: number;
  leadDays: number;
  certified?: string;
  note?: string;
  status: "open" | "withdrawn";
  createdAt: string;
}

export interface InputOfferInput {
  category: string;
  name: string;
  brand?: string;
  countries: string[];
  unit: string;
  currency: string;
  priceMinor: number;
  minQty?: number;
  leadDays?: number;
  certified?: string;
  note?: string;
}

export interface Voucher {
  id: string;
  sponsor: string;
  farmer: string;
  currency: string;
  amountMinor: number;
  remainingMinor: number;
  categories?: string[];
  note?: string;
  createdAt: string;
  expiresAt: string;
  expired?: boolean;
}

export interface InputOrder {
  id: string;
  offerId: string;
  input: string;
  category: string;
  farmer: string;
  supplier: string;
  qty: number;
  unit: string;
  currency: string;
  priceMinor: number;
  totalMinor: number;
  voucherId?: string;
  voucherMinor?: number;
  dueMinor: number;
  country: string;
  place: string;
  note?: string;
  status: "requested" | "confirmed" | "delivered" | "cancelled";
  deliverBy?: string;
  createdAt: string;
}

export interface InputsDesk {
  offers: InputOffer[] | null;
  orders: InputOrder[] | null;
  incoming: InputOrder[] | null;
  vouchers: Voucher[] | null;
  vouchersGiven: Voucher[] | null;
}

export interface Collateral {
  listingId: string;
  product: string;
  qtyKg: number;
  harvestDate?: string;
  valueMinor: number;
  advancePct: number;
}

export interface FinanceRequest {
  id: string;
  farmer?: string;
  mine?: boolean;
  country: string;
  currency: string;
  amountMinor: number;
  purpose: string;
  tenorDays: number;
  collateral?: Collateral;
  status: "open" | "agreed" | "withdrawn";
  offers: number;
  agreedOffer?: string;
  createdAt: string;
  disclaimer: string;
}

export interface FinanceOffer {
  id: string;
  requestId: string;
  funder: string;
  rateBpsYear: number;
  feeMinor: number;
  note?: string;
  currency: string;
  interestMinor: number;
  repayMinor: number;
  costBpsYear: number;
  status: "open" | "accepted" | "declined" | "withdrawn";
  createdAt: string;
}

export interface FinanceDesk {
  requests: FinanceRequest[];
  received: FinanceOffer[] | null;
  made: FinanceOffer[] | null;
}

/** "12.5%" from basis points. */
export const pct = (bps: number) => `${(bps / 100).toLocaleString("en", { maximumFractionDigits: 2 })}%`;

/** Parses a percentage like "12.5" into basis points, or null. */
export function parsePct(input: string): number | null {
  const s = input.replace(/[\s%]/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(s)) return null;
  const [w = "0", f = ""] = s.split(".");
  return Number(w) * 100 + Number((f + "00").slice(0, 2));
}

/**
 * The same simple-interest sum the server makes (inputs.Price): interest on the amount for the
 * tenor at actual/365, rounded half up, so the form can preview an offer before it is sent.
 */
export function previewRepay(amountMinor: number, tenorDays: number, rateBps: number, feeMinor: number) {
  const n = BigInt(amountMinor) * BigInt(rateBps) * BigInt(tenorDays);
  const den = 10_000n * 365n;
  const interest = Number((n + den / 2n) / den);
  return { interest, repay: amountMinor + interest + feeMinor };
}

export const orderLine = (o: InputOrder) =>
  `${o.qty.toLocaleString("en")} × ${UNIT_LABELS[o.unit] ?? o.unit} of ${o.input} = ${formatMoney(o.totalMinor, o.currency)}`;

export function listInputOffers(f: { category?: string; country?: string } = {}, token?: string, fetchImpl?: Fetch) {
  const p = new URLSearchParams();
  if (f.category) p.set("category", f.category);
  if (f.country) p.set("country", f.country);
  const q = p.toString();
  return call<InputOffer[]>(`/api/v1/inputs/offers${q ? `?${q}` : ""}`, { token }, fetchImpl);
}

const post = <T>(path: string, token: string, body?: unknown, f?: Fetch) =>
  call<T>(path, { method: "POST", token, ...(body === undefined ? {} : { body: JSON.stringify(body) }) }, f);

export const createInputOffer = (token: string, input: InputOfferInput, f?: Fetch) => post<InputOffer>("/api/v1/inputs/offers", token, input, f);
export const withdrawInputOffer = (token: string, id: string, f?: Fetch) =>
  post<InputOffer>(`/api/v1/inputs/offers/${encodeURIComponent(id)}/withdraw`, token, undefined, f);
export const orderInput = (token: string, id: string, body: { qty: number; country: string; place: string; voucherId?: string; note?: string }, f?: Fetch) =>
  post<InputOrder>(`/api/v1/inputs/offers/${encodeURIComponent(id)}/orders`, token, body, f);
export const orderAction = (token: string, id: string, action: "confirm" | "received" | "cancel", f?: Fetch) =>
  post<InputOrder>(`/api/v1/inputs/orders/${encodeURIComponent(id)}/${action}`, token, undefined, f);
export const giveVoucher = (
  token: string,
  body: { farmer: string; currency: string; amountMinor: number; categories?: string[]; days?: number; note?: string },
  f?: Fetch,
) => post<Voucher>("/api/v1/inputs/vouchers", token, body, f);
export const getInputsDesk = (token: string, f?: Fetch) => call<InputsDesk>("/api/v1/inputs/mine", { token }, f);

export const listFinance = (token?: string, f?: Fetch) => call<FinanceRequest[]>("/api/v1/finance/requests", { token }, f);
export const requestFinance = (
  token: string,
  body: { currency: string; amountMinor: number; purpose: string; tenorDays: number; country: string; saleListing?: string },
  f?: Fetch,
) => post<FinanceRequest>("/api/v1/finance/requests", token, body, f);
export const withdrawFinance = (token: string, id: string, f?: Fetch) =>
  post<FinanceRequest>(`/api/v1/finance/requests/${encodeURIComponent(id)}/withdraw`, token, undefined, f);
export const offerFinance = (token: string, id: string, body: { rateBpsYear: number; feeMinor: number; note?: string }, f?: Fetch) =>
  post<FinanceOffer>(`/api/v1/finance/requests/${encodeURIComponent(id)}/offers`, token, body, f);
export const answerFinance = (token: string, id: string, action: "accept" | "decline" | "withdraw", f?: Fetch) =>
  post<FinanceOffer>(`/api/v1/finance/offers/${encodeURIComponent(id)}/${action}`, token, undefined, f);
export const getFinanceDesk = (token: string, f?: Fetch) => call<FinanceDesk>("/api/v1/finance/mine", { token }, f);

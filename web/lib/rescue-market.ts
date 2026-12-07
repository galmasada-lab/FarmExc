import { call, type Fetch } from "./api";
import type { FeedItem, Kind, Quote, Trace } from "./rescue";

// Fast sales and shipments (server/internal/api/rescue.go, rescue/market.go). Everything is
// simulated: no goods or money move and no carrier is booked.

export type OfferKind = "instant" | "clock";
export type OfferState = "open" | "accepted" | "expired" | "withdrawn";

export interface OfferBuyer {
  destId: string;
  name: string;
  kind: Kind;
  priceCentsPerT: number;
  netCentsPerT: number;
  grade?: string;
}

export interface Offer {
  id: string;
  kind: OfferKind;
  state: OfferState;
  kg: number;
  lot: FeedItem;
  expiresMs: number;
  createdMs: number;
  priceCentsPerT: number;
  buyers?: OfferBuyer[];
  floorCentsPerT?: number;
  winner?: string;
  simulated: boolean;
}

export interface OfferInput {
  kind: OfferKind;
  kg: number;
  ttlMinutes: number;
}

export interface ShipmentEvent {
  ts: string;
  state: string;
  note?: string;
}

export type EscrowState = "held" | "released" | "disputed" | "refunded";

export interface InspectionInput {
  grade: string;
  defectBps: number;
  note?: string;
  reportSha256?: string;
}

export interface Escrow {
  state: EscrowState;
  amountCents: number;
  spec: { grade?: string; maxDefectBps: number };
  inspection?: InspectionInput & { passed: boolean; reason?: string; tsMs: number };
  resolution?: string;
  simulated: boolean;
}

export interface Score {
  account: string;
  deals: number;
  onTimeBps: number;
  inspectionPassBps: number;
  promptInspectionBps: number;
  upheldDisputeBps: number;
  scoreBps: number;
  grade: string;
  simulated: boolean;
}

export type ShipmentState = "booked" | "goods_in_transit" | "arrived" | "inspected" | "cancelled";

export interface Shipment {
  id: string;
  lotId: string;
  source: string;
  farmer: string;
  buyer: string;
  kg: number;
  priceCentsPerT: number;
  createdMs: number;
  carrier: string;
  state: ShipmentState;
  events: ShipmentEvent[];
  quote: Quote;
  tempBreaches: number;
  escrow: Escrow;
  trace?: Trace;
  simulated: boolean;
}

export interface Deal {
  source: string;
  lotId: string;
  buyer: string;
  kg: number;
  priceCentsPerT: number;
  shipment: Shipment;
  simulated: boolean;
}

export interface BuyerDestination {
  id: string;
  name: string;
  kind: Kind;
  product: string;
  priceCentsPerT: number;
}

export interface StandingOrder {
  id: string;
  buyer: BuyerDestination;
  discountBps: number;
  remainingKg: number;
  active: boolean;
  account: string;
  createdMs: number;
  simulated: boolean;
}

const lot = (id: string) => `/api/v1/rescue/lots/${encodeURIComponent(id)}`;

export const createOffer = (token: string, lotId: string, in_: OfferInput, f?: Fetch) =>
  call<Offer>(`${lot(lotId)}/offers`, { token, method: "POST", body: JSON.stringify(in_) }, f);
export const getLotOffers = (token: string, lotId: string, f?: Fetch) => call<Offer[]>(`${lot(lotId)}/offers`, { token }, f);
export const sellToStanding = (token: string, lotId: string, destId: string, f?: Fetch) =>
  call<Deal>(`${lot(lotId)}/sell`, { token, method: "POST", body: JSON.stringify({ destId, kg: 0 }) }, f);
export const getOpenOffers = (token: string, f?: Fetch) => call<Offer[]>("/api/v1/rescue/offers", { token }, f);
export const acceptOffer = (token: string, id: string, f?: Fetch) =>
  call<Deal>(`/api/v1/rescue/offers/${encodeURIComponent(id)}/accept`, { token, method: "POST" }, f);
export const getMyDestinations = (token: string, f?: Fetch) => call<BuyerDestination[]>("/api/v1/rescue/my-destinations", { token }, f);
export const getStanding = (token: string, f?: Fetch) => call<StandingOrder[]>("/api/v1/rescue/standing-orders", { token }, f);
export const placeStanding = (token: string, destinationId: string, kg: number, discountBps: number, f?: Fetch) =>
  call<StandingOrder>("/api/v1/rescue/standing-orders", { token, method: "POST", body: JSON.stringify({ destinationId, kg, discountBps }) }, f);
export const cancelStanding = (token: string, id: string, f?: Fetch) =>
  call<StandingOrder>(`/api/v1/rescue/standing-orders/${encodeURIComponent(id)}/cancel`, { token, method: "POST" }, f);
export const getShipments = (token: string, f?: Fetch) => call<Shipment[]>("/api/v1/rescue/shipments", { token }, f);
export const inspectShipment = (token: string, id: string, in_: InspectionInput, f?: Fetch) =>
  call<Shipment>(`/api/v1/rescue/shipments/${encodeURIComponent(id)}/inspect`, { token, method: "POST", body: JSON.stringify(in_) }, f);
export interface Member {
  id: string;
  name: string;
  village?: string;
  active: boolean;
  createdMs: number;
}

export const getMembers = (token: string, f?: Fetch) => call<Member[]>("/api/v1/rescue/members", { token }, f);
export const putMember = (token: string, m: { id: string; name: string; village: string }, f?: Fetch) =>
  call<Member>("/api/v1/rescue/members", { token, method: "POST", body: JSON.stringify(m) }, f);
export const removeMember = (token: string, id: string, f?: Fetch) =>
  call<Member>(`/api/v1/rescue/members/${encodeURIComponent(id)}/remove`, { token, method: "POST" }, f);

export const getMyScore = (token: string, f?: Fetch) => call<Score>("/api/v1/rescue/my-score", { token }, f);
export const getDisputes = (token: string, f?: Fetch) => call<Shipment[]>("/api/v1/admin/rescue/disputes", { token }, f);
export const resolveDispute = (token: string, id: string, release: boolean, note: string, f?: Fetch) =>
  call<Shipment>(`/api/v1/admin/rescue/shipments/${encodeURIComponent(id)}/resolve`, { token, method: "POST", body: JSON.stringify({ release, note }) }, f);

export const ESCROW_LABEL: Record<EscrowState, string> = {
  held: "Payment held until inspection",
  released: "Paid to the farmer",
  disputed: "Disputed: FarmExc is reviewing",
  refunded: "Refunded to the buyer",
};

/** Basis points as a percent: 500 → "5%", 501 → "5.01%". */
export function bpsPct(bps: number): string {
  return `${(bps / 100).toLocaleString("en-US", { maximumFractionDigits: 2 })}%`;
}

/** The buyer's inspection form: grade required, defects as a percent (2 decimals → basis points). */
export function checkInspection(grade: string, defectsPct: string, note: string): { problem?: string; input?: InspectionInput } {
  const g = grade.trim();
  if (!/^[\p{L}\p{N} +-]{1,20}$/u.test(g)) return { problem: "Enter the grade you found (letters, digits, spaces, + or -)." };
  const d = defectsPct.trim() === "" ? 0 : Number(defectsPct);
  if (!Number.isFinite(d) || d < 0 || d > 100) return { problem: "Defects must be between 0 and 100%." };
  const n = note.trim();
  return { input: { grade: g, defectBps: Math.round(d * 100), ...(n ? { note: n } : {}) } };
}

/** Same rule as the server (rescue/escrow.go): single letters rank A best; other grades must match. */
export function gradeMeets(got: string, want?: string): boolean {
  if (!want) return true;
  const g = got.trim().toUpperCase();
  const w = want.trim().toUpperCase();
  if (/^[A-Z]$/.test(g) && /^[A-Z]$/.test(w)) return g <= w;
  return g === w;
}

/** A readable grade: "new" for accounts with fewer than 3 finished deals. */
export function gradeText(g?: string): string {
  return !g ? "" : g === "new" ? "new buyer" : `grade ${g}`;
}

export const SHIPMENT_LABEL: Record<ShipmentState, string> = {
  booked: "Booked",
  goods_in_transit: "In transit",
  arrived: "Arrived",
  inspected: "Inspected",
  cancelled: "Cancelled",
};

export const OFFER_LABEL: Record<OfferState, string> = {
  open: "Open",
  accepted: "Sold",
  expired: "Expired",
  withdrawn: "Closed",
};

/** Time left until ms, as "45 min" / "2 h 5 min" / "closed". */
export function timeLeft(untilMs: number, nowMs: number): string {
  const m = Math.ceil((untilMs - nowMs) / 60_000);
  if (m <= 0) return "closed";
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ""}`;
}

export interface SellForm {
  kind: OfferKind;
  tonnes: string;
  minutes: string;
}

/** Checks the "sell fast" form against what is left on the lot; kg 0 = everything left. */
export function checkSell(f: SellForm, leftKg: number): { problem?: string; input?: OfferInput } {
  let kg = 0;
  if (f.tonnes.trim() !== "") {
    const t = Number(f.tonnes);
    if (!Number.isFinite(t) || t <= 0) return { problem: "Enter the tonnes to sell, or leave it empty for everything left." };
    kg = Math.round(t * 1000);
    if (kg > leftKg) return { problem: `Only ${leftKg.toLocaleString("en-US")} kg are left on this lot.` };
  }
  const m = Number(f.minutes);
  if (!Number.isInteger(m) || m < 5 || m > 1440) return { problem: "The offer must stay open between 5 and 1,440 minutes." };
  return { input: { kind: f.kind, kg, ttlMinutes: m } };
}

/** Standing order form: kg from tonnes, discount from percent (2 decimals → basis points). */
export function checkStanding(tonnes: string, discountPct: string): { problem?: string; kg?: number; discountBps?: number } {
  const t = Number(tonnes);
  if (!Number.isFinite(t) || t <= 0) return { problem: "Enter how many tonnes you will take." };
  const d = discountPct.trim() === "" ? 0 : Number(discountPct);
  if (!Number.isFinite(d) || d < 0 || d >= 100) return { problem: "The discount must be between 0 and 99.99%." };
  return { kg: Math.round(t * 1000), discountBps: Math.round(d * 100) };
}

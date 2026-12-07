import { call, type Fetch } from "./api";
import type { FeedItem, Kind, Quote } from "./rescue";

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
export const inspectShipment = (token: string, id: string, note: string, f?: Fetch) =>
  call<Shipment>(`/api/v1/rescue/shipments/${encodeURIComponent(id)}/inspect`, { token, method: "POST", body: JSON.stringify({ note }) }, f);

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

import { call, type Fetch } from "./api";
import { formatMoney } from "./fx";

// The land desk (server/internal/land, api/land.go): land for sale or lease and farm partnerships
// that want an investor. Money is integer minor units of the listing's currency; area is tenths of
// a hectare. Simulation: FarmExc verifies no title and holds no money.

export type LandKind = "sale" | "lease" | "partnership";

export interface Partnership {
  seekingMinor: number;
  structure: string;
  sharePct?: number;
  years: number;
  plan: string;
  crops?: number[];
}

export interface Crop {
  fao: number;
  name: string;
}

export interface LandListing {
  id: string;
  kind: LandKind;
  owner?: string;
  mine?: boolean;
  title: string;
  country: string;
  region?: string;
  areaHaE1: number;
  currency: string;
  priceMinor?: number;
  priceBasis?: "per_ha" | "total" | "per_ha_year";
  leaseYears?: number;
  water: string;
  soil?: string;
  currentUse?: string;
  suitable?: Crop[];
  titleStatus: string;
  latE1?: number;
  lonE1?: number;
  partnership?: Partnership;
  note?: string;
  status: "open" | "closed" | "withdrawn";
  inquiries: number;
  createdAt: string;
  expiresAt: string;
  disclaimer: string;
}

export interface LandListingInput {
  kind: LandKind;
  title: string;
  country: string;
  region?: string;
  areaHaE1: number;
  currency: string;
  priceMinor?: number;
  priceBasis?: string;
  leaseYears?: number;
  water: string;
  soil?: string;
  currentUse?: string;
  suitable?: number[];
  titleStatus: string;
  partnership?: Partnership;
  note?: string;
}

export interface Inquiry {
  id: string;
  listingId: string;
  listing?: string;
  party: string;
  partyType?: string;
  message: string;
  offerMinor?: number;
  currency: string;
  visit?: boolean;
  status: "open" | "answered" | "declined" | "withdrawn";
  reply?: string;
  createdAt: string;
  repliedAt?: string;
}

export interface LandMine {
  listings: LandListing[];
  received: Inquiry[];
  sent: Inquiry[];
}

export interface LandFilter {
  kind?: LandKind | "";
  country?: string;
  fao?: number;
  minHaE1?: number;
}

export const KIND_LABELS: Record<LandKind, string> = {
  sale: "For sale",
  lease: "For lease",
  partnership: "Partner wanted",
};

export const WATER_LABELS: Record<string, string> = {
  rainfed: "Rain-fed",
  irrigated_canal: "Irrigated (canal)",
  irrigated_well: "Irrigated (well or borehole)",
  irrigated_river: "Irrigated (river)",
  drip: "Drip irrigation",
  none: "No water source",
};

export const TITLE_LABELS: Record<string, string> = {
  registered_freehold: "Registered freehold title",
  registered_leasehold: "Registered leasehold",
  customary: "Customary land",
  communal: "Communal land",
  pending_registration: "Registration pending",
};

export const STRUCTURE_LABELS: Record<string, string> = {
  equity_share: "Share of the farm business",
  crop_share: "Share of the crop",
  revenue_share: "Share of sales revenue",
  lease_back: "Investor buys, farmer leases back",
};

/** "12.5 ha" from tenths of a hectare. */
export function areaText(haE1: number): string {
  const ha = haE1 / 10;
  return `${ha.toLocaleString("en", { maximumFractionDigits: 1 })} ha`;
}

/** Parses "12.5" hectares into tenths, or null. */
export function parseHa(input: string): number | null {
  const s = input.replace(/[\s,]/g, "");
  if (!/^\d+(\.\d)?$/.test(s)) return null;
  const [w = "0", f = "0"] = s.split(".");
  const v = Number(w) * 10 + Number(f);
  return v > 0 ? v : null;
}

/** The headline price of a listing in words. */
export function priceText(l: LandListing): string {
  if (l.kind === "partnership" && l.partnership) {
    const p = l.partnership;
    const share = p.structure === "lease_back" ? "" : `, ${p.sharePct}% ${p.structure === "equity_share" ? "of the business" : p.structure === "crop_share" ? "of the crop" : "of revenue"}`;
    return `Seeks ${formatMoney(p.seekingMinor, l.currency)} for ${p.years} year${p.years === 1 ? "" : "s"}${share}`;
  }
  if (!l.priceMinor) return "Price on request";
  const m = formatMoney(l.priceMinor, l.currency);
  if (l.priceBasis === "per_ha") return `${m} per hectare`;
  if (l.priceBasis === "per_ha_year") return `${m} per hectare a year, ${l.leaseYears} year${l.leaseYears === 1 ? "" : "s"}`;
  return `${m} for the whole plot`;
}

/** Total value of a sale or one year's rent, when the price is per hectare. */
export function totalText(l: LandListing): string | null {
  if (!l.priceMinor || l.priceBasis === "total" || l.kind === "partnership") return null;
  const total = Math.round((l.priceMinor * l.areaHaE1) / 10);
  return l.priceBasis === "per_ha_year" ? `${formatMoney(total, l.currency)} a year for ${areaText(l.areaHaE1)}` : `${formatMoney(total, l.currency)} for ${areaText(l.areaHaE1)}`;
}

export function listLand(f: LandFilter = {}, token?: string, fetchImpl?: Fetch) {
  const p = new URLSearchParams();
  if (f.kind) p.set("kind", f.kind);
  if (f.country) p.set("country", f.country);
  if (f.fao) p.set("fao", String(f.fao));
  if (f.minHaE1) p.set("minHaE1", String(f.minHaE1));
  const q = p.toString();
  return call<LandListing[]>(`/api/v1/land/listings${q ? `?${q}` : ""}`, { token }, fetchImpl);
}

export const createLand = (token: string, input: LandListingInput, f?: Fetch) =>
  call<LandListing>("/api/v1/land/listings", { method: "POST", token, body: JSON.stringify(input) }, f);

export const closeLand = (token: string, id: string, action: "withdraw" | "close", f?: Fetch) =>
  call<LandListing>(`/api/v1/land/listings/${encodeURIComponent(id)}/${action}`, { method: "POST", token }, f);

export const sendInquiry = (token: string, id: string, body: { message: string; offerMinor?: number; visit?: boolean }, f?: Fetch) =>
  call<Inquiry>(`/api/v1/land/listings/${encodeURIComponent(id)}/inquiries`, { method: "POST", token, body: JSON.stringify(body) }, f);

export const answerInquiry = (token: string, id: string, action: "reply" | "decline" | "withdraw", reply = "", f?: Fetch) =>
  call<Inquiry>(`/api/v1/land/inquiries/${encodeURIComponent(id)}/${action}`, {
    method: "POST",
    token,
    ...(action === "withdraw" ? {} : { body: JSON.stringify({ reply }) }),
  }, f);

export const getLandMine = (token: string, f?: Fetch) => call<LandMine>("/api/v1/land/mine", { token }, f);

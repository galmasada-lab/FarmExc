import { call, type Fetch } from "./api";
import { formatMoney } from "./fx";
import { perTonneToUnit, unitOf } from "./units";

// The offer and request board (server/internal/board, api/board.go). Prices are integer minor
// units of the listing's currency per tonne; the page shows them per the reader's unit. Simulated.

export type Side = "sell" | "buy";
export type PaymentMethod = "escrow_on_delivery" | "escrow_on_inspection" | "advance_balance";
export type Remedy = "price_discount" | "return" | "arbitration";

export interface Terms {
  incoterm: string;
  place: string;
  packaging: string;
  deliverFrom: string;
  deliverTo: string;
  paymentMethod: PaymentMethod;
  advancePct?: number;
  payDays: number;
  inspectionHours: number;
  tolerancePct: number;
  remedy: Remedy;
  grade?: string;
  quality?: Record<string, number>;
  certifications?: string[];
  /** Countries the goods leave and reach (ISO alpha-2); empty = the listing's own country. */
  origin?: string;
  destination?: string;
}

export interface Listing {
  id: string;
  side: Side;
  owner?: string;
  fao: number;
  product: string;
  group: string;
  variety?: string;
  country: string;
  region?: string;
  qtyKg: number;
  minKg: number;
  leftKg: number;
  currency: string;
  unit: string;
  priceType: "fixed" | "open";
  priceMinorPerT?: number;
  forward: boolean;
  harvestDate?: string;
  terms: Terms;
  note?: string;
  status: "open" | "closed" | "withdrawn" | "expired";
  createdAt: string;
  expiresAt: string;
  bids: number;
  mine?: boolean;
}

export interface Bid {
  id: string;
  listingId: string;
  party?: string;
  by: "owner" | "party";
  qtyKg: number;
  priceMinorPerT: number;
  terms: Terms;
  note?: string;
  status: "open" | "countered" | "accepted" | "rejected" | "withdrawn";
  at: string;
  replyTo?: string;
}

export interface Deal {
  id: string;
  listingId: string;
  bidId: string;
  seller: string;
  buyer: string;
  fao: number;
  product: string;
  qtyKg: number;
  priceMinorPerT: number;
  currency: string;
  amountMinor: number;
  terms: Terms;
  forward: boolean;
  escrowId?: string;
  escrowNote?: string;
  /** Trade documents (tradedocs codes) the escrow waits for before release. */
  documents?: string[];
  createdAt: string;
}

export interface Mine {
  listings: Listing[];
  bids: Bid[];
  deals: Deal[];
}

export interface QualityParam {
  code: string;
  label: string;
  unit: string;
  limit: "max" | "min" | "about";
  typical?: number;
  hi: number;
}

export interface QualitySpec {
  group: string;
  params: QualityParam[];
  grades: string[];
  standards: string[];
}

export interface QualityAnswer {
  spec: QualitySpec;
  product: string;
  certifications: string[];
  incoterms: string[];
  packaging: string[];
}

export interface ListingInput {
  side: Side;
  fao: number;
  variety?: string;
  country: string;
  region?: string;
  qtyKg: number;
  minKg?: number;
  currency: string;
  unit: string;
  priceType: "fixed" | "open";
  priceMinorPerT?: number;
  harvestDate?: string;
  days?: number;
  terms: Terms;
  note?: string;
}

export interface BidInput {
  party?: string;
  qtyKg: number;
  priceMinorPerT: number;
  terms?: Terms;
  note?: string;
}

export interface BoardFilter {
  side?: Side;
  fao?: number;
  country?: string;
  forward?: "yes" | "no";
}

export function boardQuery(f: BoardFilter): string {
  const q = new URLSearchParams();
  if (f.side) q.set("side", f.side);
  if (f.fao) q.set("fao", String(f.fao));
  if (f.country) q.set("country", f.country);
  if (f.forward) q.set("forward", f.forward);
  const s = q.toString();
  return s ? `?${s}` : "";
}

export const listListings = (f: BoardFilter, token?: string, fx?: Fetch) => call<Listing[]>(`/api/v1/board/listings${boardQuery(f)}`, { token }, fx);
export const getQuality = (fao: number, f?: Fetch) => call<QualityAnswer>(`/api/v1/board/quality?fao=${fao}`, {}, f);
export const createListing = (token: string, l: ListingInput, f?: Fetch) =>
  call<Listing>("/api/v1/board/listings", { method: "POST", token, body: JSON.stringify(l) }, f);
export const withdrawListing = (token: string, id: string, f?: Fetch) =>
  call<Listing>(`/api/v1/board/listings/${encodeURIComponent(id)}/withdraw`, { method: "POST", token }, f);
export const getThread = (token: string, id: string, f?: Fetch) => call<Bid[]>(`/api/v1/board/listings/${encodeURIComponent(id)}/bids`, { token }, f);
export const placeBid = (token: string, id: string, b: BidInput, f?: Fetch) =>
  call<Bid>(`/api/v1/board/listings/${encodeURIComponent(id)}/bids`, { method: "POST", token, body: JSON.stringify(b) }, f);
export const answerBid = (token: string, id: string, action: "accept" | "reject" | "withdraw", f?: Fetch) =>
  call<{ bid: Bid; deal?: Deal | null }>(`/api/v1/board/bids/${encodeURIComponent(id)}/${action}`, { method: "POST", token }, f);
export const getMine = (token: string, f?: Fetch) => call<Mine>("/api/v1/board/mine", { token }, f);

export const INCOTERMS = ["EXW", "FCA", "CPT", "CIP", "DAP", "DPU", "DDP", "FAS", "FOB", "CFR", "CIF"];

export const PACKAGING: Record<string, string> = {
  bulk: "Bulk",
  bag25: "25 kg bags",
  bag50: "50 kg bags",
  bag60: "60 kg bags",
  bag90: "90 kg bags",
  bigbag: "Big bags (about 1 t)",
  crate: "Crates",
  carton: "Cartons",
  tank: "Tank",
  reefer_container: "Reefer container",
  live: "Live animals",
  other: "Other",
};

export const CERTIFICATIONS: Record<string, string> = {
  globalgap: "GLOBALG.A.P.",
  organic_eu: "Organic (EU)",
  organic_usda: "Organic (USDA)",
  organic_jas: "Organic (JAS)",
  fairtrade: "Fairtrade",
  rainforest_alliance: "Rainforest Alliance",
  halal: "Halal",
  kosher: "Kosher",
  haccp: "HACCP",
  iso22000: "ISO 22000",
  brcgs: "BRCGS",
  fssc22000: "FSSC 22000",
};

export const REMEDIES: Record<Remedy, string> = {
  price_discount: "the price is reduced by the agreed discount",
  return: "the buyer may refuse the goods and the seller takes them back",
  arbitration: "an independent inspector decides",
};

/** The payment term in one plain sentence. */
export function paymentSentence(t: Terms): string {
  const days = t.payDays === 0 ? "the same day" : `${t.payDays} day${t.payDays === 1 ? "" : "s"} later`;
  switch (t.paymentMethod) {
    case "escrow_on_delivery":
      return `The buyer pays into escrow before delivery; the money is released when the goods arrive and reaches the seller ${days}.`;
    case "escrow_on_inspection":
      return `The buyer pays into escrow before delivery; the money is released after the ${t.inspectionHours}-hour inspection and reaches the seller ${days}.`;
    case "advance_balance":
      return `Pre-harvest: ${t.advancePct ?? 0}% is released to the seller at signing once the buyer funds escrow, the rest on delivery, reaching the seller ${days}.`;
  }
}

/** What happens if goods arrive outside the agreed quality. */
export function rejectionSentence(t: Terms): string {
  const tol = t.tolerancePct ? ` Quantity may differ by up to ${t.tolerancePct}%.` : "";
  return `The buyer has ${t.inspectionHours} hours after arrival to check the goods. If they are outside the agreed quality, ${REMEDIES[t.remedy]}.${tol}`;
}

/** The listing's price per the reader's unit in the listing's currency ("open" when none). */
export function unitPrice(minorPerT: number | undefined, currency: string, unit: string, lang = "en"): string {
  if (!minorPerT) return "Open to offers";
  return `${formatMoney(perTonneToUnit(minorPerT, unit), currency, lang)} / ${unitOf(unit).label}`;
}

/** Whose turn it is in a thread: the side that did not make the last open bid. */
export function turnOf(thread: Bid[]): "owner" | "party" | null {
  const open = [...thread].reverse().find((b) => b.status === "open");
  if (!open) return null;
  return open.by === "owner" ? "party" : "owner";
}

/** Groups an owner's view of every bid into threads by counterparty, newest activity first. */
export function threadsByParty(bids: Bid[]): { party: string; bids: Bid[] }[] {
  const m = new Map<string, Bid[]>();
  for (const b of bids) {
    const p = b.party ?? "";
    m.set(p, [...(m.get(p) ?? []), b]);
  }
  return [...m.entries()]
    .map(([party, bs]) => ({ party, bids: bs }))
    .sort((a, b) => (b.bids[b.bids.length - 1]!.at > a.bids[a.bids.length - 1]!.at ? 1 : -1));
}

/** Labels of every quality parameter the server knows (server/internal/board/quality.go). */
export const QUALITY_LABELS: Record<string, [label: string, unit: string, limit: "max" | "min" | "about"]> = {
  moisture_pct: ["Moisture", "%", "max"],
  foreign_matter_pct: ["Foreign matter", "%", "max"],
  damaged_pct: ["Damaged or defective", "%", "max"],
  aflatoxin_ppb: ["Aflatoxin", "ppb", "max"],
  size_mm: ["Size", "mm", "min"],
  defects_pct: ["Defects", "%", "max"],
  protein_pct: ["Protein", "%", "min"],
  test_weight_kghl: ["Test weight", "kg/hl", "min"],
  broken_pct: ["Broken grains", "%", "max"],
  falling_number_s: ["Falling number", "s", "min"],
  split_pct: ["Split or broken", "%", "max"],
  oil_pct: ["Oil content", "%", "min"],
  ffa_pct: ["Free fatty acids", "%", "max"],
  kernel_count_per_kg: ["Kernels per kg", "", "max"],
  brix: ["Sugar", "°Bx", "min"],
  firmness_kgcm2: ["Firmness", "kg/cm²", "min"],
  dry_matter_pct: ["Dry matter", "%", "min"],
  screen_size: ["Screen size", "", "min"],
  defects_per_300g: ["Defects per 300 g", "", "max"],
  bean_count_per_100g: ["Bean count per 100 g", "", "max"],
  mouldy_pct: ["Mouldy beans", "%", "max"],
  polarization: ["Polarization", "°Z", "min"],
  staple_mm: ["Staple length", "mm", "min"],
  micronaire: ["Micronaire", "", "about"],
  fat_pct: ["Fat", "%", "min"],
  scc_k_ml: ["Somatic cells", "thousand/ml", "max"],
  bacteria_k_ml: ["Bacteria", "thousand/ml", "max"],
  live_weight_kg: ["Live weight", "kg", "about"],
  age_months: ["Age", "months", "about"],
  core_temp_c: ["Core temperature", "°C", "max"],
  egg_weight_g: ["Egg weight", "g", "min"],
};

/** One quality value in words, e.g. "Moisture at most 13.5 %". */
export function qualityText(code: string, hundredths: number): string {
  const q = QUALITY_LABELS[code];
  const v = (hundredths / 100).toLocaleString("en", { maximumFractionDigits: 2 });
  if (!q) return `${code.replace(/_/g, " ")} ${v}`;
  const word = q[2] === "max" ? "at most" : q[2] === "min" ? "at least" : "about";
  return `${q[0]} ${word} ${v}${q[1] ? ` ${q[1]}` : ""}`;
}

/** "certificate_of_origin" → "Certificate of origin". */
export function documentName(code: string): string {
  const t = code.replace(/_/g, " ");
  return t.charAt(0).toUpperCase() + t.slice(1);
}

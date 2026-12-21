// Buyer trust: trade documents on deal escrows, the public supplier profile and the operator's
// sanctions desk (server packages tradedocs, suppliers, sanctions).

import { call, type Fetch } from "./api";

export interface DocType {
  code: string;
  name: string;
  issuer: string;
  purpose: string;
}

export interface Requirement extends DocType {
  reason: string;
}

export interface Requirements {
  origin: string;
  destination: string;
  category: string;
  documents: Requirement[];
  note: string;
}

export const CATEGORY_LABELS: Record<string, string> = {
  fresh_produce: "Fresh fruit and vegetables",
  grains_oilseeds: "Grains, pulses, oilseeds, nuts, coffee, spices",
  seeds: "Seed for sowing",
  live_animals: "Live animals",
  animal_products: "Meat, dairy, eggs, honey",
  fish: "Fish and seafood",
  processed_food: "Processed food",
  farm_inputs: "Fertiliser and other farm inputs",
};

export function getRequirements(q: { origin: string; destination: string; product: string; category?: string; organic?: boolean }, f?: Fetch) {
  const p = new URLSearchParams({ origin: q.origin, destination: q.destination, product: q.product });
  if (q.category) p.set("category", q.category);
  if (q.organic) p.set("organic", "true");
  return call<Requirements>(`/api/v1/trade-docs/requirements?${p}`, {}, f);
}

export const getDocCatalog = (f?: Fetch) => call<{ documents: DocType[]; categories: string[] }>("/api/v1/trade-docs/catalog", {}, f);

export interface Corridor {
  origin: string;
  destination: string;
  product: string;
  category?: string;
  organic?: boolean;
}

export interface Deal {
  id: string;
  reference: { kind: string; dealId: string };
  buyer: string;
  seller: string;
  amountMinor: number;
  currency: string;
  status: string;
  terms: { incoterm?: string; qualitySpec?: string; requiredMilestones?: string[]; corridor?: Corridor };
  createdAt: string;
}

export interface TradeDocument {
  id: number;
  dealId: string;
  type: string;
  issuer: string;
  number: string;
  issuedOn: string;
  sha256: string;
  submittedBy: string;
  submittedMs: number;
  status: "submitted" | "accepted" | "rejected";
  decidedBy?: string;
  decidedMs?: number;
  note?: string;
}

export interface ChecklistItem extends DocType {
  reason?: string;
  required: boolean;
  status: "missing" | "submitted" | "accepted" | "rejected";
  inEscrow: boolean;
  document?: TradeDocument;
}

export interface Checklist {
  dealId: string;
  buyer: string;
  seller: string;
  escrowStatus: string;
  corridor?: Corridor;
  items: ChecklistItem[];
  waiting: string[];
  history: TradeDocument[];
}

export interface DocumentInput {
  type: string;
  issuer: string;
  number: string;
  issuedOn: string;
  sha256: string;
}

export const getMyDeals = (token: string, f?: Fetch) => call<Deal[]>("/api/v1/deals", { token }, f);
export const getChecklist = (token: string, id: string, f?: Fetch) => call<Checklist>(`/api/v1/deals/${encodeURIComponent(id)}/documents`, { token }, f);
export const submitDocument = (token: string, id: string, input: DocumentInput, f?: Fetch) =>
  call<TradeDocument>(`/api/v1/deals/${encodeURIComponent(id)}/documents`, { token, method: "POST", body: JSON.stringify(input) }, f);
export const decideDocument = (token: string, id: string, doc: number, accept: boolean, note: string, f?: Fetch) =>
  call<TradeDocument>(`/api/v1/deals/${encodeURIComponent(id)}/documents/${doc}/decide`, { token, method: "POST", body: JSON.stringify({ accept, note }) }, f);

/** SHA-256 of a file, as 64 lowercase hex characters, computed in the browser: the file is never uploaded. */
export async function sha256Hex(data: ArrayBuffer): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", data);
  return Array.from(new Uint8Array(d), (b) => b.toString(16).padStart(2, "0")).join("");
}

/** Problems with a document form, by field (empty = ready to send). Mirrors the server's checks. */
export function documentProblems(i: DocumentInput, today = new Date()): Partial<Record<keyof DocumentInput, string>> {
  const p: Partial<Record<keyof DocumentInput, string>> = {};
  if (!i.type) p.type = "Choose the document type.";
  if (!/^[\p{L}\p{M}\p{N} .,:;'&()/#+_-]{2,120}$/u.test(i.issuer.trim())) p.issuer = "Who issued it: 2-120 letters, digits or basic punctuation.";
  if (!/^[A-Za-z0-9][A-Za-z0-9 ./:_-]{0,63}$/.test(i.number.trim())) p.number = "The certificate number: letters, digits, spaces, '.', '/', ':', '_' or '-'.";
  const d = /^\d{4}-\d{2}-\d{2}$/.test(i.issuedOn) ? new Date(`${i.issuedOn}T00:00:00Z`) : null;
  if (!d || Number.isNaN(d.getTime()) || d.toISOString().slice(0, 10) !== i.issuedOn) p.issuedOn = "The issue date.";
  else if (d.getTime() > today.getTime() + 86_400_000) p.issuedOn = "The issue date cannot be in the future.";
  if (!/^[0-9a-f]{64}$/.test(i.sha256)) p.sha256 = "Choose the document file so its fingerprint can be taken.";
  return p;
}

export interface SupplierProfile {
  account: string;
  name: string;
  accountType: string;
  country: string;
  verified: boolean;
  verifiedMs?: number;
  memberSinceMs?: number;
  screening?: { clear: boolean; checkedMs: number; lists: string[] };
  farm?: { village?: string; crops?: string[]; farmHaE1?: number; rung: string; score: number; vouchedBy?: string; phoneVerified: boolean };
  deals: { total: number; completed: number; open: number; refunded: number; cancelled: number; disputed: number };
  rescue: { sales: number; released: number; disputed: number };
  documents: { submitted: number; accepted: number; rejected: number; firstTimePct: number };
  certificates: { type: string; issuer: string; issuedOn: string; acceptedMs: number }[];
  simulated: boolean;
}

export const getSupplier = (account: string, f?: Fetch) => call<SupplierProfile>(`/api/v1/suppliers/${encodeURIComponent(account)}`, {}, f);

/** A short trust summary line, e.g. "12 deals completed · 1 disputed · documents right first time 92%". */
export function trackRecord(p: SupplierProfile): string {
  const parts: string[] = [];
  const done = p.deals.completed + p.rescue.released;
  parts.push(done === 1 ? "1 deal completed" : `${done} deals completed`);
  const disputed = p.deals.disputed + p.rescue.disputed;
  if (done + disputed > 0) parts.push(`${disputed} disputed`);
  if (p.documents.firstTimePct >= 0) parts.push(`documents right first time ${p.documents.firstTimePct}%`);
  return parts.join(" · ");
}

export const LIST_NAMES: Record<string, string> = { un: "UN Security Council", eu: "European Union", ofac: "US Treasury (OFAC)" };

// Operator: sanctions desk.

export interface SanctionsHit {
  list: string;
  ref: string;
  kind: string;
  name: string;
  matched?: string;
  query: string;
  score: number;
  countries?: string[];
  programme?: string;
}

export interface Screening {
  id: number;
  account: string;
  tsMs: number;
  names: string[];
  country: string;
  lists: string;
  hits: SanctionsHit[];
  result: "clear" | "possible_match" | "not_screened";
  review: "none" | "pending" | "false_positive" | "confirmed";
  reviewedBy?: string;
  reviewedMs?: number;
  note?: string;
}

export interface ListStatus {
  list: string;
  source: string;
  fetchedMs: number;
  sha256: string;
  entries: number;
  lastError?: string;
  errorMs?: number;
}

export const getSanctions = (token: string, f?: Fetch) => call<{ live: boolean; lists: ListStatus[]; sources: Record<string, string> }>("/api/v1/admin/sanctions", { token }, f);
export const refreshSanctions = (token: string, f?: Fetch) => call<{ started: boolean }>("/api/v1/admin/sanctions/refresh", { token, method: "POST" }, f);
export const checkSanctions = (token: string, names: string[], country: string, f?: Fetch) =>
  call<{ hits: SanctionsHit[] }>("/api/v1/admin/sanctions/check", { token, method: "POST", body: JSON.stringify({ names, country }) }, f);
export const getScreenings = (token: string, review: string, f?: Fetch) =>
  call<Screening[]>(`/api/v1/admin/sanctions/screenings${review ? `?review=${encodeURIComponent(review)}` : ""}`, { token }, f);
export const reviewScreening = (token: string, id: number, outcome: "false_positive" | "confirmed", note: string, f?: Fetch) =>
  call<Screening>(`/api/v1/admin/sanctions/screenings/${id}/review`, { token, method: "POST", body: JSON.stringify({ outcome, note }) }, f);

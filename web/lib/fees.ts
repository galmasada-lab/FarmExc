// The unified fee engine's money as the server sends it (server/internal/escrow/fees.go): one
// split per escrowed deal or No Harvest Wasted sale, the payouts made so far and their totals.
// Amounts are integers in the currency's minor unit; nothing here does floating-point money.

import { formatCents } from "./money";

export type PaidBy = "seller" | "buyer" | "platform";

export interface FeeAmount {
  party: string;
  kind: string;
  paidBy?: PaidBy | "";
  minor: number;
}

export interface Split {
  grossMinor: number;
  buyerFeeMinor: number;
  sellerFeeMinor: number;
  platformMinor: number;
  waivedMinor?: number;
  waiver?: string;
  providerFeeMinor: number;
  providerFeePaidBy?: PaidBy;
  otherBuyerFeesMinor: number;
  otherSellerFeesMinor: number;
  buyerPaysMinor: number;
  sellerNetMinor: number;
  platformNetMinor: number;
  fees: FeeAmount[];
}

export interface Payout {
  kind: "release" | "refund";
  goodsMinor: number;
  toSellerMinor: number;
  toBuyerMinor: number;
  platformMinor: number;
  providerFeeMinor: number;
  otherFeesMinor: number;
  fromEscrowMinor: number;
  lines: FeeAmount[];
  atMs: number;
  note?: string;
}

export interface Totals {
  releasedGoodsMinor: number;
  refundedGoodsMinor: number;
  toSellerMinor: number;
  toBuyerMinor: number;
  platformMinor: number;
  providerFeeMinor: number;
  otherFeesMinor: number;
  heldMinor: number;
}

export const WAIVER_LABEL: Record<string, string> = {
  farmer_first_year: "waived: farmers' first year",
};

/** Digits after the decimal point per currency (ISO 4217); the server's list. */
const ZERO_DIGIT = new Set(["VND", "JPY", "KRW", "UGX"]);

/** formatMinor(123456, "USD") === "$1,234.56"; other currencies carry their code. */
export function formatMinor(minor: number, currency = "USD"): string {
  if (ZERO_DIGIT.has(currency)) {
    const neg = minor < 0;
    return `${neg ? "-" : ""}${currency} ${String(Math.abs(minor)).replace(/\B(?=(\d{3})+(?!\d))/g, ",")}`;
  }
  return formatCents(minor, { symbol: currency === "USD" ? "$" : `${currency} ` });
}

export interface BreakdownRow {
  key: string;
  label: string;
  minor: number;
  /** Total lines are shown in bold; detail lines are muted. */
  strong?: boolean;
  note?: string;
}

/**
 * The rows that explain a deal's money to both sides: gross, each side's platform fee, the
 * provider's fee, other fees, what the buyer pays and what the seller nets. Zero fee lines are
 * left out unless waived (so the waiver stays visible).
 */
export function splitRows(s: Split): BreakdownRow[] {
  const rows: BreakdownRow[] = [{ key: "gross", label: "Goods (gross)", minor: s.grossMinor }];
  if (s.buyerFeeMinor) rows.push({ key: "buyer-fee", label: "Platform fee, buyer's part", minor: s.buyerFeeMinor });
  if (s.sellerFeeMinor || s.waivedMinor) {
    rows.push({
      key: "seller-fee",
      label: "Platform fee, seller's part",
      minor: s.sellerFeeMinor,
      note: s.waivedMinor ? `${formatCents(s.waivedMinor)} ${WAIVER_LABEL[s.waiver ?? ""] ?? "waived"}` : undefined,
    });
  }
  if (s.providerFeeMinor) {
    const who = s.providerFeePaidBy === "platform" || !s.providerFeePaidBy ? "paid by FarmExc" : `paid by the ${s.providerFeePaidBy}`;
    rows.push({ key: "provider-fee", label: "Payment/escrow provider fee", minor: s.providerFeeMinor, note: who });
  }
  if (s.otherBuyerFeesMinor) rows.push({ key: "other-buyer", label: "Other fees, paid by the buyer", minor: s.otherBuyerFeesMinor });
  if (s.otherSellerFeesMinor) rows.push({ key: "other-seller", label: "Other fees, paid by the seller", minor: s.otherSellerFeesMinor });
  rows.push({ key: "buyer-pays", label: "Buyer pays into escrow", minor: s.buyerPaysMinor, strong: true });
  rows.push({ key: "seller-net", label: "Seller receives (net)", minor: s.sellerNetMinor, strong: true });
  return rows;
}

/** Rows for what has moved so far; empty while nothing has been paid out. */
export function totalsRows(t: Totals | undefined): BreakdownRow[] {
  if (!t || (t.releasedGoodsMinor === 0 && t.refundedGoodsMinor === 0)) return [];
  const rows: BreakdownRow[] = [];
  if (t.toSellerMinor) rows.push({ key: "paid-seller", label: "Paid to the seller", minor: t.toSellerMinor, strong: true });
  if (t.toBuyerMinor) rows.push({ key: "refunded-buyer", label: "Refunded to the buyer", minor: t.toBuyerMinor, strong: true });
  if (t.platformMinor) rows.push({ key: "platform", label: "Platform fee collected", minor: t.platformMinor });
  if (t.providerFeeMinor) rows.push({ key: "provider", label: "Provider fee", minor: t.providerFeeMinor });
  if (t.otherFeesMinor) rows.push({ key: "other", label: "Other fees", minor: t.otherFeesMinor });
  rows.push({ key: "held", label: "Still held", minor: t.heldMinor });
  return rows;
}

/**
 * The seller's net and the buyer's refund if a dispute is settled by paying the seller
 * sellerMinor of the goods (mirrors the server's PayoutFor for a fresh split; fees scaled to the
 * part and rounded half up). Used to preview a settlement before the operator confirms it.
 */
export function previewSettlement(s: Split, done: number, sellerMinor: number): { toSeller: number; toBuyer: number } | null {
  const left = s.grossMinor - done;
  if (!Number.isSafeInteger(sellerMinor) || sellerMinor <= 0 || sellerMinor >= left) return null;
  const gross = BigInt(s.grossMinor);
  // v × g / gross rounded half up, in BigInt so large deals stay exact (as the server's scale).
  const at = (v: number, g: number) => (g >= s.grossMinor ? v : g <= 0 ? 0 : Number((BigInt(v) * BigInt(g) + gross / 2n) / gross));
  let sellerFees = 0;
  let buyerFees = 0;
  let providerFromBuyer = 0;
  for (const f of s.fees) {
    const rel = at(f.minor, done + sellerMinor) - at(f.minor, done);
    const ref = at(f.minor, s.grossMinor) - at(f.minor, done + sellerMinor);
    if (f.paidBy === "seller") sellerFees += rel;
    if (f.paidBy === "buyer") {
      buyerFees += ref;
      if (f.kind === "provider") providerFromBuyer += ref;
    }
  }
  return { toSeller: sellerMinor - sellerFees, toBuyer: left - sellerMinor + buyerFees - providerFromBuyer };
}

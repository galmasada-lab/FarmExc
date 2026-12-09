import { describe, expect, it } from "vitest";
import { formatMinor, previewSettlement, splitRows, totalsRows, type Split } from "./fees";

// The server's split for 1,000,000 cents at 1% (half each side) with a 0.3% provider fee the
// buyer pays (server/internal/escrow/fees_test.go has the same numbers).
const split: Split = {
  grossMinor: 1_000_000,
  buyerFeeMinor: 5_000,
  sellerFeeMinor: 5_000,
  platformMinor: 10_000,
  providerFeeMinor: 3_000,
  providerFeePaidBy: "buyer",
  otherBuyerFeesMinor: 0,
  otherSellerFeesMinor: 0,
  buyerPaysMinor: 1_008_000,
  sellerNetMinor: 995_000,
  platformNetMinor: 10_000,
  fees: [
    { party: "farmexc", kind: "platform", paidBy: "buyer", minor: 5_000 },
    { party: "farmexc", kind: "platform", paidBy: "seller", minor: 5_000 },
    { party: "provider", kind: "provider", paidBy: "buyer", minor: 3_000 },
  ],
};

describe("splitRows", () => {
  it("shows gross, each side's fee, the provider fee and both totals", () => {
    const rows = splitRows(split);
    expect(rows.map((r) => [r.key, r.minor])).toEqual([
      ["gross", 1_000_000],
      ["buyer-fee", 5_000],
      ["seller-fee", 5_000],
      ["provider-fee", 3_000],
      ["buyer-pays", 1_008_000],
      ["seller-net", 995_000],
    ]);
    expect(rows.find((r) => r.key === "provider-fee")?.note).toBe("paid by the buyer");
  });

  it("keeps a waived seller fee visible", () => {
    const waived: Split = { ...split, buyerFeeMinor: 0, sellerFeeMinor: 0, platformMinor: 0, waivedMinor: 5_000, waiver: "farmer_first_year", providerFeeMinor: 0, fees: [] };
    const fee = splitRows(waived).find((r) => r.key === "seller-fee");
    expect(fee?.minor).toBe(0);
    expect(fee?.note).toBe("$50.00 waived: farmers' first year");
    expect(splitRows(waived).some((r) => r.key === "buyer-fee" || r.key === "provider-fee")).toBe(false);
  });
});

describe("totalsRows", () => {
  it("is empty until money moves, then shows who got what and what is held", () => {
    expect(totalsRows(undefined)).toEqual([]);
    const t = { releasedGoodsMinor: 600_000, refundedGoodsMinor: 400_000, toSellerMinor: 597_000, toBuyerMinor: 402_000, platformMinor: 6_000, providerFeeMinor: 3_000, otherFeesMinor: 0, heldMinor: 0 };
    expect(totalsRows(t).map((r) => r.key)).toEqual(["paid-seller", "refunded-buyer", "platform", "provider", "held"]);
  });
});

describe("previewSettlement", () => {
  it("matches the server's payouts for a 60/40 settlement", () => {
    // Release 600,000: seller fee 3,000 → 597,000. Refund 400,000 + buyer's platform part 2,000
    // (the provider keeps its 1,200 on the refunded part) → 402,000.
    expect(previewSettlement(split, 0, 600_000)).toEqual({ toSeller: 597_000, toBuyer: 402_000 });
  });
  it("refuses amounts outside the held goods", () => {
    expect(previewSettlement(split, 0, 0)).toBeNull();
    expect(previewSettlement(split, 0, 1_000_000)).toBeNull();
    expect(previewSettlement(split, 500_000, 500_000)).toBeNull();
  });
});

describe("formatMinor", () => {
  it("formats by currency", () => {
    expect(formatMinor(123_456)).toBe("$1,234.56");
    expect(formatMinor(123_456, "EUR")).toBe("EUR 1,234.56");
    expect(formatMinor(1_500_000, "JPY")).toBe("JPY 1,500,000");
  });
});

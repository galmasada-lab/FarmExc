import { describe, expect, it } from "vitest";
import { convertMinor, currencyOf, formatMoney, minorDigits, parseMoney, type FxRates } from "./fx";
import { defaultUnit, kgToUnits, perTonneToUnit, unitToPerTonne, unitsToKg } from "./units";

const fx: FxRates = {
  rates: {
    USD: { currency: "USD", day: "2026-12-19", perUsd: 1_000_000, source: "fixed", digits: 2 },
    KES: { currency: "KES", day: "2026-12-19", perUsd: 129_250_000, source: "erapi", digits: 2 },
    JPY: { currency: "JPY", day: "2026-12-18", perUsd: 150_000_000, source: "ecb", digits: 0 },
    KWD: { currency: "KWD", day: "2026-12-19", perUsd: 307_100, source: "erapi", digits: 3 },
  },
  countries: { KE: "KES", JP: "JPY", KW: "KWD" },
  attributions: [],
};

describe("fx", () => {
  it("converts with the server's integer rules", () => {
    expect(convertMinor(10_000, "USD", "KES", fx)).toBe(1_292_500);
    expect(convertMinor(1_292_500, "KES", "USD", fx)).toBe(10_000);
    expect(convertMinor(10_000, "USD", "JPY", fx)).toBe(15_000);
    expect(convertMinor(10_000, "USD", "KWD", fx)).toBe(30_710);
    expect(convertMinor(-10_000, "USD", "KES", fx)).toBe(-1_292_500);
    expect(convertMinor(5, "USD", "ZZZ", fx)).toBeNull();
    expect(convertMinor(5, "EUR", "EUR", null)).toBe(5);
  });
  it("knows minor digits and country currencies", () => {
    expect(minorDigits("jpy")).toBe(0);
    expect(minorDigits("KWD")).toBe(3);
    expect(currencyOf("ke", fx)).toBe("KES");
    expect(currencyOf("ZZ", fx)).toBe("USD");
    expect(currencyOf(undefined, fx)).toBe("USD");
  });
  it("formats and parses money", () => {
    expect(formatMoney(1_292_550, "KES", "en")).toMatch(/12,925\.50/);
    expect(formatMoney(15_000, "JPY", "en")).toMatch(/15,000$/);
    expect(parseMoney("12,925.5", "KES")).toBe(1_292_550);
    expect(parseMoney("15000", "JPY")).toBe(15_000);
    expect(parseMoney("1.234", "KES")).toBeNull();
    expect(parseMoney("abc", "KES")).toBeNull();
  });
});

describe("units", () => {
  it("converts per tonne to per unit and back", () => {
    expect(perTonneToUnit(25_000, "kg")).toBe(25); // $250/t = 25¢/kg
    expect(perTonneToUnit(25_000, "bag90")).toBe(2_250);
    expect(perTonneToUnit(25_000, "q")).toBe(2_500);
    expect(perTonneToUnit(25_000, "bu60")).toBe(680); // 27.2155 kg × 25¢
    expect(unitToPerTonne(2_250, "bag90")).toBe(25_000);
    expect(unitToPerTonne(25, "kg")).toBe(25_000);
  });
  it("converts quantities", () => {
    expect(kgToUnits(900, "bag90")).toBe(10);
    expect(unitsToKg(10, "bag90")).toBe(900);
    expect(unitsToKg(2, "t")).toBe(2000);
  });
  it("picks the local unit", () => {
    expect(defaultUnit("IN", "cereals", "wheat")).toBe("q");
    expect(defaultUnit("KE", "cereals", "maize-corn")).toBe("bag90");
    expect(defaultUnit("US", "cereals", "maize-corn")).toBe("bu56");
    expect(defaultUnit("FR", "cereals", "wheat")).toBe("t");
    expect(defaultUnit("IL", "vegetables", "tomatoes")).toBe("kg");
    expect(defaultUnit("US", "fruit", "apples")).toBe("lb");
  });
});

import { paymentSentence, qualityText, QUALITY_LABELS, rejectionSentence, threadsByParty, turnOf, unitPrice, type Bid, type Terms } from "./board";
import { readFileSync } from "node:fs";

describe("board", () => {
  const t: Terms = { incoterm: "FCA", place: "x", packaging: "bulk", deliverFrom: "2027-01-01", deliverTo: "2027-01-02", paymentMethod: "advance_balance", advancePct: 20, payDays: 0, inspectionHours: 48, tolerancePct: 5, remedy: "return" };
  it("explains payment and rejection in words", () => {
    expect(paymentSentence(t)).toContain("20% is released to the seller at signing");
    expect(paymentSentence(t)).toContain("the same day");
    expect(paymentSentence({ ...t, paymentMethod: "escrow_on_delivery", payDays: 1 })).toContain("1 day later");
    expect(rejectionSentence(t)).toBe("The buyer has 48 hours after arrival to check the goods. If they are outside the agreed quality, the buyer may refuse the goods and the seller takes them back. Quantity may differ by up to 5%.");
  });
  it("prices per unit and words quality", () => {
    expect(unitPrice(4_200_000, "KES", "bag90")).toMatch(/3,780\.00 \/ 90 kg bag/);
    expect(unitPrice(undefined, "KES", "kg")).toBe("Open to offers");
    expect(qualityText("moisture_pct", 1350)).toBe("Moisture at most 13.5 %");
    expect(qualityText("unknown_x", 100)).toBe("unknown x 1");
  });
  it("knows whose turn it is and groups threads", () => {
    const b = (id: string, by: "owner" | "party", status: Bid["status"], party = "p1", at = "2026-12-01T00:00:0" + id): Bid => ({ id, listingId: "l", party, by, qtyKg: 1, priceMinorPerT: 1, terms: t, status, at: at + "Z" });
    expect(turnOf([b("1", "party", "countered"), b("2", "owner", "open")])).toBe("party");
    expect(turnOf([b("1", "party", "open")])).toBe("owner");
    expect(turnOf([b("1", "party", "accepted")])).toBeNull();
    const g = threadsByParty([b("1", "party", "open", "a"), b("2", "party", "open", "b"), b("3", "owner", "open", "a")]);
    expect(g.map((x) => x.party)).toEqual(["a", "b"]);
  });
  it("labels every quality parameter the server has", () => {
    const go = readFileSync("../server/internal/board/quality.go", "utf8");
    const codes = [...go.matchAll(/Code: "([a-z0-9_]+)"/g)].map((m) => m[1]!);
    expect(codes.length).toBeGreaterThan(20);
    for (const c of codes) expect(QUALITY_LABELS[c], c).toBeDefined();
  });
});

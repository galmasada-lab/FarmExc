import { describe, expect, it } from "vitest";
import { areaText, parseHa, priceText, totalText, type LandListing } from "./land";
import { parsePct, pct, previewRepay } from "./inputs";

const base: LandListing = {
  id: "ld_1",
  kind: "lease",
  title: "t",
  country: "KE",
  areaHaE1: 125,
  currency: "KES",
  priceMinor: 1_500_000,
  priceBasis: "per_ha_year",
  leaseYears: 5,
  water: "rainfed",
  titleStatus: "customary",
  status: "open",
  inquiries: 0,
  createdAt: "",
  expiresAt: "",
  disclaimer: "",
};

const sp = (s: string | null) => s?.replace(/\u00a0/g, " ") ?? null;

describe("land", () => {
  it("shows and parses areas in tenths of a hectare", () => {
    expect(areaText(125)).toBe("12.5 ha");
    expect(areaText(4000)).toBe("400 ha");
    expect(parseHa("12.5")).toBe(125);
    expect(parseHa("1,200")).toBe(12000);
    for (const bad of ["", "0", "1.25", "abc", "-3"]) expect(parseHa(bad)).toBeNull();
  });
  it("words the price by kind", () => {
    expect(sp(priceText(base))).toBe("KES 15,000.00 per hectare a year, 5 years");
    expect(sp(totalText(base))).toBe("KES 187,500.00 a year for 12.5 ha");
    expect(sp(priceText({ ...base, kind: "sale", priceBasis: "total", leaseYears: undefined }))).toBe("KES 15,000.00 for the whole plot");
    expect(totalText({ ...base, kind: "sale", priceBasis: "total" })).toBeNull();
    expect(sp(priceText({ ...base, priceMinor: 0 }))).toBe("Price on request");
    const p: LandListing = { ...base, kind: "partnership", currency: "USD", priceMinor: undefined, partnership: { seekingMinor: 8_000_000, structure: "equity_share", sharePct: 25, years: 1, plan: "x" } };
    expect(sp(priceText(p))).toBe("Seeks $80,000.00 for 1 year, 25% of the business");
    expect(sp(priceText({ ...p, partnership: { ...p.partnership!, structure: "lease_back", sharePct: undefined } }))).toBe("Seeks $80,000.00 for 1 year");
  });
});

describe("input credit", () => {
  it("parses and shows percentages in basis points", () => {
    expect(parsePct("12")).toBe(1200);
    expect(parsePct("12.5%")).toBe(1250);
    expect(parsePct("0.05")).toBe(5);
    expect(parsePct("1.234")).toBeNull();
    expect(pct(1250)).toBe("12.5%");
  });
  it("previews the repayment the same way as the server (inputs.Price)", () => {
    expect(previewRepay(100_000_000, 180, 1200, 0)).toEqual({ interest: 5_917_808, repay: 105_917_808 });
    expect(previewRepay(40_000_000, 180, 1200, 400_000)).toEqual({ interest: 2_367_123, repay: 42_767_123 });
  });
});

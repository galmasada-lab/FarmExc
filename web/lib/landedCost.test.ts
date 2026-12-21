import { describe, expect, it } from "vitest";
import type { FxRates } from "./fx";
import { buyerPays, landedCost, LandedCostError, tariffLinks } from "./landedCost";

const fx: FxRates = {
  rates: {
    EUR: { currency: "EUR", day: "2026-12-19", perUsd: 920_000, source: "ecb", digits: 2 },
    MYR: { currency: "MYR", day: "2026-12-19", perUsd: 4_500_000, source: "ecb", digits: 2 },
    JPY: { currency: "JPY", day: "2026-12-19", perUsd: 150_000_000, source: "ecb", digits: 0 },
  },
  countries: { MY: "MYR", DE: "EUR", JP: "JPY" },
  attributions: [],
};

describe("buyerPays", () => {
  it("follows Incoterms 2020", () => {
    expect(buyerPays("EXW")).toEqual({ exportCharges: true, freight: true, insurance: true, importDutyAndTax: true, destinationCharges: true });
    expect(buyerPays("FOB").freight).toBe(true);
    expect(buyerPays("CFR")).toMatchObject({ freight: false, insurance: true });
    expect(buyerPays("CIF")).toMatchObject({ freight: false, insurance: false, importDutyAndTax: true });
    expect(buyerPays("DDP")).toMatchObject({ importDutyAndTax: false, destinationCharges: false });
  });
});

describe("landedCost", () => {
  it("adds FOB freight, insurance, duty and VAT on a CIF customs value, in the buyer's currency", () => {
    // 25 t of potatoes at US$300.00/t FOB Chittagong, to Port Klang; buyer in ringgit.
    const r = landedCost(
      {
        incoterm: "FOB",
        destination: "MY",
        quantityKg: 25_000,
        priceMinorPerTonne: 30_000,
        priceCurrency: "USD",
        costCurrency: "USD",
        freightMinor: 150_000, // $1,500 container
        insuranceBps: 30,
        dutyBps: 0,
        vatBps: 500,
        destinationChargesMinor: 40_000,
        inlandMinor: 25_000,
        buyerFeeBps: 50,
        buyerCurrency: "MYR",
      },
      fx,
    );
    expect(r.currency).toBe("MYR");
    expect(r.goodsMinor).toBe(3_375_000); // $7,500 × 4.5
    const by = Object.fromEntries(r.lines.map((l) => [l.key, l.minor]));
    expect(by.freight).toBe(675_000);
    expect(by.insurance).toBe(13_365); // 0.3% × 110% × 4,050,000
    expect(by.duty).toBeUndefined();
    expect(by.vat).toBe(203_168); // 5% × (4,050,000 + 13,365)
    expect(by.destination).toBe(180_000);
    expect(by.inland).toBe(112_500);
    expect(by.fee).toBe(16_875);
    expect(r.totalMinor).toBe(3_375_000 + 675_000 + 13_365 + 203_168 + 180_000 + 112_500 + 16_875);
    expect(r.perTonneMinor).toBe(Math.round(r.totalMinor / 25));
    expect(r.customsValueMinor).toBe(3_375_000 + 675_000 + 13_365);
    expect(r.notes.some((n) => n.includes("duty"))).toBe(true);
  });

  it("leaves freight and insurance in a CIF price and values US imports FOB", () => {
    const r = landedCost(
      { incoterm: "CIF", destination: "US", quantityKg: 1000, priceMinorPerTonne: 100_000, priceCurrency: "USD", costCurrency: "USD", freightMinor: 9_999, dutyBps: 1000, buyerCurrency: "USD" },
      fx,
    );
    expect(r.lines.map((l) => l.key)).toEqual(["goods", "duty"]);
    expect(r.lines[1]!.minor).toBe(10_000);
    expect(r.included).toEqual(["export clearance", "international freight", "insurance"]);
    expect(r.notes.join(" ")).toContain("slightly high");
  });

  it("DDP adds nothing but inland delivery and the fee", () => {
    const r = landedCost(
      { incoterm: "DDP", destination: "DE", quantityKg: 2000, priceMinorPerTonne: 50_000, priceCurrency: "EUR", costCurrency: "EUR", dutyBps: 900, vatBps: 700, inlandMinor: 10_000, buyerCurrency: "EUR" },
      fx,
    );
    expect(r.lines.map((l) => l.key)).toEqual(["goods", "inland"]);
    expect(r.totalMinor).toBe(110_000);
    expect(r.included).toContain("import duty and tax");
  });

  it("converts into zero-decimal currencies and refuses a currency without a rate", () => {
    const r = landedCost({ incoterm: "EXW", destination: "JP", quantityKg: 1000, priceMinorPerTonne: 10_000, priceCurrency: "USD", costCurrency: "USD", insuranceBps: 0, buyerCurrency: "JPY" }, fx);
    expect(r.goodsMinor).toBe(15_000);
    expect(() =>
      landedCost({ incoterm: "FOB", destination: "KE", quantityKg: 1000, priceMinorPerTonne: 10_000, priceCurrency: "USD", costCurrency: "USD", buyerCurrency: "KES" }, fx),
    ).toThrow(LandedCostError);
    expect(() => landedCost({ incoterm: "FOB", destination: "KE", quantityKg: 0, priceMinorPerTonne: 1, priceCurrency: "USD", costCurrency: "USD", buyerCurrency: "USD" }, fx)).toThrow(
      /quantity/,
    );
    expect(() =>
      landedCost({ incoterm: "FOB", destination: "KE", quantityKg: 10, priceMinorPerTonne: 1.5, priceCurrency: "USD", costCurrency: "USD", buyerCurrency: "USD" }, fx),
    ).toThrow(/price/);
  });

  it("stays exact on large amounts", () => {
    const r = landedCost(
      { incoterm: "FOB", destination: "DE", quantityKg: 60_000_000, priceMinorPerTonne: 25_000_000, priceCurrency: "USD", costCurrency: "USD", dutyBps: 1234, buyerCurrency: "USD" },
      fx,
    );
    expect(Number.isSafeInteger(r.totalMinor)).toBe(true);
    expect(r.goodsMinor).toBe(1_500_000_000_000);
  });
});

describe("tariffLinks", () => {
  it("points EU, US and UK buyers to their own tariff, everyone to Market Access Map", () => {
    expect(tariffLinks("de")[0]!.href).toContain("access-to-markets");
    expect(tariffLinks("US")[0]!.href).toContain("usitc");
    expect(tariffLinks("GB")[0]!.href).toContain("trade-tariff");
    expect(tariffLinks("KE").map((l) => l.href)).toEqual(["https://www.macmap.org/", "https://ttd.wto.org/"]);
  });
});

describe("input parsing", () => {
  it("reads percentages and tonnes without floating point", async () => {
    const { pctToBps, tonnesToKg } = await import("./landedCost");
    expect(pctToBps("0.3")).toBe(30);
    expect(pctToBps("12.5")).toBe(1250);
    expect(pctToBps("")).toBe(0);
    expect(pctToBps("1.234")).toBeNull();
    expect(pctToBps("-1")).toBeNull();
    expect(tonnesToKg("25")).toBe(25_000);
    expect(tonnesToKg("2.5")).toBe(2_500);
    expect(tonnesToKg("1,000.125")).toBe(1_000_125);
    expect(tonnesToKg("x")).toBeNull();
  });
});

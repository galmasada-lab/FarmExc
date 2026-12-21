import { describe, expect, it } from "vitest";
import { compareRows } from "./priceCompare";
import type { FxRates } from "./fx";
import type { OfficialSeries } from "./official";

const fx: FxRates = {
  rates: {
    USD: { currency: "USD", day: "2026-12-03", perUsd: 1_000_000, source: "fixed", digits: 2 },
    INR: { currency: "INR", day: "2026-12-03", perUsd: 84_000_000, source: "ecb", digits: 2 },
    HKD: { currency: "HKD", day: "2026-12-03", perUsd: 7_800_000, source: "erapi", digits: 2 },
    JPY: { currency: "JPY", day: "2026-12-03", perUsd: 150_000_000, source: "ecb", digits: 0 },
  },
  countries: {},
  attributions: [],
};
const s = (o: Partial<OfficialSeries>): OfficialSeries =>
  ({ source: "x", country: "IN", commodity: "tomatoes", item: "t", unit: "kg", freq: "D", latest: { period: "2026-12-18", value: 100 }, since: "", points: 1, attribution: "", ...o }) as OfficialSeries;

describe("compareRows", () => {
  it("brings each price to one kilo and one currency, by level", () => {
    const r = compareRows(
      [
        s({ country: "IN", currency: "INR", unit: "quintal", kgPerUnit: 100, level: "wholesale", latest: { period: "2026-12-18", value: 210000 } }), // ₹2,100/q = ₹21/kg
        s({ country: "HK", currency: "HKD", unit: "catty", kgPerUnit: 0.60478982, level: "wholesale", latest: { period: "2026-12-18", value: 1200 } }), // HK$12/catty
        s({ country: "JP", currency: "JPY", unit: "kg", kgPerUnit: 1, level: "retail", latest: { period: "2026-12-18", value: 45000 } }), // ¥450/kg
        s({ country: "US", currency: "USD", unit: "head", level: "wholesale" }), // not a weight: left out
        s({ country: "XX", unit: "kg", kgPerUnit: 1 }), // no currency: left out
      ],
      "USD",
      fx,
    );
    expect(r.wholesale.map((x) => x.series.country)).toEqual(["IN", "HK"]);
    expect(r.wholesale[0]!.localMinorPerKg).toBe(2100);
    expect(r.wholesale[0]!.minorPerKg).toBe(25); // ₹21 / 84 = $0.25
    expect(r.wholesale[1]!.localMinorPerKg).toBe(1984); // HK$19.84/kg
    expect(r.wholesale[1]!.minorPerKg).toBe(254);
    expect(r.retail[0]!.localMinorPerKg).toBe(450); // yen have no minor unit
    expect(r.retail[0]!.minorPerKg).toBe(300);
    expect(r.producer).toEqual([]);
    expect(r.other).toEqual([]);
  });
  it("keeps a row without a rate, with no converted price", () => {
    const r = compareRows([s({ currency: "ZZZ", kgPerUnit: 1, level: "retail" })], "USD", fx);
    expect(r.retail[0]!.minorPerKg).toBeNull();
  });
});

describe("compareRows without VAT", () => {
  it("takes the tax out only where the published price holds it", () => {
    const fx2: FxRates = { ...fx, rates: { ...fx.rates, CLP: { currency: "CLP", day: "2026-12-03", perUsd: 950_000_000, source: "ecb", digits: 0 } } };
    const rows = [
      s({ source: "cl-odepa", country: "CL", currency: "CLP", unit: "kg", kgPerUnit: 1, level: "wholesale", latest: { period: "2026-12-18", value: 119000 } }), // CLP 1,190 with IVA
      s({ source: "tw-moa", country: "TW", currency: "USD", unit: "kg", kgPerUnit: 1, level: "wholesale", latest: { period: "2026-12-18", value: 100 } }),
    ];
    const gross = compareRows(rows, "CLP", fx2, { kind: "produce", net: false });
    const net = compareRows(rows, "CLP", fx2, { kind: "produce", net: true });
    const cl = (r: typeof net) => r.wholesale.find((x) => x.series.country === "CL")!;
    const tw = (r: typeof net) => r.wholesale.find((x) => x.series.country === "TW")!;
    expect(cl(gross).minorPerKg).toBe(1190);
    expect(cl(net).minorPerKg).toBe(1000);
    expect(cl(net).localMinorPerKg).toBe(1190); // the published price stays as published
    expect(cl(net).vat).toMatchObject({ included: true, rate: 19 });
    expect(tw(net).minorPerKg).toBe(tw(gross).minorPerKg);
  });
});

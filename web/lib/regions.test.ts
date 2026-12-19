import { describe, expect, it } from "vitest";
import { COUNTRIES } from "./countries";
import type { OfficialSeries } from "./official";
import { PRODUCTS } from "./products";
import { biggestMoves, byCommodity, countryName, countryParam, FARM_POINTS, PRODUCT_COMMODITY, productsFor, yearChangePermille } from "./regions";
import { fill, LANGS, pickLang, WORDS } from "./regionsI18n";
import { validCoord } from "./agdata";

const s = (o: Partial<OfficialSeries>): OfficialSeries => ({
  source: "wfp",
  country: "KE",
  commodity: "maize",
  item: "Maize",
  unit: "KG",
  currency: "KES",
  freq: "M",
  latest: { period: "2026-11-15", value: 5000 },
  since: "2006-01-15",
  points: 100,
  attribution: "WFP",
  ...o,
});

describe("regions", () => {
  it("has a valid farm point for real countries only", () => {
    const codes = new Set(COUNTRIES.map(([c]) => c));
    for (const [c, p] of Object.entries(FARM_POINTS)) {
      expect(codes.has(c), c).toBe(true);
      expect(validCoord(p.lat, p.lon), c).toBe(true);
    }
  });

  it("maps exchange products to official commodities", () => {
    for (const code of Object.keys(PRODUCT_COMMODITY)) expect(PRODUCTS.some((p) => p.code === code), code).toBe(true);
    expect(productsFor(["maize", "beans"])).toEqual(["CRN"]);
    expect(productsFor(["beef", "wheat_flour"])).toEqual(["WHT", "LCT", "FCT"]);
    expect(productsFor([])).toEqual([]);
  });

  it("reads the country from the address", () => {
    expect(countryParam("ke")).toBe("KE");
    expect(countryParam("KENYA")).toBe("");
    expect(countryParam(null)).toBe("");
    expect(countryName("KE")).toBe("Kenya");
    expect(countryName("WLD")).toBe("World");
    expect(countryName("WLD", "he")).toBe("עולם");
  });

  it("groups series by commodity, biggest group first", () => {
    const g = byCommodity([s({}), s({ commodity: "beans", item: "Beans" }), s({ market: "Kisumu" })]);
    expect(g.map((x) => [x.commodity, x.series.length])).toEqual([
      ["maize", 2],
      ["beans", 1],
    ]);
  });

  it("computes the change over a year from monthly points", () => {
    const pts = [
      { period: "2025-11-01", value: 12000 },
      { period: "2026-10-01", value: 13370 },
      { period: "2026-11-01", value: 13200 },
    ];
    expect(yearChangePermille(pts)).toBe(100);
    expect(yearChangePermille(pts.slice(1))).toBeNull();
    expect(yearChangePermille([])).toBeNull();
  });

  it("ranks monthly moves and ignores stale comparisons", () => {
    const up = s({ market: "A", previous: { period: "2026-10-15", value: 4000 } }); // +25%
    const up2 = s({ market: "B", previous: { period: "2026-10-15", value: 4800 } });
    const down = s({ market: "C", previous: { period: "2026-10-15", value: 6000 } });
    const stale = s({ market: "D", previous: { period: "2025-01-15", value: 1000 } });
    const none = s({ market: "E" });
    const m = biggestMoves([up2, stale, down, none, up]);
    expect(m.rises.map((x) => x.market)).toEqual(["A", "B"]);
    expect(m.falls.map((x) => x.market)).toEqual(["C"]);
  });
});

describe("regions words", () => {
  it("has every word in every language", () => {
    const keys = Object.keys(WORDS.en);
    for (const l of LANGS) {
      const w = WORDS[l.lang] as Record<string, string>;
      expect(Object.keys(w).sort(), l.lang).toEqual([...keys].sort());
      for (const k of keys) {
        expect(w[k]!.trim(), `${l.lang}.${k}`).not.toBe("");
        // Same placeholders as English.
        const ph = (x: string) => (x.match(/\{\w+\}/g) ?? []).sort();
        expect(ph(w[k]!), `${l.lang}.${k}`).toEqual(ph((WORDS.en as Record<string, string>)[k]!));
      }
    }
  });

  it("fills placeholders", () => {
    expect(fill("{kg} kg · {days} days left", { kg: "1,200", days: 3 })).toBe("1,200 kg · 3 days left");
    expect(fill("{x}", {})).toBe("{x}");
  });

  it("picks the starting language", () => {
    expect(pickLang("sw", "fr", ["he-IL"])).toBe("sw");
    expect(pickLang(null, "fr", ["he-IL"])).toBe("fr");
    expect(pickLang(null, null, ["de-DE", "he-IL"])).toBe("he");
    expect(pickLang("xx", null, ["de"])).toBe("en");
  });
});

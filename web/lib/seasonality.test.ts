import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { PRODUCTS } from "./products";
import {
  MONTHS,
  chartRange,
  PRODUCT_SERIES,
  describeMonth,
  formatVsAverage,
  median,
  percentile,
  productOf,
  seasonalPattern,
  seasonalityFor,
} from "./seasonality";
import { SERIES, type PriceSeries } from "./seasonalityData";

const webRoot = fileURLToPath(new URL("..", import.meta.url));

// Small deterministic generator so randomised tests are repeatable.
function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 2 ** 32;
  };
}

function series(hundredths: number[], firstYear = 2000): PriceSeries {
  return { id: "TEST", title: "Test", units: "x", firstYear, lastYear: firstYear + hundredths.length / 12 - 1, hundredths };
}

describe("seasonality data", () => {
  it("generated file matches data/prices (run node scripts/gen-seasonality.mjs)", () => {
    execFileSync("node", ["scripts/gen-seasonality.mjs", "--check"], { cwd: webRoot });
  });
  it("every source file is a complete monthly series of 2015–2024 with a FRED header", () => {
    const files = readdirSync(`${webRoot}/data/prices`).filter((f) => f.endsWith(".txt"));
    expect(files.length).toBe(Object.keys(SERIES).length);
    for (const f of files) {
      const text = readFileSync(`${webRoot}/data/prices/${f}`, "utf8");
      expect(text).toMatch(/via FRED /);
      const s = SERIES[f.replace(".txt", "")]!;
      expect(s.firstYear).toBe(2015);
      expect(s.lastYear).toBe(2024);
      expect(s.hundredths).toHaveLength(120);
      expect(s.hundredths.every((v) => Number.isSafeInteger(v) && v > 0)).toBe(true);
    }
  });
  it("spot checks against the published figures", () => {
    // FRED table values, truncated to 2 decimals.
    expect(SERIES.PWHEAMTUSDM!.hundredths[0]).toBe(21302); // wheat Jan 2015: 213.0214…
    expect(SERIES.PWHEAMTUSDM!.hundredths[88]).toBe(44415); // wheat May 2022: 444.1565…
    expect(SERIES.PCOCOUSDM!.hundredths[119]).toBe(1041218); // cocoa Dec 2024: 10412.18
  });
  it("maps only existing products to existing series", () => {
    const codes = new Set(PRODUCTS.map((p) => p.code));
    for (const [code, m] of Object.entries(PRODUCT_SERIES)) {
      expect(codes.has(code)).toBe(true);
      expect(SERIES[m.series]).toBeDefined();
    }
    // Every series is used.
    expect(new Set(Object.values(PRODUCT_SERIES).map((m) => m.series)).size).toBe(Object.keys(SERIES).length);
  });
});

describe("seasonal pattern", () => {
  it("flat prices give exactly the yearly average every month", () => {
    const p = seasonalPattern(series(Array(36).fill(12345)));
    expect(p.median).toEqual(Array(12).fill(10000));
    expect(p.low).toEqual(Array(12).fill(10000));
    expect(p.high).toEqual(Array(12).fill(10000));
    expect(p.aboveAverage).toEqual(Array(12).fill(0));
    expect(p.years).toBe(3);
  });
  it("finds a known seasonal shape regardless of the price level and trend", () => {
    const shape = [9000, 9500, 10000, 10500, 11000, 11500, 11500, 11000, 10500, 10000, 9000, 6500]; // sums to 120000
    expect(shape.reduce((a, b) => a + b, 0)).toBe(120000);
    const vals: number[] = [];
    for (let y = 0; y < 10; y++) {
      const level = 1000 + y * 731; // strong upward trend
      for (const s of shape) vals.push(level * s);
    }
    const p = seasonalPattern(series(vals));
    expect(p.median).toEqual(shape);
    expect(p.aboveAverage[5]).toBe(10);
    expect(p.aboveAverage[11]).toBe(0);
  });
  it("one broken year does not move the median", () => {
    const vals: number[] = [];
    for (let y = 0; y < 10; y++) for (let m = 0; m < 12; m++) vals.push(10000);
    vals[11] = 1000; // a data break in one December
    const p = seasonalPattern(series(vals));
    expect(p.median[11]).toBe(10000);
    expect(p.low[11]).toBe(10000);
  });
  it("randomised: integers, quartile band contains the median, months average near 10,000", () => {
    const r = rng(42);
    for (let t = 0; t < 300; t++) {
      const years = 2 + Math.floor(r() * 12);
      const vals = Array.from({ length: years * 12 }, () => 1 + Math.floor(r() * 5_000_000));
      const p = seasonalPattern(series(vals));
      for (let m = 0; m < 12; m++) {
        for (const v of [p.median[m]!, p.low[m]!, p.high[m]!]) expect(Number.isInteger(v) && v > 0).toBe(true);
        expect(p.low[m]!).toBeLessThanOrEqual(p.median[m]!);
        expect(p.median[m]!).toBeLessThanOrEqual(p.high[m]!);
        expect(p.aboveAverage[m]!).toBeLessThanOrEqual(years);
      }
    }
    // With one year, the months average to the yearly average up to rounding.
    for (let t = 0; t < 200; t++) {
      const vals = Array.from({ length: 12 }, () => 1 + Math.floor(r() * 5_000_000));
      const p = seasonalPattern(series(vals));
      const total = p.median.reduce((a, b) => a + b, 0);
      expect(Math.abs(total - 120000)).toBeLessThanOrEqual(6);
    }
  });
  it("rejects incomplete or non-positive data", () => {
    expect(() => seasonalPattern(series(Array(13).fill(1)))).toThrow();
    expect(() => seasonalPattern(series([0, ...Array(11).fill(1)]))).toThrow();
  });
  it("median and percentile", () => {
    expect(median([3, 1, 2])).toBe(2);
    expect(median([4, 1, 2, 3])).toBe(2);
    expect(percentile([1, 2, 3, 4, 5, 6, 7, 8, 9, 10], 25)).toBe(3);
    expect(percentile([1, 2, 3, 4, 5, 6, 7, 8, 9, 10], 75)).toBe(8);
  });
});

describe("real data", () => {
  it("every mapped product has a sane pattern (within ±30% of the yearly average)", () => {
    for (const code of Object.keys(PRODUCT_SERIES)) {
      const s = seasonalityFor(code)!;
      expect(s.years).toBe(10);
      for (const v of s.median) expect(Math.abs(v - 10000)).toBeLessThan(3000);
    }
  });
  it("products without a public series return null", () => {
    for (const code of ["DTE", "MLK", "H2O", "RFR", "LCT"]) expect(seasonalityFor(code)).toBeNull();
  });
  it("lean hogs show the well-known summer high (proxy series)", () => {
    const s = seasonalityFor("LHG")!;
    expect(s.proxy).toMatch(/swine/);
    const jun = s.median[5]!;
    const dec = s.median[11]!;
    expect(jun).toBeGreaterThan(10000);
    expect(dec).toBeLessThan(10000);
  });
});

describe("text", () => {
  it("formats basis points as signed percent", () => {
    expect(formatVsAverage(10000)).toBe("±0.0%");
    expect(formatVsAverage(10004)).toBe("±0.0%");
    expect(formatVsAverage(10230)).toBe("+2.3%");
    expect(formatVsAverage(9870)).toBe("−1.3%");
    expect(formatVsAverage(10005)).toBe("+0.1%");
    expect(formatVsAverage(13456)).toBe("+34.6%");
  });
  it("describes a month in plain English", () => {
    const s = seasonalityFor("WHT")!;
    const d = describeMonth(s, 0);
    expect(d).toMatch(/^In January, this reference price was typically /);
    expect(d).toMatch(/median of 10 years, 2015–2024/);
  });
  it("product code from symbol", () => {
    expect(productOf("FX-WHT-Z26")).toBe("WHT");
    expect(productOf("FX-H2O-SPOT")).toBe("H2O");
    expect(productOf("nonsense")).toBeNull();
  });
  it("month labels", () => expect(MONTHS).toHaveLength(12));
});

describe("chart range", () => {
  it("rounds the largest deviation up to a readable step", () => {
    const flat = Array(12).fill(10000);
    expect(chartRange({ low: flat, high: flat, median: flat })).toBe(250);
    expect(chartRange({ low: [...flat.slice(1), 9600], high: flat, median: flat })).toBe(500);
    expect(chartRange({ low: flat, high: [12100, ...flat.slice(1)], median: flat })).toBe(3000);
    expect(chartRange({ low: flat, high: [17100, ...flat.slice(1)], median: flat })).toBe(8000);
  });
  it("covers every real pattern", () => {
    for (const code of Object.keys(PRODUCT_SERIES)) {
      const s = seasonalityFor(code)!;
      const r = chartRange(s);
      for (const v of [...s.low, ...s.high]) expect(Math.abs(v - 10000)).toBeLessThanOrEqual(r);
    }
  });
});

import { describe, expect, it } from "vitest";
import type { Instrument } from "./api";
import {
  contractsOf,
  filterProducts,
  frontContract,
  headlines,
  heatLevel,
  live,
  monthLabel,
  quoteOf,
  todayUTC,
} from "./market";
import { PRODUCTS } from "./products";

function inst(symbol: string, extra: Partial<Instrument> = {}): Instrument {
  const product = symbol.split("-")[1]!;
  return {
    symbol,
    product,
    name: product,
    group: "",
    size: 50,
    unit: "t",
    tickCents: 25,
    limitCents: 2500,
    match: "fifo",
    settlement: "",
    status: "open",
    ...extra,
  };
}

const WHT = [
  inst("FX-WHT-SPOT", { settlementCents: 23000 }),
  inst("FX-WHT-H27", {
    month: "2027-03",
    lastTradingDay: "2027-03-12",
    settlementCents: 23100,
    lastCents: 23325,
  }),
  inst("FX-WHT-Z26", {
    month: "2026-12",
    lastTradingDay: "2026-12-14",
    settlementCents: 23000,
  }),
  inst("FX-WHT-K27", { month: "2027-05", lastTradingDay: "2027-05-14" }),
];

describe("quoteOf", () => {
  it("uses the last trade and its change from settlement", () => {
    expect(quoteOf(WHT[1]!)).toEqual({
      symbol: "FX-WHT-H27",
      priceCents: 23325,
      changeBps: 97,
      traded: true,
      halted: false,
    });
  });
  it("falls back to settlement without a trade, with no change", () => {
    expect(quoteOf(WHT[0]!)).toMatchObject({
      priceCents: 23000,
      changeBps: null,
      traded: false,
    });
  });
  it("has no price without trade or settlement", () => {
    expect(quoteOf(WHT[3]!)).toMatchObject({
      priceCents: null,
      changeBps: null,
    });
  });
  it("marks halted contracts", () => {
    expect(quoteOf(inst("FX-CRN-SPOT", { status: "halted" })).halted).toBe(true);
  });
  it("is integer for random prices", () => {
    for (let s = 1; s < 2000; s++) {
      const q = quoteOf(
        inst("FX-WHT-SPOT", {
          settlementCents: s * 25,
          lastCents: ((s * 7919) % 4000) * 25 + 25,
        }),
      );
      expect(Number.isInteger(q.changeBps)).toBe(true);
    }
  });
});

describe("contracts", () => {
  it("orders spot first, then months", () => {
    expect(contractsOf(WHT, "WHT").map((i) => i.symbol)).toEqual([
      "FX-WHT-SPOT",
      "FX-WHT-Z26",
      "FX-WHT-H27",
      "FX-WHT-K27",
    ]);
  });
  it("drops contracts past their last trading day", () => {
    expect(live(WHT, "2026-12-15").map((i) => i.symbol)).toEqual(["FX-WHT-SPOT", "FX-WHT-H27", "FX-WHT-K27"]);
    expect(live(WHT, "2026-12-14")).toHaveLength(4);
  });
  it("front contract is the nearest live month, spot for spot-only products", () => {
    expect(frontContract(WHT, "WHT", "2026-12-04")?.symbol).toBe("FX-WHT-Z26");
    expect(frontContract(WHT, "WHT", "2026-12-15")?.symbol).toBe("FX-WHT-H27");
    expect(frontContract([inst("FX-DTE-SPOT")], "DTE", "2026-12-04")?.symbol).toBe("FX-DTE-SPOT");
    expect(frontContract(WHT, "CRN", "2026-12-04")).toBeUndefined();
  });
  it("labels months", () => {
    expect(monthLabel({ month: "2027-03" })).toBe("Mar 2027");
    expect(monthLabel({ month: "2026-12" })).toBe("Dec 2026");
    expect(monthLabel({})).toBe("Spot");
  });
});

describe("headlines", () => {
  it("has one entry per product in document order, with or without data", () => {
    expect(headlines([], "2026-12-04").map((h) => h.product.code)).toEqual(PRODUCTS.map((p) => p.code));
    expect(headlines(WHT, "2026-12-04", "grains")).toHaveLength(6);
    const w = headlines(WHT, "2026-12-15")[0]!;
    expect(w.contract?.symbol).toBe("FX-WHT-H27");
    expect(w.quote?.priceCents).toBe(23325);
  });
});

describe("heatLevel", () => {
  it.each([
    [null, 0],
    [undefined, 0],
    [0, 0],
    [24, 0],
    [-24, 0],
    [25, 1],
    [-25, -1],
    [99, 1],
    [100, 2],
    [-299, -2],
    [300, 3],
    [-5000, -3],
  ])("%s bps -> %i", (b, l) => expect(heatLevel(b as number | null)).toBe(l));
  it("is symmetric and monotonic", () => {
    let prev = -3;
    for (let b = -1000; b <= 1000; b++) {
      const l = heatLevel(b);
      expect(l).toBeGreaterThanOrEqual(prev);
      expect(heatLevel(-b)).toBe(l === 0 ? 0 : -l);
      prev = l;
    }
  });
});

describe("filterProducts", () => {
  it("filters by group and text, case-insensitive, with or without the FX- prefix", () => {
    expect(filterProducts("all", "")).toHaveLength(21);
    expect(filterProducts("livestock", "").map((p) => p.code)).toEqual(["LCT", "FCT", "LHG", "MLK"]);
    expect(filterProducts("all", "WHEAT").map((p) => p.code)).toEqual(["WHT"]);
    expect(filterProducts("all", "fx-kca").map((p) => p.code)).toEqual(["KCA"]);
    expect(filterProducts("all", " cattle ").map((p) => p.code)).toEqual(["LCT", "FCT"]);
    expect(filterProducts("softs", "cattle")).toEqual([]);
  });
});

it("todayUTC", () => {
  expect(todayUTC(new Date("2026-12-04T23:30:00-05:00"))).toBe("2026-12-05");
});

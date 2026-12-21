import { describe, expect, it } from "vitest";
import { badgeText, centsDecimal, getVerified, SETTLEMENT_COLUMNS, settlementCells, settlementsCsv, stockTotals, type Settlement } from "./reports";

const rows: Settlement[] = [
  { symbol: "FX-WHT-MAR27", product: "WHT", productName: "Milling wheat", unit: "t", month: "2027-03", settlementCents: 23025, method: "vwap", ts: "" },
  { symbol: "FX-COF-SPOT", product: "COF", productName: "Coffee, arabica", unit: "lb", settlementCents: 123456, ts: "" },
];

describe("settlement CSV", () => {
  it("formats cents without floats", () => {
    expect(centsDecimal(23025)).toBe("230.25");
    expect(centsDecimal(5)).toBe("0.05");
    expect(centsDecimal(-120)).toBe("-1.20");
  });
  it("matches the table cell for cell", () => {
    const csv = settlementsCsv({ date: "2026-12-04", rows });
    const lines = csv.trim().split("\n");
    expect(lines[0]).toBe(["Date", ...SETTLEMENT_COLUMNS].join(","));
    expect(lines).toHaveLength(rows.length + 1);
    // Rebuild the table the page renders and compare with the parsed CSV.
    expect(lines[1]).toBe(["2026-12-04", ...settlementCells(rows[0]!)].join(","));
    expect(lines[2]).toBe(`2026-12-04,FX-COF-SPOT,"Coffee, arabica",Spot,lb,Last trade,1234.56`);
    expect(settlementCells(rows[0]!)[4]).toBe("1. Session VWAP");
  });
});

describe("verified badge", () => {
  it("never claims real-world verification", () => {
    expect(badgeText("farmer")).toBe("Verified (simulated) · Farmer or producer");
    expect(badgeText("cooperative")).toMatch(/\(simulated\)/);
  });
  it("asks once per account and skips empty lookups", async () => {
    let url = "";
    const f = (async (u: string) => {
      url = u;
      return new Response(JSON.stringify({ mode: "simulation", data: { verified: { a: "trader" } } }), { status: 200 });
    }) as unknown as typeof fetch;
    expect(await getVerified("t", ["a", "b", "a", ""], f)).toEqual({ a: "trader" });
    expect(url).toContain("accounts=a,b");
    expect(await getVerified("t", [], f)).toEqual({});
  });
});

describe("stock totals", () => {
  it("sums units per product", () => {
    const t = stockTotals([
      { product: "WHT", productName: "Milling wheat", unit: "t", grade: "A", location: "Rotterdam", receipts: 1, units: 3, encumbered: 0 },
      { product: "WHT", productName: "Milling wheat", unit: "t", grade: "B", location: "Hamburg", receipts: 2, units: 4, encumbered: 1 },
    ]);
    expect(t).toEqual([{ product: "WHT", productName: "Milling wheat", unit: "t", units: 7 }]);
  });
});

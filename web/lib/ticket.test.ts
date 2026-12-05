import { describe, expect, it } from "vitest";
import type { Instrument } from "./api";
import { buildOrder, notionalCents, priceBand, stepPrice, summarise, type TicketInput } from "./ticket";

const wht: Instrument = {
  symbol: "FX-WHT-H27",
  product: "WHT",
  name: "Milling wheat",
  group: "grains",
  size: 50,
  unit: "t",
  tickCents: 25,
  limitCents: 2500,
  match: "fifo",
  settlement: "Physical",
  status: "open",
  settlementCents: 23000,
};
const t = (over: Partial<TicketInput>): TicketInput => ({ side: "buy", type: "limit", tif: "gtc", price: "230.25", stopPrice: "", qty: "2", ...over });

describe("buildOrder", () => {
  it("builds a limit order in integer cents", () => {
    expect(buildOrder(wht, t({}))).toEqual({
      ok: true,
      req: { symbol: "FX-WHT-H27", side: "buy", type: "limit", tif: "gtc", priceCents: 23025, qty: 2 },
    });
  });

  it("checks the tick grid, the daily limits and the quantity", () => {
    const r = buildOrder(wht, t({ price: "230.10", qty: "0" }));
    expect(r.ok).toBe(false);
    if (!r.ok) {
      expect(r.errors.price).toMatch(/multiple of the 0.25 tick/);
      expect(r.errors.qty).toMatch(/whole number/);
    }
    for (const [price, ok] of [["205.00", true], ["204.75", false], ["255.00", true], ["255.25", false], ["", false], ["abc", false], ["0", false]] as const) {
      expect(buildOrder(wht, t({ price })).ok, price).toBe(ok);
    }
    for (const [qty, ok] of [["1", true], ["10000", true], ["10001", false], ["1.5", false], ["-1", false], [" 3 ", true]] as const) {
      expect(buildOrder(wht, t({ qty })).ok, qty).toBe(ok);
    }
  });

  it("needs only the prices the order type uses", () => {
    expect(buildOrder(wht, t({ type: "market", price: "" }))).toEqual({
      ok: true,
      req: { symbol: "FX-WHT-H27", side: "buy", type: "market", tif: "gtc", qty: 2 },
    });
    const stop = buildOrder(wht, t({ type: "stop", price: "", stopPrice: "232.00", side: "sell", tif: "day" }));
    expect(stop).toEqual({ ok: true, req: { symbol: "FX-WHT-H27", side: "sell", type: "stop", tif: "day", stopPriceCents: 23200, qty: 2 } });
    const sl = buildOrder(wht, t({ type: "stop_limit", stopPrice: "" }));
    expect(sl.ok).toBe(false);
    if (!sl.ok) expect(Object.keys(sl.errors)).toEqual(["stopPrice"]);
  });

  it("without a settlement price only the tick grid applies", () => {
    const { settlementCents: _, ...fresh } = wht;
    expect(priceBand(fresh)).toBeNull();
    expect(buildOrder(fresh as Instrument, t({ price: "999.75" })).ok).toBe(true);
  });
});

describe("helpers", () => {
  it("steps prices on the tick grid", () => {
    expect(stepPrice("230.25", wht, 1)).toBe("230.50");
    expect(stepPrice("230.10", wht, 0)).toBe("230.00");
    expect(stepPrice("", wht, -2)).toBe("229.50");
    expect(stepPrice("1,230.00", wht, 1)).toBe("1230.25");
    expect(stepPrice("0.25", wht, -5)).toBe("0.25");
  });

  it("computes notional exactly or not at all", () => {
    expect(notionalCents(23025, 50, 3)).toBe(3_453_750);
    expect(notionalCents(2 ** 40, 2 ** 10, 2 ** 10)).toBeNull();
  });

  it("summarises the exchange's answer in words", () => {
    expect(summarise([{ type: "accepted", orderId: 7, qty: 2 }])).toEqual({ tone: "ok", text: "Order 7 is working." });
    expect(summarise([{ type: "accepted", orderId: 7, qty: 2 }, { type: "trade", qty: 2, priceCents: 23000 }]).text).toBe("Filled 2 at 230.00.");
    expect(
      summarise([
        { type: "accepted", orderId: 7, qty: 5 },
        { type: "trade", qty: 2, priceCents: 23000 },
        { type: "trade", qty: 1, priceCents: 23025 },
      ]).text,
    ).toBe("Filled 3 at 230.00–230.25; rest is working.");
    expect(
      summarise([
        { type: "accepted", orderId: 7, qty: 5 },
        { type: "trade", qty: 2, priceCents: 23000 },
        { type: "cancelled", orderId: 7, reason: "IOC remainder" },
      ]).text,
    ).toBe("Filled 2 at 230.00; rest cancelled (IOC remainder).");
    expect(summarise([{ type: "cancelled", orderId: 7 }]).text).toBe("Order 7 cancelled.");
    expect(summarise([{ type: "amended", orderId: 7 }]).text).toBe("Order 7 amended.");
    expect(summarise([{ type: "rejected", reason: "insufficient collateral" }])).toEqual({ tone: "error", text: "Rejected: insufficient collateral." });
    expect(summarise([]).tone).toBe("warn");
  });
});

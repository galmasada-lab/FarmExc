import { describe, expect, it, vi } from "vitest";
import { ApiError, amendOrder, cancelOrder, getOpenOrders, placeOrder, previewOrder } from "./api";

function capture(status: number, body: unknown) {
  const calls: { url: string; init: RequestInit }[] = [];
  const f = vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, init });
    return new Response(JSON.stringify(body), { status });
  }) as unknown as typeof fetch;
  return { f, calls };
}

const req = { symbol: "FX-WHT-H27", side: "buy", type: "limit", tif: "gtc", priceCents: 23000, qty: 2 } as const;

describe("order calls", () => {
  it("places an order with the bearer token and returns its events", async () => {
    const { f, calls } = capture(200, {
      mode: "simulation",
      data: { events: [{ type: "accepted", seq: 4, symbol: req.symbol, orderId: 9, qty: 2, priceCents: 23000 }] },
    });
    const ev = await placeOrder("tok", req, f);
    expect(ev).toEqual([{ type: "accepted", seq: 4, symbol: req.symbol, orderId: 9, qty: 2, priceCents: 23000 }]);
    expect(calls[0]!.url).toBe("/api/v1/orders");
    expect(calls[0]!.init.method).toBe("POST");
    expect((calls[0]!.init.headers as Record<string, string>)["Authorization"]).toBe("Bearer tok");
    expect(JSON.parse(String(calls[0]!.init.body))).toEqual(req);
  });

  it("returns a refusal (422) as events, with the reason", async () => {
    const { f } = capture(422, {
      mode: "simulation",
      data: { events: [{ type: "rejected", seq: 0, symbol: req.symbol, reason: "insufficient collateral: x" }] },
    });
    const ev = await placeOrder("tok", req, f);
    expect(ev[0]!.type).toBe("rejected");
    expect(ev[0]!.reason).toMatch(/insufficient collateral/);
  });

  it("throws other errors, and refuses floats inside refusal events", async () => {
    const bad = capture(400, { mode: "simulation", error: "priceCents must be a positive multiple of the 25-cent tick" });
    const e1 = await placeOrder("tok", req, bad.f).catch((e) => e);
    expect(e1).toBeInstanceOf(ApiError);
    expect(e1.status).toBe(400);
    expect(e1.message).toMatch(/25-cent tick/);
    const flt = capture(422, { mode: "simulation", data: { events: [{ type: "rejected", priceCents: 1.5 }] } });
    const e2 = await placeOrder("tok", req, flt.f).catch((e) => e);
    expect(e2).toBeInstanceOf(ApiError);
    expect(e2.status).toBe(502);
    const live = capture(422, { mode: "live", data: { events: [] } });
    expect((await placeOrder("tok", req, live.f).catch((e) => e)).status).toBe(502);
  });

  it("amends and cancels by symbol and id", async () => {
    const a = capture(200, { mode: "simulation", data: { events: [{ type: "amended", seq: 5, symbol: req.symbol, orderId: 9 }] } });
    await amendOrder("tok", "FX-WHT-H27", 9, 22975, 1, a.f);
    expect(a.calls[0]!.url).toBe("/api/v1/orders/FX-WHT-H27/9");
    expect(a.calls[0]!.init.method).toBe("PATCH");
    expect(JSON.parse(String(a.calls[0]!.init.body))).toEqual({ priceCents: 22975, qty: 1 });
    const c = capture(200, { mode: "simulation", data: { events: [] } });
    await cancelOrder("tok", "FX-WHT-H27", 9, c.f);
    expect(c.calls[0]!.init.method).toBe("DELETE");
    expect(c.calls[0]!.init.body).toBeUndefined();
  });

  it("previews and lists open orders", async () => {
    const figs = { equityCents: 1, initialMarginCents: 2, maintenanceMarginCents: 3, spotReserveCents: 4, availableCents: 5 };
    const p = capture(200, {
      mode: "simulation",
      data: { symbol: req.symbol, accepted: true, notionalCents: 2300000, maxFeeCents: 300, before: figs, after: figs },
    });
    const pv = await previewOrder("tok", req, undefined, p.f);
    expect(pv.accepted).toBe(true);
    expect(p.calls[0]!.url).toBe("/api/v1/orders/preview");
    const o = capture(200, { mode: "simulation", data: null });
    await expect(getOpenOrders("tok", undefined, o.f)).resolves.toEqual([]);
  });
});

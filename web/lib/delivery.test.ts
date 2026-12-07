import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import { acceptEscrow, disputeEscrow, getFills, shipEscrow, type Escrow, type Fill, type Receipt } from "./api";
import { actionsFor, fillTime, fillTotals, mergeFills, reasonProblem, shippableReceipts } from "./portfolio";

function escrow(p: Partial<Escrow> = {}): Escrow {
  return {
    id: "s0:t7",
    symbol: "FX-WHT-SPOT",
    product: "WHT",
    buyer: "alice",
    seller: "bob",
    qty: 1,
    units: 50,
    priceCents: 23000,
    notionalCents: 1_150_000,
    state: "funded",
    deadline: "2026-12-09T09:00:00Z",
    ...p,
  };
}

function receipt(p: Partial<Receipt> = {}): Receipt {
  return { id: 1, product: "WHT", grade: "No. 2", units: 50, location: "Ashdod", warehouse: "Sim Terminal", owner: "bob", status: "free", ...p };
}

describe("actionsFor", () => {
  it("matches the server's rules for every state and side", () => {
    const states = ["funded", "goods_in_transit", "inspected", "released", "disputed", "refunded", "unknown"];
    const expected: Record<string, Partial<Record<string, string[]>>> = {
      bob: { funded: ["ship"] },
      alice: { goods_in_transit: ["dispute"], inspected: ["accept", "dispute"] },
      carol: {},
    };
    for (const who of ["alice", "bob", "carol"])
      for (const s of states) expect(actionsFor(escrow({ state: s }), who), `${who} ${s}`).toEqual(expected[who]?.[s] ?? []);
  });
});

describe("shippableReceipts", () => {
  it("keeps free receipts of the product with enough units, closest fit first", () => {
    const rs = [
      receipt({ id: 1, units: 200 }),
      receipt({ id: 2, units: 49 }),
      receipt({ id: 3, units: 50, status: "encumbered" }),
      receipt({ id: 4, units: 60, product: "CRN" }),
      receipt({ id: 5, units: 50 }),
      receipt({ id: 6, units: 120 }),
    ];
    expect(shippableReceipts(escrow(), rs).map((r) => r.id)).toEqual([5, 6, 1]);
    expect(shippableReceipts(escrow({ units: 500 }), rs)).toEqual([]);
  });
});

describe("reasonProblem", () => {
  it("follows the server's text rule, read from the Go source", () => {
    const go = readFileSync(new URL("../../server/internal/delivery/delivery.go", import.meta.url), "utf8");
    const m = /textRe\s*=\s*regexp\.MustCompile\(`([^`]+)`\)/.exec(go);
    expect(m?.[1]).toBe("^[\\p{L}\\p{N} .,:;()/'&+_-]{1,80}$");
  });
  it("accepts ordinary reasons and explains the rest", () => {
    expect(reasonProblem("Moisture 16%, contract says 14")).toBe("Use letters, digits, spaces and basic punctuation only.");
    expect(reasonProblem("Moisture 16 per cent, contract max 14")).toBeNull();
    expect(reasonProblem("Grade below No. 2 (protein 10.5)")).toBeNull();
    expect(reasonProblem("Qualité insuffisante")).toBeNull();
    expect(reasonProblem("   ")).toBe("Describe the problem in a few words.");
    expect(reasonProblem("x".repeat(80))).toBeNull();
    expect(reasonProblem("x".repeat(81))).toBe("Keep the reason to 80 characters or fewer.");
    expect(reasonProblem("<script>")).not.toBeNull();
  });
});

function fill(p: Partial<Fill> = {}): Fill {
  return { id: "s0:t1", timeMs: 1_765_098_005_000, symbol: "FX-WHT-Z26", side: "buy", liquidity: "taker", priceCents: 23000, qty: 2, notionalCents: 2_300_000, feeCents: 300, ...p };
}

describe("trade history helpers", () => {
  it("totals quantities and fees in integer cents", () => {
    const t = fillTotals([fill(), fill({ id: "b", side: "sell", qty: 5, feeCents: 250 }), fill({ id: "c", qty: 1, feeCents: 150 })]);
    expect(t).toEqual({ count: 3, boughtQty: 3, soldQty: 5, feesCents: 700 });
  });
  it("merges pages without duplicates and keeps order", () => {
    const a = [fill({ id: "3" }), fill({ id: "2" })];
    expect(mergeFills(a, [fill({ id: "2" }), fill({ id: "1" })]).map((f) => f.id)).toEqual(["3", "2", "1"]);
  });
  it("formats times in UTC", () => {
    expect(fillTime(Date.UTC(2026, 11, 7, 9, 0, 5))).toBe("2026-12-07 09:00:05 UTC");
  });
});

function capture(body: unknown) {
  const f = vi.fn(async (_url: string, _init?: RequestInit) => new Response(JSON.stringify(body), { status: 200 }));
  return f;
}

describe("delivery and fills API", () => {
  it("sends ship, accept and dispute to the escrow endpoints", async () => {
    const f = capture({ mode: "simulation", data: escrow({ state: "goods_in_transit" }) });
    await shipEscrow("tok", "s0:t7", 12, f as unknown as typeof fetch);
    await acceptEscrow("tok", "s0:t7", f as unknown as typeof fetch);
    await disputeEscrow("tok", "s0:t7", "Wrong grade", f as unknown as typeof fetch);
    const calls = f.mock.calls.map(([u, i]) => [u, i?.method, i?.body]);
    expect(calls).toEqual([
      ["/api/v1/escrows/s0%3At7/ship", "POST", '{"receiptId":12}'],
      ["/api/v1/escrows/s0%3At7/accept", "POST", "{}"],
      ["/api/v1/escrows/s0%3At7/dispute", "POST", '{"reason":"Wrong grade"}'],
    ]);
    expect((f.mock.calls[0]![1]?.headers as Record<string, string>).Authorization).toBe("Bearer tok");
  });
  it("builds the fills query and normalises the page", async () => {
    const f = capture({ mode: "simulation", data: { fills: [fill()], next: "1.0.1" } });
    const p = await getFills("tok", { symbol: "FX-WHT-Z26", limit: 50, before: "9.0.9" }, undefined, f as unknown as typeof fetch);
    expect(f.mock.calls[0]![0]).toBe("/api/v1/fills?symbol=FX-WHT-Z26&limit=50&before=9.0.9");
    expect(p).toEqual({ fills: [fill()], next: "1.0.1" });
    const g = capture({ mode: "simulation", data: { fills: [] } });
    expect(await getFills("tok", {}, undefined, g as unknown as typeof fetch)).toEqual({ fills: [], next: undefined });
    expect(g.mock.calls[0]![0]).toBe("/api/v1/fills");
  });
  it("refuses a fill with a non-integer amount", async () => {
    const f = capture({ mode: "simulation", data: { fills: [fill({ feeCents: 1.5 })] } });
    await expect(getFills("tok", {}, undefined, f as unknown as typeof fetch)).rejects.toThrow(/invalid amount/);
  });
});

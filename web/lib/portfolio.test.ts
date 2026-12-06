import { describe, expect, it } from "vitest";
import type { Account, Escrow, Instrument } from "./api";
import {
  DELIVERY_STEPS,
  WATCH_BP,
  formatBp,
  formatDuration,
  heldInEscrow,
  isActive,
  marginHealth,
  nextStep,
  positionRows,
  positionTotals,
  roleOf,
  sortEscrows,
  stepIndex,
} from "./portfolio";

function account(p: Partial<Account> = {}): Account {
  return {
    account: "a",
    currency: "USD",
    cashCents: 100_000_000,
    settlementCents: 0,
    unrealizedCents: 0,
    equityCents: 100_000_000,
    maintenanceMarginCents: 0,
    initialMarginCents: 0,
    spotReserveCents: 0,
    availableCents: 100_000_000,
    marginCall: false,
    positions: [],
    ...p,
  };
}

function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 2 ** 32;
  };
}

describe("margin health", () => {
  it("flat, healthy, watch, call", () => {
    expect(marginHealth(account()).level).toBe("flat");
    expect(marginHealth(account({ initialMarginCents: 1_100_000, maintenanceMarginCents: 1_000_000 })).level).toBe("healthy");
    expect(marginHealth(account({ initialMarginCents: 70_000_000, maintenanceMarginCents: 63_636_364 })).level).toBe("watch");
    expect(marginHealth(account({ initialMarginCents: 69_999_999, maintenanceMarginCents: 63_636_363 })).level).toBe("healthy");
    expect(marginHealth(account({ marginCall: true, initialMarginCents: 1 })).level).toBe("call");
    expect(marginHealth(account({ equityCents: -5, initialMarginCents: 10 })).level).toBe("call");
    expect(marginHealth(account({ equityCents: 100, maintenanceMarginCents: 101, initialMarginCents: 111 })).level).toBe("call");
  });
  it("usage in basis points, exact on large amounts", () => {
    expect(marginHealth(account({ initialMarginCents: 25_000_000 })).usedBp).toBe(2500);
    const big = 9_000_000_000_000_000; // above 2^53 / 10,000: would lose precision as a float product
    expect(marginHealth(account({ equityCents: big, initialMarginCents: big - 1 })).usedBp).toBe(9999);
    expect(marginHealth(account({ equityCents: 0 })).usedBp).toBeNull();
  });
  it("randomised: level agrees with the figures", () => {
    const r = rng(7);
    for (let t = 0; t < 2000; t++) {
      const equity = Math.floor(r() * 2e9) - 2e8;
      const maint = Math.floor(r() * 1.5e9);
      const init = Math.floor((maint * 11) / 10);
      const h = marginHealth(account({ equityCents: equity, maintenanceMarginCents: maint, initialMarginCents: init }));
      expect(h.bufferCents).toBe(equity - maint);
      if (equity <= 0 || equity < maint) expect(h.level).toBe("call");
      else if (maint === 0) expect(h.level).toBe("flat");
      else expect(h.level).toBe(h.usedBp! >= WATCH_BP ? "watch" : "healthy");
      if (h.usedBp !== null) expect(Number.isInteger(h.usedBp)).toBe(true);
    }
  });
  it("formats basis points", () => {
    expect(formatBp(4567)).toBe("45.6%");
    expect(formatBp(0)).toBe("0.0%");
    expect(formatBp(10000)).toBe("100.0%");
    expect(formatBp(-250)).toBe("-2.5%");
  });
});

const inst = (symbol: string, size: number, name = symbol): Instrument => ({
  symbol,
  product: symbol.slice(3, 6),
  name,
  group: "grains",
  size,
  unit: "t",
  tickCents: 25,
  limitCents: 2500,
  match: "FIFO",
  settlement: "",
  status: "open",
});

describe("positions", () => {
  const list = [inst("FX-WHT-Z26", 50, "Milling wheat"), inst("FX-CRN-SPOT", 50, "Yellow corn"), inst("FX-KCA-H27", 10, "Arabica coffee")];
  it("names, side, notional, largest first, flat positions dropped", () => {
    const rows = positionRows(
      [
        { symbol: "FX-WHT-Z26", netQty: 3, markCents: 23_000, unrealizedCents: 37_500 },
        { symbol: "FX-CRN-SPOT", netQty: 0, markCents: 19_000, unrealizedCents: 0 },
        { symbol: "FX-KCA-H27", netQty: -2, markCents: 500_000, unrealizedCents: -10_000 },
      ],
      list,
    );
    expect(rows.map((r) => r.symbol)).toEqual(["FX-KCA-H27", "FX-WHT-Z26"]);
    expect(rows[0]).toMatchObject({ side: "Short", qty: -2, notionalCents: 2 * 10 * 500_000, name: "Arabica coffee" });
    expect(rows[1]).toMatchObject({ side: "Long", notionalCents: 3 * 50 * 23_000, spot: false });
    expect(positionTotals(rows)).toEqual({ longCents: 3_450_000, shortCents: 10_000_000, unrealizedCents: 27_500 });
  });
  it("unknown contract keeps its symbol and refuses an unsafe amount", () => {
    expect(positionRows([{ symbol: "FX-ZZZ-Z26", netQty: 1, markCents: 1, unrealizedCents: 0 }], [])[0]!.name).toBe("FX-ZZZ-Z26");
    expect(() => positionRows([{ symbol: "FX-WHT-Z26", netQty: 9_000_000, markCents: 9_000_000_000, unrealizedCents: 0 }], list)).toThrow(
      RangeError,
    );
  });
});

const NOW = Date.parse("2026-12-04T12:00:00Z");
function escrow(p: Partial<Escrow> = {}): Escrow {
  return {
    id: "s0:t1",
    symbol: "FX-CRN-SPOT",
    product: "CRN",
    buyer: "me",
    seller: "them",
    qty: 2,
    units: 100,
    priceCents: 19_000,
    notionalCents: 1_900_000,
    state: "funded",
    deadline: "2026-12-06T09:30:00Z",
    ...p,
  };
}

describe("deliveries", () => {
  it("step on the normal path; disputes keep the step reached", () => {
    expect(DELIVERY_STEPS.map((s) => s.state)).toEqual(["funded", "goods_in_transit", "inspected", "released"]);
    expect(stepIndex({ state: "funded" })).toBe(0);
    expect(stepIndex({ state: "inspected" })).toBe(2);
    expect(stepIndex({ state: "released" })).toBe(3);
    expect(stepIndex({ state: "disputed" })).toBe(0);
    expect(stepIndex({ state: "disputed", receiptId: 7 })).toBe(1);
    expect(stepIndex({ state: "refunded" })).toBe(0);
  });
  it("role, active, money held", () => {
    expect(roleOf(escrow(), "me")).toBe("buyer");
    expect(roleOf(escrow(), "them")).toBe("seller");
    expect(roleOf(escrow(), "x")).toBeNull();
    expect(isActive(escrow({ state: "disputed" }))).toBe(true);
    expect(isActive(escrow({ state: "released" }))).toBe(false);
    const list = [escrow(), escrow({ id: "b", state: "released" }), escrow({ id: "c", buyer: "them", seller: "me" })];
    expect(heldInEscrow(list, "me")).toBe(1_900_000);
  });
  it("next step from each side, with the deadline", () => {
    expect(nextStep(escrow(), "them", NOW)).toBe("Ship a warehouse receipt for 100 units (due in 1 day 21 h).");
    expect(nextStep(escrow(), "me", NOW)).toMatch(/^Waiting for the seller to ship \(due in 1 day 21 h\)\./);
    expect(nextStep(escrow({ deadline: "2026-12-04T11:00:00Z" }), "me", NOW)).toMatch(/deadline passed/);
    expect(nextStep(escrow({ state: "inspected" }), "me", NOW)).toMatch(/accept the goods or raise a dispute/);
    expect(nextStep(escrow({ state: "inspected" }), "them", NOW)).toMatch(/waiting for the buyer/);
    expect(nextStep(escrow({ state: "released" }), "me", NOW)).toMatch(/^Completed/);
    expect(nextStep(escrow({ state: "disputed" }), "me", NOW)).toMatch(/operator/);
  });
  it("sorts active first by deadline", () => {
    const list = [
      escrow({ id: "done", state: "released", deadline: "2026-12-01T00:00:00Z" }),
      escrow({ id: "late", deadline: "2026-12-09T00:00:00Z" }),
      escrow({ id: "soon", deadline: "2026-12-05T00:00:00Z" }),
    ];
    expect(sortEscrows(list).map((e) => e.id)).toEqual(["soon", "late", "done"]);
  });
  it("durations", () => {
    expect(formatDuration(30_000)).toBe("under a minute");
    expect(formatDuration(12 * 60_000)).toBe("12 min");
    expect(formatDuration(5 * 3_600_000 + 12 * 60_000)).toBe("5 h 12 min");
    expect(formatDuration(3 * 3_600_000)).toBe("3 h");
    expect(formatDuration(2 * 86_400_000)).toBe("2 days");
    expect(formatDuration(86_400_000 + 4 * 3_600_000)).toBe("1 day 4 h");
  });
});

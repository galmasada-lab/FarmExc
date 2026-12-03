import { describe, expect, it } from "vitest";
import { changeBps, formatBps, formatCents, formatCentsCompact, formatPrice, onTick, parsePriceToCents } from "./money";

describe("formatCents", () => {
  it.each([
    [0, "$0.00"],
    [5, "$0.05"],
    [99, "$0.99"],
    [100, "$1.00"],
    [123456, "$1,234.56"],
    [100_000_000_00, "$100,000,000.00"],
    [-5, "-$0.05"],
    [-123456, "-$1,234.56"],
    [Number.MAX_SAFE_INTEGER, "$90,071,992,547,409.91"],
  ])("%i -> %s", (c, s) => expect(formatCents(c)).toBe(s));

  it("signs P&L on request", () => {
    expect(formatCents(1250, { signed: true })).toBe("+$12.50");
    expect(formatCents(0, { signed: true })).toBe("$0.00");
    expect(formatCents(-1250, { signed: true })).toBe("-$12.50");
  });

  it("rejects non-integers", () => {
    expect(() => formatCents(1.5)).toThrow(RangeError);
    expect(() => formatCents(Number.NaN)).toThrow(RangeError);
    expect(() => formatCents(2 ** 60)).toThrow(RangeError);
  });

  it("round-trips through parsePriceToCents for random amounts", () => {
    let seed = 42;
    const rnd = () => (seed = (seed * 1103515245 + 12345) % 2 ** 31);
    for (let i = 0; i < 5000; i++) {
      const c = rnd() * (rnd() % 1000);
      if (!Number.isSafeInteger(c)) continue;
      expect(parsePriceToCents(formatPrice(c))).toBe(c);
    }
  });
});

describe("formatCentsCompact", () => {
  it.each([
    [99_999, "$999.99"],
    [100_000, "$1.0K"],
    [4_567_800, "$45.6K"],
    [1_000_000_00, "$1.0M"],
    [123_456_789_00, "$123M"],
    [999_999_999_99, "$999M"],
    [5_000_000_000_00, "$5.0B"],
    [-4_567_800, "-$45.6K"],
  ])("%i -> %s", (c, s) => expect(formatCentsCompact(c)).toBe(s));
});

describe("parsePriceToCents", () => {
  it.each([
    ["230.25", 23025],
    ["230.2", 23020],
    ["230.", 23000],
    ["230", 23000],
    [" 1,234.50 ", 123450],
    ["0.01", 1],
    ["0", 0],
  ])("%s -> %i", (s, c) => expect(parsePriceToCents(s)).toBe(c));

  it.each(["", "abc", "-1", "1.234", "1e3", "1.2.3", ".5", "99999999999999999"])("rejects %j", (s) =>
    expect(parsePriceToCents(s)).toBeNull(),
  );
});

describe("ticks and changes", () => {
  it("checks the tick grid", () => {
    expect(onTick(23025, 25)).toBe(true);
    expect(onTick(23030, 25)).toBe(false);
    expect(onTick(100, 0)).toBe(false);
  });
  it("computes integer basis points", () => {
    expect(changeBps(20000, 20250)).toBe(125);
    expect(changeBps(20000, 19750)).toBe(-125);
    expect(changeBps(3, 4)).toBe(3333);
    expect(changeBps(0, 5)).toBe(0);
    expect(formatBps(125)).toBe("+1.25%");
    expect(formatBps(-5)).toBe("-0.05%");
    expect(formatBps(0)).toBe("0.00%");
  });
});

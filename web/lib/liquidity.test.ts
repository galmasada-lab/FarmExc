import { describe, expect, it } from "vitest";
import { formatBps, formatPermille, formatSecs, reasonProblem, toOpen } from "./liquidity";

describe("liquidity formatting", () => {
  it("formats figures and missing data", () => {
    expect(formatPermille(833)).toBe("83.3%");
    expect(formatPermille(-1)).toBe("—");
    expect(formatBps(25)).toBe("0.25%");
    expect(formatBps(-1)).toBe("—");
    expect(formatSecs(45)).toBe("45 s");
    expect(formatSecs(720)).toBe("12 min");
    expect(formatSecs(12600)).toBe("3.5 h");
    expect(formatSecs(-1)).toBe("—");
  });
  it("says what a book needs to open", () => {
    expect(toOpen({ participants: 4, deals: 1 })).toBe("1 more participant and 2 more deals");
    expect(toOpen({ participants: 0, deals: 3 })).toBe("5 more participants");
    expect(toOpen({ participants: 9, deals: 9 })).toBe("");
  });
  it("checks override reasons", () => {
    expect(reasonProblem("  ")).toMatch(/reason/);
    expect(reasonProblem("a\nb")).toMatch(/one line/);
    expect(reasonProblem("x".repeat(201))).toMatch(/200/);
    expect(reasonProblem("launch partner")).toBeNull();
  });
});

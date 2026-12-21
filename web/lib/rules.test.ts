import { describe, expect, it } from "vitest";
import { adjustment, bpsPct, dollars } from "./rules";

describe("rules formatting", () => {
  it("formats limits and adjustments without floats", () => {
    expect(bpsPct(1100)).toBe("11%");
    expect(bpsPct(950)).toBe("9.5%");
    expect(adjustment(0)).toBe("par");
    expect(adjustment(-800)).toBe("-$8.00");
    expect(adjustment(30000)).toBe("+$300.00");
    expect(dollars(21175)).toBe("$211.75");
    expect(dollars(-5)).toBe("-$0.05");
  });
});

import { describe, expect, it } from "vitest";
import { checkSell, checkStanding, timeLeft } from "./rescue-market";

describe("rescue market forms", () => {
  it("checks the sell-fast form", () => {
    expect(checkSell({ kind: "instant", tonnes: "", minutes: "60" }, 26000).input).toEqual({ kind: "instant", kg: 0, ttlMinutes: 60 });
    expect(checkSell({ kind: "clock", tonnes: "12.5", minutes: "30" }, 26000).input).toEqual({ kind: "clock", kg: 12500, ttlMinutes: 30 });
    expect(checkSell({ kind: "clock", tonnes: "27", minutes: "30" }, 26000).problem).toMatch(/26,000 kg/);
    expect(checkSell({ kind: "clock", tonnes: "-1", minutes: "30" }, 26000).problem).toMatch(/tonnes/);
    expect(checkSell({ kind: "clock", tonnes: "", minutes: "2" }, 26000).problem).toMatch(/5 and 1,440/);
  });
  it("checks standing orders", () => {
    expect(checkStanding("20", "5")).toEqual({ kg: 20000, discountBps: 500 });
    expect(checkStanding("20", "")).toEqual({ kg: 20000, discountBps: 0 });
    expect(checkStanding("0", "5").problem).toMatch(/tonnes/);
    expect(checkStanding("1", "100").problem).toMatch(/discount/);
  });
  it("formats time left", () => {
    expect(timeLeft(1000 + 45 * 60_000, 1000)).toBe("45 min");
    expect(timeLeft(125 * 60_000, 0)).toBe("2 h 5 min");
    expect(timeLeft(120 * 60_000, 0)).toBe("2 h");
    expect(timeLeft(0, 1)).toBe("closed");
  });
});

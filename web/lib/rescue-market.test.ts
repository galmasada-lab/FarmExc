import { describe, expect, it } from "vitest";
import { bpsPct, checkInspection, checkSell, checkStanding, checkTender, gradeMeets, gradeText, perKgToCentsPerT, timeLeft } from "./rescue-market";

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

describe("inspection and escrow", () => {
  it("checks the inspection form", () => {
    expect(checkInspection(" A ", "", "").input).toEqual({ grade: "A", defectBps: 0 });
    expect(checkInspection("Class I", "2.5", " soft spots ").input).toEqual({ grade: "Class I", defectBps: 250, note: "soft spots" });
    expect(checkInspection("", "1", "").problem).toMatch(/grade/);
    expect(checkInspection("<A>", "1", "").problem).toMatch(/grade/);
    expect(checkInspection("A", "101", "").problem).toMatch(/0 and 100/);
  });
  it("ranks grades like the server", () => {
    expect(gradeMeets("A", "B")).toBe(true);
    expect(gradeMeets("c", "B")).toBe(false);
    expect(gradeMeets("anything", "")).toBe(true);
    expect(gradeMeets(" class i", "Class I")).toBe(true);
    expect(gradeMeets("Extra", "Class I")).toBe(false);
  });
  it("formats percents and grades", () => {
    expect(bpsPct(500)).toBe("5%");
    expect(bpsPct(501)).toBe("5.01%");
    expect(gradeText("new")).toBe("new buyer");
    expect(gradeText("B")).toBe("grade B");
    expect(gradeText(undefined)).toBe("");
  });
});

describe("tenders", () => {
  const f = { destinationId: "my", grade: "A", tonnes: "25", deliverBy: "2026-12-20", maxPerKg: "0.14", hours: "48" };
  it("checks the tender form", () => {
    expect(checkTender(f, "2026-12-04").input).toEqual({ destinationId: "my", grade: "A", kg: 25000, deliverBy: "2026-12-20", maxCentsPerT: 14000, openHours: 48 });
    expect(checkTender({ ...f, grade: " " }, "2026-12-04").input?.grade).toBeUndefined();
    expect(checkTender({ ...f, destinationId: "" }, "2026-12-04").problem).toMatch(/where/);
    expect(checkTender({ ...f, deliverBy: "2026-12-04" }, "2026-12-04").problem).toMatch(/after today/);
    expect(checkTender({ ...f, maxPerKg: "0" }, "2026-12-04").problem).toMatch(/most you pay/);
    expect(checkTender({ ...f, hours: "200" }, "2026-12-04").problem).toMatch(/1 to 168/);
    expect(checkTender({ ...f, tonnes: "0.05" }, "2026-12-04").problem).toMatch(/tonnes/);
  });
  it("converts prices", () => {
    expect(perKgToCentsPerT("0.29")).toBe(29000);
    expect(perKgToCentsPerT("")).toBeUndefined();
    expect(perKgToCentsPerT("-1")).toBeUndefined();
  });
});

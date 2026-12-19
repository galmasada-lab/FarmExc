import { describe, expect, it } from "vitest";
import { changeLabel, changePermille, commodityLabel, hundredths, unitLabel } from "./official";

describe("official", () => {
  it("formats hundredths without floats", () => {
    expect(hundredths(26365)).toBe("263.65");
    expect(hundredths(148000)).toBe("1,480.00");
    expect(hundredths(5)).toBe("0.05");
    expect(hundredths(-150)).toBe("-1.50");
  });
  it("computes the change", () => {
    expect(changePermille({ latest: { period: "b", value: 23965 }, previous: { period: "a", value: 24092 } })).toBe(-5);
    expect(changeLabel(-5)).toBe("−0.5%");
    expect(changeLabel(123)).toBe("+12.3%");
    expect(changeLabel(null)).toBe("");
    expect(changePermille({ latest: { period: "b", value: 1 } })).toBeNull();
  });
  it("labels", () => {
    expect(commodityLabel("palm_oil")).toBe("Palm oil");
    expect(commodityLabel("food_index")).toBe("Food price index");
    expect(unitLabel({ unit: "t", currency: "EUR" })).toBe("EUR/t");
    expect(unitLabel({ unit: "%" })).toBe("%");
  });
});

describe("mergeSeries", () => {
  it("drops repeats and puts daily prices first", async () => {
    const { mergeSeries } = await import("./official");
    const s = (source: string, freq: "D" | "W" | "M", period: string) => ({
      source,
      country: "TW",
      commodity: "tomatoes",
      item: "番茄",
      unit: "kg",
      freq,
      latest: { period, value: 1 },
      since: period,
      points: 1,
      attribution: "",
    });
    const out = mergeSeries([s("tw-moa", "D", "2026-12-18")], [s("wfp", "M", "2026-12-01"), s("tw-moa", "D", "2026-12-18"), s("eu", "W", "2026-12-07")]);
    expect(out.map((x) => x.source)).toEqual(["tw-moa", "eu", "wfp"]);
  });
});

import { describe, expect, it } from "vitest";
import { checkLot, formatDollars, formatKg, formatPerKg, parsePlot, type LotForm } from "./rescue";

const ok: LotForm = {
  product: "potato",
  variety: "Diamant",
  grade: "A",
  tonnes: "52",
  place: "Bogura cold store",
  country: "BD",
  lat: "24.85",
  lon: "89.37",
  storage: "cold",
  tempC: "3",
  harvestedOn: "2026-03-15",
  sellBy: "2026-12-31",
  floorPerKg: "0.075",
};

describe("rescue", () => {
  it("formats kg and tonnes", () => {
    expect(formatKg(800)).toBe("800 kg");
    expect(formatKg(9_999)).toBe("9,999 kg");
    expect(formatKg(52_000)).toBe("52 t");
    expect(formatKg(1_250_550)).toBe("1,250.5 t");
  });
  it("formats cents per tonne as dollars per kg", () => {
    expect(formatPerKg(12_446)).toBe("$0.124/kg");
    expect(formatPerKg(29_000)).toBe("$0.290/kg");
    expect(formatPerKg(0)).toBe("$0.000/kg");
    expect(formatPerKg(-1_567)).toBe("−$0.016/kg");
    expect(formatPerKg(1_234_500)).toBe("$12.345/kg");
    expect(formatDollars(1_234_567)).toBe("$12,346");
  });
  it("builds the lot the server expects", () => {
    const { problems, lot } = checkLot(ok, "2026-12-04");
    expect(problems).toEqual({});
    expect(lot).toEqual({
      product: "potato",
      variety: "Diamant",
      grade: "A",
      kg: 52_000,
      location: { name: "Bogura cold store", country: "BD", point: { latE6: 24_850_000, lonE6: 89_370_000 } },
      storage: "cold",
      storageTempC: 3,
      harvestedOn: "2026-03-15",
      sellBy: "2026-12-31",
      floorCentsPerT: 7_500,
    });
    expect(Number.isInteger(lot!.floorCentsPerT) && Number.isInteger(lot!.kg)).toBe(true);
  });
  it("flags every bad field", () => {
    const bad: LotForm = { ...ok, product: "", grade: "", tonnes: "0.05", place: "", country: "XX", lat: "91", lon: "x", storage: "", tempC: "3.5", harvestedOn: "2027-01-01", sellBy: "2026-12-01", floorPerKg: "-1" };
    const { problems, lot } = checkLot(bad, "2026-12-04");
    expect(lot).toBeUndefined();
    expect(Object.keys(problems).sort()).toEqual(
      ["country", "floorPerKg", "grade", "harvestedOn", "lat", "lon", "place", "product", "sellBy", "storage", "tempC", "tonnes"].sort(),
    );
  });
  it("treats an empty floor and sell-by as none", () => {
    const { lot } = checkLot({ ...ok, floorPerKg: "", sellBy: "" }, "2026-12-04");
    expect(lot!.floorCentsPerT).toBe(0);
    expect(lot).not.toHaveProperty("sellBy");
  });
});

describe("traceability", () => {
  it("parses a plot", () => {
    expect(parsePlot("24.85, 89.37")).toEqual([{ latE6: 24850000, lonE6: 89370000 }]);
    expect(parsePlot("1 2;3,4\n5, 6")).toHaveLength(3);
    expect(parsePlot("1,2;3,4")).toMatch(/3 to 200/);
    expect(parsePlot("91, 2")).toMatch(/not a latitude/);
    expect(parsePlot("north")).toMatch(/not a latitude/);
  });
});

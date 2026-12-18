import { describe, expect, it } from "vitest";
import { deci, hectares, mergedForecast, rainShare, roundPosition, validCoord, type WeatherReport } from "./agdata";

describe("agdata", () => {
  it("formats tenths without floats", () => {
    expect(deci(258)).toBe("25.8");
    expect(deci(-15)).toBe("-1.5");
    expect(deci(-5)).toBe("-0.5");
    expect(deci(0)).toBe("0.0");
    expect(deci(null)).toBe("–");
    expect(hectares(15000)).toBe("1.5");
  });

  it("compares rain with the normal", () => {
    expect(rainShare({ rain30dDeciMm: 145, normal30dDeciMm: 1000 })).toBe(15);
    expect(rainShare({ rain30dDeciMm: 145, normal30dDeciMm: 0 })).toBeNull();
    expect(rainShare({ rain30dDeciMm: null, normal30dDeciMm: 1000 })).toBeNull();
  });

  it("prefers the Africa forecast where it has a value", () => {
    const r = {
      forecast: [
        { date: "2026-12-18", tmaxDeciC: 250, tminDeciC: 150, rainDeciMm: 10 },
        { date: "2026-12-19", tmaxDeciC: 240, tminDeciC: 140, rainDeciMm: 0 },
      ],
      africaForecast: [
        { date: "2026-12-19", tmaxDeciC: 270, tminDeciC: null, rainDeciMm: 625 },
        { date: "2026-12-30", tmaxDeciC: 300, tminDeciC: 200, rainDeciMm: 0 },
      ],
    } as WeatherReport;
    const m = mergedForecast(r);
    expect(m.map((d) => d.date)).toEqual(["2026-12-18", "2026-12-19", "2026-12-30"]);
    expect(m[1]).toEqual({ date: "2026-12-19", tmaxDeciC: 270, tminDeciC: 140, rainDeciMm: 625 });
    expect(r.forecast![1]!.tmaxDeciC).toBe(240); // input untouched
  });

  it("checks coordinates like the server", () => {
    expect(validCoord("-1.2921", "36.8219")).toBe(true);
    expect(validCoord("90", "-180")).toBe(true);
    expect(validCoord("91", "0")).toBe(false);
    expect(validCoord("1.23456", "0")).toBe(false);
    expect(validCoord("1e3", "0")).toBe(false);
    expect(validCoord("", "0")).toBe(false);
    expect(roundPosition(-1.29213, 36.82191)).toEqual({ lat: "-1.29", lon: "36.82" });
  });
});

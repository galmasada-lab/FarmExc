import { describe, expect, it } from "vitest";
import { gridLines, mergeCandles, niceStep, priceScale, timeLabel, validCandle, type Candle } from "./chart";

const c = (time: number, o: number, h: number, l: number, cl: number, v = 1): Candle => ({ time, open: o, high: h, low: l, close: cl, volume: v, trades: 1 });

describe("candles", () => {
  it("merges by time, replaces the current bar, keeps order and length", () => {
    let list = mergeCandles([], [c(120, 1, 2, 1, 2), c(60, 1, 1, 1, 1)]);
    expect(list.map((x) => x.time)).toEqual([60, 120]);
    list = mergeCandles(list, [c(120, 1, 3, 1, 3)]);
    expect(list).toHaveLength(2);
    expect(list[1]!.close).toBe(3);
    expect(mergeCandles(list, [c(180, 3, 3, 3, 3)], 2).map((x) => x.time)).toEqual([120, 180]);
  });

  it("drops bars with floats, missing fields or an impossible range", () => {
    expect(validCandle({ ...c(60, 1, 2, 1, 2), close: 1.5 })).toBeNull();
    expect(validCandle({ time: 60, open: 1 })).toBeNull();
    expect(validCandle(c(60, 5, 4, 1, 2))).toBeNull();
    expect(validCandle(null)).toBeNull();
    const list = [c(60, 1, 1, 1, 1)];
    expect(mergeCandles(list, [{ ...c(120, 1, 1, 1, 1), high: "1" }])).toBe(list);
  });
});

describe("price scale", () => {
  it("chooses 1-2-5 steps on the tick grid", () => {
    expect(niceStep(1000, 5)).toBe(200);
    expect(niceStep(1000, 5, 25)).toBe(200);
    expect(niceStep(90, 5, 25)).toBe(25);
    expect(niceStep(130, 5, 25)).toBe(50);
    expect(niceStep(7, 5, 500)).toBe(500);
    expect(niceStep(0, 5)).toBe(1);
  });

  it("covers every bar and the reference price, padded to whole steps", () => {
    const bars = [c(60, 23025, 23100, 22975, 23050), c(120, 23050, 23200, 23000, 23175)];
    const s = priceScale(bars, 5, 25, 23000)!;
    expect(s.lo).toBeLessThanOrEqual(22975);
    expect(s.hi).toBeGreaterThanOrEqual(23200);
    expect(s.lo % s.step).toBe(0);
    expect(s.hi % s.step).toBe(0);
    expect(gridLines(s)[0]).toBe(s.lo);
    expect(gridLines(s).at(-1)).toBe(s.hi);
    expect(priceScale([], 5)).toBeNull();
    const flat = priceScale([c(60, 100, 100, 100, 100)], 5, 25)!;
    expect(flat.hi).toBeGreaterThan(flat.lo);
  });

  it("randomised: the scale always contains the data and stays integer", () => {
    let seed = 9;
    const rnd = (n: number) => ((seed = (seed * 48271) % 2147483647), seed % n);
    for (let run = 0; run < 300; run++) {
      const tick = [1, 10, 25, 50, 100, 500][rnd(6)]!;
      const base = (rnd(100000) + 100) * tick;
      const bars = Array.from({ length: rnd(30) + 1 }, (_, i) => {
        const a = base + (rnd(41) - 20) * tick;
        const b = base + (rnd(41) - 20) * tick;
        return c(i * 60, a, Math.max(a, b), Math.min(a, b), b);
      });
      const s = priceScale(bars, 5, tick)!;
      for (const x of bars) expect(s.lo <= x.low && x.high <= s.hi).toBe(true);
      expect([s.lo, s.hi, s.step].every(Number.isSafeInteger)).toBe(true);
      expect(s.step % tick).toBe(0);
      expect(gridLines(s).length).toBeLessThanOrEqual(50);
    }
  });

  it("labels times in UTC", () => {
    expect(timeLabel(Date.UTC(2026, 11, 4, 9, 5) / 1000, "1m")).toBe("09:05");
    expect(timeLabel(Date.UTC(2026, 11, 4) / 1000, "1d")).toBe("4 Dec");
  });
});

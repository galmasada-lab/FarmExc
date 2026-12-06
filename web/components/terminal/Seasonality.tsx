"use client";

import { useState } from "react";
import { PRODUCTS } from "@/lib/products";
import { MONTHS, MONTH_NAMES, chartRange, describeMonth, formatVsAverage, fredURL, productOf, seasonalityFor } from "@/lib/seasonality";

const PLOT_H = 112; // px

/**
 * Typical monthly price pattern of the selected product from free public monthly prices (IMF via
 * FRED). Real-world reference data, kept visibly apart from FarmExc's simulated prices.
 */
export function Seasonality({ symbol, month }: { symbol: string | null; month: number }) {
  const code = symbol ? productOf(symbol) : null;
  const product = PRODUCTS.find((p) => p.code === code);
  const s = code ? seasonalityFor(code) : null;
  const [picked, setPicked] = useState<number | null>(null);
  const focus = picked ?? month;

  return (
    <section aria-labelledby="season-h" className="rounded-xl border border-line bg-surface" data-testid="seasonality">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
        <h2 id="season-h" className="text-sm font-semibold">
          Seasonal pattern
        </h2>
        <span className="rounded border border-line px-1.5 py-0.5 text-[11px] text-muted" data-testid="season-label">
          Real-world reference · not FarmExc prices
        </span>
      </div>
      {!product ? (
        <p className="px-4 py-4 text-sm text-muted">Loading…</p>
      ) : !s ? (
        <p className="px-4 py-4 text-sm text-muted" data-testid="season-none">
          No free public monthly price series is linked to {product.name.toLowerCase()} yet, so no seasonal pattern is shown.
        </p>
      ) : (
        <SeasonChart s={s} month={month} focus={focus} onPick={setPicked} productName={product.name} />
      )}
    </section>
  );
}

function SeasonChart({
  s,
  month,
  focus,
  onPick,
  productName,
}: {
  s: NonNullable<ReturnType<typeof seasonalityFor>>;
  month: number;
  focus: number;
  onPick: (m: number | null) => void;
  productName: string;
}) {
  const range = chartRange(s);
  // Pixel offset from the middle line for a value in basis points (positive = up).
  const px = (bp: number) => ((bp - 10000) / range) * (PLOT_H / 2);
  const rangeText = formatVsAverage(10000 + range).slice(1);

  return (
    <div className="px-4 pb-3 pt-2">
      <p className="text-sm" data-testid="season-sentence">
        {describeMonth(s, focus)}
      </p>
      <div className="mt-3 flex gap-2" aria-hidden="true">
        <div className="relative w-10 shrink-0 font-mono text-[10px] text-muted" style={{ height: PLOT_H }}>
          <span className="absolute right-0 top-0 -translate-y-1/2">+{rangeText}</span>
          <span className="absolute right-0 top-1/2 -translate-y-1/2">avg</span>
          <span className="absolute bottom-0 right-0 translate-y-1/2">−{rangeText}</span>
        </div>
        <div className="min-w-0 flex-1">
          <div className="relative grid grid-cols-12" style={{ height: PLOT_H }} data-testid="season-plot">
            <div className="absolute inset-x-0 top-1/2 border-t border-line" />
            <div className="absolute inset-x-0 top-0 border-t border-dashed border-line/60" />
            <div className="absolute inset-x-0 bottom-0 border-t border-dashed border-line/60" />
            {MONTHS.map((m, i) => {
              const med = px(s.median[i]!);
              const lo = px(s.low[i]!);
              const hi = px(s.high[i]!);
              const now = i === month;
              const on = i === focus;
              return (
                <div
                  key={m}
                  onPointerEnter={() => onPick(i)}
                  onPointerLeave={() => onPick(null)}
                  className={`relative h-full ${on ? "bg-raised" : ""}`}
                  data-month={i}
                >
                  {/* Middle half of years (quartiles). */}
                  <span
                    className="absolute left-1/2 w-px -translate-x-1/2 bg-muted/60"
                    style={{ top: PLOT_H / 2 - hi, height: Math.max(1, hi - lo) }}
                  />
                  {/* Median bar from the average line. */}
                  <span
                    className={`absolute left-1/2 w-[46%] max-w-4 -translate-x-1/2 rounded-sm ${now ? "bg-brand" : "bg-fg/45"}`}
                    style={{ top: PLOT_H / 2 - Math.max(med, 0), height: Math.max(1.5, Math.abs(med)) }}
                  />
                </div>
              );
            })}
          </div>
          <div className="mt-1 grid grid-cols-12 text-center font-mono text-[10px] text-muted">
            {MONTHS.map((m, i) => (
              <span key={m} className={i === month ? "font-semibold text-fg" : ""}>
                <span className="sm:hidden">{m[0]}</span>
                <span className="hidden sm:inline">{m}</span>
              </span>
            ))}
          </div>
        </div>
      </div>
      {/* A table ignores width:1px, so the visually hidden wrapper is a div. */}
      <div className="sr-only">
        <table>
          <caption>
            Typical price by month for {productName}, versus the yearly average, from {s.series.title} {s.series.firstYear}–
            {s.series.lastYear}
          </caption>
          <thead>
            <tr>
              <th scope="col">Month</th>
              <th scope="col">Median versus yearly average</th>
              <th scope="col">Middle half of years</th>
              <th scope="col">Years above average</th>
            </tr>
          </thead>
          <tbody>
            {MONTHS.map((m, i) => (
              <tr key={m}>
                <th scope="row">{MONTH_NAMES[i]}</th>
                <td>{formatVsAverage(s.median[i]!)}</td>
                <td>
                  {formatVsAverage(s.low[i]!)} to {formatVsAverage(s.high[i]!)}
                </td>
                <td>
                  {s.aboveAverage[i]} of {s.years}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="mt-3 text-xs text-muted" data-testid="season-source">
        Bars: median month versus that year&apos;s average; thin lines: middle half of years; highlighted: this month. Source:{" "}
        <a className="underline hover:text-fg" href={fredURL(s.series.id)} target="_blank" rel="noopener noreferrer">
          {s.series.title}
        </a>{" "}
        ({s.series.units}), IMF Primary Commodity Prices via FRED, monthly {s.series.firstYear}–{s.series.lastYear}.
        {s.proxy ? ` ${s.proxy}.` : ""} Past patterns do not predict prices, and FarmExc&apos;s simulated market does not follow them.
      </p>
    </div>
  );
}

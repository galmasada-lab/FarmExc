"use client";

import { useEffect, useId, useMemo, useState } from "react";
import { formatMoney, getFx, type FxRates } from "@/lib/fx";
import type { OfficialSeries } from "@/lib/official";
import type { PWords } from "@/lib/productsI18n";
import { compareRows, LEVELS, type Level } from "@/lib/priceCompare";

const field = "rounded-md border border-line bg-bg px-2 py-1 text-sm text-fg";

/** Official prices of one product across countries, per kilo in one currency, level by level. */
export function PriceCompare({ series, lang, p }: { series: OfficialSeries[]; lang: string; p: PWords }) {
  const [fx, setFx] = useState<FxRates | null>(null);
  const [cur, setCur] = useState("USD");
  const id = useId();
  useEffect(() => {
    getFx()
      .then(setFx)
      .catch(() => setFx(null));
  }, []);
  const rows = useMemo(() => compareRows(series, cur, fx), [series, cur, fx]);
  const levelName: Record<Level, string> = { producer: p.pLvlProducer, wholesale: p.pLvlWholesale, retail: p.pLvlRetail, other: p.pLvlOther };
  const shown = LEVELS.filter((l) => rows[l].length > 0);
  const countries = new Set(shown.flatMap((l) => rows[l].map((r) => r.series.country)));
  const currencies = [...new Set(["USD", "EUR", ...Object.keys(fx?.rates ?? {})])].sort();
  return (
    <section className="space-y-3 rounded-xl border border-line bg-surface p-4" aria-labelledby={`${id}-h`} data-testid="p-compare">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id={`${id}-h`} className="text-lg font-semibold">
          {p.pCmp}
        </h2>
        <span className="text-sm">
          <label htmlFor={`${id}-c`}>{p.pCmpIn}</label>{" "}
          <select id={`${id}-c`} className={field} value={cur} onChange={(e) => setCur(e.target.value)}>
            {currencies.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
        </span>
      </div>
      {countries.size < 2 ? (
        <p className="text-sm">{p.pCmpNone}</p>
      ) : (
        shown.map((l) => (
          <div key={l} className="overflow-x-auto">
            <table className="w-full text-sm" data-testid={`p-compare-${l}`}>
              <caption className="py-1 text-start font-semibold">{levelName[l]}</caption>
              <thead className="text-start text-muted">
                <tr>
                  <th className="py-1 pe-3 text-start font-medium" scope="col">
                    <span className="sr-only">{levelName[l]}</span>
                  </th>
                  <th className="py-1 pe-3 text-end font-medium" scope="col">
                    {p.pCmpPerKg} ({cur})
                  </th>
                  <th className="py-1 pe-3 text-end font-medium" scope="col">
                    {p.pCmpPublished}
                  </th>
                  <th className="py-1 text-end font-medium" scope="col">
                    <span aria-hidden="true">📅</span>
                    <span className="sr-only">date</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows[l].map((r) => (
                  <tr key={`${r.series.source}|${r.series.country}|${r.series.market}|${r.series.item}|${r.series.stage}|${r.series.unit}`} className="border-t border-line">
                    <th scope="row" className="py-1 pe-3 text-start font-normal">
                      {r.series.country}
                      {r.series.market ? `, ${r.series.market}` : ""}
                      <span className="block text-xs text-muted">{r.series.attribution}</span>
                    </th>
                    <td className="py-1 pe-3 text-end font-mono">{r.minorPerKg === null ? "—" : formatMoney(r.minorPerKg, cur, lang)}</td>
                    <td className="py-1 pe-3 text-end font-mono text-muted">{formatMoney(r.localMinorPerKg, r.series.currency!.toUpperCase(), lang)}</td>
                    <td className="py-1 text-end text-xs text-muted">{r.series.latest.period}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))
      )}
      <p className="text-xs text-muted">
        {p.pCmpNote}
        {fx?.attributions?.length ? ` (${fx.attributions.join("; ")})` : ""}
      </p>
    </section>
  );
}

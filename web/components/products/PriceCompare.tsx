"use client";

import { useEffect, useId, useMemo, useState } from "react";
import { formatMoney, getFx, type FxRates } from "@/lib/fx";
import type { OfficialSeries } from "@/lib/official";
import type { PWords } from "@/lib/productsI18n";
import { compareRows, LEVELS, type CompareRow, type Level } from "@/lib/priceCompare";
import type { VatKind } from "@/lib/vat";

const field = "rounded-md border border-line bg-bg px-2 py-1 text-sm text-fg";

/** Official prices of one product across countries, per kilo in one currency, level by level. */
export function PriceCompare({ series, lang, p, kind }: { series: OfficialSeries[]; lang: string; p: PWords; kind: VatKind | null }) {
  const [fx, setFx] = useState<FxRates | null>(null);
  const [cur, setCur] = useState("USD");
  // Without VAT by default when the product has a kind, so every country is on one basis.
  const [net, setNet] = useState(kind !== null);
  const id = useId();
  useEffect(() => {
    getFx()
      .then(setFx)
      .catch(() => setFx(null));
  }, []);
  const rows = useMemo(() => compareRows(series, cur, fx, { kind, net }), [series, cur, fx, kind, net]);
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
        <span className="flex flex-wrap items-center gap-3 text-sm">
          {kind !== null && (
            <label className="inline-flex items-center gap-1">
              <input type="checkbox" checked={net} onChange={(e) => setNet(e.target.checked)} data-testid="p-compare-net" />
              {p.pCmpNet}
            </label>
          )}
          <span>
          <label htmlFor={`${id}-c`}>{p.pCmpIn}</label>{" "}
          <select id={`${id}-c`} className={field} value={cur} onChange={(e) => setCur(e.target.value)}>
            {currencies.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
          </span>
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
                    {p.pCmpPerKg} ({cur}){net ? ` ${p.pCmpNoVat}` : ""}
                  </th>
                  <th className="py-1 pe-3 text-end font-medium" scope="col">
                    {p.pCmpPublished}
                  </th>
                  <th className="py-1 pe-3 text-end font-medium" scope="col">
                    {p.pCmpVat}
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
                    <td className="py-1 pe-3 text-end font-mono">
                      {r.minorPerKg === null ? "—" : `${net && r.vat.included && r.vat.rate > 0 ? "≈ " : ""}${formatMoney(r.minorPerKg, cur, lang)}`}
                    </td>
                    <td className="py-1 pe-3 text-end font-mono text-muted">{formatMoney(r.localMinorPerKg, r.series.currency!.toUpperCase(), lang)}</td>
                    <td className="py-1 pe-3 text-end text-xs text-muted" data-testid="p-compare-vat">
                      {vatCell(r, p)}
                    </td>
                    <td className="py-1 text-end text-xs text-muted">{r.series.latest.period}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))
      )}
      <p className="text-xs text-muted">
        {net ? p.pCmpNetNote : p.pCmpNote}{" "}
        <a href="/taxes/" className="underline">
          {p.pCmpVatLink}
        </a>
        {fx?.attributions?.length ? ` (${fx.attributions.join("; ")})` : ""}
      </p>
    </section>
  );
}

/** What the VAT column says: the rate the published price holds (and that was taken out), "net" when
 * the price is already without VAT, or "?" when the country is not in the table yet. */
function vatCell(r: CompareRow, p: PWords): string {
  const v = r.vat;
  if (!v.known) return "?";
  const low = v.confidence === "l" ? " *" : "";
  if (!v.included) return `${p.pCmpVatNet}${low}`;
  if (v.rate === 0) return `0%${low}`;
  return `${p.pCmpVatIncl.replace("{r}", String(v.rate))}${low}`;
}

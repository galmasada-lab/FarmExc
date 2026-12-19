"use client";

import { useEffect, useState } from "react";
import { countryName } from "@/lib/compliance";
import { fill } from "@/lib/regionsI18n";
import { word } from "@/lib/rescueI18n";
import { formatPerKg, formatTonnes, getInsight, permillePct, type Insight, type Ref, type Verdict } from "@/lib/rescue";
import { useRescueWords } from "./lang";

const VERDICT_TONE: Record<Verdict, string> = {
  viable: "border-up text-up",
  marginal: "border-sim bg-sim text-sim-fg",
  not_viable: "border-down text-down",
};

export function VerdictBadge({ v }: { v: Verdict }) {
  const { w } = useRescueWords();
  return (
    <span className={`whitespace-nowrap rounded-full border px-2 py-0.5 text-xs ${VERDICT_TONE[v]}`} data-testid="verdict" data-verdict={v}>
      {word(w, `v_${v}`)}
    </span>
  );
}

const usd = (cents?: number) => (cents === undefined ? "–" : formatPerKg(cents));

/** One deduplicated list of references, each with its publisher, dataset, year and link. */
function Sources({ refs }: { refs: Ref[] }) {
  const { w } = useRescueWords();
  const seen = new Map<string, Ref>();
  for (const r of refs) seen.set(`${r.source}|${r.dataset}|${r.year}`, r);
  const list = [...seen.values()].sort((a, b) => (a.dataset ?? "").localeCompare(b.dataset ?? "") || (b.year ?? 0) - (a.year ?? 0));
  if (list.length === 0) return null;
  return (
    <div className="mt-3" data-testid="mc-sources">
      <h4 className="text-xs font-semibold">{w.sources}</h4>
      <ul className="mt-1 space-y-0.5 text-xs text-muted">
        {list.map((r) => (
          <li key={`${r.source}|${r.dataset}|${r.year}`}>
            {r.url ? (
              <a href={r.url} className="underline underline-offset-2 hover:no-underline" rel="noopener noreferrer" target="_blank">
                {r.source}
                {r.dataset ? `, ${r.dataset}` : ""}
              </a>
            ) : (
              <>
                {r.source}
                {r.dataset ? `, ${r.dataset}` : ""}
              </>
            )}
            {r.year ? ` · ${r.year}` : ""}
            {r.licence ? ` · ${r.licence}` : ""}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** The market check of a live lot: reference history, demand markets, shipping and processing. */
export function MarketCheck({ lotId }: { lotId: string }) {
  const { w, dir, lang } = useRescueWords();
  const [ins, setIns] = useState<Insight | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ac = new AbortController();
    getInsight(lotId, ac.signal).then(setIns, (e) => !ac.signal.aborted && setError(e instanceof Error ? e.message : w.mcNone));
    return () => ac.abort();
  }, [lotId, w.mcNone]);

  if (error) return <p className="mt-2 text-sm">{error}</p>;
  if (!ins)
    return (
      <p className="mt-2 text-sm text-muted" aria-busy="true">
        {w.loading}
      </p>
    );
  const o = ins.origin;
  const years = o?.years.slice(-6) ?? [];
  const refs = [...(o?.refs ?? []), ...ins.markets.flatMap((m) => m.refs)];
  return (
    <div dir={dir} lang={lang} className="mt-3 rounded-lg border border-dashed border-line bg-bg p-3" data-testid="market-check" data-kind="reference">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-semibold">{w.mcTitle}</h3>
        <span className="rounded-full border border-line px-2 py-0.5 text-xs text-muted">{w.refBadge}</span>
      </div>
      <p className="mt-1 text-xs text-muted">{w.mcRef}</p>
      {ins.problem && !o && <p className="mt-2 text-sm text-muted">{w.mcNone}</p>}

      {o && years.length > 0 && (
        <section className="mt-3" aria-label={fill(w.lossTitle, { c: countryName(o.country) })} data-testid="mc-history">
          <h4 className="text-xs font-semibold">{fill(w.lossTitle, { c: countryName(o.country) })}</h4>
          <div className="mt-1 overflow-x-auto">
            <table className="w-full min-w-[28rem] text-xs">
              <thead>
                <tr className="text-start text-muted">
                  {[w.year, w.production, w.loss, w.lossPct, w.processed, w.exports].map((h) => (
                    <th key={h} scope="col" className="py-1 pe-3 text-end font-medium first:text-start">
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-line font-mono">
                {years.map((y) => (
                  <tr key={y.year}>
                    <td className="py-1 pe-3">{y.year}</td>
                    <td className="py-1 pe-3 text-end">{y.productionT === undefined ? "–" : formatTonnes(y.productionT)}</td>
                    <td className="py-1 pe-3 text-end">{y.lossT === undefined ? "–" : formatTonnes(y.lossT)}</td>
                    <td className="py-1 pe-3 text-end">{y.lossPermille === undefined ? "–" : permillePct(y.lossPermille)}</td>
                    <td className="py-1 pe-3 text-end">{y.processedT === undefined ? "–" : formatTonnes(y.processedT)}</td>
                    <td className="py-1 pe-3 text-end">{y.exportsT === undefined ? "–" : formatTonnes(y.exportsT)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <ul className="mt-2 space-y-0.5 text-xs">
            {o.lossAvgT > 0 && (
              <li>
                {fill(w.lossAvg, {
                  t: formatTonnes(o.lossAvgT),
                  p: o.lossAvgPermille === undefined ? "–" : permillePct(o.lossAvgPermille),
                })}
              </li>
            )}
            <li data-testid="mc-recurring">{o.recurring ? w.recurring : w.notRecurring}</li>
            {o.trend && (
              <li>
                {fill(w.trend, {
                  x: word(w, `trend_${o.trend}`),
                  p: `${o.trendPermille >= 0 ? "+" : "−"}${permillePct(Math.abs(o.trendPermille))}`,
                })}
              </li>
            )}
            {o.priceCentsPerT !== undefined && (
              <li>
                {fill(w.originPrice, {
                  p: formatPerKg(o.priceCentsPerT),
                  y: o.priceYear ?? "",
                })}
              </li>
            )}
          </ul>
        </section>
      )}

      {ins.markets.length > 0 && (
        <section className="mt-4" aria-label={w.mkTitle} data-testid="mc-markets">
          <h4 className="text-xs font-semibold">{w.mkTitle}</h4>
          <p className="text-xs text-muted">{w.mkNote}</p>
          <div className="mt-1 overflow-x-auto">
            <table className="w-full min-w-[44rem] text-xs">
              <thead>
                <tr className="text-muted">
                  {[w.market, w.imports, w.share, w.destPrice, w.gross, w.transit, w.freight, w.net, w.verdict].map((h, i) => (
                    <th key={h} scope="col" className={`py-1 pe-3 font-medium ${i === 0 ? "text-start" : "text-end"}`}>
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {ins.markets.map((m) => (
                  <tr key={m.country} data-testid="mc-market">
                    <td className="py-1.5 pe-3">
                      {countryName(m.country)}
                      {m.reasons.length > 0 && <span className="block text-muted">{m.reasons.map((r) => word(w, `r_${r}`)).join(" · ")}</span>}
                    </td>
                    <td className="py-1.5 pe-3 text-end font-mono">
                      {formatTonnes(m.importsT)} <span className="text-muted">{m.year}</span>
                    </td>
                    <td className="py-1.5 pe-3 text-end font-mono">{m.importBps === undefined ? "–" : `${Math.round(m.importBps / 100)}%`}</td>
                    <td className="py-1.5 pe-3 text-end font-mono">
                      {usd(m.destPriceCentsPerT)} {m.destPriceYear ? <span className="text-muted">{m.destPriceYear}</span> : null}
                    </td>
                    <td className={`py-1.5 pe-3 text-end font-mono ${(m.grossCentsPerT ?? 0) < 0 ? "text-down" : ""}`}>{usd(m.grossCentsPerT)}</td>
                    <td className="py-1.5 pe-3 text-end font-mono">
                      {m.transitBasis === "unknown" ? "–" : fill(w.u_d, { n: m.transitDays })}
                      <span className="block text-muted">{word(w, `b_${m.transitBasis}`)}</span>
                    </td>
                    <td className="py-1.5 pe-3 text-end font-mono">{usd(m.freightCentsPerT)}</td>
                    <td className={`py-1.5 pe-3 text-end font-mono ${(m.netCentsPerT ?? 0) < 0 ? "text-down" : ""}`}>{usd(m.netCentsPerT)}</td>
                    <td className="py-1.5 text-end">
                      <VerdictBadge v={m.verdict} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {ins.processing.length > 0 && (
        <section className="mt-4" aria-label={w.procTitle} data-testid="mc-processing">
          <h4 className="text-xs font-semibold">{w.procTitle}</h4>
          <p className="text-xs text-muted">{w.procNote}</p>
          <ul className="mt-1 grid gap-1.5 sm:grid-cols-2">
            {ins.processing.map((p) => (
              <li key={`${p.kind}:${p.pathway}`} className="rounded-md border border-line px-2 py-1.5 text-xs" data-testid="mc-path">
                <span className="font-medium">{word(w, `sh_${p.shelfAfter}`)}</span>
                <span className="text-muted"> · {p.pathway.replaceAll("_", " ")}</span>
                <span className="block text-muted">
                  {fill(w.yieldOf, {
                    p: `${Math.round(p.yieldPermille / 10)}%`,
                  })}{" "}
                  · {p.fitsNow ? w.fitsNow : w.tooLate} · {fill(w.buyers, { n: p.destinations })}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <Sources refs={refs} />
      <details className="mt-2 text-xs text-muted">
        <summary className="cursor-pointer">{w.method}</summary>
        <ul className="mt-1 list-disc space-y-0.5 ps-4" lang="en" dir="ltr">
          {ins.method.map((m) => (
            <li key={m}>{m}</li>
          ))}
        </ul>
      </details>
    </div>
  );
}

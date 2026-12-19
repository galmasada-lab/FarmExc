"use client";

import { useEffect, useState } from "react";
import {
  changeLabel,
  changePermille,
  getOfficialCountries,
  getOfficialHistory,
  getOfficialLatest,
  hundredths,
  seriesKey,
  unitLabel,
  type CountryCover,
  type OfficialPoint,
  type OfficialSeries,
} from "@/lib/official";
import { biggestMoves, countryName, yearChangePermille } from "@/lib/regions";
import type { Words } from "@/lib/regionsI18n";
import { IndexChart } from "./IndexChart";
import { LangPicker, useLang } from "./LangPicker";

const GROUPS = ["cereals", "vegetable_oil", "milk", "meat", "sugar"] as const;

interface Data {
  fao: OfficialSeries[];
  world: OfficialSeries[];
  local: OfficialSeries[];
  countries: CountryCover[];
}

/** The world food price picture: FAO index, World Bank world prices and WFP local prices. */
export function FoodIndex() {
  const { lang, dir, w, setLang } = useLang();
  const [data, setData] = useState<Data | null>(null);
  const [error, setError] = useState(false);
  const [history, setHistory] = useState<OfficialPoint[] | null>(null);

  useEffect(() => {
    Promise.all([
      getOfficialLatest({ source: "fao-ffpi" }, 20),
      getOfficialLatest({ source: "worldbank-pink" }, 120),
      getOfficialLatest({ source: "wfp" }, 500),
      getOfficialCountries().catch(() => [] as CountryCover[]),
    ])
      .then(([fao, world, local, countries]) => {
        setData({ fao, world: world.filter((s) => s.commodity !== "fertilizer"), local, countries });
        const head = fao.find((s) => s.commodity === "food_index");
        if (head) {
          getOfficialHistory(head)
            .then(setHistory)
            .catch(() => setHistory([]));
        } else setHistory([]);
      })
      .catch(() => setError(true));
  }, []);

  const head = data?.fao.find((s) => s.commodity === "food_index");
  const groups = GROUPS.map((g) => data?.fao.find((s) => s.commodity === g)).filter((s): s is OfficialSeries => !!s);
  const moves = biggestMoves(data?.local ?? []);
  const wfpCountries = (data?.countries ?? []).filter((c) => c.sources.includes("wfp") && c.country !== "WLD");
  const credits = Array.from(new Set([...(data?.fao ?? []), ...(data?.world ?? []), ...(data?.local ?? [])].map((s) => s.attribution).filter(Boolean)));

  return (
    <div lang={lang} dir={dir} className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="max-w-3xl">
          <h1 className="font-display text-3xl font-bold tracking-tight sm:text-4xl">{w.fiTitle}</h1>
          <p className="mt-3 text-muted">{w.fiIntro}</p>
          <p className="mt-2 text-sm text-muted">{w.published}</p>
        </div>
        <LangPicker lang={lang} setLang={setLang} label={w.language} />
      </div>

      {error ? (
        <p className="rounded-lg border border-line bg-surface p-4 text-sm" data-testid="fi-error">
          {w.unavailable}
        </p>
      ) : !data ? (
        <p className="text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : !head && data.world.length === 0 && data.local.length === 0 ? (
        <p className="rounded-lg border border-line bg-surface p-4 text-sm" data-testid="fi-empty">
          {w.notYet}
        </p>
      ) : (
        <>
          {head && (
            <section className="grid gap-4 lg:grid-cols-3 [&>*]:min-w-0" aria-labelledby="fi-head-h">
              <div className="rounded-xl border border-line bg-ink p-5 text-ink-fg" data-testid="fi-headline">
                <h2 id="fi-head-h" className="text-sm font-medium text-ink-muted">
                  {w.fiHeadline}
                </h2>
                <p className="mt-2 font-display text-5xl font-bold tabular-nums" dir="ltr">
                  {hundredths(head.latest.value)}
                </p>
                <p className="mt-1 text-xs text-ink-muted">
                  {head.latest.period.slice(0, 7)} · {w.fiBase}
                </p>
                <dl className="mt-4 grid grid-cols-2 gap-3 text-sm">
                  <Delta label={w.fiMonth} pm={changePermille(head)} ink />
                  <Delta label={w.fiYear} pm={history ? yearChangePermille(history) : null} ink />
                </dl>
              </div>
              <div className="rounded-xl border border-line bg-surface p-4 lg:col-span-2">
                <h2 className="text-sm font-semibold">{w.fiChart}</h2>
                {!history ? (
                  <p className="mt-2 text-sm text-muted" aria-busy="true">
                    {w.loading}
                  </p>
                ) : (
                  <IndexChart points={history} label={`${w.fiHeadline}, ${history[0]?.period.slice(0, 4) ?? ""}–${history[history.length - 1]?.period.slice(0, 4) ?? ""}`} />
                )}
              </div>
            </section>
          )}

          {groups.length > 0 && (
            <section aria-labelledby="fi-groups-h">
              <h2 id="fi-groups-h" className="text-lg font-semibold">
                {w.fiGroups}
              </h2>
              <ul className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5" data-testid="fi-groups">
                {groups.map((g) => {
                  const pm = changePermille(g);
                  return (
                    <li key={g.commodity} className="rounded-xl border border-line bg-surface p-3">
                      <p className="text-sm text-muted">{w[`g_${g.commodity}` as keyof Words]}</p>
                      <p className="mt-1 font-mono text-2xl font-semibold tabular-nums" dir="ltr">
                        {hundredths(g.latest.value)}
                      </p>
                      <p className={`text-sm font-mono tabular-nums ${tone(pm)}`} dir="ltr">
                        {changeLabel(pm)}
                      </p>
                    </li>
                  );
                })}
              </ul>
            </section>
          )}

          {data.world.length > 0 && (
            <section className="min-w-0 rounded-xl border border-line bg-surface p-4" aria-labelledby="fi-world-h">
              <h2 id="fi-world-h" className="text-lg font-semibold">
                {w.fiWorld}
              </h2>
              <p className="text-sm text-muted">{w.fiWorldIntro}</p>
              <SeriesTable rows={data.world} w={w} lang={lang} testid="fi-world" label={w.fiWorld} />
            </section>
          )}

          {(data.local.length > 0 || wfpCountries.length > 0) && (
            <section className="space-y-4 rounded-xl border border-line bg-surface p-4" aria-labelledby="fi-local-h">
              <div>
                <h2 id="fi-local-h" className="text-lg font-semibold">
                  {w.fiLocal}
                </h2>
                <p className="text-sm text-muted">{w.fiLocalIntro}</p>
              </div>
              {wfpCountries.length > 0 && (
                <div>
                  <h3 className="text-sm font-semibold">{w.fiCountries}</h3>
                  <ul className="mt-2 flex flex-wrap gap-2" data-testid="fi-countries">
                    {wfpCountries.map((c) => (
                      <li key={c.country}>
                        <a href={`/countries/?c=${c.country}`} className="inline-block rounded-full border border-line px-3 py-1 text-sm hover:bg-raised">
                          {countryName(c.country, lang)} <span className="text-xs text-muted">({c.series})</span>
                        </a>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {moves.rises.length > 0 && (
                <div>
                  <h3 className="text-sm font-semibold">{w.fiRises}</h3>
                  <SeriesTable rows={moves.rises} w={w} lang={lang} testid="fi-rises" label={w.fiRises} where />
                </div>
              )}
              {moves.falls.length > 0 && (
                <div>
                  <h3 className="text-sm font-semibold">{w.fiFalls}</h3>
                  <SeriesTable rows={moves.falls} w={w} lang={lang} testid="fi-falls" label={w.fiFalls} where />
                </div>
              )}
            </section>
          )}

          {credits.length > 0 && (
            <section aria-labelledby="fi-src-h" className="text-xs text-muted" data-testid="fi-sources">
              <h2 id="fi-src-h" className="font-semibold">
                {w.sources}
              </h2>
              <ul className="mt-1 space-y-0.5">
                {credits.map((c) => (
                  <li key={c}>{c}</li>
                ))}
              </ul>
            </section>
          )}
        </>
      )}
    </div>
  );
}

export const tone = (pm: number | null) => (pm !== null && pm < 0 ? "text-down" : pm !== null && pm > 0 ? "text-up" : "");

function Delta({ label, pm, ink }: { label: string; pm: number | null; ink?: boolean }) {
  const t = ink ? (pm !== null && pm < 0 ? "text-ink-down" : pm !== null && pm > 0 ? "text-ink-up" : "") : tone(pm);
  return (
    <div>
      <dt className={ink ? "text-ink-muted" : "text-muted"}>{label}</dt>
      <dd className={`font-mono text-lg font-semibold tabular-nums ${t}`} dir="ltr">
        {pm === null ? "–" : changeLabel(pm)}
      </dd>
    </div>
  );
}

/** Latest figures of a list of series; with `where`, the country (linked) and market. */
export function SeriesTable({
  rows,
  w,
  lang,
  testid,
  label,
  where,
  market,
  names,
}: {
  rows: OfficialSeries[];
  w: Words;
  lang: string;
  testid: string;
  label: string;
  where?: boolean;
  market?: boolean;
  /** Product names in the reader's language by FAOSTAT code; prices named in another language show this first. */
  names?: Record<number, string>;
}) {
  return (
    <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label={`${label} (${w.item})`}>
      <table className="w-full min-w-[36rem] text-sm" data-testid={testid}>
        <thead className="text-start text-xs text-muted">
          <tr>
            {(where || market) && <th className="py-1 pe-3 text-start font-medium">{w.where}</th>}
            <th className="py-1 pe-3 text-start font-medium">{w.item}</th>
            <th className="py-1 pe-3 text-end font-medium">{w.latest}</th>
            <th className="py-1 pe-3 text-end font-medium">{w.change}</th>
            <th className="py-1 text-start font-medium">{w.date}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((s) => {
            const pm = changePermille(s);
            return (
              <tr key={seriesKey(s)} className="border-t border-line align-top">
                {where && (
                  <td className="py-1.5 pe-3">
                    <a href={`/countries/?c=${s.country}`} className="underline underline-offset-2 hover:no-underline">
                      {countryName(s.country, lang)}
                    </a>
                    {s.market ? <span className="text-muted"> · {s.market}</span> : null}
                  </td>
                )}
                {market && !where && <td className="py-1.5 pe-3">{s.market || (s.source === "fao-ffpi" || s.source === "worldbank-pink" ? countryName("WLD", lang) : countryName(s.country, lang))}</td>}
                <td className="py-1.5 pe-3">
                  {s.fao && (names?.[s.fao] ?? s.name) ? (
                    <>
                      {names?.[s.fao] ?? s.name}
                      <span className="block text-xs text-muted" lang="und" dir="auto" data-testid="original-name">
                        {s.item}
                      </span>
                    </>
                  ) : (
                    s.item
                  )}
                  {s.stage && s.stage !== "world" ? <span className="text-muted"> · {s.stage}</span> : null}
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {hundredths(s.latest.value)} <span className="text-xs text-muted">{unitLabel(s)}</span>
                </td>
                <td className={`py-1.5 pe-3 text-end font-mono tabular-nums ${tone(pm)}`} dir="ltr">
                  {changeLabel(pm)}
                </td>
                <td className="whitespace-nowrap py-1.5">{s.latest.period}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

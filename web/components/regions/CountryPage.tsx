"use client";

import { useEffect, useMemo, useState } from "react";
import { getWeather, mergedForecast, rainShare, deci, type WeatherReport } from "@/lib/agdata";
import { getCountryOrgs, type CountryOrg } from "@/lib/farmer";
import { frontContract, todayUTC } from "@/lib/market";
import { formatCents } from "@/lib/money";
import {
  commodityLabel,
  getOfficialCountries,
  getOfficialDaily,
  getOfficialLatest,
  SOURCE_SHORT,
  type CountryCover,
  type DailyCoverage,
  type OfficialSeries,
} from "@/lib/official";
import { PRODUCTS } from "@/lib/products";
import { byCommodity, countryName, countryParam, FARM_POINTS, productsFor } from "@/lib/regions";
import { fill, type Words } from "@/lib/regionsI18n";
import { getFeed, type FeedItem } from "@/lib/rescue";
import { COUNTRIES } from "@/lib/countries";
import { useInstruments } from "@/lib/useInstruments";
import type { ItemRef } from "@/lib/catalogue";
import { compact, getFAOCountryItems, type FAOCountryItem } from "@/lib/fao";
import type { Lang } from "@/lib/guide";
import { PWORDS } from "@/lib/productsI18n";
import { SeriesTable } from "./FoodIndex";
import { LangPicker, useLang } from "./LangPicker";

type Load<T> = T | null | "error";

/** /countries/ lists countries; /countries/?c=KE is one country's market page. */
export function Countries({ catalogue = [] }: { catalogue?: ItemRef[] }) {
  const { lang, dir, w, setLang } = useLang();
  const [code, setCode] = useState<string | null>(null);
  useEffect(() => setCode(countryParam(new URLSearchParams(window.location.search).get("c"))), []);

  return (
    <div lang={lang} dir={dir} className="space-y-6">
      {code === null ? (
        <p className="text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : code ? (
        <Country code={code} lang={lang} w={w} catalogue={catalogue} picker={<LangPicker lang={lang} setLang={setLang} label={w.language} />} />
      ) : (
        <CountryIndex lang={lang} w={w} picker={<LangPicker lang={lang} setLang={setLang} label={w.language} />} />
      )}
    </div>
  );
}

function CountryPicker({ lang, w, current = "" }: { lang: string; w: Words; current?: string }) {
  const sorted = useMemo(() => COUNTRIES.map(([c]) => [c, countryName(c, lang)] as const).sort((a, b) => a[1].localeCompare(b[1], lang)), [lang]);
  return (
    <form action="/countries/" method="get" className="flex flex-wrap items-center gap-2" data-testid="country-form">
      <label htmlFor="country-pick" className="text-sm font-medium">
        {w.cPick}
      </label>
      <select id="country-pick" name="c" defaultValue={current} key={`${lang}-${current}`} className="rounded-md border border-line bg-bg px-2 py-1.5 text-sm">
        <option value="" disabled>
          …
        </option>
        {sorted.map(([c, n]) => (
          <option key={c} value={c}>
            {n}
          </option>
        ))}
      </select>
      <button type="submit" className="rounded-md bg-brand px-3 py-1.5 text-sm font-semibold text-brand-fg hover:opacity-90">
        →
        <span className="sr-only">{w.cPick}</span>
      </button>
    </form>
  );
}

function CountryIndex({ lang, w, picker }: { lang: string; w: Words; picker: React.ReactNode }) {
  const [cover, setCover] = useState<Load<CountryCover[]>>(null);
  const [daily, setDaily] = useState<DailyCoverage | null>(null);
  useEffect(() => {
    getOfficialCountries()
      .then((cs) => setCover(cs.filter((c) => c.country !== "WLD")))
      .catch(() => setCover("error"));
    getOfficialDaily()
      .then(setDaily)
      .catch(() => setDaily(null));
  }, []);
  const dailySet = new Set(daily?.countries.map((c) => c.country) ?? []);
  return (
    <>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="max-w-3xl">
          <h1 className="font-display text-3xl font-bold tracking-tight sm:text-4xl">{w.cTitle}</h1>
          <p className="mt-3 text-muted">{w.cIntro}</p>
        </div>
        {picker}
      </div>
      <CountryPicker lang={lang} w={w} />
      {daily && daily.countries.length > 0 && (
        <section aria-labelledby="ci-daily-h" className="rounded-xl border border-line bg-surface p-4" data-testid="ci-daily">
          <h2 id="ci-daily-h" className="text-lg font-semibold">
            {w.cDailyAll}
          </h2>
          <p className="mt-1 text-sm text-muted">
            {fill(w.cDailyCount, {
              n: daily.countries.length,
              p: daily.products,
            })}
          </p>
          <ul className="mt-3 flex flex-wrap gap-2">
            {daily.countries.map((c) => (
              <li key={c.country}>
                <a href={`/countries/?c=${c.country}`} className="inline-block rounded-full border border-line px-3 py-1 text-sm hover:bg-raised">
                  {countryName(c.country, lang)} <span className="text-xs text-muted">· {c.products}</span>
                </a>
              </li>
            ))}
          </ul>
        </section>
      )}
      <section aria-labelledby="ci-data-h" className="rounded-xl border border-line bg-surface p-4">
        <h2 id="ci-data-h" className="text-lg font-semibold">
          {w.cWithData}
        </h2>
        {cover === null ? (
          <p className="mt-2 text-sm text-muted" aria-busy="true">
            {w.loading}
          </p>
        ) : cover === "error" ? (
          <p className="mt-2 text-sm">{w.unavailable}</p>
        ) : cover.length === 0 ? (
          <p className="mt-2 text-sm">{w.notYet}</p>
        ) : (
          <ul className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4" data-testid="ci-list">
            {cover.map((c) => (
              <li key={c.country}>
                <a href={`/countries/?c=${c.country}`} className="block rounded-lg border border-line p-3 hover:bg-raised">
                  <span className="font-semibold">{countryName(c.country, lang)}</span>
                  {dailySet.has(c.country) && <span className="ms-2 rounded bg-raised px-1.5 py-0.5 text-xs font-medium">{w.cDailyTag}</span>}
                  <span className="block text-xs text-muted">
                    {c.series} {w.fiSeries} · {c.sources.map((s) => SOURCE_SHORT[s] ?? s).join(", ")} · {c.latest}
                  </span>
                </a>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}

function Country({ code, lang, w, picker, catalogue }: { code: string; lang: string; w: Words; picker: React.ReactNode; catalogue: ItemRef[] }) {
  const [official, setOfficial] = useState<Load<OfficialSeries[]>>(null);
  const [daily, setDaily] = useState<OfficialSeries[]>([]);
  const [weather, setWeather] = useState<Load<WeatherReport>>(null);
  const [lots, setLots] = useState<Load<FeedItem[]>>(null);
  const [orgs, setOrgs] = useState<Load<CountryOrg[]>>(null);
  const market = useInstruments();
  const point = FARM_POINTS[code];

  useEffect(() => {
    getOfficialLatest({ country: code }, 300)
      .then((all) => setOfficial(all.filter((x) => x.freq !== "D" || !x.fao)))
      .catch(() => setOfficial("error"));
    getOfficialLatest({ country: code, freq: "D" }, 500)
      .then((d) => setDaily(d.filter((x) => x.fao)))
      .catch(() => setDaily([]));
    getFeed()
      .then((f) => setLots(f.filter((l) => l.country === code)))
      .catch(() => setLots("error"));
    getCountryOrgs(code)
      .then(setOrgs)
      .catch(() => setOrgs("error"));
    if (point) {
      getWeather(point.lat, point.lon)
        .then(setWeather)
        .catch(() => setWeather("error"));
    }
  }, [code, point]);

  const groups = Array.isArray(official) ? byCommodity(official) : [];
  const products = productsFor([...groups.map((g) => g.commodity), ...(Array.isArray(lots) ? lots.map((l) => l.product) : [])]);
  const today = todayUTC();
  const name = countryName(code, lang);

  return (
    <>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="max-w-3xl">
          <p className="text-sm">
            <a href="/countries/" className="text-muted underline underline-offset-2 hover:no-underline">
              {w.cAll}
            </a>
          </p>
          <h1 className="mt-1 font-display text-3xl font-bold tracking-tight sm:text-4xl" data-testid="country-name">
            {name}
          </h1>
          <p className="mt-2 text-sm text-muted">{w.published}</p>
        </div>
        {picker}
      </div>
      <CountryPicker lang={lang} w={w} current={code} />

      <div className="grid gap-6 lg:grid-cols-3 [&>*]:min-w-0">
        <div className="space-y-6 lg:col-span-2">
          {daily.length > 0 && <DailyPrices code={code} rows={daily} lang={lang} w={w} catalogue={catalogue} />}
          <section className="space-y-3 rounded-xl border border-line bg-surface p-4" aria-labelledby="c-off-h" data-testid="c-official">
            <h2 id="c-off-h" className="text-lg font-semibold">
              {w.cOfficial}
            </h2>
            {official === null ? (
              <p className="text-sm text-muted" aria-busy="true">
                {w.loading}
              </p>
            ) : official === "error" ? (
              <p className="text-sm">{w.unavailable}</p>
            ) : groups.length === 0 ? (
              <p className="text-sm">{w.cNoOfficial}</p>
            ) : (
              groups.map((g) => (
                <div key={g.commodity}>
                  <h3 className="text-sm font-semibold">{commodityLabel(g.commodity)}</h3>
                  <SeriesTable rows={g.series} w={w} lang={lang} testid={`c-off-${g.commodity}`} label={commodityLabel(g.commodity)} market />
                </div>
              ))
            )}
            {Array.isArray(official) && official.length > 0 && (
              <p className="text-xs text-muted">{Array.from(new Set(official.map((s) => s.attribution))).join(" · ")}</p>
            )}
          </section>
        </div>

        <div className="space-y-6">
          <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="c-wx-h" data-testid="c-weather">
            <h2 id="c-wx-h" className="text-lg font-semibold">
              {w.cWeather}
            </h2>
            {!point ? (
              <p className="mt-2 text-sm">
                {w.cNoPoint}{" "}
                <a href="/weather/" className="underline underline-offset-2">
                  {w.cOpenWeather}
                </a>
              </p>
            ) : weather === null ? (
              <p className="mt-2 text-sm text-muted" aria-busy="true">
                {w.loading}
              </p>
            ) : weather === "error" ? (
              <p className="mt-2 text-sm">{w.unavailable}</p>
            ) : (
              <WeatherCard r={weather} place={point.place} w={w} />
            )}
          </section>

          <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="c-ex-h" data-testid="c-exchange">
            <h2 id="c-ex-h" className="text-lg font-semibold">
              {w.cExchange}
            </h2>
            <p className="text-xs text-muted">{w.cExchangeNote}</p>
            {products.length === 0 ? (
              <p className="mt-2 text-sm">{w.cNoExchange}</p>
            ) : (
              <table className="mt-2 w-full text-sm">
                <thead className="text-xs text-muted">
                  <tr>
                    <th className="py-1 pe-2 text-start font-medium">{w.contract}</th>
                    <th className="py-1 pe-2 text-end font-medium">{w.bid}</th>
                    <th className="py-1 text-end font-medium">{w.ask}</th>
                  </tr>
                </thead>
                <tbody>
                  {products.map((p) => {
                    const c = frontContract(market.list, p, today);
                    const prod = PRODUCTS.find((x) => x.code === p);
                    return (
                      <tr key={p} className="border-t border-line">
                        <td className="py-1.5 pe-2">
                          {c ? (
                            <a href={`/trade/?s=${encodeURIComponent(c.symbol)}`} className="underline underline-offset-2 hover:no-underline">
                              {prod?.name ?? p}
                            </a>
                          ) : (
                            (prod?.name ?? p)
                          )}
                          <span className="block font-mono text-xs text-muted" dir="ltr">
                            {c?.symbol ?? ""}
                          </span>
                        </td>
                        <td className="py-1.5 pe-2 text-end font-mono tabular-nums" dir="ltr">
                          {c?.bidCents != null ? formatCents(c.bidCents) : "–"}
                        </td>
                        <td className="py-1.5 text-end font-mono tabular-nums" dir="ltr">
                          {c?.askCents != null ? formatCents(c.askCents) : "–"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </section>
        </div>
      </div>

      <div className="grid gap-6 lg:grid-cols-2 [&>*]:min-w-0">
        <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="c-res-h" data-testid="c-rescue">
          <h2 id="c-res-h" className="text-lg font-semibold">
            {w.cRescue}
          </h2>
          <p className="text-xs text-muted">{w.cRescueNote}</p>
          {lots === null ? (
            <p className="mt-2 text-sm text-muted" aria-busy="true">
              {w.loading}
            </p>
          ) : lots === "error" ? (
            <p className="mt-2 text-sm">{w.unavailable}</p>
          ) : lots.length === 0 ? (
            <p className="mt-2 text-sm">{w.cNoRescue}</p>
          ) : (
            <ul className="mt-2 divide-y divide-line text-sm">
              {lots.slice(0, 12).map((l) => (
                <li key={l.id} className="py-1.5">
                  <a href="/rescue/" className="font-medium underline underline-offset-2 hover:no-underline">
                    {commodityLabel(l.product)}
                    {l.variety ? ` · ${l.variety}` : ""}
                  </a>{" "}
                  <span className="text-muted">{fill(w.cLot, { kg: l.kg.toLocaleString("en-US"), days: l.daysLeft })}</span>
                  {l.port ? <span className="text-muted"> · {l.port}</span> : null}
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="c-org-h" data-testid="c-orgs">
          <h2 id="c-org-h" className="text-lg font-semibold">
            {w.cOrgs}
          </h2>
          <p className="text-xs text-muted">{w.cOrgsNote}</p>
          {orgs === null ? (
            <p className="mt-2 text-sm text-muted" aria-busy="true">
              {w.loading}
            </p>
          ) : orgs === "error" ? (
            <p className="mt-2 text-sm">{w.cNoOrgs}</p>
          ) : orgs.length === 0 ? (
            <p className="mt-2 text-sm">{w.cNoOrgs}</p>
          ) : (
            <ul className="mt-2 divide-y divide-line text-sm">
              {orgs.map((o) => (
                <li key={o.code} className="flex flex-wrap items-baseline justify-between gap-2 py-1.5">
                  <span className="font-medium">{o.orgName}</span>
                  <span className="flex flex-wrap gap-3">
                    {o.joined > 0 && <span className="text-xs text-muted">{fill(w.cJoined, { n: o.joined })}</span>}
                    <a href={o.link} className="underline underline-offset-2 hover:no-underline">
                      {w.cJoin}
                    </a>
                    {o.whatsappLink && (
                      <a href={o.whatsappLink} className="underline underline-offset-2 hover:no-underline" rel="noopener noreferrer">
                        WhatsApp
                      </a>
                    )}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
      <CountryProducts code={code} lang={lang} catalogue={catalogue} />
    </>
  );
}

/** What the country produces (FAOSTAT), each linking to the product page for this country. */
function CountryProducts({ code, lang, catalogue }: { code: string; lang: string; catalogue: ItemRef[] }) {
  const p = PWORDS[lang as Lang] ?? PWORDS.en;
  const [items, setItems] = useState<Load<FAOCountryItem[]>>(null);
  useEffect(() => {
    getFAOCountryItems(code)
      .then(setItems)
      .catch(() => setItems("error"));
  }, [code]);
  const byCode = useMemo(() => new Map(catalogue.map((x) => [x.code, x] as const)), [catalogue]);
  const list = Array.isArray(items) ? items.filter((i) => byCode.has(i.item) && byCode.get(i.item)!.group !== "totals").sort((a, b) => a.rank - b.rank || b.value - a.value) : [];
  const name = countryName(code, lang);
  return (
    <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="c-prod-h" data-testid="c-products">
      <h2 id="c-prod-h" className="text-lg font-semibold">
        {fill(p.pGrows, { country: name })}
      </h2>
      <p className="text-xs text-muted">{p.pGrowsNote}</p>
      {items === null ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          …
        </p>
      ) : list.length === 0 ? (
        <p className="mt-2 text-sm">{p.pNoGrows}</p>
      ) : (
        <ul className="mt-2 grid grid-cols-1 gap-x-4 gap-y-1 text-sm sm:grid-cols-2 lg:grid-cols-4">
          {list.map((i) => {
            const it = byCode.get(i.item)!;
            return (
              <li key={i.item} className="flex items-baseline justify-between gap-2 border-b border-line py-1">
                <a href={`/products/${it.slug}/?c=${code}`} className="underline-offset-2 hover:underline">
                  {it.names[lang as Lang] ?? it.names.en}
                </a>
                <span className="shrink-0 text-xs text-muted" dir="ltr">
                  {compact(i.value, lang)} {it.animals ? p.pHead : "t"} · #{i.rank}
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function WeatherCard({ r, place, w }: { r: WeatherReport; place: string; w: Words }) {
  const days = mergedForecast(r).slice(0, 7);
  const share = rainShare(r);
  const signals = r.signals ?? [];
  return (
    <div className="mt-1 space-y-2 text-sm">
      <p className="text-muted">{fill(w.cWeatherAt, { place })}</p>
      {days.length > 0 && (
        <ol className="grid grid-cols-7 gap-1 text-center text-xs" dir="ltr">
          {days.map((d) => (
            <li key={d.date} className="rounded-md bg-raised px-0.5 py-1">
              <span className="block text-muted">{d.date.slice(8, 10)}</span>
              <span className="block font-mono font-semibold">{deci(d.tmaxDeciC)}°</span>
              <span className="block font-mono text-muted">{deci(d.tminDeciC)}°</span>
              <span className="block font-mono">{deci(d.rainDeciMm)}</span>
            </li>
          ))}
        </ol>
      )}
      {share !== null && <p>{fill(w.cRain, { pct: share })}</p>}
      {signals.length === 0 ? (
        <p className="text-muted">{w.cNoAlerts}</p>
      ) : (
        <ul className="space-y-1" data-testid="c-signals">
          {signals.map((s, i) => (
            <li key={`${s.kind}-${s.date ?? i}`} className={`rounded-md border px-2 py-1 ${s.severity === "warning" ? "border-down" : "border-line"}`}>
              <span className="font-semibold">{w[s.kind]}</span> <span className="text-xs text-muted">({w[s.severity]}{s.date ? `, ${s.date}` : ""})</span>
              <span className="block text-xs text-muted" lang="en">
                {s.detail}
              </span>
            </li>
          ))}
        </ul>
      )}
      {r.attribution && r.attribution.length > 0 && <p className="text-xs text-muted">{r.attribution.join(" · ")}</p>}
    </div>
  );
}

/** Today's official daily prices in one country, one block per product, linked to the product × country page. */
function DailyPrices({ code, rows, lang, w, catalogue }: { code: string; rows: OfficialSeries[]; lang: string; w: Words; catalogue: ItemRef[] }) {
  const byCode = useMemo(() => new Map(catalogue.map((x) => [x.code, x] as const)), [catalogue]);
  const groups = useMemo(() => {
    const m = new Map<number, OfficialSeries[]>();
    for (const r of rows) if (r.fao) m.set(r.fao, [...(m.get(r.fao) ?? []), r]);
    return Array.from(m.entries())
      .map(([fao, series]) => ({ fao, item: byCode.get(fao), series }))
      .sort((a, b) => b.series.length - a.series.length);
  }, [rows, byCode]);
  const SHOW = 3;
  return (
    <section className="space-y-3 rounded-xl border border-line bg-surface p-4" aria-labelledby="c-daily-h" data-testid="c-daily">
      <h2 id="c-daily-h" className="text-lg font-semibold">
        {w.cDaily}
      </h2>
      <p className="text-sm text-muted">{w.cDailyNote}</p>
      {groups.slice(0, 30).map((g) => {
        const name = g.item ? (g.item.names[lang as keyof typeof g.item.names] ?? g.item.names.en) : String(g.fao);
        const href = g.item ? `/products/${g.item.slug}/?c=${code}` : undefined;
        return (
          <div key={g.fao}>
            <h3 className="text-sm font-semibold">
              {href ? (
                <a href={href} className="underline underline-offset-2 hover:no-underline">
                  {name}
                </a>
              ) : (
                name
              )}
              {g.series.length > SHOW && href && (
                <a href={href} className="ms-2 text-xs font-normal text-muted underline underline-offset-2">
                  {fill(w.cMore, { n: g.series.length - SHOW })}
                </a>
              )}
            </h3>
            <SeriesTable rows={g.series.slice(0, SHOW)} w={w} lang={lang} testid={`c-daily-${g.fao}`} label={name} market names={{ [g.fao]: name }} />
          </div>
        );
      })}
      <p className="text-xs text-muted">{Array.from(new Set(rows.map((s) => s.attribution))).join(" · ")}</p>
    </section>
  );
}

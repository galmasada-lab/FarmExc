"use client";

import { useEffect, useMemo, useState } from "react";
import { compact, getFAOProduct, getFAOProductCountry, grouped, ITEM_COMMODITY, ITEM_EXCHANGE, ITEM_RESCUE, pct, permille, sharePermille, volume, type FAOCountry, type FAOProduct, type FAOYear } from "@/lib/fao";
import type { ItemRef } from "@/lib/catalogue";
import { frontContract, todayUTC } from "@/lib/market";
import { formatCents } from "@/lib/money";
import { PriceCompare } from "./PriceCompare";
import { vatKind } from "@/lib/vat";
import { commodityLabel, getOfficialLatest, hundredths, mergeSeries, type OfficialSeries } from "@/lib/official";
import { PRODUCTS } from "@/lib/products";
import { PWORDS, type PWords } from "@/lib/productsI18n";
import { countryName, countryParam } from "@/lib/regions";
import { fill, type Words } from "@/lib/regionsI18n";
import { getFeed, type FeedItem } from "@/lib/rescue";
import { useInstruments } from "@/lib/useInstruments";
import { SeriesTable } from "@/components/regions/FoodIndex";
import { LangPicker, useLang } from "@/components/regions/LangPicker";
import { YearChart } from "./YearChart";

type Load<T> = T | null | "error";

const TOP = 20;

/**
 * One product page: /products/{slug}/ is the product worldwide, /products/{slug}/?c=KE the same
 * product in one country. Every figure is FAO's, a public market's or the FarmExc exchange's.
 */
export function ProductView({ item, countries, related }: { item: ItemRef; countries: string[]; related: ItemRef[] }) {
  const { lang, dir, w, setLang } = useLang();
  const p = PWORDS[lang];
  const [cc, setCc] = useState<string | null>(null);
  const [fao, setFao] = useState<Load<FAOProduct>>(null);
  useEffect(() => setCc(countryParam(new URLSearchParams(window.location.search).get("c"))), []);
  useEffect(() => {
    getFAOProduct(item.code)
      .then(setFao)
      .catch(() => setFao("error"));
  }, [item.code]);

  const name = item.names[lang] ?? item.names.en;
  useEffect(() => {
    if (cc) document.title = `${fill(p.pIn, { product: name, country: countryName(cc, lang) })} · FarmExc`;
  }, [cc, name, lang, p.pIn]);

  const picker = <LangPicker lang={lang} setLang={setLang} label={w.language} />;
  return (
    <div lang={lang} dir={dir} className="space-y-6">
      {cc ? (
        <CountryProduct item={item} name={name} cc={cc} fao={fao} lang={lang} w={w} p={p} picker={picker} />
      ) : (
        <WorldProduct item={item} name={name} fao={fao} lang={lang} w={w} p={p} picker={picker} countries={countries} />
      )}
      {related.length > 0 && (
        <section aria-labelledby="p-rel-h" className="rounded-xl border border-line bg-surface p-4">
          <h2 id="p-rel-h" className="text-lg font-semibold">
            {p.pRelated} · {p.pGroup[item.group]}
          </h2>
          <ul className="mt-2 flex flex-wrap gap-2 text-sm">
            {related.map((r) => (
              <li key={r.code}>
                <a href={`/products/${r.slug}/${cc ? `?c=${cc}` : ""}`} className="inline-block rounded-md border border-line px-2 py-1 hover:bg-raised">
                  {r.names[lang] ?? r.names.en}
                </a>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function Header({ item, title, sub, p, picker, back }: { item: ItemRef; title: string; sub?: React.ReactNode; p: PWords; picker: React.ReactNode; back: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-4">
      <div className="max-w-3xl">
        <p className="text-sm">{back}</p>
        <h1 className="mt-1 font-display text-3xl font-bold tracking-tight sm:text-4xl" data-testid="product-name">
          {title}
        </h1>
        <p className="mt-1 text-sm text-muted">
          <span lang="en">{item.fao}</span> · <span dir="ltr">{fill(p.pFao, { code: item.code, cpc: item.cpc })}</span>
        </p>
        {sub}
      </div>
      {picker}
    </div>
  );
}

function Stat({ label, value, note, testid }: { label: string; value: string; note?: string; testid?: string }) {
  return (
    <div className="rounded-xl border border-line bg-surface p-4" data-testid={testid}>
      <p className="text-xs font-medium uppercase tracking-wide text-muted">{label}</p>
      <p className="mt-1 font-display text-2xl font-bold tabular-nums" dir="ltr">
        {value}
      </p>
      {note && <p className="mt-0.5 text-xs text-muted">{note}</p>}
    </div>
  );
}

function unit(item: ItemRef, p: PWords) {
  return item.animals ? p.pHead : "t";
}

function WorldProduct({ item, name, fao, lang, w, p, picker, countries }: { item: ItemRef; name: string; fao: Load<FAOProduct>; lang: string; w: Words; p: PWords; picker: React.ReactNode; countries: string[] }) {
  const [all, setAll] = useState(false);
  const world = Array.isArray(fao) || !fao || fao === "error" ? [] : fao.world;
  const latest = [...world].reverse().find((y) => volume(y, item.animals) !== undefined);
  const prev = latest ? world.find((y) => y.year === latest.year - 1) : undefined;
  const producers = fao && fao !== "error" ? fao.producers : [];
  const u = unit(item, p);
  return (
    <>
      <Header
        item={item}
        title={name}
        p={p}
        picker={picker}
        back={
          <a href="/products/" className="text-muted underline underline-offset-2 hover:no-underline">
            {p.pAll}
          </a>
        }
        sub={<p className="mt-2 text-sm text-muted">{w.published}</p>}
      />
      {fao === null ? (
        <p className="text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : fao === "error" ? (
        <p className="rounded-xl border border-line bg-surface p-4 text-sm">{p.pNoData}</p>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-3">
            {latest && (
              <Stat
                testid="p-world"
                label={`${item.animals ? p.pWorldAnimals : p.pWorld} · ${latest.year}`}
                value={`${compact(volume(latest, item.animals)!, lang)} ${u}`}
                note={prev ? `${pct(permille(volume(latest, item.animals), volume(prev, item.animals)), true)} ${fill(p.pVs, { year: prev.year })}` : undefined}
              />
            )}
            {latest?.area !== undefined && <Stat label={p.pArea} value={`${compact(latest.area, lang)} ha`} />}
            {latest?.yield !== undefined && <Stat label={p.pYield} value={`${grouped(latest.yield, lang)} kg/ha`} />}
          </div>
          {world.length > 1 && (
            <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="p-chart-h">
              <h2 id="p-chart-h" className="text-lg font-semibold">
                {item.animals ? p.pChartAnimals : p.pChart} ({u})
              </h2>
              <YearChart
                points={world.filter((y) => volume(y, item.animals) !== undefined).map((y) => ({ year: y.year, value: volume(y, item.animals)! }))}
                label={item.animals ? p.pChartAnimals : p.pChart}
                fmt={(h) => compact(h, lang)}
              />
            </section>
          )}
          <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="p-prod-h" data-testid="p-producers">
            <h2 id="p-prod-h" className="text-lg font-semibold">
              {item.animals ? p.pProducersAnimals : p.pProducers}
            </h2>
            <ProducerTable item={item} rows={all ? producers : producers.slice(0, TOP)} world={latest} lang={lang} w={w} p={p} />
            {producers.length > TOP && (
              <button type="button" onClick={() => setAll(!all)} className="mt-2 text-sm underline underline-offset-2 hover:no-underline">
                {all ? p.pShowLess : fill(p.pShowAll, { n: producers.length })}
              </button>
            )}
          </section>
          <PriceSection item={item} rows={fao.prices} lang={lang} w={w} p={p} />
          <p className="text-xs text-muted">{fao.attribution}</p>
        </>
      )}
      <Markets item={item} lang={lang} w={w} p={p} />
      <section aria-labelledby="p-where-h" className="rounded-xl border border-line bg-surface p-4">
        <h2 id="p-where-h" className="text-lg font-semibold">
          {p.pWhere} · {fill(p.pCountries, { n: countries.length })}
        </h2>
        <ul className="mt-2 grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-3 lg:grid-cols-5" data-testid="p-where">
          {countries.map((c) => (
            <li key={c}>
              <a href={`/products/${item.slug}/?c=${c}`} className="underline-offset-2 hover:underline">
                {countryName(c, lang)}
              </a>
            </li>
          ))}
        </ul>
      </section>
    </>
  );
}

function ProducerTable({ item, rows, world, lang, w, p }: { item: ItemRef; rows: FAOCountry[]; world?: FAOYear; lang: string; w: Words; p: PWords }) {
  const u = unit(item, p);
  return (
    <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label={`${item.animals ? p.pProducersAnimals : p.pProducers} (${w.country})`}>
      <table className="w-full min-w-[40rem] text-sm">
        <thead className="text-xs text-muted">
          <tr>
            <th className="py-1 pe-2 text-start font-medium">#</th>
            <th className="py-1 pe-3 text-start font-medium">{w.country}</th>
            <th className="py-1 pe-3 text-end font-medium">
              {item.animals ? p.pAnimals : p.pProduction} ({u})
            </th>
            <th className="py-1 pe-3 text-end font-medium">{p.pShare}</th>
            <th className="py-1 pe-3 text-end font-medium">{w.change}</th>
            {!item.animals && <th className="py-1 pe-3 text-end font-medium">{p.pYield} (kg/ha)</th>}
            <th className="py-1 text-end font-medium">{p.pYear}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => {
            const v = volume(r.latest, item.animals);
            const wv = world && world.year === r.latest.year ? volume(world, item.animals) : undefined;
            return (
              <tr key={r.country} className="border-t border-line">
                <td className="py-1.5 pe-2 font-mono text-muted tabular-nums">{i + 1}</td>
                <td className="py-1.5 pe-3">
                  <a href={`/products/${item.slug}/?c=${r.country}`} className="underline underline-offset-2 hover:no-underline">
                    {countryName(r.country, lang)}
                  </a>
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {v !== undefined ? grouped(v, lang) : "–"}
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {pct(sharePermille(v, wv))}
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {pct(permille(v, volume(r.prev, item.animals)), true)}
                </td>
                {!item.animals && (
                  <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                    {r.latest.yield !== undefined ? grouped(r.latest.yield, lang) : "–"}
                  </td>
                )}
                <td className="py-1.5 text-end font-mono text-muted tabular-nums">{r.latest.year}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

const priceOf = (y: FAOYear | undefined) => (y ? (y.price ?? y.priceLw) : undefined);

function PriceSection({ item, rows, lang, w, p }: { item: ItemRef; rows: FAOCountry[]; lang: string; w: Words; p: PWords }) {
  const [all, setAll] = useState(false);
  if (rows.length === 0) return null;
  const shown = all ? rows : rows.slice(0, TOP);
  return (
    <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="p-price-h" data-testid="p-prices">
      <h2 id="p-price-h" className="text-lg font-semibold">
        {p.pPrices}
      </h2>
      <p className="text-xs text-muted">{p.pPricesNote}</p>
      <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label={`${p.pPrices} (${w.country})`}>
        <table className="w-full min-w-[30rem] text-sm">
          <thead className="text-xs text-muted">
            <tr>
              <th className="py-1 pe-3 text-start font-medium">{w.country}</th>
              <th className="py-1 pe-3 text-end font-medium">{p.pPrice} (USD/t)</th>
              <th className="py-1 pe-3 text-end font-medium">{w.change}</th>
              <th className="py-1 text-end font-medium">{p.pYear}</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => (
              <tr key={r.country} className="border-t border-line">
                <td className="py-1.5 pe-3">
                  <a href={`/products/${item.slug}/?c=${r.country}`} className="underline underline-offset-2 hover:no-underline">
                    {countryName(r.country, lang)}
                  </a>
                  {r.latest.price === undefined && r.latest.priceLw !== undefined && <span className="text-xs text-muted"> ({p.pLiveWeight})</span>}
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {hundredths(priceOf(r.latest) ?? 0)}
                </td>
                <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                  {pct(permille(priceOf(r.latest), priceOf(r.prev)), true)}
                </td>
                <td className="py-1.5 text-end font-mono text-muted tabular-nums">{r.latest.year}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length > TOP && (
        <button type="button" onClick={() => setAll(!all)} className="mt-2 text-sm underline underline-offset-2 hover:no-underline">
          {all ? p.pShowLess : fill(p.pShowAll, { n: rows.length })}
        </button>
      )}
    </section>
  );
}

/** Official market prices, world supply and demand, exchange contracts and rescue lots of the product (in one country when cc is set). */
function Markets({ item, cc, lang, w, p }: { item: ItemRef; cc?: string; lang: string; w: Words; p: PWords }) {
  const commodity = ITEM_COMMODITY[item.code];
  const rescue = ITEM_RESCUE[item.code];
  const exchange = ITEM_EXCHANGE[item.code] ?? [];
  const itemName = item.names[lang as keyof typeof item.names] ?? item.names.en;
  const [official, setOfficial] = useState<Load<OfficialSeries[]>>(null);
  const [lots, setLots] = useState<Load<FeedItem[]>>(rescue ? null : []);
  const market = useInstruments();
  useEffect(() => {
    // Prices named for this exact product (daily national markets, in any language), then the
    // commodity group's series that are not about another product.
    Promise.all([getOfficialLatest({ fao: item.code, country: cc }, 300), commodity ? getOfficialLatest({ commodity, country: cc }, 300) : Promise.resolve([])])
      .then(([own, group]) => setOfficial(mergeSeries(own, group.filter((s) => !s.fao || s.fao === item.code))))
      .catch(() => setOfficial("error"));
    if (rescue) {
      getFeed()
        .then((f) => setLots(f.filter((l) => l.product === rescue && (!cc || l.country === cc))))
        .catch(() => setLots("error"));
    }
  }, [item.code, commodity, rescue, cc]);
  const prices = Array.isArray(official) ? official.filter((s) => s.source !== "usda-psd") : [];
  const supply = Array.isArray(official) && !cc ? official.filter((s) => s.source === "usda-psd") : [];
  const today = todayUTC();
  return (
    <>
      <div className="grid gap-6 lg:grid-cols-3 [&>*]:min-w-0">
        <section className="space-y-3 rounded-xl border border-line bg-surface p-4 lg:col-span-2" aria-labelledby="p-mkt-h" data-testid="p-official">
          <h2 id="p-mkt-h" className="text-lg font-semibold">
            {p.pMarket}
            {commodity ? ` · ${commodityLabel(commodity)}` : ""}
          </h2>
          {official === null ? (
            <p className="text-sm text-muted" aria-busy="true">
              {w.loading}
            </p>
          ) : official === "error" ? (
            <p className="text-sm">{w.unavailable}</p>
          ) : prices.length === 0 ? (
            <p className="text-sm">{p.pNoMarket}</p>
          ) : (
            <>
              <SeriesTable rows={prices.slice(0, 40)} w={w} lang={lang} testid="p-official-table" label={p.pMarket} market names={{ [item.code]: itemName }} />
              <p className="text-xs text-muted">{Array.from(new Set(prices.map((s) => s.attribution))).join(" · ")}</p>
              {!cc && <PriceCompare series={prices} lang={lang} p={p} kind={vatKind(item.group, item.slug)} />}
            </>
          )}
          {supply.length > 0 && (
            <div>
              <h3 className="text-sm font-semibold">{p.pSupply}</h3>
              <SeriesTable rows={supply} w={w} lang={lang} testid="p-supply" label={p.pSupply} />
            </div>
          )}
        </section>
        <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="p-ex-h" data-testid="p-exchange">
          <h2 id="p-ex-h" className="text-lg font-semibold">
            {p.pExchange}
          </h2>
          <p className="text-xs text-muted">{p.pExchangeNote}</p>
          {exchange.length === 0 ? (
            <p className="mt-2 text-sm">{p.pNoExchange}</p>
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
                {exchange.map((code) => {
                  const c = frontContract(market.list, code, today);
                  const prod = PRODUCTS.find((x) => x.code === code);
                  return (
                    <tr key={code} className="border-t border-line">
                      <td className="py-1.5 pe-2">
                        {c ? (
                          <a href={`/trade/?s=${encodeURIComponent(c.symbol)}`} className="underline underline-offset-2 hover:no-underline">
                            {prod?.name ?? code}
                          </a>
                        ) : (
                          (prod?.name ?? code)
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
      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="p-res-h" data-testid="p-rescue">
        <h2 id="p-res-h" className="text-lg font-semibold">
          {p.pRescue}
        </h2>
        {lots === null ? (
          <p className="mt-2 text-sm text-muted" aria-busy="true">
            {w.loading}
          </p>
        ) : lots === "error" ? (
          <p className="mt-2 text-sm">{w.unavailable}</p>
        ) : lots.length === 0 ? (
          <p className="mt-2 text-sm">{p.pNoRescue}</p>
        ) : (
          <ul className="mt-2 divide-y divide-line text-sm">
            {lots.slice(0, 12).map((l) => (
              <li key={l.id} className="py-1.5">
                <a href="/rescue/" className="font-medium underline underline-offset-2 hover:no-underline">
                  {countryName(l.country, lang)}
                  {l.variety ? ` · ${l.variety}` : ""}
                </a>{" "}
                <span className="text-muted">{fill(w.cLot, { kg: l.kg.toLocaleString("en-US"), days: l.daysLeft })}</span>
                {l.port ? <span className="text-muted"> · {l.port}</span> : null}
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}

function CountryProduct({ item, name, cc, fao, lang, w, p, picker }: { item: ItemRef; name: string; cc: string; fao: Load<FAOProduct>; lang: string; w: Words; p: PWords; picker: React.ReactNode }) {
  const [hist, setHist] = useState<Load<FAOYear[]>>(null);
  useEffect(() => {
    getFAOProductCountry(item.code, cc)
      .then(setHist)
      .catch(() => setHist("error"));
  }, [item.code, cc]);
  const country = countryName(cc, lang);
  const ys = Array.isArray(hist) ? hist : [];
  const latest = [...ys].reverse().find((y) => volume(y, item.animals) !== undefined);
  const prev = latest ? ys.find((y) => y.year === latest.year - 1) : undefined;
  const lastPrice = [...ys].reverse().find((y) => priceOf(y) !== undefined);
  const prevPrice = lastPrice ? ys.find((y) => y.year === lastPrice.year - 1) : undefined;
  const producers = fao && fao !== "error" ? fao.producers : [];
  const rank = producers.findIndex((r) => r.country === cc) + 1;
  const worldYear = fao && fao !== "error" && latest ? fao.world.find((y) => y.year === latest.year) : undefined;
  const share = latest ? sharePermille(volume(latest, item.animals), volume(worldYear, item.animals)) : null;
  const u = unit(item, p);
  const vols = useMemo(() => ys.filter((y) => volume(y, item.animals) !== undefined).map((y) => ({ year: y.year, value: volume(y, item.animals)! })), [ys, item.animals]);
  const prices = useMemo(() => ys.filter((y) => priceOf(y) !== undefined).map((y) => ({ year: y.year, value: priceOf(y)! })), [ys]);
  return (
    <>
      <Header
        item={item}
        title={fill(p.pIn, { product: name, country })}
        p={p}
        picker={picker}
        back={
          <>
            <a href={`/products/${item.slug}/`} className="text-muted underline underline-offset-2 hover:no-underline">
              {fill(p.pWorldwide, { product: name })}
            </a>
            <span className="text-muted"> · </span>
            <a href={`/countries/?c=${cc}`} className="text-muted underline underline-offset-2 hover:no-underline">
              {fill(p.pCountryPage, { country })}
            </a>
          </>
        }
        sub={<p className="mt-2 text-sm text-muted">{w.published}</p>}
      />
      {hist === null ? (
        <p className="text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : hist === "error" || ys.length === 0 ? (
        <p className="rounded-xl border border-line bg-surface p-4 text-sm" data-testid="p-no-country">
          {hist === "error" ? p.pNoData : p.pNoCountry}
        </p>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {latest && (
              <Stat
                testid="p-country-volume"
                label={`${item.animals ? p.pAnimals : p.pProduction} · ${latest.year}`}
                value={`${compact(volume(latest, item.animals)!, lang)} ${u}`}
                note={prev ? `${pct(permille(volume(latest, item.animals), volume(prev, item.animals)), true)} ${fill(p.pVs, { year: prev.year })}` : undefined}
              />
            )}
            {rank > 0 && <Stat testid="p-rank" label={p.pRank} value={fill(p.pOf, { rank, n: producers.length })} note={share !== null ? `${pct(share)} · ${p.pShare}` : undefined} />}
            {latest?.yield !== undefined && <Stat label={`${p.pYield} · ${latest.year}`} value={`${grouped(latest.yield, lang)} kg/ha`} note={latest.area !== undefined ? `${p.pArea}: ${compact(latest.area, lang)} ha` : undefined} />}
            {lastPrice && (
              <Stat
                label={`${p.pPrice} · ${lastPrice.year}`}
                value={`${hundredths(priceOf(lastPrice)!)} USD/t`}
                note={`${lastPrice.price === undefined ? `${p.pLiveWeight} · ` : ""}${prevPrice && priceOf(prevPrice) !== undefined ? `${pct(permille(priceOf(lastPrice), priceOf(prevPrice)), true)} ${fill(p.pVs, { year: prevPrice.year })}` : ""}`}
              />
            )}
          </div>
          <div className="grid gap-6 lg:grid-cols-2 [&>*]:min-w-0">
            {vols.length > 1 && (
              <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="pc-chart-h">
                <h2 id="pc-chart-h" className="text-lg font-semibold">
                  {item.animals ? p.pChartCountryAnimals : p.pChartCountry} ({u})
                </h2>
                <YearChart points={vols} label={item.animals ? p.pChartCountryAnimals : p.pChartCountry} fmt={(h) => compact(h, lang)} testid="pc-chart" />
              </section>
            )}
            {prices.length > 1 && (
              <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="pc-price-h">
                <h2 id="pc-price-h" className="text-lg font-semibold">
                  {p.pPriceChart}
                </h2>
                <YearChart points={prices} label={p.pPriceChart} fmt={(h) => compact(h, lang)} testid="pc-price-chart" />
              </section>
            )}
          </div>
          <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="pc-table-h">
            <h2 id="pc-table-h" className="text-lg font-semibold">
              {fill(p.pIn, { product: name, country })}
            </h2>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label={`${fill(p.pIn, { product: name, country })} (${p.pYear})`}>
              <table className="w-full min-w-[36rem] text-sm" data-testid="pc-table">
                <thead className="text-xs text-muted">
                  <tr>
                    <th className="py-1 pe-3 text-start font-medium">{p.pYear}</th>
                    <th className="py-1 pe-3 text-end font-medium">
                      {item.animals ? p.pAnimals : p.pProduction} ({u})
                    </th>
                    {!item.animals && <th className="py-1 pe-3 text-end font-medium">{p.pArea} (ha)</th>}
                    {!item.animals && <th className="py-1 pe-3 text-end font-medium">{p.pYield} (kg/ha)</th>}
                    <th className="py-1 text-end font-medium">{p.pPrice} (USD/t)</th>
                  </tr>
                </thead>
                <tbody>
                  {[...ys].reverse().map((y) => {
                    const v = volume(y, item.animals);
                    return (
                      <tr key={y.year} className="border-t border-line">
                        <td className="py-1.5 pe-3 font-mono tabular-nums">{y.year}</td>
                        <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                          {v !== undefined ? grouped(v, lang) : "–"}
                        </td>
                        {!item.animals && (
                          <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                            {y.area !== undefined ? grouped(y.area, lang) : "–"}
                          </td>
                        )}
                        {!item.animals && (
                          <td className="py-1.5 pe-3 text-end font-mono tabular-nums" dir="ltr">
                            {y.yield !== undefined ? grouped(y.yield, lang) : "–"}
                          </td>
                        )}
                        <td className="py-1.5 text-end font-mono tabular-nums" dir="ltr">
                          {priceOf(y) !== undefined ? hundredths(priceOf(y)!) : "–"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {fao && fao !== "error" && <p className="mt-2 text-xs text-muted">{fao.attribution}</p>}
          </section>
        </>
      )}
      <Markets item={item} cc={cc} lang={lang} w={w} p={p} />
    </>
  );
}

"use client";

import { useEffect, useMemo, useState } from "react";
import {
  changeLabel,
  changePermille,
  commodityLabel,
  FREQ,
  getOfficialCommodities,
  getOfficialHistory,
  getOfficialPrices,
  getOfficialSources,
  hundredths,
  seriesKey,
  unitLabel,
  type OfficialCommodity,
  type OfficialPoint,
  type OfficialSeries,
  type OfficialSource,
  type SyncStatus,
} from "@/lib/official";

const SOURCE_SHORT: Record<string, string> = {
  "eu-agrifood": "European Commission",
  wfp: "WFP",
  "fao-ffpi": "FAO",
  "worldbank-pink": "World Bank",
  "usda-nass": "USDA NASS",
  "usda-psd": "USDA FAS",
  agmarknet: "Agmarknet (India)",
  "usda-mmn": "USDA Market News",
};

const PREFERRED = ["wheat", "maize", "rice", "soybeans", "food_index"];

/** Official prices and crop data for one commodity, with each series' history on demand. */
export function OfficialPrices() {
  const [commodities, setCommodities] = useState<OfficialCommodity[] | null>(null);
  const [sources, setSources] = useState<{ sources: OfficialSource[]; sync: SyncStatus[] | null } | null>(null);
  const [commodity, setCommodity] = useState("");
  const [series, setSeries] = useState<OfficialSeries[] | null>(null);
  const [country, setCountry] = useState("");
  const [open, setOpen] = useState<OfficialSeries | null>(null);
  const [history, setHistory] = useState<OfficialPoint[] | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    getOfficialCommodities()
      .then((cs) => {
        setCommodities(cs);
        const first = PREFERRED.find((p) => cs.some((c) => c.id === p)) ?? cs[0]?.id ?? "";
        setCommodity(first);
      })
      .catch((e: Error) => setError(e.message));
    getOfficialSources()
      .then(setSources)
      .catch(() => setSources(null));
  }, []);

  useEffect(() => {
    if (!commodity) return;
    setSeries(null);
    setOpen(null);
    setCountry("");
    getOfficialPrices(commodity)
      .then(setSeries)
      .catch((e: Error) => setError(e.message));
  }, [commodity]);

  useEffect(() => {
    if (!open) return;
    setHistory(null);
    getOfficialHistory(open)
      .then(setHistory)
      .catch(() => setHistory([]));
  }, [open]);

  const countries = useMemo(() => Array.from(new Set((series ?? []).map((s) => s.country))).sort(), [series]);
  const shown = (series ?? []).filter((s) => !country || s.country === country);

  if (error && !commodities) {
    return (
      <p className="rounded-lg border border-line bg-surface p-4 text-sm" data-testid="off-error">
        Official market data is not available right now: {error}
      </p>
    );
  }
  if (!commodities) return <p className="text-sm text-muted" aria-busy="true">Loading official data…</p>;
  if (commodities.length === 0) {
    return (
      <p className="rounded-lg border border-line bg-surface p-4 text-sm" data-testid="off-empty">
        The first download of official data has not finished yet. It starts a few minutes after the server starts; check back soon.
      </p>
    );
  }

  return (
    <div className="space-y-6">
      <section aria-labelledby="off-pick-h">
        <h2 id="off-pick-h" className="sr-only">
          Commodity
        </h2>
        <ul className="flex flex-wrap gap-2" data-testid="off-commodities">
          {commodities.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                onClick={() => setCommodity(c.id)}
                aria-pressed={c.id === commodity}
                className={`rounded-full border px-3 py-1 text-sm ${c.id === commodity ? "border-fg bg-raised font-semibold text-fg" : "border-line text-muted hover:bg-raised hover:text-fg"}`}
              >
                {commodityLabel(c.id)} <span className="text-xs">({c.series})</span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="off-table-h">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <h2 id="off-table-h" className="text-lg font-semibold">
            {commodityLabel(commodity)}: latest official figures
          </h2>
          {countries.length > 1 && (
            <label className="text-sm">
              Country{" "}
              <select value={country} onChange={(e) => setCountry(e.target.value)} className="ml-1 rounded border border-line bg-bg px-2 py-1" data-testid="off-country">
                <option value="">All ({countries.length})</option>
                {countries.map((c) => (
                  <option key={c} value={c}>
                    {c === "WLD" ? "World" : c}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
        {!series ? (
          <p className="mt-3 text-sm text-muted" aria-busy="true">
            Loading…
          </p>
        ) : (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full min-w-[44rem] text-sm" data-testid="off-table">
              <thead className="text-left text-xs text-muted">
                <tr>
                  <th className="py-1 pr-3 font-medium">Source</th>
                  <th className="py-1 pr-3 font-medium">Where</th>
                  <th className="py-1 pr-3 font-medium">Item</th>
                  <th className="py-1 pr-3 text-right font-medium">Latest</th>
                  <th className="py-1 pr-3 text-right font-medium">Change</th>
                  <th className="py-1 pr-3 font-medium">Date</th>
                  <th className="py-1 font-medium">History</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((s) => {
                  const pm = changePermille(s);
                  const isOpen = open !== null && seriesKey(open) === seriesKey(s);
                  return (
                    <tr key={seriesKey(s)} className="border-t border-line align-top">
                      <td className="py-1.5 pr-3">{SOURCE_SHORT[s.source] ?? s.source}</td>
                      <td className="py-1.5 pr-3">
                        {s.country === "WLD" ? "World" : s.country}
                        {s.market ? <span className="text-muted"> · {s.market}</span> : null}
                      </td>
                      <td className="py-1.5 pr-3">
                        {s.item}
                        {s.stage ? <span className="text-muted"> · {s.stage}</span> : null}
                      </td>
                      <td className="py-1.5 pr-3 text-right font-mono tabular-nums">
                        {hundredths(s.latest.value)} <span className="text-xs text-muted">{unitLabel(s)}</span>
                      </td>
                      <td className={`py-1.5 pr-3 text-right font-mono tabular-nums ${pm !== null && pm < 0 ? "text-down" : pm !== null && pm > 0 ? "text-up" : ""}`}>{changeLabel(pm)}</td>
                      <td className="py-1.5 pr-3 whitespace-nowrap">
                        {s.latest.period} <span className="text-xs text-muted">{FREQ[s.freq]}</span>
                      </td>
                      <td className="py-1.5">
                        <button type="button" className="underline underline-offset-2 hover:no-underline" aria-expanded={isOpen} onClick={() => setOpen(isOpen ? null : s)}>
                          {s.points} since {s.since.slice(0, 4)}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        {open && (
          <div className="mt-4 rounded-lg border border-line p-3" data-testid="off-history">
            <h3 className="font-semibold">
              {open.item}, {open.country === "WLD" ? "World" : open.country}
              {open.market ? `, ${open.market}` : ""} ({unitLabel(open)})
            </h3>
            {!history ? (
              <p className="text-sm text-muted">Loading history…</p>
            ) : history.length === 0 ? (
              <p className="text-sm text-muted">No history available.</p>
            ) : (
              <HistoryTable points={history} />
            )}
            <p className="mt-2 text-xs text-muted">{open.attribution}</p>
          </div>
        )}
      </section>

      {sources && (
        <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="off-src-h" data-testid="off-sources">
          <h2 id="off-src-h" className="text-lg font-semibold">
            Sources and credits
          </h2>
          <ul className="mt-2 space-y-2 text-sm">
            {sources.sources.map((s) => {
              const st = sources.sync?.find((x) => x.source === s.id);
              return (
                <li key={s.id}>
                  <a href={s.url} className="font-medium underline underline-offset-2 hover:no-underline" rel="noopener noreferrer" target="_blank">
                    {s.name}
                  </a>{" "}
                  <span className={s.on ? "text-up" : "text-muted"}>{s.on ? "on" : "not switched on yet"}</span>
                  <span className="block text-xs text-muted">
                    {s.provides}. {s.license}.{st && st.okMs > 0 ? ` Last updated ${new Date(st.okMs).toISOString().slice(0, 10)}.` : ""}
                  </span>
                </li>
              );
            })}
          </ul>
        </section>
      )}
    </div>
  );
}

/** The newest 24 points of a series, newest first, with the lowest and highest of all shown. */
function HistoryTable({ points }: { points: OfficialPoint[] }) {
  const first = points[0];
  const last = points[points.length - 1];
  if (!first || !last) return null;
  const lo = points.reduce((m, p) => (p.value < m.value ? p : m), first);
  const hi = points.reduce((m, p) => (p.value > m.value ? p : m), first);
  const recent = points.slice(-24).reverse();
  return (
    <>
      <p className="mt-1 text-sm">
        {points.length} observations from {first.period} to {last.period}. Lowest {hundredths(lo.value)} ({lo.period}), highest{" "}
        {hundredths(hi.value)} ({hi.period}).
      </p>
      <ol className="mt-2 grid grid-cols-2 gap-x-6 gap-y-0.5 font-mono text-xs tabular-nums sm:grid-cols-3 md:grid-cols-4">
        {recent.map((p) => (
          <li key={p.period}>
            {p.period}: {hundredths(p.value)}
          </li>
        ))}
      </ol>
    </>
  );
}

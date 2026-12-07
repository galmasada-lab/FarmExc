"use client";

import { useCallback, useEffect, useId, useState } from "react";
import {
  getMarketMaker,
  marketMakerProblem,
  updateMarketMaker,
  type MarketMakerSettings,
  type MarketMakerStatus,
} from "@/lib/admin";
import { formatPrice } from "@/lib/money";
import { PRODUCTS } from "@/lib/products";
import { btnSm, card, field, primary } from "./ui";

const NUMBERS: { key: keyof MarketMakerSettings; label: string; hint: string }[] = [
  { key: "spreadBps", label: "Spread (bp)", hint: "best bid to best ask" },
  { key: "levels", label: "Levels per side", hint: "1–5" },
  { key: "sizeLots", label: "Size (lots)", hint: "at the best level" },
  { key: "volPct", label: "Volatility (%)", hint: "of the seasonal default" },
  { key: "maxPosLots", label: "Position limit (lots)", hint: "per contract" },
];

/**
 * Controls for the simulated market maker (mm-sim-* accounts): on/off, simulated customer flow,
 * quoting parameters, paused products, and what it is quoting now.
 */
export function MarketMaker({ token }: { token: string }) {
  const [st, setSt] = useState<MarketMakerStatus | null>(null);
  const [draft, setDraft] = useState<MarketMakerSettings | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const errId = useId();
  const base = useId();

  const load = useCallback(async () => {
    try {
      const s = await getMarketMaker(token);
      setSt(s);
      setDraft((d) => d ?? { ...s.settings, paused: [...(s.settings.paused ?? [])] });
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The market maker could not be reached.");
    }
  }, [token]);

  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 15_000);
    return () => clearInterval(t);
  }, [load]);

  const save = async (next: MarketMakerSettings, msg: string) => {
    const p = marketMakerProblem(next);
    if (p) return setError(p);
    setBusy(true);
    setError(null);
    try {
      const s = await updateMarketMaker(token, next);
      setSt(s);
      setDraft({ ...s.settings, paused: [...(s.settings.paused ?? [])] });
      setNotice(msg);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The settings could not be saved.");
    } finally {
      setBusy(false);
    }
  };

  const books = st?.books ?? [];
  const quoting = books.filter((b) => b.quoting).length;
  const products = new Map<string, typeof books>();
  for (const b of books) products.set(b.product, [...(products.get(b.product) ?? []), b]);

  return (
    <section aria-labelledby="mm-h" className={card} data-testid="market-maker">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <h2 id="mm-h" className="text-sm font-semibold">
          Simulated market maker{" "}
          {st && (
            <span className="font-normal text-muted" data-testid="mm-summary">
              ({st.settings.enabled ? `quoting ${quoting} of ${books.length} books` : "off"} · {st.flowTrades.toLocaleString("en-US")} simulated
              customer trades)
            </span>
          )}
        </h2>
        {st && draft && (
          <button
            type="button"
            className={btnSm}
            disabled={busy}
            data-testid="mm-toggle"
            onClick={() =>
              void save({ ...draft, enabled: !st.settings.enabled }, st.settings.enabled ? "Market maker switched off; its quotes are withdrawn." : "Market maker switched on.")
            }
          >
            {st.settings.enabled ? "Switch off" : "Switch on"}
          </button>
        )}
      </div>
      {notice && (
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="mm-notice">
          {notice}
        </p>
      )}
      {!st || !draft ? (
        error ? (
          <p role="alert" className="p-4 text-sm">
            {error}
          </p>
        ) : (
          <p className="p-4 text-sm text-muted" aria-busy="true">
            Loading…
          </p>
        )
      ) : (
        <form
          noValidate
          className="space-y-3 p-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save(draft, "Market maker settings saved.");
          }}
        >
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
            {NUMBERS.map((n) => (
              <div key={n.key} className="min-w-0">
                <label htmlFor={`${base}-${n.key}`} className="block text-xs text-muted">
                  {n.label}
                </label>
                <input
                  id={`${base}-${n.key}`}
                  inputMode="numeric"
                  value={String(draft[n.key])}
                  onChange={(e) => {
                    const v = e.target.value.trim();
                    setDraft({ ...draft, [n.key]: v === "" ? Number.NaN : Number(v) });
                  }}
                  className={`${field} tabular font-mono`}
                  aria-describedby={`${base}-${n.key}-h${error ? ` ${errId}` : ""}`}
                />
                <p id={`${base}-${n.key}-h`} className="mt-0.5 text-xs text-muted">
                  {n.hint}
                </p>
              </div>
            ))}
            <div className="flex items-center gap-2 self-center">
              <input
                id={`${base}-flow`}
                type="checkbox"
                checked={draft.flow}
                onChange={(e) => setDraft({ ...draft, flow: e.target.checked })}
                className="h-4 w-4 accent-[rgb(var(--brand))]"
              />
              <label htmlFor={`${base}-flow`} className="text-sm">
                Simulated customer orders
              </label>
            </div>
          </div>
          <details className="rounded-lg border border-line">
            <summary className="cursor-pointer px-3 py-2 text-sm">
              Products ({draft.paused.length} paused)
            </summary>
            <ul className="grid gap-x-4 gap-y-1 px-3 pb-3 sm:grid-cols-2">
              {PRODUCTS.map((p) => {
                const on = !draft.paused.includes(p.code);
                const bs = products.get(p.code) ?? [];
                const best = bs.find((b) => b.quoting);
                return (
                  <li key={p.code} className="flex items-center gap-2 text-sm" data-testid="mm-product">
                    <input
                      id={`${base}-p-${p.code}`}
                      type="checkbox"
                      checked={on}
                      onChange={(e) =>
                        setDraft({
                          ...draft,
                          paused: e.target.checked ? draft.paused.filter((c) => c !== p.code) : [...draft.paused, p.code].sort(),
                        })
                      }
                      className="h-4 w-4 shrink-0 accent-[rgb(var(--brand))]"
                    />
                    <label htmlFor={`${base}-p-${p.code}`} className="min-w-0 truncate">
                      <span className="font-mono">{p.code}</span> {p.name}
                    </label>
                    <span className="ml-auto shrink-0 font-mono text-xs text-muted tabular">
                      {best ? formatPrice(best.fairCents) : "—"}
                    </span>
                  </li>
                );
              })}
            </ul>
          </details>
          {error && (
            <p id={errId} role="alert" className="text-sm text-down">
              {error}
            </p>
          )}
          <button type="submit" className={primary} disabled={busy}>
            {busy ? "Saving…" : "Save settings"}
          </button>
        </form>
      )}
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        Quotes and trades from accounts {st?.accounts.join(" and ") ?? "mm-sim-*"} are simulated liquidity, labelled as such everywhere. Volatility
        follows each product group&apos;s season; quotes stay inside the daily price limit.
      </p>
    </section>
  );
}

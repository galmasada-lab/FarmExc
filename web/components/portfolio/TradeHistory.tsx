"use client";

import Link from "next/link";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { getFills, type Fill, type Session } from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import { fillTime, fillTotals, mergeFills } from "@/lib/portfolio";

const PAGE = 50;
const MAX_REFRESH = 500;
const REFRESH_MS = 15_000;

type State =
  | { status: "loading" }
  | { status: "ready"; fills: Fill[]; next?: string }
  | { status: "error"; message: string; fills?: Fill[]; next?: string };

/** The account's own trades from the ledger, newest first, with a contract filter and older pages. */
export function TradeHistory({ session, trigger, symbols }: { session: Session; trigger: unknown; symbols: string[] }) {
  const filterId = useId();
  const [symbol, setSymbol] = useState("");
  const [state, setState] = useState<State>({ status: "loading" });
  const [more, setMore] = useState(false);
  const shown = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const token = session.token;

  // Reload the newest trades, keeping as many rows as are already on screen (up to 500).
  const load = useCallback(
    async (sym: string, keep: number) => {
      try {
        const p = await getFills(token, { symbol: sym || undefined, limit: Math.min(Math.max(PAGE, keep), MAX_REFRESH) });
        shown.current = p.fills.length;
        setState({ status: "ready", fills: p.fills, next: p.next });
      } catch (e) {
        const message = e instanceof Error ? e.message : "Trade history unavailable.";
        setState((prev) => ({ status: "error", message, fills: prev.status === "loading" ? undefined : prev.fills, next: prev.status === "loading" ? undefined : prev.next }));
      }
    },
    [token],
  );

  useEffect(() => {
    setState({ status: "loading" });
    shown.current = 0;
    void load(symbol, PAGE);
    const iv = setInterval(() => {
      if (document.visibilityState !== "hidden") void load(symbol, shown.current);
    }, REFRESH_MS);
    return () => clearInterval(iv);
  }, [symbol, load]);

  useEffect(() => {
    if (!trigger) return;
    clearTimeout(timer.current);
    timer.current = setTimeout(() => void load(symbol, shown.current), 300);
    return () => clearTimeout(timer.current);
  }, [trigger, symbol, load]);

  const older = async () => {
    if (state.status === "loading" || !state.next) return;
    const cursor = state.next;
    setMore(true);
    try {
      const p = await getFills(token, { symbol: symbol || undefined, limit: PAGE, before: cursor });
      const fills = mergeFills(state.fills ?? [], p.fills);
      shown.current = fills.length;
      setState({ status: "ready", fills, next: p.next });
    } catch (e) {
      setState({ ...state, status: "error", message: e instanceof Error ? e.message : "Trade history unavailable." });
    } finally {
      setMore(false);
    }
  };

  const fills = state.status === "loading" ? undefined : state.fills;
  const next = state.status === "loading" ? undefined : state.next;
  const totals = fills ? fillTotals(fills) : null;
  const options = Array.from(new Set([...symbols, ...(fills ?? []).map((f) => f.symbol), ...(symbol ? [symbol] : [])])).sort();

  return (
    <section aria-labelledby="hist-h" className="rounded-xl border border-line bg-surface" data-testid="trade-history">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
        <h2 id="hist-h" className="text-sm font-semibold">
          Trade history
        </h2>
        <div className="flex items-center gap-2">
          <label htmlFor={filterId} className="text-xs text-muted">
            Contract
          </label>
          <select
            id={filterId}
            value={symbol}
            onChange={(e) => setSymbol(e.target.value)}
            className="rounded-md border border-line bg-bg px-2 py-1 font-mono text-xs text-fg"
            data-testid="history-filter"
          >
            <option value="">All contracts</option>
            {options.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </div>
      </div>
      {state.status === "error" && (
        <p role="status" className="border-b border-line px-4 py-2 text-sm" data-testid="history-error">
          Trade history is unavailable: {state.message}
          {fills ? " Showing the last list received." : ""}
        </p>
      )}
      {!fills ? (
        state.status === "loading" ? (
          <p className="p-4 text-sm text-muted" aria-busy="true">
            Loading trades…
          </p>
        ) : null
      ) : !fills.length ? (
        <p className="p-4 text-sm text-muted" data-testid="no-fills">
          {symbol ? `No trades in ${symbol} yet.` : "No trades yet. Filled orders appear here with their price, value and fee."}
        </p>
      ) : (
        <>
          <ul className="divide-y divide-line sm:hidden" aria-label="Your trades">
            {fills.map((f) => (
              <li key={f.id} className="px-4 py-3" data-testid="fill-card">
                <div className="flex items-baseline justify-between gap-3 text-sm">
                  <span>
                    <span className={`font-semibold ${f.side === "buy" ? "text-up" : "text-down"}`}>{f.side === "buy" ? "Bought" : "Sold"}</span>{" "}
                    <span className="tabular font-mono">{f.qty}</span> <span className="font-mono">{f.symbol}</span>
                  </span>
                  <span className="tabular whitespace-nowrap font-mono text-sm">@ {formatPrice(f.priceCents)}</span>
                </div>
                <p className="mt-1 text-xs text-muted">
                  {fillTime(f.timeMs)} · {formatCents(f.notionalCents)} · fee {formatCents(f.feeCents)} · {f.liquidity}
                </p>
              </li>
            ))}
          </ul>
          <div className="hidden overflow-x-auto sm:block" tabIndex={0} role="region" aria-label="Trade history table">
            <table className="w-full min-w-[38rem] text-sm">
              <caption className="sr-only">Your trades, newest first; amounts in US dollars of paper money</caption>
              <thead>
                <tr className="border-b border-line text-xs text-muted">
                  <th scope="col" className="px-4 py-2 text-left font-medium">
                    Time (UTC)
                  </th>
                  <th scope="col" className="px-2 py-2 text-left font-medium">
                    Trade
                  </th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">
                    Price
                  </th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">
                    Value
                  </th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">
                    Fee
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {fills.map((f) => (
                  <tr key={f.id} data-testid="fill-row">
                    <td className="tabular whitespace-nowrap px-4 py-2 font-mono text-xs text-muted">{fillTime(f.timeMs).slice(0, 19)}</td>
                    <th scope="row" className="px-2 py-2 text-left font-normal">
                      <span className={`font-semibold ${f.side === "buy" ? "text-up" : "text-down"}`}>{f.side === "buy" ? "Buy" : "Sell"}</span>{" "}
                      <span className="tabular font-mono">{f.qty}</span>{" "}
                      <Link href={`/trade/?s=${f.symbol}`} className="font-mono underline-offset-2 hover:underline">
                        {f.symbol}
                      </Link>
                      <span className="block text-xs text-muted">{f.liquidity === "taker" ? "Took liquidity" : "Provided liquidity"}</span>
                    </th>
                    <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono">{formatPrice(f.priceCents)}</td>
                    <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono">{formatCents(f.notionalCents)}</td>
                    <td className="tabular whitespace-nowrap px-4 py-2 text-right font-mono">{formatCents(f.feeCents)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-2 text-xs text-muted">
            <span data-testid="history-totals">
              {totals!.count} trade{totals!.count === 1 ? "" : "s"} shown · bought {totals!.boughtQty} · sold {totals!.soldQty} · fees{" "}
              <span className="tabular font-mono font-semibold text-fg">{formatCents(totals!.feesCents)}</span>
            </span>
            {next && (
              <button
                type="button"
                onClick={() => void older()}
                disabled={more}
                className="rounded-md border border-line px-2.5 py-1 text-xs font-medium text-fg hover:bg-raised disabled:opacity-60"
              >
                {more ? "Loading…" : "Show older trades"}
              </button>
            )}
          </div>
        </>
      )}
    </section>
  );
}

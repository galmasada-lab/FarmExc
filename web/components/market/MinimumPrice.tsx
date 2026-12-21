"use client";

import { useEffect, useMemo, useState } from "react";
import { useMarket } from "@/components/market/InstrumentsContext";
import { dollars, getPuts, type PutChain } from "@/lib/rules";

type State = { status: "idle" | "loading" } | { status: "error"; message: string } | { status: "ok"; chain: PutChain };

/** Minimum-price (put option) quotes for a futures month, in a farmer's words. */
export function MinimumPrice() {
  const market = useMarket();
  const futures = useMemo(() => market.list.filter((i) => i.month && i.settlementCents), [market.list]);
  const [symbol, setSymbol] = useState("");
  const [st, setSt] = useState<State>({ status: "idle" });
  const chosen = symbol || futures.find((f) => f.product === "WHT")?.symbol || futures[0]?.symbol || "";

  useEffect(() => {
    if (!chosen) return;
    const ac = new AbortController();
    setSt({ status: "loading" });
    getPuts(chosen, ac.signal)
      .then((chain) => setSt({ status: "ok", chain }))
      .catch((e: unknown) => {
        if (!ac.signal.aborted)
          setSt({
            status: "error",
            message: e instanceof Error ? e.message : "unavailable",
          });
      });
    return () => ac.abort();
  }, [chosen]);

  const inst = futures.find((f) => f.symbol === chosen);
  return (
    <div className="space-y-4">
      <label className="block text-sm">
        <span className="block text-xs font-medium text-muted">Crop and delivery month</span>
        <select
          className="mt-1 rounded-md border border-line bg-surface px-2 py-1.5 text-sm"
          value={chosen}
          onChange={(e) => setSymbol(e.target.value)}
          data-testid="minprice-contract"
          disabled={!futures.length}
        >
          {!futures.length && (
            <option value="">{market.status === "error" ? "Contracts unavailable" : "Loading contracts…"}</option>
          )}
          {futures.map((f) => (
            <option key={f.symbol} value={f.symbol}>
              {f.name} · {f.month}
            </option>
          ))}
        </select>
      </label>

      <section className="overflow-x-auto rounded-xl border border-line bg-surface" aria-labelledby="mp-h" tabIndex={0}>
        <h2 id="mp-h" className="border-b border-line px-4 py-2.5 text-base font-semibold">
          {inst ? `Guaranteed minimum prices for ${inst.name}, ${inst.month}` : "Guaranteed minimum prices"}
        </h2>
        {st.status === "loading" || (st.status === "idle" && market.status === "loading") ? (
          <p className="p-4 text-sm text-muted" aria-busy="true">
            Pricing…
          </p>
        ) : st.status === "error" ? (
          <p className="p-4 text-sm" role="status" data-testid="minprice-unavailable">
            Quotes are unavailable right now: {st.message}
          </p>
        ) : st.status === "ok" ? (
          <>
            <table className="w-full text-sm" data-testid="minprice-table">
              <thead className="text-left text-xs text-muted">
                <tr>
                  <th scope="col" className="px-4 py-2 font-medium">
                    Protected price
                  </th>
                  <th scope="col" className="px-4 py-2 font-medium">
                    Cost now
                  </th>
                  <th scope="col" className="px-4 py-2 font-medium">
                    Your minimum after cost
                  </th>
                  <th scope="col" className="px-4 py-2 font-medium">
                    Cost per contract
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {st.chain.quotes.map((q) => (
                  <tr key={q.strikeCents} data-testid="minprice-row">
                    <td className="px-4 py-2 tabular">
                      {dollars(q.strikeCents)}/{st.chain.unit} <span className="text-muted">({q.moneynessPct}%)</span>
                    </td>
                    <td className="px-4 py-2 tabular">
                      {dollars(q.premiumCents)}/{st.chain.unit}
                    </td>
                    <td className="px-4 py-2 tabular font-semibold">
                      {dollars(q.floorCents)}/{st.chain.unit}
                    </td>
                    <td className="px-4 py-2 tabular">{dollars(q.premiumPerContractCents)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {st.chain.quotes[0] && (
              <p className="border-t border-line px-4 py-2 text-xs text-muted">
                Futures price {dollars(st.chain.quotes[0].futuresCents)}/{st.chain.unit}. Protection ends{" "}
                {st.chain.quotes[0].expiry.slice(0, 10)} ({st.chain.quotes[0].daysToExpiry} days). One contract is {st.chain.size}{" "}
                {st.chain.unit}. Black-76 valuation at {st.chain.quotes[0].volPct}% volatility. {st.chain.note}
              </p>
            )}
          </>
        ) : null}
      </section>
    </div>
  );
}

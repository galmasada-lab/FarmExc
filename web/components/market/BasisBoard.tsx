"use client";

import { useEffect, useState } from "react";
import { BASIS_PRODUCTS, dollars, getBasis, type BasisTable } from "@/lib/rules";

type State = { status: "loading" } | { status: "error"; message: string } | { status: "ok"; t: BasisTable };

/** Regional basis: official local cash prices against the FarmExc futures settlement. */
export function BasisBoard() {
  const [product, setProduct] = useState("WHT");
  const [st, setSt] = useState<State>({ status: "loading" });

  useEffect(() => {
    const ac = new AbortController();
    setSt({ status: "loading" });
    getBasis(product, ac.signal)
      .then((t) => setSt({ status: "ok", t }))
      .catch((e: unknown) => {
        if (!ac.signal.aborted) setSt({ status: "error", message: e instanceof Error ? e.message : "unavailable" });
      });
    return () => ac.abort();
  }, [product]);

  return (
    <div className="space-y-4">
      <label className="block text-sm">
        <span className="block text-xs font-medium text-muted">Product</span>
        <select
          className="mt-1 rounded-md border border-line bg-surface px-2 py-1.5 text-sm"
          value={product}
          onChange={(e) => setProduct(e.target.value)}
          data-testid="basis-product"
        >
          {BASIS_PRODUCTS.map(([code, name]) => (
            <option key={code} value={code}>
              {name}
            </option>
          ))}
        </select>
      </label>
      <section className="overflow-x-auto rounded-xl border border-line bg-surface" aria-labelledby="basis-h" tabIndex={0}>
        <h2 id="basis-h" className="border-b border-line px-4 py-2.5 text-base font-semibold">
          {st.status === "ok"
            ? `Basis against ${st.t.futures} at ${dollars(st.t.futuresCents)}/t`
            : "Basis by country and market"}
        </h2>
        {st.status === "loading" ? (
          <p className="p-4 text-sm text-muted" aria-busy="true">
            Loading official prices…
          </p>
        ) : st.status === "error" ? (
          <p className="p-4 text-sm" role="status" data-testid="basis-unavailable">
            The basis is unavailable right now: {st.message}
          </p>
        ) : st.t.rows.length === 0 ? (
          <p className="p-4 text-sm text-muted" data-testid="basis-empty">
            No recent official prices for this product yet.
          </p>
        ) : (
          <table className="w-full text-sm" data-testid="basis-table">
            <thead className="text-left text-xs text-muted">
              <tr>
                <th scope="col" className="px-4 py-2 font-medium">
                  Country / market
                </th>
                <th scope="col" className="px-4 py-2 font-medium">
                  Official price
                </th>
                <th scope="col" className="px-4 py-2 font-medium">
                  Date
                </th>
                <th scope="col" className="px-4 py-2 text-right font-medium">
                  Cash (USD/t)
                </th>
                <th scope="col" className="px-4 py-2 text-right font-medium">
                  Basis (USD/t)
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {st.t.rows.map((r, i) => (
                <tr key={i} data-testid="basis-row">
                  <td className="px-4 py-2">
                    <span className="font-mono">{r.country}</span>
                    {r.market ? ` ${r.market}` : ""}
                    <span className="block text-xs text-muted">
                      {r.item}
                      {r.stage ? ` · ${r.stage}` : ""} · {r.source}
                    </span>
                  </td>
                  <td className="px-4 py-2 tabular whitespace-nowrap">
                    {(r.localValue / 100).toLocaleString("en-US", { maximumFractionDigits: 2 })} {r.currency}/{r.unit}
                  </td>
                  <td className="px-4 py-2 font-mono">{r.period}</td>
                  <td className="px-4 py-2 text-right tabular font-mono">{dollars(r.cashCents)}</td>
                  <td className={`px-4 py-2 text-right tabular font-mono ${r.basisCents < 0 ? "text-down" : "text-up"}`}>
                    {r.basisCents > 0 ? "+" : ""}
                    {dollars(r.basisCents)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {st.status === "ok" && (
          <p className="border-t border-line px-4 py-2 text-xs text-muted">
            {st.t.note}
            {st.t.attributions?.length ? ` Exchange rates: ${st.t.attributions.join("; ")}.` : ""}
          </p>
        )}
      </section>
    </div>
  );
}

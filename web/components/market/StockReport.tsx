"use client";

import { useEffect, useState } from "react";
import { getStocks, stockTotals, type StockReport as Report } from "@/lib/reports";

type State = { status: "loading" } | { status: "error"; message: string } | { status: "ok"; rep: Report };

/** Weekly warehouse stock report (BACKLOG G5). Aggregates only: no account or owner names. */
export function StockReport() {
  const [st, setSt] = useState<State>({ status: "loading" });
  useEffect(() => {
    const ac = new AbortController();
    getStocks(ac.signal)
      .then((rep) => setSt({ status: "ok", rep }))
      .catch((e: unknown) => {
        if (!ac.signal.aborted) setSt({ status: "error", message: e instanceof Error ? e.message : "unavailable" });
      });
    return () => ac.abort();
  }, []);

  if (st.status === "loading")
    return (
      <p className="text-sm text-muted" aria-busy="true">
        Loading the stock report…
      </p>
    );
  if (st.status === "error")
    return (
      <p role="status" className="rounded-lg border border-line bg-raised px-4 py-3 text-sm" data-testid="stocks-unavailable">
        The stock report is unavailable right now: {st.message}
      </p>
    );
  const { rep } = st;
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted" data-testid="stocks-week">
        Week {rep.week} · as of {rep.asOf.slice(0, 16).replace("T", " ")} UTC
      </p>
      {rep.rows.length === 0 ? (
        <p className="rounded-xl border border-line bg-surface p-4 text-sm text-muted" data-testid="stocks-empty">
          No warehouse receipts are outstanding this week.
        </p>
      ) : (
        <>
          <ul className="flex flex-wrap gap-2" aria-label="Totals by product">
            {stockTotals(rep.rows).map((t) => (
              <li key={t.product} className="rounded-lg border border-line bg-surface px-3 py-2 text-sm" data-testid="stock-total">
                <span className="font-semibold">{t.productName}</span>{" "}
                <span className="tabular font-mono">{t.units.toLocaleString("en-US")}</span>{" "}
                <span className="text-muted">units</span>
              </li>
            ))}
          </ul>
          <section className="overflow-x-auto rounded-xl border border-line bg-surface" aria-label="Receipts by product, grade and location" tabIndex={0}>
            <table className="w-full text-sm" data-testid="stocks-table">
              <thead className="text-left text-xs text-muted">
                <tr>
                  <th scope="col" className="px-4 py-2 font-medium">Product</th>
                  <th scope="col" className="px-4 py-2 font-medium">Grade</th>
                  <th scope="col" className="px-4 py-2 font-medium">Location</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Receipts</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Units</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Pledged to deliveries</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {rep.rows.map((r) => (
                  <tr key={`${r.product}|${r.grade}|${r.location}`} data-testid="stock-row">
                    <td className="px-4 py-2">{r.productName || r.product}</td>
                    <td className="px-4 py-2">{r.grade}</td>
                    <td className="px-4 py-2">{r.location}</td>
                    <td className="tabular px-4 py-2 text-right font-mono">{r.receipts}</td>
                    <td className="tabular px-4 py-2 text-right font-mono">{r.units.toLocaleString("en-US")}</td>
                    <td className="tabular px-4 py-2 text-right font-mono">{r.encumbered.toLocaleString("en-US")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        </>
      )}
      <p className="max-w-3xl text-xs text-muted">
        Counts every warehouse receipt that is outstanding (available or pledged to a delivery), grouped by product, grade and
        location. It never names the holder. Receipts are simulated.
      </p>
    </div>
  );
}

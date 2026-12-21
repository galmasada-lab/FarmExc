"use client";

import { useEffect, useState } from "react";
import { adjustment, bpsPct, getRules, type Rulebook as RB } from "@/lib/rules";

type State = { status: "loading" } | { status: "error"; message: string } | { status: "ok"; rb: RB };

/** The public exchange rulebook: settlement, limits, hours, holidays, delivery terms. */
export function Rulebook() {
  const [st, setSt] = useState<State>({ status: "loading" });
  useEffect(() => {
    const ac = new AbortController();
    getRules(ac.signal)
      .then((rb) => setSt({ status: "ok", rb }))
      .catch((e: unknown) => {
        if (!ac.signal.aborted)
          setSt({
            status: "error",
            message: e instanceof Error ? e.message : "unavailable",
          });
      });
    return () => ac.abort();
  }, []);

  if (st.status === "loading")
    return (
      <p className="text-sm text-muted" aria-busy="true">
        Loading the rulebook…
      </p>
    );
  if (st.status === "error")
    return (
      <p className="text-sm" role="status" data-testid="rules-unavailable">
        The rulebook is unavailable right now: {st.message}
      </p>
    );
  const rb = st.rb;
  return (
    <div className="space-y-6">
      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="rb-settle">
        <h2 id="rb-settle" className="text-base font-semibold">
          Settlement price
        </h2>
        <p className="mt-2 max-w-3xl text-sm text-muted" data-testid="rules-methodology">
          {rb.settlementMethodology}
        </p>
      </section>

      <section className="overflow-x-auto rounded-xl border border-line bg-surface" aria-labelledby="rb-products" tabIndex={0}>
        <h2 id="rb-products" className="border-b border-line px-4 py-2.5 text-base font-semibold">
          Hours, daily limits and position limits
        </h2>
        <table className="w-full text-sm" data-testid="rules-table">
          <thead className="text-left text-xs text-muted">
            <tr>
              <th scope="col" className="px-4 py-2 font-medium">
                Product
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Trading hours
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Daily limit
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Spot month
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                One month
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                All months
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Reportable
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Spreads with
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {rb.products.map((p) => (
              <tr key={p.product}>
                <td className="px-4 py-2">
                  <span className="font-mono">{p.product}</span> {p.name}
                </td>
                <td className="px-4 py-2 whitespace-nowrap">{p.hours}</td>
                <td className="px-4 py-2 tabular">{bpsPct(p.limitBps)}</td>
                <td className="px-4 py-2 tabular">{p.positionLimits.spotMonth.toLocaleString("en-US")}</td>
                <td className="px-4 py-2 tabular">{p.positionLimits.oneMonth.toLocaleString("en-US")}</td>
                <td className="px-4 py-2 tabular">{p.positionLimits.allMonths.toLocaleString("en-US")}</td>
                <td className="px-4 py-2 tabular">{p.positionLimits.report}</td>
                <td className="px-4 py-2 font-mono">{p.spreadFamily?.join(", ") || "other months"}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="border-t border-line px-4 py-2 text-xs text-muted">
          Daily limit: a percentage of the previous settlement, raised to {rb.limitExpansionPct}% of normal the day after a
          contract settles at its limit. Position limits are in contracts, net, per account, counting open orders. Futures stop
          trading at {rb.lastDayCloseUtc} UTC on their last trading day (the trading day before the 15th of the month).
        </p>
      </section>

      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="rb-delivery">
        <h2 id="rb-delivery" className="text-base font-semibold">
          Delivery grades and points
        </h2>
        <p className="mt-1 text-sm text-muted">
          The buyer pays the contract price adjusted, per unit, for the grade the inspector certifies and the delivery point of
          the warehouse receipt.
        </p>
        <div className="mt-3 space-y-2">
          {rb.products.map((p) => (
            <details key={p.product} className="rounded-md border border-line px-3 py-2" data-testid="rules-delivery">
              <summary className="cursor-pointer text-sm font-medium">
                {p.name} <span className="font-mono text-muted">{p.product}</span>
              </summary>
              {p.delivery.note && <p className="mt-2 text-sm text-muted">{p.delivery.note}</p>}
              <ul className="mt-2 space-y-1 text-sm">
                {(p.delivery.grades ?? []).map((g) => (
                  <li key={g.name}>
                    <strong>{g.name}</strong> ({adjustment(g.adjustmentCents)}): {g.spec}
                  </li>
                ))}
              </ul>
              {(p.delivery.points ?? []).length > 0 && (
                <ul className="mt-2 space-y-1 text-sm">
                  {(p.delivery.points ?? []).map((pt) => (
                    <li key={pt.name}>
                      {pt.name}, {pt.country}: {adjustment(pt.differentialCents)}
                    </li>
                  ))}
                </ul>
              )}
            </details>
          ))}
        </div>
      </section>

      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="rb-hol">
        <h2 id="rb-hol" className="text-base font-semibold">
          Exchange holidays
        </h2>
        <ul className="mt-2 grid gap-1 text-sm sm:grid-cols-2" data-testid="rules-holidays">
          {rb.holidays.map((h) => (
            <li key={h.date}>
              <span className="font-mono">{h.date.slice(0, 10)}</span> {h.name}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

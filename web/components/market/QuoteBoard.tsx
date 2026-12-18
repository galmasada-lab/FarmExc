"use client";

import Link from "next/link";
import { useMemo, useState } from "react";
import { formatPrice } from "@/lib/money";
import { headlines, monthLabel, todayUTC } from "@/lib/market";
import { GROUPS, type Group } from "@/lib/products";
import { Change } from "./Change";
import { useMarket } from "./InstrumentsContext";

const SHORT: Record<Group, string> = {
  grains: "Grains",
  softs: "Softs",
  livestock: "Livestock",
  inputs: "Inputs",
};

function cents(v: number | undefined) {
  return v != null ? formatPrice(v) : "—";
}

/** Exchange-style quote board: one row per product's front contract, by market group (simulated). */
export function QuoteBoard() {
  const m = useMarket();
  const [group, setGroup] = useState<Group>("grains");
  const rows = useMemo(() => headlines(m.list, todayUTC(), group), [m.list, group]);

  return (
    <div className="min-w-0 overflow-hidden rounded-2xl border border-line bg-surface" data-testid="quote-board">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-4 py-3 sm:px-5">
        <h2 id="board" className="text-xl font-bold">
          Markets today
        </h2>
        <div className="flex flex-wrap gap-1" role="group" aria-label="Market group">
          {GROUPS.map((g) => (
            <button
              key={g.id}
              type="button"
              aria-pressed={group === g.id}
              onClick={() => setGroup(g.id)}
              className={`rounded-lg px-3 py-1.5 text-sm font-semibold ${
                group === g.id ? "bg-brand-soft text-brand" : "text-muted hover:bg-raised hover:text-fg"
              }`}
            >
              {SHORT[g.id]}
            </button>
          ))}
        </div>
      </div>
      <div
        className="relative overflow-x-auto"
        aria-busy={m.status === "loading"}
        tabIndex={0}
        role="region"
        aria-label="Quote board, scrolls sideways on small screens"
      >
        <table className="tabular w-full sm:min-w-[40rem] text-sm">
          <caption className="sr-only">Front-month prices, simulated, US dollars per unit</caption>
          <thead>
            <tr className="text-right text-xs text-muted">
              <th scope="col" className="px-4 py-2 text-left font-semibold sm:px-5">
                Contract
              </th>
              <th scope="col" className="px-3 py-2 font-semibold">
                Last
              </th>
              <th scope="col" className="px-3 py-2 font-semibold">
                Change
              </th>
              <th scope="col" className="hidden px-3 py-2 font-semibold sm:table-cell">
                Bid
              </th>
              <th scope="col" className="hidden px-3 py-2 font-semibold sm:table-cell">
                Ask
              </th>
              <th scope="col" className="hidden px-4 py-2 font-semibold sm:table-cell sm:px-5">
                Settlement
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map(({ product, contract, quote }) => {
              const bps = quote?.changeBps ?? 0;
              const tone = bps > 0 ? "text-up" : bps < 0 ? "text-down" : "text-muted";
              return (
                <tr key={product.code} className="border-t border-line text-right" data-testid={`board-${product.code}`}>
                  <th scope="row" className="px-4 py-2.5 text-left font-normal sm:px-5">
                    {contract ? (
                      <Link
                        href={`/trade/?s=${contract.symbol}`}
                        className="font-mono font-semibold hover:underline"
                      >
                        {contract.symbol}
                      </Link>
                    ) : (
                      <span className="font-mono font-semibold">FX-{product.code}</span>
                    )}
                    <span className="block text-muted sm:ml-2 sm:inline">{product.name}</span>
                    {contract && <span className="ml-2 hidden text-xs text-muted sm:inline">{monthLabel(contract)}</span>}
                    {quote?.halted && <span className="ml-2 rounded bg-raised px-1 text-xs font-semibold">Halted</span>}
                  </th>
                  <td className="px-3 py-2.5 font-mono font-semibold">
                    {quote?.priceCents != null ? formatPrice(quote.priceCents) : m.status === "loading" ? "…" : "—"}
                  </td>
                  <td className={`px-3 py-2.5 pr-4 font-semibold sm:pr-3 ${tone}`}>
                    <Change bps={quote?.changeBps} />
                  </td>
                  <td className="hidden px-3 py-2.5 font-mono sm:table-cell">{cents(contract?.bidCents)}</td>
                  <td className="hidden px-3 py-2.5 font-mono sm:table-cell">{cents(contract?.askCents)}</td>
                  <td className="hidden px-4 py-2.5 font-mono sm:table-cell sm:px-5">{cents(contract?.settlementCents)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-3 text-xs text-muted sm:px-5">
        <span>Simulated prices, US$ per tonne (water per ML, freight per container), front month</span>
        <Link href="/markets/" className="font-semibold text-brand underline-offset-2 hover:underline">
          All contracts
        </Link>
      </div>
    </div>
  );
}

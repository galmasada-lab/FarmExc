"use client";

import Link from "next/link";
import { useMemo } from "react";
import { formatPrice } from "@/lib/money";
import { headlines, heatLevel, monthLabel, todayUTC } from "@/lib/market";
import { GROUPS } from "@/lib/products";
import { Change } from "./Change";
import { useMarket } from "./InstrumentsContext";

const TINT: Record<number, string> = {
  [-3]: "bg-heat-down-3",
  [-2]: "bg-heat-down-2",
  [-1]: "bg-heat-down-1",
  0: "bg-raised",
  1: "bg-heat-up-1",
  2: "bg-heat-up-2",
  3: "bg-heat-up-3",
};

/** Every product's front contract, coloured by its change versus settlement (simulated prices). */
export function Heatmap() {
  const m = useMarket();
  const all = useMemo(() => headlines(m.list, todayUTC()), [m.list]);
  return (
    <div className="space-y-6" aria-busy={m.status === "loading"} data-testid="heatmap">
      {GROUPS.map((g) => (
        <div key={g.id}>
          <h3 className="mb-2 text-sm font-semibold uppercase tracking-wide text-muted">{g.title}</h3>
          <ul className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-7">
            {all
              .filter((h) => h.product.group === g.id)
              .map(({ product, contract, quote }) => {
                const lvl = heatLevel(quote?.changeBps);
                return (
                  <li key={product.code}>
                    <Link
                      href={`/markets/#${product.code}`}
                      data-heat={lvl}
                      data-testid={`heat-${product.code}`}
                      className={`flex h-full flex-col rounded-lg border border-line p-3 text-fg hover:border-fg/40 ${TINT[lvl]}`}
                    >
                      <span className="flex items-baseline justify-between gap-2">
                        <span className="font-mono text-sm font-semibold">FX-{product.code}</span>
                        <span className="text-xs">{contract ? monthLabel(contract) : ""}</span>
                      </span>
                      <span className="mt-0.5 truncate text-xs" title={product.name}>
                        {product.name}
                      </span>
                      <span className="mt-2 flex flex-wrap items-baseline justify-between gap-x-2">
                        <span className="tabular font-mono text-base font-semibold">
                          {quote?.priceCents != null
                            ? formatPrice(quote.priceCents)
                            : m.status === "loading"
                              ? "…"
                              : "No price"}
                        </span>
                        <Change bps={quote?.changeBps} className="text-xs" />
                      </span>
                      {quote?.halted && <span className="mt-1 text-xs font-semibold">Trading halted</span>}
                    </Link>
                  </li>
                );
              })}
          </ul>
        </div>
      ))}
      <p className="text-xs text-muted">
        Front month of each product (spot for dates and water). Price is the last simulated trade, or the settlement
        price if there has been no trade today; colour shows the change from settlement. USD per tonne, megalitre
        (water) or container (freight).
      </p>
    </div>
  );
}

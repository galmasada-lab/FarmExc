"use client";

import type { Trade } from "@/lib/api";
import { formatPrice } from "@/lib/money";

/** HH:MM:SS in UTC. */
export function utcTime(ms: number): string {
  return new Date(ms).toISOString().slice(11, 19);
}

const SHOWN = 30;

/** Recent trades of the selected contract, newest first. */
export function Tape({ ready, trades }: { ready: boolean; trades: Trade[] }) {
  return (
    <section aria-labelledby="tape-h" className="rounded-xl border border-line bg-surface" data-testid="tape">
      <h2 id="tape-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
        Recent trades <span className="font-normal text-muted">(UTC)</span>
      </h2>
      {!ready ? (
        <p className="px-4 py-6 text-sm text-muted" aria-busy="true">
          Loading trades…
        </p>
      ) : !trades.length ? (
        <p className="px-4 py-6 text-sm text-muted">No trades in this contract yet.</p>
      ) : (
        <div className="max-h-80 overflow-y-auto" tabIndex={0} role="region" aria-label="Recent trades, scrollable">
          <table className="w-full text-sm">
            <caption className="sr-only">Last {Math.min(SHOWN, trades.length)} simulated trades, newest first</caption>
            <thead className="sticky top-0 bg-surface">
              <tr className="text-xs text-muted">
                <th scope="col" className="px-4 py-1.5 text-left font-medium">
                  Time
                </th>
                <th scope="col" className="px-2 py-1.5 text-right font-medium">
                  Price
                </th>
                <th scope="col" className="px-2 py-1.5 text-right font-medium">
                  Qty
                </th>
                <th scope="col" className="px-4 py-1.5 text-right font-medium">
                  Aggressor
                </th>
              </tr>
            </thead>
            <tbody>
              {trades.slice(0, SHOWN).map((t) => (
                <tr key={t.id} className="border-t border-line/60" data-testid="tape-row">
                  <td className="tabular px-4 py-1 font-mono text-muted">{utcTime(t.timeMs)}</td>
                  <td className={`tabular px-2 py-1 text-right font-mono ${t.aggressor === "buy" ? "text-up" : "text-down"}`}>
                    {formatPrice(t.priceCents)}
                  </td>
                  <td className="tabular px-2 py-1 text-right font-mono">{t.qty}</td>
                  <td className="px-4 py-1 text-right">
                    <span aria-hidden="true" className="mr-1 text-[0.7em]">
                      {t.aggressor === "buy" ? "▲" : "▼"}
                    </span>
                    {t.aggressor === "buy" ? "Buyer" : "Seller"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

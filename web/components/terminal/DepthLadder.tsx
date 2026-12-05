"use client";

import type { Level } from "@/lib/api";
import { formatPrice } from "@/lib/money";
import type { BookState } from "./useTerminalData";

export const LADDER_LEVELS = 10;

/**
 * Aggregated order book: asks above (best ask at the bottom of the block), bids below (best bid
 * on top), size bars, the spread between them. Choosing a price puts it in the order ticket.
 */
export function DepthLadder({ book, onPick }: { book: BookState; onPick: (priceCents: number) => void }) {
  const asks = book.asks.slice(0, LADDER_LEVELS);
  const bids = book.bids.slice(0, LADDER_LEVELS);
  const max = Math.max(1, ...asks.map((l) => l.qty), ...bids.map((l) => l.qty));
  const bestBid = bids[0]?.priceCents;
  const bestAsk = asks[0]?.priceCents;
  const spread = bestBid !== undefined && bestAsk !== undefined ? bestAsk - bestBid : null;

  const row = (l: Level, side: "bid" | "ask") => {
    const pct = Math.max(4, Math.round((l.qty * 90) / max)); // 90%: the longest bar stays inside the card
    const bar = (
      <span
        aria-hidden="true"
        className={`absolute inset-y-0.5 ${side === "bid" ? "right-0 bg-up/20" : "left-0 bg-down/20"}`}
        style={{ width: `${pct}%` }}
      />
    );
    return (
      <tr key={`${side}-${l.priceCents}`} data-testid={`ladder-${side}`}>
        <td className="tabular relative px-2 py-1 text-right font-mono">
          {side === "bid" && (
            <>
              {bar}
              <span className="relative">{l.qty}</span>
            </>
          )}
        </td>
        <td className="p-0 text-center">
          <button
            type="button"
            onClick={() => onPick(l.priceCents)}
            aria-label={`${formatPrice(l.priceCents)}: ${l.qty} contracts ${side === "bid" ? "bid" : "offered"} by ${l.orders} order${l.orders === 1 ? "" : "s"}. Use as limit price`}
            className={`tabular w-full px-2 py-1 font-mono font-semibold hover:bg-raised ${side === "bid" ? "text-up" : "text-down"}`}
          >
            {formatPrice(l.priceCents)}
          </button>
        </td>
        <td className="tabular relative px-2 py-1 text-left font-mono">
          {side === "ask" && (
            <>
              {bar}
              <span className="relative">{l.qty}</span>
            </>
          )}
        </td>
      </tr>
    );
  };

  return (
    <section aria-labelledby="ladder-h" className="rounded-xl border border-line bg-surface" data-testid="ladder">
      <h2 id="ladder-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
        Order book
      </h2>
      {!book.ready ? (
        <p className="px-4 py-6 text-sm text-muted" aria-busy="true">
          Loading the order book…
        </p>
      ) : !asks.length && !bids.length ? (
        <p className="px-4 py-6 text-sm text-muted" data-testid="ladder-empty">
          No orders in the book yet. A limit order you place will be the first.
        </p>
      ) : (
        <table className="w-full table-fixed text-sm">
          <caption className="sr-only">
            Best {LADDER_LEVELS} price levels on each side, simulated orders. Choose a price to use it in the order
            ticket.
          </caption>
          <thead>
            <tr className="text-xs text-muted">
              <th scope="col" className="px-2 py-1.5 text-right font-medium">
                Bid qty
              </th>
              <th scope="col" className="px-2 py-1.5 text-center font-medium">
                Price
              </th>
              <th scope="col" className="px-2 py-1.5 text-left font-medium">
                Ask qty
              </th>
            </tr>
          </thead>
          <tbody>
            {[...asks].reverse().map((l) => row(l, "ask"))}
            <tr className="border-y border-line bg-raised/60 text-xs text-muted">
              <td colSpan={3} className="px-2 py-1 text-center" data-testid="spread">
                {spread === null ? (bestBid === undefined ? "No bids" : "No offers") : `Spread ${formatPrice(spread)}`}
              </td>
            </tr>
            {bids.map((l) => row(l, "bid"))}
          </tbody>
        </table>
      )}
    </section>
  );
}

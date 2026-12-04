"use client";

import { useMarket } from "./InstrumentsContext";

/** Says when live simulated prices cannot be loaded; silent otherwise. */
export function MarketNotice() {
  const m = useMarket();
  return (
    <div role="status" aria-live="polite">
      {m.status === "error" && (
        <p
          data-testid="market-unavailable"
          className="rounded-lg border border-line bg-raised px-4 py-3 text-sm text-fg"
        >
          Live simulated prices are unavailable right now
          {m.list.length ? "; showing the last prices received." : "."} The page retries every 15 seconds.
        </p>
      )}
    </div>
  );
}

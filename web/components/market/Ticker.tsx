"use client";

import { useEffect, useMemo, useState } from "react";
import { formatPrice } from "@/lib/money";
import { headlines, todayUTC, type Headline } from "@/lib/market";
import { Change } from "./Change";
import { useMarket } from "./InstrumentsContext";

function Item({ h }: { h: Headline }) {
  const q = h.quote;
  const bps = q?.changeBps ?? 0;
  const tone = bps > 0 ? "text-ink-up" : bps < 0 ? "text-ink-down" : "text-ink-muted";
  return (
    <li className="flex shrink-0 items-baseline gap-2 px-3 py-2 text-sm">
      <span className="font-mono text-ink-muted">{h.contract?.symbol ?? `FX-${h.product.code}`}</span>
      <span className="tabular font-mono font-semibold">{q?.priceCents != null ? formatPrice(q.priceCents) : "—"}</span>
      <Change bps={q?.changeBps} className={`text-xs ${tone}`} />
      {q?.halted && <span className="rounded bg-ink-fg/15 px-1 text-xs font-semibold">Halted</span>}
    </li>
  );
}

/** Exchange status at the start of the strip, from the state of the price feed. */
function Status({ status }: { status: "loading" | "ready" | "error" }) {
  const [dot, label] =
    status === "ready"
      ? ["bg-ink-up", "Market live"]
      : status === "error"
        ? ["bg-ink-down", "Prices unavailable"]
        : ["bg-ink-muted", "Connecting"];
  return (
    <span className="flex shrink-0 items-center gap-2 border-r border-ink-fg/15 py-2 pl-4 pr-3 text-xs font-semibold sm:text-sm">
      <span aria-hidden="true" className={`h-2 w-2 rounded-full ${dot}`} />
      <span>
        {label}
        <span className="font-normal text-ink-muted"> · simulated</span>
      </span>
    </span>
  );
}

/** Scrolling strip of front-month prices (simulated), with a pause button. */
export function Ticker() {
  const m = useMarket();
  const items = useMemo(() => headlines(m.list, todayUTC()), [m.list]);
  const [paused, setPaused] = useState(false);
  const [motionOK, setMotionOK] = useState(false);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const update = () => setMotionOK(!mq.matches);
    update();
    mq.addEventListener("change", update);
    return () => mq.removeEventListener("change", update);
  }, []);

  const running = motionOK && !paused;
  return (
    <section aria-label="Price ticker (simulated)" className="bg-ink text-ink-fg" data-testid="ticker">
      <div className="mx-auto flex max-w-page items-center">
        <Status status={m.status} />
        <div
          tabIndex={0}
          role="region"
          aria-label="Front-month prices, simulated"
          // relative: screen-reader-only text is absolutely positioned and must stay inside the
          // scroller, or the page widens to the strip's full length when the strip stops moving.
          className="ticker-scroll relative min-w-0 flex-1 overflow-x-auto"
        >
          <div
            className={`flex w-max ${running ? "ticker-run" : ""}`}
            style={{ ["--ticker-duration" as string]: `${items.length * 4}s` }}
            data-running={running ? "true" : "false"}
          >
            <ul className="flex" aria-busy={m.status === "loading"}>
              {items.map((h) => (
                <Item key={h.product.code} h={h} />
              ))}
            </ul>
            {running && (
              <ul className="flex" aria-hidden="true">
                {items.map((h) => (
                  <Item key={h.product.code} h={h} />
                ))}
              </ul>
            )}
          </div>
        </div>
        {motionOK && (
          <button
            type="button"
            onClick={() => setPaused((p) => !p)}
            aria-pressed={paused}
            data-testid="ticker-pause"
            className="shrink-0 border-l border-ink-fg/15 px-3 py-2 text-xs font-medium text-ink-muted hover:bg-ink-fg/10 hover:text-ink-fg"
          >
            {paused ? "Play" : "Pause"}
            <span className="sr-only"> ticker</span>
          </button>
        )}
      </div>
    </section>
  );
}

"use client";

import { useId } from "react";
import type { Instrument } from "@/lib/api";
import { contractsOf, monthLabel, quoteOf } from "@/lib/market";
import { formatPrice } from "@/lib/money";
import { PRODUCTS } from "@/lib/products";
import { priceBand } from "@/lib/ticket";
import type { StreamStatus } from "@/lib/stream";
import { Change } from "../market/Change";
import type { L1 } from "./useTerminalData";

const STREAM_WORDS: Record<StreamStatus, string> = {
  open: "Live",
  connecting: "Connecting…",
  closed: "Reconnecting…",
};

/** Contract picker and the headline quote of the selected contract. */
export function ContractBar({
  list,
  instrument,
  l1,
  streamStatus,
  onSelect,
}: {
  list: Instrument[];
  instrument: Instrument | undefined;
  l1: L1 | null;
  streamStatus: StreamStatus;
  onSelect: (symbol: string) => void;
}) {
  const ids = { product: useId(), contract: useId() };
  const code = instrument?.product ?? "";
  const contracts = contractsOf(list, code);
  const inst = instrument;
  const merged: Instrument | undefined = inst && {
    ...inst,
    lastCents: l1?.lastCents ?? inst.lastCents,
    bidCents: l1 ? l1.bidCents : inst.bidCents,
    askCents: l1 ? l1.askCents : inst.askCents,
    status: l1?.status ?? inst.status,
  };
  const q = merged ? quoteOf(merged) : undefined;
  const band = merged ? priceBand(merged) : null;
  const sel = "mt-1 w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";

  const stats: [string, React.ReactNode][] = merged
    ? [
        ["Bid", merged.bidCents ? formatPrice(merged.bidCents) : "—"],
        ["Ask", merged.askCents ? formatPrice(merged.askCents) : "—"],
        ["Settlement", merged.settlementCents ? formatPrice(merged.settlementCents) : "—"],
        ["Today's limits", band ? `${formatPrice(band.lo)} – ${formatPrice(band.hi)}` : "—"],
      ]
    : [];

  return (
    <section aria-label="Contract" className="rounded-xl border border-line bg-surface p-4">
      <div className="flex flex-col gap-4 lg:flex-row lg:items-end">
        <div className="grid grid-cols-2 gap-3 lg:w-[26rem] lg:shrink-0">
          <div>
            <label htmlFor={ids.product} className="block text-xs font-medium text-muted">
              Product
            </label>
            <select
              id={ids.product}
              className={sel}
              value={code}
              onChange={(e) => {
                const first = contractsOf(list, e.target.value);
                const pick = first.find((i) => i.month) ?? first[0];
                if (pick) onSelect(pick.symbol);
              }}
            >
              {!code && <option value="">Loading…</option>}
              {PRODUCTS.map((p) => (
                <option key={p.code} value={p.code}>
                  {p.name}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor={ids.contract} className="block text-xs font-medium text-muted">
              Contract
            </label>
            <select
              id={ids.contract}
              className={sel}
              value={inst?.symbol ?? ""}
              onChange={(e) => onSelect(e.target.value)}
              data-testid="contract-select"
            >
              {!inst && <option value="">Loading…</option>}
              {contracts.map((c) => (
                <option key={c.symbol} value={c.symbol}>
                  {c.month ? `${monthLabel(c)} · ${c.symbol.split("-").at(-1)}` : "Spot"}
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className="flex min-w-0 flex-1 flex-wrap items-end gap-x-6 gap-y-3" data-testid="quote">
          <div className="min-w-0">
            <p className="text-xs font-medium text-muted">
              <span className="font-mono">{inst?.symbol ?? "…"}</span> · last
            </p>
            <p className="flex flex-wrap items-baseline gap-x-2">
              <span className="tabular font-mono text-2xl font-semibold" data-testid="last-price">
                {q?.priceCents != null ? formatPrice(q.priceCents) : "…"}
              </span>
              <Change bps={q?.changeBps} className="text-sm" />
              {q && !q.traded && <span className="text-xs text-muted">settlement, no trade yet</span>}
            </p>
          </div>
          <dl className="grid grid-cols-2 gap-x-6 gap-y-1 text-sm sm:flex sm:flex-wrap">
            {stats.map(([k, v]) => (
              <div key={k}>
                <dt className="text-xs text-muted">{k}</dt>
                <dd className="tabular whitespace-nowrap font-mono">{v}</dd>
              </div>
            ))}
          </dl>
          <div className="flex items-center gap-3 text-xs sm:ml-auto">
            {q?.halted && (
              <span className="rounded bg-down/15 px-2 py-1 font-semibold text-down" data-testid="halted">
                Trading halted
              </span>
            )}
            <span className="flex items-center gap-1.5 text-muted" role="status" data-testid="stream-status">
              <span
                aria-hidden="true"
                className={`inline-block h-2 w-2 rounded-full ${streamStatus === "open" ? "bg-up" : "bg-muted"}`}
              />
              {STREAM_WORDS[streamStatus]}
            </span>
          </div>
        </div>
      </div>
      {inst && (
        <p className="mt-3 text-xs text-muted">
          {inst.name} · {inst.size} {inst.unit === "t" ? "t" : inst.unit} per contract · USD per {inst.unit === "t" ? "tonne" : inst.unit} ·
          tick {formatPrice(inst.tickCents)} · {inst.match === "pro-rata" ? "pro-rata" : "price-time"} matching ·{" "}
          {inst.month ? `last trading day ${inst.lastTradingDay}` : "spot, T+2 delivery through escrow"} · simulated prices
        </p>
      )}
    </section>
  );
}

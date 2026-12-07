"use client";

import { useId, useState } from "react";
import { haltInstrument, haltReasonProblem, resumeInstrument } from "@/lib/admin";
import type { Instrument } from "@/lib/api";
import { formatPrice } from "@/lib/money";
import { PRODUCTS } from "@/lib/products";
import { useInstruments } from "@/lib/useInstruments";
import { btnSm, card, danger, field } from "./ui";

function Row({ i, status, token, onStatus }: { i: Instrument; status: string; token: string; onStatus: (s: string, msg: string) => void }) {
  const ids = { reason: useId(), err: useId() };
  const [halting, setHalting] = useState(false);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const halted = status === "halted";

  const act = async (fn: () => Promise<{ status: string }>, msg: string) => {
    setBusy(true);
    setError(null);
    try {
      const r = await fn();
      setHalting(false);
      setReason("");
      onStatus(r.status, msg);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The request could not be sent.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <li className="px-4 py-2.5" data-testid="mc-row">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <span className="min-w-0">
          <span className="font-mono text-sm font-semibold">{i.symbol}</span>{" "}
          <span className={`ml-1 rounded-full border px-2 py-0.5 text-xs ${halted ? "border-down/60 font-semibold text-down" : "border-line text-muted"}`} data-testid="mc-status">
            {halted ? "Halted" : "Open"}
          </span>
          <span className="ml-2 text-xs text-muted">
            last {i.lastCents !== undefined ? formatPrice(i.lastCents) : "—"} · settle {i.settlementCents !== undefined ? formatPrice(i.settlementCents) : "—"}
          </span>
        </span>
        {halted ? (
          <button type="button" className={btnSm} disabled={busy} onClick={() => void act(() => resumeInstrument(token, i.symbol), `${i.symbol} resumed.`)}>
            {busy ? "Resuming…" : "Resume trading"}
          </button>
        ) : (
          !halting && (
            <button type="button" className={btnSm} onClick={() => setHalting(true)}>
              Halt…
            </button>
          )
        )}
      </div>
      {halting && !halted && (
        <form
          className="mt-2 flex flex-wrap items-end gap-2"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            const p = haltReasonProblem(reason);
            if (p) return setError(p);
            void act(() => haltInstrument(token, i.symbol, reason.trim()), `${i.symbol} halted.`);
          }}
        >
          <div className="min-w-0 flex-1 basis-56">
            <label htmlFor={ids.reason} className="block text-xs text-muted">
              Reason (recorded in the journal)
            </label>
            <input
              id={ids.reason}
              value={reason}
              maxLength={120}
              onChange={(e) => setReason(e.target.value)}
              className={field}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? ids.err : undefined}
            />
          </div>
          <button type="submit" className={danger} disabled={busy}>
            {busy ? "Halting…" : `Halt ${i.symbol}`}
          </button>
          <button type="button" className={btnSm} onClick={() => setHalting(false)}>
            Cancel
          </button>
        </form>
      )}
      {error && (
        <p id={ids.err} role="alert" className="mt-1 text-sm text-down">
          {error}
        </p>
      )}
    </li>
  );
}

/** Circuit-breaker overrides: halt or resume any listed contract. */
export function MarketControls({ token }: { token: string }) {
  const market = useInstruments();
  const productId = useId();
  const [product, setProduct] = useState("WHT");
  const [overrides, setOverrides] = useState<Record<string, string>>({});
  const [notice, setNotice] = useState<string | null>(null);
  const statusOf = (i: Instrument) => overrides[i.symbol] ?? i.status;
  const halted = market.list.filter((i) => statusOf(i) === "halted");
  const rows =
    product === "halted"
      ? halted
      : market.list.filter((i) => i.product === product).sort((a, b) => (a.month ?? "").localeCompare(b.month ?? "") || a.symbol.localeCompare(b.symbol));

  return (
    <section aria-labelledby="mc-h" className={card} data-testid="market-controls">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <h2 id="mc-h" className="text-sm font-semibold">
          Market controls{" "}
          <span className="font-normal text-muted" data-testid="mc-halted-count">
            ({halted.length} halted)
          </span>
        </h2>
        <div className="flex items-center gap-2">
          <label htmlFor={productId} className="text-xs text-muted">
            Show
          </label>
          <select id={productId} value={product} onChange={(e) => setProduct(e.target.value)} className="rounded-md border border-line bg-bg px-2 py-1 text-xs text-fg">
            <option value="halted">Halted contracts</option>
            {PRODUCTS.map((p) => (
              <option key={p.code} value={p.code}>
                {p.code} · {p.name}
              </option>
            ))}
          </select>
        </div>
      </div>
      {notice && (
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="mc-notice">
          {notice}
        </p>
      )}
      {market.status === "error" && !market.list.length ? (
        <p className="p-4 text-sm">Contracts are unavailable: {market.message}</p>
      ) : !market.list.length ? (
        <p className="p-4 text-sm text-muted" aria-busy="true">
          Loading contracts…
        </p>
      ) : !rows.length ? (
        <p className="p-4 text-sm text-muted" data-testid="mc-none">
          No contract is halted.
        </p>
      ) : (
        <ul className="divide-y divide-line">
          {rows.map((i) => (
            <Row
              key={i.symbol}
              i={i}
              status={statusOf(i)}
              token={token}
              onStatus={(s, msg) => {
                setOverrides((o) => ({ ...o, [i.symbol]: s }));
                setNotice(msg);
              }}
            />
          ))}
        </ul>
      )}
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        A halt stops matching in that contract only; new orders are refused until it is resumed. The automatic circuit breaker halts a contract
        by itself when a trade would move the price too far; resuming is always an operator decision.
      </p>
    </section>
  );
}

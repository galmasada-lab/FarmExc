"use client";

import { useId, useState } from "react";
import { amendOrder, cancelOrder, type Instrument, type OpenOrder, type Session } from "@/lib/api";
import { formatPrice, parsePriceToCents } from "@/lib/money";
import { TYPE_LABELS, priceBand, summarise, type EventSummary } from "@/lib/ticket";
import type { Loadable } from "./useTerminalData";

const btn = "rounded-md border border-line px-2.5 py-1 text-xs font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1 font-mono text-sm text-fg aria-[invalid=true]:border-down";

function AmendForm({
  order,
  instrument,
  token,
  onDone,
  onClose,
}: {
  order: OpenOrder;
  instrument: Instrument | undefined;
  token: string;
  onDone: (r: EventSummary) => void;
  onClose: () => void;
}) {
  const ids = { price: useId(), qty: useId(), err: useId() };
  const [price, setPrice] = useState(order.priceCents ? formatPrice(order.priceCents).replace(/,/g, "") : "");
  const [qty, setQty] = useState(String(order.qty - order.filledQty));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    const cents = parsePriceToCents(price);
    const left = /^\d+$/.test(qty.trim()) ? Number(qty.trim()) : NaN;
    const tick = instrument?.tickCents ?? 1;
    const band = instrument ? priceBand(instrument) : null;
    if (cents === null || cents <= 0 || cents % tick !== 0) return setError(`Enter a price on the ${formatPrice(tick)} tick.`);
    if (band && (cents < band.lo || cents > band.hi))
      return setError(`Today's limits are ${formatPrice(band.lo)} to ${formatPrice(band.hi)}.`);
    if (!(left >= 1)) return setError("Enter how many contracts should remain open (1 or more).");
    setBusy(true);
    try {
      // The exchange takes the new total quantity: what is already filled plus what stays open.
      const ev = await amendOrder(token, order.symbol, order.orderId, cents, order.filledQty + left);
      onDone(summarise(ev));
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The amendment could not be sent.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={save} noValidate className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-[1fr_1fr_auto_auto] sm:items-end">
      <div>
        <label htmlFor={ids.price} className="block text-xs text-muted">
          New price
        </label>
        <input id={ids.price} value={price} onChange={(e) => setPrice(e.target.value)} inputMode="decimal" className={field} aria-invalid={error ? true : undefined} aria-describedby={error ? ids.err : undefined} />
      </div>
      <div>
        <label htmlFor={ids.qty} className="block text-xs text-muted">
          Open quantity
        </label>
        <input id={ids.qty} value={qty} onChange={(e) => setQty(e.target.value)} inputMode="numeric" className={field} aria-invalid={error ? true : undefined} aria-describedby={error ? ids.err : undefined} />
      </div>
      <button type="submit" className={`${btn} bg-raised`} disabled={busy}>
        {busy ? "Saving…" : "Save"}
      </button>
      <button type="button" className={btn} onClick={onClose}>
        Keep as is
      </button>
      {error && (
        <p id={ids.err} className="col-span-full text-sm text-down">
          {error}
        </p>
      )}
      <p className="col-span-full text-xs text-muted">
        Lowering only the quantity keeps the order&apos;s place in the queue; a new price or a larger quantity moves it to
        the back.
      </p>
    </form>
  );
}

/** The account's open orders (all contracts) with amend and cancel. */
export function OpenOrders({
  orders,
  instruments,
  session,
  onChanged,
}: {
  orders: Loadable<OpenOrder[]>;
  instruments: Instrument[];
  session: Session | null;
  onChanged: () => void;
}) {
  const [editing, setEditing] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [result, setResult] = useState<EventSummary | null>(null);
  const list = orders.status === "loading" ? undefined : orders.value;
  const bySymbol = new Map(instruments.map((i) => [i.symbol, i]));

  const cancel = async (o: OpenOrder) => {
    if (!session) return;
    const key = `${o.symbol}/${o.orderId}`;
    setBusy(key);
    setResult(null);
    try {
      setResult(summarise(await cancelOrder(session.token, o.symbol, o.orderId)));
    } catch (err) {
      setResult({ tone: "error", text: err instanceof Error ? err.message : "The cancellation could not be sent." });
    } finally {
      setBusy(null);
      onChanged();
    }
  };

  return (
    <section aria-labelledby="orders-h" className="rounded-xl border border-line bg-surface" data-testid="open-orders">
      <h2 id="orders-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
        Open orders {list && list.length > 0 && <span className="font-normal text-muted">({list.length})</span>}
      </h2>
      <div className="p-4">
        {!session ? (
          <p className="text-sm text-muted">Your working orders appear here once you have a paper account.</p>
        ) : !list ? (
          orders.status === "error" ? (
            <p className="text-sm">Open orders are unavailable: {orders.message}</p>
          ) : (
            <p className="text-sm text-muted" aria-busy="true">
              Loading your orders…
            </p>
          )
        ) : !list.length ? (
          <p className="text-sm text-muted" data-testid="no-orders">
            No open orders.
          </p>
        ) : (
          <ul className="divide-y divide-line">
            {list.map((o) => {
              const key = `${o.symbol}/${o.orderId}`;
              return (
                <li key={key} className="py-2 first:pt-0 last:pb-0" data-testid="open-order">
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                    <span className={`font-semibold ${o.side === "buy" ? "text-up" : "text-down"}`}>
                      {o.side === "buy" ? "Buy" : "Sell"}
                    </span>{" "}
                    <span className="tabular font-mono">
                      {o.qty - o.filledQty}
                      {o.filledQty > 0 && <span className="text-muted"> of {o.qty}</span>}
                    </span>{" "}
                    <span className="font-mono">{o.symbol}</span>
                    {o.priceCents ? " " : ""}
                    <span className="tabular font-mono">{o.priceCents ? `@ ${formatPrice(o.priceCents)}` : ""}</span>{" "}
                    <span className="text-xs text-muted">
                      {TYPE_LABELS[o.type] ?? o.type} · #{o.orderId}
                    </span>
                    <span className="ml-auto flex gap-2">
                      {(o.type === "limit" || o.type === "stop_limit") && (
                        <button
                          type="button"
                          className={btn}
                          aria-expanded={editing === key}
                          onClick={() => setEditing(editing === key ? null : key)}
                          aria-label={`Amend order ${o.orderId}`}
                        >
                          Amend
                        </button>
                      )}
                      <button
                        type="button"
                        className={btn}
                        disabled={busy === key}
                        onClick={() => void cancel(o)}
                        aria-label={`Cancel order ${o.orderId}`}
                      >
                        {busy === key ? "Cancelling…" : "Cancel"}
                      </button>
                    </span>
                  </div>
                  {editing === key && session && (
                    <AmendForm
                      order={o}
                      instrument={bySymbol.get(o.symbol)}
                      token={session.token}
                      onDone={(r) => {
                        setResult(r);
                        onChanged();
                      }}
                      onClose={() => setEditing(null)}
                    />
                  )}
                </li>
              );
            })}
          </ul>
        )}
        <div aria-live="polite" role="status" data-testid="orders-result">
          {result && (
            <p className={`mt-3 text-sm ${result.tone === "error" ? "text-down" : "text-muted"}`}>{result.text}</p>
          )}
        </div>
      </div>
    </section>
  );
}

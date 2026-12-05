"use client";

import Link from "next/link";
import { useEffect, useId, useState } from "react";
import {
  ApiError,
  placeOrder,
  previewOrder,
  type Instrument,
  type OrderPreview,
  type OrderType,
  type Session,
  type TIF,
} from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import {
  TIF_LABELS,
  TYPE_LABELS,
  buildOrder,
  needsPrice,
  needsStop,
  stepPrice,
  summarise,
  type EventSummary,
  type TicketInput,
} from "@/lib/ticket";

const input =
  "w-full rounded-md border border-line bg-bg px-3 py-2 font-mono text-fg aria-[invalid=true]:border-down";
const select = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";

type PreviewState =
  | { status: "idle" }
  | { status: "loading" }
  | { status: "ready"; p: OrderPreview }
  | { status: "error"; message: string };

/** Order entry with a live margin preview from the exchange's own pre-trade check. */
export function OrderTicket({
  instrument,
  session,
  ticket,
  setTicket,
  positionQty,
  onDone,
}: {
  instrument: Instrument | undefined;
  session: Session | null;
  ticket: TicketInput;
  setTicket: (t: TicketInput) => void;
  positionQty: number;
  onDone: () => void;
}) {
  const ids = {
    type: useId(),
    tif: useId(),
    price: useId(),
    priceErr: useId(),
    stop: useId(),
    stopErr: useId(),
    qty: useId(),
    qtyErr: useId(),
  };
  const [touched, setTouched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<EventSummary | null>(null);
  const [preview, setPreview] = useState<PreviewState>({ status: "idle" });
  const built = instrument ? buildOrder(instrument, ticket) : null;
  const reqKey = built?.ok ? JSON.stringify(built.req) : "";
  const token = session?.token;

  // Ask the exchange what the order would do to the account, 300 ms after the last change.
  useEffect(() => {
    if (!reqKey || !token) {
      setPreview({ status: "idle" });
      return;
    }
    const ctl = new AbortController();
    setPreview({ status: "loading" });
    const t = setTimeout(() => {
      previewOrder(token, JSON.parse(reqKey), ctl.signal)
        .then((p) => setPreview({ status: "ready", p }))
        .catch((e) => {
          if (e instanceof DOMException && e.name === "AbortError") return;
          setPreview({ status: "error", message: e instanceof Error ? e.message : "Preview unavailable." });
        });
    }, 300);
    return () => {
      clearTimeout(t);
      ctl.abort();
    };
  }, [reqKey, token]);

  const set = (patch: Partial<TicketInput>) => {
    setResult(null);
    setTicket({ ...ticket, ...patch });
  };

  if (!session) {
    return (
      <section aria-labelledby="ticket-h" className="rounded-xl border border-line bg-surface p-4" data-testid="ticket">
        <h2 id="ticket-h" className="text-sm font-semibold">
          Place an order
        </h2>
        <p className="mt-2 text-sm text-muted">
          Open a free paper-money account to trade. You get $1,000,000 of simulated money; nothing here is real.
        </p>
        <Link
          href="/start/"
          className="mt-4 inline-block rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90"
          data-testid="ticket-signin"
        >
          Open paper account
        </Link>
      </section>
    );
  }

  const errors = touched && built && !built.ok ? built.errors : {};
  const halted = instrument?.status === "halted";
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (!built?.ok || busy) return;
    setBusy(true);
    setResult(null);
    try {
      const ev = await placeOrder(session.token, built.req);
      setResult(summarise(ev));
      setTouched(false);
    } catch (err) {
      setResult({
        tone: "error",
        text:
          err instanceof ApiError && err.status === 401
            ? "Your session has expired. Open your paper account again to continue."
            : err instanceof Error
              ? err.message
              : "The order could not be sent.",
      });
    } finally {
      setBusy(false);
      onDone();
    }
  };

  const sideBtn = (s: "buy" | "sell") => {
    const on = ticket.side === s;
    return (
      <label
        className={`flex cursor-pointer items-center justify-center rounded-md border px-3 py-2 text-sm font-semibold has-[:focus-visible]:outline has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-brand ${
          on
            ? s === "buy"
              ? "border-up bg-up text-brand-fg"
              : "border-down bg-down text-white dark:text-bg"
            : "border-line text-fg hover:bg-raised"
        }`}
      >
        <input
          type="radio"
          name="side"
          value={s}
          checked={on}
          onChange={() => set({ side: s })}
          className="sr-only"
        />
        {s === "buy" ? "Buy" : "Sell"}
      </label>
    );
  };

  const priceField = (which: "price" | "stopPrice") => {
    const id = which === "price" ? ids.price : ids.stop;
    const errId = which === "price" ? ids.priceErr : ids.stopErr;
    const err = errors[which];
    const label = which === "price" ? "Limit price" : "Stop price";
    return (
      <div>
        <label htmlFor={id} className="block text-xs font-medium text-muted">
          {label} <span className="font-normal">(USD per {instrument?.unit === "t" ? "tonne" : instrument?.unit})</span>
        </label>
        <div className="mt-1 flex gap-1">
          <button
            type="button"
            className="shrink-0 rounded-md border border-line px-3 font-mono hover:bg-raised"
            aria-label={`${label}: one tick lower`}
            onClick={() => instrument && set({ [which]: stepPrice(ticket[which], instrument, -1) })}
          >
            −
          </button>
          <input
            id={id}
            inputMode="decimal"
            autoComplete="off"
            value={ticket[which]}
            onChange={(e) => set({ [which]: e.target.value })}
            aria-invalid={err ? true : undefined}
            aria-describedby={err ? errId : undefined}
            className={`${input} min-w-0 text-right`}
          />
          <button
            type="button"
            className="shrink-0 rounded-md border border-line px-3 font-mono hover:bg-raised"
            aria-label={`${label}: one tick higher`}
            onClick={() => instrument && set({ [which]: stepPrice(ticket[which], instrument, 1) })}
          >
            +
          </button>
        </div>
        {err && (
          <p id={errId} className="mt-1 text-sm text-down">
            {err}
          </p>
        )}
      </div>
    );
  };

  const p = preview.status === "ready" ? preview.p : null;
  return (
    <section aria-labelledby="ticket-h" className="rounded-xl border border-line bg-surface p-4" data-testid="ticket">
      <div className="flex items-baseline justify-between gap-2">
        <h2 id="ticket-h" className="text-sm font-semibold">
          Place an order
        </h2>
        <span className="text-xs text-muted" data-testid="ticket-position">
          Position: <span className="tabular font-mono text-fg">{positionQty > 0 ? `+${positionQty}` : positionQty}</span>
        </span>
      </div>
      <form onSubmit={submit} noValidate className="mt-3 space-y-3">
        <fieldset>
          <legend className="sr-only">Side</legend>
          <div className="grid grid-cols-2 gap-2">
            {sideBtn("buy")}
            {sideBtn("sell")}
          </div>
        </fieldset>
        <div className="grid grid-cols-2 gap-2">
          <div>
            <label htmlFor={ids.type} className="block text-xs font-medium text-muted">
              Order type
            </label>
            <select
              id={ids.type}
              value={ticket.type}
              onChange={(e) => set({ type: e.target.value as OrderType })}
              className={`${select} mt-1`}
            >
              {(Object.keys(TYPE_LABELS) as OrderType[]).map((t) => (
                <option key={t} value={t}>
                  {TYPE_LABELS[t]}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor={ids.tif} className="block text-xs font-medium text-muted">
              Time in force
            </label>
            <select
              id={ids.tif}
              value={ticket.tif}
              onChange={(e) => set({ tif: e.target.value as TIF })}
              className={`${select} mt-1`}
            >
              {(Object.keys(TIF_LABELS) as TIF[]).map((t) => (
                <option key={t} value={t}>
                  {TIF_LABELS[t]}
                </option>
              ))}
            </select>
          </div>
        </div>
        {needsStop(ticket.type) && priceField("stopPrice")}
        {needsPrice(ticket.type) && priceField("price")}
        <div>
          <label htmlFor={ids.qty} className="block text-xs font-medium text-muted">
            Quantity <span className="font-normal">(contracts of {instrument ? `${instrument.size} ${instrument.unit}` : "…"})</span>
          </label>
          <input
            id={ids.qty}
            inputMode="numeric"
            autoComplete="off"
            value={ticket.qty}
            onChange={(e) => set({ qty: e.target.value })}
            aria-invalid={errors.qty ? true : undefined}
            aria-describedby={errors.qty ? ids.qtyErr : undefined}
            className={`${input} mt-1 text-right`}
          />
          {errors.qty && (
            <p id={ids.qtyErr} className="mt-1 text-sm text-down">
              {errors.qty}
            </p>
          )}
        </div>

        <div className="rounded-lg border border-line bg-raised/60 p-3 text-sm" aria-live="polite" data-testid="preview">
          {preview.status === "idle" && <p className="text-muted">Complete the order to see its margin.</p>}
          {preview.status === "loading" && <p className="text-muted">Checking margin…</p>}
          {preview.status === "error" && <p className="text-muted">Margin preview unavailable: {preview.message}</p>}
          {p && (
            <>
              <dl className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-1">
                <dt className="text-muted">Contract value</dt>
                <dd className="tabular text-right font-mono">{p.notionalCents ? formatCents(p.notionalCents) : "at market"}</dd>
                <dt className="text-muted">Initial margin</dt>
                <dd className="tabular text-right font-mono" data-testid="preview-margin">
                  {formatCents(p.before.initialMarginCents)} → {formatCents(p.after.initialMarginCents)}
                </dd>
                <dt className="text-muted">Available after</dt>
                <dd className="tabular text-right font-mono">{formatCents(p.after.availableCents)}</dd>
                <dt className="text-muted">Fees, at most</dt>
                <dd className="tabular text-right font-mono">{formatCents(p.maxFeeCents)}</dd>
              </dl>
              {!p.accepted && (
                <p className="mt-2 font-medium text-down" data-testid="preview-refused">
                  The exchange would refuse this order now: {p.reason}
                </p>
              )}
            </>
          )}
        </div>

        <button
          type="submit"
          disabled={busy || halted || !instrument}
          className={`w-full rounded-md px-4 py-2.5 text-sm font-semibold disabled:opacity-60 ${
            ticket.side === "buy" ? "bg-up text-brand-fg" : "bg-down text-white dark:text-bg"
          } hover:opacity-90`}
          data-testid="ticket-submit"
        >
          {busy
            ? "Sending…"
            : halted
              ? "Trading halted"
              : `${ticket.side === "buy" ? "Buy" : "Sell"} ${built?.ok ? built.req.qty : ""} ${instrument?.symbol ?? ""}${
                  built?.ok && built.req.priceCents ? ` @ ${formatPrice(built.req.priceCents)}` : ""
                }`.replace(/\s+/g, " ")}
        </button>
        <div aria-live="polite" role="status" data-testid="ticket-result">
          {result && (
            <p
              className={`rounded-lg border px-3 py-2 text-sm ${
                result.tone === "error" ? "border-down/50 text-down" : result.tone === "warn" ? "border-line" : "border-up/50"
              }`}
            >
              {result.text}
            </p>
          )}
        </div>
        <p className="text-xs text-muted">Paper money on a simulated market. Orders are matched against simulated orders only.</p>
      </form>
    </section>
  );
}

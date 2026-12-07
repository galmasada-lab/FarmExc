"use client";

import { useId, useState } from "react";
import { acceptEscrow, disputeEscrow, shipEscrow, type Escrow, type Receipt } from "@/lib/api";
import { formatCents } from "@/lib/money";
import { actionsFor, reasonProblem, shippableReceipts } from "@/lib/portfolio";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const primary = "rounded-md bg-brand px-3 py-1.5 text-sm font-semibold text-brand-fg hover:brightness-95 disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";

type Mode = "idle" | "confirm-accept" | "dispute";

/**
 * The buttons for what this account can do on one delivery now: the seller ships a warehouse
 * receipt; the buyer accepts inspected goods or disputes them. The server checks every rule again.
 */
export function DeliveryActions({
  escrow,
  account,
  receipts,
  token,
  onDone,
}: {
  escrow: Escrow;
  account: string;
  receipts: Receipt[] | undefined;
  token: string;
  onDone: (message: string) => void;
}) {
  const ids = { receipt: useId(), reason: useId(), err: useId() };
  const actions = actionsFor(escrow, account);
  const candidates = receipts ? shippableReceipts(escrow, receipts) : [];
  const [mode, setMode] = useState<Mode>("idle");
  const [receiptId, setReceiptId] = useState<string>("");
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  if (!actions.length) return null;

  const run = async (fn: () => Promise<unknown>, message: string) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      setMode("idle");
      setReason("");
      onDone(message);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The request could not be sent.");
    } finally {
      setBusy(false);
    }
  };

  const chosen = receiptId || (candidates[0] ? String(candidates[0].id) : "");

  if (actions.includes("ship")) {
    if (!receipts) return null;
    if (!candidates.length)
      return (
        <p className="mt-2 rounded-md bg-raised px-3 py-2 text-sm" data-testid="ship-none">
          You hold no free warehouse receipt for {escrow.product} with at least {escrow.units} units. In the simulation the exchange
          operator issues receipts to sellers; once you hold one, you can ship it here.
        </p>
      );
    const pick = candidates.find((r) => String(r.id) === chosen);
    return (
      <form
        className="mt-2 flex flex-wrap items-end gap-2"
        data-testid="ship-form"
        onSubmit={(e) => {
          e.preventDefault();
          void run(() => shipEscrow(token, escrow.id, Number(chosen)), `Receipt #${chosen} shipped for delivery ${escrow.id}.`);
        }}
      >
        <div className="min-w-0 flex-1 basis-56">
          <label htmlFor={ids.receipt} className="block text-xs text-muted">
            Warehouse receipt to deliver
          </label>
          <select id={ids.receipt} value={chosen} onChange={(e) => setReceiptId(e.target.value)} className={field}>
            {candidates.map((r) => (
              <option key={r.id} value={r.id}>
                #{r.id} · {r.units} units · {r.grade} · {r.warehouse}
              </option>
            ))}
          </select>
        </div>
        <button type="submit" className={primary} disabled={busy}>
          {busy ? "Shipping…" : "Ship receipt"}
        </button>
        {pick && pick.units > escrow.units && (
          <p className="basis-full text-xs text-muted">
            The receipt is split: {escrow.units} units go to the buyer, {pick.units - escrow.units} stay with you.
          </p>
        )}
        {error && (
          <p role="alert" className="basis-full text-sm text-down">
            {error}
          </p>
        )}
      </form>
    );
  }

  return (
    <div className="mt-2" data-testid="buyer-actions">
      {mode === "idle" && (
        <div className="flex flex-wrap gap-2">
          {actions.includes("accept") && (
            <button type="button" className={primary} onClick={() => setMode("confirm-accept")}>
              Accept goods
            </button>
          )}
          <button type="button" className={btn} onClick={() => setMode("dispute")}>
            Raise a dispute
          </button>
        </div>
      )}
      {mode === "confirm-accept" && (
        <div className="rounded-md border border-line p-3" role="group" aria-label="Confirm acceptance">
          <p className="text-sm">
            Accept the goods and release <span className="tabular font-mono font-semibold">{formatCents(escrow.notionalCents)}</span> to the
            seller? The warehouse receipt becomes yours. This cannot be undone.
          </p>
          <div className="mt-2 flex flex-wrap gap-2">
            <button
              type="button"
              className={primary}
              disabled={busy}
              onClick={() => void run(() => acceptEscrow(token, escrow.id), `Delivery ${escrow.id} completed: the receipt is yours.`)}
            >
              {busy ? "Accepting…" : "Yes, accept and pay"}
            </button>
            <button type="button" className={btn} onClick={() => setMode("idle")} disabled={busy}>
              Not yet
            </button>
          </div>
        </div>
      )}
      {mode === "dispute" && (
        <form
          className="rounded-md border border-line p-3"
          data-testid="dispute-form"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            const p = reasonProblem(reason);
            if (p) return setError(p);
            void run(() => disputeEscrow(token, escrow.id, reason.trim()), `Dispute raised on delivery ${escrow.id}; the exchange operator will decide.`);
          }}
        >
          <label htmlFor={ids.reason} className="block text-sm font-medium">
            What is wrong with the goods?
          </label>
          <input
            id={ids.reason}
            value={reason}
            maxLength={80}
            onChange={(e) => setReason(e.target.value)}
            placeholder="e.g. wrong grade, too wet"
            className={`mt-1 ${field}`}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? ids.err : undefined}
          />
          <p className="mt-1 text-xs text-muted">The money stays in escrow while the exchange operator reviews it.</p>
          <div className="mt-2 flex flex-wrap gap-2">
            <button type="submit" className={primary} disabled={busy}>
              {busy ? "Sending…" : "Send dispute"}
            </button>
            <button
              type="button"
              className={btn}
              disabled={busy}
              onClick={() => {
                setMode("idle");
                setError(null);
              }}
            >
              Cancel
            </button>
          </div>
        </form>
      )}
      {error && (
        <p id={ids.err} role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
    </div>
  );
}

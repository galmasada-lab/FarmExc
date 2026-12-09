"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { SplitBreakdown } from "@/components/money/SplitBreakdown";
import { dealEscrowAction, getDealEscrows, type DealAction, type DealEscrow } from "@/lib/admin";
import { formatMinor, previewSettlement } from "@/lib/fees";
import { parsePriceToCents } from "@/lib/money";
import { btnSm, card, field } from "./ui";

const OPEN = new Set(["funded", "in_transit", "in_inspection", "approved"]);

function Row({ token, d, onDone }: { token: string; d: DealEscrow; onDone: (msg: string) => void }) {
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const amountId = useId();
  const noteId = useId();
  const minor = parsePriceToCents(amount);
  const done = d.totals.releasedGoodsMinor + d.totals.refundedGoodsMinor;
  const preview = minor !== null ? previewSettlement(d.split, done, minor) : null;
  const disputed = d.status === "disputed";
  const run = async (a: DealAction, msg: string) => {
    setBusy(true);
    setError(null);
    try {
      await dealEscrowAction(token, d.id, a);
      onDone(`${d.id}: ${msg}.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Not done.");
    }
    setBusy(false);
  };
  const needNote = () => (note.trim().length < 3 ? (setError("Write a short note for both parties first."), false) : true);
  return (
    <li className="space-y-2 py-3 text-sm" data-testid="deal-escrow">
      <p>
        <span className="font-medium">{d.id}</span> · {d.reference.kind} {d.reference.dealId} · {d.seller} → {d.buyer} ·{" "}
        <span className="font-medium">{d.status}</span>
        {d.dispute && <span className="block text-xs text-down">Dispute: {d.dispute}</span>}
        {d.resolution && <span className="block text-xs text-muted">Decision: {d.resolution}</span>}
      </p>
      <SplitBreakdown split={d.split} totals={d.totals} currency={d.currency} testId="deal-split" />
      {(OPEN.has(d.status) || disputed) && (
        <>
          <div className="flex flex-wrap items-end gap-2">
            <div className="basis-36">
              <label htmlFor={amountId} className="block text-xs font-medium">
                Goods amount to the seller
              </label>
              <input id={amountId} className={`${field} mt-1`} inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} />
            </div>
            <div className="min-w-0 flex-1 basis-48">
              <label htmlFor={noteId} className="block text-xs font-medium">
                Note (shown to both)
              </label>
              <input id={noteId} className={`${field} mt-1`} value={note} maxLength={240} onChange={(e) => setNote(e.target.value)} />
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            {OPEN.has(d.status) && (
              <>
                <button
                  type="button"
                  className={btnSm}
                  disabled={busy || !preview}
                  onClick={() => run({ action: "partial-release", amountMinor: minor!, note: note.trim() }, "part released")}
                >
                  Release part
                </button>
                <button type="button" className={btnSm} disabled={busy} onClick={() => needNote() && run({ action: "refund", reason: note.trim() }, "refunded")}>
                  Agreed refund
                </button>
              </>
            )}
            {disputed && (
              <>
                <button type="button" className={btnSm} disabled={busy} onClick={() => needNote() && run({ action: "resolve", outcome: "release", note: note.trim() }, "released")}>
                  Pay the seller
                </button>
                <button type="button" className={btnSm} disabled={busy} onClick={() => needNote() && run({ action: "resolve", outcome: "refund", note: note.trim() }, "refunded")}>
                  Refund the buyer
                </button>
                <button
                  type="button"
                  className={btnSm}
                  disabled={busy || !preview}
                  onClick={() => needNote() && run({ action: "resolve", outcome: "settle", amountMinor: minor!, note: note.trim() }, "settled")}
                >
                  Settle
                </button>
              </>
            )}
          </div>
          <p className="text-xs text-muted" data-testid="deal-preview">
            {preview
              ? `Seller receives ${formatMinor(preview.toSeller, d.currency)} for this part; if the rest is refunded the buyer gets ${formatMinor(preview.toBuyer, d.currency)} back, with no platform fee on it.`
              : "Enter part of the goods amount still held to release it or settle the dispute."}
          </p>
        </>
      )}
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </li>
  );
}

/** Deal escrows of the provider layer (sandbox): money breakdown, partial release, agreed refund, settlement. */
export function DealEscrows({ token }: { token: string }) {
  const [list, setList] = useState<DealEscrow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setList(await getDealEscrows(token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Deal escrows are unavailable.");
    }
  }, [token]);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <section aria-labelledby="de-h" className={`${card} p-4`} data-testid="admin-deal-escrows">
      <h2 id="de-h" className="text-sm font-semibold">
        Deal escrows <span className="font-normal text-muted">(sandbox provider, no real money)</span>
      </h2>
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {msg && (
        <p role="status" className="mt-2 text-sm">
          {msg}
        </p>
      )}
      {!list && !error ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      ) : list && list.length === 0 ? (
        <p className="mt-2 text-sm text-muted">No deal escrows yet.</p>
      ) : (
        list && (
          <ul className="divide-y divide-line">
            {list.slice(0, 50).map((d) => (
              <Row
                key={d.id}
                token={token}
                d={d}
                onDone={(m) => {
                  setMsg(m);
                  void load();
                }}
              />
            ))}
          </ul>
        )
      )}
    </section>
  );
}

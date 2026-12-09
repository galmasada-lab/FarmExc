"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { SplitBreakdown } from "@/components/money/SplitBreakdown";
import { formatMinor, previewSettlement } from "@/lib/fees";
import { parsePriceToCents } from "@/lib/money";
import { formatDollars, formatKg, formatPerKg } from "@/lib/rescue";
import { bpsPct, getDisputes, resolveDispute, type Outcome, type Shipment } from "@/lib/rescue-market";
import { btnSm, card, field } from "./ui";

function Row({ token, s, onDone }: { token: string; s: Shipment; onDone: (msg: string) => void }) {
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [toFarmer, setToFarmer] = useState("");
  const id = useId();
  const settleId = useId();
  const insp = s.escrow.inspection;
  const split = s.escrow.split;
  const done = (s.escrow.totals?.releasedGoodsMinor ?? 0) + (s.escrow.totals?.refundedGoodsMinor ?? 0);
  const settleCents = parsePriceToCents(toFarmer);
  const preview = split && settleCents !== null ? previewSettlement(split, done, settleCents) : null;
  const act = async (outcome: Outcome) => {
    if (note.trim().length < 3) return setError("Write a short note for both parties first.");
    if (outcome === "settle" && !preview) return setError("Enter the part of the goods amount the farmer is paid (more than 0, less than all of it).");
    setBusy(true);
    setError(null);
    try {
      await resolveDispute(token, s.id, outcome, note.trim(), outcome === "settle" ? (settleCents ?? 0) : 0);
      onDone(
        `${s.id}: ${
          outcome === "release"
            ? "paid to the farmer"
            : outcome === "refund"
              ? "refunded to the buyer"
              : `settled: ${formatMinor(preview!.toSeller)} to the farmer, ${formatMinor(preview!.toBuyer)} back to the buyer`
        }.`,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "The dispute was not settled.");
    }
    setBusy(false);
  };
  return (
    <li className="space-y-2 py-3 text-sm" data-testid="rescue-dispute">
      <p>
        <span className="font-medium">{s.id}</span> · {formatKg(s.kg)} at {formatPerKg(s.priceCentsPerT)} · {formatDollars(s.escrow.amountCents)} held
        <span className="block text-xs text-muted">
          Agreed {s.escrow.spec.grade ? `grade ${s.escrow.spec.grade}` : "any grade"}, ≤ {bpsPct(s.escrow.spec.maxDefectBps)} defects. Found grade {insp?.grade},{" "}
          {bpsPct(insp?.defectBps ?? 0)} defects{insp?.reason ? `: ${insp.reason}` : ""}
          {insp?.note ? `. Buyer: “${insp.note}”` : ""}
          {s.tempBreaches > 0 ? `. ${s.tempBreaches} temperature breach(es) in transit` : ""}
        </span>
      </p>
      {split && <SplitBreakdown split={split} totals={s.escrow.totals} testId="dispute-split" />}
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-0 flex-1 basis-48">
          <label htmlFor={id} className="block text-xs font-medium">
            Decision note (shown to both)
          </label>
          <input id={id} className={`${field} mt-1`} value={note} maxLength={200} onChange={(e) => setNote(e.target.value)} />
        </div>
        <button type="button" className={btnSm} disabled={busy} onClick={() => act("release")}>
          Pay the farmer
        </button>
        <button type="button" className={btnSm} disabled={busy} onClick={() => act("refund")}>
          Refund the buyer
        </button>
      </div>
      {split && (
        <div className="flex flex-wrap items-end gap-2">
          <div className="min-w-0 basis-40">
            <label htmlFor={settleId} className="block text-xs font-medium">
              Settle: goods amount to the farmer ($)
            </label>
            <input
              id={settleId}
              className={`${field} mt-1`}
              inputMode="decimal"
              value={toFarmer}
              onChange={(e) => setToFarmer(e.target.value)}
              data-testid="settle-amount"
            />
          </div>
          <button type="button" className={btnSm} disabled={busy || !preview} onClick={() => act("settle")}>
            Settle
          </button>
          <p className="basis-full text-xs text-muted" data-testid="settle-preview">
            {preview
              ? `Farmer receives ${formatMinor(preview.toSeller)} (fees on the paid part only); buyer gets ${formatMinor(preview.toBuyer)} back, with no platform fee on it.`
              : "A settlement pays the farmer part of the goods amount and refunds the rest."}
          </p>
        </div>
      )}
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </li>
  );
}

/** Rescue deals whose inspection failed: the operator settles the simulated escrow (BACKLOG R5). */
export function RescueDisputes({ token }: { token: string }) {
  const [list, setList] = useState<Shipment[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setList(await getDisputes(token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Disputes are unavailable.");
    }
  }, [token]);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <section aria-labelledby="rd-h" className={`${card} p-4`} data-testid="admin-rescue-disputes">
      <h2 id="rd-h" className="text-sm font-semibold">
        Rescue disputes <span className="font-normal text-muted">(simulated escrow)</span>
      </h2>
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {note && (
        <p role="status" className="mt-2 text-sm">
          {note}
        </p>
      )}
      {!list && !error ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      ) : list && list.length === 0 ? (
        <p className="mt-2 text-sm text-muted">No open disputes.</p>
      ) : (
        list && (
          <ul className="divide-y divide-line">
            {list.map((s) => (
              <Row
                key={s.id}
                token={token}
                s={s}
                onDone={(m) => {
                  setNote(m);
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

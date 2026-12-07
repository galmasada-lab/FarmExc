"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { QUEUES, SHA_RE, canRelease, getAllEscrows, inspectEscrow, resolveEscrow, sha256Hex, textProblem } from "@/lib/admin";
import type { Escrow } from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import { STATE_LABEL } from "@/lib/portfolio";
import { btn, btnSm, card, danger, field, primary } from "./ui";

function utc(ts: string): string {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : `${d.toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function InspectForm({ e, token, onDone }: { e: Escrow; token: string; onDone: (m: string) => void }) {
  const ids = { grade: useId(), notes: useId(), file: useId(), hash: useId(), err: useId() };
  const [passed, setPassed] = useState<"pass" | "fail">("pass");
  const [grade, setGrade] = useState("");
  const [notes, setNotes] = useState("");
  const [hash, setHash] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (ev: React.FormEvent) => {
    ev.preventDefault();
    const p = textProblem("Grade", grade) ?? textProblem("Notes", notes, false) ?? (SHA_RE.test(hash) ? null : "Attach the lab report or paste its SHA-256 fingerprint (64 hex characters).");
    if (p) return setError(p);
    setBusy(true);
    setError(null);
    try {
      const r = await inspectEscrow(token, e.id, { passed: passed === "pass", grade: grade.trim(), notes: notes.trim(), reportSha256: hash });
      onDone(r.state === "inspected" ? `Delivery ${e.id} passed inspection; the buyer can now accept.` : `Delivery ${e.id} failed inspection and is now in dispute.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The inspection could not be recorded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="mt-3 grid gap-3 rounded-md border border-line p-3 sm:grid-cols-2" data-testid="inspect-form">
      <fieldset className="sm:col-span-2">
        <legend className="text-xs text-muted">Result</legend>
        <div className="mt-1 flex gap-4 text-sm">
          <label className="flex items-center gap-1.5">
            <input type="radio" name={`res-${e.id}`} checked={passed === "pass"} onChange={() => setPassed("pass")} /> Passed: matches the contract
          </label>
          <label className="flex items-center gap-1.5">
            <input type="radio" name={`res-${e.id}`} checked={passed === "fail"} onChange={() => setPassed("fail")} /> Failed
          </label>
        </div>
      </fieldset>
      <div>
        <label htmlFor={ids.grade} className="block text-xs text-muted">
          Grade found
        </label>
        <input id={ids.grade} value={grade} maxLength={80} onChange={(x) => setGrade(x.target.value)} className={field} />
      </div>
      <div>
        <label htmlFor={ids.notes} className="block text-xs text-muted">
          Notes (optional)
        </label>
        <input id={ids.notes} value={notes} maxLength={80} onChange={(x) => setNotes(x.target.value)} className={field} />
      </div>
      <div>
        <label htmlFor={ids.file} className="block text-xs text-muted">
          Lab report (only its fingerprint is sent)
        </label>
        <input
          id={ids.file}
          type="file"
          className="w-full text-sm file:mr-2 file:rounded-md file:border file:border-line file:bg-raised file:px-2 file:py-1 file:text-sm file:text-fg"
          onChange={async (x) => {
            const f = x.target.files?.[0];
            if (f) setHash(await sha256Hex(await f.arrayBuffer()));
          }}
        />
      </div>
      <div>
        <label htmlFor={ids.hash} className="block text-xs text-muted">
          Report SHA-256
        </label>
        <input id={ids.hash} value={hash} onChange={(x) => setHash(x.target.value.trim().toLowerCase())} className={`${field} font-mono text-xs`} spellCheck={false} />
      </div>
      <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
        <button type="submit" className={passed === "pass" ? primary : danger} disabled={busy}>
          {busy ? "Recording…" : passed === "pass" ? "Record pass" : "Record failure"}
        </button>
        {error && (
          <p id={ids.err} role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
      </div>
    </form>
  );
}

function ResolveForm({ e, token, onDone }: { e: Escrow; token: string; onDone: (m: string) => void }) {
  const ids = { note: useId() };
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const release = canRelease(e);

  const go = async (outcome: "release" | "refund") => {
    const p = textProblem("Decision note", note);
    if (p) return setError(p);
    setBusy(true);
    setError(null);
    try {
      await resolveEscrow(token, e.id, outcome, note.trim());
      onDone(outcome === "release" ? `Delivery ${e.id}: payment released to the seller.` : `Delivery ${e.id}: the buyer was refunded.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The decision could not be recorded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="mt-3 rounded-md border border-line p-3" data-testid="resolve-form">
      <label htmlFor={ids.note} className="block text-xs text-muted">
        Decision note (shown in the delivery history)
      </label>
      <input id={ids.note} value={note} maxLength={80} onChange={(x) => setNote(x.target.value)} className={field} />
      <div className="mt-2 flex flex-wrap gap-2">
        {release && (
          <button type="button" className={primary} disabled={busy} onClick={() => void go("release")}>
            Release payment to seller
          </button>
        )}
        <button type="button" className={btn} disabled={busy} onClick={() => void go("refund")}>
          Refund the buyer
        </button>
      </div>
      {!release && <p className="mt-2 text-xs text-muted">Nothing was shipped, so only a refund is possible.</p>}
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
    </div>
  );
}

/** The operator's delivery work: inspect shipped goods and decide disputes. */
export function DeliveryDesk({ token, reloadKey }: { token: string; reloadKey: number }) {
  const [queue, setQueue] = useState<string>("disputed");
  const [list, setList] = useState<Escrow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setList(await getAllEscrows(token, queue));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Deliveries are unavailable.");
    }
  }, [token, queue]);

  useEffect(() => {
    setList(null);
    void load();
  }, [load, reloadKey]);

  const done = (m: string) => {
    setNotice(m);
    void load();
  };

  return (
    <section aria-labelledby="dd-h" className={card} data-testid="delivery-desk">
      <div className="border-b border-line px-4 py-2.5">
        <h2 id="dd-h" className="text-sm font-semibold">
          Delivery desk
        </h2>
        <div className="mt-2 flex flex-wrap gap-1.5" role="group" aria-label="Queue">
          {QUEUES.map((q) => (
            <button
              key={q.state}
              type="button"
              aria-pressed={queue === q.state}
              onClick={() => setQueue(q.state)}
              className={`${btnSm} ${queue === q.state ? "bg-raised font-semibold text-fg" : "text-muted"}`}
            >
              {q.label}
            </button>
          ))}
        </div>
      </div>
      {notice && (
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="dd-notice">
          {notice}
        </p>
      )}
      <div className="p-4">
        {error ? (
          <p className="text-sm">Deliveries are unavailable: {error}</p>
        ) : !list ? (
          <p className="text-sm text-muted" aria-busy="true">
            Loading deliveries…
          </p>
        ) : !list.length ? (
          <p className="text-sm text-muted" data-testid="dd-empty">
            Nothing in this queue.
          </p>
        ) : (
          <ul className="space-y-3">
            {list.map((e) => (
              <li key={e.id} className="rounded-lg border border-line p-3" data-testid="dd-item">
                <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-sm">
                  <p>
                    <span className="font-mono font-semibold">{e.id}</span> · <span className="tabular font-mono">{e.qty}</span>{" "}
                    <span className="font-mono">{e.symbol}</span> <span className="tabular font-mono">@ {formatPrice(e.priceCents)}</span>
                    <span className="text-muted">
                      {" "}
                      · {e.units} units · {formatCents(e.notionalCents)}
                    </span>
                  </p>
                  <span className="rounded-full border border-line px-2 py-0.5 text-xs text-muted" data-testid="dd-state">
                    {STATE_LABEL[e.state] ?? e.state}
                  </span>
                </div>
                <p className="mt-1 text-xs text-muted">
                  Seller <span className="font-mono text-fg">{e.seller}</span> → buyer <span className="font-mono text-fg">{e.buyer}</span> · deadline{" "}
                  {utc(e.deadline)}
                  {e.receiptId ? ` · receipt #${e.receiptId}` : ""}
                </p>
                {e.state === "goods_in_transit" && <InspectForm e={e} token={token} onDone={done} />}
                {e.state === "disputed" && <ResolveForm e={e} token={token} onDone={done} />}
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}

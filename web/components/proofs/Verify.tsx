"use client";

import { useEffect, useId, useState } from "react";
import { getAnchorStatus, getProof, type AnchorStatus, type Proof, type ProofKind } from "@/lib/proof";
import { ProofChecks } from "./ProofChecks";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg";
const when = (ms: number) => new Date(ms).toISOString().slice(0, 16).replace("T", " ") + " UTC";

/** Look up the proof of an escrow or a shipment passport, and the latest anchoring runs. */
export function Verify() {
  const id = useId();
  const [kind, setKind] = useState<ProofKind>("escrow");
  const [ref, setRef] = useState("");
  const [proof, setProof] = useState<Proof | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<AnchorStatus | null>(null);
  const [statusError, setStatusError] = useState(false);

  useEffect(() => {
    getAnchorStatus()
      .then(setStatus)
      .catch(() => setStatusError(true));
  }, []);

  const look = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setProof(null);
    setError(null);
    try {
      setProof(await getProof(kind, ref.trim()));
    } catch (err) {
      setError(err instanceof Error ? err.message : "No proof found.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby={`${id}-h`}>
        <h2 id={`${id}-h`} className="text-lg font-semibold">
          Check a record
        </h2>
        <form className="mt-3 space-y-3" onSubmit={look}>
          <div>
            <label htmlFor={`${id}-kind`} className="text-sm font-medium">
              Record
            </label>
            <select id={`${id}-kind`} className={field} value={kind} onChange={(e) => setKind(e.target.value as ProofKind)} data-testid="verify-kind">
              <option value="escrow">Escrow audit log</option>
              <option value="passport">Shipment passport</option>
            </select>
          </div>
          <div>
            <label htmlFor={`${id}-ref`} className="text-sm font-medium">
              {kind === "escrow" ? "Escrow ID" : "Shipment ID"}
            </label>
            <input
              id={`${id}-ref`}
              className={field}
              value={ref}
              onChange={(e) => setRef(e.target.value)}
              required
              maxLength={120}
              autoComplete="off"
              data-testid="verify-ref"
            />
          </div>
          <button type="submit" className={btn} disabled={busy || !ref.trim()} data-testid="verify-submit">
            {busy ? "Checking…" : "Find the proof"}
          </button>
        </form>
        <div className="mt-4" aria-live="polite">
          {error && (
            <p className="text-sm" data-testid="verify-error">
              {error}
            </p>
          )}
          {proof && <ProofChecks proof={proof} />}
        </div>
        {proof && (
          <p className="mt-3 text-xs text-muted">
            For an escrow, the fingerprint is the hash of the last entry of its audit log; each entry&apos;s hash covers the one before, so the whole log up
            to that entry is fixed. A passport&apos;s own page also checks the passport text against its fingerprint.
          </p>
        )}
      </section>

      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby={`${id}-runs`} data-testid="anchor-status">
        <h2 id={`${id}-runs`} className="text-lg font-semibold">
          Latest anchoring runs
        </h2>
        {statusError ? (
          <p className="mt-2 text-sm">The anchoring status is unavailable right now.</p>
        ) : !status ? (
          <p className="mt-2 text-sm text-muted" aria-busy="true">
            Loading…
          </p>
        ) : (
          <>
            <p className="mt-1 text-sm text-muted">
              {status.enabled ? `On: ${status.method}, through ${status.calendars.length} public calendars.` : "Anchoring is off on this server."}{" "}
              {status.anchored} fingerprints anchored; {status.confirmedBatches} runs confirmed in Bitcoin, {status.pendingBatches} waiting for a block.
            </p>
            {status.batches.length > 0 && (
              <div className="mt-3 overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead className="text-xs text-muted">
                    <tr>
                      <th className="py-1 pr-2 font-medium">Run</th>
                      <th className="py-1 pr-2 font-medium">Stamped</th>
                      <th className="py-1 pr-2 font-medium">Records</th>
                      <th className="py-1 font-medium">Bitcoin</th>
                    </tr>
                  </thead>
                  <tbody>
                    {status.batches.map((b) => (
                      <tr key={b.id} className="border-t border-line" data-testid="anchor-batch">
                        <td className="py-1 pr-2 font-mono">{b.id}</td>
                        <td className="py-1 pr-2">{when(b.createdMs)}</td>
                        <td className="py-1 pr-2">{b.leaves}</td>
                        <td className="py-1">{b.status === "confirmed" ? `block ${b.bitcoinHeight}` : "waiting"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>
        )}
      </section>
    </div>
  );
}

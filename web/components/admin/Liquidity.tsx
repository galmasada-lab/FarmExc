"use client";

import { useCallback, useEffect, useId, useState } from "react";
import {
  evaluateLiquidity,
  formatBps,
  formatPermille,
  formatSecs,
  getLiquidity,
  reasonProblem,
  RULE,
  setBookMode,
  toOpen,
  type BookMode,
  type LiquidityRow,
} from "@/lib/liquidity";
import { btnSm, card, field } from "./ui";

/**
 * Liquidity per product over the last 7 days (BACKLOG G6) and the order-book opening rule (D11):
 * a book shows as a live market only once enough real participants trade it. Simulated market
 * makers never count.
 */
export function Liquidity({ token }: { token: string }) {
  const [rows, setRows] = useState<LiquidityRow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<{ product: string; mode: BookMode; reason: string } | null>(null);
  const ids = { err: useId(), reason: useId(), mode: useId() };

  const load = useCallback(async () => {
    try {
      setRows(await getLiquidity(token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The liquidity figures could not be loaded.");
    }
  }, [token]);

  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 60_000);
    return () => clearInterval(t);
  }, [load]);

  const run = async () => {
    setBusy(true);
    try {
      setRows(await evaluateLiquidity(token));
      setNotice("The opening rule ran on the latest figures.");
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The rule could not run.");
    } finally {
      setBusy(false);
    }
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing) return;
    const p = reasonProblem(editing.reason);
    if (p) return setError(p);
    setBusy(true);
    try {
      const b = await setBookMode(token, editing.product, editing.mode, editing.reason.trim());
      setNotice(`${b.name}: ${editing.mode === "auto" ? "back to the rule" : `forced ${editing.mode}`}; shown as ${b.state}.`);
      setEditing(null);
      setError(null);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The change could not be saved.");
    } finally {
      setBusy(false);
    }
  };

  const live = rows?.filter((r) => r.effective === "live").length ?? 0;

  return (
    <section aria-labelledby="liq-h" className={card} data-testid="liquidity">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <h2 id="liq-h" className="text-sm font-semibold">
          Liquidity and order-book opening{" "}
          {rows && (
            <span className="font-normal text-muted">
              · {live} of {rows.length} books live
            </span>
          )}
        </h2>
        <button type="button" className={btnSm} onClick={run} disabled={busy}>
          Run the rule now
        </button>
      </div>
      <p className="px-4 pt-3 text-xs text-muted">
        Last 7 days, real participants only (simulated market makers never count). A book opens with {RULE.openParticipants} participants and{" "}
        {RULE.openDeals} deals, and goes back to building below {RULE.closeParticipants} participants after a week live. Trading is never halted
        by the rule.
      </p>
      {error && (
        <p id={ids.err} role="alert" className="px-4 pt-2 text-sm text-down">
          {error}
        </p>
      )}
      {notice && !error && (
        <p role="status" className="px-4 pt-2 text-sm">
          {notice}
        </p>
      )}
      <div className="relative overflow-x-auto p-4">
        <table className="w-full min-w-[46rem] text-left text-xs">
          <thead className="text-muted">
            <tr>
              <th scope="col" className="py-1 pr-2 font-medium">Product</th>
              <th scope="col" className="py-1 pr-2 font-medium">Book</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">Participants</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">Deals</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">MM share</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">Fill rate</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">Spread</th>
              <th scope="col" className="py-1 pr-2 text-right font-medium">To match</th>
              <th scope="col" className="py-1 font-medium">
                <span className="sr-only">Override</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {rows?.map((r) => (
              <tr key={r.product} className="border-t border-line" data-testid={`liq-${r.product}`}>
                <th scope="row" className="py-1.5 pr-2 font-medium">
                  {r.name} <span className="font-mono text-muted">{r.product}</span>
                </th>
                <td className="py-1.5 pr-2">
                  <span className={r.effective === "live" ? "font-semibold text-up" : "text-muted"}>{r.effective === "live" ? "Live" : "Building"}</span>
                  {r.mode !== "auto" && <span className="text-muted"> (forced)</span>}
                  {r.effective === "building" && r.mode === "auto" && toOpen(r) && <span className="block text-muted">needs {toOpen(r)}</span>}
                </td>
                <td className="py-1.5 pr-2 text-right font-mono">{r.participants}</td>
                <td className="py-1.5 pr-2 text-right font-mono">{r.deals}</td>
                <td className="py-1.5 pr-2 text-right font-mono">{r.mmSharePct}%</td>
                <td className="py-1.5 pr-2 text-right font-mono">{formatPermille(r.fillRatePermille)}</td>
                <td className="py-1.5 pr-2 text-right font-mono">{formatBps(r.medianSpreadBps)}</td>
                <td className="py-1.5 pr-2 text-right font-mono">{formatSecs(r.medianMatchSecs)}</td>
                <td className="py-1.5 text-right">
                  <button
                    type="button"
                    className={btnSm}
                    aria-label={`Override ${r.name}`}
                    onClick={() => setEditing({ product: r.product, mode: r.mode === "auto" ? (r.effective === "live" ? "closed" : "open") : "auto", reason: "" })}
                  >
                    Override
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editing && (
        <form onSubmit={save} noValidate className="space-y-2 border-t border-line p-4" data-testid="liq-override">
          <p className="text-sm font-medium">{rows?.find((r) => r.product === editing.product)?.name}</p>
          <div className="flex flex-wrap gap-3">
            <div>
              <label htmlFor={ids.mode} className="block text-xs font-medium">
                Mode
              </label>
              <select
                id={ids.mode}
                className={`${field} mt-1 w-40`}
                value={editing.mode}
                onChange={(e) => setEditing({ ...editing, mode: e.target.value as BookMode })}
              >
                <option value="auto">Rule decides</option>
                <option value="open">Force live</option>
                <option value="closed">Force building</option>
              </select>
            </div>
            <div className="min-w-[16rem] flex-1">
              <label htmlFor={ids.reason} className="block text-xs font-medium">
                Reason (kept in the audit log)
              </label>
              <input
                id={ids.reason}
                className={`${field} mt-1`}
                value={editing.reason}
                maxLength={200}
                onChange={(e) => setEditing({ ...editing, reason: e.target.value })}
                aria-describedby={error ? ids.err : undefined}
              />
            </div>
          </div>
          <div className="flex gap-2">
            <button type="submit" className={btnSm} disabled={busy}>
              Save
            </button>
            <button type="button" className={btnSm} onClick={() => setEditing(null)}>
              Cancel
            </button>
          </div>
        </form>
      )}
    </section>
  );
}

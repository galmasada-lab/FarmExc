"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { ALERT_KINDS, DETAIL_LABELS, formatMs, getAlerts, noteProblem, reviewAlert, type Alert } from "@/lib/compliance";
import { formatPrice } from "@/lib/money";
import { btnSm, card, danger, field, primary } from "./ui";

const FILTERS = [
  { status: "open", label: "Open" },
  { status: "closed", label: "Reviewed" },
  { status: "", label: "All" },
] as const;

const OUTCOME_LABEL = { dismissed: "Dismissed", escalated: "Escalated" } as const;

function utc(ms: number) {
  return `${new Date(ms).toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function figure(key: string, v: number): string {
  if (key === "priceCents") return `$${formatPrice(v)}`;
  if (key.startsWith("ms")) return formatMs(v);
  if (key === "tradeId") return `#${v}`;
  return v.toLocaleString("en-US");
}

function ReviewForm({ a, token, onDone }: { a: Alert; token: string; onDone: (m: string) => void }) {
  const ids = { note: useId(), err: useId() };
  const [outcome, setOutcome] = useState<"dismissed" | "escalated">("dismissed");
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = noteProblem(note, true);
    if (p) return setError(p);
    setBusy(true);
    setError(null);
    try {
      await reviewAlert(token, a.id, outcome, note);
      onDone(outcome === "escalated" ? `Alert #${a.id} escalated for action.` : `Alert #${a.id} dismissed.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The review could not be recorded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="mt-3 space-y-2 rounded-md border border-line p-3" data-testid="alert-review">
      <fieldset>
        <legend className="text-xs text-muted">Decision</legend>
        <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-sm">
          <label className="flex items-center gap-1.5">
            <input type="radio" name={`out-${a.id}`} checked={outcome === "dismissed"} onChange={() => setOutcome("dismissed")} /> Dismiss: no abuse
          </label>
          <label className="flex items-center gap-1.5">
            <input type="radio" name={`out-${a.id}`} checked={outcome === "escalated"} onChange={() => setOutcome("escalated")} /> Escalate for action
          </label>
        </div>
      </fieldset>
      <div>
        <label htmlFor={ids.note} className="block text-xs text-muted">
          Note (kept with the alert)
        </label>
        <input
          id={ids.note}
          value={note}
          maxLength={120}
          onChange={(e) => setNote(e.target.value)}
          className={field}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? ids.err : undefined}
        />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <button type="submit" className={outcome === "escalated" ? danger : primary} disabled={busy}>
          {busy ? "Recording…" : outcome === "escalated" ? "Escalate" : "Dismiss alert"}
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

/** Market-abuse alerts raised by the exchange's surveillance (wash trades, spoofing, layering, order-to-trade). */
export function Surveillance({ token }: { token: string }) {
  const [filter, setFilter] = useState<string>("open");
  const [list, setList] = useState<Alert[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [openCount, setOpenCount] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      const l = await getAlerts(token, filter);
      setList(l);
      if (filter === "open") setOpenCount(l.length);
      else setOpenCount((await getAlerts(token, "open")).length);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Alerts are unavailable.");
    }
  }, [token, filter]);

  useEffect(() => {
    setList(null);
    void load();
    const iv = setInterval(() => void load(), 30_000);
    return () => clearInterval(iv);
  }, [load]);

  return (
    <section aria-labelledby="sv-h" className={card} data-testid="surveillance">
      <div className="border-b border-line px-4 py-2.5">
        <h2 id="sv-h" className="text-sm font-semibold">
          Surveillance alerts{" "}
          {openCount !== null && (
            <span className={openCount ? "font-semibold text-down" : "font-normal text-muted"} data-testid="sv-open-count">
              ({openCount} open)
            </span>
          )}
        </h2>
        <div className="mt-2 flex flex-wrap gap-1.5" role="group" aria-label="Show alerts">
          {FILTERS.map((f) => (
            <button
              key={f.status}
              type="button"
              aria-pressed={filter === f.status}
              onClick={() => setFilter(f.status)}
              className={`${btnSm} ${filter === f.status ? "bg-raised font-semibold text-fg" : "text-muted"}`}
            >
              {f.label}
            </button>
          ))}
        </div>
      </div>
      {notice && (
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="sv-notice">
          {notice}
        </p>
      )}
      <div className="p-4">
        {error ? (
          <p className="text-sm">Alerts are unavailable: {error}</p>
        ) : !list ? (
          <p className="text-sm text-muted" aria-busy="true">
            Loading alerts…
          </p>
        ) : !list.length ? (
          <p className="text-sm text-muted" data-testid="sv-empty">
            {filter === "open" ? "No open alerts. The exchange is watching every trade and cancel." : "No alerts here."}
          </p>
        ) : (
          <ul className="space-y-3">
            {list.map((a) => {
              const k = ALERT_KINDS[a.kind] ?? { label: a.kind, explain: "" };
              const figures = Object.entries(a.detail ?? {}).filter(([key]) => DETAIL_LABELS[key]);
              return (
                <li key={a.id} className="rounded-lg border border-line p-3" data-testid="sv-item">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
                    <p className="text-sm">
                      <span className="rounded-full border border-down/60 px-2 py-0.5 text-xs font-semibold text-down" data-testid="sv-kind">
                        {k.label}
                      </span>{" "}
                      <span className="font-mono text-xs text-muted">#{a.id}</span>
                      {a.symbol && <span className="ml-2 font-mono text-xs">{a.symbol}</span>}
                    </p>
                    <span className="text-xs text-muted">{utc(a.timeMs)}</span>
                  </div>
                  <p className="mt-1.5 text-sm" data-testid="sv-summary">
                    {a.summary}
                  </p>
                  <p className="mt-1 text-xs text-muted">{k.explain}</p>
                  <p className="mt-1.5 text-xs">
                    Account{a.accounts.length > 1 ? "s" : ""}:{" "}
                    {a.accounts.map((acct, i) => (
                      <span key={acct}>
                        {i > 0 && ", "}
                        <span className="font-mono font-semibold">{acct}</span>
                      </span>
                    ))}
                  </p>
                  {figures.length > 0 && (
                    <dl className="mt-2 grid grid-cols-2 gap-x-4 gap-y-1 text-xs sm:grid-cols-3">
                      {figures.map(([key, v]) => (
                        <div key={key} className="min-w-0">
                          <dt className="text-muted">{DETAIL_LABELS[key]}</dt>
                          <dd className="tabular font-mono">{figure(key, v)}</dd>
                        </div>
                      ))}
                    </dl>
                  )}
                  {a.status === "open" ? (
                    <ReviewForm
                      a={a}
                      token={token}
                      onDone={(m) => {
                        setNotice(m);
                        void load();
                      }}
                    />
                  ) : (
                    <p className="mt-2 rounded-md bg-raised px-3 py-2 text-xs" data-testid="sv-outcome">
                      <span className="font-semibold">{OUTCOME_LABEL[a.status]}</span> by <span className="font-mono">{a.closedBy}</span>
                      {a.closedMs ? ` · ${utc(a.closedMs)}` : ""}
                      {a.note ? ` · “${a.note}”` : ""}
                    </p>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </div>
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        Rules: same beneficial owner on both sides of a trade; orders placed up to 10 s before the account&apos;s own fill on the other side
        and cancelled within 10 s after it (at least 10 lots and 5× the fill, or at 3+ price levels); more than 20 cancels per fill in a day
        (from 50 cancels). The simulated market maker is exempt from the order rules.
      </p>
    </section>
  );
}

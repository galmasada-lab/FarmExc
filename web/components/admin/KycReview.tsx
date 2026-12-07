"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { ACCOUNT_TYPES, PROFILE_STATUS, countryName, decideKyc, getKycQueue, noteProblem, sharedOwners, type Profile } from "@/lib/compliance";
import { btn, btnSm, card, field, primary } from "./ui";

const FILTERS = [
  { status: "submitted", label: "Waiting" },
  { status: "rejected", label: "Changes needed" },
  { status: "approved", label: "Approved" },
  { status: "", label: "All" },
] as const;

function utc(ms: number) {
  return `${new Date(ms).toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function typeLabel(t: string) {
  return ACCOUNT_TYPES.find((x) => x.value === t)?.label ?? t;
}

function Decide({ p, token, onDone }: { p: Profile; token: string; onDone: (m: string) => void }) {
  const ids = { note: useId(), err: useId() };
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const go = async (decision: "approve" | "reject") => {
    const problem = noteProblem(note, decision === "reject");
    if (problem) return setError(decision === "reject" ? "Tell the participant what to fix (3-120 characters)." : problem);
    setBusy(true);
    setError(null);
    try {
      await decideKyc(token, p.account, decision, note);
      onDone(decision === "approve" ? `${p.account} approved.` : `${p.account} asked for changes.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The decision could not be recorded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="mt-3 rounded-md border border-line p-3" data-testid="kyc-decide">
      <label htmlFor={ids.note} className="block text-xs text-muted">
        Note to the participant (required to ask for changes)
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
      <div className="mt-2 flex flex-wrap gap-2">
        <button type="button" className={primary} disabled={busy} onClick={() => void go("approve")}>
          Approve
        </button>
        <button type="button" className={btn} disabled={busy} onClick={() => void go("reject")}>
          Ask for changes
        </button>
      </div>
      {error && (
        <p id={ids.err} role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
    </div>
  );
}

/** The identity (KYC) review queue: participant profiles waiting for the operator's decision. */
export function KycReview({ token }: { token: string }) {
  const [filter, setFilter] = useState<string>("submitted");
  const [list, setList] = useState<Profile[] | null>(null);
  const [all, setAll] = useState<Profile[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const everyone = await getKycQueue(token, "");
      setAll(everyone);
      setList(filter ? everyone.filter((p) => p.status === filter) : everyone);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Profiles are unavailable.");
    }
  }, [token, filter]);

  useEffect(() => {
    setList(null);
    void load();
  }, [load]);

  const shared = sharedOwners(all);
  const waiting = all.filter((p) => p.status === "submitted").length;

  return (
    <section aria-labelledby="kyc-h" className={card} data-testid="kyc-review">
      <div className="border-b border-line px-4 py-2.5">
        <h2 id="kyc-h" className="text-sm font-semibold">
          Identity review{" "}
          <span className="font-normal text-muted" data-testid="kyc-waiting">
            ({waiting} waiting)
          </span>
        </h2>
        <div className="mt-2 flex flex-wrap gap-1.5" role="group" aria-label="Show profiles">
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
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="kyc-notice">
          {notice}
        </p>
      )}
      <div className="p-4">
        {error ? (
          <p className="text-sm">Profiles are unavailable: {error}</p>
        ) : !list ? (
          <p className="text-sm text-muted" aria-busy="true">
            Loading profiles…
          </p>
        ) : !list.length ? (
          <p className="text-sm text-muted" data-testid="kyc-empty">
            {filter === "submitted" ? "No profile is waiting for review." : "No profiles here."}
          </p>
        ) : (
          <ul className="space-y-3">
            {list.map((p) => {
              const same = shared.get(p.account) ?? [];
              return (
                <li key={p.account} className="rounded-lg border border-line p-3" data-testid="kyc-item">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
                    <p className="text-sm">
                      <span className="font-mono font-semibold" data-testid="kyc-account">{p.account}</span> · {typeLabel(p.accountType)}
                    </p>
                    <span className="rounded-full border border-line px-2 py-0.5 text-xs text-muted" data-testid="kyc-status">
                      {PROFILE_STATUS[p.status] ?? p.status}
                    </span>
                  </div>
                  <dl className="mt-2 grid gap-x-4 gap-y-1 text-xs sm:grid-cols-2">
                    <div className="min-w-0">
                      <dt className="text-muted">Legal name</dt>
                      <dd className="break-words">{p.legalName}</dd>
                    </div>
                    <div className="min-w-0">
                      <dt className="text-muted">Country</dt>
                      <dd>
                        {countryName(p.country)} ({p.country})
                      </dd>
                    </div>
                    <div className="min-w-0">
                      <dt className="text-muted">Organisation</dt>
                      <dd className="break-words">{p.organisation || "—"}</dd>
                    </div>
                    <div className="min-w-0">
                      <dt className="text-muted">Beneficial owner</dt>
                      <dd className="break-words">{p.beneficialOwner}</dd>
                    </div>
                  </dl>
                  {same.length > 0 && (
                    <p className="mt-2 rounded-md bg-raised px-3 py-2 text-xs" data-testid="kyc-shared">
                      Same beneficial owner as <span className="font-mono font-semibold">{same.join(", ")}</span>. Trades between these accounts will
                      be flagged as wash trades once they are approved.
                    </p>
                  )}
                  <p className="mt-2 text-xs text-muted">
                    Submitted {p.submittedMs ? utc(p.submittedMs) : "—"} · plan {p.plan}
                    {p.decidedMs ? ` · decided ${utc(p.decidedMs)} by ${p.decidedBy}` : ""}
                    {p.note ? ` · note: “${p.note}”` : ""}
                  </p>
                  {p.status === "submitted" && (
                    <Decide
                      p={p}
                      token={token}
                      onDone={(m) => {
                        setNotice(m);
                        void load();
                      }}
                    />
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </div>
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        Simulated identity check: participants state who they are and who owns the account; no documents or ID numbers are collected.
      </p>
    </section>
  );
}

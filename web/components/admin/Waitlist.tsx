"use client";

import { useCallback, useEffect, useState } from "react";
import { countryName } from "@/lib/compliance";
import { ROLES, getWaitlist, removeSignup, signupsCsv, topCounts, type Signup, type WaitlistView } from "@/lib/waitlist";
import { btn, btnSm, card, danger } from "./ui";

const SHOWN = 20;

function day(ms: number) {
  return new Date(ms).toISOString().slice(0, 10);
}

function roleLabel(r: string) {
  return ROLES.find((x) => x.value === r)?.label ?? r;
}

function download(xs: Signup[]) {
  const url = URL.createObjectURL(new Blob([signupsCsv(xs)], { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = `farmexc-waitlist-${day(Date.now())}.csv`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** The launch waitlist: who asked to be told when FarmExc opens, with an export and removal on request. */
export function Waitlist({ token }: { token: string }) {
  const [v, setV] = useState<WaitlistView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<number | null>(null);
  const [note, setNote] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setV(await getWaitlist(token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The waitlist is unavailable.");
    }
  }, [token]);
  useEffect(() => {
    void load();
  }, [load]);

  const remove = async (x: Signup) => {
    try {
      await removeSignup(token, x.id);
      setNote(`${x.email} removed from the list.`);
      setConfirm(null);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "The sign-up could not be removed.");
    }
  };

  return (
    <section aria-labelledby="wl-h" className={`${card} p-4`} data-testid="admin-waitlist">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="wl-h" className="text-sm font-semibold">
          Launch waitlist
        </h2>
        {v && v.total > 0 && (
          <button type="button" className={btn} onClick={() => download(v.signups)}>
            Download CSV
          </button>
        )}
      </div>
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
      {!v && !error && (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      )}
      {v && v.total === 0 && <p className="mt-2 text-sm text-muted">No one has joined yet. The form is at /join/.</p>}
      {v && v.total > 0 && (
        <>
          <p className="mt-2 text-sm" data-testid="wl-total">
            <span className="tabular font-mono font-semibold">{v.total}</span> {v.total === 1 ? "person has" : "people have"} joined.
          </p>
          <dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2">
            <div>
              <dt className="text-muted">Top countries</dt>
              <dd data-testid="wl-countries">{topCounts(v.byCountry, 5).map(([c, n]) => `${countryName(c)} ${n}`).join(" · ")}</dd>
            </div>
            <div>
              <dt className="text-muted">Roles</dt>
              <dd data-testid="wl-roles">{topCounts(v.byRole, 5).map(([r, n]) => `${roleLabel(r)} ${n}`).join(" · ")}</dd>
            </div>
          </dl>
          <ul className="mt-3 divide-y divide-line border-t border-line">
            {v.signups.slice(0, SHOWN).map((x) => (
              <li key={x.id} className="py-2 text-sm" data-testid="wl-row">
                <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                  <span className="min-w-0 break-all font-medium">{x.email}</span>
                  <span className="text-xs text-muted">{day(x.createdMs)}</span>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="min-w-0 break-words text-xs text-muted">
                    {x.name} · {countryName(x.country)} · {roleLabel(x.role)}
                    {x.produce ? ` · ${x.produce}` : ""}
                  </span>
                  {confirm === x.id ? (
                    <span className="flex gap-2">
                      <button type="button" className={danger.replace("px-3 py-1.5 text-sm", "px-2.5 py-1 text-xs")} onClick={() => void remove(x)}>
                        Remove {x.email}
                      </button>
                      <button type="button" className={btnSm} onClick={() => setConfirm(null)}>
                        Keep
                      </button>
                    </span>
                  ) : (
                    <button type="button" className={btnSm} onClick={() => setConfirm(x.id)} aria-label={`Remove ${x.email} on request`}>
                      Remove
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
          {v.total > SHOWN && <p className="mt-2 text-xs text-muted">Showing the newest {SHOWN}. The CSV has all {v.total}.</p>}
        </>
      )}
    </section>
  );
}

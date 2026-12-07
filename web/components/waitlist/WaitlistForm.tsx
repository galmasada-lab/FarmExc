"use client";

import { useId, useState } from "react";
import { COUNTRIES } from "@/lib/countries";
import { ROLES, joinWaitlist, waitlistProblems, type WaitlistInput } from "@/lib/waitlist";

const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg aria-[invalid=true]:border-down";
const EMPTY: WaitlistInput = { email: "", name: "", country: "", role: "", produce: "", consent: false, website: "" };

/** The public launch waitlist form: opt-in, five fields, nothing else kept. */
export function WaitlistForm() {
  const ids = { email: useId(), name: useId(), country: useId(), role: useId(), produce: useId(), consent: useId(), hp: useId() };
  const [f, setF] = useState<WaitlistInput>(EMPTY);
  const [problems, setProblems] = useState<Partial<Record<keyof WaitlistInput, string>>>({});
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<string | null>(null);
  const set = (k: keyof WaitlistInput) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
    setF((x) => ({ ...x, [k]: e.target.value }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = waitlistProblems(f);
    setProblems(p);
    if (Object.keys(p).length) return setError("Please correct the highlighted fields.");
    setBusy(true);
    setError(null);
    try {
      await joinWaitlist(f);
      setDone(f.email.trim().toLowerCase());
    } catch (err) {
      setError(err instanceof Error ? err.message : "The form could not be sent. Please try again.");
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <div role="status" className="rounded-xl border border-line bg-surface p-6" data-testid="waitlist-done">
        <h2 className="text-lg font-semibold">You are on the list</h2>
        <p className="mt-2 text-sm text-muted">
          We will email <span className="break-all font-medium text-fg">{done}</span> once, when FarmExc opens for real trading. Nothing
          else is sent, and we never share your address.
        </p>
      </div>
    );
  }

  const msg = (k: keyof WaitlistInput, id: string) =>
    problems[k] ? (
      <p id={`${id}-err`} className="mt-1 text-xs text-down">
        {problems[k]}
      </p>
    ) : null;
  const aria = (k: keyof WaitlistInput, id: string) =>
    problems[k] ? { "aria-invalid": true, "aria-describedby": `${id}-err` } : {};

  return (
    <form onSubmit={submit} noValidate className="grid gap-4 rounded-xl border border-line bg-surface p-5 sm:p-6" data-testid="waitlist-form">
      <div>
        <label htmlFor={ids.email} className="block text-sm font-medium">
          Email
        </label>
        <input id={ids.email} type="email" value={f.email} onChange={set("email")} maxLength={254} autoComplete="email" inputMode="email" className={`${field} mt-1`} {...aria("email", ids.email)} />
        {msg("email", ids.email)}
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <div>
          <label htmlFor={ids.name} className="block text-sm font-medium">
            Name
          </label>
          <input id={ids.name} value={f.name} onChange={set("name")} maxLength={80} autoComplete="name" className={`${field} mt-1`} {...aria("name", ids.name)} />
          {msg("name", ids.name)}
        </div>
        <div>
          <label htmlFor={ids.country} className="block text-sm font-medium">
            Country
          </label>
          <select id={ids.country} value={f.country} onChange={set("country")} autoComplete="country" className={`${field} mt-1`} {...aria("country", ids.country)}>
            <option value="">Choose…</option>
            {COUNTRIES.map(([code, name]) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
          </select>
          {msg("country", ids.country)}
        </div>
      </div>
      <div>
        <label htmlFor={ids.role} className="block text-sm font-medium">
          What describes you best?
        </label>
        <select id={ids.role} value={f.role} onChange={set("role")} className={`${field} mt-1`} {...aria("role", ids.role)}>
          <option value="">Choose…</option>
          {ROLES.map((r) => (
            <option key={r.value} value={r.value}>
              {r.label}
            </option>
          ))}
        </select>
        {msg("role", ids.role)}
      </div>
      <div>
        <label htmlFor={ids.produce} className="block text-sm font-medium">
          What do you grow, buy or sell? <span className="font-normal text-muted">(optional)</span>
        </label>
        <input id={ids.produce} value={f.produce} onChange={set("produce")} maxLength={120} placeholder="e.g. wheat, tomatoes, coffee" className={`${field} mt-1`} {...aria("produce", ids.produce)} />
        {msg("produce", ids.produce)}
      </div>
      {/* Hidden from people and screen readers; bots fill it. */}
      <div className="sr-only" aria-hidden="true">
        <label htmlFor={ids.hp}>Website</label>
        <input id={ids.hp} tabIndex={-1} autoComplete="off" value={f.website} onChange={set("website")} />
      </div>
      <div>
        <label className="flex gap-2 text-sm">
          <input
            id={ids.consent}
            type="checkbox"
            className="mt-0.5"
            checked={f.consent}
            onChange={(e) => setF((x) => ({ ...x, consent: e.target.checked }))}
            {...aria("consent", ids.consent)}
          />
          <span>Email me once when FarmExc opens for real trading. I can ask to be removed at any time.</span>
        </label>
        {msg("consent", ids.consent)}
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <button type="submit" disabled={busy} className="rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90 disabled:opacity-60">
          {busy ? "Sending…" : "Join the launch list"}
        </button>
        {error && (
          <p role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
      </div>
    </form>
  );
}

"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { CHOICES, getDataChoices, saveDataChoices, type DataChoices as Choices } from "@/lib/data";

/** The account's two opt-in data choices (off by default), saved as soon as one changes. */
export function DataChoices({ session }: { session: Session }) {
  const [c, setC] = useState<Choices | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    getDataChoices(session.token)
      .then(setC)
      .catch((e) => setError(e instanceof Error ? e.message : "Your data choices are unavailable."));
  }, [session.token]);

  const toggle = async (key: (typeof CHOICES)[number]["key"], on: boolean) => {
    if (!c) return;
    const before = c;
    setC({ ...c, [key]: on }); // shown at once; put back if the server refuses
    setBusy(true);
    setError(null);
    setSaved(null);
    try {
      const next = await saveDataChoices(session.token, { ...c, [key]: on });
      setC(next);
      const label = CHOICES.find((x) => x.key === key)!.label;
      setSaved(`${label}: ${on ? "on" : "off"}. Saved.`);
    } catch (e) {
      setC(before);
      setError(e instanceof Error ? e.message : "The choice could not be saved.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-labelledby="dc-h" className="rounded-xl border border-line bg-surface p-4" data-testid="data-choices">
      <h2 id="dc-h" className="text-sm font-semibold">
        Your data choices
      </h2>
      <p className="mt-1 text-sm text-muted">
        Both are off unless you turn them on. Only aggregated, anonymised data is ever shared otherwise.{" "}
        <Link href="/data/" className="text-fg underline underline-offset-2 hover:no-underline">
          How we treat your data
        </Link>
      </p>
      {!c && !error && (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      )}
      {c && (
        <ul className="mt-3 grid gap-3 sm:grid-cols-2">
          {CHOICES.map((x) => (
            <li key={x.key}>
              <label className="flex cursor-pointer gap-3 rounded-md border border-line p-3 text-sm has-[:checked]:border-brand">
                <input type="checkbox" className="mt-0.5 h-4 w-4 shrink-0 accent-[rgb(var(--brand))]" checked={c[x.key]} disabled={busy} onChange={(e) => void toggle(x.key, e.target.checked)} />
                <span>
                  <span className="block font-medium">{x.label}</span>
                  <span className="block text-xs text-muted">{x.hint}</span>
                </span>
              </label>
            </li>
          ))}
        </ul>
      )}
      {saved && (
        <p role="status" className="mt-2 text-sm" data-testid="dc-saved">
          {saved}
        </p>
      )}
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
    </section>
  );
}

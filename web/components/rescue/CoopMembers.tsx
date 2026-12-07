"use client";

import { useId, useState } from "react";
import type { Session } from "@/lib/api";
import { putMember, removeMember, type Member } from "@/lib/rescue-market";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg";
const ID_RE = /^[\p{L}\p{N}._/-]{1,40}$/u;

/** A cooperative's member farmers (R2): lots are registered on their behalf, one member each. */
export function CoopMembers({ session, members, onChanged }: { session: Session; members: Member[]; onChanged: () => void }) {
  const [id, setId] = useState("");
  const [name, setName] = useState("");
  const [village, setVillage] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ids = { i: useId(), n: useId(), v: useId() };
  const active = members.filter((m) => m.active);

  const add = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ID_RE.test(id.trim())) return setError("Member ID: 1–40 letters, digits, . _ / or -.");
    if (!name.trim()) return setError("Enter the member's name.");
    setBusy(true);
    setError(null);
    try {
      await putMember(session.token, { id: id.trim(), name: name.trim(), village: village.trim() });
      setId("");
      setName("");
      setVillage("");
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The member was not saved.");
    }
    setBusy(false);
  };
  const remove = async (m: Member) => {
    setBusy(true);
    setError(null);
    try {
      await removeMember(session.token, m.id);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The member was not removed.");
    }
    setBusy(false);
  };

  return (
    <section aria-labelledby="coop-h" className="space-y-2" data-testid="coop-members">
      <h3 id="coop-h" className="text-sm font-semibold">
        Member farmers <span className="font-normal text-muted">({active.length})</span>
      </h3>
      <p className="text-xs text-muted">Report a lot for a member by choosing them in the form above. Keep only a name and village here, no phone numbers.</p>
      {active.length > 0 && (
        <ul className="divide-y divide-line text-sm">
          {active.map((m) => (
            <li key={m.id} className="flex flex-wrap items-center justify-between gap-2 py-1.5" data-testid="coop-member">
              <span>
                {m.name} <span className="text-xs text-muted">· {m.id}{m.village ? ` · ${m.village}` : ""}</span>
              </span>
              <button type="button" className={btn} disabled={busy} onClick={() => remove(m)} aria-label={`Remove ${m.name}`}>
                Remove
              </button>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={add} noValidate className="flex flex-wrap items-end gap-2">
        <div className="w-28">
          <label htmlFor={ids.i} className="block text-xs font-medium">
            Member ID
          </label>
          <input id={ids.i} className={`${field} mt-1`} value={id} maxLength={40} onChange={(e) => setId(e.target.value)} />
        </div>
        <div className="min-w-0 flex-1 basis-36">
          <label htmlFor={ids.n} className="block text-xs font-medium">
            Name
          </label>
          <input id={ids.n} className={`${field} mt-1`} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="min-w-0 flex-1 basis-32">
          <label htmlFor={ids.v} className="block text-xs font-medium">
            Village <span className="font-normal text-muted">(optional)</span>
          </label>
          <input id={ids.v} className={`${field} mt-1`} value={village} maxLength={80} onChange={(e) => setVillage(e.target.value)} />
        </div>
        <button type="submit" className={btn} disabled={busy}>
          Add member
        </button>
      </form>
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </section>
  );
}

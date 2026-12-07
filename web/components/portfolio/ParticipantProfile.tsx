"use client";

import { useCallback, useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import { ACCOUNT_TYPES, PROFILE_STATUS, countryName, getProfile, profileProblems, submitProfile, type AccountType, type Profile, type ProfileInput } from "@/lib/compliance";
import { COUNTRIES } from "@/lib/countries";

const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";

const BADGE: Record<string, string> = {
  none: "border-line text-muted",
  submitted: "border-line text-fg",
  approved: "border-up/60 font-semibold text-up",
  rejected: "border-down/60 font-semibold text-down",
};

type Form = { accountType: AccountType | ""; legalName: string; country: string; organisation: string; beneficialOwner: string };

function fromProfile(p: Profile | null): Form {
  return {
    accountType: p?.accountType || "",
    legalName: p?.legalName ?? "",
    country: p?.country ?? "",
    organisation: p?.organisation ?? "",
    beneficialOwner: p && p.beneficialOwner !== p.legalName ? p.beneficialOwner : "",
  };
}

function ProfileForm({ session, profile, onSaved, onCancel }: { session: Session; profile: Profile | null; onSaved: (p: Profile) => void; onCancel?: () => void }) {
  const ids = { type: useId(), name: useId(), country: useId(), org: useId(), owner: useId(), err: useId() };
  const [f, setF] = useState<Form>(() => fromProfile(profile));
  const [problems, setProblems] = useState<Partial<Record<keyof ProfileInput, string>>>({});
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const set = (k: keyof Form) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF((x) => ({ ...x, [k]: e.target.value }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = profileProblems(f);
    setProblems(p);
    if (Object.keys(p).length) return setError("Please correct the highlighted fields.");
    setBusy(true);
    setError(null);
    try {
      onSaved(await submitProfile(session.token, f as ProfileInput));
    } catch (err) {
      setError(err instanceof Error ? err.message : "The profile could not be sent.");
    } finally {
      setBusy(false);
    }
  };

  const msg = (k: keyof ProfileInput, id: string) =>
    problems[k] ? (
      <p id={`${id}-err`} className="mt-1 text-xs text-down">
        {problems[k]}
      </p>
    ) : null;
  const aria = (k: keyof ProfileInput, id: string) => (problems[k] ? { "aria-invalid": true, "aria-describedby": `${id}-err` } : {});

  return (
    <form onSubmit={submit} noValidate className="mt-3 grid gap-3 sm:grid-cols-2" data-testid="profile-form">
      <fieldset className="sm:col-span-2" aria-describedby={problems.accountType ? `${ids.type}-err` : undefined}>
        <legend className="text-sm font-medium">What describes you best?</legend>
        <div className="mt-1.5 grid gap-2 sm:grid-cols-2">
          {ACCOUNT_TYPES.map((t) => (
            <label key={t.value} className="flex cursor-pointer gap-2 rounded-md border border-line p-2.5 text-sm has-[:checked]:border-brand has-[:checked]:bg-raised">
              <input type="radio" name={`${ids.type}-t`} className="mt-0.5" checked={f.accountType === t.value} onChange={() => setF((x) => ({ ...x, accountType: t.value }))} />
              <span>
                <span className="block font-medium">{t.label}</span>
                <span className="block text-xs text-muted">{t.hint}</span>
              </span>
            </label>
          ))}
        </div>
        {msg("accountType", ids.type)}
      </fieldset>
      <div>
        <label htmlFor={ids.name} className="block text-sm font-medium">
          Legal name
        </label>
        <input id={ids.name} value={f.legalName} onChange={set("legalName")} maxLength={80} autoComplete="name" className={`${field} mt-1`} {...aria("legalName", ids.name)} />
        {msg("legalName", ids.name)}
      </div>
      <div>
        <label htmlFor={ids.country} className="block text-sm font-medium">
          Country
        </label>
        <select id={ids.country} value={f.country} onChange={set("country")} className={`${field} mt-1`} {...aria("country", ids.country)}>
          <option value="">Choose…</option>
          {COUNTRIES.map(([code, name]) => (
            <option key={code} value={code}>
              {name}
            </option>
          ))}
        </select>
        {msg("country", ids.country)}
      </div>
      <div>
        <label htmlFor={ids.org} className="block text-sm font-medium">
          Organisation <span className="font-normal text-muted">(optional)</span>
        </label>
        <input id={ids.org} value={f.organisation} onChange={set("organisation")} maxLength={80} autoComplete="organization" className={`${field} mt-1`} {...aria("organisation", ids.org)} />
        {msg("organisation", ids.org)}
      </div>
      <div>
        <label htmlFor={ids.owner} className="block text-sm font-medium">
          Beneficial owner <span className="font-normal text-muted">(if not you)</span>
        </label>
        <input id={ids.owner} value={f.beneficialOwner} onChange={set("beneficialOwner")} maxLength={80} className={`${field} mt-1`} {...aria("beneficialOwner", ids.owner)} />
        {msg("beneficialOwner", ids.owner)}
      </div>
      <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
        <button type="submit" className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:brightness-95 disabled:opacity-60" disabled={busy}>
          {busy ? "Sending…" : "Send for review"}
        </button>
        {onCancel && (
          <button type="button" className="rounded-md border border-line px-4 py-2 text-sm font-medium hover:bg-raised" onClick={onCancel}>
            Cancel
          </button>
        )}
        {error && (
          <p id={ids.err} role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
      </div>
      <p className="text-xs text-muted sm:col-span-2">
        Simulated check: do not enter ID numbers or documents. The beneficial owner is the person or company that ultimately owns this account;
        the exchange uses it to spot trades between accounts of the same owner.
      </p>
    </form>
  );
}

/** The participant's own profile (type, identity, beneficial owner) and its review status. */
export function ParticipantProfile({ session }: { session: Session }) {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);

  const load = useCallback(async () => {
    try {
      setProfile(await getProfile(session.token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Your profile is unavailable.");
    }
  }, [session.token]);

  useEffect(() => {
    void load();
  }, [load]);

  const status = profile?.status ?? "none";
  const showForm = profile && (status === "none" || editing);

  return (
    <section aria-labelledby="pp-h" className="rounded-xl border border-line bg-surface p-4" data-testid="participant-profile">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="pp-h" className="text-sm font-semibold">
          Participant profile
        </h2>
        {profile && (
          <span className={`rounded-full border px-2 py-0.5 text-xs ${BADGE[status] ?? BADGE.none}`} data-testid="pp-status">
            {PROFILE_STATUS[status]}
          </span>
        )}
      </div>
      {error && !profile ? (
        <p className="mt-2 text-sm">Your profile is unavailable: {error}</p>
      ) : !profile ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading your profile…
        </p>
      ) : (
        <>
          {status === "none" && (
            <p className="mt-2 text-sm text-muted">
              Tell the exchange who you are. The operator reviews every profile; founding members keep the free plan for their first year.
            </p>
          )}
          {status === "rejected" && profile.note && (
            <p role="status" className="mt-2 rounded-md bg-down/10 px-3 py-2 text-sm" data-testid="pp-note">
              The operator asked for changes: “{profile.note}”
            </p>
          )}
          {status !== "none" && !editing && (
            <div className="mt-3">
              <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-2 lg:grid-cols-4">
                <div className="min-w-0">
                  <dt className="text-xs text-muted">Type</dt>
                  <dd>{ACCOUNT_TYPES.find((t) => t.value === profile.accountType)?.label ?? profile.accountType}</dd>
                </div>
                <div className="min-w-0">
                  <dt className="text-xs text-muted">Legal name</dt>
                  <dd className="break-words">{profile.legalName}</dd>
                </div>
                <div className="min-w-0">
                  <dt className="text-xs text-muted">Country</dt>
                  <dd>{countryName(profile.country)}</dd>
                </div>
                <div className="min-w-0">
                  <dt className="text-xs text-muted">Beneficial owner</dt>
                  <dd className="break-words">{profile.beneficialOwner}</dd>
                </div>
                {profile.organisation && (
                  <div className="min-w-0">
                    <dt className="text-xs text-muted">Organisation</dt>
                    <dd className="break-words">{profile.organisation}</dd>
                  </div>
                )}
                <div className="min-w-0">
                  <dt className="text-xs text-muted">Plan</dt>
                  <dd className="capitalize">{profile.plan}</dd>
                </div>
              </dl>
              <div className="mt-3 flex flex-wrap items-center gap-3">
                <button type="button" className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised" onClick={() => setEditing(true)}>
                  {status === "rejected" ? "Fix and resend" : "Edit profile"}
                </button>
                {status === "approved" && <span className="text-xs text-muted">Changing the profile sends it for review again.</span>}
                {status === "submitted" && <span className="text-xs text-muted">The operator will review it.</span>}
              </div>
            </div>
          )}
          {showForm && (
            <ProfileForm
              session={session}
              profile={status === "none" ? null : profile}
              onSaved={(p) => {
                setProfile(p);
                setEditing(false);
              }}
              onCancel={status === "none" ? undefined : () => setEditing(false)}
            />
          )}
        </>
      )}
    </section>
  );
}

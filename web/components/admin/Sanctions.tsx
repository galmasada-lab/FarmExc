"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { checkSanctions, getSanctions, getScreenings, LIST_NAMES, refreshSanctions, reviewScreening, type ListStatus, type SanctionsHit, type Screening } from "@/lib/buyerTrust";
import { btnSm, card, field, primary } from "./ui";

const FILTERS = [
  { review: "pending", label: "To review" },
  { review: "confirmed", label: "Confirmed" },
  { review: "false_positive", label: "Cleared" },
  { review: "", label: "All" },
] as const;

function utc(ms: number) {
  return `${new Date(ms).toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function HitList({ hits }: { hits: SanctionsHit[] }) {
  return (
    <ul className="mt-2 space-y-1 text-xs">
      {hits.map((h) => (
        <li key={`${h.list}:${h.ref}`}>
          <span className="font-semibold">{h.score}%</span> {LIST_NAMES[h.list] ?? h.list} {h.ref}: {h.name}
          {h.matched ? ` (as “${h.matched}”)` : ""} · screened “{h.query}”{h.programme ? ` · ${h.programme}` : ""}
          {h.countries?.length ? ` · ${h.countries.join(", ")}` : ""}
        </li>
      ))}
    </ul>
  );
}

function ReviewForm({ token, s, onDone }: { token: string; s: Screening; onDone: (m: string) => void }) {
  const id = useId();
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const go = async (outcome: "false_positive" | "confirmed") => {
    if (note.trim().length < 3) return setError("Say how you checked it (3-240 characters), e.g. date of birth or registry number compared.");
    setBusy(true);
    setError(null);
    try {
      await reviewScreening(token, s.id, outcome, note.trim());
      onDone(outcome === "confirmed" ? `${s.account}: match confirmed; the account cannot be approved.` : `${s.account}: cleared as a false positive.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The review could not be recorded.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="mt-2 space-y-2">
      <label htmlFor={`${id}-n`} className="block text-xs text-muted">
        How it was checked
      </label>
      <input id={`${id}-n`} value={note} onChange={(e) => setNote(e.target.value)} maxLength={240} className={field} />
      <div className="flex gap-2">
        <button type="button" className={btnSm} disabled={busy} onClick={() => go("false_positive")}>
          Not the listed party
        </button>
        <button type="button" className={btnSm} disabled={busy} onClick={() => go("confirmed")}>
          Confirm the match
        </button>
      </div>
      {error && (
        <p role="alert" className="text-xs text-down">
          {error}
        </p>
      )}
    </div>
  );
}

/** Operator desk: list status, screenings waiting for review, and an ad-hoc check. */
export function Sanctions({ token }: { token: string }) {
  const id = useId();
  const [lists, setLists] = useState<{ live: boolean; lists: ListStatus[] } | null>(null);
  const [filter, setFilter] = useState<string>("pending");
  const [rows, setRows] = useState<Screening[] | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [country, setCountry] = useState("");
  const [hits, setHits] = useState<SanctionsHit[] | null>(null);

  const load = useCallback(() => {
    getSanctions(token)
      .then(setLists)
      .catch((e) => setError(e instanceof Error ? e.message : "Sanctions status unavailable."));
    getScreenings(token, filter)
      .then(setRows)
      .catch((e) => setError(e instanceof Error ? e.message : "Screenings unavailable."));
  }, [token, filter]);
  useEffect(load, [load]);

  const check = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    try {
      setHits((await checkSanctions(token, [name.trim()], country.trim().toUpperCase())).hits);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The check failed.");
    }
  };

  return (
    <section className={`${card} p-5`} aria-labelledby={`${id}-h`} data-testid="sanctions-desk">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id={`${id}-h`} className="text-lg font-semibold">
          Sanctions screening
        </h2>
        <button
          type="button"
          className={btnSm}
          onClick={async () => {
            await refreshSanctions(token).catch(() => {});
            setMsg("Download of the UN, EU and OFAC lists started; reload in a few minutes.");
          }}
        >
          Update lists now
        </button>
      </div>
      {lists && (
        <ul className="mt-2 space-y-0.5 text-xs text-muted">
          {lists.lists.map((l) => (
            <li key={l.list}>
              {LIST_NAMES[l.list] ?? l.list}:{" "}
              {l.fetchedMs ? `${l.entries.toLocaleString("en")} entries, ${utc(l.fetchedMs)}` : "not loaded yet"}
              {l.lastError ? <span className="text-down"> · last download failed: {l.lastError}</span> : null}
            </li>
          ))}
          {!lists.live && <li>Daily download is off (FARMEXC_SANCTIONS is not live).</li>}
        </ul>
      )}
      {msg && <p className="mt-2 text-sm text-up">{msg}</p>}
      {error && <p className="mt-2 text-sm text-down">{error}</p>}
      <div className="mt-3 flex flex-wrap gap-1" role="group" aria-label="Filter">
        {FILTERS.map((f) => (
          <button key={f.review} type="button" className={btnSm} aria-pressed={filter === f.review} onClick={() => setFilter(f.review)}>
            {f.label}
          </button>
        ))}
      </div>
      {rows && rows.length === 0 && <p className="mt-3 text-sm text-muted">Nothing here.</p>}
      <ul className="mt-3 divide-y divide-line">
        {rows?.map((s) => (
          <li key={s.id} className="py-3 text-sm">
            <p>
              <span className="font-semibold">{s.account}</span> · {s.names.join(" / ")} · {s.country} · {utc(s.tsMs)} ·{" "}
              {s.result.replace("_", " ")}
              {s.review !== "none" && s.review !== "pending" ? ` · ${s.review.replace("_", " ")} by ${s.reviewedBy}: ${s.note}` : ""}
            </p>
            {s.hits.length > 0 && <HitList hits={s.hits} />}
            {s.review === "pending" && (
              <ReviewForm
                token={token}
                s={s}
                onDone={(m) => {
                  setMsg(m);
                  load();
                }}
              />
            )}
          </li>
        ))}
      </ul>
      <form onSubmit={check} className="mt-4 grid gap-2 sm:grid-cols-[1fr_6rem_auto]">
        <label className="sr-only" htmlFor={`${id}-name`}>
          Name to check
        </label>
        <input id={`${id}-name`} placeholder="Check a name" value={name} onChange={(e) => setName(e.target.value)} className={field} maxLength={120} />
        <label className="sr-only" htmlFor={`${id}-c`}>
          Country code
        </label>
        <input id={`${id}-c`} placeholder="Country" value={country} onChange={(e) => setCountry(e.target.value)} className={field} maxLength={2} />
        <button type="submit" className={primary}>
          Check
        </button>
      </form>
      {hits && (hits.length ? <HitList hits={hits} /> : <p className="mt-2 text-xs text-muted">No match on the loaded lists.</p>)}
      <p className="mt-3 text-xs text-muted">
        Identity approval waits while a screening is open or confirmed. Lists: UN Security Council, EU financial sanctions, US Treasury OFAC SDN;
        downloaded daily from the publishers. A name match is a lead, not a verdict: compare date of birth, nationality or registry number.
      </p>
    </section>
  );
}

"use client";

import Link from "next/link";
import { useEffect, useId, useState } from "react";
import { ApiError } from "@/lib/api";
import { enroll, getMembers, getOrgInvite, parseEnrollList, vouch, type EnrollResult, type Invite, type Member } from "@/lib/farmer";
import { GUIDES, inviteMessage } from "@/lib/guide";
import { loadSession } from "@/lib/session";
import { explain } from "./FarmerJoin";

const button = "rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90 disabled:opacity-60";

type State = { s: "checking" } | { s: "signed-out" } | { s: "not-org"; why: string } | { s: "ready"; token: string };

/** A co-op's or ministry's desk: its invite link, list enrollment and vouching for members. */
export function OrgDesk() {
  const [state, setState] = useState<State>({ s: "checking" });
  const [invite, setInvite] = useState<Invite | null>(null);
  const [members, setMembers] = useState<Member[]>([]);
  const [list, setList] = useState("");
  const [results, setResults] = useState<EnrollResult[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [msgLang, setMsgLang] = useState("en");
  const [msgCopied, setMsgCopied] = useState(false);
  const msgId = useId();
  const listId = useId();

  const load = async (token: string) => {
    try {
      const [inv, ms] = await Promise.all([getOrgInvite(token), getMembers(token)]);
      setInvite(inv);
      setMembers(ms);
      setState({ s: "ready", token });
    } catch (e) {
      if (e instanceof ApiError && e.status === 403) setState({ s: "not-org", why: explain(e) });
      else if (e instanceof ApiError && e.status === 401) setState({ s: "signed-out" });
      else setState({ s: "not-org", why: explain(e) });
    }
  };

  useEffect(() => {
    const s = loadSession();
    if (s && !/^f-[0-9a-f]{12}$/.test(s.account)) void load(s.token);
    else setState({ s: "signed-out" });
  }, []);

  if (state.s === "checking") return <p className="text-muted">Loading…</p>;
  if (state.s === "signed-out")
    return (
      <p className="rounded-xl border border-line bg-surface p-5 text-sm" data-testid="org-signed-out">
        Sign in with your organisation&apos;s account first.{" "}
        <Link href="/start/" className="underline underline-offset-2">
          Open or sign in to an account
        </Link>
        , then fill in the participant profile as a cooperative or institution on the{" "}
        <Link href="/portfolio/" className="underline underline-offset-2">
          portfolio page
        </Link>
        . Once FarmExc approves it, this page gives you your invite link.
      </p>
    );
  if (state.s === "not-org")
    return (
      <p className="rounded-xl border border-line bg-surface p-5 text-sm" role="alert">
        {state.why}{" "}
        <Link href="/portfolio/" className="underline underline-offset-2">
          Participant profile
        </Link>
      </p>
    );

  const token = state.token;
  const rows = parseEnrollList(list);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (rows.length === 0) {
      setError("Paste at least one line with a phone number.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const r = await enroll(token, rows);
      setResults(r.results);
      setMembers(await getMembers(token));
      setList("");
    } catch (err) {
      setError(explain(err));
    } finally {
      setBusy(false);
    }
  };
  const toggle = async (m: Member) => {
    setError("");
    try {
      const updated = await vouch(token, m.account, !m.vouched);
      setMembers((ms) => ms.map((x) => (x.account === m.account ? updated : x)));
    } catch (err) {
      setError(explain(err));
    }
  };
  const copy = async () => {
    if (!invite) return;
    try {
      await navigator.clipboard.writeText(invite.link);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  const guide = GUIDES.find((g) => g.lang === msgLang) ?? GUIDES[0]!;
  const message = invite ? inviteMessage(guide, invite.orgName, invite.link, invite.whatsappLink) : "";
  const copyMessage = async () => {
    try {
      await navigator.clipboard.writeText(message);
      setMsgCopied(true);
    } catch {
      setMsgCopied(false);
    }
  };
  const bad = results?.filter((r) => r.status === "invalid") ?? [];

  return (
    <div className="grid gap-6" data-testid="org-desk">
      {invite && (
        <section aria-labelledby="invite-h" className="rounded-xl border border-line bg-surface p-5">
          <h2 id="invite-h" className="text-lg font-semibold">
            Your invite link
          </h2>
          <p className="mt-1 text-sm text-muted">Forward it to your farmers by SMS, WhatsApp or a poster. Farmers who join through it appear below for you to confirm.</p>
          <p className="mt-3 break-all font-mono text-sm" data-testid="invite-link">
            {invite.link}
          </p>
          <div className="mt-2 flex flex-wrap items-center gap-3 text-sm">
            <button type="button" onClick={copy} className="rounded-md border border-line px-3 py-1.5 hover:bg-raised">
              {copied ? "Copied" : "Copy link"}
            </button>
            {invite.whatsappLink && (
              <a href={invite.whatsappLink} className="underline underline-offset-2" data-testid="invite-whatsapp">
                WhatsApp link
              </a>
            )}
            <span>
              Without internet: text <strong className="font-mono">JOIN {invite.code}</strong> to FarmExc once SMS opens at launch.
            </span>
          </div>
          <p className="mt-2 text-xs text-muted">
            {invite.joined} joined through it, {invite.confirmed} with a confirmed phone.
          </p>
          <div className="mt-4">
            <label htmlFor={msgId} className="text-sm font-medium">
              Message to forward to your farmers
            </label>{" "}
            <select
              id={msgId}
              value={msgLang}
              onChange={(e) => {
                setMsgLang(e.target.value);
                setMsgCopied(false);
              }}
              className="ml-2 rounded-md border border-line bg-bg px-2 py-1 text-sm"
            >
              {GUIDES.map((g) => (
                <option key={g.lang} value={g.lang}>
                  {g.name}
                </option>
              ))}
            </select>
            <p lang={guide.lang} dir={guide.dir} className="mt-2 whitespace-pre-line rounded-md border border-line bg-bg p-3 text-sm" data-testid="invite-message">
              {message}
            </p>
            <div className="mt-2 flex flex-wrap gap-3 text-sm">
              <button type="button" onClick={copyMessage} className="rounded-md border border-line px-3 py-1.5 hover:bg-raised">
                {msgCopied ? "Copied" : "Copy message"}
              </button>
              <a href="/farmers/guide/" className="underline underline-offset-2">
                Farmer guide in 7 languages
              </a>
            </div>
          </div>
        </section>
      )}

      <section aria-labelledby="enroll-h" className="rounded-xl border border-line bg-surface p-5">
        <h2 id="enroll-h" className="text-lg font-semibold">
          Enroll farmers from your list
        </h2>
        <form onSubmit={submit} className="mt-2 grid gap-3">
          <label htmlFor={listId} className="text-sm">
            One farmer per line: phone, name, village, crop, latitude, longitude. Only the phone is required. Up to 1,000 at a time; you can paste from a spreadsheet.
          </label>
          <textarea
            id={listId}
            rows={6}
            value={list}
            onChange={(e) => setList(e.target.value)}
            className="w-full rounded-md border border-line bg-bg px-3 py-2 font-mono text-sm"
            placeholder={"+254711000001, Amina Wanjiru, Molo, potatoes\n+254711000002, Juma Otieno, Elburgon, maize, -0.30, 35.80"}
          />
          <p className="text-xs text-muted">
            Listing a farmer means your organisation vouches that they are a real member. From launch each farmer gets a text message and confirms the number by replying.
          </p>
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" disabled={busy} className={button}>
              {busy ? "Enrolling…" : `Enroll ${rows.length || ""} farmer${rows.length === 1 ? "" : "s"}`}
            </button>
            {error && (
              <p role="alert" className="text-sm text-down">
                {error}
              </p>
            )}
          </div>
        </form>
        {results && (
          <div className="mt-3 text-sm" role="status" data-testid="enroll-results">
            <p>
              {results.filter((r) => r.status === "added").length} added, {results.filter((r) => r.status === "updated").length} already on FarmExc, {bad.length} with problems.
            </p>
            {bad.length > 0 && (
              <ul className="mt-1 list-disc pl-5 text-down">
                {bad.slice(0, 20).map((r) => (
                  <li key={r.row}>
                    Line {r.row}: {r.error}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </section>

      <section aria-labelledby="members-h" className="rounded-xl border border-line bg-surface p-5">
        <h2 id="members-h" className="text-lg font-semibold">
          Your farmers ({members.length})
        </h2>
        {members.length === 0 ? (
          <p className="mt-1 text-sm text-muted">No farmers yet. Share your invite link or enroll a list.</p>
        ) : (
          <div className="mt-2 overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="text-left text-muted">
                <tr>
                  <th className="py-1 pr-3 font-medium">Farmer</th>
                  <th className="py-1 pr-3 font-medium">Phone</th>
                  <th className="py-1 pr-3 font-medium">Crops</th>
                  <th className="py-1 pr-3 font-medium">Step</th>
                  <th className="py-1 font-medium">Vouch</th>
                </tr>
              </thead>
              <tbody>
                {members.map((m) => (
                  <tr key={m.account} className="border-t border-line">
                    <td className="py-1 pr-3">
                      {m.name || <span className="font-mono text-muted">{m.account}</span>}
                      {m.village && <span className="text-muted">, {m.village}</span>}
                      {m.invited && <span className="ml-1 text-xs text-muted">(joined by link)</span>}
                    </td>
                    <td className="py-1 pr-3 font-mono">
                      {m.phone} {m.phoneVerified ? "✓" : ""}
                    </td>
                    <td className="py-1 pr-3">{m.crops.join(", ").replace(/_/g, " ") || "—"}</td>
                    <td className="py-1 pr-3">
                      {m.rung}/3 <span className="text-muted">({m.score})</span>
                    </td>
                    <td className="py-1">
                      <button type="button" onClick={() => void toggle(m)} className="rounded-md border border-line px-2 py-1 text-xs hover:bg-raised" aria-pressed={m.vouched}>
                        {m.vouched ? "Vouched ✓" : "Vouch"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

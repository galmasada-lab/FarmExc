"use client";

import Link from "next/link";
import { useCallback, useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import {
  decideDocument,
  documentProblems,
  getChecklist,
  getDocCatalog,
  getMyDeals,
  sha256Hex,
  submitDocument,
  type Checklist,
  type ChecklistItem,
  type Deal,
  type DocType,
  type DocumentInput,
} from "@/lib/buyerTrust";
import { formatMoney } from "@/lib/fx";
import { loadSession } from "@/lib/session";

const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";
const card = "rounded-xl border border-line bg-surface";
const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const primary = "rounded-md bg-brand px-3 py-1.5 text-sm font-semibold text-brand-fg hover:brightness-95 disabled:opacity-60";

const STATUS: Record<string, string> = {
  missing: "Missing",
  submitted: "Waiting for the buyer",
  accepted: "Accepted",
  rejected: "Rejected: hand in a corrected one",
};
const STATUS_CLASS: Record<string, string> = {
  missing: "border-line text-muted",
  submitted: "border-line text-fg",
  accepted: "border-up/60 text-up",
  rejected: "border-down/60 text-down",
};

function HandIn({ token, deal, types, onDone }: { token: string; deal: string; types: DocType[]; onDone: (m: string) => void }) {
  const id = useId();
  const [f, setF] = useState<DocumentInput>({ type: types[0]?.code ?? "", issuer: "", number: "", issuedOn: "", sha256: "" });
  const [fileName, setFileName] = useState("");
  const [problems, setProblems] = useState<Partial<Record<keyof DocumentInput, string>>>({});
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const pick = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setFileName(file.name);
    const sha256 = await sha256Hex(await file.arrayBuffer());
    setF((x) => ({ ...x, sha256 }));
  };
  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = documentProblems(f);
    setProblems(p);
    if (Object.keys(p).length) return;
    setBusy(true);
    setError(null);
    try {
      await submitDocument(token, deal, { ...f, issuer: f.issuer.trim(), number: f.number.trim() });
      onDone("Document handed in. The buyer has been asked to check it.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "The document could not be handed in.");
    } finally {
      setBusy(false);
    }
  };
  const err = (k: keyof DocumentInput) =>
    problems[k] ? (
      <p id={`${id}-${k}-err`} className="mt-1 text-xs text-down">
        {problems[k]}
      </p>
    ) : null;
  const aria = (k: keyof DocumentInput) => (problems[k] ? { "aria-invalid": true, "aria-describedby": `${id}-${k}-err` } : {});

  return (
    <form onSubmit={send} noValidate className="mt-4 grid gap-3 rounded-md border border-line p-4 sm:grid-cols-2" data-testid="hand-in">
      <p className="text-sm font-semibold sm:col-span-2">Hand in a document</p>
      <div>
        <label htmlFor={`${id}-type`} className="block text-xs text-muted">
          Document
        </label>
        <select id={`${id}-type`} value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} className={`${field} mt-1`} {...aria("type")}>
          {types.map((t) => (
            <option key={t.code} value={t.code}>
              {t.name}
            </option>
          ))}
        </select>
        {err("type")}
      </div>
      <div>
        <label htmlFor={`${id}-issuer`} className="block text-xs text-muted">
          Issued by
        </label>
        <input id={`${id}-issuer`} value={f.issuer} onChange={(e) => setF({ ...f, issuer: e.target.value })} className={`${field} mt-1`} {...aria("issuer")} />
        {err("issuer")}
      </div>
      <div>
        <label htmlFor={`${id}-number`} className="block text-xs text-muted">
          Certificate number
        </label>
        <input id={`${id}-number`} value={f.number} onChange={(e) => setF({ ...f, number: e.target.value })} className={`${field} mt-1 font-mono`} {...aria("number")} />
        {err("number")}
      </div>
      <div>
        <label htmlFor={`${id}-date`} className="block text-xs text-muted">
          Issue date
        </label>
        <input id={`${id}-date`} type="date" value={f.issuedOn} onChange={(e) => setF({ ...f, issuedOn: e.target.value })} className={`${field} mt-1`} {...aria("issuedOn")} />
        {err("issuedOn")}
      </div>
      <div className="sm:col-span-2">
        <label htmlFor={`${id}-file`} className="block text-xs text-muted">
          The document file (PDF or photo). It stays on your device: only its fingerprint is sent, and you send the file itself to the buyer.
        </label>
        <input id={`${id}-file`} type="file" onChange={pick} className="mt-1 text-sm" {...aria("sha256")} />
        {f.sha256 && (
          <p className="mt-1 break-all font-mono text-xs text-muted">
            {fileName}: SHA-256 {f.sha256}
          </p>
        )}
        {err("sha256")}
      </div>
      <div className="sm:col-span-2">
        <button type="submit" className={primary} disabled={busy}>
          {busy ? "Sending…" : "Hand in"}
        </button>
        {error && (
          <p role="alert" className="mt-2 text-sm text-down">
            {error}
          </p>
        )}
      </div>
    </form>
  );
}

function Review({ token, deal, item, onDone }: { token: string; deal: string; item: ChecklistItem; onDone: (m: string) => void }) {
  const id = useId();
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const doc = item.document!;
  const go = async (accept: boolean) => {
    if (!accept && note.trim().length < 3) return setError("Tell the seller what to fix (3-240 characters).");
    setBusy(true);
    setError(null);
    try {
      await decideDocument(token, deal, doc.id, accept, note.trim());
      onDone(accept ? `${item.name} accepted.` : `${item.name} sent back to the seller.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The decision could not be recorded.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="mt-2 space-y-2" data-testid="review-doc">
      <p className="text-xs text-muted">
        Compare the file the seller sent you with this fingerprint before accepting (on a computer: <code>sha256sum file</code>):{" "}
        <span className="break-all font-mono">{doc.sha256}</span>
      </p>
      <label htmlFor={`${id}-note`} className="block text-xs text-muted">
        Note (required to send it back)
      </label>
      <input id={`${id}-note`} value={note} onChange={(e) => setNote(e.target.value)} maxLength={240} className={field} />
      <div className="flex gap-2">
        <button type="button" className={primary} disabled={busy} onClick={() => go(true)}>
          Accept
        </button>
        <button type="button" className={btn} disabled={busy} onClick={() => go(false)}>
          Send back
        </button>
      </div>
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </div>
  );
}

function DealDocs({ session, deal, catalog }: { session: Session; deal: Deal; catalog: DocType[] }) {
  const [cl, setCl] = useState<Checklist | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const load = useCallback(() => {
    getChecklist(session.token, deal.id)
      .then(setCl)
      .catch((e) => setError(e instanceof Error ? e.message : "The documents could not be loaded."));
  }, [session.token, deal.id]);
  useEffect(load, [load]);
  const done = (m: string) => {
    setMsg(m);
    load();
  };
  if (error) return <p className="text-sm text-down">{error}</p>;
  if (!cl) return <p className="text-sm text-muted">Loading documents…</p>;
  const seller = session.account === cl.seller;
  const buyer = session.account === cl.buyer;
  const final = ["released", "refunded", "settled", "cancelled"].includes(cl.escrowStatus);
  const open = cl.items.filter((i) => i.status === "missing" || i.status === "rejected").map((i) => i.code);
  const types = [...catalog.filter((c) => open.includes(c.code)), ...catalog.filter((c) => !open.includes(c.code) && !cl.items.some((i) => i.code === c.code))];
  return (
    <div data-testid="deal-docs">
      <p className="text-sm" role="status">
        {cl.waiting.length === 0
          ? "All required documents are accepted: documents no longer hold up payment."
          : `Payment to the seller waits for ${cl.waiting.length} document${cl.waiting.length === 1 ? "" : "s"}.`}
      </p>
      {msg && <p className="mt-1 text-sm text-up">{msg}</p>}
      <ul className="mt-3 divide-y divide-line">
        {cl.items.map((it) => (
          <li key={it.code} className="py-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="font-medium">
                {it.name}
                {!it.required && <span className="ml-1 text-xs text-muted">(extra)</span>}
              </span>
              <span className={`rounded-full border px-2 py-0.5 text-xs ${STATUS_CLASS[it.status]}`}>{STATUS[it.status]}</span>
            </div>
            {it.reason && <p className="text-xs text-muted">{it.reason}</p>}
            {it.document && (
              <p className="mt-1 text-xs text-muted">
                No. {it.document.number} from {it.document.issuer}, issued {it.document.issuedOn}
                {it.document.note ? `. Buyer's note: ${it.document.note}` : ""}
                {it.inEscrow ? ". Recorded in the escrow." : ""}
              </p>
            )}
            {buyer && !final && it.status === "submitted" && <Review token={session.token} deal={deal.id} item={it} onDone={done} />}
          </li>
        ))}
      </ul>
      {seller && !final && types.length > 0 && <HandIn token={session.token} deal={deal.id} types={types} onDone={done} />}
    </div>
  );
}

export function MyDeals() {
  const [session, setSession] = useState<Session | null | undefined>(undefined);
  const [deals, setDeals] = useState<Deal[] | null>(null);
  const [catalog, setCatalog] = useState<DocType[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => setSession(loadSession()), []);
  useEffect(() => {
    if (!session) return;
    getMyDeals(session.token)
      .then((d) => {
        setDeals(d);
        if (d.length === 1) setOpen(d[0]!.id);
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Your deals could not be loaded."));
    getDocCatalog()
      .then((c) => setCatalog(c.documents))
      .catch(() => {});
  }, [session]);

  if (session === undefined) return null;
  if (!session)
    return (
      <div className={`${card} p-6`}>
        <p className="text-sm">Sign in to see your escrowed deals and their documents.</p>
        <Link href="/start/" className={`${primary} mt-3 inline-block`}>
          Sign in or open an account
        </Link>
      </div>
    );
  if (error) return <p className="text-sm text-down">{error}</p>;
  if (!deals) return <p className="text-sm text-muted">Loading your deals…</p>;
  if (deals.length === 0) return <p className={`${card} p-6 text-sm text-muted`}>You have no escrowed deals yet.</p>;
  return (
    <ul className="space-y-4" data-testid="my-deals">
      {deals.map((d) => {
        const side = d.seller === session.account ? "You sell" : "You buy";
        const c = d.terms.corridor;
        return (
          <li key={d.id} className={`${card} p-5`}>
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <h2 className="font-semibold">
                {side}
                {c ? `: ${c.product}, ${c.origin} → ${c.destination}` : ""} · {formatMoney(d.amountMinor, d.currency)}
              </h2>
              <span className="text-xs text-muted">
                Escrow {d.status.replace(/_/g, " ")} · {d.id}
              </span>
            </div>
            <p className="text-xs text-muted">
              {d.seller === session.account ? (
                <>Buyer: {d.buyer}</>
              ) : (
                <>
                  Seller:{" "}
                  <Link href={`/suppliers/?account=${encodeURIComponent(d.seller)}`} className="underline underline-offset-2 hover:no-underline">
                    {d.seller}
                  </Link>
                </>
              )}
              {d.terms.incoterm ? ` · ${d.terms.incoterm}` : ""}
            </p>
            <button type="button" className={`${btn} mt-3`} aria-expanded={open === d.id} onClick={() => setOpen(open === d.id ? null : d.id)}>
              {open === d.id ? "Hide documents" : "Documents"}
            </button>
            {open === d.id && (
              <div className="mt-4">
                <DealDocs session={session} deal={d} catalog={catalog} />
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}

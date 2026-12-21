"use client";

import { useEffect, useMemo, useState } from "react";
import { getMine, type Deal } from "@/lib/board";
import { buildContract, contractText, CONTRACT_VERSION, DRAFT_NOTICE, LAWYER_QUESTIONS } from "@/lib/contract";
import { loadSession } from "@/lib/session";

const btn2 = "rounded-md border border-line px-3 py-2 text-sm font-semibold disabled:opacity-50 print:hidden";
const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";

export function StandardContract() {
  const [deals, setDeals] = useState<Deal[]>([]);
  const [dealId, setDealId] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    const want = new URLSearchParams(window.location.search).get("deal") ?? "";
    const s = loadSession();
    if (!s) return;
    getMine(s.token).then(
      (m) => {
        setDeals(m.deals ?? []);
        if (want && m.deals?.some((d) => d.id === want)) setDealId(want);
      },
      () => setDeals([]),
    );
  }, []);
  const deal = deals.find((d) => d.id === dealId) ?? null;
  const c = useMemo(() => buildContract(deal), [deal]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(contractText(c));
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  return (
    <div className="space-y-6">
      <p role="note" className="rounded-xl border-2 border-down/60 bg-surface p-4 text-sm font-semibold" data-testid="draft-notice">
        {DRAFT_NOTICE}
      </p>
      <div className="flex flex-wrap items-end gap-3 print:hidden">
        {deals.length > 0 && (
          <label className="block min-w-64 text-sm">
            <span className="font-medium">Fill from your deal</span>
            <select className={field} value={dealId} onChange={(e) => setDealId(e.target.value)}>
              <option value="">Blank template</option>
              {deals.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.product} · {(d.qtyKg / 1000).toLocaleString("en")} t · {d.createdAt.slice(0, 10)}
                </option>
              ))}
            </select>
          </label>
        )}
        <button type="button" className={btn2} onClick={() => window.print()}>
          Print or save as PDF
        </button>
        <button type="button" className={btn2} onClick={copy}>
          {copied ? "Copied" : "Copy as text"}
        </button>
      </div>
      <article className="rounded-xl border border-line bg-surface p-6" data-testid="contract">
        <h2 className="text-2xl font-bold tracking-tight">{c.title}</h2>
        <p className="mt-1 text-sm text-muted">
          Reference {c.reference} · {CONTRACT_VERSION}
        </p>
        <ol className="mt-6 space-y-5">
          {c.sections.map((s) => (
            <li key={s.n}>
              <h3 className="font-semibold">
                {s.n}. {s.heading}
              </h3>
              {s.body.map((b, i) => (
                <p key={i} className="mt-1 text-sm leading-relaxed">
                  {b}
                </p>
              ))}
            </li>
          ))}
        </ol>
      </article>
      <section className="rounded-xl border border-line bg-surface p-6 print:hidden">
        <h2 className="text-xl font-semibold">What the lawyer needs to decide</h2>
        <ol className="mt-3 list-decimal space-y-2 pl-5 text-sm">
          {LAWYER_QUESTIONS.map((q) => (
            <li key={q}>{q}</li>
          ))}
        </ol>
      </section>
    </div>
  );
}

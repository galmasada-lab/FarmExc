"use client";

import { useId, useState } from "react";
import { issueReceipt, textProblem } from "@/lib/admin";
import { PRODUCTS } from "@/lib/products";
import { accountNameProblem } from "@/lib/session";
import { card, field, primary } from "./ui";

/** Issue a digital warehouse receipt to a trader (in the simulation the operator stands in for the warehouse). */
export function IssueReceipt({ token, onIssued }: { token: string; onIssued: () => void }) {
  const id = { product: useId(), grade: useId(), units: useId(), location: useId(), warehouse: useId(), owner: useId() };
  const [v, setV] = useState({ product: "WHT", grade: "", units: "50", location: "", warehouse: "", owner: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setV({ ...v, [k]: e.target.value });

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const units = /^\d{1,7}$/.test(v.units.trim()) ? Number(v.units.trim()) : NaN;
    const owner = v.owner.trim();
    const p =
      textProblem("Grade", v.grade) ??
      (units >= 1 && units <= 1_000_000 ? null : "Units must be a whole number from 1 to 1,000,000.") ??
      textProblem("Location", v.location) ??
      textProblem("Warehouse", v.warehouse) ??
      (owner ? accountNameProblem(owner) && `Owner: ${accountNameProblem(owner)}` : "Owner account is required.");
    if (p) return setError(p);
    setBusy(true);
    setError(null);
    try {
      const r = await issueReceipt(token, { product: v.product, grade: v.grade.trim(), units, location: v.location.trim(), warehouse: v.warehouse.trim(), owner });
      setNotice(`Receipt #${r.id} issued to ${r.owner}: ${r.units} units of ${r.product}.`);
      setV({ ...v, grade: "", owner: "" });
      onIssued();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The receipt could not be issued.");
    } finally {
      setBusy(false);
    }
  };

  const lbl = "block text-xs text-muted";
  return (
    <section aria-labelledby="ir-h" className={card} data-testid="issue-receipt">
      <h2 id="ir-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
        Issue a warehouse receipt
      </h2>
      <form onSubmit={submit} noValidate className="grid gap-3 p-4 sm:grid-cols-2">
        <div>
          <label htmlFor={id.product} className={lbl}>
            Product
          </label>
          <select id={id.product} value={v.product} onChange={set("product")} className={field}>
            {PRODUCTS.map((p) => (
              <option key={p.code} value={p.code}>
                {p.code} · {p.name}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor={id.grade} className={lbl}>
            Grade
          </label>
          <input id={id.grade} value={v.grade} maxLength={80} onChange={set("grade")} className={field} />
        </div>
        <div>
          <label htmlFor={id.units} className={lbl}>
            Units ({PRODUCTS.find((p) => p.code === v.product)?.unit ?? "t"})
          </label>
          <input id={id.units} value={v.units} inputMode="numeric" onChange={set("units")} className={`${field} font-mono`} />
        </div>
        <div>
          <label htmlFor={id.owner} className={lbl}>
            Owner account
          </label>
          <input id={id.owner} value={v.owner} maxLength={32} onChange={set("owner")} className={`${field} font-mono`} autoCapitalize="off" spellCheck={false} />
        </div>
        <div>
          <label htmlFor={id.warehouse} className={lbl}>
            Warehouse
          </label>
          <input id={id.warehouse} value={v.warehouse} maxLength={80} onChange={set("warehouse")} className={field} />
        </div>
        <div>
          <label htmlFor={id.location} className={lbl}>
            Location
          </label>
          <input id={id.location} value={v.location} maxLength={80} onChange={set("location")} className={field} />
        </div>
        <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
          <button type="submit" className={primary} disabled={busy}>
            {busy ? "Issuing…" : "Issue receipt"}
          </button>
          {error && (
            <p role="alert" className="text-sm text-down">
              {error}
            </p>
          )}
          {notice && !error && (
            <p role="status" className="text-sm" data-testid="ir-notice">
              {notice}
            </p>
          )}
        </div>
      </form>
    </section>
  );
}

"use client";

import { useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import { COUNTRIES } from "@/lib/countries";
import { checkLot, getCatalog, submitLot, type CatalogEntry, type LotForm } from "@/lib/rescue";
import type { Member } from "@/lib/rescue-market";

const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";

const EMPTY: LotForm = {
  product: "",
  variety: "",
  grade: "",
  tonnes: "",
  place: "",
  country: "",
  lat: "",
  lon: "",
  storage: "",
  tempC: "",
  harvestedOn: "",
  sellBy: "",
  floorPerKg: "",
};

type K = keyof LotForm;
type SK = Exclude<K, "seasonMonths">;

/** The farmer's one form: what, how much, where, how it is kept, and an optional floor price. */
export function SurplusForm({ session, onSubmitted, members }: { session: Session; onSubmitted: () => void; members?: Member[] | null }) {
  const base = useId();
  const id = (k: K) => `${base}-${k}`;
  const [f, setF] = useState<LotForm>(EMPTY);
  const [catalog, setCatalog] = useState<CatalogEntry[]>([]);
  const [problems, setProblems] = useState<Partial<Record<K, string>>>({});
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const ac = new AbortController();
    getCatalog(ac.signal).then(setCatalog, () => {});
    return () => ac.abort();
  }, []);

  const set = (k: SK) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setF((x) => ({ ...x, [k]: e.target.value }));
  const aria = (k: K) => (problems[k] ? { "aria-invalid": true, "aria-describedby": `${id(k)}-err` } : {});
  const msg = (k: K) =>
    problems[k] ? (
      <p id={`${id(k)}-err`} className="mt-1 text-xs text-down">
        {problems[k]}
      </p>
    ) : null;
  const input = (k: SK, label: string, props: React.InputHTMLAttributes<HTMLInputElement> = {}, hint?: string) => (
    <div>
      <label htmlFor={id(k)} className="block text-sm font-medium">
        {label} {hint && <span className="font-normal text-muted">{hint}</span>}
      </label>
      <input id={id(k)} value={f[k] ?? ""} onChange={set(k)} className={`${field} mt-1`} {...props} {...aria(k)} />
      {msg(k)}
    </div>
  );

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const today = new Date().toISOString().slice(0, 10);
    const { problems: p, lot } = checkLot(f, today);
    setProblems(p);
    setDone(null);
    if (!lot) return setError("Please correct the highlighted fields.");
    setBusy(true);
    setError(null);
    try {
      const saved = await submitLot(session.token, lot);
      setF(EMPTY);
      setDone(`Lot ${saved.id} reported. Its best destinations are listed below.`);
      onSubmitted();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The lot could not be sent.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="grid gap-3 sm:grid-cols-2" data-testid="surplus-form">
      <div>
        <label htmlFor={id("product")} className="block text-sm font-medium">
          Product
        </label>
        <select id={id("product")} value={f.product} onChange={set("product")} className={`${field} mt-1`} {...aria("product")}>
          <option value="">Choose…</option>
          {catalog.map((c) => (
            <option key={c.code} value={c.code}>
              {c.name}
            </option>
          ))}
        </select>
        {msg("product")}
      </div>
      {input("variety", "Variety", { maxLength: 64 }, "(optional)")}
      {input("grade", "Grade", { maxLength: 8, placeholder: "A" })}
      {input("tonnes", "Quantity in tonnes", { inputMode: "decimal" })}
      {input("place", "Where it is", {
        maxLength: 80,
        placeholder: "Farm, cold store or town",
      })}
      <div>
        <label htmlFor={id("country")} className="block text-sm font-medium">
          Country
        </label>
        <select id={id("country")} value={f.country} onChange={set("country")} className={`${field} mt-1`} {...aria("country")}>
          <option value="">Choose…</option>
          {COUNTRIES.map(([code, name]) => (
            <option key={code} value={code}>
              {name}
            </option>
          ))}
        </select>
        {msg("country")}
      </div>
      {input("lat", "Latitude", { inputMode: "decimal", placeholder: "24.85" })}
      {input("lon", "Longitude", {
        inputMode: "decimal",
        placeholder: "89.37",
      })}
      <fieldset className="sm:col-span-2" aria-describedby={problems.storage ? `${id("storage")}-err` : undefined}>
        <legend className="text-sm font-medium">How it is stored</legend>
        <div className="mt-1.5 flex flex-wrap gap-2">
          {(
            [
              ["cold", "Cold store"],
              ["ambient", "Ambient (field, shed, warehouse)"],
            ] as const
          ).map(([v, label]) => (
            <label
              key={v}
              className="flex cursor-pointer items-center gap-2 rounded-md border border-line px-3 py-2 text-sm has-[:checked]:border-brand has-[:checked]:bg-raised"
            >
              <input type="radio" name={`${base}-storage`} checked={f.storage === v} onChange={() => setF((x) => ({ ...x, storage: v }))} />
              {label}
            </label>
          ))}
        </div>
        {msg("storage")}
      </fieldset>
      {input("tempC", "Storage temperature (°C)", { inputMode: "numeric" })}
      {input("harvestedOn", "Harvest date", { type: "date" })}
      {input("sellBy", "Must be sold by", { type: "date" }, "(optional, e.g. new crop)")}
      {input("floorPerKg", "Lowest price you accept, US$/kg", { inputMode: "decimal" }, "(optional)")}
      {members && (
        <div className="sm:col-span-2">
          <label htmlFor={id("memberId")} className="block text-sm font-medium">
            Member farmer
          </label>
          <select id={id("memberId")} value={f.memberId ?? ""} onChange={set("memberId")} className={`${field} mt-1`}>
            <option value="">The cooperative itself</option>
            {members
              .filter((m) => m.active)
              .map((m) => (
                <option key={m.id} value={m.id}>
                  {m.name} ({m.id}
                  {m.village ? `, ${m.village}` : ""})
                </option>
              ))}
          </select>
        </div>
      )}
      <details className="sm:col-span-2 rounded-md border border-line px-3 py-2" open={Boolean(problems.farmId || problems.plot)} data-testid="trace-fields">
        <summary className="cursor-pointer text-sm font-medium">
          Traceability <span className="font-normal text-muted">(optional: farm ID and field plot)</span>
        </summary>
        <p className="mt-1 text-xs text-muted">
          Buyers see only that the lot is traceable. The farm ID and plot go to the buyer with the shipment, for their due diligence (for example EU
          deforestation rules).
        </p>
        <div className="mt-2 grid gap-3 sm:grid-cols-2">
          {input("farmId", "Farm ID", {
            maxLength: 40,
            placeholder: "BD-BOG-0042",
          })}
          <div>
            <label htmlFor={id("plot")} className="block text-sm font-medium">
              Field plot <span className="font-normal text-muted">(lat, lon; one point or 3+ corners)</span>
            </label>
            <textarea
              id={id("plot")}
              rows={2}
              value={f.plot ?? ""}
              onChange={set("plot")}
              className={`${field} mt-1`}
              placeholder="24.850, 89.370"
              {...aria("plot")}
            />
            {msg("plot")}
          </div>
        </div>
      </details>
      <div className="flex flex-wrap items-center gap-3 sm:col-span-2">
        <button
          type="submit"
          className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:brightness-95 disabled:opacity-60"
          disabled={busy}
        >
          {busy ? "Sending…" : "Find destinations"}
        </button>
        {error && (
          <p role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
        {done && (
          <p role="status" className="text-sm" data-testid="surplus-done">
            {done}
          </p>
        )}
      </div>
    </form>
  );
}

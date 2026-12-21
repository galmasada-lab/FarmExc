"use client";

import { useEffect, useId, useState } from "react";
import { getFarmGate, perKgToUnit, type FarmGate } from "@/lib/farmgate";
import { formatMoney } from "@/lib/fx";
import { unitOf } from "@/lib/units";

const field = "w-24 rounded-md border border-line bg-bg px-2 py-1 text-sm text-fg";

/** "What would I get at my farm today?": official market price less trucking and commission. */
export function FarmGateCard({ fao, productName, country, unit }: { fao: number; productName: string; country: string; unit: string }) {
  const [km, setKm] = useState("50");
  const [load, setLoad] = useState("5000");
  const [comm, setComm] = useState("5");
  const [fg, setFg] = useState<FarmGate | null>(null);
  const [note, setNote] = useState("");
  const id = useId();

  useEffect(() => {
    const t = setTimeout(() => {
      getFarmGate({ fao, country, km: Number(km) || 0, loadKg: Number(load) || 5000, commissionPct: Number(comm) || 0 })
        .then((r) => {
          setFg(r);
          setNote("");
        })
        .catch(() => {
          setFg(null);
          setNote(`No official ${productName.toLowerCase()} price for ${country} yet.`);
        });
    }, 300);
    return () => clearTimeout(t);
  }, [fao, country, km, load, comm, productName]);

  const u = unitOf(unit);
  const m = (v: number) => (fg ? formatMoney(perKgToUnit(v, u.mg), fg.currency) : "");
  return (
    <section aria-labelledby={id} className="rounded-xl border border-line bg-surface p-4" data-testid="farm-gate">
      <h2 id={id} className="text-lg font-semibold">
        What a seller gets at the farm gate: {productName} in {country}
      </h2>
      {note && <p className="mt-2 text-sm text-muted">{note}</p>}
      {fg && (
        <>
          <p className="mt-2 text-2xl font-bold" data-testid="farm-gate-net">
            {m(fg.netMinorPerKg)} <span className="text-base font-normal text-muted">per {u.label}</span>
          </p>
          <dl className="mt-2 grid max-w-md grid-cols-[1fr_auto] gap-x-4 text-sm">
            <dt>{fg.basis === "producer" ? "Official farm-gate price" : "Official wholesale price"}</dt>
            <dd className="text-right">{m(fg.marketMinorPerKg)}</dd>
            {fg.basis === "wholesale" && (
              <>
                <dt>Trucking to market ({fg.km} km, {fg.loadKg.toLocaleString("en")} kg load)</dt>
                <dd className="text-right">− {m(fg.transportMinorPerKg)}</dd>
                <dt>Market commission ({fg.commissionPct}%)</dt>
                <dd className="text-right">− {m(fg.commissionMinorPerKg)}</dd>
              </>
            )}
            <dt>FarmExc fee (farmers: free for the first year)</dt>
            <dd className="text-right">{m(fg.farmexcFeeMinorPerKg)}</dd>
          </dl>
          {fg.basis === "wholesale" && (
            <div className="mt-3 flex flex-wrap gap-3 text-sm">
              <label>
                km to market <input className={field} inputMode="numeric" value={km} onChange={(e) => setKm(e.target.value)} />
              </label>
              <label>
                load (kg) <input className={field} inputMode="numeric" value={load} onChange={(e) => setLoad(e.target.value)} />
              </label>
              <label>
                commission % <input className={field} inputMode="numeric" value={comm} onChange={(e) => setComm(e.target.value)} />
              </label>
            </div>
          )}
          <p className="mt-2 text-xs text-muted">
            {fg.estimate} {fg.fxNote ?? ""} Sources: {[...new Set(fg.stages.flatMap((s) => s.attribution))].join("; ")}.
          </p>
        </>
      )}
    </section>
  );
}

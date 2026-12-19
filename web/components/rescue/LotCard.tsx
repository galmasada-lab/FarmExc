"use client";

import { useState } from "react";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { gradeText } from "@/lib/rescue-market";
import { SellFast } from "./SellFast";
import { KIND_LABEL, confirmLot, formatKg, formatPerKg, getOptions, withdrawLot, type Listing, type Lot, type Option, type Valuation } from "@/lib/rescue";
import { fill } from "@/lib/regionsI18n";
import { FreshBadge } from "./Freshness";
import { MarketCheck } from "./MarketCheck";
import { ShareLot, tonnesToKg } from "./ExchangeShare";
import { useRescueWords } from "./lang";

/** One of the farmer's lots: clock, status, and on request its ranked destinations. */
export function LotCard({ session, lot, listing, onChanged }: { session: Session; lot: Lot; listing?: Listing; onChanged: () => void }) {
  const { w, dir, lang } = useRescueWords();
  const [check, setCheck] = useState(false);
  const [kgLeft, setKgLeft] = useState("");
  const [note, setNote] = useState<string | null>(null);
  const [val, setVal] = useState<Valuation | null>(null);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const toggle = async () => {
    if (open) return setOpen(false);
    setOpen(true);
    if (val) return;
    try {
      setVal(await getOptions(session.token, lot.id));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Destinations are unavailable.");
    }
  };

  const withdraw = async () => {
    setBusy(true);
    try {
      await withdrawLot(session.token, lot.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "The lot could not be withdrawn.");
    } finally {
      setBusy(false);
    }
  };

  const confirm = async () => {
    const kg = tonnesToKg(kgLeft, lot.kg);
    if (kg === null) return setError(w.badTonnes);
    setBusy(true);
    try {
      await confirmLot(session.token, lot.id, kg || undefined);
      setKgLeft("");
      setNote(w.confirmed);
      setError(null);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const left = Math.max(lot.daysLeft, lot.daysLeftCold);
  const fresh = lot.freshness;
  return (
    <article className="rounded-lg border border-line bg-bg p-3" data-testid="lot-card">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="font-medium">
          <span className="capitalize">{lot.product}</span> · grade {lot.grade} · {formatKg(lot.kg)}
        </h3>
        <span className={`rounded-full border px-2 py-0.5 text-xs ${lot.status === "open" ? "border-line" : "border-line text-muted"}`}>
          {lot.status === "open" ? `${left} days left` : lot.status === "sold" ? "Sold" : "Withdrawn"}
        </span>
      </div>
      <p className="mt-0.5 text-xs text-muted">
        {lot.id} · {lot.location.name}, {countryName(lot.location.country)} · {lot.storage === "cold" ? `cold store ${lot.storageTempC} °C` : "ambient"}
      </p>
      {lot.status === "open" && fresh && (
        <div dir={dir} lang={lang} className="mt-1.5 space-y-1" data-testid="lot-freshness">
          <FreshBadge f={fresh} />
          <p className="text-xs text-muted">
            {fill(w.confirmEvery, { n: fresh.confirmEveryHours })} {fresh.status === "stale" && <span className="text-down">{w.staleHint}</span>}
          </p>
          {fresh.status !== "expired" && (
            <div className="flex flex-wrap items-end gap-2">
              <div>
                <label htmlFor={`${lot.id}-kgleft`} className="block text-xs">
                  {w.confirmKg}
                </label>
                <input
                  id={`${lot.id}-kgleft`}
                  inputMode="decimal"
                  value={kgLeft}
                  onChange={(e) => setKgLeft(e.target.value)}
                  className="mt-0.5 w-28 rounded-md border border-line bg-bg px-2 py-1 text-sm text-fg"
                />
              </div>
              <button
                type="button"
                className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60"
                disabled={busy}
                onClick={confirm}
              >
                {w.confirm}
              </button>
              {note && (
                <p role="status" className="text-xs">
                  {note}
                </p>
              )}
            </div>
          )}
        </div>
      )}
      {lot.status === "open" && (
        <div className="mt-2 flex flex-wrap gap-2">
          <button type="button" className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised" aria-expanded={open} onClick={toggle}>
            {open ? "Hide destinations" : "Show best destinations"}
          </button>
          <button
            type="button"
            className="rounded-md border border-line px-3 py-1.5 text-sm hover:bg-raised disabled:opacity-60"
            disabled={busy}
            onClick={withdraw}
          >
            Withdraw
          </button>
          <button
            type="button"
            className="rounded-md border border-line px-3 py-1.5 text-sm hover:bg-raised"
            aria-expanded={check}
            onClick={() => setCheck((c) => !c)}
          >
            {check ? w.mcClose : w.mcOpen}
          </button>
        </div>
      )}
      {lot.status === "open" && check && <MarketCheck lotId={lot.id} />}
      {lot.status === "open" && lot.kg > 0 && fresh?.status !== "expired" && <ShareLot session={session} lot={lot} listing={listing} onChanged={onChanged} />}
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {open && !error && !val && (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Valuing destinations…
        </p>
      )}
      {open && val && (
        <div className="mt-3 overflow-x-auto" data-testid="lot-options">
          <table className="w-full min-w-[34rem] text-sm">
            <caption className="sr-only">Destinations for {lot.id}, best first</caption>
            <thead>
              <tr className="text-left text-xs text-muted">
                <th scope="col" className="py-1 pr-3 font-medium">
                  Destination
                </th>
                <th scope="col" className="py-1 pr-3 text-right font-medium">
                  Price
                </th>
                <th scope="col" className="py-1 pr-3 text-right font-medium">
                  Costs
                </th>
                <th scope="col" className="py-1 pr-3 text-right font-medium">
                  You net
                </th>
                <th scope="col" className="py-1 text-right font-medium">
                  Arrives
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {val.options.map((o, i) => {
                const costs = o.prepCentsPerT + o.freightCentsPerT + o.dutyCentsPerT + o.spoilageCentsPerT + o.riskCentsPerT + o.feeCentsPerT;
                return (
                  <tr key={o.destId} data-testid="option-row">
                    <td className="py-1.5 pr-3">
                      <span className={i === 0 ? "font-semibold" : ""}>{o.destName}</span>
                      <span className="block text-xs text-muted">
                        {KIND_LABEL[o.kind]}
                        {o.quote.route !== "collect" && ` · ${o.quote.route.replaceAll("+", " → ")}${o.quote.reefer ? " (reefer)" : ""}`}
                        {o.corridor === "flagged" && " · check import rules"}
                        {o.buyerGrade && ` · ${gradeText(o.buyerGrade)}`}
                      </span>
                    </td>
                    <td className="py-1.5 pr-3 text-right font-mono">{formatPerKg(o.priceCentsPerT)}</td>
                    <td className="py-1.5 pr-3 text-right font-mono">{formatPerKg(costs)}</td>
                    <td className={`py-1.5 pr-3 text-right font-mono ${o.netCentsPerT < 0 ? "text-down" : "font-semibold"}`}>{formatPerKg(o.netCentsPerT)}</td>
                    <td className="whitespace-nowrap py-1.5 text-right font-mono">{o.fallback ? "on site" : `${o.arrivalDays} d`}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {val.rejections.length > 0 && (
            <p className="mt-2 text-xs text-muted">
              Not possible: {val.rejections.length} destination
              {val.rejections.length === 1 ? "" : "s"} (wrong product or grade, storage, time or price floor).
            </p>
          )}
          <p className="mt-1 text-xs text-muted" data-testid="option-fee-note">
            {feeNote(val.options)} Freight is estimated from rate tables until carriers quote live. All buyers and prices are simulated.
          </p>
        </div>
      )}
      {open && val && lot.status === "open" && lot.kg > 0 && (
        <SellFast
          session={session}
          lot={lot}
          val={val}
          onSold={() => {
            setVal(null);
            setOpen(false);
            onChanged();
          }}
        />
      )}
    </article>
  );
}

/** One line on the FarmExc fee in the costs: waived in the farmers' first year, or its amount. */
function feeNote(options: Option[]): string {
  const priced = options.filter((o) => !o.fallback && o.priceCentsPerT > 0);
  if (priced.length === 0) return "";
  if (priced.every((o) => o.feeCentsPerT === 0 && o.feeWaiver)) return "Costs include no FarmExc fee: it is waived in farmers' first year.";
  const top = priced[0]!;
  return `Costs include the FarmExc platform fee (${formatPerKg(top.feeCentsPerT)} on ${top.destName}).`;
}

"use client";

import { useCallback, useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import { formatKg, formatPerKg, type Lot, type Valuation } from "@/lib/rescue";
import { OFFER_LABEL, checkSell, createOffer, getLotOffers, sellToStanding, timeLeft, type Offer, type OfferKind } from "@/lib/rescue-market";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";

/**
 * Sell a lot fast: to a buyer's standing order at once, or by an offer to the top buyers (first to
 * accept wins) or a clock auction (the price falls towards your floor). Simulated.
 */
export function SellFast({ session, lot, val, onSold }: { session: Session; lot: Lot; val: Valuation; onSold: () => void }) {
  const [offers, setOffers] = useState<Offer[] | null>(null);
  const [kind, setKind] = useState<OfferKind>("instant");
  const [tonnes, setTonnes] = useState("");
  const [minutes, setMinutes] = useState("60");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ids = { t: useId(), m: useId(), err: useId(), kind: useId() };

  const load = useCallback(async () => {
    try {
      setOffers(await getLotOffers(session.token, lot.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Offers are unavailable.");
    }
  }, [session.token, lot.id]);
  useEffect(() => {
    void load();
  }, [load]);

  const standing = val.options.filter((o) => o.destId.startsWith("standing:"));

  const sellNow = async (destId: string, name: string) => {
    setBusy(true);
    setError(null);
    try {
      const d = await sellToStanding(session.token, lot.id, destId);
      setNotice(`Sold ${formatKg(d.kg)} to ${name} at ${formatPerKg(d.priceCentsPerT)}. Shipment ${d.shipment.id} is booked (simulated).`);
      onSold();
    } catch (e) {
      setError(e instanceof Error ? e.message : "The sale did not go through.");
    } finally {
      setBusy(false);
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = checkSell({ kind, tonnes, minutes }, lot.kg);
    if (!c.input) return setError(c.problem ?? null);
    setBusy(true);
    setError(null);
    try {
      const o = await createOffer(session.token, lot.id, c.input);
      setNotice(
        o.kind === "instant"
          ? `Offered ${formatKg(o.kg)} to ${o.buyers?.length ?? 0} buyer${o.buyers?.length === 1 ? "" : "s"} for ${minutes} minutes.`
          : `Clock auction for ${formatKg(o.kg)} started at ${formatPerKg(o.priceCentsPerT)}.`,
      );
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The offer could not be opened.");
    } finally {
      setBusy(false);
    }
  };

  const now = Date.now();
  return (
    <div className="mt-3 space-y-3 border-t border-line pt-3" data-testid="sell-fast">
      <h4 className="text-sm font-semibold">Sell fast</h4>
      {standing.length > 0 && (
        <div>
          <p className="text-xs text-muted">These buyers committed in advance. Selling to them is immediate.</p>
          <ul className="mt-1 space-y-1">
            {standing.map((o) => (
              <li key={o.destId} className="flex flex-wrap items-center justify-between gap-2 text-sm" data-testid="standing-option">
                <span>
                  {o.destName} · you net <span className="font-mono font-semibold">{formatPerKg(o.netCentsPerT)}</span>
                </span>
                <button type="button" className={btn} disabled={busy} onClick={() => sellNow(o.destId, o.destName)}>
                  Sell now
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
      <form onSubmit={submit} noValidate className="space-y-2">
        <fieldset>
          <legend className="text-xs font-medium">How</legend>
          <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-sm">
            <label className="flex items-center gap-1.5">
              <input type="radio" name={ids.kind} checked={kind === "instant"} onChange={() => setKind("instant")} />
              Offer to the best buyers (first to accept wins)
            </label>
            <label className="flex items-center gap-1.5">
              <input type="radio" name={ids.kind} checked={kind === "clock"} onChange={() => setKind("clock")} />
              Clock auction (price falls to your floor)
            </label>
          </div>
        </fieldset>
        <div className="flex flex-wrap gap-3">
          <div className="w-36">
            <label htmlFor={ids.t} className="block text-xs font-medium">
              Tonnes (empty = all)
            </label>
            <input id={ids.t} inputMode="decimal" className={`${field} mt-1`} value={tonnes} onChange={(e) => setTonnes(e.target.value)} />
          </div>
          <div className="w-36">
            <label htmlFor={ids.m} className="block text-xs font-medium">
              Open for (minutes)
            </label>
            <input id={ids.m} inputMode="numeric" className={`${field} mt-1`} value={minutes} onChange={(e) => setMinutes(e.target.value)} />
          </div>
        </div>
        <button type="submit" className={btn} disabled={busy}>
          {kind === "instant" ? "Send offer" : "Start auction"}
        </button>
      </form>
      {error && (
        <p id={ids.err} role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
      {notice && !error && (
        <p role="status" className="text-sm">
          {notice}
        </p>
      )}
      {offers && offers.length > 0 && (
        <ul className="divide-y divide-line text-sm" data-testid="lot-offers">
          {offers.map((o) => (
            <li key={o.id} className="flex flex-wrap items-baseline justify-between gap-2 py-1.5" data-testid="lot-offer">
              <span>
                {o.kind === "instant" ? "Offer" : "Clock auction"} · {formatKg(o.kg)}
                <span className="block text-xs text-muted">
                  {o.kind === "instant" ? `best ${formatPerKg(o.priceCentsPerT)}` : `now ${formatPerKg(o.priceCentsPerT)}`}
                  {o.winner ? ` · bought by ${o.buyers?.find((b) => b.destId === o.winner)?.name ?? o.winner}` : ""}
                </span>
              </span>
              <span className="font-mono text-xs">{o.state === "open" ? timeLeft(o.expiresMs, now) : OFFER_LABEL[o.state]}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

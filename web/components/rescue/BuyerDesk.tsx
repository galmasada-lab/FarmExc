"use client";

import { useCallback, useEffect, useId, useState } from "react";
import { SplitBreakdown } from "@/components/money/SplitBreakdown";
import { PassportButton } from "@/components/proofs/PassportButton";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { BuyerTenders } from "./Tenders";
import { KIND_LABEL, formatDollars, formatKg, formatPerKg } from "@/lib/rescue";
import {
  ESCROW_LABEL,
  SHIPMENT_LABEL,
  bpsPct,
  checkInspection,
  getMyScore,
  gradeMeets,
  acceptOffer,
  cancelStanding,
  checkStanding,
  getMyDestinations,
  getOpenOffers,
  getShipments,
  getStanding,
  inspectShipment,
  placeStanding,
  timeLeft,
  type BuyerDestination,
  type Offer,
  type Score,
  type Shipment,
  type StandingOrder,
} from "@/lib/rescue-market";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";
const msg = (e: unknown, fallback: string) => (e instanceof Error ? e.message : fallback);

/** Offers made to the buyers this account acts for; the first to accept wins. */
function OffersForYou({ session, onDeal }: { session: Session; onDeal: () => void }) {
  const [offers, setOffers] = useState<Offer[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setOffers(await getOpenOffers(session.token));
    } catch (e) {
      setError(msg(e, "Offers are unavailable."));
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load]);

  const accept = async (o: Offer) => {
    setBusy(o.id);
    setError(null);
    try {
      const d = await acceptOffer(session.token, o.id);
      setNotice(`You bought ${formatKg(d.kg)} of ${o.lot.product} at ${formatPerKg(d.priceCentsPerT)}. Shipment ${d.shipment.id} is booked (simulated).`);
      onDeal();
    } catch (e) {
      setError(msg(e, "The offer could not be accepted."));
    }
    setBusy(null);
    await load();
  };

  const now = Date.now();
  return (
    <section aria-labelledby="offers-h" data-testid="buyer-offers">
      <h3 id="offers-h" className="text-sm font-semibold">
        Offers for you
      </h3>
      <p className="mt-1 text-xs text-muted">Farmers offer a lot to the few buyers it nets them most from. The first to accept buys it.</p>
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {notice && !error && (
        <p role="status" className="mt-2 text-sm">
          {notice}
        </p>
      )}
      {!offers ? (
        !error && (
          <p className="mt-2 text-sm text-muted" aria-busy="true">
            Loading…
          </p>
        )
      ) : offers.length === 0 ? (
        <p className="mt-2 text-sm text-muted">No open offers for your buyers right now.</p>
      ) : (
        <ul className="mt-2 divide-y divide-line">
          {offers.map((o) => (
            <li key={o.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2 text-sm" data-testid="buyer-offer">
              <span className="min-w-0">
                <span className="font-medium capitalize">{o.lot.product}</span>
                {o.lot.variety && <span className="text-muted"> · {o.lot.variety}</span>}
                <span className="text-muted"> · grade {o.lot.grade}</span>
                <span className="block text-xs text-muted">
                  {formatKg(o.kg)} · {countryName(o.lot.country)} · {o.lot.daysLeft} days left · {o.kind === "clock" ? "clock auction, ex-farm" : "delivered"}
                  {o.lot.traceable ? " · traceable to the farm" : ""}
                </span>
              </span>
              <span className="flex items-center gap-3">
                <span className="text-right font-mono">
                  {formatPerKg(o.priceCentsPerT)}
                  <span className="block text-xs text-muted">{timeLeft(o.expiresMs, now)}</span>
                </span>
                <button type="button" className={btn} disabled={busy !== null} onClick={() => accept(o)}>
                  Accept
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** Standing rescue orders: a buyer commits in advance, so farmers can sell to it at once. */
function Standing({ session, dests }: { session: Session; dests: BuyerDestination[] }) {
  const [orders, setOrders] = useState<StandingOrder[] | null>(null);
  const [dest, setDest] = useState(dests[0]?.id ?? "");
  const [tonnes, setTonnes] = useState("");
  const [discount, setDiscount] = useState("10");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ids = { d: useId(), t: useId(), p: useId() };
  const load = useCallback(async () => {
    try {
      setOrders(await getStanding(session.token));
    } catch (e) {
      setError(msg(e, "Standing orders are unavailable."));
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = checkStanding(tonnes, discount);
    if (c.kg === undefined || c.discountBps === undefined) return setError(c.problem ?? null);
    setBusy(true);
    setError(null);
    try {
      await placeStanding(session.token, dest, c.kg, c.discountBps);
      setTonnes("");
      await load();
    } catch (err) {
      setError(msg(err, "The standing order was not placed."));
    }
    setBusy(false);
  };

  const cancel = async (id: string) => {
    setBusy(true);
    setError(null);
    try {
      await cancelStanding(session.token, id);
      await load();
    } catch (e) {
      setError(msg(e, "The standing order was not cancelled."));
    }
    setBusy(false);
  };

  const live = (orders ?? []).filter((o) => o.active && o.remainingKg > 0);
  return (
    <section aria-labelledby="standing-h" data-testid="standing-orders">
      <h3 id="standing-h" className="text-sm font-semibold">
        Standing orders
      </h3>
      <p className="mt-1 text-xs text-muted">Commit to take surplus at a discount to your posted price. Farmers can then sell to you instantly.</p>
      <form onSubmit={submit} noValidate className="mt-2 flex flex-wrap items-end gap-3">
        <div className="min-w-0 flex-1 basis-56">
          <label htmlFor={ids.d} className="block text-xs font-medium">
            For
          </label>
          <select id={ids.d} className={`${field} mt-1`} value={dest} onChange={(e) => setDest(e.target.value)}>
            {dests.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name} ({d.product}, {formatPerKg(d.priceCentsPerT)})
              </option>
            ))}
          </select>
        </div>
        <div className="w-28">
          <label htmlFor={ids.t} className="block text-xs font-medium">
            Tonnes
          </label>
          <input id={ids.t} inputMode="decimal" className={`${field} mt-1`} value={tonnes} onChange={(e) => setTonnes(e.target.value)} />
        </div>
        <div className="w-28">
          <label htmlFor={ids.p} className="block text-xs font-medium">
            Discount %
          </label>
          <input id={ids.p} inputMode="decimal" className={`${field} mt-1`} value={discount} onChange={(e) => setDiscount(e.target.value)} />
        </div>
        <button type="submit" className={btn} disabled={busy}>
          Place order
        </button>
      </form>
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {orders && live.length === 0 && <p className="mt-2 text-sm text-muted">No live standing orders.</p>}
      {live.length > 0 && (
        <ul className="mt-2 divide-y divide-line">
          {live.map((o) => (
            <li key={o.id} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm" data-testid="standing-order">
              <span className="min-w-0">
                {o.buyer.name}
                <span className="block text-xs text-muted">
                  {formatKg(o.remainingKg)} left · {(o.discountBps / 100).toLocaleString("en-US")}% off
                </span>
              </span>
              <button type="button" className={btn} disabled={busy} onClick={() => cancel(o.id)}>
                Cancel
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** The buyer side of No Harvest Wasted: offers to accept and standing orders. */
export function BuyerDesk({ session, onDeal }: { session: Session; onDeal: () => void }) {
  const [dests, setDests] = useState<BuyerDestination[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    getMyDestinations(session.token).then(setDests, (e) => setError(msg(e, "Unavailable.")));
  }, [session.token]);
  return (
    <section aria-labelledby="buyer-h" className="space-y-5 rounded-xl border border-line bg-surface p-4" data-testid="buyer-desk">
      <h2 id="buyer-h" className="text-lg font-semibold">
        I buy rescued produce
      </h2>
      {error ? (
        <p className="text-sm">{error}</p>
      ) : !dests ? (
        <p className="text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      ) : dests.length === 0 ? (
        <p className="text-sm text-muted" data-testid="not-a-buyer">
          Your account does not act for a buyer, processor or food bank yet. Buyers are added by FarmExc after a check; ask us to list yours.
        </p>
      ) : (
        <>
          <p className="text-xs text-muted">
            You act for {dests.map((d) => `${d.name} (${KIND_LABEL[d.kind].toLowerCase()})`).join(", ")}.
          </p>
          <OffersForYou session={session} onDeal={onDeal} />
          <Standing session={session} dests={dests} />
          <BuyerTenders session={session} dests={dests} onDeal={onDeal} />
        </>
      )}
    </section>
  );
}

function InspectForm({ session, s, onDone }: { session: Session; s: Shipment; onDone: () => void }) {
  const [grade, setGrade] = useState(s.escrow.spec.grade ?? "");
  const [defects, setDefects] = useState("0");
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ids = { g: useId(), d: useId(), n: useId() };
  const c = checkInspection(grade, defects, note);
  const fails = c.input && (!gradeMeets(c.input.grade, s.escrow.spec.grade) || c.input.defectBps > s.escrow.spec.maxDefectBps);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!c.input) return setError(c.problem ?? null);
    setBusy(true);
    setError(null);
    try {
      await inspectShipment(session.token, s.id, c.input);
      onDone();
    } catch (err) {
      setError(msg(err, "The inspection was not recorded."));
    }
    setBusy(false);
  };
  return (
    <form onSubmit={submit} noValidate className="mt-2 space-y-2" data-testid="inspect-form">
      <p className="text-xs text-muted">
        Agreed: {s.escrow.spec.grade ? `grade ${s.escrow.spec.grade} or better` : "any grade"}, at most {bpsPct(s.escrow.spec.maxDefectBps)} out of spec. A pass
        pays the farmer; a fail opens a dispute that FarmExc reviews.
      </p>
      <div className="flex flex-wrap items-end gap-2">
        <div className="w-24">
          <label htmlFor={ids.g} className="block text-xs font-medium">
            Grade found
          </label>
          <input id={ids.g} className={`${field} mt-1`} value={grade} maxLength={20} onChange={(e) => setGrade(e.target.value)} />
        </div>
        <div className="w-28">
          <label htmlFor={ids.d} className="block text-xs font-medium">
            Defects %
          </label>
          <input id={ids.d} inputMode="decimal" className={`${field} mt-1`} value={defects} onChange={(e) => setDefects(e.target.value)} />
        </div>
        <div className="min-w-0 flex-1 basis-40">
          <label htmlFor={ids.n} className="block text-xs font-medium">
            Note (optional)
          </label>
          <input id={ids.n} className={`${field} mt-1`} value={note} maxLength={200} onChange={(e) => setNote(e.target.value)} />
        </div>
        <button type="submit" className={btn} disabled={busy}>
          {fails ? "Record and dispute" : "Record inspection"}
        </button>
      </div>
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </form>
  );
}

function ScoreLine({ session, reloadKey }: { session: Session; reloadKey: number }) {
  const [sc, setSc] = useState<Score | null>(null);
  useEffect(() => {
    getMyScore(session.token).then(setSc, () => setSc(null));
  }, [session.token, reloadKey]);
  if (!sc) return null;
  return (
    <p className="mt-1 text-xs" data-testid="my-score">
      Your counterparty grade:{" "}
      <span className="font-semibold">{sc.grade === "new" ? `new (${sc.deals} of 3 finished deals)` : `${sc.grade} (${bpsPct(sc.scoreBps)})`}</span>. It comes from
      on-time arrival, inspections and how disputes end, and buyers and farmers see it.
    </p>
  );
}

/** Shipments where the account is the farmer or the buyer. The buyer records the arrival inspection. */
export function Shipments({ session, reloadKey }: { session: Session; reloadKey: number }) {
  const [list, setList] = useState<Shipment[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tick, setTick] = useState(0);
  const load = useCallback(async () => {
    try {
      setList(await getShipments(session.token));
      setError(null);
    } catch (e) {
      setError(msg(e, "Shipments are unavailable."));
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  return (
    <section aria-labelledby="ship-h" className="rounded-xl border border-line bg-surface p-4" data-testid="shipments">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="ship-h" className="text-lg font-semibold">
          Your shipments
        </h2>
        <button type="button" className={btn} onClick={() => void load()}>
          Refresh
        </button>
      </div>
      <p className="mt-1 text-xs text-muted">
        Booked through logistics partners only. Payment is held in a simulated escrow until the buyer's inspection. In simulation no carrier is booked and no money
        moves.
      </p>
      <ScoreLine session={session} reloadKey={reloadKey + tick} />
      {error ? (
        <p className="mt-2 text-sm">{error}</p>
      ) : !list ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      ) : list.length === 0 ? (
        <p className="mt-2 text-sm text-muted">No shipments yet. They appear here when a lot is sold.</p>
      ) : (
        <ul className="mt-3 space-y-3">
          {list.map((s) => {
            const buyer = s.buyer === session.account;
            const last = s.events[s.events.length - 1];
            return (
              <li key={s.id} className="rounded-lg border border-line bg-bg p-3 text-sm" data-testid="shipment">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <span className="min-w-0">
                    <span className="font-medium">{s.id}</span>
                    <span className="text-muted"> · you are the {buyer ? "buyer" : "seller"}</span>
                    <span className="block text-xs text-muted">
                      {formatKg(s.kg)} at {formatPerKg(s.priceCentsPerT)} · {s.carrier} · {s.quote.route}, about {s.quote.days} days
                      {s.quote.estimate ? " (estimate)" : ""}
                    </span>
                  </span>
                  <span className="rounded-full border border-line px-2 py-0.5 text-xs font-medium" data-testid="shipment-state">
                    {SHIPMENT_LABEL[s.state]}
                  </span>
                </div>
                {s.tempBreaches > 0 && (
                  <p className="mt-1 text-xs font-semibold text-down">
                    {s.tempBreaches} temperature breach{s.tempBreaches === 1 ? "" : "es"} reported: check the cargo on arrival.
                  </p>
                )}
                {last?.note && <p className="mt-1 text-xs text-muted">Latest note: {last.note}</p>}
                {s.trace && (s.trace.farmId || s.trace.plot?.length || s.trace.memberId) && (
                  <p className="mt-1 text-xs" data-testid="shipment-trace">
                    Traceability:{" "}
                    {[
                      s.trace.farmId && `farm ${s.trace.farmId}`,
                      s.trace.plot?.length &&
                        (s.trace.plot.length === 1
                          ? `plot at ${(s.trace.plot[0]!.latE6 / 1e6).toFixed(4)}, ${(s.trace.plot[0]!.lonE6 / 1e6).toFixed(4)}`
                          : `plot polygon of ${s.trace.plot.length} points`),
                      s.trace.memberId && `co-op member ${s.trace.memberId}`,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                )}
                <p className={`mt-1 text-xs ${s.escrow.state === "disputed" ? "font-semibold text-down" : ""}`} data-testid="escrow">
                  {formatDollars(s.escrow.amountCents)} · {ESCROW_LABEL[s.escrow.state]}
                  {s.escrow.inspection?.reason ? ` (${s.escrow.inspection.reason})` : ""}
                  {s.escrow.resolution ? `. FarmExc: ${s.escrow.resolution}` : ""}
                </p>
                {s.escrow.split && <SplitBreakdown split={s.escrow.split} totals={s.escrow.totals} testId="shipment-split" />}
                {s.state !== "cancelled" && <PassportButton session={session} shipmentId={s.id} />}
                {buyer && s.state === "arrived" && s.escrow.state === "held" && (
                  <InspectForm
                    session={session}
                    s={s}
                    onDone={() => {
                      void load();
                      setTick((k) => k + 1);
                    }}
                  />
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

"use client";

import { useCallback, useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { formatKg, formatPerKg, getMyLots, type Lot } from "@/lib/rescue";
import {
  TENDER_LABEL,
  awardBid,
  checkTender,
  closeTender,
  getMyTenders,
  getOpenTenders,
  gradeMeets,
  gradeText,
  perKgToCentsPerT,
  placeBid,
  postTender,
  timeLeft,
  type BuyerDestination,
  type Tender,
} from "@/lib/rescue-market";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg";
const msg = (e: unknown, fallback: string) => (e instanceof Error ? e.message : fallback);
const today = () => new Date().toISOString().slice(0, 10);

/** The buyer's tenders (R3): post a need, see bids lowest first, award or close. */
export function BuyerTenders({ session, dests, onDeal }: { session: Session; dests: BuyerDestination[]; onDeal: () => void }) {
  const [list, setList] = useState<Tender[] | null>(null);
  const [f, setF] = useState({ destinationId: dests[0]?.id ?? "", grade: "", tonnes: "", deliverBy: "", maxPerKg: "", hours: "24" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const base = useId();
  const id = (k: string) => `${base}-${k}`;
  const load = useCallback(async () => {
    try {
      setList(await getMyTenders(session.token));
    } catch (e) {
      setError(msg(e, "Tenders are unavailable."));
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load]);
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF((x) => ({ ...x, [k]: e.target.value }));

  const run = async (fn: () => Promise<string>, fail: string) => {
    setBusy(true);
    setError(null);
    try {
      setNotice(await fn());
      await load();
    } catch (e) {
      setError(msg(e, fail));
    }
    setBusy(false);
  };
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const c = checkTender(f, today());
    if (!c.input) return setError(c.problem ?? null);
    const input = c.input;
    void run(async () => {
      const t = await postTender(session.token, input);
      setF((x) => ({ ...x, tonnes: "", maxPerKg: "" }));
      return `Tender ${t.id} is open. Sellers with matching lots were alerted.`;
    }, "The tender was not posted.");
  };

  const now = Date.now();
  return (
    <section aria-labelledby={id("h")} data-testid="buyer-tenders">
      <h3 id={id("h")} className="text-sm font-semibold">
        Tenders
      </h3>
      <p className="mt-1 text-xs text-muted">Ask for what you need. Sellers with matching lots bid down to your maximum; you choose.</p>
      <form onSubmit={submit} noValidate className="mt-2 grid gap-2 sm:grid-cols-3">
        <div className="sm:col-span-3">
          <label htmlFor={id("d")} className="block text-xs font-medium">
            Delivered to
          </label>
          <select id={id("d")} className={`${field} mt-1`} value={f.destinationId} onChange={set("destinationId")}>
            {dests.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name} ({d.product})
              </option>
            ))}
          </select>
        </div>
        {(
          [
            ["tonnes", "Tonnes", { inputMode: "decimal" }],
            ["grade", "Grade or better", { maxLength: 8, placeholder: "any" }],
            ["maxPerKg", "Max US$/kg", { inputMode: "decimal" }],
            ["deliverBy", "Deliver by", { type: "date" }],
            ["hours", "Open for (hours)", { inputMode: "numeric" }],
          ] as const
        ).map(([k, label, props]) => (
          <div key={k}>
            <label htmlFor={id(k)} className="block text-xs font-medium">
              {label}
            </label>
            <input id={id(k)} className={`${field} mt-1`} value={f[k]} onChange={set(k)} {...props} />
          </div>
        ))}
        <div className="flex items-end">
          <button type="submit" className={btn} disabled={busy}>
            Post tender
          </button>
        </div>
      </form>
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
      {list && list.length > 0 && (
        <ul className="mt-3 space-y-3">
          {list.map((t) => (
            <li key={t.id} className="rounded-lg border border-line bg-bg p-3 text-sm" data-testid="my-tender">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="min-w-0">
                  <span className="font-medium">{t.id}</span> · {formatKg(t.remainingKg)} of {formatKg(t.kg)} {t.product}
                  {t.grade ? `, grade ${t.grade}+` : ""}
                  <span className="block text-xs text-muted">
                    by {t.deliverBy} · up to {formatPerKg(t.maxCentsPerT)} delivered · {t.state === "open" ? `closes in ${timeLeft(t.closesMs, now)}` : TENDER_LABEL[t.state]}
                  </span>
                </span>
                {t.state === "open" && (
                  <button type="button" className={btn} disabled={busy} onClick={() => void run(async () => (await closeTender(session.token, t.id), `${t.id} closed.`), "Not closed.")}>
                    Close
                  </button>
                )}
              </div>
              {t.bids && t.bids.length > 0 ? (
                <ul className="mt-2 divide-y divide-line">
                  {t.bids.map((b) => (
                    <li key={b.id} className="flex flex-wrap items-center justify-between gap-2 py-1.5" data-testid="tender-bid">
                      <span className="min-w-0">
                        <span className="font-mono font-semibold">{formatPerKg(b.centsPerT)}</span> · {formatKg(b.kg)} {b.lot.variety ?? ""} grade {b.lot.grade}
                        <span className="block text-xs text-muted">
                          from {countryName(b.lot.country)} · about {b.arrivalDays} days · seller {gradeText(b.sellerGrade).replace("buyer", "seller")}
                          {b.lot.traceable ? " · traceable" : ""}
                        </span>
                      </span>
                      {b.state === "awarded" ? (
                        <span className="text-xs font-medium">Awarded</span>
                      ) : (
                        t.state === "open" && (
                          <button
                            type="button"
                            className={btn}
                            disabled={busy}
                            onClick={() =>
                              void run(async () => {
                                const d = await awardBid(session.token, t.id, b.id);
                                onDeal();
                                return `Awarded: ${formatKg(d.kg)} at ${formatPerKg(d.priceCentsPerT)}. Shipment ${d.shipment.id} is booked (simulated).`;
                              }, "The bid was not awarded.")
                            }
                          >
                            Award
                          </button>
                        )
                      )}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-2 text-xs text-muted">No bids yet.</p>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function BidForm({ session, t, lots, onDone }: { session: Session; t: Tender; lots: Lot[]; onDone: (m: string) => void }) {
  const fit = lots.filter((l) => l.status === "open" && l.kg > 0 && l.product === t.product && gradeMeets(l.grade, t.grade));
  const [lotId, setLotId] = useState(fit[0]?.id ?? "");
  const [tonnes, setTonnes] = useState("");
  const [price, setPrice] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const base = useId();
  if (fit.length === 0) return <p className="mt-2 text-xs text-muted">None of your open lots match this tender.</p>;
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = perKgToCentsPerT(price);
    if (c === undefined) return setError("Enter your delivered price per kg.");
    if (c > t.maxCentsPerT) return setError(`The buyer pays at most ${formatPerKg(t.maxCentsPerT)}.`);
    const tn = tonnes.trim() === "" ? 0 : Number(tonnes);
    if (!Number.isFinite(tn) || tn < 0) return setError("Enter tonnes, or leave empty for as much as fits.");
    setBusy(true);
    setError(null);
    try {
      const b = await placeBid(session.token, t.id, { lotId, kg: Math.round(tn * 1000), centsPerT: c });
      setPrice("");
      onDone(`Bid ${b.id}: ${formatKg(b.kg)} at ${formatPerKg(b.centsPerT)}, arriving in about ${b.arrivalDays} days.`);
    } catch (err) {
      setError(msg(err, "The bid was not placed."));
    }
    setBusy(false);
  };
  return (
    <form onSubmit={submit} noValidate className="mt-2 flex flex-wrap items-end gap-2">
      <div className="min-w-0 flex-1 basis-40">
        <label htmlFor={`${base}-l`} className="block text-xs font-medium">
          Your lot
        </label>
        <select id={`${base}-l`} className={`${field} mt-1`} value={lotId} onChange={(e) => setLotId(e.target.value)}>
          {fit.map((l) => (
            <option key={l.id} value={l.id}>
              {l.id}: {formatKg(l.kg)} grade {l.grade}
            </option>
          ))}
        </select>
      </div>
      <div className="w-24">
        <label htmlFor={`${base}-t`} className="block text-xs font-medium">
          Tonnes
        </label>
        <input id={`${base}-t`} inputMode="decimal" placeholder="all" className={`${field} mt-1`} value={tonnes} onChange={(e) => setTonnes(e.target.value)} />
      </div>
      <div className="w-28">
        <label htmlFor={`${base}-p`} className="block text-xs font-medium">
          US$/kg delivered
        </label>
        <input id={`${base}-p`} inputMode="decimal" className={`${field} mt-1`} value={price} onChange={(e) => setPrice(e.target.value)} />
      </div>
      <button type="submit" className={btn} disabled={busy}>
        Bid
      </button>
      {error && (
        <p role="alert" className="w-full text-sm text-down">
          {error}
        </p>
      )}
    </form>
  );
}

/** Open tenders a seller can bid into with its own lots (R3). */
export function OpenTenders({ session, reloadKey }: { session: Session; reloadKey: number }) {
  const [list, setList] = useState<Tender[] | null>(null);
  const [lots, setLots] = useState<Lot[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      const [ts, ls] = await Promise.all([getOpenTenders(session.token), getMyLots(session.token)]);
      setList(ts);
      setLots(ls);
    } catch (e) {
      setError(msg(e, "Tenders are unavailable."));
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  const now = Date.now();
  return (
    <section aria-labelledby="ot-h" className="rounded-xl border border-line bg-surface p-4" data-testid="open-tenders">
      <h2 id="ot-h" className="text-sm font-semibold">
        Buyers&apos; tenders
      </h2>
      <p className="mt-1 text-xs text-muted">Buyers ask for produce; bid a delivered price with one of your lots. You can only lower your bid.</p>
      {error && (
        <p role="alert" className="mt-2 text-sm text-down">
          {error}
        </p>
      )}
      {notice && (
        <p role="status" className="mt-2 text-sm">
          {notice}
        </p>
      )}
      {!list ? (
        !error && (
          <p className="mt-2 text-sm text-muted" aria-busy="true">
            Loading…
          </p>
        )
      ) : list.length === 0 ? (
        <p className="mt-2 text-sm text-muted">No open tenders right now.</p>
      ) : (
        <ul className="mt-2 divide-y divide-line">
          {list.map((t) => (
            <li key={t.id} className="py-2 text-sm" data-testid="open-tender">
              <span className="font-medium capitalize">{t.product}</span>
              {t.grade ? <span className="text-muted"> · grade {t.grade} or better</span> : null}
              <span className="text-muted"> · {formatKg(t.remainingKg)}</span>
              <span className="block text-xs text-muted">
                {t.destName}
                {t.destName.includes(countryName(t.country)) ? "" : ` (${countryName(t.country)})`} · by {t.deliverBy} · up to {formatPerKg(t.maxCentsPerT)} · closes in {timeLeft(t.closesMs, now)}
              </span>
              {t.bids && t.bids.filter((b) => b.state === "open").length > 0 && (
                <span className="mt-1 block text-xs">Your bid: {formatPerKg(t.bids.filter((b) => b.state === "open")[0]!.centsPerT)}</span>
              )}
              <BidForm
                session={session}
                t={t}
                lots={lots}
                onDone={(m) => {
                  setNotice(m);
                  void load();
                }}
              />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

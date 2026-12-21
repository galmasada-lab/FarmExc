"use client";

import Link from "next/link";
import { useCallback, useEffect, useId, useMemo, useState } from "react";
import type { Session } from "@/lib/api";
import {
  answerBid,
  CERTIFICATIONS,
  createListing,
  getMine,
  getQuality,
  getThread,
  listListings,
  PACKAGING,
  paymentSentence,
  qualityText,
  documentName,
  placeBid,
  rejectionSentence,
  threadsByParty,
  turnOf,
  unitPrice,
  withdrawListing,
  type Bid,
  type BoardFilter,
  type Deal,
  type Listing,
  type ListingInput,
  type Mine,
  type PaymentMethod,
  type QualityAnswer,
  type Remedy,
  type Side,
  type Terms,
} from "@/lib/board";
import {
  convertMinor,
  currencyOf,
  formatMoney,
  getFx,
  parseMoney,
  type FxRates,
} from "@/lib/fx";
import { loadSession } from "@/lib/session";
import {
  defaultUnit,
  kgToUnits,
  perTonneToUnit,
  unitOf,
  unitToPerTonne,
  unitsToKg,
  UNITS,
} from "@/lib/units";
import { explain } from "@/components/farmer/FarmerJoin";
import { FarmGateCard } from "./FarmGateCard";
import { COUNTRIES } from "@/lib/countries";

export interface ProductRef {
  code: number;
  slug: string;
  group: string;
  name: string;
}

const field =
  "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";
const btn =
  "rounded-md bg-brand px-3 py-2 text-sm font-semibold text-white disabled:opacity-50";
const btn2 =
  "rounded-md border border-line px-3 py-2 text-sm font-semibold disabled:opacity-50";
const PREFS = "farmexc-board-prefs";

interface Prefs {
  currency: string;
  unit: string;
  country: string;
}

function loadPrefs(): Prefs | null {
  try {
    const v = JSON.parse(localStorage.getItem(PREFS) ?? "null");
    return v && typeof v.currency === "string" ? (v as Prefs) : null;
  } catch {
    return null;
  }
}

const today = () => new Date().toISOString().slice(0, 10);
const addDays = (d: string, n: number) =>
  new Date(Date.parse(d) + n * 86_400_000).toISOString().slice(0, 10);

/** Price of a listing shown in the reader's currency too, when it differs. */
function Converted({
  minorPerT,
  from,
  to,
  unit,
  fx,
}: {
  minorPerT?: number;
  from: string;
  to: string;
  unit: string;
  fx: FxRates | null;
}) {
  if (!minorPerT || from === to) return null;
  const v = convertMinor(perTonneToUnit(minorPerT, unit), from, to, fx);
  if (v === null) return null;
  return (
    <span className="text-xs text-muted">
      {" "}
      ≈ {formatMoney(v, to)} / {unitOf(unit).label}
    </span>
  );
}

/** The deal card: delivery, packaging, quality, payment timing and what happens on rejection. */
const countryLabel = (c?: string) =>
  c ? (COUNTRIES.find(([k]) => k === c)?.[1] ?? c) : undefined;

export function DealCard({ terms, group }: { terms: Terms; group?: string }) {
  const q = Object.entries(terms.quality ?? {});
  return (
    <dl
      className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[10rem_1fr]"
      data-testid="deal-card"
    >
      <dt className="text-muted">Delivery</dt>
      <dd>
        {terms.incoterm} {terms.place}, {terms.deliverFrom} to {terms.deliverTo}
      </dd>
      {(terms.origin || terms.destination) && (
        <>
          <dt className="text-muted">Route</dt>
          <dd>
            {countryLabel(terms.origin) ?? "the listing's country"} to{" "}
            {countryLabel(terms.destination) ?? "the listing's country"}
          </dd>
        </>
      )}
      <dt className="text-muted">Packaging</dt>
      <dd>{PACKAGING[terms.packaging] ?? terms.packaging}</dd>
      {(terms.grade || q.length > 0) && (
        <>
          <dt className="text-muted">Quality</dt>
          <dd>
            {[terms.grade, ...q.map(([k, v]) => qualityText(k, v))]
              .filter(Boolean)
              .join("; ")}
            {group ? <span className="text-muted"> ({group})</span> : null}
          </dd>
        </>
      )}
      {terms.certifications && terms.certifications.length > 0 && (
        <>
          <dt className="text-muted">Certified</dt>
          <dd>
            {terms.certifications.map((c) => CERTIFICATIONS[c] ?? c).join(", ")}{" "}
            (not checked in the simulation)
          </dd>
        </>
      )}
      <dt className="text-muted">Payment</dt>
      <dd>{paymentSentence(terms)}</dd>
      <dt className="text-muted">If rejected</dt>
      <dd>{rejectionSentence(terms)}</dd>
    </dl>
  );
}

export function BoardDesk({
  products,
  countries,
}: {
  products: ProductRef[];
  countries: readonly (readonly [string, string])[];
}) {
  const [session, setSession] = useState<Session | null>(null);
  const [fx, setFx] = useState<FxRates | null>(null);
  const [prefs, setPrefs] = useState<Prefs>({
    currency: "USD",
    unit: "kg",
    country: "",
  });
  const [filter, setFilter] = useState<BoardFilter>({});
  const [listings, setListings] = useState<Listing[] | null>(null);
  const [mine, setMine] = useState<Mine | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [error, setError] = useState("");
  const byCode = useMemo(
    () => new Map(products.map((p) => [p.code, p])),
    [products],
  );

  useEffect(() => {
    setSession(loadSession());
    // Deep links from the farmer's home: /board/?fao=56&sell=1
    const q = new URLSearchParams(window.location.search);
    const qFao = Number(q.get("fao")) || undefined;
    if (qFao) setFilter((f) => ({ ...f, fao: qFao }));
    if (q.get("sell") === "1") setShowForm(true);
    const p = loadPrefs();
    if (p) setPrefs(p);
    getFx()
      .then((r) => {
        setFx(r);
        if (!p) {
          const region = (navigator.language.split("-")[1] ?? "").toUpperCase();
          if (region)
            setPrefs({
              country: region,
              currency: currencyOf(region, r),
              unit: defaultUnit(region),
            });
        }
      })
      .catch(() => setFx(null));
  }, []);

  const savePrefs = (p: Prefs) => {
    setPrefs(p);
    try {
      localStorage.setItem(PREFS, JSON.stringify(p));
    } catch {
      /* private mode */
    }
  };

  const reload = useCallback(() => {
    listListings(filter, session?.token)
      .then(setListings)
      .catch((e) => {
        setListings([]);
        setError(explain(e));
      });
    if (session)
      getMine(session.token)
        .then(setMine)
        .catch(() => setMine(null));
  }, [filter, session]);

  useEffect(() => reload(), [reload]);

  const product = filter.fao ? byCode.get(filter.fao) : undefined;

  return (
    <div className="space-y-6" data-testid="board">
      <section
        aria-labelledby="view-h"
        className="rounded-xl border border-line bg-surface p-4"
      >
        <h2 id="view-h" className="sr-only">
          Find offers and requests
        </h2>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6">
          <div className="text-sm">
            <label htmlFor="f-side">Looking for</label>
            <select
              id="f-side"
              className={field}
              value={filter.side ?? ""}
              onChange={(e) =>
                setFilter({
                  ...filter,
                  side: (e.target.value || undefined) as Side | undefined,
                })
              }
            >
              <option value="">Offers and requests</option>
              <option value="sell">Produce for sale</option>
              <option value="buy">Buyers&apos; requests</option>
            </select>
          </div>
          <div className="text-sm lg:col-span-2">
            <label htmlFor="f-fao">Product</label>
            <select
              id="f-fao"
              className={field}
              value={filter.fao ?? ""}
              onChange={(e) =>
                setFilter({
                  ...filter,
                  fao: Number(e.target.value) || undefined,
                })
              }
            >
              <option value="">All 299 products</option>
              {products.map((p) => (
                <option key={p.code} value={p.code}>
                  {p.name}
                </option>
              ))}
            </select>
          </div>
          <div className="text-sm">
            <label htmlFor="f-cty">Country</label>
            <select
              id="f-cty"
              className={field}
              value={filter.country ?? ""}
              onChange={(e) =>
                setFilter({ ...filter, country: e.target.value || undefined })
              }
            >
              <option value="">Every country</option>
              {countries.map(([c, n]) => (
                <option key={c} value={c}>
                  {n}
                </option>
              ))}
            </select>
          </div>
          <div className="text-sm">
            <label htmlFor="f-when">When</label>
            <select
              id="f-when"
              className={field}
              value={filter.forward ?? ""}
              onChange={(e) =>
                setFilter({
                  ...filter,
                  forward: (e.target.value || undefined) as
                    | "yes"
                    | "no"
                    | undefined,
                })
              }
            >
              <option value="">Now and before harvest</option>
              <option value="no">Available now</option>
              <option value="yes">Before harvest</option>
            </select>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div className="text-sm">
              <label htmlFor="f-cur">Show in</label>
              <select
                id="f-cur"
                className={field}
                value={prefs.currency}
                onChange={(e) =>
                  savePrefs({ ...prefs, currency: e.target.value })
                }
              >
                {[
                  ...new Set([
                    "USD",
                    "EUR",
                    ...Object.values(fx?.countries ?? {}),
                  ]),
                ]
                  .sort()
                  .map((c) => (
                    <option key={c} value={c}>
                      {c}
                    </option>
                  ))}
              </select>
            </div>
            <div className="text-sm">
              <label htmlFor="f-unit">per</label>
              <select
                id="f-unit"
                className={field}
                value={prefs.unit}
                onChange={(e) => savePrefs({ ...prefs, unit: e.target.value })}
              >
                {UNITS.map((u) => (
                  <option key={u.code} value={u.code}>
                    {u.label}
                  </option>
                ))}
              </select>
            </div>
          </div>
        </div>
        {fx && fx.attributions.length > 0 && (
          <p className="mt-2 text-xs text-muted">
            Exchange rates of {fx.updated}: {fx.attributions.join("; ")}.
          </p>
        )}
      </section>

      {product && prefs.country && (
        <FarmGateCard
          fao={product.code}
          productName={product.name}
          country={filter.country ?? prefs.country}
          unit={prefs.unit}
        />
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-xl font-semibold">
          {listings
            ? `${listings.length} open ${listings.length === 1 ? "listing" : "listings"}`
            : "Loading listings…"}
        </h2>
        {session ? (
          <button
            type="button"
            className={btn}
            onClick={() => setShowForm((v) => !v)}
            aria-expanded={showForm}
          >
            {showForm ? "Close the form" : "List produce or a request"}
          </button>
        ) : (
          <p className="text-sm">
            <Link href="/start/" className="font-semibold underline">
              Open a free account
            </Link>{" "}
            or{" "}
            <Link href="/farmers/" className="font-semibold underline">
              join as a farmer
            </Link>{" "}
            to list, bid and counter.
          </p>
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}

      {showForm && session && (
        <ListingForm
          token={session.token}
          products={products}
          countries={countries}
          prefs={prefs}
          fx={fx}
          initialFao={filter.fao}
          onDone={() => {
            setShowForm(false);
            reload();
          }}
        />
      )}

      <ul className="grid gap-4" aria-label="Listings">
        {(listings ?? []).map((l) => (
          <li key={l.id}>
            <ListingCard
              listing={l}
              prefs={prefs}
              fx={fx}
              session={session}
              expanded={open === l.id}
              onToggle={() => setOpen(open === l.id ? null : l.id)}
              onChanged={reload}
            />
          </li>
        ))}
      </ul>
      {listings && listings.length === 0 && (
        <p className="text-muted">
          Nothing listed for this choice yet. List the first offer or request.
        </p>
      )}

      {session && mine && <MyDesk mine={mine} prefs={prefs} />}
    </div>
  );
}

function ListingCard({
  listing: l,
  prefs,
  fx,
  session,
  expanded,
  onToggle,
  onChanged,
}: {
  listing: Listing;
  prefs: Prefs;
  fx: FxRates | null;
  session: Session | null;
  expanded: boolean;
  onToggle: () => void;
  onChanged: () => void;
}) {
  const id = useId();
  const [err, setErr] = useState("");
  const qty = `${kgToUnits(l.leftKg, prefs.unit).toLocaleString("en")} ${unitOf(prefs.unit).label}`;
  return (
    <article
      className="rounded-xl border border-line bg-surface p-4"
      aria-labelledby={id}
      data-testid="listing"
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="text-xs font-semibold uppercase tracking-wide text-muted">
            {l.side === "sell" ? "For sale" : "Wanted"} · {l.country}
            {l.region ? `, ${l.region}` : ""}
            {l.forward
              ? ` · before harvest${l.harvestDate ? ` (harvest ${l.harvestDate})` : ""}`
              : " · available now"}
            {l.mine ? " · yours" : ""}
          </p>
          <h3 id={id} className="text-lg font-semibold">
            {l.product}
            {l.variety ? `, ${l.variety}` : ""} · {qty}
          </h3>
        </div>
        <p className="text-right">
          <span className="font-semibold">
            {unitPrice(l.priceMinorPerT, l.currency, prefs.unit)}
          </span>
          <br />
          <Converted
            minorPerT={l.priceMinorPerT}
            from={l.currency}
            to={prefs.currency}
            unit={prefs.unit}
            fx={fx}
          />
        </p>
      </div>
      <div className="mt-3">
        <DealCard terms={l.terms} />
      </div>
      {l.note && <p className="mt-2 text-sm">{l.note}</p>}
      <div className="mt-3 flex flex-wrap gap-2">
        <button
          type="button"
          className={btn2}
          aria-expanded={expanded}
          onClick={onToggle}
        >
          {l.mine
            ? `Bids (${l.bids} open)`
            : session
              ? "Bid or ask a question in a counter-offer"
              : "Bid"}
        </button>
        {l.mine && l.status === "open" && session && (
          <button
            type="button"
            className={btn2}
            onClick={() =>
              withdrawListing(session.token, l.id)
                .then(onChanged)
                .catch((e) => setErr(explain(e)))
            }
          >
            Withdraw
          </button>
        )}
      </div>
      {err && (
        <p role="alert" className="mt-2 text-sm text-danger">
          {err}
        </p>
      )}
      {expanded &&
        (session ? (
          <Negotiation
            listing={l}
            token={session.token}
            prefs={prefs}
            onChanged={onChanged}
          />
        ) : (
          <p className="mt-3 text-sm">
            <Link href="/start/" className="underline">
              Open a free account
            </Link>{" "}
            to bid.
          </p>
        ))}
    </article>
  );
}

function Negotiation({
  listing: l,
  token,
  prefs,
  onChanged,
}: {
  listing: Listing;
  token: string;
  prefs: Prefs;
  onChanged: () => void;
}) {
  const [bids, setBids] = useState<Bid[] | null>(null);
  const [err, setErr] = useState("");
  const [deal, setDeal] = useState<Deal | null>(null);
  const load = useCallback(() => {
    getThread(token, l.id)
      .then(setBids)
      .catch((e) => setErr(explain(e)));
  }, [token, l.id]);
  useEffect(() => load(), [load]);

  const act = (b: Bid, action: "accept" | "reject" | "withdraw") =>
    answerBid(token, b.id, action)
      .then((r) => {
        if (r.deal) setDeal(r.deal);
        load();
        onChanged();
      })
      .catch((e) => setErr(explain(e)));

  if (!bids)
    return <p className="mt-3 text-sm text-muted">Loading the negotiation…</p>;
  const threads = l.mine ? threadsByParty(bids) : [{ party: "", bids }];
  return (
    <div className="mt-4 space-y-4 border-t border-line pt-4">
      {deal && (
        <p role="status" className="rounded-md bg-brand/10 p-3 text-sm">
          Deal made: {kgToUnits(deal.qtyKg, prefs.unit).toLocaleString("en")}{" "}
          {unitOf(prefs.unit).label} for{" "}
          {formatMoney(deal.amountMinor, deal.currency)} (simulated).{" "}
          {deal.escrowId
            ? `Escrow ${deal.escrowId} is waiting for the buyer's payment.`
            : deal.escrowNote}
        </p>
      )}
      {l.mine && threads.length === 0 && (
        <p className="text-sm text-muted">No bids yet.</p>
      )}
      {threads.map((t) => {
        const turn = turnOf(t.bids);
        const me = l.mine ? "owner" : "party";
        const last = t.bids[t.bids.length - 1];
        return (
          <section
            key={t.party || "mine"}
            className="space-y-2"
            aria-label={
              l.mine ? `Negotiation with ${t.party}` : "Your negotiation"
            }
          >
            {l.mine && (
              <h4 className="text-sm font-semibold">With {t.party}</h4>
            )}
            <ol className="space-y-1 text-sm">
              {t.bids.map((b) => (
                <li key={b.id} className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">
                    {b.by === me ? "You" : l.mine ? t.party : "Lister"}:
                  </span>
                  {kgToUnits(b.qtyKg, prefs.unit).toLocaleString("en")}{" "}
                  {unitOf(prefs.unit).label} at{" "}
                  {unitPrice(b.priceMinorPerT, l.currency, prefs.unit)}
                  <span className="text-muted">({b.status})</span>
                  {b.note && <span className="text-muted">“{b.note}”</span>}
                  {b.status === "open" && b.by !== me && (
                    <>
                      <button
                        type="button"
                        className={btn}
                        onClick={() => act(b, "accept")}
                      >
                        Accept
                      </button>
                      <button
                        type="button"
                        className={btn2}
                        onClick={() => act(b, "reject")}
                      >
                        Reject
                      </button>
                    </>
                  )}
                  {b.status === "open" && b.by === me && (
                    <button
                      type="button"
                      className={btn2}
                      onClick={() => act(b, "withdraw")}
                    >
                      Withdraw
                    </button>
                  )}
                </li>
              ))}
            </ol>
            {l.status === "open" &&
              (turn === me || (!l.mine && turn === null)) && (
                <BidForm
                  listing={l}
                  token={token}
                  prefs={prefs}
                  party={l.mine ? t.party : undefined}
                  start={last}
                  onDone={() => {
                    load();
                    onChanged();
                  }}
                />
              )}
          </section>
        );
      })}
      {err && (
        <p role="alert" className="text-sm text-danger">
          {err}
        </p>
      )}
    </div>
  );
}

function BidForm({
  listing: l,
  token,
  prefs,
  party,
  start,
  onDone,
}: {
  listing: Listing;
  token: string;
  prefs: Prefs;
  party?: string;
  start?: Bid;
  onDone: () => void;
}) {
  const unit = prefs.unit;
  const [qty, setQty] = useState(
    String(kgToUnits(start?.qtyKg ?? l.leftKg, unit)),
  );
  const startPrice = start?.priceMinorPerT ?? l.priceMinorPerT;
  const [price, setPrice] = useState(
    startPrice
      ? String(
          perTonneToUnit(startPrice, unit) /
            10 ** (l.currency === "JPY" ? 0 : 2),
        )
      : "",
  );
  const [payDays, setPayDays] = useState(
    String((start?.terms ?? l.terms).payDays),
  );
  const [note, setNote] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const qid = useId();
  // The other end of the route: where a buyer takes the goods, or where a seller ships from.
  const laneKey = l.side === "sell" ? "destination" : "origin";
  const [lane, setLane] = useState(
    (start?.terms ?? l.terms)[laneKey] || l.country,
  );
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const minor = parseMoney(price, l.currency);
    const kg = unitsToKg(Number(qty), unit);
    if (minor === null || !kg) {
      setErr("Enter a quantity and a price.");
      return;
    }
    setBusy(true);
    setErr("");
    const base = start?.terms ?? l.terms;
    const pd = Number(payDays);
    try {
      await placeBid(token, l.id, {
        party,
        qtyKg: kg,
        priceMinorPerT: unitToPerTonne(minor, unit),
        note,
        terms:
          pd !== base.payDays || lane !== (base[laneKey] || l.country)
            ? {
                ...base,
                payDays: pd,
                [laneKey]: lane === l.country ? "" : lane,
              }
            : undefined,
      });
      setNote("");
      onDone();
    } catch (e2) {
      setErr(explain(e2));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      onSubmit={submit}
      className="grid gap-2 rounded-md border border-line p-3 sm:grid-cols-5"
      aria-label={start ? "Counter-offer" : "Your bid"}
    >
      <label className="text-sm" htmlFor={`${qid}-q`}>
        Quantity ({unitOf(unit).label})
        <input
          id={`${qid}-q`}
          className={field}
          inputMode="decimal"
          value={qty}
          onChange={(e) => setQty(e.target.value)}
        />
      </label>
      <label className="text-sm" htmlFor={`${qid}-p`}>
        Price per {unitOf(unit).label} ({l.currency})
        <input
          id={`${qid}-p`}
          className={field}
          inputMode="decimal"
          value={price}
          onChange={(e) => setPrice(e.target.value)}
        />
      </label>
      <label className="text-sm" htmlFor={`${qid}-d`}>
        Days to pay after release
        <input
          id={`${qid}-d`}
          className={field}
          inputMode="numeric"
          value={payDays}
          onChange={(e) => setPayDays(e.target.value)}
        />
      </label>
      <label className="text-sm" htmlFor={`${qid}-c`}>
        {l.side === "sell" ? "Goods go to" : "Goods come from"}
        <select
          id={`${qid}-c`}
          className={field}
          value={lane}
          onChange={(e) => setLane(e.target.value)}
        >
          {COUNTRIES.map(([c, n]) => (
            <option key={c} value={c}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="text-sm" htmlFor={`${qid}-n`}>
        Note
        <input
          id={`${qid}-n`}
          className={field}
          value={note}
          maxLength={500}
          onChange={(e) => setNote(e.target.value)}
        />
      </label>
      <div className="sm:col-span-5">
        <button type="submit" className={btn} disabled={busy}>
          {start ? "Send counter-offer" : "Send bid"}
        </button>
        {err && (
          <span role="alert" className="ml-3 text-sm text-danger">
            {err}
          </span>
        )}
      </div>
    </form>
  );
}

function ListingForm({
  token,
  products,
  countries,
  prefs,
  fx,
  initialFao,
  onDone,
}: {
  token: string;
  products: ProductRef[];
  countries: readonly (readonly [string, string])[];
  prefs: Prefs;
  fx: FxRates | null;
  initialFao?: number;
  onDone: () => void;
}) {
  const fid = useId();
  const [side, setSide] = useState<Side>("sell");
  const [fao, setFao] = useState(initialFao ?? 0);
  const [country, setCountry] = useState(prefs.country || "");
  const [currency, setCurrency] = useState(prefs.currency);
  const p = products.find((x) => x.code === fao);
  const [unit, setUnit] = useState(prefs.unit);
  const [qty, setQty] = useState("");
  const [minQty, setMinQty] = useState("");
  const [priceType, setPriceType] = useState<"fixed" | "open">("fixed");
  const [price, setPrice] = useState("");
  const [variety, setVariety] = useState("");
  const [harvest, setHarvest] = useState("");
  const [incoterm, setIncoterm] = useState("FCA");
  const [place, setPlace] = useState("");
  const [packaging, setPackaging] = useState("bulk");
  const [from, setFrom] = useState(addDays(today(), 3));
  const [to, setTo] = useState(addDays(today(), 17));
  const [pay, setPay] = useState<PaymentMethod>("escrow_on_inspection");
  const [advance, setAdvance] = useState("20");
  const [payDays, setPayDays] = useState("3");
  const [hours, setHours] = useState("72");
  const [tol, setTol] = useState("5");
  const [remedy, setRemedy] = useState<Remedy>("price_discount");
  const [grade, setGrade] = useState("");
  const [quality, setQuality] = useState<Record<string, string>>({});
  const [certs, setCerts] = useState<string[]>([]);
  const [note, setNote] = useState("");
  const [spec, setSpec] = useState<QualityAnswer | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!fao) return setSpec(null);
    getQuality(fao)
      .then((q) => {
        setSpec(q);
        setGrade("");
        setQuality({});
      })
      .catch(() => setSpec(null));
    const prod = products.find((x) => x.code === fao);
    if (prod && country) setUnit(defaultUnit(country, prod.group, prod.slug));
  }, [fao, country, products]);

  useEffect(() => {
    if (country && fx) setCurrency(currencyOf(country, fx));
  }, [country, fx]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr("");
    const qtyKg = unitsToKg(Number(qty), unit);
    if (!fao || !country || !qtyKg)
      return setErr("Choose a product, a country and a quantity.");
    let priceMinorPerT: number | undefined;
    if (priceType === "fixed") {
      const m = parseMoney(price, currency);
      if (m === null)
        return setErr(
          `Enter the price per ${unitOf(unit).label} in ${currency}.`,
        );
      priceMinorPerT = unitToPerTonne(m, unit);
    }
    const q: Record<string, number> = {};
    for (const [k, v] of Object.entries(quality)) {
      if (v.trim() === "") continue;
      const n = Math.round(Number(v) * 100);
      if (!Number.isFinite(n)) return setErr(`Quality: ${k} is not a number.`);
      q[k] = n;
    }
    const input: ListingInput = {
      side,
      fao,
      country,
      variety: variety || undefined,
      qtyKg,
      minKg: minQty ? unitsToKg(Number(minQty), unit) : undefined,
      currency,
      unit,
      priceType,
      priceMinorPerT,
      harvestDate: harvest || undefined,
      note: note || undefined,
      terms: {
        incoterm,
        place,
        packaging,
        deliverFrom: from,
        deliverTo: to,
        paymentMethod: pay,
        advancePct: pay === "advance_balance" ? Number(advance) : undefined,
        payDays: Number(payDays),
        inspectionHours: Number(hours),
        tolerancePct: Number(tol),
        remedy,
        grade: grade || undefined,
        quality: Object.keys(q).length ? q : undefined,
        certifications: certs.length ? certs : undefined,
      },
    };
    setBusy(true);
    try {
      await createListing(token, input);
      onDone();
    } catch (e2) {
      setErr(explain(e2));
    } finally {
      setBusy(false);
    }
  };

  const L = (k: string) => `${fid}-${k}`;
  return (
    <form
      onSubmit={submit}
      className="space-y-4 rounded-xl border border-line bg-surface p-4"
      aria-label="New listing"
      data-testid="listing-form"
    >
      <fieldset className="grid gap-3 sm:grid-cols-3">
        <legend className="mb-2 font-semibold">What and where</legend>
        <div className="text-sm">
          <label htmlFor={L("side")}>I want to</label>
          <select
            id={L("side")}
            className={field}
            value={side}
            onChange={(e) => setSide(e.target.value as Side)}
          >
            <option value="sell">Sell</option>
            <option value="buy">Buy</option>
          </select>
        </div>
        <div className="text-sm">
          <label htmlFor={L("fao")}>Product</label>
          <select
            id={L("fao")}
            className={field}
            value={fao || ""}
            onChange={(e) => setFao(Number(e.target.value))}
            required
          >
            <option value="">Choose…</option>
            {products.map((x) => (
              <option key={x.code} value={x.code}>
                {x.name}
              </option>
            ))}
          </select>
        </div>
        <div className="text-sm">
          <label htmlFor={L("var")}>Variety (optional)</label>
          <input
            id={L("var")}
            className={field}
            value={variety}
            maxLength={60}
            onChange={(e) => setVariety(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("cty")}>
            {side === "sell" ? "Where the produce is" : "Where you want it"}
          </label>
          <select
            id={L("cty")}
            className={field}
            value={country}
            onChange={(e) => setCountry(e.target.value)}
            required
          >
            <option value="">Choose…</option>
            {countries.map(([c, n]) => (
              <option key={c} value={c}>
                {n}
              </option>
            ))}
          </select>
        </div>
        <div className="grid grid-cols-2 gap-2">
          <div className="text-sm">
            <label htmlFor={L("qty")}>Quantity</label>
            <input
              id={L("qty")}
              className={field}
              inputMode="decimal"
              value={qty}
              onChange={(e) => setQty(e.target.value)}
              required
            />
          </div>
          <div className="text-sm">
            <label htmlFor={L("unit")}>Unit</label>
            <select
              id={L("unit")}
              className={field}
              value={unit}
              onChange={(e) => setUnit(e.target.value)}
            >
              {UNITS.map((u) => (
                <option key={u.code} value={u.code}>
                  {u.label}
                </option>
              ))}
            </select>
          </div>
        </div>
        <div className="text-sm">
          <label htmlFor={L("min")}>
            Smallest part one {side === "sell" ? "buyer" : "seller"} may take
            (optional)
          </label>
          <input
            id={L("min")}
            className={field}
            inputMode="decimal"
            value={minQty}
            onChange={(e) => setMinQty(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("pt")}>Price</label>
          <select
            id={L("pt")}
            className={field}
            value={priceType}
            onChange={(e) => setPriceType(e.target.value as "fixed" | "open")}
          >
            <option value="fixed">My price</option>
            <option value="open">Open to offers</option>
          </select>
        </div>
        {priceType === "fixed" && (
          <div className="text-sm">
            <label htmlFor={L("price")}>
              Price per {unitOf(unit).label} ({currency})
            </label>
            <input
              id={L("price")}
              className={field}
              inputMode="decimal"
              value={price}
              onChange={(e) => setPrice(e.target.value)}
              required
            />
          </div>
        )}
        <div className="text-sm">
          <label htmlFor={L("cur")}>Currency</label>
          <input
            id={L("cur")}
            className={field}
            value={currency}
            maxLength={3}
            onChange={(e) => setCurrency(e.target.value.toUpperCase())}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("hv")}>Harvest date, if not harvested yet</label>
          <input
            id={L("hv")}
            type="date"
            className={field}
            value={harvest}
            min={today()}
            onChange={(e) => setHarvest(e.target.value)}
          />
        </div>
      </fieldset>

      <fieldset className="grid gap-3 sm:grid-cols-3">
        <legend className="mb-2 font-semibold">Delivery</legend>
        <div className="text-sm">
          <label htmlFor={L("inc")}>Delivery term (Incoterms 2020)</label>
          <select
            id={L("inc")}
            className={field}
            value={incoterm}
            onChange={(e) => setIncoterm(e.target.value)}
          >
            {(
              spec?.incoterms ?? ["EXW", "FCA", "FOB", "CFR", "CIF", "DAP"]
            ).map((i) => (
              <option key={i}>{i}</option>
            ))}
          </select>
        </div>
        <div className="text-sm">
          <label htmlFor={L("place")}>Place (farm, store or port)</label>
          <input
            id={L("place")}
            className={field}
            value={place}
            maxLength={120}
            onChange={(e) => setPlace(e.target.value)}
            required
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("pack")}>Packaging</label>
          <select
            id={L("pack")}
            className={field}
            value={packaging}
            onChange={(e) => setPackaging(e.target.value)}
          >
            {Object.entries(PACKAGING).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div className="text-sm">
          <label htmlFor={L("from")}>Deliver from</label>
          <input
            id={L("from")}
            type="date"
            className={field}
            value={from}
            min={today()}
            onChange={(e) => setFrom(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("to")}>Deliver by</label>
          <input
            id={L("to")}
            type="date"
            className={field}
            value={to}
            min={from}
            onChange={(e) => setTo(e.target.value)}
          />
        </div>
      </fieldset>

      <fieldset className="grid gap-3 sm:grid-cols-3">
        <legend className="mb-2 font-semibold">Payment and rejection</legend>
        <div className="text-sm">
          <label htmlFor={L("pay")}>How the buyer pays</label>
          <select
            id={L("pay")}
            className={field}
            value={pay}
            onChange={(e) => setPay(e.target.value as PaymentMethod)}
          >
            <option value="escrow_on_inspection">
              Escrow, released after inspection
            </option>
            <option value="escrow_on_delivery">
              Escrow, released on arrival
            </option>
            <option value="advance_balance">
              Pre-harvest: advance at signing, rest on delivery
            </option>
          </select>
        </div>
        {pay === "advance_balance" && (
          <div className="text-sm">
            <label htmlFor={L("adv")}>Advance (% of the price, 1-50)</label>
            <input
              id={L("adv")}
              className={field}
              inputMode="numeric"
              value={advance}
              onChange={(e) => setAdvance(e.target.value)}
            />
          </div>
        )}
        <div className="text-sm">
          <label htmlFor={L("pd")}>
            Days until the money reaches the seller
          </label>
          <input
            id={L("pd")}
            className={field}
            inputMode="numeric"
            value={payDays}
            onChange={(e) => setPayDays(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("hrs")}>
            Buyer&apos;s inspection window (hours)
          </label>
          <input
            id={L("hrs")}
            className={field}
            inputMode="numeric"
            value={hours}
            onChange={(e) => setHours(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("tol")}>Quantity tolerance (± %)</label>
          <input
            id={L("tol")}
            className={field}
            inputMode="numeric"
            value={tol}
            onChange={(e) => setTol(e.target.value)}
          />
        </div>
        <div className="text-sm">
          <label htmlFor={L("rem")}>If the quality is off</label>
          <select
            id={L("rem")}
            className={field}
            value={remedy}
            onChange={(e) => setRemedy(e.target.value as Remedy)}
          >
            <option value="price_discount">Price discount</option>
            <option value="return">Buyer may return the goods</option>
            <option value="arbitration">Independent inspector decides</option>
          </select>
        </div>
      </fieldset>

      {spec && (
        <fieldset
          className="grid gap-3 sm:grid-cols-3"
          data-testid="quality-form"
        >
          <legend className="mb-2 font-semibold">
            Quality of {p?.name ?? spec.product}
          </legend>
          <div className="text-sm">
            <label htmlFor={L("grade")}>Grade</label>
            <select
              id={L("grade")}
              className={field}
              value={grade}
              onChange={(e) => setGrade(e.target.value)}
            >
              <option value="">Not stated</option>
              {spec.spec.grades.map((g) => (
                <option key={g}>{g}</option>
              ))}
            </select>
          </div>
          {spec.spec.params.map((q) => (
            <label key={q.code} className="text-sm" htmlFor={L(q.code)}>
              {q.label} (
              {q.limit === "max"
                ? "at most"
                : q.limit === "min"
                  ? "at least"
                  : "about"}
              , {q.unit})
              <input
                id={L(q.code)}
                className={field}
                inputMode="decimal"
                placeholder={q.typical ? String(q.typical / 100) : ""}
                value={quality[q.code] ?? ""}
                onChange={(e) =>
                  setQuality({ ...quality, [q.code]: e.target.value })
                }
              />
            </label>
          ))}
          <div className="text-sm sm:col-span-3">
            <span className="block">
              Certifications (not checked in the simulation)
            </span>
            <span className="mt-1 flex flex-wrap gap-3">
              {spec.certifications.map((c) => (
                <label key={c} className="inline-flex items-center gap-1">
                  <input
                    type="checkbox"
                    checked={certs.includes(c)}
                    onChange={(e) =>
                      setCerts(
                        e.target.checked
                          ? [...certs, c]
                          : certs.filter((x) => x !== c),
                      )
                    }
                  />
                  {CERTIFICATIONS[c] ?? c}
                </label>
              ))}
            </span>
          </div>
          {spec.spec.standards.length > 0 && (
            <p className="text-xs text-muted sm:col-span-3">
              Grades follow: {spec.spec.standards.join("; ")}.
            </p>
          )}
        </fieldset>
      )}

      <div className="block text-sm">
        <label htmlFor={L("note")}>Note for the other side (optional)</label>
        <textarea
          id={L("note")}
          className={field}
          rows={2}
          maxLength={500}
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
      </div>
      <div>
        <button type="submit" className={btn} disabled={busy}>
          {side === "sell" ? "List for sale" : "Post the request"}
        </button>
        {err && (
          <span role="alert" className="ml-3 text-sm text-danger">
            {err}
          </span>
        )}
      </div>
    </form>
  );
}

function MyDesk({ mine, prefs }: { mine: Mine; prefs: Prefs }) {
  if (
    mine.listings.length === 0 &&
    mine.deals.length === 0 &&
    mine.bids.length === 0
  )
    return null;
  return (
    <section
      aria-labelledby="mine-h"
      className="rounded-xl border border-line bg-surface p-4"
      data-testid="board-mine"
    >
      <h2 id="mine-h" className="text-xl font-semibold">
        Your board
      </h2>
      <p className="mt-1 text-sm text-muted">
        {mine.listings.filter((l) => l.status === "open").length} open listings,{" "}
        {mine.bids.filter((b) => b.status === "open").length} open bids,{" "}
        {mine.deals.length} deals.
      </p>
      {mine.deals.length > 0 && (
        <ul className="mt-3 space-y-3">
          {mine.deals.map((d) => (
            <li
              key={d.id}
              className="rounded-md border border-line p-3 text-sm"
            >
              <p className="font-semibold">
                {d.product}:{" "}
                {kgToUnits(d.qtyKg, prefs.unit).toLocaleString("en")}{" "}
                {unitOf(prefs.unit).label} for{" "}
                {formatMoney(d.amountMinor, d.currency)}
                {d.forward ? " (pre-harvest)" : ""}
              </p>
              <p className="text-muted">
                Seller{" "}
                <Link
                  href={`/suppliers/?account=${encodeURIComponent(d.seller)}`}
                  className="underline underline-offset-2"
                >
                  {d.seller}
                </Link>
                , buyer {d.buyer}.{" "}
                {d.escrowId ? `Escrow ${d.escrowId}.` : d.escrowNote}
              </p>
              {d.documents && d.documents.length > 0 && (
                <p className="mt-1" data-testid="deal-documents">
                  The payment is released after these documents are accepted:{" "}
                  {d.documents.map(documentName).join(", ")}.{" "}
                  <Link href="/deals/" className="underline underline-offset-2">
                    Upload and check documents
                  </Link>
                </p>
              )}
              <div className="mt-2">
                <DealCard terms={d.terms} />
              </div>
              <p className="mt-2">
                <Link href={`/contracts/standard/?deal=${encodeURIComponent(d.id)}`} className="underline underline-offset-2">
                  Contract for this deal (draft)
                </Link>
              </p>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

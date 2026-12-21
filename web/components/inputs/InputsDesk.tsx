"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { getMine as getBoardMine, type Listing } from "@/lib/board";
import { countryName } from "@/lib/compliance";
import { formatMoney, parseMoney } from "@/lib/fx";
import {
  answerFinance,
  CATEGORY_LABELS,
  createInputOffer,
  getFinanceDesk,
  getInputsDesk,
  giveVoucher,
  listFinance,
  listInputOffers,
  MAX_ADVANCE_PCT,
  offerFinance,
  orderAction,
  orderInput,
  orderLine,
  parsePct,
  pct,
  previewRepay,
  requestFinance,
  UNIT_LABELS,
  withdrawFinance,
  withdrawInputOffer,
  type FinanceDesk,
  type FinanceRequest,
  type InputOffer,
  type InputOrder,
  type InputsDesk as Desk,
  type Voucher,
} from "@/lib/inputs";
import { loadSession } from "@/lib/session";
import { explain } from "@/components/farmer/FarmerJoin";

const card = "rounded-xl border border-line bg-surface";
const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";
const btn = "rounded-md bg-brand px-3 py-2 text-sm font-semibold text-white disabled:opacity-50";
const btn2 = "rounded-md border border-line px-3 py-2 text-sm font-semibold disabled:opacity-50";

type Countries = readonly (readonly [string, string])[];

function Note({ note }: { note: { ok: boolean; text: string } | null }) {
  if (!note) return null;
  return (
    <p role={note.ok ? "status" : "alert"} className={`text-sm ${note.ok ? "text-up" : "text-down"}`}>
      {note.text}
    </p>
  );
}

function usableVouchers(vs: Voucher[] | null | undefined, o: InputOffer) {
  return (vs ?? []).filter(
    (v) => !v.expired && v.remainingMinor > 0 && v.currency === o.currency && (!v.categories?.length || v.categories.includes(o.category)),
  );
}

function OrderForm({ session, offer, vouchers, onDone }: { session: Session; offer: InputOffer; vouchers: Voucher[]; onDone: () => void }) {
  const [qty, setQty] = useState(String(offer.minQty));
  const [country, setCountry] = useState(offer.countries[0] ?? "");
  const [place, setPlace] = useState("");
  const [voucher, setVoucher] = useState(vouchers[0]?.id ?? "");
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const q = Number(qty);
  const total = Number.isInteger(q) && q > 0 ? q * offer.priceMinor : 0;
  const v = vouchers.find((x) => x.id === voucher);
  const covered = v ? Math.min(v.remainingMinor, total) : 0;
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await orderInput(session.token, offer.id, { qty: q, country, place, voucherId: voucher || undefined });
      setNote({ ok: true, text: "Ordered. The supplier confirms it and the delivery date on your inputs desk below." });
      onDone();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    }
  };
  return (
    <form onSubmit={submit} className="mt-3 space-y-2 border-t border-line pt-3" data-testid="order-form">
      <div className="grid gap-2 sm:grid-cols-3">
        <label className="block text-sm">
          <span className="font-medium">Quantity ({UNIT_LABELS[offer.unit] ?? offer.unit})</span>
          <input className={field} type="number" min={offer.minQty} value={qty} onChange={(e) => setQty(e.target.value)} />
        </label>
        <label className="block text-sm">
          <span className="font-medium">Deliver to</span>
          <select className={field} value={country} onChange={(e) => setCountry(e.target.value)}>
            {offer.countries.map((c) => (
              <option key={c} value={c}>
                {countryName(c)}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium">Delivery place</span>
          <input className={field} required maxLength={120} value={place} onChange={(e) => setPlace(e.target.value)} />
        </label>
      </div>
      {vouchers.length > 0 && (
        <label className="block text-sm">
          <span className="font-medium">Pay with a voucher</span>
          <select className={field} value={voucher} onChange={(e) => setVoucher(e.target.value)}>
            <option value="">No voucher</option>
            {vouchers.map((x) => (
              <option key={x.id} value={x.id}>
                {formatMoney(x.remainingMinor, x.currency)} left{x.note ? ` · ${x.note}` : ""}
              </option>
            ))}
          </select>
        </label>
      )}
      {total > 0 && (
        <p className="text-sm" data-testid="order-total">
          Total {formatMoney(total, offer.currency)}
          {covered > 0 && `: the voucher pays ${formatMoney(covered, offer.currency)}, you pay ${formatMoney(total - covered, offer.currency)}`}
        </p>
      )}
      <button type="submit" className={btn}>
        Order
      </button>
      <Note note={note} />
    </form>
  );
}

function OfferCard({ o, session, vouchers, onChange }: { o: InputOffer; session: Session | null; vouchers: Voucher[]; onChange: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <li className={`${card} p-4`} data-testid="input-offer">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="text-xs font-semibold uppercase tracking-wide text-brand">{CATEGORY_LABELS[o.category] ?? o.category}</p>
          <h3 className="text-lg font-semibold">
            {o.name}
            {o.brand ? ` · ${o.brand}` : ""}
          </h3>
          <p className="text-sm text-muted">
            {o.supplier} · delivers to {o.countries.map(countryName).join(", ")} · {o.leadDays === 0 ? "same day" : `${o.leadDays} days`}
          </p>
        </div>
        <p className="font-mono text-base font-semibold">
          {formatMoney(o.priceMinor, o.currency)} per {UNIT_LABELS[o.unit] ?? o.unit}
        </p>
      </div>
      {o.certified && <p className="mt-2 text-sm">Certified: {o.certified}</p>}
      {o.minQty > 1 && <p className="mt-1 text-sm text-muted">Minimum order {o.minQty.toLocaleString("en")}</p>}
      {o.note && <p className="mt-1 text-sm text-muted">{o.note}</p>}
      {o.mine ? (
        <button type="button" className={`${btn2} mt-3`} onClick={() => session && withdrawInputOffer(session.token, o.id).then(onChange, onChange)}>
          Withdraw your offer
        </button>
      ) : session ? (
        <>
          <button type="button" className={`${btn2} mt-3`} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
            {open ? "Close" : "Order"}
          </button>
          {open && <OrderForm session={session} offer={o} vouchers={vouchers} onDone={onChange} />}
        </>
      ) : null}
    </li>
  );
}

function NewOffer({ session, countries, onDone }: { session: Session; countries: Countries; onDone: () => void }) {
  const [v, setV] = useState({ category: "seed", name: "", brand: "", country: "", unit: "kg", currency: "USD", price: "", minQty: "1", lead: "3", certified: "", note: "" });
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setV({ ...v, [k]: e.target.value });
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const currency = v.currency.trim().toUpperCase();
    const priceMinor = parseMoney(v.price, currency);
    if (!priceMinor) return setNote({ ok: false, text: "Write the price per unit as a number." });
    try {
      await createInputOffer(session.token, {
        category: v.category,
        name: v.name,
        brand: v.brand || undefined,
        countries: [v.country],
        unit: v.unit,
        currency,
        priceMinor,
        minQty: Number(v.minQty),
        leadDays: Number(v.lead),
        certified: v.certified || undefined,
        note: v.note || undefined,
      });
      setNote({ ok: true, text: "Listed." });
      onDone();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    }
  };
  return (
    <form onSubmit={submit} className={`${card} grid gap-3 p-4 sm:grid-cols-3`} data-testid="input-offer-form">
      <label className="block text-sm">
        <span className="font-medium">Category</span>
        <select className={field} value={v.category} onChange={set("category")}>
          {Object.entries(CATEGORY_LABELS).map(([k, n]) => (
            <option key={k} value={k}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm">
        <span className="font-medium">Product or service</span>
        <input className={field} required maxLength={80} value={v.name} onChange={set("name")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Brand</span>
        <input className={field} maxLength={60} value={v.brand} onChange={set("brand")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Delivers in</span>
        <select className={field} required value={v.country} onChange={set("country")}>
          <option value="">Choose…</option>
          {countries.map(([c, n]) => (
            <option key={c} value={c}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm">
        <span className="font-medium">Sold per</span>
        <select className={field} value={v.unit} onChange={set("unit")}>
          {Object.entries(UNIT_LABELS).map(([k, n]) => (
            <option key={k} value={k}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm">
        <span className="font-medium">Currency</span>
        <input className={field} required maxLength={3} value={v.currency} onChange={set("currency")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Price per unit</span>
        <input className={field} required inputMode="decimal" value={v.price} onChange={set("price")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Minimum order</span>
        <input className={field} type="number" min={1} value={v.minQty} onChange={set("minQty")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Days to deliver</span>
        <input className={field} type="number" min={0} max={180} value={v.lead} onChange={set("lead")} />
      </label>
      <label className="block text-sm sm:col-span-3">
        <span className="font-medium">Certification (seed lot, registration number)</span>
        <input className={field} maxLength={120} value={v.certified} onChange={set("certified")} />
      </label>
      <div className="sm:col-span-3">
        <button type="submit" className={btn}>
          List the input
        </button>
        <Note note={note} />
      </div>
    </form>
  );
}

function VoucherForm({ session, onDone }: { session: Session; onDone: () => void }) {
  const [v, setV] = useState({ farmer: "", currency: "USD", amount: "", category: "", note: "" });
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setV({ ...v, [k]: e.target.value });
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const currency = v.currency.trim().toUpperCase();
    const amountMinor = parseMoney(v.amount, currency);
    if (!amountMinor) return setNote({ ok: false, text: "Write the amount as a number." });
    try {
      await giveVoucher(session.token, { farmer: v.farmer.trim(), currency, amountMinor, categories: v.category ? [v.category] : undefined, note: v.note || undefined });
      setNote({ ok: true, text: `Voucher given to ${v.farmer.trim()}. They can use it on any matching input order.` });
      onDone();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    }
  };
  return (
    <form onSubmit={submit} className="grid gap-3 sm:grid-cols-3" data-testid="voucher-form">
      <label className="block text-sm">
        <span className="font-medium">Farmer&apos;s FarmExc account</span>
        <input className={field} required value={v.farmer} onChange={set("farmer")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Currency</span>
        <input className={field} required maxLength={3} value={v.currency} onChange={set("currency")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Amount</span>
        <input className={field} required inputMode="decimal" value={v.amount} onChange={set("amount")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Only for</span>
        <select className={field} value={v.category} onChange={set("category")}>
          <option value="">Any input</option>
          {Object.entries(CATEGORY_LABELS).map(([k, n]) => (
            <option key={k} value={k}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm sm:col-span-2">
        <span className="font-medium">Programme name</span>
        <input className={field} maxLength={120} value={v.note} onChange={set("note")} placeholder="Drought recovery seed programme" />
      </label>
      <div className="sm:col-span-3">
        <button type="submit" className={btn}>
          Give the voucher
        </button>
        <Note note={note} />
      </div>
    </form>
  );
}

function FinanceOfferForm({ session, r, onDone }: { session: Session; r: FinanceRequest; onDone: () => void }) {
  const [rate, setRate] = useState("12");
  const [fee, setFee] = useState("");
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const bps = parsePct(rate);
  const feeMinor = fee.trim() ? parseMoney(fee, r.currency) : 0;
  const preview = bps !== null && feeMinor !== null ? previewRepay(r.amountMinor, r.tenorDays, bps, feeMinor) : null;
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (bps === null || feeMinor === null) return setNote({ ok: false, text: "Write the rate as a percentage and the fee as a number." });
    try {
      await offerFinance(session.token, r.id, { rateBpsYear: bps, feeMinor });
      setNote({ ok: true, text: "Terms sent. The farmer compares offers and accepts one." });
      onDone();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    }
  };
  return (
    <form onSubmit={submit} className="mt-3 grid gap-2 border-t border-line pt-3 sm:grid-cols-3" data-testid="finance-offer-form">
      <label className="block text-sm">
        <span className="font-medium">Interest (% a year)</span>
        <input className={field} inputMode="decimal" value={rate} onChange={(e) => setRate(e.target.value)} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Fee ({r.currency})</span>
        <input className={field} inputMode="decimal" value={fee} onChange={(e) => setFee(e.target.value)} />
      </label>
      <div className="flex items-end">
        <button type="submit" className={btn}>
          Offer terms
        </button>
      </div>
      {preview && (
        <p className="text-sm sm:col-span-3" data-testid="finance-preview">
          The farmer would repay {formatMoney(preview.repay, r.currency)} after {r.tenorDays} days ({formatMoney(preview.interest, r.currency)} interest).
        </p>
      )}
      <div className="sm:col-span-3">
        <Note note={note} />
      </div>
    </form>
  );
}

function FinanceRequestForm({ session, sales, countries, onDone }: { session: Session; sales: Listing[]; countries: Countries; onDone: () => void }) {
  const [v, setV] = useState({ currency: "USD", amount: "", purpose: "", tenor: "180", country: "", sale: "" });
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => {
    const next = { ...v, [k]: e.target.value };
    const l = sales.find((s) => s.id === next.sale);
    if (k === "sale" && l) Object.assign(next, { currency: l.currency, country: l.country });
    setV(next);
  };
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const currency = v.currency.trim().toUpperCase();
    const amountMinor = parseMoney(v.amount, currency);
    if (!amountMinor) return setNote({ ok: false, text: "Write the amount as a number." });
    try {
      await requestFinance(session.token, { currency, amountMinor, purpose: v.purpose, tenorDays: Number(v.tenor), country: v.country, saleListing: v.sale || undefined });
      setNote({ ok: true, text: "Posted. Funders answer with their terms; you choose." });
      onDone();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    }
  };
  return (
    <form onSubmit={submit} className="grid gap-3 sm:grid-cols-3" data-testid="finance-request-form">
      <label className="block text-sm sm:col-span-3">
        <span className="font-medium">Repaid from your forward sale (optional, funders prefer it)</span>
        <select className={field} value={v.sale} onChange={set("sale")}>
          <option value="">No forward sale</option>
          {sales.map((l) => (
            <option key={l.id} value={l.id}>
              {l.product} · {(l.leftKg / 1000).toLocaleString("en")} t · harvest {l.harvestDate}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm">
        <span className="font-medium">Currency</span>
        <input className={field} required maxLength={3} value={v.currency} onChange={set("currency")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Amount</span>
        <input className={field} required inputMode="decimal" value={v.amount} onChange={set("amount")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Repay after (days)</span>
        <input className={field} type="number" min={30} max={540} value={v.tenor} onChange={set("tenor")} />
      </label>
      <label className="block text-sm">
        <span className="font-medium">Country</span>
        <select className={field} required value={v.country} onChange={set("country")}>
          <option value="">Choose…</option>
          {countries.map(([c, n]) => (
            <option key={c} value={c}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label className="block text-sm sm:col-span-2">
        <span className="font-medium">What it pays for</span>
        <input className={field} required maxLength={500} value={v.purpose} onChange={set("purpose")} placeholder="Seed and fertiliser for 8 ha of maize" />
      </label>
      <div className="sm:col-span-3">
        <p className="text-xs text-muted">With a forward sale, the request may be up to {MAX_ADVANCE_PCT}% of its value; the rest protects the funder against a smaller harvest or lower price.</p>
        <button type="submit" className={`${btn} mt-2`}>
          Ask for input credit
        </button>
        <Note note={note} />
      </div>
    </form>
  );
}

function OrderRow({ o, session, asSupplier, onChange }: { o: InputOrder; session: Session; asSupplier: boolean; onChange: () => void }) {
  const act = (a: "confirm" | "received" | "cancel") => orderAction(session.token, o.id, a).then(onChange, onChange);
  return (
    <li className="rounded-lg border border-line p-3 text-sm" data-testid={asSupplier ? "order-incoming" : "order-mine"}>
      <p>{orderLine(o)}</p>
      <p className="text-xs text-muted">
        {asSupplier ? `for ${o.farmer}` : `from ${o.supplier}`} · {o.place}, {countryName(o.country)} · {o.status}
        {o.deliverBy ? ` · deliver by ${o.deliverBy}` : ""}
        {(o.voucherMinor ?? 0) > 0 ? ` · voucher pays ${formatMoney(o.voucherMinor!, o.currency)}, due ${formatMoney(o.dueMinor, o.currency)}` : ""}
      </p>
      <div className="mt-2 flex gap-2">
        {asSupplier && o.status === "requested" && (
          <button type="button" className={btn2} onClick={() => act("confirm")}>
            Confirm
          </button>
        )}
        {!asSupplier && o.status === "confirmed" && (
          <button type="button" className={btn2} onClick={() => act("received")}>
            I received it
          </button>
        )}
        {(o.status === "requested" || o.status === "confirmed") && (
          <button type="button" className={btn2} onClick={() => act("cancel")}>
            Cancel
          </button>
        )}
      </div>
    </li>
  );
}

export function InputsDesk({ countries }: { countries: Countries }) {
  const [session, setSession] = useState<Session | null>(null);
  const [category, setCategory] = useState("");
  const [country, setCountry] = useState("");
  const [offers, setOffers] = useState<InputOffer[] | null>(null);
  const [requests, setRequests] = useState<FinanceRequest[] | null>(null);
  const [desk, setDesk] = useState<Desk | null>(null);
  const [fin, setFin] = useState<FinanceDesk | null>(null);
  const [sales, setSales] = useState<Listing[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [panel, setPanel] = useState<"" | "sell" | "voucher" | "credit">("");
  const [offerOpen, setOfferOpen] = useState<string | null>(null);

  useEffect(() => setSession(loadSession()), []);
  const reload = useCallback(() => {
    listInputOffers({ category, country }, session?.token)
      .then((o) => {
        setOffers(o);
        setError(null);
      })
      .catch((e) => setError(explain(e)));
    listFinance(session?.token).then(setRequests, () => setRequests([]));
    if (session) {
      getInputsDesk(session.token).then(setDesk, () => setDesk(null));
      getFinanceDesk(session.token).then(setFin, () => setFin(null));
      getBoardMine(session.token).then(
        (m) => setSales(m.listings.filter((l) => l.side === "sell" && l.forward && l.status === "open" && l.priceType === "fixed")),
        () => setSales([]),
      );
    }
  }, [category, country, session]);
  useEffect(reload, [reload]);

  const myVouchers = desk?.vouchers ?? [];
  const toggle = (p: typeof panel) => setPanel((cur) => (cur === p ? "" : p));

  return (
    <div className="space-y-8">
      <section className="space-y-4" aria-labelledby="inputs-h">
        <h2 id="inputs-h" className="text-2xl font-semibold">
          Seed, fertiliser and services
        </h2>
        <div className={`${card} grid gap-3 p-4 sm:grid-cols-2`}>
          <label className="block text-sm">
            <span className="font-medium">Category</span>
            <select className={field} value={category} onChange={(e) => setCategory(e.target.value)}>
              <option value="">Every input</option>
              {Object.entries(CATEGORY_LABELS).map(([k, n]) => (
                <option key={k} value={k}>
                  {n}
                </option>
              ))}
            </select>
          </label>
          <label className="block text-sm">
            <span className="font-medium">Delivered in</span>
            <select className={field} value={country} onChange={(e) => setCountry(e.target.value)}>
              <option value="">Every country</option>
              {countries.map(([c, n]) => (
                <option key={c} value={c}>
                  {n}
                </option>
              ))}
            </select>
          </label>
        </div>
        {session ? (
          <div className="flex flex-wrap gap-2">
            <button type="button" className={btn2} aria-expanded={panel === "sell"} onClick={() => toggle("sell")}>
              Sell inputs
            </button>
            <button type="button" className={btn2} aria-expanded={panel === "voucher"} onClick={() => toggle("voucher")}>
              Give a farmer an input voucher
            </button>
            <button type="button" className={btn2} aria-expanded={panel === "credit"} onClick={() => toggle("credit")}>
              Ask for input credit
            </button>
          </div>
        ) : (
          <p className="text-sm">
            <Link href="/start/" className="font-semibold underline">
              Open a free account
            </Link>{" "}
            to order inputs, sell them, sponsor vouchers or offer input credit.
          </p>
        )}
        {session && panel === "sell" && <NewOffer session={session} countries={countries} onDone={reload} />}
        {session && panel === "voucher" && (
          <div className={`${card} p-4`}>
            <p className="mb-3 text-sm text-muted">
              Impact investors, NGOs and governments pay for a farmer&apos;s seed or fertiliser with a voucher. It pays only for inputs, from suppliers on
              FarmExc, so the money goes where it was meant to. Simulated: no money moves.
            </p>
            <VoucherForm session={session} onDone={reload} />
          </div>
        )}
        {session && panel === "credit" && (
          <div className={`${card} p-4`}>
            <FinanceRequestForm session={session} sales={sales} countries={countries} onDone={reload} />
          </div>
        )}
        {error && (
          <p role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
        {offers === null && !error && <p className="text-sm text-muted">Loading inputs…</p>}
        {offers && offers.length === 0 && <p className="text-sm text-muted">No inputs listed for this choice yet.</p>}
        {offers && offers.length > 0 && (
          <ul className="grid gap-4 lg:grid-cols-2">
            {offers.map((o) => (
              <OfferCard key={o.id} o={o} session={session} vouchers={usableVouchers(myVouchers, o)} onChange={reload} />
            ))}
          </ul>
        )}
      </section>

      <section className="space-y-4" aria-labelledby="credit-h">
        <h2 id="credit-h" className="text-2xl font-semibold">
          Input credit requests
        </h2>
        <p className="max-w-3xl text-sm text-muted">
          Farmers ask for money for inputs, often repaid from a forward sale already listed on the offer board. Banks, input suppliers and investors answer
          with their terms; the farmer sees the full repayment and the all-in yearly cost of each offer side by side. Simulated: FarmExc does not lend, and a
          real loan needs a licensed lender.
        </p>
        {requests && requests.length === 0 && <p className="text-sm text-muted">No open requests.</p>}
        {requests && requests.length > 0 && (
          <ul className="grid gap-4 lg:grid-cols-2">
            {requests.map((r) => (
              <li key={r.id} className={`${card} p-4`} data-testid="finance-request">
                <p className="font-mono text-base font-semibold">
                  {formatMoney(r.amountMinor, r.currency)} for {r.tenorDays} days
                </p>
                <p className="text-sm">{r.purpose}</p>
                <p className="mt-1 text-xs text-muted">
                  {countryName(r.country)}
                  {r.collateral
                    ? ` · repaid from a forward sale of ${(r.collateral.qtyKg / 1000).toLocaleString("en")} t ${r.collateral.product} worth ${formatMoney(r.collateral.valueMinor, r.currency)} (${r.collateral.advancePct}%)`
                    : " · no forward sale named"}
                  {r.offers > 0 ? ` · ${r.offers} ${r.offers === 1 ? "offer" : "offers"} so far` : ""}
                </p>
                {session && !r.mine && (
                  <>
                    <button type="button" className={`${btn2} mt-3`} aria-expanded={offerOpen === r.id} onClick={() => setOfferOpen((c) => (c === r.id ? null : r.id))}>
                      {offerOpen === r.id ? "Close" : "Offer terms"}
                    </button>
                    {offerOpen === r.id && <FinanceOfferForm session={session} r={r} onDone={reload} />}
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      {session && (desk || fin) && (
        <section className={`${card} space-y-4 p-4`} data-testid="inputs-mine">
          <h2 className="text-xl font-semibold">Your inputs desk</h2>
          {myVouchers.length > 0 && (
            <div>
              <h3 className="font-semibold">Your vouchers</h3>
              <ul className="mt-2 space-y-1 text-sm">
                {myVouchers.map((v) => (
                  <li key={v.id}>
                    {formatMoney(v.remainingMinor, v.currency)} of {formatMoney(v.amountMinor, v.currency)} left from {v.sponsor}
                    {v.categories?.length ? ` for ${v.categories.map((c) => CATEGORY_LABELS[c] ?? c).join(", ")}` : ""}
                    {v.expired ? " (expired)" : ` until ${v.expiresAt.slice(0, 10)}`}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {(desk?.vouchersGiven?.length ?? 0) > 0 && (
            <p className="text-sm">
              Vouchers you gave:{" "}
              {desk!.vouchersGiven!.map((v) => `${v.farmer} ${formatMoney(v.remainingMinor, v.currency)} of ${formatMoney(v.amountMinor, v.currency)} left`).join(" · ")}
            </p>
          )}
          {(desk?.orders?.length ?? 0) > 0 && (
            <div>
              <h3 className="font-semibold">Your orders</h3>
              <ul className="mt-2 space-y-2">
                {desk!.orders!.map((o) => (
                  <OrderRow key={o.id} o={o} session={session} asSupplier={false} onChange={reload} />
                ))}
              </ul>
            </div>
          )}
          {(desk?.incoming?.length ?? 0) > 0 && (
            <div>
              <h3 className="font-semibold">Orders for your inputs</h3>
              <ul className="mt-2 space-y-2">
                {desk!.incoming!.map((o) => (
                  <OrderRow key={o.id} o={o} session={session} asSupplier onChange={reload} />
                ))}
              </ul>
            </div>
          )}
          {(fin?.requests.length ?? 0) > 0 && (
            <div>
              <h3 className="font-semibold">Your input credit requests</h3>
              <ul className="mt-2 space-y-3">
                {fin!.requests.map((r) => {
                  const offersFor = (fin!.received ?? []).filter((o) => o.requestId === r.id).sort((a, b) => a.costBpsYear - b.costBpsYear);
                  return (
                    <li key={r.id} className="rounded-lg border border-line p-3 text-sm" data-testid="finance-mine">
                      <p>
                        {formatMoney(r.amountMinor, r.currency)} for {r.tenorDays} days · {r.purpose} · {r.status}
                      </p>
                      {offersFor.length > 0 && (
                        <table className="mt-2 w-full text-left text-xs">
                          <thead>
                            <tr className="text-muted">
                              <th className="py-1 font-medium">Funder</th>
                              <th className="py-1 font-medium">Interest</th>
                              <th className="py-1 font-medium">You repay</th>
                              <th className="py-1 font-medium">All-in cost a year</th>
                              <th className="py-1 font-medium">
                                <span className="sr-only">Action</span>
                              </th>
                            </tr>
                          </thead>
                          <tbody>
                            {offersFor.map((o) => (
                              <tr key={o.id} className="border-t border-line">
                                <td className="py-1">{o.funder}</td>
                                <td className="py-1 font-mono">{pct(o.rateBpsYear)}</td>
                                <td className="py-1 font-mono">{formatMoney(o.repayMinor, o.currency)}</td>
                                <td className="py-1 font-mono">{pct(o.costBpsYear)}</td>
                                <td className="py-1">
                                  {o.status === "open" && r.status === "open" ? (
                                    <span className="flex gap-1">
                                      <button type="button" className={btn2} onClick={() => answerFinance(session.token, o.id, "accept").then(reload, reload)}>
                                        Accept
                                      </button>
                                      <button type="button" className={btn2} onClick={() => answerFinance(session.token, o.id, "decline").then(reload, reload)}>
                                        Decline
                                      </button>
                                    </span>
                                  ) : (
                                    o.status
                                  )}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      )}
                      {r.status === "open" && (
                        <button type="button" className={`${btn2} mt-2`} onClick={() => withdrawFinance(session.token, r.id).then(reload, reload)}>
                          Withdraw the request
                        </button>
                      )}
                    </li>
                  );
                })}
              </ul>
            </div>
          )}
          {(fin?.made?.length ?? 0) > 0 && (
            <p className="text-sm">
              Terms you offered: {fin!.made!.map((o) => `${pct(o.rateBpsYear)} → ${formatMoney(o.repayMinor, o.currency)} (${o.status})`).join(" · ")}
            </p>
          )}
        </section>
      )}
    </div>
  );
}

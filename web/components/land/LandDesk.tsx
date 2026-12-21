"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { parseMoney, formatMoney } from "@/lib/fx";
import {
  answerInquiry,
  areaText,
  closeLand,
  createLand,
  getLandMine,
  KIND_LABELS,
  listLand,
  parseHa,
  priceText,
  sendInquiry,
  STRUCTURE_LABELS,
  TITLE_LABELS,
  totalText,
  WATER_LABELS,
  type Inquiry,
  type LandKind,
  type LandListing,
  type LandMine,
} from "@/lib/land";
import { loadSession } from "@/lib/session";
import { explain } from "@/components/farmer/FarmerJoin";

export interface CropRef {
  code: number;
  name: string;
}

const card = "rounded-xl border border-line bg-surface";
const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";
const btn = "rounded-md bg-brand px-3 py-2 text-sm font-semibold text-white disabled:opacity-50";
const btn2 = "rounded-md border border-line px-3 py-2 text-sm font-semibold disabled:opacity-50";

const PARTY: Record<string, string> = {
  investor: "Investor",
  landowner: "Landowner",
  farmer: "Farmer",
  cooperative: "Cooperative",
  trader: "Trader",
  institution: "Institution",
  broker: "Broker",
  input_supplier: "Input supplier",
};

function InquiryForm({ session, listing, onSent }: { session: Session; listing: LandListing; onSent: () => void }) {
  const [message, setMessage] = useState("");
  const [offer, setOffer] = useState("");
  const [visit, setVisit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null);
  const offerLabel = listing.kind === "partnership" ? `Capital you could put in (${listing.currency}, optional)` : `Your indicative price (${listing.currency}, optional)`;
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    let offerMinor: number | undefined;
    if (offer.trim()) {
      const v = parseMoney(offer, listing.currency);
      if (v === null) return setNote({ ok: false, text: "Write the amount as a number, like 250000." });
      offerMinor = v;
    }
    setBusy(true);
    setNote(null);
    try {
      await sendInquiry(session.token, listing.id, { message, offerMinor, visit });
      setNote({ ok: true, text: "Sent. The owner answers here on FarmExc; your contact details are not shared." });
      setMessage("");
      setOffer("");
      onSent();
    } catch (err) {
      setNote({ ok: false, text: explain(err) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="mt-3 space-y-2 border-t border-line pt-3" data-testid="inquiry-form">
      <label className="block text-sm">
        <span className="font-medium">Message to the owner</span>
        <textarea className={field} rows={2} required maxLength={1000} value={message} onChange={(e) => setMessage(e.target.value)} />
      </label>
      <div className="grid gap-2 sm:grid-cols-2">
        <label className="block text-sm">
          <span className="font-medium">{offerLabel}</span>
          <input className={field} inputMode="decimal" value={offer} onChange={(e) => setOffer(e.target.value)} />
        </label>
        <label className="flex items-end gap-2 pb-2 text-sm">
          <input type="checkbox" checked={visit} onChange={(e) => setVisit(e.target.checked)} />
          <span>I would like to visit the land</span>
        </label>
      </div>
      <button type="submit" className={btn} disabled={busy}>
        {listing.kind === "partnership" ? "Send to the farm" : "Send inquiry"}
      </button>
      {note && (
        <p role={note.ok ? "status" : "alert"} className={`text-sm ${note.ok ? "text-up" : "text-down"}`}>
          {note.text}
        </p>
      )}
    </form>
  );
}

function ListingCard({ l, session, onChange }: { l: LandListing; session: Session | null; onChange: () => void }) {
  const [open, setOpen] = useState(false);
  const total = totalText(l);
  return (
    <li className={`${card} p-4`} data-testid="land-listing">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="text-xs font-semibold uppercase tracking-wide text-brand">{KIND_LABELS[l.kind]}</p>
          <h3 className="text-lg font-semibold">{l.title}</h3>
          <p className="text-sm text-muted">
            {areaText(l.areaHaE1)} · {l.region ? `${l.region}, ` : ""}
            {countryName(l.country)}
          </p>
        </div>
        <div className="text-right">
          <p className="font-mono text-base font-semibold">{priceText(l)}</p>
          {total && <p className="text-xs text-muted">{total}</p>}
        </div>
      </div>
      <ul className="mt-3 flex flex-wrap gap-2 text-xs">
        <li className="rounded-full border border-line px-2.5 py-1">{WATER_LABELS[l.water] ?? l.water}</li>
        <li className="rounded-full border border-line px-2.5 py-1">{TITLE_LABELS[l.titleStatus] ?? l.titleStatus} (as stated by the owner)</li>
        {l.soil && <li className="rounded-full border border-line px-2.5 py-1">Soil: {l.soil}</li>}
        {l.currentUse && <li className="rounded-full border border-line px-2.5 py-1">Now: {l.currentUse}</li>}
        {l.latE1 !== undefined && l.lonE1 !== undefined && (
          <li className="rounded-full border border-line px-2.5 py-1">
            Near {(l.latE1 / 10).toFixed(1)}°, {(l.lonE1 / 10).toFixed(1)}° (rounded)
          </li>
        )}
      </ul>
      {l.suitable && l.suitable.length > 0 && <p className="mt-2 text-sm">Suits: {l.suitable.map((c) => c.name).join(", ")}</p>}
      {l.partnership && (
        <div className="mt-2 rounded-lg border border-line p-3 text-sm">
          <p>
            <span className="font-medium">{STRUCTURE_LABELS[l.partnership.structure] ?? l.partnership.structure}.</span> {l.partnership.plan}
          </p>
        </div>
      )}
      {l.note && <p className="mt-2 text-sm text-muted">{l.note}</p>}
      <p className="mt-2 text-xs text-muted">
        {l.inquiries > 0 ? `${l.inquiries} open ${l.inquiries === 1 ? "inquiry" : "inquiries"} · ` : ""}
        {l.disclaimer}
      </p>
      {l.mine ? (
        <div className="mt-3 flex gap-2">
          <span className="text-sm font-medium text-brand">Your listing</span>
          <button type="button" className={btn2} onClick={() => session && closeLand(session.token, l.id, "close").then(onChange, onChange)}>
            Found a buyer or partner
          </button>
          <button type="button" className={btn2} onClick={() => session && closeLand(session.token, l.id, "withdraw").then(onChange, onChange)}>
            Withdraw
          </button>
        </div>
      ) : session ? (
        <>
          <button type="button" className={`${btn2} mt-3`} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
            {open ? "Close" : l.kind === "partnership" ? "I'm interested in investing" : "Ask the owner"}
          </button>
          {open && <InquiryForm session={session} listing={l} onSent={onChange} />}
        </>
      ) : null}
    </li>
  );
}

function NewListing({ session, crops, countries, onCreated }: { session: Session; crops: CropRef[]; countries: readonly (readonly [string, string])[]; onCreated: () => void }) {
  const [kind, setKind] = useState<LandKind>("lease");
  const [v, setV] = useState({ title: "", country: "", region: "", area: "", currency: "USD", price: "", basis: "per_ha", years: "5", water: "rainfed", title2: "registered_freehold", soil: "", use: "", note: "", seeking: "", structure: "crop_share", share: "30", pyears: "5", plan: "" });
  const [suitable, setSuitable] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setV({ ...v, [k]: e.target.value });
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    const areaHaE1 = parseHa(v.area);
    if (areaHaE1 === null) return setError("Write the area in hectares, like 12 or 12.5.");
    const currency = v.currency.trim().toUpperCase();
    let priceMinor: number | undefined;
    if (kind !== "partnership" && v.price.trim()) {
      const p = parseMoney(v.price, currency);
      if (p === null) return setError("Write the price as a number, like 2500.");
      priceMinor = p;
    }
    let partnership;
    if (kind === "partnership") {
      const seekingMinor = parseMoney(v.seeking, currency);
      if (!seekingMinor) return setError("Write the capital you are looking for as a number.");
      partnership = {
        seekingMinor,
        structure: v.structure,
        sharePct: v.structure === "lease_back" ? undefined : Number(v.share),
        years: Number(v.pyears),
        plan: v.plan,
        crops: suitable,
      };
    }
    setBusy(true);
    try {
      await createLand(session.token, {
        kind,
        title: v.title,
        country: v.country,
        region: v.region || undefined,
        areaHaE1,
        currency,
        priceMinor,
        priceBasis: kind === "sale" ? v.basis : kind === "lease" ? "per_ha_year" : undefined,
        leaseYears: kind === "lease" ? Number(v.years) : undefined,
        water: v.water,
        soil: v.soil || undefined,
        currentUse: v.use || undefined,
        suitable: kind === "partnership" ? undefined : suitable,
        titleStatus: v.title2,
        partnership,
        note: v.note || undefined,
      });
      onCreated();
    } catch (err) {
      setError(explain(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className={`${card} space-y-3 p-4`} data-testid="land-form">
      <fieldset className="flex flex-wrap gap-3 text-sm">
        <legend className="mb-1 font-medium">What are you listing?</legend>
        {(Object.keys(KIND_LABELS) as LandKind[]).map((k) => (
          <label key={k} className="flex items-center gap-1.5">
            <input type="radio" name="kind" value={k} checked={kind === k} onChange={() => setKind(k)} />
            {k === "sale" ? "Land for sale" : k === "lease" ? "Land for lease" : "Farm looking for an investor"}
          </label>
        ))}
      </fieldset>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-sm">
          <span className="font-medium">Headline</span>
          <input className={field} required maxLength={80} value={v.title} onChange={set("title")} placeholder="40 ha irrigated maize land near Nakuru" />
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
        <label className="block text-sm">
          <span className="font-medium">Region or district</span>
          <input className={field} maxLength={60} value={v.region} onChange={set("region")} />
        </label>
        <label className="block text-sm">
          <span className="font-medium">Area (hectares)</span>
          <input className={field} required inputMode="decimal" value={v.area} onChange={set("area")} />
        </label>
        <label className="block text-sm">
          <span className="font-medium">Currency</span>
          <input className={field} required maxLength={3} value={v.currency} onChange={set("currency")} />
        </label>
        {kind === "sale" && (
          <>
            <label className="block text-sm">
              <span className="font-medium">Asking price (empty = on request)</span>
              <input className={field} inputMode="decimal" value={v.price} onChange={set("price")} />
            </label>
            <label className="block text-sm">
              <span className="font-medium">Price is</span>
              <select className={field} value={v.basis} onChange={set("basis")}>
                <option value="per_ha">per hectare</option>
                <option value="total">for the whole plot</option>
              </select>
            </label>
          </>
        )}
        {kind === "lease" && (
          <>
            <label className="block text-sm">
              <span className="font-medium">Rent per hectare a year (empty = on request)</span>
              <input className={field} inputMode="decimal" value={v.price} onChange={set("price")} />
            </label>
            <label className="block text-sm">
              <span className="font-medium">Lease length (years)</span>
              <input className={field} type="number" min={1} max={99} value={v.years} onChange={set("years")} />
            </label>
          </>
        )}
        {kind === "partnership" && (
          <>
            <label className="block text-sm">
              <span className="font-medium">Capital wanted</span>
              <input className={field} required inputMode="decimal" value={v.seeking} onChange={set("seeking")} />
            </label>
            <label className="block text-sm">
              <span className="font-medium">What the investor gets</span>
              <select className={field} value={v.structure} onChange={set("structure")}>
                {Object.entries(STRUCTURE_LABELS).map(([k, n]) => (
                  <option key={k} value={k}>
                    {n}
                  </option>
                ))}
              </select>
            </label>
            {v.structure !== "lease_back" && (
              <label className="block text-sm">
                <span className="font-medium">Share offered (%)</span>
                <input className={field} type="number" min={1} max={100} value={v.share} onChange={set("share")} />
              </label>
            )}
            <label className="block text-sm">
              <span className="font-medium">For how many years</span>
              <input className={field} type="number" min={1} max={30} value={v.pyears} onChange={set("pyears")} />
            </label>
            <label className="block text-sm sm:col-span-2">
              <span className="font-medium">What the money is for</span>
              <textarea className={field} required rows={2} maxLength={1000} value={v.plan} onChange={set("plan")} />
            </label>
          </>
        )}
        <label className="block text-sm">
          <span className="font-medium">Water</span>
          <select className={field} value={v.water} onChange={set("water")}>
            {Object.entries(WATER_LABELS).map(([k, n]) => (
              <option key={k} value={k}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium">Title</span>
          <select className={field} value={v.title2} onChange={set("title2")}>
            {Object.entries(TITLE_LABELS).map(([k, n]) => (
              <option key={k} value={k}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium">Soil</span>
          <input className={field} maxLength={80} value={v.soil} onChange={set("soil")} placeholder="Deep red loam" />
        </label>
        <label className="block text-sm">
          <span className="font-medium">Used now for</span>
          <input className={field} maxLength={80} value={v.use} onChange={set("use")} placeholder="Maize, fallow, grazing" />
        </label>
        <label className="block text-sm sm:col-span-2">
          <span className="font-medium">{kind === "partnership" ? "Crops the partnership will grow" : "Crops the land suits"} (hold Ctrl or ⌘ to pick several)</span>
          <select
            className={field}
            multiple
            size={4}
            value={suitable.map(String)}
            onChange={(e) => setSuitable(Array.from(e.target.selectedOptions, (o) => Number(o.value)).slice(0, 20))}
          >
            {crops.map((c) => (
              <option key={c.code} value={c.code}>
                {c.name}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm sm:col-span-2">
          <span className="font-medium">Anything else</span>
          <textarea className={field} rows={2} maxLength={1000} value={v.note} onChange={set("note")} />
        </label>
      </div>
      <p className="text-xs text-muted">
        Don&apos;t put a phone number or the exact plot location here: buyers, tenants and investors reach you through FarmExc. FarmExc does not check
        title; the other side will ask for your title documents before any payment.
      </p>
      <button type="submit" className={btn} disabled={busy}>
        Publish the listing
      </button>
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
    </form>
  );
}

function InquiryRow({ q, session, received, onChange }: { q: Inquiry; session: Session; received: boolean; onChange: () => void }) {
  const [reply, setReply] = useState("");
  const [error, setError] = useState<string | null>(null);
  const act = (action: "reply" | "decline" | "withdraw") =>
    answerInquiry(session.token, q.id, action, reply).then(onChange, (e) => setError(explain(e)));
  return (
    <li className="rounded-lg border border-line p-3 text-sm" data-testid={received ? "inquiry-received" : "inquiry-sent"}>
      <p className="text-xs text-muted">
        {q.listing} · {received ? `${PARTY[q.partyType ?? ""] ?? "Member"} ${q.party}` : "you"} · {q.status}
      </p>
      <p className="mt-1">{q.message}</p>
      {(q.offerMinor ?? 0) > 0 && <p className="mt-1 font-mono">Indicative: {formatMoney(q.offerMinor!, q.currency)}</p>}
      {q.visit && <p className="mt-1">Asks for a site visit.</p>}
      {q.reply && <p className="mt-1 border-l-2 border-brand pl-2">Owner: {q.reply}</p>}
      {q.status === "open" && received && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <label className="block flex-1 text-sm">
            <span className="sr-only">Reply</span>
            <input className={field} value={reply} maxLength={1000} onChange={(e) => setReply(e.target.value)} placeholder="Your reply" />
          </label>
          <button type="button" className={btn} disabled={!reply.trim()} onClick={() => act("reply")}>
            Reply
          </button>
          <button type="button" className={btn2} onClick={() => act("decline")}>
            Decline
          </button>
        </div>
      )}
      {q.status === "open" && !received && (
        <button type="button" className={`${btn2} mt-2`} onClick={() => act("withdraw")}>
          Withdraw
        </button>
      )}
      {error && (
        <p role="alert" className="mt-1 text-down">
          {error}
        </p>
      )}
    </li>
  );
}

export function LandDesk({ crops, countries }: { crops: CropRef[]; countries: readonly (readonly [string, string])[] }) {
  const [session, setSession] = useState<Session | null>(null);
  const [kind, setKind] = useState<LandKind | "">("");
  const [country, setCountry] = useState("");
  const [fao, setFao] = useState(0);
  const [listings, setListings] = useState<LandListing[] | null>(null);
  const [mine, setMine] = useState<LandMine | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);

  useEffect(() => {
    setSession(loadSession());
    const k = new URLSearchParams(window.location.search).get("kind");
    if (k === "sale" || k === "lease" || k === "partnership") setKind(k);
  }, []);
  const reload = useCallback(() => {
    listLand({ kind, country, fao }, session?.token)
      .then((ls) => {
        setListings(ls);
        setError(null);
      })
      .catch((e) => setError(explain(e)));
    if (session) getLandMine(session.token).then(setMine, () => setMine(null));
  }, [kind, country, fao, session]);
  useEffect(reload, [reload]);

  return (
    <div className="space-y-6">
      <div className={`${card} grid gap-3 p-4 sm:grid-cols-3`}>
        <label className="block text-sm">
          <span className="font-medium">Show</span>
          <select className={field} value={kind} onChange={(e) => setKind(e.target.value as LandKind | "")}>
            <option value="">All land</option>
            <option value="sale">For sale</option>
            <option value="lease">For lease</option>
            <option value="partnership">Farms looking for investors</option>
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium">Country</span>
          <select className={field} value={country} onChange={(e) => setCountry(e.target.value)}>
            <option value="">Every country</option>
            {countries.map(([c, n]) => (
              <option key={c} value={c}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium">Suits the crop</span>
          <select className={field} value={fao} onChange={(e) => setFao(Number(e.target.value))}>
            <option value={0}>Any crop</option>
            {crops.map((c) => (
              <option key={c.code} value={c.code}>
                {c.name}
              </option>
            ))}
          </select>
        </label>
      </div>

      {session ? (
        <button type="button" className={btn} aria-expanded={showForm} onClick={() => setShowForm((v) => !v)}>
          {showForm ? "Close the form" : "List land or a partnership"}
        </button>
      ) : (
        <p className="text-sm">
          <Link href="/start/" className="font-semibold underline">
            Open a free account
          </Link>{" "}
          as a landowner, farmer or investor to list land and contact owners.
        </p>
      )}
      {session && showForm && (
        <NewListing
          session={session}
          crops={crops}
          countries={countries}
          onCreated={() => {
            setShowForm(false);
            reload();
          }}
        />
      )}

      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
      {listings === null && !error && <p className="text-sm text-muted">Loading land listings…</p>}
      {listings && listings.length === 0 && <p className="text-sm text-muted">No open listings match. Try another country or crop.</p>}
      {listings && listings.length > 0 && (
        <ul className="grid gap-4 lg:grid-cols-2">
          {listings.map((l) => (
            <ListingCard key={l.id} l={l} session={session} onChange={reload} />
          ))}
        </ul>
      )}

      {session && mine && (mine.listings.length > 0 || mine.received.length > 0 || mine.sent.length > 0) && (
        <section className={`${card} space-y-4 p-4`} data-testid="land-mine">
          <h2 className="text-xl font-semibold">Your land desk</h2>
          {mine.listings.length > 0 && (
            <p className="text-sm">
              Your listings: {mine.listings.map((l) => `${l.title} (${l.status})`).join(" · ")}
            </p>
          )}
          {mine.received.length > 0 && (
            <div>
              <h3 className="font-semibold">Inquiries you received</h3>
              <ul className="mt-2 space-y-2">
                {mine.received.map((q) => (
                  <InquiryRow key={q.id} q={q} session={session} received onChange={reload} />
                ))}
              </ul>
            </div>
          )}
          {mine.sent.length > 0 && (
            <div>
              <h3 className="font-semibold">Inquiries you sent</h3>
              <ul className="mt-2 space-y-2">
                {mine.sent.map((q) => (
                  <InquiryRow key={q.id} q={q} session={session} received={false} onChange={reload} />
                ))}
              </ul>
            </div>
          )}
        </section>
      )}
    </div>
  );
}

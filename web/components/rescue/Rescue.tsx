"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { getFeed, getImpact, getMyLots, type FeedItem, type Lot, type PublicImpact } from "@/lib/rescue";
import { formatDollars, formatKg } from "@/lib/rescue";
import { loadSession } from "@/lib/session";
import { ApiError } from "@/lib/api";
import { getMembers, type Member } from "@/lib/rescue-market";
import { BuyerDesk, Shipments } from "./BuyerDesk";
import { Alerts } from "./Alerts";
import { CoopMembers } from "./CoopMembers";
import { OpenTenders } from "./Tenders";
import { LotCard } from "./LotCard";
import { SurplusForm } from "./SurplusForm";
import { FreshBadge } from "./Freshness";
import { MarketCheck } from "./MarketCheck";
import { ExchangeBoardPanel } from "./ExchangeShare";
import { RescueLang, useRescueWords } from "./lang";
import { LangPicker, useLang } from "../regions/LangPicker";
import { RESCUE_WORDS, word } from "@/lib/rescueI18n";
import { fill } from "@/lib/regionsI18n";
import { getMyListings, type Listing } from "@/lib/rescue";

const LADDER = [
  ["Commercial buyer elsewhere", "Another region or country where the product is short."],
  ["Processor", "Flakes, juice, paste, flour: whatever the lot qualifies for."],
  ["Humanitarian buyer", "WFP and donor programmes, for durable goods."],
  ["Food bank", "Fresh produce that cannot travel far."],
  ["Feed, biogas or compost", "Always available, so nothing ends in the bin."],
] as const;

function Impact() {
  const [im, setIm] = useState<PublicImpact | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ac = new AbortController();
    getImpact(ac.signal).then(setIm, (e) => !ac.signal.aborted && setError(e instanceof Error ? e.message : "Unavailable."));
    return () => ac.abort();
  }, []);
  const stats: [string, string][] = im
    ? [
        ["Rescued", formatKg(im.rescuedKg)],
        ["Back to farmers", formatDollars(im.farmerCents)],
        ["Meals", im.meals.toLocaleString("en-US")],
        ["Lots open now", im.openLots.toLocaleString("en-US")],
      ]
    : [];
  return (
    <section aria-labelledby="impact-h" className="rounded-xl border border-line bg-surface p-4" data-testid="rescue-impact">
      <h2 id="impact-h" className="text-sm font-semibold">
        Impact <span className="font-normal text-muted">(simulated, latest routing plan)</span>
      </h2>
      {error ? (
        <p className="mt-2 text-sm">The impact counter is unavailable: {error}</p>
      ) : !im ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading…
        </p>
      ) : (
        <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
          {stats.map(([k, v]) => (
            <div key={k} className="min-w-0 rounded-lg border border-line bg-bg p-3">
              <dt className="text-xs text-muted">{k}</dt>
              <dd className="mt-1 font-mono text-lg font-semibold">{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}

function FeedRow({ it }: { it: FeedItem }) {
  const { w } = useRescueWords();
  const [open, setOpen] = useState(false);
  const facts = [
    it.category && word(w, `cat_${it.category}`),
    it.chainStage && word(w, `stage_${it.chainStage}`),
    it.region,
    it.reason && word(w, `reason_${it.reason}`),
    it.recurrence === "yearly" && w.rec_yearly,
  ].filter(Boolean);
  return (
    <li className="py-2 text-sm" data-testid="feed-item">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <span className="min-w-0">
          <span className="font-medium capitalize">{it.product}</span>
          {it.variety && <span className="text-muted"> · {it.variety}</span>}
          <span className="text-muted"> · {fill(w.gradeOf, { g: it.grade })}</span>
          <span className="block text-xs text-muted">
            {countryName(it.country)} · {it.storage === "cold" ? w.coldStore : w.ambient}
            {it.traceable ? ` · ${w.traceable}` : ""}
          </span>
          {facts.length > 0 && (
            <span className="block text-xs text-muted" data-testid="feed-facts">
              {facts.join(" · ")}
            </span>
          )}
        </span>
        <span className="flex gap-4 font-mono">
          <span>{formatKg(it.kg)}</span>
          <span className={it.daysLeft <= 7 ? "font-semibold text-down" : ""}>{fill(w.daysLeft, { n: it.daysLeft })}</span>
        </span>
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
        {it.freshness && <FreshBadge f={it.freshness} />}
        <button
          type="button"
          className="text-xs font-medium underline underline-offset-2 hover:no-underline"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
        >
          {open ? w.mcClose : w.mcOpen}
        </button>
      </div>
      {open && <MarketCheck lotId={it.id} />}
    </li>
  );
}

function Feed() {
  const { w } = useRescueWords();
  const [items, setItems] = useState<FeedItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ac = new AbortController();
    getFeed(ac.signal).then(setItems, (e) => !ac.signal.aborted && setError(e instanceof Error ? e.message : "Unavailable."));
    return () => ac.abort();
  }, []);
  return (
    <section aria-labelledby="feed-h" className="rounded-xl border border-line bg-surface p-4" data-testid="rescue-feed" data-kind="live">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="feed-h" className="text-sm font-semibold">
          {w.liveTitle}
        </h2>
        <span className="rounded-full border border-up px-2 py-0.5 text-xs text-up">{w.liveBadge}</span>
      </div>
      <p className="mt-1 text-xs text-muted">
        {w.liveNote} {w.privacy}
      </p>
      {error ? (
        <p className="mt-2 text-sm">The feed is unavailable: {error}</p>
      ) : !items ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : items.length === 0 ? (
        <p className="mt-2 text-sm text-muted">{w.noLots}</p>
      ) : (
        <ul className="mt-3 divide-y divide-line">
          {items.map((it) => (
            <FeedRow key={it.id} it={it} />
          ))}
        </ul>
      )}
    </section>
  );
}

function MyLots({ session, reloadKey, onDeal }: { session: Session; reloadKey: number; onDeal: () => void }) {
  const [lots, setLots] = useState<Lot[] | null>(null);
  const [listings, setListings] = useState<Listing[]>([]);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setLots(await getMyLots(session.token));
      setListings(await getMyListings(session.token).catch(() => []));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Your lots are unavailable.");
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  return (
    <section aria-labelledby="mine-h" data-testid="my-lots">
      <h2 id="mine-h" className="text-sm font-semibold">
        Your surplus lots
      </h2>
      {error ? (
        <p className="mt-2 text-sm">{error}</p>
      ) : !lots ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          Loading your lots…
        </p>
      ) : lots.length === 0 ? (
        <p className="mt-2 text-sm text-muted">You have not reported any surplus yet.</p>
      ) : (
        <div className="mt-3 space-y-3">
          {lots.map((l) => (
            <LotCard
              key={l.id}
              session={session}
              lot={l}
              listing={listings.find((x) => x.lotId === l.id && (x.state === "listed" || x.state === "paused"))}
              onChanged={() => {
                void load();
                onDeal();
              }}
            />
          ))}
        </div>
      )}
    </section>
  );
}

/** The No Harvest Wasted sector: impact, the farmer's "I have surplus" flow and the buyers' feed. */
export function Rescue() {
  const { lang, dir, setLang } = useLang();
  const rw = RESCUE_WORDS[lang];
  const [session, setSession] = useState<Session | null | undefined>(undefined);
  const [reloadKey, setReloadKey] = useState(0);
  const [dealKey, setDealKey] = useState(0);
  const onDeal = useCallback(() => setDealKey((k) => k + 1), []);
  // Cooperatives keep a member list; for any other account the server answers 403 and it stays null.
  const [members, setMembers] = useState<Member[] | null>(null);
  const loadMembers = useCallback(async (s: Session) => {
    try {
      setMembers(await getMembers(s.token));
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 403)) console.warn("members", e);
      setMembers(null);
    }
  }, []);
  useEffect(() => {
    if (session) void loadMembers(session);
  }, [session, loadMembers]);
  useEffect(() => setSession(loadSession()), []);
  return (
    <RescueLang.Provider value={{ lang, dir, w: rw }}>
      <div className="mx-auto max-w-page space-y-6 px-4 py-8 md:py-10">
        <header className="max-w-3xl">
          <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">No Harvest Wasted</h1>
          <p className="mt-3 text-muted">
            Tell us about produce you cannot sell. FarmExc finds where it pays you the most before it spoils, and always has a last resort so nothing is dumped.
            Prices, buyers and freight here are simulated.
          </p>
          <div className="mt-3">
            <LangPicker lang={lang} setLang={setLang} label={rw.language} />
          </div>
        </header>
        <Impact />
        {session && <Alerts session={session} reloadKey={dealKey + reloadKey} />}
        <div className="grid gap-6 lg:grid-cols-[1.4fr_1fr]">
          <section aria-labelledby="surplus-h" className="space-y-5 rounded-xl border border-line bg-surface p-4">
            <h2 id="surplus-h" className="text-lg font-semibold">
              I have surplus
            </h2>
            {session === undefined ? (
              <p className="text-sm text-muted" aria-busy="true">
                Loading…
              </p>
            ) : session === null ? (
              <p className="text-sm">
                <Link href="/start/" className="font-semibold underline underline-offset-2 hover:no-underline">
                  Open a free paper account
                </Link>{" "}
                to report a lot and see its best destinations.
              </p>
            ) : (
              <>
                <SurplusForm session={session} members={members} onSubmitted={() => setReloadKey((k) => k + 1)} />
                {members && <CoopMembers session={session} members={members} onChanged={() => void loadMembers(session)} />}
                <MyLots session={session} reloadKey={reloadKey} onDeal={onDeal} />
              </>
            )}
          </section>
          <div className="space-y-6">
            {session && <OpenTenders session={session} reloadKey={reloadKey + dealKey} />}
            <div lang={lang} dir={dir} className="space-y-6">
              <Feed />
              <ExchangeBoardPanel session={session ?? null} reloadKey={reloadKey + dealKey} onDeal={onDeal} />
            </div>
            <section aria-labelledby="ladder-h" className="rounded-xl border border-line bg-surface p-4">
              <h2 id="ladder-h" className="text-sm font-semibold">
                Where a lot can go
              </h2>
              <ol className="mt-3 space-y-2">
                {LADDER.map(([t, d], i) => (
                  <li key={t} className="flex gap-3 text-sm">
                    <span aria-hidden="true" className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-line font-mono text-xs">
                      {i + 1}
                    </span>
                    <span>
                      <span className="font-medium">{t}</span>
                      <span className="block text-xs text-muted">{d}</span>
                    </span>
                  </li>
                ))}
              </ol>
              <p className="mt-3 text-xs text-muted">The order is not fixed: each lot goes where it nets the farmer the most and still arrives in time.</p>
            </section>
          </div>
        </div>
        {session && (
          <div className="grid gap-6 lg:grid-cols-2">
            <BuyerDesk session={session} onDeal={onDeal} />
            <Shipments session={session} reloadKey={dealKey} />
          </div>
        )}
      </div>
    </RescueLang.Provider>
  );
}

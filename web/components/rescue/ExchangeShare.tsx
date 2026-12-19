"use client";

import { useCallback, useEffect, useId, useState } from "react";
import type { Session } from "@/lib/api";
import { countryName } from "@/lib/compliance";
import { fill } from "@/lib/regionsI18n";
import { word } from "@/lib/rescueI18n";
import { formatKg, formatPerKg, getBoard, shareLot, takeListing, unshareListing, type ExchangeBoard, type Listing, type Lot } from "@/lib/rescue";
import { FreshBadge } from "./Freshness";
import { useRescueWords } from "./lang";

const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";

/** Parses "0.25" US$/kg to cents per tonne, or null. */
export function perKgToCents(s: string): number | null {
  const v = Number(s);
  if (!s.trim() || !Number.isFinite(v) || v <= 0 || v > 1000) return null;
  return Math.round(v * 100_000);
}

/** Parses tonnes to kg ("" = everything left), or null when out of range. */
export function tonnesToKg(s: string, max: number): number | null {
  if (!s.trim()) return 0;
  const v = Number(s);
  const kg = Math.round(v * 1000);
  if (!Number.isFinite(v) || kg < 100 || kg > max) return null;
  return kg;
}

function fees(l: Listing, w: ReturnType<typeof useRescueWords>["w"]): string {
  const f = l.fees;
  if (f.sellerFeeCentsPerT === 0 && f.waiver) return `${w.fee}: ${w.waived}`;
  return `${w.fee}: ${fill(w.perT, { p: formatPerKg(f.sellerFeeCentsPerT) })}`;
}

/** The seller's "share with the exchange" form and listing state for one live lot. */
export function ShareLot({ session, lot, listing, onChanged }: { session: Session; lot: Lot; listing?: Listing; onChanged: () => void }) {
  const { w, dir, lang } = useRescueWords();
  const base = useId();
  const [ask, setAsk] = useState("");
  const [tonnes, setTonnes] = useState("");
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const run = async (f: () => Promise<string>) => {
    setBusy(true);
    setError(null);
    try {
      setMsg(await f());
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  if (listing && (listing.state === "listed" || listing.state === "paused")) {
    return (
      <div dir={dir} lang={lang} className="mt-2 rounded-md border border-line px-3 py-2 text-sm" data-testid="lot-listing">
        <span className="font-medium">{listing.symbol ?? w.rescueBoard}</span> · {formatKg(listing.kg)} · {w.ask} {formatPerKg(listing.askCentsPerT)} ·{" "}
        <span className={listing.state === "paused" ? "text-down" : ""}>{word(w, `ls_${listing.state}`)}</span>
        <button
          type="button"
          className="ms-3 rounded-md border border-line px-2 py-1 text-xs hover:bg-raised disabled:opacity-60"
          disabled={busy}
          onClick={() => run(async () => (await unshareListing(session.token, listing.id)).id && w.ls_withdrawn)}
        >
          {w.unshare}
        </button>
        {error && (
          <p role="alert" className="mt-1 text-sm text-down">
            {error}
          </p>
        )}
      </div>
    );
  }
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const cents = perKgToCents(ask);
    const kg = tonnesToKg(tonnes, lot.kg);
    if (cents === null) return setError(w.badPrice);
    if (kg === null) return setError(w.badTonnes);
    void run(async () =>
      fill(w.shared, {
        id: (await shareLot(session.token, lot.id, kg, cents)).id,
      }),
    );
  };
  return (
    <form dir={dir} lang={lang} onSubmit={submit} noValidate className="mt-2 rounded-md border border-line px-3 py-2" data-testid="share-form">
      <p className="text-sm font-medium">{w.shareTitle}</p>
      <div className="mt-1 grid gap-2 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
        <div>
          <label htmlFor={`${base}-ask`} className="block text-xs">
            {w.shareAsk}
          </label>
          <input id={`${base}-ask`} inputMode="decimal" value={ask} onChange={(e) => setAsk(e.target.value)} className={`${field} mt-0.5`} />
        </div>
        <div>
          <label htmlFor={`${base}-t`} className="block text-xs">
            {w.shareKg}
          </label>
          <input id={`${base}-t`} inputMode="decimal" value={tonnes} onChange={(e) => setTonnes(e.target.value)} className={`${field} mt-0.5`} />
        </div>
        <button type="submit" disabled={busy} className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60">
          {w.share}
        </button>
      </div>
      {error && (
        <p role="alert" className="mt-1 text-sm text-down">
          {error}
        </p>
      )}
      {msg && (
        <p role="status" className="mt-1 text-sm">
          {msg}
        </p>
      )}
    </form>
  );
}

function BuyRow({ session, l, onBought }: { session: Session | null; l: Listing; onBought: () => void }) {
  const { w } = useRescueWords();
  const base = useId();
  const [tonnes, setTonnes] = useState("");
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const buy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!session) return;
    const kg = tonnesToKg(tonnes, l.kg);
    if (kg === null) return setError(w.badTonnes);
    setBusy(true);
    setError(null);
    try {
      const d = (await takeListing(session.token, l.id, kg)) as {
        shipment?: { id?: string };
      };
      setMsg(fill(w.bought, { id: d.shipment?.id ?? "" }));
      onBought();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <li className="py-2 text-sm" data-testid="board-listing">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <span className="min-w-0">
          <span className="font-medium capitalize">{l.product}</span>
          <span className="text-muted"> · {countryName(l.lot.country)}</span>
          <span className="block text-xs text-muted">
            {l.symbol
              ? fill(w.contracts, {
                  n: l.contractLots,
                  s: (l.contractKg ?? 0) / 1000,
                  sym: l.symbol,
                })
              : w.rescueBoard}
          </span>
        </span>
        <span className="flex flex-wrap items-baseline gap-3 font-mono">
          <span>{formatKg(l.kg)}</span>
          <span>
            {w.ask} {formatPerKg(l.askCentsPerT)}
          </span>
        </span>
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
        {l.lot.freshness && <FreshBadge f={l.lot.freshness} />}
        <span className="text-xs text-muted">{fees(l, w)}</span>
      </div>
      {session ? (
        <form onSubmit={buy} noValidate className="mt-1.5 flex flex-wrap items-end gap-2">
          <div>
            <label htmlFor={`${base}-t`} className="block text-xs">
              {w.buyKg}
            </label>
            <input
              id={`${base}-t`}
              inputMode="decimal"
              value={tonnes}
              onChange={(e) => setTonnes(e.target.value)}
              placeholder={String(l.kg / 1000)}
              className={`${field} mt-0.5 w-28`}
            />
          </div>
          <button
            type="submit"
            disabled={busy}
            className="rounded-md bg-brand px-3 py-1.5 text-sm font-semibold text-brand-fg hover:brightness-95 disabled:opacity-60"
          >
            {w.buy}
          </button>
          {error && (
            <p role="alert" className="text-sm text-down">
              {error}
            </p>
          )}
          {msg && (
            <p role="status" className="text-sm">
              {msg}
            </p>
          )}
        </form>
      ) : (
        <p className="mt-1 text-xs text-muted">{w.signIn}</p>
      )}
    </li>
  );
}

/** The exchange's live rescue board: lots shared with the exchange, soonest expiry first. */
export function ExchangeBoardPanel({ session, reloadKey, onDeal }: { session: Session | null; reloadKey: number; onDeal: () => void }) {
  const { w } = useRescueWords();
  const [b, setB] = useState<ExchangeBoard | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async (signal?: AbortSignal) => {
    try {
      setB(await getBoard("", signal));
      setError(null);
    } catch (e) {
      if (!signal?.aborted) setError(e instanceof Error ? e.message : "Unavailable.");
    }
  }, []);
  useEffect(() => {
    const ac = new AbortController();
    void load(ac.signal);
    return () => ac.abort();
  }, [load, reloadKey]);
  return (
    <section aria-labelledby="board-h" className="rounded-xl border border-line bg-surface p-4" data-testid="exchange-board" data-kind="live">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="board-h" className="text-sm font-semibold">
          {w.boardTitle}
        </h2>
        <span className="rounded-full border border-up px-2 py-0.5 text-xs text-up">{w.liveBadge}</span>
      </div>
      <p className="mt-1 text-xs text-muted">{w.boardNote}</p>
      {error ? (
        <p className="mt-2 text-sm">{error}</p>
      ) : !b ? (
        <p className="mt-2 text-sm text-muted" aria-busy="true">
          {w.loading}
        </p>
      ) : b.listings.length === 0 ? (
        <p className="mt-2 text-sm text-muted">{w.boardEmpty}</p>
      ) : (
        <ul className="mt-2 divide-y divide-line">
          {b.listings.map((l) => (
            <BuyRow
              key={l.id}
              session={session}
              l={l}
              onBought={() => {
                void load();
                onDeal();
              }}
            />
          ))}
        </ul>
      )}
      {b && b.paused > 0 && <p className="mt-2 text-xs text-muted">{fill(w.paused, { n: b.paused })}</p>}
    </section>
  );
}

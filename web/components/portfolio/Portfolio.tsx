"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { getEscrows, getReceipts, type Escrow, type Receipt, type Session } from "@/lib/api";
import { loadSession } from "@/lib/session";
import { useInstruments } from "@/lib/useInstruments";
import { OpenOrders } from "@/components/terminal/OpenOrders";
import { useAccountData, useStream, type Loadable } from "@/components/terminal/useTerminalData";
import { Deliveries } from "./Deliveries";
import { MarginHealth } from "./MarginHealth";
import { DataChoices } from "./DataChoices";
import { ParticipantProfile } from "./ParticipantProfile";
import { VerifiedBadge, useVerified } from "@/components/VerifiedBadge";
import { Positions } from "./Positions";
import { TradeHistory } from "./TradeHistory";

const REFRESH_MS = 15_000;

function settle<T>(r: PromiseSettledResult<T>, prev: Loadable<T>, what: string): Loadable<T> {
  if (r.status === "fulfilled") return { status: "ready", value: r.value };
  return {
    status: "error",
    message: r.reason instanceof Error ? r.reason.message : `${what} unavailable.`,
    value: prev.status === "loading" ? undefined : prev.value,
  };
}

/** Escrows and receipts: on start, every 15 s, and after the account's own order events. */
function useDeliveries(session: Session | null, trigger: unknown) {
  const [escrows, setEscrows] = useState<Loadable<Escrow[]>>({ status: "loading" });
  const [receipts, setReceipts] = useState<Loadable<Receipt[]>>({ status: "loading" });
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const token = session?.token ?? null;

  const load = useCallback(async () => {
    if (!token) return;
    const [e, r] = await Promise.allSettled([getEscrows(token), getReceipts(token)]);
    setEscrows((p) => settle(e, p, "Deliveries"));
    setReceipts((p) => settle(r, p, "Receipts"));
  }, [token]);

  useEffect(() => {
    if (!token) return;
    void load();
    const iv = setInterval(() => {
      if (document.visibilityState !== "hidden") void load();
    }, REFRESH_MS);
    return () => clearInterval(iv);
  }, [token, load]);

  // A fill on a spot contract opens an escrow: reload shortly after any order event.
  useEffect(() => {
    if (!trigger) return;
    clearTimeout(timer.current);
    timer.current = setTimeout(() => void load(), 300);
    return () => clearTimeout(timer.current);
  }, [trigger, load]);

  return { escrows, receipts, reload: load };
}

/** The signed-in paper account: margin health, positions, open orders and spot deliveries. */
export function Portfolio() {
  const market = useInstruments();
  const { stream } = useStream();
  const [session, setSession] = useState<Session | null>(null);
  const [checked, setChecked] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    setSession(loadSession());
    setChecked(true);
    const iv = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(iv);
  }, []);

  const { account, orders, lastEvent, refresh } = useAccountData(stream, session);
  const { escrows, receipts, reload } = useDeliveries(session, lastEvent);
  const afterDelivery = useCallback(() => {
    void reload();
    void refresh();
  }, [reload, refresh]);
  const a = account.status === "loading" ? undefined : account.value;
  const escrowList = escrows.status === "loading" ? undefined : escrows.value;
  const people = useMemo(
    () => (session ? [session.account, ...(escrowList ?? []).flatMap((e) => [e.buyer, e.seller])] : []),
    [session, escrowList],
  );
  const verified = useVerified(session?.token, people);

  return (
    <div className="mx-auto max-w-page space-y-4 px-4 py-6" aria-busy={!checked || (session !== null && account.status === "loading")}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h1 className="text-2xl font-bold tracking-tight">Portfolio</h1>
        <p className="text-xs text-muted">
          {session ? (
            <>
              Paper account <span className="font-mono font-semibold text-fg">{session.account}</span>
              <VerifiedBadge type={verified[session.account]} /> · simulated money in USD
            </>
          ) : (
            "Simulated exchange · paper money"
          )}
        </p>
      </div>
      {checked && !session ? (
        <section className="rounded-xl border border-line bg-surface p-6" data-testid="portfolio-signin">
          <h2 className="text-lg font-semibold">No paper account on this device</h2>
          <p className="mt-2 text-sm text-muted">
            Your positions, orders, margin and deliveries appear here once you have a paper account. It takes a few seconds and uses
            simulated money only.
          </p>
          <div className="mt-4 flex flex-wrap gap-3">
            <Link href="/start/" className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90">
              Open a paper account
            </Link>
            <Link href="/trade/" className="rounded-md border border-line px-4 py-2 text-sm font-medium hover:bg-raised">
              View the market
            </Link>
          </div>
        </section>
      ) : session ? (
        <>
          {account.status === "error" && (
            <p role="status" className="rounded-lg border border-line bg-raised px-4 py-3 text-sm" data-testid="account-unavailable">
              Account figures are unavailable: {account.message}
              {a ? " Showing the last figures received." : ""}
            </p>
          )}
          {a?.marginCall && (
            <p role="alert" className="rounded-lg bg-down/15 px-4 py-3 text-sm font-semibold text-down" data-testid="margin-call">
              Margin call: equity is below the maintenance margin. Reduce positions, or they will be closed automatically (paper money).
            </p>
          )}
          {a && (
            <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
              <div className="min-w-0 space-y-4">
                <MarginHealth account={a} />
                <Positions account={a} instruments={market.list} />
              </div>
              <div className="min-w-0 space-y-4">
                <OpenOrders orders={orders} instruments={market.list} session={session} onChanged={refresh} />
                <Deliveries
                  account={session.account}
                  escrows={escrows}
                  receipts={receipts}
                  nowMs={now}
                  token={session.token}
                  verified={verified}
                  onChanged={afterDelivery}
                />
              </div>
            </div>
          )}
          {a && <TradeHistory session={session} trigger={lastEvent} symbols={a.positions.map((p) => p.symbol)} />}
          {a && <ParticipantProfile session={session} />}
          {a && <DataChoices session={session} />}
        </>
      ) : null}
    </div>
  );
}

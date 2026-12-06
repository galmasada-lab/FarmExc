"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import type { Session } from "@/lib/api";
import { frontContract, todayUTC } from "@/lib/market";
import { formatPrice } from "@/lib/money";
import { loadSession } from "@/lib/session";
import type { TicketInput } from "@/lib/ticket";
import { useInstruments } from "@/lib/useInstruments";
import { AccountStrip } from "./AccountStrip";
import { ContractBar } from "./ContractBar";
import { DepthLadder } from "./DepthLadder";
import { OpenOrders } from "./OpenOrders";
import { OrderTicket } from "./OrderTicket";
import { PriceChart } from "./PriceChart";
import { Seasonality } from "./Seasonality";
import { Tape } from "./Tape";
import { useAccountData, useMarketData, useStream } from "./useTerminalData";

const DEFAULT_PRODUCT = "WHT";

/** The contract named in the address (?s=FX-WHT-H27), if any. */
function symbolFromURL(): string | null {
  try {
    return new URLSearchParams(window.location.search).get("s");
  } catch {
    return null;
  }
}

/** Trading terminal: contract, live order book and trades, order entry, open orders. */
export function Terminal() {
  const market = useInstruments();
  const { stream, status: streamStatus, error: streamError } = useStream();
  const [session, setSession] = useState<Session | null>(null);
  const [wanted, setWanted] = useState<string | null>(null);
  const [ticket, setTicket] = useState<TicketInput>({ side: "buy", type: "limit", tif: "gtc", price: "", stopPrice: "", qty: "1" });

  useEffect(() => {
    setSession(loadSession());
    setWanted(symbolFromURL());
  }, []);

  const today = todayUTC();
  const listed = market.list;
  const known = wanted ? listed.find((i) => i.symbol === wanted) : undefined;
  const instrument = known ?? frontContract(listed, DEFAULT_PRODUCT, today);
  const symbol = instrument?.symbol ?? null;
  const unknownWanted = wanted && listed.length > 0 && !known ? wanted : null;

  const { book, tape, l1 } = useMarketData(stream, symbol);
  const { account, orders, refresh } = useAccountData(stream, session);

  // A new contract starts the ticket at its settlement price.
  useEffect(() => {
    if (!instrument) return;
    setTicket((t) => ({
      ...t,
      price: instrument.settlementCents ? formatPrice(instrument.settlementCents).replace(/,/g, "") : "",
      stopPrice: "",
    }));
    // Only when the contract changes, not on every price refresh.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [symbol]);

  const select = useCallback((s: string) => {
    setWanted(s);
    try {
      const u = new URL(window.location.href);
      u.searchParams.set("s", s);
      window.history.replaceState(null, "", u.toString());
    } catch {
      /* address bar not updated; the selection still works */
    }
  }, []);

  const positionQty = useMemo(() => {
    const a = account.status === "loading" ? undefined : account.value;
    return a?.positions.find((p) => p.symbol === symbol)?.netQty ?? 0;
  }, [account, symbol]);

  const live = instrument && l1?.status ? { ...instrument, status: l1.status } : instrument;

  return (
    <div className="mx-auto max-w-page space-y-4 px-4 py-6" aria-busy={market.status === "loading"}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h1 className="text-2xl font-bold tracking-tight">Trade</h1>
        <p className="text-xs text-muted">Simulated exchange · paper money · prices in USD</p>
      </div>
      {market.status === "error" && (
        <p role="status" className="rounded-lg border border-line bg-raised px-4 py-3 text-sm" data-testid="market-unavailable">
          The exchange cannot be reached right now{market.list.length ? "; showing the last data received" : ""}. Retrying
          every 15 seconds.
        </p>
      )}
      {unknownWanted && (
        <p role="status" className="rounded-lg border border-line bg-raised px-4 py-3 text-sm" data-testid="unknown-contract">
          {unknownWanted} is not a listed contract; showing {instrument?.symbol}.
        </p>
      )}
      {streamError && streamStatus !== "open" && (
        <p role="status" className="sr-only">
          Live data: {streamError}
        </p>
      )}
      <ContractBar list={listed} instrument={live} l1={l1} streamStatus={streamStatus} onSelect={select} />
      <AccountStrip session={session} account={account} />
      <div
        className="grid gap-4 [grid-template-areas:'chart'_'ticket'_'ladder'_'orders'_'tape'_'season'] md:grid-cols-2 md:[grid-template-areas:'chart_chart'_'ladder_ticket'_'orders_orders'_'tape_tape'_'season_season'] xl:grid-cols-[18rem_minmax(0,1fr)_22rem] xl:grid-rows-[auto_auto_auto_1fr] xl:[grid-template-areas:'ladder_chart_ticket'_'ladder_season_ticket'_'ladder_orders_ticket'_'ladder_tape_ticket']"
      >
        <div className="min-w-0 [grid-area:chart]">
          <PriceChart stream={stream} symbol={symbol} tickCents={instrument?.tickCents ?? 1} settlementCents={instrument?.settlementCents} />
        </div>
        {/* Real-world reference, after the trading panels on narrow screens. */}
        <div className="min-w-0 [grid-area:season]">
          <Seasonality symbol={symbol} month={new Date().getUTCMonth()} />
        </div>
        <div className="[grid-area:ladder] xl:self-start">
          <DepthLadder
            book={book}
            onPick={(cents) => setTicket((t) => ({ ...t, price: formatPrice(cents).replace(/,/g, ""), type: t.type === "market" || t.type === "stop" ? "limit" : t.type }))}
          />
        </div>
        <div className="[grid-area:ticket] xl:self-start">
          <OrderTicket
            instrument={live}
            session={session}
            ticket={ticket}
            setTicket={setTicket}
            positionQty={positionQty}
            onDone={refresh}
          />
        </div>
        <div className="min-w-0 [grid-area:orders]">
          <OpenOrders orders={orders} instruments={listed} session={session} onChanged={refresh} />
        </div>
        <div className="min-w-0 [grid-area:tape] xl:self-start">
          <Tape ready={tape.ready} trades={tape.trades} />
        </div>
      </div>
    </div>
  );
}

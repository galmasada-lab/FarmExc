"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  getAccount,
  getOpenOrders,
  type Account,
  type Level,
  type OpenOrder,
  type OrderEvent,
  type Session,
  type Trade,
} from "@/lib/api";
import { MarketStream, applyLevels, mergeTape, type StreamStatus } from "@/lib/stream";

export interface L1 {
  bidCents?: number;
  bidQty?: number;
  askCents?: number;
  askQty?: number;
  lastCents?: number;
  status?: string;
}

export interface BookState {
  symbol: string;
  ready: boolean;
  bids: Level[];
  asks: Level[];
}

/** One market-data connection for the page. */
export function useStream() {
  const [stream, setStream] = useState<MarketStream | null>(null);
  const [status, setStatus] = useState<StreamStatus>("connecting");
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const s = new MarketStream({ onStatus: setStatus, onError: setError });
    setStream(s);
    s.connect();
    return () => s.close();
  }, []);
  return { stream, status, error };
}

/** Live depth, tape and top of book for one contract. */
export function useMarketData(stream: MarketStream | null, symbol: string | null) {
  const [book, setBook] = useState<BookState>({ symbol: "", ready: false, bids: [], asks: [] });
  const [tape, setTape] = useState<{ symbol: string; ready: boolean; trades: Trade[] }>({
    symbol: "",
    ready: false,
    trades: [],
  });
  const [l1, setL1] = useState<{ symbol: string; v: L1 | null }>({ symbol: "", v: null });

  useEffect(() => {
    if (!stream || !symbol) return;
    setBook({ symbol, ready: false, bids: [], asks: [] });
    setTape({ symbol, ready: false, trades: [] });
    setL1({ symbol, v: null });
    const offs = [
      stream.subscribe(`l2:${symbol}`, (kind, data) => {
        const d = data as { bids?: Level[]; asks?: Level[] };
        setBook((b) =>
          kind === "snapshot"
            ? { symbol, ready: true, bids: applyLevels([], d.bids ?? [], "bids"), asks: applyLevels([], d.asks ?? [], "asks") }
            : {
                symbol,
                ready: true,
                bids: applyLevels(b.bids, d.bids ?? [], "bids"),
                asks: applyLevels(b.asks, d.asks ?? [], "asks"),
              },
        );
      }),
      stream.subscribe(`trades:${symbol}`, (kind, data) => {
        const list = Array.isArray(data) ? (data as Trade[]) : [];
        setTape((t) => ({ symbol, ready: true, trades: mergeTape(kind === "snapshot" ? [] : t.trades, list, 60) }));
      }),
      stream.subscribe(`l1:${symbol}`, (_kind, data) => setL1({ symbol, v: data as L1 })),
    ];
    return () => offs.forEach((off) => off());
  }, [stream, symbol]);

  return {
    book: book.symbol === symbol ? book : { symbol: symbol ?? "", ready: false, bids: [], asks: [] },
    tape: tape.symbol === symbol ? tape : { symbol: symbol ?? "", ready: false, trades: [] },
    l1: l1.symbol === symbol ? l1.v : null,
  };
}

export type Loadable<T> = { status: "loading" } | { status: "ready"; value: T } | { status: "error"; message: string; value?: T };

const REFRESH_MS = 15_000;

/**
 * The signed-in account and its open orders: loaded on start, every 15 s, and shortly after any of
 * the account's own order events on the stream (fills, cancels, amendments).
 */
export function useAccountData(stream: MarketStream | null, session: Session | null) {
  const [account, setAccount] = useState<Loadable<Account>>({ status: "loading" });
  const [orders, setOrders] = useState<Loadable<OpenOrder[]>>({ status: "loading" });
  const [lastEvent, setLastEvent] = useState<OrderEvent | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const token = session?.token ?? null;

  const refresh = useCallback(async () => {
    if (!token) return;
    const [a, o] = await Promise.allSettled([getAccount(token), getOpenOrders(token)]);
    setAccount((prev) =>
      a.status === "fulfilled"
        ? { status: "ready", value: a.value }
        : {
            status: "error",
            message: a.reason instanceof Error ? a.reason.message : "Account unavailable.",
            value: prev.status === "loading" ? undefined : prev.value,
          },
    );
    setOrders((prev) =>
      o.status === "fulfilled"
        ? { status: "ready", value: o.value }
        : {
            status: "error",
            message: o.reason instanceof Error ? o.reason.message : "Orders unavailable.",
            value: prev.status === "loading" ? undefined : prev.value,
          },
    );
  }, [token]);

  /** Refresh soon (coalesces bursts of events). */
  const soon = useCallback(() => {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => void refresh(), 150);
  }, [refresh]);

  useEffect(() => {
    if (!token) return;
    void refresh();
    const iv = setInterval(() => {
      if (document.visibilityState !== "hidden") void refresh();
    }, REFRESH_MS);
    return () => {
      clearInterval(iv);
      clearTimeout(timer.current);
    };
  }, [token, refresh]);

  useEffect(() => {
    if (!stream) return;
    stream.setToken(token);
    if (!token) return;
    return stream.subscribe("orders", (kind, data) => {
      if (kind !== "event") return;
      setLastEvent(data as OrderEvent);
      soon();
    });
  }, [stream, token, soon]);

  return { account, orders, lastEvent, refresh: soon };
}

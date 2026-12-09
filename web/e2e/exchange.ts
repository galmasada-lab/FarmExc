import type { Page, Route, WebSocketRoute } from "@playwright/test";
import type { Escrow, Fill, Instrument, Level, OpenOrder, OrderEvent, OrderRequest, Receipt, Trade } from "../lib/api";
import type { Alert, Profile } from "../lib/compliance";
import type { DealEscrow } from "../lib/admin";
import { NAME_RE, NOTE_RE } from "../lib/compliance";
import { FIXED_NOW } from "./fixtures";

// A small in-browser stand-in for farmexcd used by the mocked Playwright suite: deterministic
// books and tapes, a private order stream, and enough matching (limit/market against the best
// levels) to exercise place → fill → amend → cancel. The real engine's behaviour is covered by the
// Go tests and by the live suite (e2e/live.spec.ts), which runs the same screens against farmexcd.

const INITIAL = 100_000_000; // $1,000,000 paper money

interface Resting extends OpenOrder {
  account: string;
}

export class MockExchange {
  private books = new Map<string, { bids: Level[]; asks: Level[]; seq: number }>();
  private tapes = new Map<string, { trades: Trade[]; seq: number }>();
  private orders: Resting[] = [];
  private cash = new Map<string, number>();
  private pos = new Map<string, Map<string, { qty: number; cost: number }>>();
  private sockets = new Set<{ ws: WebSocketRoute; channels: Set<string>; account: string | null }>();
  private l1seq = new Map<string, number>();
  private bars = new Map<string, { list: { time: number; open: number; high: number; low: number; close: number; volume: number; trades: number }[]; seq: number }>();
  private lastBy = new Map<string, number>();
  private nextId = 1000;
  private seq = 1;
  private tradeId = 5000;
  readonly bySymbol: Map<string, Instrument>;
  /** Spot deliveries; spot fills add one (the resting side is a simulated seller/buyer "mm-sim-1"). */
  readonly escrows: Escrow[] = [];
  /** Deal escrows of the provider layer (operator panel); read-only in the mock. */
  readonly dealEscrows: DealEscrow[] = [];
  /** Warehouse receipts by owner. */
  readonly receipts: Receipt[] = [];
  /** Every account's own trades, oldest first (GET /api/v1/fills serves them newest first). */
  readonly fills: (Fill & { account: string })[] = [];
  /** Operator tokens the mock accepts on /api/v1/admin/*. */
  readonly operators = new Set<string>();
  /** Halt reasons recorded by operator overrides. */
  readonly haltLog: string[] = [];
  /** Participant profiles by account (server/internal/kyc). */
  readonly profiles = new Map<string, Profile>();
  /** Surveillance alerts, any order (the API lists them newest first). */
  readonly alerts: Alert[] = [];
  /** Launch waitlist sign-ups, oldest first (server/internal/waitlist). Two people joined already. */
  readonly waitlist: { id: number; email: string; name: string; country: string; role: string; produce: string; createdMs: number }[] = [
    { id: 1, email: "amina@coop-example.ke", name: "Amina Wanjiru", country: "KE", role: "cooperative", produce: "coffee, tea", createdMs: Date.UTC(2026, 11, 7, 8, 0) },
    { id: 2, email: "j.alvarez@example.es", name: "Javier Álvarez", country: "ES", role: "farmer", produce: "olives", createdMs: Date.UTC(2026, 11, 7, 9, 30) },
  ];
  /** Data choices by account (server/internal/consent); absent = both off. */
  readonly consents = new Map<string, { shareWithBuyers: boolean; contactByPartners: boolean; updatedMs?: number }>();
  /** The fee schedule the mock ledger charges (taker $1.50, maker $0.50 a contract). */
  readonly fees = {
    takerCents: 150,
    makerCents: 50,
    membershipCents: 0,
    farmerFreeYears: 1,
    plan: "free",
    escrow: {
      provider: "sandbox",
      live: false,
      platformFeeBps: 50,
      platformFeeBuyerSharePct: 0,
      providerFee: { bps: 0, fixedMinor: 0, paidBy: "platform" as const },
      farmerWaiver: true,
      farmerFreeUntil: "",
    },
  };
  /** Bodies the public form sent, including bots and repeats. */
  readonly waitlistPosts: Record<string, unknown>[] = [];

  constructor(private instruments: Instrument[]) {
    this.bySymbol = new Map(instruments.map((i) => [i.symbol, i]));
  }

  /** Depth around the contract's quote: 6 levels a side, sizes from a fixed pattern. */
  private book(sym: string) {
    let b = this.books.get(sym);
    if (!b) {
      const i = this.bySymbol.get(sym);
      b = { bids: [], asks: [], seq: 1 };
      if (i && i.bidCents && i.askCents) {
        for (let k = 0; k < 6; k++) {
          b.bids.push({ priceCents: i.bidCents - k * i.tickCents, qty: [12, 5, 20, 8, 35, 14][k]!, orders: [3, 1, 4, 2, 6, 3][k]! });
          b.asks.push({ priceCents: i.askCents + k * i.tickCents, qty: [9, 16, 4, 27, 11, 40][k]!, orders: [2, 3, 1, 5, 2, 7][k]! });
        }
      }
      this.books.set(sym, b);
    }
    return b;
  }

  private tape(sym: string) {
    let t = this.tapes.get(sym);
    if (!t) {
      const i = this.bySymbol.get(sym);
      t = { trades: [], seq: 1 };
      if (i?.lastCents) {
        for (let k = 11; k >= 0; k--) {
          const off = ([0, 1, -1, 2, 0, -2, 1, 0, -1, 1, 0, 0][k] ?? 0) * i.tickCents;
          t.trades.push({
            id: 100 + (11 - k),
            timeMs: FIXED_NOW.getTime() - k * 37_000,
            priceCents: i.lastCents + off,
            qty: [2, 1, 5, 3, 1, 8, 2, 4, 1, 6, 2, 3][k]!,
            aggressor: k % 3 === 0 ? "sell" : "buy",
          });
        }
      }
      this.tapes.set(sym, t);
    }
    return t;
  }

  private fund(account: string) {
    if (!this.cash.has(account)) this.cash.set(account, INITIAL);
  }

  private initialPerContract(sym: string) {
    const i = this.bySymbol.get(sym)!;
    return Math.trunc((i.limitCents * i.size * 11) / 10);
  }

  figures(account: string, extra?: { sym: string; qty: number }) {
    this.fund(account);
    let unreal = 0;
    let initial = 0;
    const positions: { symbol: string; netQty: number; markCents: number; unrealizedCents: number }[] = [];
    for (const [sym, p] of this.pos.get(account) ?? []) {
      if (!p.qty) continue;
      const i = this.bySymbol.get(sym)!;
      const mark = this.tape(sym).trades.at(-1)?.priceCents ?? i.settlementCents ?? 0;
      const u = (p.qty * mark - p.cost) * i.size;
      unreal += u;
      initial += Math.abs(p.qty) * this.initialPerContract(sym);
      positions.push({ symbol: sym, netQty: p.qty, markCents: mark, unrealizedCents: u });
    }
    for (const o of this.orders.filter((o) => o.account === account))
      initial += (o.qty - o.filledQty) * this.initialPerContract(o.symbol);
    if (extra) initial += extra.qty * this.initialPerContract(extra.sym);
    const cash = this.cash.get(account)!;
    const equity = cash + unreal;
    return { cash, unreal, equity, initial, positions };
  }

  /** Figures a test forces onto an account (e.g. a margin call). */
  readonly accountOverrides = new Map<string, Record<string, unknown>>();

  account(account: string) {
    const f = this.figures(account);
    // A spot buyer's money moves from cash into its settlement escrow (equity unchanged).
    const held = this.escrows
      .filter((e) => e.buyer === account && e.state !== "released" && e.state !== "refunded")
      .reduce((s, e) => s + e.notionalCents, 0);
    return {
      ...this.base(account, f, held),
      ...this.accountOverrides.get(account),
    };
  }

  private base(account: string, f: ReturnType<MockExchange["figures"]>, held: number) {
    return {
      account,
      currency: "USD",
      cashCents: f.cash - held,
      settlementCents: held,
      marginLockedCents: 0,
      unrealizedCents: f.unreal,
      equityCents: f.equity,
      maintenanceMarginCents: Math.trunc((f.initial * 10) / 11),
      initialMarginCents: f.initial,
      spotReserveCents: 0,
      availableCents: f.equity - f.initial,
      positionMaintenanceMarginCents: 0,
      marginCall: false,
      positions: f.positions,
    };
  }

  preview(account: string, r: OrderRequest) {
    const i = this.bySymbol.get(r.symbol)!;
    const now = this.figures(account);
    const after = this.figures(account, { sym: r.symbol, qty: r.qty });
    const fig = (f: typeof now) => ({
      equityCents: f.equity,
      initialMarginCents: f.initial,
      maintenanceMarginCents: Math.trunc((f.initial * 10) / 11),
      spotReserveCents: 150 * r.qty,
      availableCents: f.equity - f.initial,
    });
    const accepted = after.equity - after.initial >= 0;
    return {
      symbol: r.symbol,
      accepted,
      ...(accepted ? {} : { reason: "insufficient collateral: initial margin would exceed equity" }),
      notionalCents: r.priceCents ? r.priceCents * i.size * r.qty : 0,
      maxFeeCents: 150 * r.qty,
      before: fig(now),
      after: fig(after),
    };
  }

  open(account: string): OpenOrder[] {
    return this.orders
      .filter((o) => o.account === account)
      .map(({ account: _a, ...o }) => o)
      .sort((a, b) => a.symbol.localeCompare(b.symbol) || a.orderId - b.orderId);
  }

  place(account: string, r: OrderRequest): { status: number; events: OrderEvent[] } {
    this.fund(account);
    const pv = this.preview(account, r);
    if (!pv.accepted)
      return { status: 422, events: [{ type: "rejected", seq: 0, symbol: r.symbol, reason: pv.reason }] };
    const i = this.bySymbol.get(r.symbol)!;
    const id = this.nextId++;
    const events: OrderEvent[] = [{ type: "accepted", seq: this.seq++, symbol: r.symbol, orderId: id, qty: r.qty, priceCents: r.priceCents }];
    const b = this.book(r.symbol);
    let left = r.qty;
    const opp = r.side === "buy" ? b.asks : b.bids;
    const changed: Level[] = [];
    const own: Level[] = [];
    const prints: Trade[] = [];
    while (left > 0 && opp.length) {
      const best = opp[0]!;
      const crosses =
        r.type === "market" || (r.priceCents !== undefined && (r.side === "buy" ? r.priceCents >= best.priceCents : r.priceCents <= best.priceCents));
      if (!crosses || r.type === "stop" || r.type === "stop_limit") break;
      const q = Math.min(left, best.qty);
      left -= q;
      best.qty -= q;
      changed.push({ ...best });
      if (best.qty === 0) opp.shift();
      const t: Trade = { id: this.tradeId++, timeMs: FIXED_NOW.getTime(), priceCents: best.priceCents, qty: q, aggressor: r.side };
      prints.push(t);
      events.push({ type: "trade", seq: this.seq++, symbol: r.symbol, orderId: id, role: "taker", side: r.side, qty: q, priceCents: best.priceCents, tradeId: t.id });
      const m = this.pos.get(account) ?? new Map();
      const p = m.get(r.symbol) ?? { qty: 0, cost: 0 };
      const sgn = r.side === "buy" ? 1 : -1;
      p.qty += sgn * q;
      p.cost += sgn * q * best.priceCents;
      m.set(r.symbol, p);
      this.pos.set(account, m);
      this.cash.set(account, this.cash.get(account)! - 150 * q);
      this.fills.push({
        account,
        id: `s0:t${t.id}`,
        timeMs: FIXED_NOW.getTime() + this.fills.length * 1000,
        symbol: r.symbol,
        side: r.side,
        liquidity: "taker",
        priceCents: best.priceCents,
        qty: q,
        notionalCents: q * i.size * best.priceCents,
        feeCents: 150 * q,
      });
      if (r.symbol.endsWith("-SPOT")) {
        const buy = r.side === "buy";
        this.escrows.push({
          id: `s0:t${t.id}`,
          symbol: r.symbol,
          product: i.product,
          buyer: buy ? account : "mm-sim-1",
          seller: buy ? "mm-sim-1" : account,
          qty: q,
          units: q * i.size,
          priceCents: best.priceCents,
          notionalCents: q * i.size * best.priceCents,
          state: "funded",
          deadline: new Date(FIXED_NOW.getTime() + 2 * 86_400_000).toISOString().replace(".000Z", "Z"),
        });
      }
    }
    if (left > 0) {
      if (r.type === "market" || r.tif === "ioc" || r.tif === "fok") {
        events.push({ type: "cancelled", seq: this.seq++, symbol: r.symbol, orderId: id, qty: left, reason: "no more liquidity" });
      } else {
        this.orders.push({ account, symbol: r.symbol, orderId: id, side: r.side, type: r.type, priceCents: r.priceCents, qty: r.qty, filledQty: r.qty - left });
        if (r.priceCents && r.type === "limit") own.push(this.addLevel(b, r.side, r.priceCents, left));
      }
    }
    if (changed.length || own.length)
      this.pushDepth(r.symbol, r.side === "buy" ? own : changed, r.side === "buy" ? changed : own);
    if (prints.length) {
      const t = this.tape(r.symbol);
      t.trades.push(...prints);
      t.seq++;
      this.publish(`trades:${r.symbol}`, "delta", t.seq, prints);
      const l1seq = (this.l1seq.get(r.symbol) ?? 1) + 1;
      this.l1seq.set(r.symbol, l1seq);
      this.lastBy.set(r.symbol, prints.at(-1)!.priceCents);
      this.publish(`l1:${r.symbol}`, "delta", l1seq, this.l1(r.symbol));
      for (const iv of ["1m", "5m", "1h", "1d"]) {
        const c = this.candles(r.symbol, iv);
        const cur = c.list.at(-1);
        if (!cur) continue;
        for (const p of prints) {
          cur.high = Math.max(cur.high, p.priceCents);
          cur.low = Math.min(cur.low, p.priceCents);
          cur.close = p.priceCents;
          cur.volume += p.qty;
          cur.trades++;
        }
        c.seq++;
        this.publish(`ohlcv:${r.symbol}:${iv}`, "delta", c.seq, { ...cur });
      }
    }
    for (const e of events) this.privateEvent(account, e);
    return { status: 200, events };
  }

  private addLevel(b: { bids: Level[]; asks: Level[] }, side: "buy" | "sell", price: number, qty: number): Level {
    const list = side === "buy" ? b.bids : b.asks;
    let l = list.find((x) => x.priceCents === price);
    if (l) {
      l.qty += qty;
      l.orders++;
    } else {
      l = { priceCents: price, qty, orders: 1 };
      list.push(l);
      list.sort((x, y) => (side === "buy" ? y.priceCents - x.priceCents : x.priceCents - y.priceCents));
    }
    return { ...l };
  }

  private removeFromLevel(o: Resting, qty: number) {
    const b = this.book(o.symbol);
    const list = o.side === "buy" ? b.bids : b.asks;
    const l = list.find((x) => x.priceCents === o.priceCents);
    if (!l) return null;
    l.qty -= qty;
    l.orders--;
    if (l.qty <= 0) list.splice(list.indexOf(l), 1);
    return { priceCents: l.priceCents, qty: Math.max(0, l.qty), orders: Math.max(0, l.orders) };
  }

  cancel(account: string, sym: string, id: number): { status: number; events: OrderEvent[] } {
    const o = this.orders.find((x) => x.account === account && x.symbol === sym && x.orderId === id);
    if (!o) return { status: 422, events: [{ type: "rejected", seq: 0, symbol: sym, reason: "unknown order" }] };
    this.orders.splice(this.orders.indexOf(o), 1);
    const ch = o.type === "limit" ? this.removeFromLevel(o, o.qty - o.filledQty) : null;
    if (ch) this.pushDepth(sym, o.side === "buy" ? [ch] : [], o.side === "sell" ? [ch] : []);
    const ev: OrderEvent = { type: "cancelled", seq: this.seq++, symbol: sym, orderId: id, qty: o.qty - o.filledQty };
    this.privateEvent(account, ev);
    return { status: 200, events: [ev] };
  }

  amend(account: string, sym: string, id: number, priceCents: number, qty: number): { status: number; events: OrderEvent[] } {
    const o = this.orders.find((x) => x.account === account && x.symbol === sym && x.orderId === id);
    if (!o) return { status: 422, events: [{ type: "rejected", seq: 0, symbol: sym, reason: "unknown order" }] };
    const changes: Level[] = [];
    const rm = this.removeFromLevel(o, o.qty - o.filledQty);
    if (rm) changes.push(rm);
    o.priceCents = priceCents;
    o.qty = qty;
    changes.push(this.addLevel(this.book(sym), o.side, priceCents, o.qty - o.filledQty));
    this.pushDepth(sym, o.side === "buy" ? changes : [], o.side === "sell" ? changes : []);
    const ev: OrderEvent = { type: "amended", seq: this.seq++, symbol: sym, orderId: id, qty, priceCents };
    this.privateEvent(account, ev);
    return { status: 200, events: [ev] };
  }

  /** 1-minute bars (other intervals reuse them, scaled in time) from a fixed walk ending at the last price. */
  private candles(sym: string, iv: string) {
    const k = `${sym}:${iv}`;
    let b = this.bars.get(k);
    if (!b) {
      const i = this.bySymbol.get(sym);
      const width = { "1m": 60, "5m": 300, "1h": 3600, "1d": 86400 }[iv] ?? 60;
      b = { list: [], seq: 1 };
      if (i?.lastCents) {
        const now = Math.floor(FIXED_NOW.getTime() / 1000);
        const end = now - (now % width);
        const steps = [0, 1, -1, 2, 1, -2, 0, 3, -1, -1, 2, 0, -3, 1, 1, 2, -1, 0, 1, -2];
        let px = i.lastCents - 6 * i.tickCents;
        for (let n = 39; n >= 0; n--) {
          const s = steps[n % steps.length]! * i.tickCents;
          const open = px;
          const close = n === 0 ? i.lastCents : Math.max(i.tickCents, px + s);
          const high = Math.max(open, close) + ((n % 3) + 1) * i.tickCents;
          const low = Math.max(i.tickCents, Math.min(open, close) - ((n % 2) + 1) * i.tickCents);
          b.list.push({ time: end - n * width, open, high, low, close, volume: ((n * 7) % 13) + 1, trades: (n % 4) + 1 });
          px = close;
        }
      }
      this.bars.set(k, b);
    }
    return b;
  }

  private l1(sym: string) {
    const i = this.bySymbol.get(sym);
    const b = this.book(sym);
    return {
      bidCents: b.bids[0]?.priceCents,
      bidQty: b.bids[0]?.qty,
      askCents: b.asks[0]?.priceCents,
      askQty: b.asks[0]?.qty,
      lastCents: this.lastBy.get(sym) ?? i?.lastCents,
      status: i?.status ?? "open",
    };
  }

  private pushDepth(sym: string, bids: Level[], asks: Level[]) {
    const b = this.book(sym);
    b.seq++;
    this.publish(`l2:${sym}`, "delta", b.seq, { bids, asks });
  }

  private publish(channel: string, type: string, seq: number, data: unknown) {
    for (const s of this.sockets)
      if (s.channels.has(channel)) s.ws.send(JSON.stringify({ mode: "simulation", type, channel, seq, data }));
  }

  private privateEvent(account: string, e: OrderEvent) {
    for (const s of this.sockets)
      if (s.account === account && s.channels.has("orders"))
        s.ws.send(JSON.stringify({ mode: "simulation", type: "event", channel: "orders", seq: 0, data: e }));
  }

  /** Answers the WebSocket protocol of /api/v1/stream. */
  attach(ws: WebSocketRoute) {
    const conn = { ws, channels: new Set<string>(), account: null as string | null };
    this.sockets.add(conn);
    ws.onClose(() => this.sockets.delete(conn));
    ws.onMessage((raw) => {
      const op = JSON.parse(String(raw)) as { op: string; token?: string; channels?: string[] };
      const send = (m: object) => ws.send(JSON.stringify({ mode: "simulation", seq: 0, ...m }));
      if (op.op === "auth") {
        conn.account = op.token?.replace(/^tok-/, "") ?? null;
        send({ type: "authenticated", data: { account: conn.account, role: "trader" } });
      } else if (op.op === "subscribe") {
        for (const ch of op.channels ?? []) {
          conn.channels.add(ch);
          const [kind, sym] = ch.split(":");
          if (kind === "orders") {
            send({ type: "subscribed", channel: ch });
          } else if (kind === "l2") {
            const b = this.book(sym!);
            send({ type: "snapshot", channel: ch, seq: b.seq, data: { bids: b.bids, asks: b.asks } });
          } else if (kind === "trades") {
            const t = this.tape(sym!);
            send({ type: "snapshot", channel: ch, seq: t.seq, data: t.trades });
          } else if (kind === "ohlcv") {
            const c = this.candles(sym!, ch.split(":")[2]!);
            send({ type: "snapshot", channel: ch, seq: c.seq, data: c.list });
          } else if (kind === "l1") {
            send({ type: "snapshot", channel: ch, seq: this.l1seq.get(sym!) ?? 1, data: this.l1(sym!) });
          }
        }
      } else if (op.op === "unsubscribe") {
        for (const ch of op.channels ?? []) conn.channels.delete(ch);
      }
    });
  }

  /** The delivery rules of server/internal/delivery, enough for the screen's flows. */
  escrowAction(account: string, id: string, action: "ship" | "accept" | "dispute", body: { receiptId?: number; reason?: string }) {
    const e = this.escrows.find((x) => x.id === id && (x.buyer === account || x.seller === account));
    if (!e) return { status: 404, error: "escrow not found" };
    if (action === "ship") {
      if (e.seller !== account) return { status: 403, error: "forbidden" };
      if (e.state !== "funded") return { status: 409, error: "wrong state" };
      const r = this.receipts.find((x) => x.id === body.receiptId && x.owner === account);
      if (!r || r.status !== "free" || r.product !== e.product || r.units < e.units)
        return { status: 422, error: `invalid: receipt ${body.receiptId} cannot be delivered` };
      let delivered = r;
      if (r.units > e.units) {
        r.status = "split";
        const next = Math.max(...this.receipts.map((x) => x.id)) + 1;
        delivered = { ...r, id: next, units: e.units, status: "encumbered", parent: r.id };
        this.receipts.push(delivered, { ...r, id: next + 1, units: r.units - e.units, status: "free", parent: r.id });
      } else r.status = "encumbered";
      e.receiptId = delivered.id;
      e.state = "goods_in_transit";
    } else {
      if (e.buyer !== account) return { status: 403, error: "forbidden" };
      if (action === "accept") {
        if (e.state !== "inspected") return { status: 409, error: "wrong state" };
        e.state = "released";
      } else {
        if (e.state !== "goods_in_transit" && e.state !== "inspected") return { status: 409, error: "wrong state" };
        if (!/^[\p{L}\p{N} .,:;()/'&+_-]{1,80}$/u.test((body.reason ?? "").trim())) return { status: 422, error: "invalid reason" };
        e.state = "disputed";
      }
    }
    return { status: 200, escrow: e };
  }

  /** Operator endpoints (server/internal/api/admin.go and delivery.go). */
  /** Simulated market maker state on the operator desk (server/internal/marketmaker). */
  readonly mm = {
    settings: { enabled: true, flow: true, spreadBps: 40, levels: 3, sizeLots: 5, volPct: 100, maxPosLots: 200, paused: [] as string[] },
    accounts: ["mm-sim-maker", "mm-sim-flow"],
    flowTrades: 1284,
    lastTick: "2026-12-04T11:59:55Z",
  };
  readonly mmBooks = [
    { symbol: "FX-WHT-SPOT", product: "WHT", fairCents: 23_050, positionLots: 12 },
    { symbol: "FX-WHT-H27", product: "WHT", fairCents: 23_400, positionLots: -4 },
    { symbol: "FX-CRN-SPOT", product: "CRN", fairCents: 18_975, positionLots: 0 },
    { symbol: "FX-KCA-SPOT", product: "KCA", fairCents: 851_000, positionLots: 3 },
  ];
  readonly mmUpdates: unknown[] = [];
  /** Months the contract wizard offers (beyond the standing listing), and what it listed. */
  readonly wizardMonths = [
    { symbol: "FX-WHT-H28", month: "2028-03", lastTradingDay: "2028-03-14" },
    { symbol: "FX-WHT-K28", month: "2028-05", lastTradingDay: "2028-05-12" },
    { symbol: "FX-WHT-Z28", month: "2028-12", lastTradingDay: "2028-12-14" },
  ];
  readonly listed: { symbol: string; openingCents: number }[] = [];

  async handleAdmin(route: Route, operator: string | null, bearer: string): Promise<boolean> {
    const req = route.request();
    const url = new URL(req.url());
    const json = (status: number, body: unknown) =>
      route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify(body) });
    if (!operator) {
      await json(bearer ? 403 : 401, { mode: "simulation", error: bearer ? "admin only" : "missing token" });
      return true;
    }
    const body = JSON.parse(req.postData() || "{}");
    const cw = /^\/api\/v1\/admin\/contracts\/([A-Z0-9]+)$/.exec(url.pathname);
    if (cw) {
      const code = cw[1]!;
      const listed = this.instruments.filter((i) => i.product === code).map((i) => i.symbol).sort();
      const spotOnly = code === "DTE" || code === "H2O";
      const spot = this.bySymbol.get(`FX-${code}-SPOT`);
      const listable = spotOnly
        ? []
        : this.wizardMonths.filter((m) => m.symbol.startsWith(`FX-${code}-`) && !listed.includes(m.symbol));
      await json(200, {
        mode: "simulation",
        data: {
          product: code,
          name: code === "WHT" ? "Milling wheat" : code === "DTE" ? "Medjool dates" : code,
          size: 50,
          unit: "t",
          tickCents: 25,
          tickValueCents: 1250,
          limitCents: 2500,
          match: "fifo",
          settlement: spotOnly ? "Spot only, T+2 physical" : "Physical, warehouse receipt",
          listed,
          listable: listable.map((m) => ({ ...m, suggestedCents: spot?.settlementCents ?? 23_000 })),
        },
      });
      return true;
    }
    if (url.pathname === "/api/v1/admin/contracts" && req.method() === "POST") {
      const m = this.wizardMonths.find((x) => x.symbol === body.symbol);
      if (!m) return json(422, { mode: "simulation", error: "this month cannot be listed" }).then(() => true);
      if (this.bySymbol.has(m.symbol)) return json(409, { mode: "simulation", error: "already listed" }).then(() => true);
      const spot = this.bySymbol.get(m.symbol.replace(/-[A-Z]\d\d$/, "-SPOT"))!;
      const inst = { ...spot, symbol: m.symbol, month: m.month, lastTradingDay: m.lastTradingDay, settlementCents: body.openingCents, lastCents: undefined, bidCents: undefined, askCents: undefined };
      this.instruments.push(inst);
      this.bySymbol.set(inst.symbol, inst);
      this.listed.push({ symbol: m.symbol, openingCents: body.openingCents });
      await json(200, { mode: "simulation", data: { ...m, suggestedCents: spot.settlementCents } });
      return true;
    }
    if (url.pathname === "/api/v1/admin/market-maker") {
      if (req.method() === "PUT") {
        const sp = body.spreadBps;
        if (!Number.isInteger(sp) || sp < 2 || sp > 2000) return json(422, { mode: "simulation", error: "spreadBps must be 2-2000" }).then(() => true);
        this.mm.settings = body;
        this.mmUpdates.push(body);
      }
      const books = this.mm.settings.enabled
        ? this.mmBooks.map((b) => ({ ...b, quoting: !this.mm.settings.paused.includes(b.product), orders: this.mm.settings.paused.includes(b.product) ? 0 : 6 }))
        : this.mmBooks.map((b) => ({ ...b, quoting: false, orders: 0 }));
      await json(200, { mode: "simulation", data: { ...this.mm, books } });
      return true;
    }
    const brk = /^\/api\/v1\/admin\/instruments\/([^/]+)\/(halt|resume)$/.exec(url.pathname);
    if (brk) {
      const i = this.bySymbol.get(decodeURIComponent(brk[1]!));
      if (!i) return json(404, { mode: "simulation", error: "unknown instrument" }).then(() => true);
      if (brk[2] === "halt") {
        i.status = "halted";
        this.haltLog.push(`${i.symbol}: ${body.reason}`);
      } else i.status = "open";
      await json(200, { mode: "simulation", data: { symbol: i.symbol, status: i.status } });
      return true;
    }
    if (url.pathname === "/api/v1/admin/deal-escrows") {
      await json(200, { mode: "simulation", data: this.dealEscrows });
      return true;
    }
    if (url.pathname === "/api/v1/admin/escrows") {
      const st = url.searchParams.get("state") ?? "";
      const list = this.escrows.filter((e) => !st || e.state === st).sort((a, b) => a.deadline.localeCompare(b.deadline) || a.id.localeCompare(b.id));
      await json(200, { mode: "simulation", data: list });
      return true;
    }
    const act = /^\/api\/v1\/admin\/escrows\/([^/]+)\/(inspect|resolve)$/.exec(url.pathname);
    if (act) {
      const e = this.escrows.find((x) => x.id === decodeURIComponent(act[1]!));
      if (!e) return json(404, { mode: "simulation", error: "escrow not found" }).then(() => true);
      if (act[2] === "inspect") {
        if (e.state !== "goods_in_transit") return json(409, { mode: "simulation", error: "wrong state" }).then(() => true);
        if (!/^[0-9a-f]{64}$/.test(body.reportSha256 ?? "")) return json(422, { mode: "simulation", error: "invalid: reportSha256" }).then(() => true);
        e.state = body.passed ? "inspected" : "disputed";
      } else {
        if (e.state !== "disputed") return json(409, { mode: "simulation", error: "wrong state" }).then(() => true);
        if (body.outcome === "release" && !e.receiptId)
          return json(409, { mode: "simulation", error: "nothing was delivered; only a refund is possible" }).then(() => true);
        e.state = body.outcome === "release" ? "released" : "refunded";
      }
      await json(200, { mode: "simulation", data: e });
      return true;
    }
    if (url.pathname === "/api/v1/admin/waitlist" && req.method() === "GET") {
      const signups = [...this.waitlist].reverse();
      const count = (k: "country" | "role") => signups.reduce<Record<string, number>>((m, x) => ((m[x[k]] = (m[x[k]] ?? 0) + 1), m), {});
      await json(200, { mode: "simulation", data: { total: signups.length, byCountry: count("country"), byRole: count("role"), signups } });
      return true;
    }
    const wd = /^\/api\/v1\/admin\/waitlist\/(\d+)$/.exec(url.pathname);
    if (wd && req.method() === "DELETE") {
      const i = this.waitlist.findIndex((x) => x.id === Number(wd[1]));
      if (i < 0) return json(404, { mode: "simulation", error: "sign-up not found" }).then(() => true);
      this.waitlist.splice(i, 1);
      await json(200, { mode: "simulation", data: { deleted: Number(wd[1]) } });
      return true;
    }
    if (url.pathname === "/api/v1/admin/kyc" && req.method() === "GET") {
      const st = url.searchParams.get("status") ?? "";
      const list = [...this.profiles.values()].filter((p) => !st || p.status === st).sort((a, b) => (a.submittedMs ?? 0) - (b.submittedMs ?? 0) || a.account.localeCompare(b.account));
      await json(200, { mode: "simulation", data: list });
      return true;
    }
    const kd = /^\/api\/v1\/admin\/kyc\/([^/]+)\/decide$/.exec(url.pathname);
    if (kd) {
      const p = this.profiles.get(decodeURIComponent(kd[1]!));
      if (!p) return json(404, { mode: "simulation", error: "profile not found" }).then(() => true);
      if (p.status !== "submitted") return json(409, { mode: "simulation", error: "the profile is not waiting for review" }).then(() => true);
      const note = String(body.note ?? "").trim();
      if ((body.decision === "reject" && !note) || (note && !NOTE_RE.test(note)))
        return json(422, { mode: "simulation", error: "invalid profile: a rejection needs a note telling the participant what to fix" }).then(() => true);
      Object.assign(p, { status: body.decision === "approve" ? "approved" : "rejected", decidedMs: FIXED_NOW.getTime(), decidedBy: "ops", note });
      await json(200, { mode: "simulation", data: p });
      return true;
    }
    if (url.pathname === "/api/v1/admin/alerts" && req.method() === "GET") {
      const st = url.searchParams.get("status") ?? "";
      const list = this.alerts
        .filter((a) => !st || (st === "closed" ? a.status !== "open" : a.status === st))
        .sort((a, b) => b.timeMs - a.timeMs || b.id - a.id);
      await json(200, { mode: "simulation", data: list });
      return true;
    }
    const ar = /^\/api\/v1\/admin\/alerts\/(\d+)\/review$/.exec(url.pathname);
    if (ar) {
      const a = this.alerts.find((x) => x.id === Number(ar[1]));
      if (!a) return json(404, { mode: "simulation", error: "alert not found" }).then(() => true);
      if (a.status !== "open") return json(409, { mode: "simulation", error: "the alert has already been reviewed" }).then(() => true);
      if (!NOTE_RE.test(String(body.note ?? ""))) return json(422, { mode: "simulation", error: "invalid request: note" }).then(() => true);
      Object.assign(a, { status: body.outcome, closedBy: "ops", closedMs: FIXED_NOW.getTime(), note: body.note });
      await json(200, { mode: "simulation", data: a });
      return true;
    }
    if (url.pathname === "/api/v1/admin/receipts") {
      const id = Math.max(0, ...this.receipts.map((r) => r.id)) + 1;
      const r: Receipt = { id, ...body, status: "free" };
      this.receipts.push(r);
      await json(200, { mode: "simulation", data: r });
      return true;
    }
    return false;
  }

  /** REST handlers for the trading endpoints; returns false when the route is not one of them. */
  async handle(route: Route, account: string | null): Promise<boolean> {
    const req = route.request();
    const url = new URL(req.url());
    const method = req.method();
    const json = (status: number, body: unknown) =>
      route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify(body) });
    const unauthorized = () => json(401, { mode: "simulation", error: "invalid token" });
    if (url.pathname === "/api/v1/fees" && method === "GET") {
      await json(200, { mode: "simulation", data: this.fees });
      return true;
    }
    if (url.pathname === "/api/v1/profile/consent" && (method === "GET" || method === "PUT")) {
      if (!account) return unauthorized().then(() => true);
      if (method === "PUT") {
        const b = JSON.parse(req.postData() || "{}") as { shareWithBuyers?: boolean; contactByPartners?: boolean };
        if (typeof b.shareWithBuyers !== "boolean" || typeof b.contactByPartners !== "boolean")
          return json(400, { mode: "simulation", error: "send both shareWithBuyers and contactByPartners" }).then(() => true);
        this.consents.set(account, { shareWithBuyers: b.shareWithBuyers, contactByPartners: b.contactByPartners, updatedMs: FIXED_NOW.getTime() });
      }
      await json(200, { mode: "simulation", data: this.consents.get(account) ?? { shareWithBuyers: false, contactByPartners: false } });
      return true;
    }
    if (url.pathname === "/api/v1/waitlist" && method === "POST") {
      const b = JSON.parse(req.postData() || "{}") as { email?: string; name?: string; country?: string; role?: string; produce?: string; consent?: boolean; website?: string };
      this.waitlistPosts.push(b);
      if (!b.website) {
        if (!b.consent) return json(422, { mode: "simulation", error: "invalid sign-up: tick the box to be emailed when FarmExc opens" }).then(() => true);
        if (!this.waitlist.some((x) => x.email === b.email)) {
          const id = Math.max(0, ...this.waitlist.map((x) => x.id)) + 1;
          this.waitlist.push({ id, email: b.email!, name: b.name!, country: b.country!, role: b.role!, produce: b.produce ?? "", createdMs: Date.UTC(2026, 11, 7, 10, id) });
        }
      }
      await json(202, { mode: "simulation", data: { status: "on the list" } });
      return true;
    }
    if (url.pathname === "/api/v1/orders/preview" && method === "POST") {
      if (!account) return unauthorized().then(() => true);
      await json(200, { mode: "simulation", data: this.preview(account, JSON.parse(req.postData() ?? "{}")) });
      return true;
    }
    if (url.pathname === "/api/v1/orders" && method === "GET") {
      if (!account) return unauthorized().then(() => true);
      await json(200, { mode: "simulation", data: this.open(account) });
      return true;
    }
    if (url.pathname === "/api/v1/orders" && method === "POST") {
      if (!account) return unauthorized().then(() => true);
      const r = this.place(account, JSON.parse(req.postData() ?? "{}"));
      await json(r.status, { mode: "simulation", data: { events: r.events } });
      return true;
    }
    const m = /^\/api\/v1\/orders\/([^/]+)\/(\d+)$/.exec(url.pathname);
    if (m && (method === "DELETE" || method === "PATCH")) {
      if (!account) return unauthorized().then(() => true);
      const sym = decodeURIComponent(m[1]!);
      const id = Number(m[2]);
      const body = method === "PATCH" ? (JSON.parse(req.postData() ?? "{}") as { priceCents: number; qty: number }) : null;
      const r = body ? this.amend(account, sym, id, body.priceCents, body.qty) : this.cancel(account, sym, id);
      await json(r.status, { mode: "simulation", data: { events: r.events } });
      return true;
    }
    if (url.pathname === "/api/v1/escrows" && method === "GET") {
      if (!account) return unauthorized().then(() => true);
      await json(200, { mode: "simulation", data: this.escrows.filter((e) => e.buyer === account || e.seller === account) });
      return true;
    }
    if (url.pathname === "/api/v1/receipts" && method === "GET") {
      if (!account) return unauthorized().then(() => true);
      await json(200, { mode: "simulation", data: this.receipts.filter((r) => r.owner === account) });
      return true;
    }
    if (url.pathname === "/api/v1/fills" && method === "GET") {
      if (!account) return unauthorized().then(() => true);
      const sym = url.searchParams.get("symbol");
      const limit = Number(url.searchParams.get("limit") ?? 100);
      const before = url.searchParams.get("before");
      const mine = this.fills.filter((f) => f.account === account && (!sym || f.symbol === sym)).reverse();
      const start = before ? mine.findIndex((f) => f.id === before) + 1 : 0;
      const page = mine.slice(start, start + limit);
      const more = start + limit < mine.length;
      await json(200, {
        mode: "simulation",
        data: { fills: page.map(({ account: _a, ...f }) => f), ...(more ? { next: page[page.length - 1]!.id } : {}) },
      });
      return true;
    }
    const ea = /^\/api\/v1\/escrows\/([^/]+)\/(ship|accept|dispute)$/.exec(url.pathname);
    if (ea && method === "POST") {
      if (!account) return unauthorized().then(() => true);
      const r = this.escrowAction(account, decodeURIComponent(ea[1]!), ea[2] as "ship" | "accept" | "dispute", JSON.parse(req.postData() || "{}"));
      await json(r.status, r.error ? { mode: "simulation", error: r.error } : { mode: "simulation", data: r.escrow });
      return true;
    }
    if (url.pathname === "/api/v1/profile" && (method === "GET" || method === "PUT")) {
      if (!account) return unauthorized().then(() => true);
      if (method === "GET") {
        const p = this.profiles.get(account) ?? { account, accountType: "", legalName: "", country: "", organisation: "", beneficialOwner: "", plan: "free", status: "none" };
        await json(200, { mode: "simulation", data: p });
        return true;
      }
      const b = JSON.parse(req.postData() ?? "{}") as Record<string, string>;
      const owner = b.beneficialOwner || b.legalName || "";
      if (!["farmer", "trader", "institution", "broker"].includes(b.accountType ?? "") || !NAME_RE.test(b.legalName ?? "") || !NAME_RE.test(owner))
        return json(422, { mode: "simulation", error: "invalid profile" }).then(() => true);
      const p: Profile = {
        account,
        accountType: b.accountType as Profile["accountType"],
        legalName: b.legalName!,
        country: b.country!,
        organisation: b.organisation ?? "",
        beneficialOwner: owner,
        plan: "free",
        status: "submitted",
        submittedMs: FIXED_NOW.getTime(),
      };
      this.profiles.set(account, p);
      await json(200, { mode: "simulation", data: p });
      return true;
    }
    if (url.pathname === "/api/v1/account" && method === "GET") {
      if (!account) return unauthorized().then(() => true);
      await json(200, { mode: "simulation", data: this.account(account) });
      return true;
    }
    return false;
  }
}

/** Wires a MockExchange into the page (REST via mockApi's router, WebSocket here). */
export async function routeStream(page: Page, ex: MockExchange) {
  await page.routeWebSocket(/\/api\/v1\/stream$/, (ws) => ex.attach(ws));
}

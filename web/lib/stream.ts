// Client for the farmexcd market-data WebSocket (ARCHITECTURE.md §7): one connection per page,
// channels with a snapshot followed by sequence-numbered deltas. A gap in a channel's sequence
// re-subscribes it (fresh snapshot); a dropped connection reconnects with back-off and
// re-subscribes everything. Messages not marked "mode":"simulation", or carrying non-integer
// amounts, are dropped and reported, never shown (D1, D3).

import { checkIntegers, type Level, type Trade } from "./api";

export type StreamStatus = "connecting" | "open" | "closed";
export type MessageKind = "snapshot" | "delta" | "event";
export type Handler = (kind: MessageKind, data: unknown) => void;

/** The part of the browser WebSocket the stream uses (a fake in unit tests). */
export interface SocketLike {
  readyState: number;
  send(data: string): void;
  close(): void;
  onopen: ((ev: unknown) => void) | null;
  onmessage: ((ev: { data: unknown }) => void) | null;
  onclose: ((ev: unknown) => void) | null;
  onerror: ((ev: unknown) => void) | null;
}

export interface StreamOptions {
  url?: string;
  makeSocket?: (url: string) => SocketLike;
  onStatus?: (s: StreamStatus) => void;
  onError?: (message: string) => void;
  /** Reconnect delays in ms; the last one repeats. */
  backoffMs?: number[];
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (t: unknown) => void;
}

interface Channel {
  handlers: Set<Handler>;
  /** Last applied sequence; null while waiting for a snapshot. */
  seq: number | null;
}

const OPEN = 1;

/** ws(s)://<this host>/api/v1/stream */
export function streamURL(loc: { protocol: string; host: string } = window.location): string {
  return `${loc.protocol === "https:" ? "wss" : "ws"}://${loc.host}/api/v1/stream`;
}

export class MarketStream {
  private socket: SocketLike | null = null;
  private channels = new Map<string, Channel>();
  private token: string | null = null;
  private attempt = 0;
  private timer: unknown = null;
  private closed = false;
  private status: StreamStatus = "closed";
  private readonly opts: Required<Omit<StreamOptions, "url" | "onStatus" | "onError">> &
    Pick<StreamOptions, "url" | "onStatus" | "onError">;

  constructor(opts: StreamOptions = {}) {
    this.opts = {
      makeSocket: (u) => new WebSocket(u) as unknown as SocketLike,
      backoffMs: [500, 1000, 2000, 5000, 10000],
      setTimer: (fn, ms) => setTimeout(fn, ms),
      clearTimer: (t) => clearTimeout(t as ReturnType<typeof setTimeout>),
      ...opts,
    };
  }

  /** Opens the connection (idempotent). */
  connect(): void {
    if (this.closed || this.socket) return;
    this.setStatus("connecting");
    let s: SocketLike;
    try {
      s = this.opts.makeSocket(this.opts.url ?? streamURL());
    } catch {
      this.scheduleReconnect();
      return;
    }
    this.socket = s;
    s.onopen = () => {
      if (this.socket !== s) return;
      this.attempt = 0;
      this.setStatus("open");
      if (this.token) this.send({ op: "auth", token: this.token });
      const names = [...this.channels.keys()];
      for (const c of this.channels.values()) c.seq = null;
      if (names.length) this.send({ op: "subscribe", channels: names });
    };
    s.onmessage = (ev) => {
      if (this.socket === s) this.receive(ev.data);
    };
    s.onclose = () => {
      if (this.socket !== s) return;
      this.socket = null;
      this.setStatus("closed");
      this.scheduleReconnect();
    };
    s.onerror = () => {
      /* onclose follows */
    };
  }

  /** Sets (or clears) the session token used for the private "orders" channel; reconnects if it changed. */
  setToken(token: string | null): void {
    if (token === this.token) return;
    const had = this.token !== null;
    this.token = token;
    if (!this.socket) return;
    if (had) {
      // The server binds a connection to one account: start a fresh connection.
      this.drop();
      this.connect();
    } else if (this.socket.readyState === OPEN && token) {
      this.send({ op: "auth", token });
      if (this.channels.has("orders")) this.resubscribe("orders");
    }
  }

  /** Adds a handler for a channel; returns a function that removes it. */
  subscribe(channel: string, handler: Handler): () => void {
    let c = this.channels.get(channel);
    if (!c) {
      c = { handlers: new Set(), seq: null };
      this.channels.set(channel, c);
      this.send({ op: "subscribe", channels: [channel] });
    }
    c.handlers.add(handler);
    this.connect();
    return () => {
      const cur = this.channels.get(channel);
      if (!cur) return;
      cur.handlers.delete(handler);
      if (cur.handlers.size === 0) {
        this.channels.delete(channel);
        this.send({ op: "unsubscribe", channels: [channel] });
      }
    };
  }

  /** Closes for good (page unmount). */
  close(): void {
    this.closed = true;
    if (this.timer !== null) this.opts.clearTimer(this.timer);
    this.timer = null;
    this.drop();
    this.setStatus("closed");
  }

  getStatus(): StreamStatus {
    return this.status;
  }

  private drop() {
    const s = this.socket;
    this.socket = null;
    if (s) {
      s.onopen = s.onmessage = s.onclose = s.onerror = null;
      try {
        s.close();
      } catch {
        /* already closed */
      }
    }
  }

  private setStatus(s: StreamStatus) {
    if (s === this.status) return;
    this.status = s;
    this.opts.onStatus?.(s);
  }

  private scheduleReconnect() {
    if (this.closed || this.timer !== null) return;
    const delays = this.opts.backoffMs;
    const ms = delays[Math.min(this.attempt, delays.length - 1)] ?? 1000;
    this.attempt++;
    this.timer = this.opts.setTimer(() => {
      this.timer = null;
      this.connect();
    }, ms);
  }

  private send(op: unknown) {
    const s = this.socket;
    if (s && s.readyState === OPEN) s.send(JSON.stringify(op));
  }

  private resubscribe(channel: string) {
    const c = this.channels.get(channel);
    if (!c) return;
    c.seq = null;
    this.send({ op: "unsubscribe", channels: [channel] });
    this.send({ op: "subscribe", channels: [channel] });
  }

  private receive(raw: unknown) {
    if (typeof raw !== "string") return;
    let m: { mode?: unknown; type?: unknown; channel?: unknown; seq?: unknown; data?: unknown; error?: unknown };
    try {
      m = JSON.parse(raw);
    } catch {
      return;
    }
    if (m.mode !== "simulation") {
      this.opts.onError?.("A market-data message was not marked as simulated; it was ignored.");
      return;
    }
    const name = typeof m.channel === "string" ? m.channel : "";
    if (m.type === "error") {
      this.opts.onError?.(typeof m.error === "string" ? m.error : "market-data error");
      return;
    }
    if (m.type !== "snapshot" && m.type !== "delta" && m.type !== "event") return;
    const c = this.channels.get(name);
    if (!c) return;
    try {
      checkIntegers(m.data);
    } catch {
      this.opts.onError?.("A market-data message had an invalid amount; it was ignored.");
      this.resubscribe(name);
      return;
    }
    const seq = typeof m.seq === "number" ? m.seq : 0;
    if (m.type === "snapshot") {
      c.seq = seq;
    } else if (m.type === "delta") {
      if (c.seq === null) return; // waiting for the snapshot after a resync
      if (seq !== c.seq + 1) {
        this.resubscribe(name);
        return;
      }
      c.seq = seq;
    }
    for (const h of [...c.handlers]) h(m.type, m.data);
  }
}

// --- reducers for channel data ---

/**
 * Applies l2 changes to one side of the book: a level with qty 0 is removed, others replace the
 * level at that price. Bids come back best (highest) first, asks best (lowest) first.
 */
export function applyLevels(levels: Level[], changes: Level[], side: "bids" | "asks"): Level[] {
  const m = new Map(levels.map((l) => [l.priceCents, l]));
  for (const c of changes) {
    if (c.qty <= 0) m.delete(c.priceCents);
    else m.set(c.priceCents, { priceCents: c.priceCents, qty: c.qty, orders: c.orders });
  }
  const out = [...m.values()];
  out.sort((a, b) => (side === "bids" ? b.priceCents - a.priceCents : a.priceCents - b.priceCents));
  return out;
}

/** Adds new prints to a tape kept newest first, without duplicates, at most `max` long. */
export function mergeTape(tape: Trade[], add: Trade[], max = 100): Trade[] {
  const seen = new Set(tape.map((t) => t.id));
  const fresh = add.filter((t) => !seen.has(t.id));
  if (!fresh.length) return tape;
  const out = [...fresh, ...tape];
  out.sort((a, b) => b.id - a.id);
  return out.slice(0, max);
}

import { describe, expect, it } from "vitest";
import type { Trade } from "./api";
import { MarketStream, applyLevels, mergeTape, streamURL, type SocketLike } from "./stream";

class FakeSocket implements SocketLike {
  readyState = 0;
  sent: unknown[] = [];
  closed = false;
  onopen: SocketLike["onopen"] = null;
  onmessage: SocketLike["onmessage"] = null;
  onclose: SocketLike["onclose"] = null;
  onerror: SocketLike["onerror"] = null;
  send(d: string) {
    this.sent.push(JSON.parse(d));
  }
  close() {
    this.closed = true;
  }
  open() {
    this.readyState = 1;
    this.onopen?.({});
  }
  msg(m: unknown) {
    this.onmessage?.({ data: JSON.stringify(m) });
  }
  drop() {
    this.readyState = 3;
    this.onclose?.({});
  }
}

function rig() {
  const sockets: FakeSocket[] = [];
  const timers: { fn: () => void; ms: number }[] = [];
  const errors: string[] = [];
  const statuses: string[] = [];
  const s = new MarketStream({
    url: "ws://x/api/v1/stream",
    makeSocket: () => {
      const k = new FakeSocket();
      sockets.push(k);
      return k;
    },
    setTimer: (fn, ms) => timers.push({ fn, ms }),
    clearTimer: () => {},
    onError: (m) => errors.push(m),
    onStatus: (st) => statuses.push(st),
  });
  return { s, sockets, timers, errors, statuses };
}

const sim = (m: object) => ({ mode: "simulation", ...m });

describe("MarketStream", () => {
  it("subscribes on open and delivers the snapshot then in-order deltas", () => {
    const { s, sockets, statuses } = rig();
    const got: [string, unknown][] = [];
    s.subscribe("l2:FX-WHT-H27", (k, d) => got.push([k, d]));
    const k = sockets[0]!;
    k.open();
    expect(k.sent).toEqual([{ op: "subscribe", channels: ["l2:FX-WHT-H27"] }]);
    expect(statuses).toEqual(["connecting", "open"]);
    k.msg(sim({ type: "snapshot", channel: "l2:FX-WHT-H27", seq: 10, data: { bids: [], asks: [] } }));
    k.msg(sim({ type: "delta", channel: "l2:FX-WHT-H27", seq: 11, data: { bids: [{ priceCents: 23000, qty: 1, orders: 1 }], asks: [] } }));
    k.msg(sim({ type: "delta", channel: "l3:OTHER", seq: 1, data: {} }));
    expect(got.map((g) => g[0])).toEqual(["snapshot", "delta"]);
  });

  it("re-subscribes on a sequence gap and ignores deltas until the new snapshot", () => {
    const { s, sockets } = rig();
    const got: number[] = [];
    s.subscribe("trades:X", (_k, d) => got.push((d as { n: number }).n));
    const k = sockets[0]!;
    k.open();
    k.msg(sim({ type: "snapshot", channel: "trades:X", seq: 3, data: { n: 0 } }));
    k.msg(sim({ type: "delta", channel: "trades:X", seq: 5, data: { n: 1 } })); // gap: 4 missing
    expect(k.sent.slice(1)).toEqual([
      { op: "unsubscribe", channels: ["trades:X"] },
      { op: "subscribe", channels: ["trades:X"] },
    ]);
    k.msg(sim({ type: "delta", channel: "trades:X", seq: 6, data: { n: 2 } })); // in flight, dropped
    k.msg(sim({ type: "snapshot", channel: "trades:X", seq: 9, data: { n: 3 } }));
    k.msg(sim({ type: "delta", channel: "trades:X", seq: 10, data: { n: 4 } }));
    expect(got).toEqual([0, 3, 4]);
  });

  it("drops messages that are not simulated or carry floats", () => {
    const { s, sockets, errors } = rig();
    const got: unknown[] = [];
    s.subscribe("l1:X", (_k, d) => got.push(d));
    const k = sockets[0]!;
    k.open();
    k.msg({ mode: "live", type: "snapshot", channel: "l1:X", seq: 1, data: {} });
    k.msg(sim({ type: "snapshot", channel: "l1:X", seq: 1, data: { bidCents: 1.5 } }));
    k.onmessage?.({ data: "not json" });
    k.msg(sim({ type: "error", channel: "l1:X", error: "unknown instrument" }));
    expect(got).toEqual([]);
    expect(errors).toHaveLength(3);
    expect(errors[0]).toMatch(/not marked as simulated/);
    expect(errors[2]).toBe("unknown instrument");
  });

  it("reconnects with back-off and re-subscribes everything, authenticating first", () => {
    const { s, sockets, timers } = rig();
    s.setToken("tok");
    s.subscribe("orders", () => {});
    s.subscribe("l1:X", () => {});
    sockets[0]!.open();
    expect(sockets[0]!.sent[0]).toEqual({ op: "auth", token: "tok" });
    sockets[0]!.drop();
    expect(timers.map((t) => t.ms)).toEqual([500]);
    timers[0]!.fn();
    sockets[1]!.drop();
    timers[1]!.fn();
    expect(timers.map((t) => t.ms)).toEqual([500, 1000]);
    const k = sockets[2]!;
    k.open();
    expect(k.sent).toEqual([{ op: "auth", token: "tok" }, { op: "subscribe", channels: ["orders", "l1:X"] }]);
    // A successful open resets the back-off.
    k.drop();
    expect(timers.at(-1)!.ms).toBe(500);
  });

  it("unsubscribes when the last handler leaves, and close stops reconnecting", () => {
    const { s, sockets, timers } = rig();
    const off1 = s.subscribe("l1:X", () => {});
    const off2 = s.subscribe("l1:X", () => {});
    const k = sockets[0]!;
    k.open();
    off1();
    expect(k.sent).toHaveLength(1);
    off2();
    expect(k.sent.at(-1)).toEqual({ op: "unsubscribe", channels: ["l1:X"] });
    s.close();
    expect(k.closed).toBe(true);
    expect(timers).toHaveLength(0);
    s.connect();
    expect(sockets).toHaveLength(1);
  });

  it("a new token on an authenticated connection starts a fresh connection", () => {
    const { s, sockets } = rig();
    s.setToken("a");
    s.subscribe("orders", () => {});
    sockets[0]!.open();
    s.setToken("b");
    expect(sockets[0]!.closed).toBe(true);
    sockets[1]!.open();
    expect(sockets[1]!.sent[0]).toEqual({ op: "auth", token: "b" });
  });

  it("a first token on an open connection authenticates and re-subscribes orders", () => {
    const { s, sockets } = rig();
    s.subscribe("l1:X", () => {});
    sockets[0]!.open();
    s.setToken("a");
    expect(sockets).toHaveLength(1);
    expect(sockets[0]!.sent.slice(1)).toEqual([{ op: "auth", token: "a" }]);
  });

  it("builds the stream URL from the page", () => {
    expect(streamURL({ protocol: "https:", host: "www.farmexc.com" })).toBe("wss://www.farmexc.com/api/v1/stream");
    expect(streamURL({ protocol: "http:", host: "127.0.0.1:3100" })).toBe("ws://127.0.0.1:3100/api/v1/stream");
  });
});

describe("reducers", () => {
  it("applies depth changes and keeps each side sorted best first", () => {
    const bids = applyLevels([], [{ priceCents: 100, qty: 1, orders: 1 }, { priceCents: 102, qty: 2, orders: 1 }], "bids");
    expect(bids.map((l) => l.priceCents)).toEqual([102, 100]);
    const next = applyLevels(bids, [{ priceCents: 102, qty: 0, orders: 0 }, { priceCents: 101, qty: 5, orders: 2 }, { priceCents: 100, qty: 3, orders: 2 }], "bids");
    expect(next).toEqual([{ priceCents: 101, qty: 5, orders: 2 }, { priceCents: 100, qty: 3, orders: 2 }]);
    const asks = applyLevels([], [{ priceCents: 105, qty: 1, orders: 1 }, { priceCents: 103, qty: 1, orders: 1 }], "asks");
    expect(asks.map((l) => l.priceCents)).toEqual([103, 105]);
  });

  it("randomised: applying deltas equals rebuilding from the final state", () => {
    let seed = 42;
    const rnd = (n: number) => {
      seed = (seed * 1103515245 + 12345) % 2 ** 31;
      return seed % n;
    };
    for (let run = 0; run < 50; run++) {
      const truth = new Map<number, number>();
      let book: { priceCents: number; qty: number; orders: number }[] = [];
      for (let step = 0; step < 40; step++) {
        const changes = Array.from({ length: rnd(4) + 1 }, () => ({ priceCents: 100 + rnd(20), qty: rnd(3) === 0 ? 0 : rnd(50) + 1, orders: 1 }));
        // The server sends each price at most once per delta.
        const uniq = [...new Map(changes.map((c) => [c.priceCents, c])).values()];
        for (const c of uniq) {
          if (c.qty === 0) truth.delete(c.priceCents);
          else truth.set(c.priceCents, c.qty);
        }
        book = applyLevels(book, uniq, "asks");
      }
      const want = [...truth.entries()].sort((a, b) => a[0] - b[0]).map(([p, q]) => [p, q]);
      expect(book.map((l) => [l.priceCents, l.qty])).toEqual(want);
    }
  });

  it("merges the tape newest first without duplicates", () => {
    const tr = (id: number): Trade => ({ id, timeMs: id, priceCents: 100, qty: 1, aggressor: "buy" });
    const tape = mergeTape([], [tr(1), tr(2)]);
    expect(tape.map((t) => t.id)).toEqual([2, 1]);
    expect(mergeTape(tape, [tr(2)])).toBe(tape);
    expect(mergeTape(tape, [tr(3), tr(4)], 3).map((t) => t.id)).toEqual([4, 3, 2]);
  });
});

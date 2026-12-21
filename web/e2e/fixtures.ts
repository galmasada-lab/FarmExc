import type { Page, Route } from "@playwright/test";
import type { Instrument } from "../lib/api";
import { PRODUCTS } from "../lib/products";
import { handleAgdata } from "./agdata-mock";
import { BoardMock } from "./board-mock";
import { LandMock } from "./land-mock";
import { handleOfficial } from "./official-mock";
import { MockExchange, routeStream } from "./exchange";
import { LiquidityMock } from "./liquidity-mock";
import { ReportsMock } from "./reports-mock";
import { RescueMock } from "./rescue-mock";

/** Browser clock for screens that depend on the date (contract expiry), so baselines never drift. */
export const FIXED_NOW = new Date("2026-12-04T12:00:00Z");

// Simulated opening prices from server/internal/refdata (cents per unit).
const OPENING: Record<string, number> = {
  WHT: 23_000,
  CRN: 19_000,
  SOY: 40_000,
  RCE: 32_000,
  BRL: 20_000,
  CNL: 48_000,
  KCA: 850_000,
  CCO: 700_000,
  SGR: 42_000,
  CTN: 150_000,
  OLV: 600_000,
  DTE: 500_000,
  OJC: 450_000,
  LCT: 480_000,
  FCT: 650_000,
  LHG: 210_000,
  MLK: 45_000,
  URE: 40_000,
  POT: 35_000,
  H2O: 150_000,
  RFR: 350_000,
};

const MONTH_CODES = "FGHJKMNQUVXZ";
const SPOT_ONLY = new Set(["DTE", "H2O"]);
const GRAIN_SOFT_MONTHS = [3, 5, 7, 9, 12];
const LIVESTOCK_MONTHS = [2, 4, 6, 8, 10, 12];

// Change of the front month versus settlement, in basis points, per product: covers every heat level.
const MOVES = [120, -40, 310, 0, -150, 60, -420, 18, 95, -260, 33, null, -10, 210, -75, 140, -330, 45, 0, -120, 500];

function months(group: string): number[] {
  if (group === "inputs") return [12, 1, 2, 3, 4, 5];
  if (group === "livestock") return LIVESTOCK_MONTHS;
  return GRAIN_SOFT_MONTHS;
}

function onGrid(cents: number, tick: number) {
  return Math.round(cents / tick) * tick;
}

/** A deterministic instrument list in the shape farmexcd returns (spot + up to 4 futures months per product). */
export function fixtureInstruments(): Instrument[] {
  const out: Instrument[] = [];
  PRODUCTS.forEach((p, idx) => {
    const base = OPENING[p.code]!;
    const common = {
      product: p.code,
      name: p.name,
      group: p.group,
      size: Number.parseInt(p.size, 10),
      unit: p.unit,
      tickCents: p.tickCents,
      limitCents: p.dailyLimitCents,
      match: p.match === "FIFO" ? "fifo" : "pro-rata",
      settlement: p.settlement,
      status: "open",
    };
    const spread = onGrid(Math.trunc(base / 2000), p.tickCents) || p.tickCents;
    out.push({
      ...common,
      symbol: `FX-${p.code}-SPOT`,
      settlementCents: base,
      bidCents: base - spread,
      askCents: base + spread,
    });
    if (SPOT_ONLY.has(p.code)) {
      const move = MOVES[idx];
      if (move !== null && move !== undefined)
        out[out.length - 1]!.lastCents = onGrid(base + Math.trunc((base * move) / 10_000), p.tickCents);
      return;
    }
    // Futures from Dec 2026 on, the product's listed months, four contracts.
    const list: { y: number; m: number }[] = [];
    for (let y = 2026, m = 12; list.length < 4; m++) {
      if (m > 12) {
        m = 1;
        y++;
      }
      if (months(p.group).includes(m)) list.push({ y, m });
    }
    list.forEach(({ y, m }, k) => {
      const settle = onGrid(base + Math.trunc((base * (k * 40)) / 10_000), p.tickCents);
      const move = k === 0 ? MOVES[idx] : k === 1 ? 50 : null;
      const inst: Instrument = {
        ...common,
        symbol: `FX-${p.code}-${MONTH_CODES[m - 1]}${String(y).slice(2)}`,
        month: `${y}-${String(m).padStart(2, "0")}`,
        lastTradingDay: `${y}-${String(m).padStart(2, "0")}-14`,
        settlementCents: settle,
      };
      if (move !== null && move !== undefined) {
        const last = onGrid(settle + Math.trunc((settle * move) / 10_000), p.tickCents);
        inst.lastCents = last;
        inst.bidCents = last - p.tickCents;
        inst.askCents = last + p.tickCents;
      }
      if (p.code === "CCO" && k === 0) inst.status = "halted";
      out.push(inst);
    });
  });
  return out.sort((a, b) => a.symbol.localeCompare(b.symbol));
}

const json = (route: Route, status: number, body: unknown) =>
  route.fulfill({
    status,
    contentType: "application/json",
    headers: { "X-FarmExc-Mode": "simulation" },
    body: JSON.stringify(body),
  });

export interface MockOptions {
  instruments?: Instrument[] | "down" | "not-simulation";
  sessionStatus?: number;
  /** Accounts that already have a password (account → password), for sign-in tests. */
  passwords?: Record<string, string>;
  /** Start signed in as this paper account (session in localStorage, known to the mock). */
  signedIn?: string;
}

export const sessionFor = (account: string) => ({
  token: `tok-${account}`,
  account,
  role: "trader",
  expires: "2026-12-05T00:00:00Z",
});

/** The liquidity mock behind a page's MockExchange (fixtures for the G6 panel). */
export const liquidityOf = new WeakMap<MockExchange, LiquidityMock>();
/** The reports mock behind a page's MockExchange (G3 verified, G4 settlements, G5 stocks). */
export const reportsOf = new WeakMap<MockExchange, ReportsMock>();
/** The rescue mock behind a page's MockExchange (offers, standing orders and shipments). */
export const rescueOf = new WeakMap<MockExchange, RescueMock>();
/** The offer board mock behind a page's MockExchange. */
export const boardOf = new WeakMap<MockExchange, BoardMock>();
export const landOf = new WeakMap<MockExchange, LandMock>();

/**
 * Answers /api/v1/* in the browser with fixed data (the static test server has no farmexcd), and
 * freezes the clock. The live suite (e2e/live/) runs the same screens against a real farmexcd.
 */
export async function mockApi(page: Page, opts: MockOptions = {}): Promise<MockExchange> {
  await page.clock.setFixedTime(FIXED_NOW);
  const instruments = opts.instruments ?? fixtureInstruments();
  const accounts = new Set<string>();
  const exchange = new MockExchange(Array.isArray(instruments) ? instruments : fixtureInstruments());
  const rescue = new RescueMock(FIXED_NOW.getTime());
  rescueOf.set(exchange, rescue);
  const board = new BoardMock();
  boardOf.set(exchange, board);
  const land = new LandMock();
  landOf.set(exchange, land);
  const liquidity = new LiquidityMock();
  liquidityOf.set(exchange, liquidity);
  const reports = new ReportsMock(exchange.profiles);
  reportsOf.set(exchange, reports);
  await routeStream(page, exchange);
  if (opts.signedIn) {
    accounts.add(opts.signedIn);
    await page.addInitScript((s) => {
      try {
        localStorage.setItem("farmexc-session", s);
      } catch {}
    }, JSON.stringify(sessionFor(opts.signedIn)));
  }
  const passwords = new Map<string, string>(Object.entries(opts.passwords ?? {}));
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname === "/api/v1/instruments" && method === "GET") {
      if (instruments === "down") return route.fulfill({ status: 502, body: "Bad gateway" });
      if (instruments === "not-simulation") return json(route, 200, { mode: "live", data: [] });
      return json(route, 200, { mode: "simulation", data: instruments });
    }
    if (url.pathname === "/api/v1/session" && method === "POST") {
      if (opts.sessionStatus && opts.sessionStatus >= 500)
        return route.fulfill({ status: opts.sessionStatus, body: "down" });
      const { account, password, create } = JSON.parse(route.request().postData() ?? "{}") as {
        account: string;
        password?: string;
        create?: boolean;
      };
      // Like the server: a password is required; create registers it, sign-in checks it.
      if (!password) return json(route, 400, { mode: "simulation", error: "password is required" });
      if (create) {
        if (passwords.has(account))
          return json(route, 409, {
            mode: "simulation",
            error: "this account name is taken; sign in instead, or choose another name",
          });
        passwords.set(account, password);
      } else if (passwords.get(account) !== password) {
        return json(route, 401, { mode: "simulation", error: "wrong account name or password" });
      }
      accounts.add(account);
      return json(route, 200, {
        mode: "simulation",
        data: {
          token: `tok-${account}`,
          account,
          role: "trader",
          expires: "2026-12-05T00:00:00Z",
        },
      });
    }
    if (await handleAgdata(route, url)) return;
    if (await handleOfficial(route, url)) return;
    if (url.pathname === "/api/v1/farmer/orgs") {
      const orgs =
        url.searchParams.get("country") === "BD"
          ? [{ orgName: "Bogura Potato Growers Cooperative", code: "bgpc2345", link: "https://farmexc.com/farmers/?i=bgpc2345", joined: 12 }]
          : [];
      return json(route, 200, { mode: "simulation", data: orgs });
    }
    const bearer = route.request().headers()["authorization"]?.replace("Bearer ", "") ?? "";
    const who = bearer.replace(/^tok-/, "");
    if (await board.handle(route, url, method, accounts.has(who) ? who : null)) return;
    if (await land.handle(route, url, method, accounts.has(who) ? who : null)) return;
    if (await rescue.handle(route, url, method, accounts.has(who) ? who : null)) return;
    if (await liquidity.handle(route, url, method, exchange.operators.has(bearer), bearer)) return;
    if (await reports.handle(route, url, method, accounts.has(who) ? who : null)) return;
    if (await rescue.handleAdmin(route, url, method, exchange.operators.has(bearer))) return;
    if (url.pathname.startsWith("/api/v1/admin/sanctions") && exchange.operators.has(bearer)) {
      // Sanctions desk: lists loaded, nothing waiting (the rules are tested in Go, package sanctions).
      if (url.pathname === "/api/v1/admin/sanctions")
        return json(route, 200, {
          mode: "simulation",
          data: {
            live: true,
            lists: [
              { list: "un", source: "", fetchedMs: FIXED_NOW.getTime() - 3_600_000, sha256: "0".repeat(64), entries: 1003 },
              { list: "eu", source: "", fetchedMs: FIXED_NOW.getTime() - 3_600_000, sha256: "0".repeat(64), entries: 5512 },
              { list: "ofac", source: "", fetchedMs: FIXED_NOW.getTime() - 3_600_000, sha256: "0".repeat(64), entries: 17890 },
            ],
            sources: {},
          },
        });
      if (url.pathname === "/api/v1/admin/sanctions/screenings") return json(route, 200, { mode: "simulation", data: [] });
    }
    if (url.pathname.startsWith("/api/v1/admin/")) {
      if (await exchange.handleAdmin(route, exchange.operators.has(bearer) ? bearer : null, bearer)) return;
    }
    const tok = bearer.replace(/^tok-/, "");
    if (await exchange.handle(route, accounts.has(tok) ? tok : null)) return;
    return json(route, 404, { mode: "simulation", error: "not found" });
  });
  return exchange;
}

/** A token shaped like the server's operator JWT (`farmexcd admin-token`); the mock accepts it once registered. */
export function operatorToken(name = "ops", expSec = FIXED_NOW.getTime() / 1000 + 12 * 3600, role = "admin"): string {
  const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url");
  return `${b64({ alg: "HS256", typ: "JWT" })}.${b64({ sub: name, role, exp: expSec, mode: "simulation" })}.c2lnbmF0dXJl`;
}

/** Signs the page in as an operator: the token is in sessionStorage and known to the mock. */
export async function signInOperator(page: Page, ex: MockExchange, name = "ops") {
  const tok = operatorToken(name);
  ex.operators.add(tok);
  await page.addInitScript((t) => {
    try {
      sessionStorage.setItem("farmexc-operator", t);
    } catch {}
  }, tok);
  return tok;
}

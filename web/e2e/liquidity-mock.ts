import type { Route } from "@playwright/test";
import type { BookMode, BookStatus, LiquidityRow } from "../lib/liquidity";
import { PRODUCTS } from "../lib/products";

// Fixed simulated answers for the liquidity dashboard and markets status
// (server/internal/api/liquidity.go). Wheat is live; the rest are building.

const ok = (route: Route, status: number, data: unknown) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", error }) });

const SINCE = Date.UTC(2026, 11, 1);

export class LiquidityMock {
  rows: LiquidityRow[] = PRODUCTS.map((p, i) => {
    const live = p.code === "WHT";
    return {
      product: p.code,
      name: p.name,
      deals: live ? 12 : i % 3,
      dealQty: live ? 40 : i % 3,
      mmSharePct: live ? 61 : 100 - (i % 3) * 10,
      traders: live ? 6 : i % 2,
      participants: live ? 7 : i % 4,
      orders: live ? 31 : i % 5,
      fillRatePermille: live ? 742 : i % 5 ? 500 : -1,
      medianSpreadBps: live ? 18 : i % 5 ? 120 : -1,
      medianMatchSecs: live ? 95 : i % 5 ? 5400 : -1,
      flowSinceMs: SINCE,
      state: live ? "live" : "building",
      mode: "auto",
      effective: live ? "live" : "building",
      sinceMs: SINCE,
      reason: live ? "7 participants and 12 deals in 7 days" : undefined,
    };
  });
  modes: { product: string; mode: BookMode; reason: string }[] = [];

  status(): BookStatus[] {
    return this.rows.map((r) => ({ product: r.product, name: r.name, state: r.effective, sinceMs: r.sinceMs }));
  }

  /** Handles /api/v1/markets/status and /api/v1/admin/liquidity*; operator is null for non-operators. */
  async handle(route: Route, url: URL, method: string, operator: boolean, bearer: string): Promise<boolean> {
    if (url.pathname === "/api/v1/markets/status" && method === "GET") {
      await ok(route, 200, this.status());
      return true;
    }
    if (!url.pathname.startsWith("/api/v1/admin/liquidity")) return false;
    if (!operator) {
      await err(route, bearer ? 403 : 401, bearer ? "admin only" : "missing token");
      return true;
    }
    if (url.pathname === "/api/v1/admin/liquidity" && method === "GET") {
      await ok(route, 200, this.rows);
      return true;
    }
    if (url.pathname === "/api/v1/admin/liquidity/evaluate" && method === "POST") {
      await ok(route, 200, this.rows);
      return true;
    }
    const m = /^\/api\/v1\/admin\/liquidity\/([A-Z]+)\/mode$/.exec(url.pathname);
    if (m && method === "POST") {
      const row = this.rows.find((r) => r.product === m[1]);
      if (!row) {
        await err(route, 404, "unknown product");
        return true;
      }
      const body = JSON.parse(route.request().postData() ?? "{}") as { mode: BookMode; reason: string };
      if (!body.reason?.trim()) {
        await err(route, 422, "invalid request: give a reason (one line, at most 200 characters)");
        return true;
      }
      this.modes.push({ product: row.product, mode: body.mode, reason: body.reason });
      row.mode = body.mode;
      row.effective = body.mode === "open" ? "live" : body.mode === "closed" ? "building" : row.state;
      await ok(route, 200, { product: row.product, name: row.name, state: row.effective, sinceMs: row.sinceMs });
      return true;
    }
    return false;
  }
}

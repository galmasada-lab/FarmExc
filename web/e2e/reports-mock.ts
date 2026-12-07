import type { Route } from "@playwright/test";
import type { Profile } from "../lib/compliance";
import type { SettlementDay, StockReport } from "../lib/reports";

// Fixed simulated answers for G4 settlement prices, the G5 stock report and the G3 verified lookup
// (server/internal/api/reports.go). Verified reads the mock exchange's participant profiles.

const ok = (route: Route, status: number, data: unknown) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", error }) });

const METHOD =
  "At the daily close FarmExc settles every contract at its last traded price of the session. A contract that did not trade keeps its previous settlement price. Prices are simulated.";

export class ReportsMock {
  days: Record<string, SettlementDay["rows"]> = {
    "2026-12-04": [
      { symbol: "FX-KCA-MAR27", product: "KCA", productName: "Arabica coffee (green)", unit: "t", month: "2027-03", settlementCents: 412350, ts: "2026-12-04T17:00:00Z" },
      { symbol: "FX-WHT-MAR27", product: "WHT", productName: "Milling wheat", unit: "t", month: "2027-03", settlementCents: 23025, ts: "2026-12-04T17:00:00Z" },
      { symbol: "FX-WHT-SPOT", product: "WHT", productName: "Milling wheat", unit: "t", settlementCents: 22810, ts: "2026-12-04T17:00:00Z" },
    ],
    "2026-12-03": [
      { symbol: "FX-WHT-MAR27", product: "WHT", productName: "Milling wheat", unit: "t", month: "2027-03", settlementCents: 22950, ts: "2026-12-03T17:00:00Z" },
    ],
  };
  stocks: StockReport = {
    week: "2026-W49",
    asOf: "2026-12-04T12:00:00Z",
    simulated: true,
    rows: [
      { product: "KCA", productName: "Arabica coffee (green)", unit: "t", grade: "Grade 2", location: "Antwerp", receipts: 3, units: 1200, encumbered: 400 },
      { product: "WHT", productName: "Milling wheat", unit: "t", grade: "A", location: "Rotterdam", receipts: 4, units: 2500, encumbered: 0 },
      { product: "WHT", productName: "Milling wheat", unit: "t", grade: "B", location: "Hamburg", receipts: 1, units: 500, encumbered: 500 },
    ],
  };
  down = false;

  constructor(private profiles: Map<string, Profile>) {}

  async handle(route: Route, url: URL, method: string, account: string | null): Promise<boolean> {
    if (method !== "GET") return false;
    if (url.pathname === "/api/v1/settlements") {
      if (this.down) return err(route, 503, "reports unavailable").then(() => true);
      const dates = Object.keys(this.days).sort().reverse();
      const q = url.searchParams.get("date") ?? "";
      if (q && !/^\d{4}-\d{2}-\d{2}$/.test(q)) return err(route, 422, "invalid request: date").then(() => true);
      const date = q || dates[0] || "";
      await ok(route, 200, { date, dates, rows: this.days[date] ?? [], methodology: METHOD, simulated: true });
      return true;
    }
    if (url.pathname === "/api/v1/reports/stocks") {
      if (this.down) return err(route, 503, "reports unavailable").then(() => true);
      await ok(route, 200, this.stocks);
      return true;
    }
    if (url.pathname === "/api/v1/participants/verified") {
      if (!account) return err(route, 401, "missing token").then(() => true);
      const out: Record<string, string> = {};
      for (const a of (url.searchParams.get("accounts") ?? "").split(",")) {
        const p = this.profiles.get(a);
        if (p && p.status === "approved") out[a] = p.accountType;
      }
      await ok(route, 200, { verified: out });
      return true;
    }
    return false;
  }
}

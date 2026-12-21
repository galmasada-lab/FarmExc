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
  "At the daily close FarmExc settles every contract at the volume-weighted average price (VWAP) of the session, with published fallbacks. Prices are simulated.";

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
    if (url.pathname === "/api/v1/basis") {
      await ok(route, 200, {
        product: url.searchParams.get("product"),
        futures: "FX-WHT-H27",
        futuresCents: 23000,
        rows: [
          { country: "FR", market: "Rouen", source: "eu-agrifood", item: "Milling wheat", stage: "delivered port", period: "2026-12-15",
            freq: "W", localValue: 19200, currency: "EUR", unit: "t", cashCents: 24000, basisCents: 1000, futuresCents: 23000 },
          { country: "TW", source: "tw-moa", item: "Wheat", stage: "wholesale", period: "2026-12-18", freq: "D", localValue: 900,
            currency: "TWD", unit: "kg", cashCents: 21500, basisCents: -1500, futuresCents: 23000 },
        ],
        attributions: ["Euro foreign exchange reference rates, European Central Bank"],
        note: "Basis = official local cash price − FarmExc futures settlement.",
        simulated: true,
      });
      return true;
    }
    if (url.pathname === "/api/v1/rules") {
      await ok(route, 200, RULEBOOK);
      return true;
    }
    if (url.pathname === "/api/v1/options/puts") {
      const symbol = url.searchParams.get("symbol") ?? "";
      const f = 23000;
      const quotes = [80, 90, 100].map((pct) => {
        const k = Math.floor((f * pct) / 100 / 25) * 25;
        const prem = Math.max(25, Math.round((k - f * 0.8) / 4));
        return {
          symbol,
          expiry: "2027-06-14T12:00:00Z",
          futuresCents: f,
          strikeCents: k,
          premiumCents: prem,
          premiumPerContractCents: prem * 50,
          floorCents: k - prem,
          delta: -0.3,
          volPct: 25,
          moneynessPct: pct,
          daysToExpiry: 175,
        };
      });
      await ok(route, 200, { quotes, unit: "t", size: 50, simulated: true, note: "Quote only." });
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

const RULEBOOK = {
  products: [
    {
      product: "WHT",
      name: "Milling wheat",
      group: "Grains & Oilseeds",
      hours: "01:00–19:20 UTC",
      limitBps: 1100,
      positionLimits: {
        spotMonth: 600,
        oneMonth: 2000,
        allMonths: 3000,
        report: 50,
      },
      delivery: {
        grades: [
          {
            name: "No. 2 milling",
            adjustmentCents: 0,
            spec: "protein ≥ 11.5%",
          },
          {
            name: "No. 3 milling",
            adjustmentCents: -800,
            spec: "protein ≥ 10.5%",
          },
        ],
        points: [{ name: "Ashdod port", country: "IL", differentialCents: 0 }],
      },
      spreadFamily: ["CRN", "BRL"],
      optionVolPct: 25,
    },
    {
      product: "LHG",
      name: "Lean hogs",
      group: "Livestock & Dairy",
      hours: "13:30–18:05 UTC",
      limitBps: 700,
      positionLimits: {
        spotMonth: 300,
        oneMonth: 1000,
        allMonths: 1500,
        report: 25,
      },
      delivery: {
        grades: [{ name: "Lean carcass", adjustmentCents: 0, spec: "51–52% lean" }],
        points: null,
        note: "Cash settled: no delivery.",
      },
      spreadFamily: ["LCT", "FCT"],
      optionVolPct: 15,
    },
  ],
  holidays: [
    { date: "2026-12-25T00:00:00Z", name: "Christmas Day" },
    { date: "2026-12-28T00:00:00Z", name: "Boxing Day" },
  ],
  settlementMethodology:
    "FarmExc settles every contract once a day at the close, using the volume-weighted average price of the session first.",
  minVwapQty: 5,
  lastDayCloseUtc: "12:00",
  limitExpansionPct: 150,
  optionRatePct: 4,
  tradingHoursActive: true,
  simulated: true,
};

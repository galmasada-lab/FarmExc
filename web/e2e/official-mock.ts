import type { Route } from "@playwright/test";

// Mock of the official market data API (server/internal/marketintel, api/marketintel.go), shaped
// like the server's answers. Values are hundredths of the unit.

const COMMODITIES = [
  { id: "food_index", series: 6, latest: "2026-11-01", sources: 1 },
  { id: "maize", series: 3, latest: "2026-12-07", sources: 3 },
  { id: "wheat", series: 3, latest: "2026-12-07", sources: 2 },
];

const SERIES: Record<string, unknown[]> = {
  wheat: [
    { source: "eu-agrifood", country: "FR", market: "Rouen", commodity: "wheat", item: "Milling wheat", stage: "Rendu Port - Delivered", unit: "t", currency: "EUR", freq: "W",
      latest: { period: "2026-12-07", value: 23965 }, previous: { period: "2026-11-23", value: 24092 }, since: "2010-01-04", points: 812,
      attribution: "Source: European Commission, Agri-food Data Portal" },
    { source: "worldbank-pink", country: "WLD", commodity: "wheat", item: "Wheat, US HRW", stage: "world", unit: "mt", currency: "USD", freq: "M",
      latest: { period: "2026-11-01", value: 23510 }, previous: { period: "2026-10-01", value: 23125 }, since: "1960-01-01", points: 803,
      attribution: "Source: World Bank Commodity Price Data (The Pink Sheet)" },
    { source: "usda-nass", country: "US", commodity: "wheat", item: "Winter wheat", stage: "condition good+excellent", unit: "%", freq: "W",
      latest: { period: "2026-11-30", value: 4900 }, since: "2000-04-02", points: 610, attribution: "Source: USDA National Agricultural Statistics Service" },
  ],
  food_index: [
    { source: "fao-ffpi", country: "WLD", commodity: "food_index", item: "Food Price Index", stage: "index", unit: "2014-2016=100", freq: "M",
      latest: { period: "2026-11-01", value: 13200 }, previous: { period: "2026-10-01", value: 13370 }, since: "1990-01-01", points: 443,
      attribution: "Source: FAO. 2026. FAO Food Price Index. Rome" },
  ],
  maize: [],
};

const HISTORY = [
  { period: "2026-11-09", value: 22902 },
  { period: "2026-11-23", value: 24092 },
  { period: "2026-12-07", value: 23965 },
];

const SOURCES = {
  sources: [
    { id: "fao-ffpi", name: "FAO Food Price Index", provides: "monthly world food price indices", on: true, needs: "nothing", license: "FAO terms", attribution: "FAO", url: "https://www.fao.org/worldfoodsituation/foodpricesindex/en/" },
    { id: "agmarknet", name: "India Agmarknet (data.gov.in)", provides: "daily mandi prices", on: false, needs: "a free data.gov.in key", license: "GODL India", attribution: "Agmarknet", url: "https://data.gov.in" },
  ],
  sync: [{ source: "fao-ffpi", okMs: 1797598863000, triedMs: 1797598863000, rows: 30 }],
};

const ok = (route: Route, data: unknown) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error }) });

/** Answers /api/v1/official/*; false for any other path. */
export async function handleOfficial(route: Route, url: URL): Promise<boolean> {
  if (!url.pathname.startsWith("/api/v1/official/")) return false;
  switch (url.pathname) {
    case "/api/v1/official/commodities":
      return ok(route, COMMODITIES).then(() => true);
    case "/api/v1/official/sources":
      return ok(route, SOURCES).then(() => true);
    case "/api/v1/official/prices":
      return ok(route, SERIES[url.searchParams.get("commodity") ?? ""] ?? []).then(() => true);
    case "/api/v1/official/history":
      if (!url.searchParams.get("source") || !url.searchParams.get("unit")) return err(route, 400, "source, country, item and unit required").then(() => true);
      return ok(route, HISTORY).then(() => true);
  }
  return err(route, 404, "not found").then(() => true);
}

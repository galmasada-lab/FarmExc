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

// Every series of one source or one country (food index and country pages).
const FAO_ALL = [
  ...(SERIES.food_index as object[]),
  ...(
    [
      ["Cereals", "cereals", 11050, 11200],
      ["Oils", "vegetable_oil", 16940, 16100],
      ["Dairy", "milk", 14120, 14500],
      ["Meat", "meat", 12610, 12580],
      ["Sugar", "sugar", 9870, 10450],
    ] as const
  ).map(([n, c, v, p]) => ({
    source: "fao-ffpi", country: "WLD", commodity: c, item: `FAO ${n} Price Index`, stage: "index", unit: "2014-2016=100", freq: "M",
    latest: { period: "2026-11-01", value: v }, previous: { period: "2026-10-01", value: p }, since: "1990-01-01", points: 443,
    attribution: "Source: FAO. 2026. FAO Food Price Index. Rome",
  })),
];

const PINK = [
  { source: "worldbank-pink", country: "WLD", commodity: "rice", item: "Rice, Thai 5%", stage: "world", unit: "mt", currency: "USD", freq: "M",
    latest: { period: "2026-11-01", value: 41200 }, previous: { period: "2026-10-01", value: 40500 }, since: "1960-01-01", points: 803,
    attribution: "Source: World Bank Commodity Price Data (The Pink Sheet)" },
  { source: "worldbank-pink", country: "WLD", commodity: "fertilizer", item: "Urea", stage: "world", unit: "mt", currency: "USD", freq: "M",
    latest: { period: "2026-11-01", value: 38000 }, since: "1960-01-01", points: 803, attribution: "Source: World Bank Commodity Price Data (The Pink Sheet)" },
];

const WFP = [
  { source: "wfp", country: "BD", market: "Dhaka", commodity: "rice", item: "Rice (coarse)", stage: "Retail", unit: "KG", currency: "BDT", freq: "M",
    latest: { period: "2026-11-15", value: 5800 }, previous: { period: "2026-10-15", value: 5200 }, since: "1998-01-15", points: 300,
    attribution: "Source: World Food Programme (WFP) price data via HDX, CC BY-IGO" },
  { source: "wfp", country: "BD", market: "Bogura", commodity: "potatoes", item: "Potatoes (diamond)", stage: "Retail", unit: "KG", currency: "BDT", freq: "M",
    latest: { period: "2026-11-15", value: 2400 }, previous: { period: "2026-10-15", value: 3000 }, since: "2005-01-15", points: 200,
    attribution: "Source: World Food Programme (WFP) price data via HDX, CC BY-IGO" },
  { source: "wfp", country: "KE", market: "Nairobi", commodity: "maize", item: "Maize (white)", stage: "Wholesale", unit: "90 KG", currency: "KES", freq: "M",
    latest: { period: "2026-11-15", value: 420000 }, previous: { period: "2026-10-15", value: 410000 }, since: "2006-01-15", points: 240,
    attribution: "Source: World Food Programme (WFP) price data via HDX, CC BY-IGO" },
];

const COUNTRY_COVER = [
  { country: "WLD", series: 60, sources: ["fao-ffpi", "worldbank-pink"], latest: "2026-11-01" },
  { country: "BD", series: 2, sources: ["wfp"], latest: "2026-11-15" },
  { country: "KE", series: 1, sources: ["wfp"], latest: "2026-11-15" },
  { country: "FR", series: 1, sources: ["eu-agrifood"], latest: "2026-12-07" },
];

// Daily national prices (Taiwan wholesale markets, Malaysia PriceCatcher), joined to product pages by FAO code.
const DAILY = [
  { source: "tw-moa", country: "TW", market: "Taipei 1", commodity: "tomatoes", item: "番茄-牛番茄", stage: "wholesale", level: "wholesale", unit: "kg", kgPerUnit: 1, currency: "TWD", freq: "D",
    latest: { period: "2026-12-18", value: 2180 }, previous: { period: "2026-12-17", value: 2050 }, since: "2026-11-04", points: 40, fao: 388, name: "Tomatoes",
    attribution: "Source: Ministry of Agriculture, Taiwan (data.moa.gov.tw)" },
  { source: "tw-moa", country: "TW", market: "Taipei 2", commodity: "tomatoes", item: "番茄-黑柿", stage: "wholesale", level: "wholesale", unit: "kg", kgPerUnit: 1, currency: "TWD", freq: "D",
    latest: { period: "2026-12-18", value: 2880 }, since: "2026-11-04", points: 40, fao: 388, name: "Tomatoes", attribution: "Source: Ministry of Agriculture, Taiwan (data.moa.gov.tw)" },
  { source: "tw-moa", country: "TW", market: "Taipei 1", commodity: "vegetables", item: "甘藍-初秋", stage: "wholesale", level: "wholesale", unit: "kg", kgPerUnit: 1, currency: "TWD", freq: "D",
    latest: { period: "2026-12-18", value: 1540 }, since: "2026-11-04", points: 40, fao: 358, name: "Cabbages", attribution: "Source: Ministry of Agriculture, Taiwan (data.moa.gov.tw)" },
  { source: "my-pricecatcher", country: "MY", market: "National median", commodity: "tomatoes", item: "TOMATO", stage: "retail", level: "retail", unit: "kg", kgPerUnit: 1, currency: "MYR", freq: "D",
    latest: { period: "2026-12-17", value: 775 }, since: "2026-11-17", points: 30, fao: 388, name: "Tomatoes",
    attribution: "Source: PriceCatcher, Ministry of Domestic Trade and Cost of Living (KPDN), via data.gov.my" },
];

const DAILY_COVER = {
  countries: [
    { country: "TW", products: 2, series: 3, latest: "2026-12-18", sources: ["tw-moa"] },
    { country: "MY", products: 1, series: 1, latest: "2026-12-17", sources: ["my-pricecatcher"] },
  ],
  products: 2,
  series: 4,
};

function latestBy(q: URLSearchParams): unknown[] {
  const fao = Number(q.get("fao") ?? 0);
  const cc = (q.get("country") ?? "").toUpperCase();
  if (fao) return DAILY.filter((s) => s.fao === fao && (!cc || s.country === cc));
  if (q.get("freq") === "D") return DAILY.filter((s) => s.country === cc);
  const commodity = q.get("commodity");
  if (commodity) return SERIES[commodity] ?? [];
  const src = q.get("source");
  if (src === "fao-ffpi") return FAO_ALL;
  if (src === "worldbank-pink") return PINK;
  if (src === "wfp") return WFP;
  const c = (q.get("country") ?? "").toUpperCase();
  if (c) return [...WFP, ...(SERIES.wheat as { country: string }[]), ...DAILY].filter((s) => (s as { country: string }).country === c);
  return [];
}

const HISTORY = [
  { period: "2026-11-09", value: 22902 },
  { period: "2026-11-23", value: 24092 },
  { period: "2026-12-07", value: 23965 },
];

// 36 months of the FAO index, a fixed shape so the chart baseline is stable.
const FFPI_HISTORY = Array.from({ length: 36 }, (_, i) => {
  const d = new Date(Date.UTC(2023, 11 + i, 1));
  const v = i === 35 ? 13200 : i === 34 ? 13370 : i === 23 ? 12000 : 11800 + Math.round(900 * Math.sin(i / 4)) + i * 20;
  return { period: d.toISOString().slice(0, 10), value: v };
});

const SOURCES = {
  sources: [
    { id: "fao-ffpi", name: "FAO Food Price Index", provides: "monthly world food price indices", on: true, needs: "nothing", license: "FAO terms", attribution: "FAO", url: "https://www.fao.org/worldfoodsituation/foodpricesindex/en/" },
    { id: "agmarknet", name: "India Agmarknet (data.gov.in)", provides: "daily mandi prices", on: false, needs: "a free data.gov.in key", license: "GODL India", attribution: "Agmarknet", url: "https://data.gov.in" },
  ],
  sync: [{ source: "fao-ffpi", okMs: 1797598863000, triedMs: 1797598863000, rows: 30 }],
};

const ok = (route: Route, data: unknown) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error }) });

// FAOSTAT product figures (api/marketintel.go miProduct*): made-up numbers in the server's shape.
const FAO_WHEAT = {
  item: 15,
  world: [
    { year: 2022, production: 80000000000, area: 22000000000, yield: 360000 },
    { year: 2023, production: 79000000000, area: 21900000000, yield: 361000 },
    { year: 2024, production: 80000000000, area: 22000000000, yield: 363600 },
  ],
  producers: [
    { country: "CN", latest: { year: 2024, production: 14000000000, area: 2350000000, yield: 595000 }, prev: { year: 2023, production: 13600000000 } },
    { country: "IN", latest: { year: 2024, production: 11000000000, area: 3100000000, yield: 354800 }, prev: { year: 2023, production: 10000000000 } },
    { country: "FR", latest: { year: 2024, production: 2600000000, yield: 620000 } },
  ],
  prices: [
    { country: "FR", latest: { year: 2024, price: 23000 }, prev: { year: 2023, price: 25000 } },
    { country: "IN", latest: { year: 2023, price: 27040 } },
  ],
  updated: { QCL: "2025-12-31T00:00:00" },
  attribution: "Source: FAO. FAOSTAT, Production: Crops and livestock products, and Producer Prices. Rome. CC BY 4.0",
};

const FAO_WHEAT_IN = [
  { year: 2022, production: 10700000000, area: 3040000000, yield: 351900, price: 26000 },
  { year: 2023, production: 10000000000, area: 3000000000, yield: 333300, price: 27040 },
  { year: 2024, production: 11000000000, area: 3100000000, yield: 354800 },
];

const FAO_BD = [
  { item: 27, measure: "production", year: 2024, value: 5800000000, world: 80000000000, rank: 3 },
  { item: 116, measure: "production", year: 2024, value: 1050000000, world: 38000000000, rank: 7 },
  { item: 1735, measure: "production", year: 2024, value: 2000000000, rank: 9 },
];

/** Answers /api/v1/products/* and /api/v1/countries/{cc}/products; false for any other path. */
export async function handleFAO(route: Route, url: URL): Promise<boolean> {
  const m = /^\/api\/v1\/products\/(\d+)(?:\/countries\/([A-Za-z]{2}))?$/.exec(url.pathname);
  if (m) {
    if (m[1] !== "15") return err(route, 404, "no FAOSTAT data for this item yet").then(() => true);
    if (m[2]) return ok(route, m[2].toUpperCase() === "IN" ? FAO_WHEAT_IN : []).then(() => true);
    return ok(route, FAO_WHEAT).then(() => true);
  }
  const c = /^\/api\/v1\/countries\/([A-Za-z]{2})\/products$/.exec(url.pathname);
  if (c) return ok(route, c[1]!.toUpperCase() === "BD" ? FAO_BD : []).then(() => true);
  return false;
}

/** Answers /api/v1/official/*; false for any other path. */
export async function handleOfficial(route: Route, url: URL): Promise<boolean> {
  if (await handleFAO(route, url)) return true;
  if (!url.pathname.startsWith("/api/v1/official/")) return false;
  switch (url.pathname) {
    case "/api/v1/official/commodities":
      return ok(route, COMMODITIES).then(() => true);
    case "/api/v1/official/sources":
      return ok(route, SOURCES).then(() => true);
    case "/api/v1/official/daily":
      return ok(route, DAILY_COVER).then(() => true);
    case "/api/v1/official/countries":
      return ok(route, COUNTRY_COVER).then(() => true);
    case "/api/v1/official/prices":
      return ok(route, latestBy(url.searchParams)).then(() => true);
    case "/api/v1/official/history":
      if (!url.searchParams.get("source") || !url.searchParams.get("unit")) return err(route, 400, "source, country, item and unit required").then(() => true);
      if (url.searchParams.get("source") === "fao-ffpi") return ok(route, FFPI_HISTORY).then(() => true);
      return ok(route, HISTORY).then(() => true);
  }
  return err(route, 404, "not found").then(() => true);
}

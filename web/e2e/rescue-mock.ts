import type { Route } from "@playwright/test";
import type { FeedItem, Lot, LotInput, Option, PublicImpact, Valuation } from "../lib/rescue";

// Fixed simulated answers for /api/v1/rescue/* (shapes of server/internal/api/rescue.go), built
// from the Bangladesh potato example so the screens show realistic figures.

const ok = (route: Route, status: number, data: unknown) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", error }) });

export const CATALOG = [
  ["potato", "Potatoes"],
  ["tomato", "Tomatoes"],
  ["onion", "Onions"],
  ["citrus", "Oranges and other citrus"],
  ["dates", "Dates"],
  ["wheat", "Wheat"],
  ["maize", "Maize"],
  ["rice", "Rice (paddy)"],
].map(([code, name]) => ({ code, name, pathways: [] as string[] }));

export const FEED: FeedItem[] = [
  { id: "lot-7", product: "tomato", variety: "Roma", grade: "B", kg: 18_000, country: "IL", storage: "ambient", daysLeft: 4, createdMs: 1, simulated: true },
  { id: "lot-3", product: "potato", variety: "Diamant", grade: "A", kg: 52_000, country: "BD", storage: "cold", daysLeft: 27, createdMs: 1, simulated: true },
  { id: "lot-5", product: "onion", grade: "A", kg: 126_500, country: "UA", storage: "ambient", daysLeft: 61, createdMs: 1, simulated: true },
];

export const IMPACT: PublicImpact = { rescuedKg: 168_000, foodKg: 168_000, feedCompostKg: 0, farmerCents: 1_642_310, meals: 18_382, openLots: 3, planMs: 1, simulated: true };

function option(o: Partial<Option> & Pick<Option, "destId" | "destName" | "kind" | "priceCentsPerT" | "freightCentsPerT" | "netCentsPerT">): Option {
  return {
    lotId: "",
    pathway: "",
    quote: { route: "truck", mode: "truck", days: 1, reefer: false, estimate: true },
    arrivalDays: 1,
    daysLeftAtArrival: 20,
    prepCentsPerT: 0,
    dutyCentsPerT: 0,
    spoilageCentsPerT: 0,
    riskCentsPerT: 0,
    feeCentsPerT: 0,
    corridor: "allowed",
    ...o,
  };
}

export const OPTIONS: Option[] = [
  option({ destId: "my", destName: "Simulated importer, Port Klang (Malaysia)", kind: "commercial", priceCentsPerT: 29_000, prepCentsPerT: 2_000, freightCentsPerT: 13_032, spoilageCentsPerT: 652, riskCentsPerT: 870, netCentsPerT: 12_446, arrivalDays: 15, quote: { route: "truck+ocean+truck", mode: "ocean", days: 15, reefer: false, estimate: true } }),
  option({ destId: "flakes", destName: "Simulated flakes and starch plant, Dhaka", kind: "processor", priceCentsPerT: 9_996, freightCentsPerT: 1_083, spoilageCentsPerT: 1, netCentsPerT: 8_912 }),
  option({ destId: "wfp", destName: "Simulated WFP local purchase, Cox's Bazar", kind: "humanitarian", priceCentsPerT: 9_163, freightCentsPerT: 2_478, spoilageCentsPerT: 2, netCentsPerT: 6_683, arrivalDays: 2 }),
  option({ destId: "fb", destName: "Simulated food bank, Dhaka", kind: "food_bank", priceCentsPerT: 3_332, freightCentsPerT: 1_083, netCentsPerT: 2_249 }),
  option({ destId: "fallback:x", destName: "Local feed / biogas / compost (guaranteed fallback)", kind: "feed_compost", priceCentsPerT: 0, freightCentsPerT: 0, netCentsPerT: 0, fallback: true, arrivalDays: 0, quote: { route: "collect", mode: "truck", days: 0, reefer: false, estimate: true } }),
];

/** Per-test state: the signed-in farmer's lots. */
export class RescueMock {
  lots: Lot[] = [];
  seq = 0;

  async handle(route: Route, url: URL, method: string, account: string | null): Promise<boolean> {
    const p = url.pathname;
    if (!p.startsWith("/api/v1/rescue/")) return false;
    if (p === "/api/v1/rescue/catalog") return ok(route, 200, CATALOG).then(() => true);
    if (p === "/api/v1/rescue/feed") return ok(route, 200, FEED).then(() => true);
    if (p === "/api/v1/rescue/impact") return ok(route, 200, IMPACT).then(() => true);
    if (!account) return err(route, 401, "missing bearer token").then(() => true);
    if (p === "/api/v1/rescue/lots" && method === "GET") return ok(route, 200, this.lots).then(() => true);
    if (p === "/api/v1/rescue/lots" && method === "POST") {
      const in_ = JSON.parse(route.request().postData() ?? "{}") as LotInput;
      const lot: Lot = {
        id: `lot-${++this.seq}`,
        owner: account,
        product: in_.product,
        variety: in_.variety,
        grade: in_.grade,
        kg: in_.kg,
        location: in_.location,
        storage: in_.storage,
        storageTempC: in_.storageTempC,
        harvestedAt: `${in_.harvestedOn}T00:00:00Z`,
        sellBy: in_.sellBy ? `${in_.sellBy}T00:00:00Z` : undefined,
        floorCentsPerT: in_.floorCentsPerT,
        status: "open",
        createdMs: 1,
        daysLeft: 26,
        daysLeftCold: 26,
        simulated: true,
      };
      this.lots = [lot, ...this.lots];
      return ok(route, 201, lot).then(() => true);
    }
    const m = p.match(/^\/api\/v1\/rescue\/lots\/([^/]+)\/(options|withdraw)$/);
    const lot = m && this.lots.find((l) => l.id === m[1]);
    if (!m || !lot) return err(route, 404, "not found").then(() => true);
    if (m[2] === "options") {
      const v: Valuation = { lot, options: OPTIONS.map((o) => ({ ...o, lotId: lot.id })), rejections: [{ destId: "crisps", reason: "cold-stored below the processor's minimum temperature" }], simulated: true };
      return ok(route, 200, v).then(() => true);
    }
    if (lot.status !== "open") return err(route, 409, "not allowed in the lot's current state").then(() => true);
    lot.status = "withdrawn";
    return ok(route, 200, lot).then(() => true);
  }
}

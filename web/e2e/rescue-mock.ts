import type { Route } from "@playwright/test";
import type { Split } from "../lib/fees";
import type { ExchangeBoard, FeedItem, Freshness, Insight, Listing, Lot, LotInput, Option, PublicImpact, Valuation } from "../lib/rescue";
import type {
  Alert,
  Bid,
  BuyerDestination,
  Deal,
  Escrow,
  InspectionInput,
  Member,
  Offer,
  Tender,
  TenderInput,
  OfferInput,
  Score,
  Shipment,
  ShipmentState,
  StandingOrder,
} from "../lib/rescue-market";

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

/** Live & Freshness of a record, as the server computes it (fixed times so screens are stable). */
export const fresh = (status: Freshness["status"], ageMinutes: number, hoursLeft: number, confirmEveryHours = 72): Freshness => ({
  status,
  tradable: status === "live" || status === "urgent" || status === "expiring",
  updatedMs: 1_797_000_000_000 - ageMinutes * 60_000,
  ageMinutes,
  confirmEveryHours,
  staleAtMs: 1_797_000_000_000 + (confirmEveryHours * 60 - ageMinutes) * 60_000,
  expiresAtMs: 1_797_000_000_000 + hoursLeft * 3_600_000,
  hoursLeft,
  windowDays: 291,
  asOfMs: 1_797_000_000_000,
});

const ref = (id: string) => ({ kind: "live" as const, source: "FarmExc seller report (simulated market)", id, url: "/rescue/" });

export const FEED: FeedItem[] = [
  {
    id: "lot-7",
    product: "tomato",
    variety: "Roma",
    grade: "B",
    kg: 18_000,
    country: "IL",
    storage: "ambient",
    daysLeft: 4,
    createdMs: 1,
    simulated: true,
    category: "non_standard",
    chainStage: "packhouse",
    reason: "cosmetic_grade",
    freshness: fresh("expiring", 40, 30, 24),
    kind: "live",
    ref: ref("lot-7"),
  },
  {
    id: "lot-3",
    product: "potato",
    variety: "Diamant",
    grade: "A",
    kg: 52_000,
    country: "BD",
    storage: "cold",
    daysLeft: 27,
    createdMs: 1,
    traceable: true,
    simulated: true,
    category: "surplus",
    chainStage: "warehouse",
    region: "Bogura",
    reason: "oversupply",
    recurrence: "yearly",
    freshness: fresh("urgent", 95, 27 * 24),
    kind: "live",
    ref: ref("lot-3"),
  },
  {
    id: "lot-5",
    product: "onion",
    grade: "A",
    kg: 126_500,
    country: "UA",
    storage: "ambient",
    daysLeft: 61,
    createdMs: 1,
    simulated: true,
    freshness: fresh("live", 300, 61 * 24),
    kind: "live",
    ref: ref("lot-5"),
  },
];

const fao = (dataset: "SCL" | "PP", year: number) => ({
  kind: "reference" as const,
  source: "FAO FAOSTAT",
  dataset: dataset === "SCL" ? "Supply Utilization Accounts (SCL)" : "Producer Prices (PP)",
  year,
  url: `https://www.fao.org/faostat/en/#data/${dataset}`,
  licence: "CC BY 4.0",
});

/** Market check of lot-3. Loss, production, processing and import figures are FAOSTAT's
 * (Bangladesh potatoes; SCL release 2026-11-23); prices, freight and verdicts are for the test. */
export const INSIGHT: Insight = {
  kind: "reference",
  lot: FEED[1]!,
  faoItem: 116,
  origin: {
    country: "BD",
    years: [
      { year: 2020, productionT: 9_606_000, lossT: 723_061, lossPermille: 75, processedT: 95_919, exportsT: 59_113 },
      { year: 2021, productionT: 9_887_242, lossT: 743_741, lossPermille: 75, processedT: 98_635, exportsT: 63_442 },
      { year: 2022, productionT: 10_144_835, lossT: 763_432, lossPermille: 75, processedT: 101_189, exportsT: 70_878 },
      { year: 2023, productionT: 10_431_736, lossT: 789_916, lossPermille: 75, processedT: 105_179, exportsT: 25_541 },
      { year: 2024, productionT: 10_601_182, lossT: 803_827, lossPermille: 75, processedT: 107_200, exportsT: 9_214 },
    ],
    lossAvgT: 764_795,
    lossAvgPermille: 75,
    yearsWithLoss: 5,
    recurring: true,
    trend: "rising",
    trendPermille: 64,
    priceCentsPerT: 18_000,
    priceYear: 2024,
    refs: [fao("SCL", 2024), fao("PP", 2024)],
  },
  markets: [
    {
      country: "LK",
      year: 2024,
      importsT: 180_875,
      importBps: 8_107,
      destPriceCentsPerT: 40_000,
      destPriceYear: 2023,
      originPriceCentsPerT: 18_000,
      grossCentsPerT: 22_000,
      mode: "ocean",
      transitDays: 9,
      transitBasis: "distance_estimate",
      distanceKm: 1_900,
      shelfLeftDays: 23,
      minDaysAtArrival: 7,
      slackDays: 7,
      corridor: "allowed",
      verdict: "viable",
      reasons: ["freight_not_on_file"],
      refs: [fao("SCL", 2024), fao("PP", 2023)],
    },
    {
      country: "MY",
      year: 2024,
      importsT: 288_252,
      importBps: 10_000,
      destPriceCentsPerT: 60_000,
      destPriceYear: 2023,
      originPriceCentsPerT: 18_000,
      grossCentsPerT: 42_000,
      mode: "ocean",
      route: "truck+ocean+truck",
      transitDays: 16,
      transitBasis: "rate_table",
      freightCentsPerT: 13_032,
      spoilageCentsPerT: 720,
      netCentsPerT: 28_248,
      shelfLeftDays: 23,
      minDaysAtArrival: 7,
      slackDays: 0,
      corridor: "allowed",
      verdict: "marginal",
      reasons: ["tight_time"],
      refs: [fao("SCL", 2024), fao("PP", 2023)],
    },
    {
      country: "BE",
      year: 2024,
      importsT: 4_076_220,
      importBps: 9_000,
      destPriceCentsPerT: 9_000,
      destPriceYear: 2024,
      originPriceCentsPerT: 18_000,
      grossCentsPerT: -9_000,
      mode: "ocean",
      transitDays: 21,
      transitBasis: "distance_estimate",
      distanceKm: 7_900,
      shelfLeftDays: 23,
      minDaysAtArrival: 7,
      slackDays: -5,
      corridor: "flagged",
      verdict: "not_viable",
      reasons: ["freight_not_on_file", "price_not_higher", "corridor_flagged"],
      refs: [fao("SCL", 2024), fao("PP", 2024)],
    },
  ],
  processing: [
    { pathway: "fries_crisps", kind: "processor", yieldPermille: 500, shelfAfter: "frozen", minDaysAtArrival: 5, fitsNow: false, destinations: 1 },
    { pathway: "flakes_flour_starch", kind: "processor", yieldPermille: 200, shelfAfter: "dried", minDaysAtArrival: 2, fitsNow: true, destinations: 1 },
    { pathway: "feed_biogas", kind: "feed_compost", yieldPermille: 1000, shelfAfter: "feed", minDaysAtArrival: 0, fitsNow: true, destinations: 1 },
  ],
  freshVerdict: "viable",
  method: ["Loss, imports, exports, processing and feed: FAO FAOSTAT Supply Utilization Accounts, as published (year shown)."],
  asOfMs: 1_797_000_000_000,
  simulated: true,
};

export const IMPACT: PublicImpact = {
  rescuedKg: 168_000,
  foodKg: 168_000,
  feedCompostKg: 0,
  farmerCents: 1_642_310,
  meals: 18_382,
  openLots: 3,
  planMs: 1,
  simulated: true,
};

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
  option({
    destId: "my",
    destName: "Simulated importer, Port Klang (Malaysia)",
    kind: "commercial",
    priceCentsPerT: 29_000,
    prepCentsPerT: 2_000,
    freightCentsPerT: 13_032,
    spoilageCentsPerT: 652,
    riskCentsPerT: 870,
    netCentsPerT: 12_446,
    arrivalDays: 15,
    quote: { route: "truck+ocean+truck", mode: "ocean", days: 15, reefer: false, estimate: true },
  }),
  option({
    destId: "flakes",
    destName: "Simulated flakes and starch plant, Dhaka",
    kind: "processor",
    priceCentsPerT: 9_996,
    freightCentsPerT: 1_083,
    spoilageCentsPerT: 1,
    netCentsPerT: 8_912,
  }),
  option({
    destId: "wfp",
    destName: "Simulated WFP local purchase, Cox's Bazar",
    kind: "humanitarian",
    priceCentsPerT: 9_163,
    freightCentsPerT: 2_478,
    spoilageCentsPerT: 2,
    netCentsPerT: 6_683,
    arrivalDays: 2,
  }),
  option({ destId: "fb", destName: "Simulated food bank, Dhaka", kind: "food_bank", priceCentsPerT: 3_332, freightCentsPerT: 1_083, netCentsPerT: 2_249 }),
  option({
    destId: "fallback:x",
    destName: "Local feed / biogas / compost (guaranteed fallback)",
    kind: "feed_compost",
    priceCentsPerT: 0,
    freightCentsPerT: 0,
    netCentsPerT: 0,
    fallback: true,
    arrivalDays: 0,
    quote: { route: "collect", mode: "truck", days: 0, reefer: false, estimate: true },
  }),
];

/** The account that acts for the Port Klang importer (a buyer with offers, a standing order and shipments). */
export const BUYER = "buyer-b";
/** A cooperative account: it keeps a member list (other accounts get 403). */
export const COOP = "coop-c";
export const BUYER_DEST: BuyerDestination = {
  id: "my",
  name: "Simulated importer, Port Klang (Malaysia)",
  kind: "commercial",
  product: "potato",
  priceCentsPerT: 29_000,
};

const QUOTE = { route: "truck+ocean+truck", mode: "ocean", days: 15, reefer: false, estimate: true };

/** The server's split for a rescue sale under the default policy: 0.5%, the farmer's part waived. */
export const rescueSplit = (gross: number): Split => ({
  grossMinor: gross,
  buyerFeeMinor: 0,
  sellerFeeMinor: 0,
  platformMinor: 0,
  waivedMinor: Math.floor((gross * 50 + 5_000) / 10_000),
  waiver: "farmer_first_year",
  providerFeeMinor: 0,
  otherBuyerFeesMinor: 0,
  otherSellerFeesMinor: 0,
  buyerPaysMinor: gross,
  sellerNetMinor: gross,
  platformNetMinor: 0,
  fees: [],
});

const NO_MOVES = { releasedGoodsMinor: 0, refundedGoodsMinor: 0, toSellerMinor: 0, toBuyerMinor: 0, platformMinor: 0, providerFeeMinor: 0, otherFeesMinor: 0 };

const escrow = (kg: number, price: number, grade = "A"): Escrow => {
  const amountCents = Math.round((kg * price) / 1000);
  return {
    state: "held",
    amountCents,
    split: rescueSplit(amountCents),
    totals: { ...NO_MOVES, heldMinor: amountCents },
    spec: { grade, maxDefectBps: 500 },
    simulated: true,
  };
};

const gradeOK = (got: string, want = "") =>
  !want || (/^[A-Z]$/i.test(got) && /^[A-Z]$/i.test(want) ? got.toUpperCase() <= want.toUpperCase() : got.trim().toUpperCase() === want.trim().toUpperCase());

function shipment(
  id: string,
  farmer: string,
  buyer: string,
  kg: number,
  price: number,
  state: ShipmentState,
  nowMs: number,
  carrier = "Simulated carrier",
): Shipment {
  const ts = new Date(nowMs - 86_400_000).toISOString();
  const order: ShipmentState[] = ["booked", "goods_in_transit", "arrived", "inspected"];
  const events = order.slice(0, order.indexOf(state) + 1).map((st) => ({ ts, state: st }));
  return {
    id,
    lotId: "lot-3",
    source: "offer-0",
    farmer,
    buyer,
    kg,
    priceCentsPerT: price,
    createdMs: nowMs - 86_400_000,
    carrier,
    state,
    events,
    quote: QUOTE,
    tempBreaches: 0,
    escrow: escrow(kg, price),
    simulated: true,
  };
}

/** Per-test state: the signed-in farmer's lots, offers, standing orders and shipments. */
export class RescueMock {
  lots: Lot[] = [];
  seq = 0;
  offers: (Offer & { lotId: string; owner: string })[];
  standing: StandingOrder[];
  shipments: Shipment[];
  tenders: (Tender & { buyer: string })[] = [];
  bidsList: (Bid & { seller: string })[] = [];
  alerts: (Alert & { account: string })[] = [];
  members: Member[] = [{ id: "m-1", name: "Rahim Uddin", village: "Shibganj", active: true, createdMs: 1 }];
  /** When set, a lot's options include the buyer's standing order (sell it at once). */
  standingOption = false;
  /** Lots shared with the exchange (rescue board). */
  listings: (Listing & { owner: string })[] = [];

  constructor(readonly nowMs: number) {
    this.offers = [
      {
        id: "offer-1",
        lotId: "lot-3",
        owner: "farmer-z",
        kind: "instant",
        state: "open",
        kg: 52_000,
        lot: FEED[1]!,
        expiresMs: nowMs + 45 * 60_000,
        createdMs: nowMs - 15 * 60_000,
        priceCentsPerT: 29_000,
        simulated: true,
      },
      {
        id: "offer-2",
        lotId: "lot-7",
        owner: "farmer-x",
        kind: "clock",
        state: "open",
        kg: 18_000,
        lot: FEED[0]!,
        expiresMs: nowMs + 125 * 60_000,
        createdMs: nowMs - 5 * 60_000,
        priceCentsPerT: 21_400,
        simulated: true,
      },
    ];
    this.standing = [];
    this.tenders = [
      {
        id: "tender-1",
        buyer: BUYER,
        destId: BUYER_DEST.id,
        destName: BUYER_DEST.name,
        kind: "commercial",
        country: "MY",
        product: "potato",
        grade: "A",
        kg: 30_000,
        remainingKg: 30_000,
        deliverBy: "2026-12-31",
        maxCentsPerT: 30_000,
        state: "open",
        closesMs: nowMs + 20 * 3_600_000,
        createdMs: nowMs - 3_600_000,
        simulated: true,
      },
    ];
    this.bidsList = [
      {
        id: "bid-1",
        tenderId: "tender-1",
        seller: "farmer-z",
        lotId: "lot-3",
        lot: FEED[1]!,
        kg: 26_000,
        centsPerT: 28_500,
        arrivalDays: 15,
        quote: QUOTE,
        sellerGrade: "new",
        state: "open",
        createdMs: nowMs,
      },
    ];
    this.alerts = [
      {
        id: 1,
        account: BUYER,
        kind: "lot",
        ref: "lot-3",
        text: "New surplus for Simulated importer, Port Klang (Malaysia): 52 t of potato grade A in BD, traceable to the farm.",
        createdMs: nowMs,
        read: false,
      },
    ];
    this.shipments = [
      { ...shipment("shp-arrived", "farmer-z", BUYER, 18_000, 26_000, "arrived", nowMs), tempBreaches: 1 },
      {
        ...shipment("shp-sea", "farmer-y", BUYER, 40_000, 27_500, "goods_in_transit", nowMs),
        trace: { farmId: "BD-BOG-0042", plot: [{ latE6: 24_850_000, lonE6: 89_370_000 }], memberId: "m-1" },
      },
    ];
  }

  /** A signed-in farmer's open potato lot (the Bangladesh example). */
  seedLot(owner: string): Lot {
    const lot: Lot = {
      id: "lot-50",
      owner,
      product: "potato",
      variety: "Diamant",
      grade: "A",
      kg: 52_000,
      location: { name: "Bogura cold store", country: "BD", point: { latE6: 24_850_000, lonE6: 89_370_000 } },
      storage: "cold",
      storageTempC: 3,
      harvestedAt: "2026-03-15T00:00:00Z",
      floorCentsPerT: 0,
      status: "open",
      createdMs: 1,
      daysLeft: 26,
      daysLeftCold: 26,
      simulated: true,
      freshness: fresh("urgent", 10, 26 * 24),
      kind: "live",
    };
    this.lots = [lot, ...this.lots];
    return lot;
  }

  private body<T>(route: Route): T {
    return JSON.parse(route.request().postData() ?? "{}") as T;
  }

  private book(source: string, lotId: string, farmer: string, buyer: string, kg: number, price: number, carrier: string): Deal {
    const lot = this.lots.find((l) => l.id === lotId);
    const s: Shipment = {
      ...shipment(`shp-${++this.seq}`, farmer, buyer, kg, price, "booked", this.nowMs, carrier),
      lotId,
      source,
      createdMs: this.nowMs,
      escrow: escrow(kg, price, lot?.grade ?? "A"),
      ...(lot?.trace ? { trace: lot.trace } : {}),
    };
    this.shipments = [s, ...this.shipments];
    return { source, lotId, buyer, kg, priceCentsPerT: price, shipment: s, simulated: true };
  }

  /** Operator routes: rescue disputes. */
  async handleAdmin(route: Route, url: URL, method: string, operator: boolean): Promise<boolean> {
    const p = url.pathname;
    if (!p.startsWith("/api/v1/admin/rescue/")) return false;
    if (!operator) return err(route, 403, "operator only").then(() => true);
    if (p === "/api/v1/admin/rescue/disputes" && method === "GET")
      return ok(
        route,
        200,
        this.shipments.filter((s) => s.escrow.state === "disputed"),
      ).then(() => true);
    const m = p.match(/^\/api\/v1\/admin\/rescue\/shipments\/([^/]+)\/resolve$/);
    const s = m && this.shipments.find((x) => x.id === m[1]);
    if (!s) return err(route, 404, "not found").then(() => true);
    if (s.escrow.state !== "disputed") return err(route, 409, "not allowed in the escrow's current state").then(() => true);
    const in_ = this.body<{ outcome: "release" | "refund" | "settle"; sellerCents?: number; note: string }>(route);
    const gross = s.escrow.amountCents;
    const toSeller = in_.outcome === "release" ? gross : in_.outcome === "settle" ? (in_.sellerCents ?? 0) : 0;
    if (in_.outcome === "settle" && (toSeller <= 0 || toSeller >= gross)) return err(route, 422, "invalid: sellerCents").then(() => true);
    const state = toSeller === gross ? "released" : toSeller === 0 ? "refunded" : "settled";
    const totals = {
      ...NO_MOVES,
      releasedGoodsMinor: toSeller,
      refundedGoodsMinor: gross - toSeller,
      toSellerMinor: toSeller,
      toBuyerMinor: gross - toSeller,
      heldMinor: 0,
    };
    s.escrow = { ...s.escrow, state, totals, resolution: in_.note };
    return ok(route, 200, s).then(() => true);
  }

  async handle(route: Route, url: URL, method: string, account: string | null): Promise<boolean> {
    const done = (p: Promise<void>) => p.then(() => true);
    const p = url.pathname;
    if (!p.startsWith("/api/v1/rescue/")) return false;
    if (p === "/api/v1/rescue/catalog") return done(ok(route, 200, CATALOG));
    if (p === "/api/v1/rescue/feed") return done(ok(route, 200, FEED));
    if (p === "/api/v1/rescue/impact") return done(ok(route, 200, IMPACT));
    let x = p.match(/^\/api\/v1\/rescue\/lots\/([^/]+)\/insight$/);
    if (x)
      return done(
        x[1] === "lot-3" || this.lots.some((l) => l.id === x![1])
          ? ok(route, 200, { ...INSIGHT, lot: { ...INSIGHT.lot, id: x[1] } })
          : err(route, 404, "not found"),
      );
    if (p === "/api/v1/rescue/exchange-board") {
      const live = this.listings.filter((l) => l.state === "listed");
      const b: ExchangeBoard = { kind: "live", listings: live.map(({ owner: _o, ...l }) => l), paused: 0, asOfMs: this.nowMs, simulated: true };
      return done(ok(route, 200, b));
    }
    if (!account) return done(err(route, 401, "missing bearer token"));
    if (p === "/api/v1/rescue/listings" && method === "GET")
      return done(
        ok(
          route,
          200,
          this.listings.filter((l) => l.owner === account),
        ),
      );
    x = p.match(/^\/api\/v1\/rescue\/listings\/([^/]+)\/(withdraw|take)$/);
    if (x) {
      const l = this.listings.find((y) => y.id === x![1]);
      if (!l || (x[2] === "withdraw" && l.owner !== account) || (x[2] === "take" && l.owner === account)) return done(err(route, 404, "not found"));
      if (l.state !== "listed") return done(err(route, 409, "the listing is " + l.state));
      if (x[2] === "withdraw") {
        l.state = "withdrawn";
        return done(ok(route, 200, l));
      }
      const kg = this.body<{ kg: number }>(route).kg || l.kg;
      l.kg -= kg;
      if (l.kg < 100) l.state = "sold";
      const lot = this.lots.find((y) => y.id === l.lotId);
      if (lot) {
        lot.kg -= kg;
        lot.soldKg = (lot.soldKg ?? 0) + kg;
      }
      return done(ok(route, 201, this.book(l.id, l.lotId, l.owner, account, kg, l.askCentsPerT, "buyer collects")));
    }
    if (p === "/api/v1/rescue/lots" && method === "GET") return done(ok(route, 200, this.lots));
    if (p === "/api/v1/rescue/lots" && method === "POST") {
      const in_ = this.body<LotInput>(route);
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
        trace: in_.trace,
        details: in_.details,
        status: "open",
        createdMs: 1,
        daysLeft: 26,
        daysLeftCold: 26,
        simulated: true,
        freshness: fresh("urgent", 0, 26 * 24),
        kind: "live",
      };
      this.lots = [lot, ...this.lots];
      return done(ok(route, 201, lot));
    }
    if (p === "/api/v1/rescue/alerts")
      return done(
        ok(
          route,
          200,
          this.alerts.filter((a) => a.account === account).map(({ account: _a, ...a }) => a),
        ),
      );
    if (p === "/api/v1/rescue/alerts/read") {
      let n = 0;
      for (const a of this.alerts) {
        if (a.account === account && !a.read) {
          a.read = true;
          n++;
        }
      }
      return done(ok(route, 200, { read: n }));
    }
    const view = (t: Tender & { buyer: string }, bids: (Bid & { seller: string })[]) => {
      const { buyer: _b, ...rest } = t;
      return { ...rest, bids: bids.map(({ seller: _s, ...b }) => b) };
    };
    if (p === "/api/v1/rescue/tenders" && method === "GET")
      return done(
        ok(
          route,
          200,
          this.tenders
            .filter((t) => t.state === "open" && t.buyer !== account)
            .map((t) =>
              view(
                t,
                this.bidsList.filter((b) => b.tenderId === t.id && b.seller === account && b.state !== "replaced"),
              ),
            ),
        ),
      );
    if (p === "/api/v1/rescue/my-tenders")
      return done(
        ok(
          route,
          200,
          this.tenders
            .filter((t) => t.buyer === account)
            .map((t) =>
              view(
                t,
                this.bidsList.filter((b) => b.tenderId === t.id && (b.state === "open" || b.state === "awarded")).sort((a, b) => a.centsPerT - b.centsPerT),
              ),
            ),
        ),
      );
    if (p === "/api/v1/rescue/tenders" && method === "POST") {
      const in_ = this.body<TenderInput>(route);
      if (in_.destinationId !== BUYER_DEST.id || account !== BUYER) return done(err(route, 422, `you do not act for destination "${in_.destinationId}"`));
      const t = {
        id: `tender-${this.tenders.length + 1}`,
        buyer: account,
        destId: BUYER_DEST.id,
        destName: BUYER_DEST.name,
        kind: BUYER_DEST.kind,
        country: "MY",
        product: BUYER_DEST.product,
        grade: in_.grade,
        kg: in_.kg,
        remainingKg: in_.kg,
        deliverBy: in_.deliverBy,
        maxCentsPerT: in_.maxCentsPerT,
        state: "open" as const,
        closesMs: this.nowMs + in_.openHours * 3_600_000,
        createdMs: this.nowMs,
        simulated: true,
      };
      this.tenders = [t, ...this.tenders];
      return done(ok(route, 201, view(t, [])));
    }
    let tm = p.match(/^\/api\/v1\/rescue\/tenders\/([^/]+)\/(bids|close)$/);
    if (tm) {
      const tid = tm[1];
      const t = this.tenders.find((x) => x.id === tid);
      if (!t) return done(err(route, 404, "not found"));
      if (tm[2] === "close") {
        if (t.buyer !== account) return done(err(route, 404, "not found"));
        t.state = "closed";
        return done(ok(route, 200, view(t, [])));
      }
      const in_ = this.body<{ lotId: string; kg: number; centsPerT: number }>(route);
      const lot = this.lots.find((l) => l.id === in_.lotId && l.owner === account);
      if (!lot) return done(err(route, 404, "not found"));
      if (in_.centsPerT > t.maxCentsPerT) return done(err(route, 422, "the buyer pays at most"));
      const prev = this.bidsList.find((b) => b.tenderId === t.id && b.seller === account && b.state === "open");
      if (prev && in_.centsPerT >= prev.centsPerT)
        return done(err(route, 422, `a new bid must be lower than your open bid of $${(prev.centsPerT / 100).toFixed(2)}/t`));
      if (prev) prev.state = "replaced";
      const b = {
        id: `bid-${this.bidsList.length + 1}`,
        tenderId: t.id,
        seller: account,
        lotId: lot.id,
        lot: { ...FEED[1]!, id: lot.id },
        kg: in_.kg || Math.min(lot.kg, t.remainingKg),
        centsPerT: in_.centsPerT,
        arrivalDays: 15,
        quote: QUOTE,
        sellerGrade: "new",
        state: "open" as const,
        createdMs: this.nowMs,
      };
      this.bidsList.push(b);
      const { seller: _s, ...bv } = b;
      return done(ok(route, 201, bv));
    }
    tm = p.match(/^\/api\/v1\/rescue\/tenders\/([^/]+)\/bids\/([^/]+)\/award$/);
    if (tm) {
      const [, tid, bid] = tm;
      const t = this.tenders.find((x) => x.id === tid && x.buyer === account);
      const b = this.bidsList.find((x) => x.id === bid && x.tenderId === tid);
      if (!t || !b) return done(err(route, 404, "not found"));
      if (b.state !== "open" || t.state !== "open") return done(err(route, 409, "the bid is " + b.state));
      b.state = "awarded";
      t.remainingKg -= b.kg;
      if (t.remainingKg < 100) t.state = "filled";
      return done(ok(route, 201, this.book(t.id, b.lotId, b.seller, account, b.kg, b.centsPerT, "Simulated carrier")));
    }
    if (p === "/api/v1/rescue/members" || p.startsWith("/api/v1/rescue/members/")) {
      if (account !== COOP) return done(err(route, 403, "only cooperative accounts keep a member list; choose Cooperative in your participant profile"));
      if (method === "GET") return done(ok(route, 200, this.members));
      const rm = p.match(/^\/api\/v1\/rescue\/members\/([^/]+)\/remove$/);
      if (rm) {
        const m = this.members.find((x) => x.id === rm[1]);
        if (!m) return done(err(route, 404, "not found"));
        m.active = false;
        return done(ok(route, 200, m));
      }
      const in_ = this.body<{ id: string; name: string; village: string }>(route);
      const m: Member = { ...in_, active: true, createdMs: this.nowMs };
      this.members = [...this.members.filter((x) => x.id !== m.id), m];
      return done(ok(route, 200, m));
    }
    const mine = account === BUYER ? [BUYER_DEST] : [];
    if (p === "/api/v1/rescue/my-score") {
      const deals = this.shipments.filter(
        (x) => (x.farmer === account || x.buyer === account) && (x.escrow.state === "released" || x.escrow.state === "refunded"),
      ).length;
      const sc: Score = {
        account,
        deals,
        onTimeBps: -1,
        inspectionPassBps: -1,
        promptInspectionBps: deals ? 10_000 : -1,
        upheldDisputeBps: -1,
        scoreBps: deals ? 10_000 : -1,
        grade: deals >= 3 ? "A" : "new",
        simulated: true,
      };
      return done(ok(route, 200, sc));
    }
    if (p === "/api/v1/rescue/my-destinations") return done(ok(route, 200, mine));
    if (p === "/api/v1/rescue/offers" && method === "GET")
      return done(ok(route, 200, mine.length ? this.offers.filter((o) => o.state === "open" && o.owner !== account) : []));
    if (p === "/api/v1/rescue/shipments" && method === "GET")
      return done(
        ok(
          route,
          200,
          this.shipments.filter((s) => s.farmer === account || s.buyer === account),
        ),
      );
    if (p === "/api/v1/rescue/standing-orders" && method === "GET")
      return done(
        ok(
          route,
          200,
          this.standing.filter((o) => o.account === account),
        ),
      );
    if (p === "/api/v1/rescue/standing-orders" && method === "POST") {
      const in_ = this.body<{ destinationId: string; kg: number; discountBps: number }>(route);
      const dest = mine.find((d) => d.id === in_.destinationId);
      if (!dest) return done(err(route, 403, "this account does not act for that destination"));
      const so: StandingOrder = {
        id: `so-${++this.seq}`,
        buyer: dest,
        discountBps: in_.discountBps,
        remainingKg: in_.kg,
        active: true,
        account,
        createdMs: this.nowMs,
        simulated: true,
      };
      this.standing = [so, ...this.standing];
      return done(ok(route, 201, so));
    }
    let m = p.match(/^\/api\/v1\/rescue\/standing-orders\/([^/]+)\/cancel$/);
    if (m) {
      const so = this.standing.find((o) => o.id === m![1] && o.account === account);
      if (!so) return done(err(route, 404, "not found"));
      so.active = false;
      return done(ok(route, 200, so));
    }
    m = p.match(/^\/api\/v1\/rescue\/offers\/([^/]+)\/accept$/);
    if (m) {
      const o = this.offers.find((x) => x.id === m![1]);
      if (!o || !mine.length) return done(err(route, 404, "not found"));
      if (o.state !== "open") return done(err(route, 409, "this offer is no longer open"));
      o.state = "accepted";
      o.winner = BUYER_DEST.id;
      return done(
        ok(route, 200, this.book(o.id, o.lotId, o.owner, account, o.kg, o.priceCentsPerT, o.kind === "clock" ? "buyer collects" : "Simulated carrier")),
      );
    }
    m = p.match(/^\/api\/v1\/rescue\/shipments\/([^/]+)\/inspect$/);
    if (m) {
      const s = this.shipments.find((x) => x.id === m![1]);
      if (!s || s.buyer !== account) return done(err(route, 404, "not found"));
      if (s.state !== "arrived" || s.escrow.state !== "held") return done(err(route, 409, "not allowed in the shipment's current state"));
      const in_ = this.body<InspectionInput>(route);
      if (!in_.grade) return done(err(route, 422, "grade is required (letters, digits, spaces, + or -; at most 20)"));
      const sp = s.escrow.spec;
      const reason = !gradeOK(in_.grade, sp.grade)
        ? `grade ${in_.grade} is below the agreed grade ${sp.grade}`
        : in_.defectBps > sp.maxDefectBps
          ? `${in_.defectBps / 100}% out of spec is above the agreed ${sp.maxDefectBps / 100}%`
          : undefined;
      s.state = "inspected";
      s.events = [...s.events, { ts: new Date(this.nowMs).toISOString(), state: "inspected", note: in_.note || `grade ${in_.grade}` }];
      const g = s.escrow.amountCents;
      const totals = reason ? s.escrow.totals : { ...NO_MOVES, releasedGoodsMinor: g, toSellerMinor: g, heldMinor: 0 };
      s.escrow = { ...s.escrow, state: reason ? "disputed" : "released", totals, inspection: { ...in_, passed: !reason, reason, tsMs: this.nowMs } };
      return done(ok(route, 200, s));
    }
    m = p.match(/^\/api\/v1\/rescue\/lots\/([^/]+)\/(options|withdraw|offers|sell|confirm|share)$/);
    const lot = m && this.lots.find((l) => l.id === m![1] && l.owner === account);
    if (!m || !lot) return done(err(route, 404, "not found"));
    const options = () => {
      const os = OPTIONS.map((o) => ({ ...o, lotId: lot.id }));
      if (this.standingOption)
        os.unshift({
          ...os[0]!,
          destId: "standing:so-9",
          destName: "Standing order: Simulated importer, Port Klang (Malaysia)",
          priceCentsPerT: 26_100,
          netCentsPerT: 9_546,
        });
      return os;
    };
    if (m[2] === "options") {
      const v: Valuation = {
        lot,
        options: options(),
        rejections: [{ destId: "crisps", reason: "cold-stored below the processor's minimum temperature" }],
        simulated: true,
      };
      return done(ok(route, 200, v));
    }
    if (m[2] === "offers" && method === "GET")
      return done(
        ok(
          route,
          200,
          this.offers.filter((o) => o.lotId === lot.id),
        ),
      );
    if (lot.status !== "open" || lot.kg <= 0) return done(err(route, 409, "not allowed in the lot's current state"));
    if (m[2] === "withdraw") {
      lot.status = "withdrawn";
      return done(ok(route, 200, lot));
    }
    if (m[2] === "confirm") {
      const kgLeft = this.body<{ kgLeft?: number }>(route).kgLeft;
      if (kgLeft && (kgLeft > lot.kg || kgLeft < 100)) return done(err(route, 422, `invalid request: kgLeft must be 100 kg up to the ${lot.kg} kg left`));
      if (kgLeft) lot.kg = kgLeft;
      lot.freshness = { ...(lot.freshness ?? fresh("urgent", 0, 26 * 24)), status: "urgent", tradable: true, ageMinutes: 0 };
      return done(ok(route, 200, lot));
    }
    if (m[2] === "share") {
      const in_ = this.body<{ kg: number; askCentsPerT: number }>(route);
      if (this.listings.some((l) => l.lotId === lot.id && l.state === "listed"))
        return done(err(route, 422, "invalid request: the lot is already listed on the exchange"));
      const kg = in_.kg || lot.kg;
      const l: Listing & { owner: string } = {
        id: `xl-${++this.seq}`,
        owner: account,
        lotId: lot.id,
        product: lot.product,
        contractLots: 0,
        board: "rescue_board",
        kg,
        askCentsPerT: in_.askCentsPerT,
        state: "listed",
        expiresMs: lot.freshness?.expiresAtMs ?? this.nowMs,
        createdMs: this.nowMs,
        lot: { ...FEED[1]!, id: lot.id, product: lot.product, kg, freshness: lot.freshness },
        fees: { sellerFeeCentsPerT: 0, buyerFeeCentsPerT: 0, waiver: "farmer_first_year" },
        kind: "live",
        simulated: true,
      };
      this.listings = [l, ...this.listings];
      return done(ok(route, 201, l));
    }
    if (m[2] === "sell") {
      const opt = options().find((o) => o.destId === this.body<{ destId: string }>(route).destId);
      if (!opt) return done(err(route, 409, "that standing order is no longer open"));
      const d = this.book(opt.destId, lot.id, account, BUYER, lot.kg, opt.priceCentsPerT, "Simulated carrier");
      lot.soldKg = (lot.soldKg ?? 0) + lot.kg;
      lot.kg = 0;
      lot.status = "sold";
      return done(ok(route, 200, d));
    }
    const in_ = this.body<OfferInput>(route);
    const kg = in_.kg || lot.kg;
    const buyers = options()
      .filter((o) => !o.fallback && !o.destId.startsWith("standing:"))
      .slice(0, 3)
      .map((o) => ({ destId: o.destId, name: o.destName, kind: o.kind, priceCentsPerT: o.priceCentsPerT, netCentsPerT: o.netCentsPerT }));
    const feed: FeedItem = { ...FEED[1]!, id: lot.id, product: lot.product, kg };
    const o: Offer & { lotId: string; owner: string } = {
      id: `offer-${++this.seq}`,
      lotId: lot.id,
      owner: account,
      kind: in_.kind,
      state: "open",
      kg,
      lot: feed,
      expiresMs: this.nowMs + in_.ttlMinutes * 60_000,
      createdMs: this.nowMs,
      priceCentsPerT: in_.kind === "instant" ? buyers[0]!.priceCentsPerT : OPTIONS[0]!.netCentsPerT,
      buyers: in_.kind === "instant" ? buyers : undefined,
      floorCentsPerT: in_.kind === "clock" ? lot.floorCentsPerT : undefined,
      simulated: true,
    };
    this.offers = [o, ...this.offers];
    return done(ok(route, 201, o));
  }
}

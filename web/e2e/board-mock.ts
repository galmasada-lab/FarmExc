import type { Route } from "@playwright/test";
import type { Bid, Deal, Listing, Terms } from "../lib/board";

// Mock of the offer board, exchange rates and farm-gate price (api/board.go, api/fx.go,
// api/farmgate.go), shaped like the server's answers. Dates follow FIXED_NOW (4 Dec 2026).

const json = (route: Route, status: number, body: unknown) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ mode: "simulation", ...(status < 300 ? { data: body } : { error: body }) }) });

const TERMS: Terms = {
  incoterm: "FCA",
  place: "Nakuru farm gate",
  packaging: "bag90",
  deliverFrom: "2026-12-10",
  deliverTo: "2026-12-24",
  paymentMethod: "escrow_on_inspection",
  payDays: 3,
  inspectionHours: 72,
  tolerancePct: 5,
  remedy: "price_discount",
  grade: "Grade 2",
  quality: { moisture_pct: 1350 },
};

export const FX = {
  rates: {
    USD: { currency: "USD", day: "2026-12-03", perUsd: 1_000_000, source: "fixed", digits: 2 },
    KES: { currency: "KES", day: "2026-12-03", perUsd: 129_250_000, source: "erapi", digits: 2 },
    ILS: { currency: "ILS", day: "2026-12-03", perUsd: 3_600_000, source: "ecb", digits: 2 },
    EUR: { currency: "EUR", day: "2026-12-03", perUsd: 952_381, source: "ecb", digits: 2 },
    TWD: { currency: "TWD", day: "2026-12-03", perUsd: 32_000_000, source: "erapi", digits: 2 },
    MYR: { currency: "MYR", day: "2026-12-03", perUsd: 4_450_000, source: "ecb", digits: 2 },
  },
  countries: { KE: "KES", IL: "ILS", US: "USD", FR: "EUR" },
  attributions: ["Euro foreign exchange reference rates, European Central Bank", "Rates By Exchange Rate API (https://www.exchangerate-api.com)"],
  updated: "2026-12-03",
};

const QUALITY = {
  product: "Maize (corn)",
  spec: {
    group: "cereals",
    params: [
      { code: "moisture_pct", label: "Moisture", unit: "%", limit: "max", typical: 1400, hi: 9000 },
      { code: "aflatoxin_ppb", label: "Aflatoxin", unit: "ppb", limit: "max", typical: 1000, hi: 100000 },
    ],
    grades: ["Grade 1", "Grade 2", "Grade 3", "Feed grade"],
    standards: ["Codex CXS 153-1985 (maize)"],
  },
  certifications: ["globalgap", "organic_eu"],
  incoterms: ["EXW", "FCA", "FOB", "CIF", "DAP"],
  packaging: ["bulk", "bag90"],
};

export class BoardMock {
  listings: (Listing & { owner: string })[] = [
    {
      id: "bl_maize1",
      side: "sell",
      owner: "farmer-wanjiru",
      fao: 56,
      product: "Maize (corn)",
      group: "cereals",
      variety: "white",
      country: "KE",
      region: "Nakuru",
      qtyKg: 45_000,
      minKg: 9_000,
      leftKg: 45_000,
      currency: "KES",
      unit: "bag90",
      priceType: "fixed",
      priceMinorPerT: 4_200_000,
      forward: false,
      terms: TERMS,
      note: "Dry, cleaned, stored in a hermetic store.",
      status: "open",
      createdAt: "2026-12-03T08:00:00Z",
      expiresAt: "2027-01-02T08:00:00Z",
      bids: 0,
    },
    {
      id: "bl_tom1",
      side: "buy",
      owner: "shuk-buyer",
      fao: 388,
      product: "Tomatoes",
      group: "vegetables",
      country: "IL",
      qtyKg: 2_000,
      minKg: 2_000,
      leftKg: 2_000,
      currency: "ILS",
      unit: "kg",
      priceType: "open",
      forward: true,
      harvestDate: "2027-01-20",
      terms: { ...TERMS, incoterm: "DAP", place: "Tel Aviv wholesale market", packaging: "crate", deliverFrom: "2027-01-25", deliverTo: "2027-02-05", paymentMethod: "escrow_on_delivery", remedy: "return", grade: "UNECE Class I", quality: { size_mm: 5700 } },
      status: "open",
      createdAt: "2026-12-02T08:00:00Z",
      expiresAt: "2027-01-01T08:00:00Z",
      bids: 0,
    },
  ];
  bids: Bid[] = [];
  deals: Deal[] = [];
  private n = 0;

  private view(l: Listing & { owner: string }, who: string | null): Listing {
    const bids = this.bids.filter((b) => b.listingId === l.id && b.status === "open").length;
    const mine = who === l.owner;
    return { ...l, owner: mine ? l.owner : undefined, mine, bids } as Listing;
  }

  async handle(route: Route, url: URL, method: string, who: string | null): Promise<boolean> {
    const p = url.pathname;
    if (p === "/api/v1/fx") return json(route, 200, FX), true;
    if (p === "/api/v1/farmgate") {
      if (url.searchParams.get("country") !== "KE") return json(route, 404, "no official producer or wholesale price for this product in this country yet"), true;
      return (
        json(route, 200, {
          country: "KE",
          fao: Number(url.searchParams.get("fao")),
          currency: "KES",
          basis: "wholesale",
          marketMinorPerKg: 5200,
          transportMinorPerKg: 124,
          commissionMinorPerKg: 260,
          farmexcFeeMinorPerKg: 0,
          netMinorPerKg: 4816,
          km: Number(url.searchParams.get("km") ?? 50),
          loadKg: 5000,
          commissionPct: 5,
          stages: [{ stage: "wholesale", currency: "KES", minorPerKg: 5200, series: 2, newest: "2026-12-01", sources: ["wfp"], attribution: ["Source: World Food Programme (WFP) VAM, via HDX"] }],
          estimate: "Trucking is an estimate from FarmExc's road rate table; the market price is the median of official prices in the last 45 days.",
        }),
        true
      );
    }
    if (!p.startsWith("/api/v1/board/")) return false;
    if (p === "/api/v1/board/quality") return json(route, 200, QUALITY), true;
    if (p === "/api/v1/board/listings" && method === "GET") {
      const side = url.searchParams.get("side");
      const fao = Number(url.searchParams.get("fao") ?? 0);
      const country = url.searchParams.get("country");
      const ls = this.listings.filter((l) => l.status === "open" && (!side || l.side === side) && (!fao || l.fao === fao) && (!country || l.country === country));
      return json(route, 200, ls.map((l) => this.view(l, who))), true;
    }
    if (!who) return json(route, 401, "missing bearer token"), true;
    if (p === "/api/v1/board/listings" && method === "POST") {
      const b = JSON.parse(route.request().postData() ?? "{}");
      const l = { ...b, id: `bl_new${++this.n}`, owner: who, product: b.fao === 56 ? "Maize (corn)" : "Product", group: "cereals", leftKg: b.qtyKg, minKg: b.minKg ?? b.qtyKg, forward: !!b.harvestDate, status: "open", createdAt: "2026-12-04T12:00:00Z", expiresAt: "2027-01-03T12:00:00Z", bids: 0 };
      this.listings.unshift(l);
      return json(route, 201, this.view(l, who)), true;
    }
    if (p === "/api/v1/board/mine") {
      return json(route, 200, { listings: this.listings.filter((l) => l.owner === who).map((l) => this.view(l, who)), bids: this.bids.filter((b) => b.party === who), deals: this.deals.filter((d) => d.buyer === who || d.seller === who) }), true;
    }
    let m = p.match(/^\/api\/v1\/board\/listings\/([^/]+)\/bids$/);
    if (m) {
      const l = this.listings.find((x) => x.id === m![1]);
      if (!l) return json(route, 404, "not found"), true;
      if (method === "GET") return json(route, 200, this.bids.filter((b) => b.listingId === l.id && (who === l.owner || b.party === who))), true;
      const r = JSON.parse(route.request().postData() ?? "{}");
      const party = who === l.owner ? r.party : who;
      const prev = this.bids.find((b) => b.listingId === l.id && b.party === party && b.status === "open");
      if (prev) prev.status = "countered";
      const bid: Bid = { id: `bb_${++this.n}`, listingId: l.id, party, by: who === l.owner ? "owner" : "party", qtyKg: r.qtyKg, priceMinorPerT: r.priceMinorPerT, terms: r.terms ?? prev?.terms ?? l.terms, note: r.note, status: "open", at: `2026-12-04T12:00:0${this.n}Z`, replyTo: prev?.id };
      this.bids.push(bid);
      return json(route, 201, bid), true;
    }
    m = p.match(/^\/api\/v1\/board\/bids\/([^/]+)\/(accept|reject|withdraw)$/);
    if (m) {
      const b = this.bids.find((x) => x.id === m![1]);
      if (!b) return json(route, 404, "not found"), true;
      const l = this.listings.find((x) => x.id === b.listingId)!;
      if (m[2] === "accept") {
        b.status = "accepted";
        l.leftKg -= b.qtyKg;
        if (l.leftKg < l.minKg) l.status = "closed";
        const d: Deal = { id: `bd_${++this.n}`, listingId: l.id, bidId: b.id, seller: l.side === "sell" ? l.owner : b.party!, buyer: l.side === "sell" ? b.party! : l.owner, fao: l.fao, product: l.product, qtyKg: b.qtyKg, priceMinorPerT: b.priceMinorPerT, currency: l.currency, amountMinor: Math.round((b.qtyKg * b.priceMinorPerT) / 1000), terms: b.terms, forward: l.forward, escrowId: "esc_mock1", createdAt: "2026-12-04T12:00:00Z" };
        this.deals.push(d);
        return json(route, 200, { bid: b, deal: d }), true;
      }
      b.status = m[2] === "reject" ? "rejected" : "withdrawn";
      return json(route, 200, { bid: b, deal: null }), true;
    }
    return json(route, 404, "not found"), true;
  }
}

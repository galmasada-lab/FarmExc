import type { Route } from "@playwright/test";
import type { Inquiry, LandListing } from "../lib/land";
import type { FinanceOffer, FinanceRequest, InputOffer, InputOrder, Voucher } from "../lib/inputs";

// Mock of the land desk and the inputs desk (api/land.go, api/inputs.go), shaped like the
// server's answers. The rules themselves are tested in Go (packages land and inputs).

const json = (route: Route, status: number, body: unknown) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ mode: "simulation", ...(status < 300 ? { data: body } : { error: body }) }) });

const DISCLAIMER = "FarmExc does not verify land title, hold deposits or offer investments. Check title with the land registry and a lawyer before you pay anything. Simulation mode: no money moves.";
const FIN_DISCLAIMER = "Simulation: FarmExc does not lend money and vouchers have no cash value.";

export class LandMock {
  land: (LandListing & { owner: string })[] = [
    {
      id: "ld_lease1",
      kind: "lease",
      owner: "owner-kamau",
      title: "40 ha irrigated maize land near Nakuru",
      country: "KE",
      region: "Nakuru",
      areaHaE1: 400,
      currency: "KES",
      priceMinor: 1_500_000,
      priceBasis: "per_ha_year",
      leaseYears: 5,
      water: "irrigated_river",
      soil: "Deep red loam",
      suitable: [
        { fao: 56, name: "Maize (corn)" },
        { fao: 116, name: "Potatoes" },
      ],
      titleStatus: "registered_freehold",
      latE1: -3,
      lonE1: 360,
      status: "open",
      inquiries: 0,
      createdAt: "2026-12-01T08:00:00Z",
      expiresAt: "2027-05-30T08:00:00Z",
      disclaimer: DISCLAIMER,
    },
    {
      id: "ld_part1",
      kind: "partnership",
      owner: "farmer-wanjiru",
      title: "Avocado orchard expansion",
      country: "KE",
      region: "Murang'a",
      areaHaE1: 120,
      currency: "USD",
      water: "drip",
      titleStatus: "registered_leasehold",
      partnership: { seekingMinor: 8_000_000, structure: "crop_share", sharePct: 30, years: 7, plan: "Drip lines and 1,200 Hass seedlings.", crops: [572] },
      status: "open",
      inquiries: 1,
      createdAt: "2026-12-02T08:00:00Z",
      expiresAt: "2027-05-31T08:00:00Z",
      disclaimer: DISCLAIMER,
    },
  ];
  inquiries: Inquiry[] = [];
  offers: InputOffer[] = [
    {
      id: "io_seed1",
      supplier: "agro-dealer",
      category: "seed",
      name: "Hybrid maize H614",
      brand: "Kenya Seed",
      countries: ["KE", "UG"],
      unit: "kg",
      currency: "KES",
      priceMinor: 45_000,
      minQty: 10,
      leadDays: 3,
      certified: "KEPHIS certified lot 2026-118",
      status: "open",
      createdAt: "2026-12-01T08:00:00Z",
    },
  ];
  vouchers: Voucher[] = [
    {
      id: "iv_1",
      sponsor: "fund-1",
      farmer: "farmer-amina",
      currency: "KES",
      amountMinor: 600_000,
      remainingMinor: 600_000,
      categories: ["seed"],
      note: "Seed recovery programme",
      createdAt: "2026-12-01T08:00:00Z",
      expiresAt: "2027-03-31T08:00:00Z",
    },
  ];
  orders: InputOrder[] = [];
  requests: (FinanceRequest & { farmer: string })[] = [
    {
      id: "fr_1",
      farmer: "farmer-wanjiru",
      country: "KE",
      currency: "KES",
      amountMinor: 40_000_000,
      purpose: "Seed and fertiliser for 8 ha of maize",
      tenorDays: 180,
      collateral: { listingId: "bl_x", product: "Maize (corn)", qtyKg: 20_000, harvestDate: "2027-06-01", valueMinor: 100_000_000, advancePct: 40 },
      status: "open",
      offers: 0,
      createdAt: "2026-12-02T08:00:00Z",
      disclaimer: FIN_DISCLAIMER,
    },
  ];
  finOffers: FinanceOffer[] = [];
  keys: { id: string; account: string; name: string; scope: "read" | "trade"; hint: string; createdMs: number; revokedMs?: number }[] = [];

  async keysHandle(route: Route, p: string, method: string, who: string | null): Promise<boolean> {
    if (!who) return json(route, 401, "missing bearer token").then(() => true);
    if (method === "GET" && p === "/api/v1/apikeys") return json(route, 200, this.keys.filter((k) => k.account === who)).then(() => true);
    if (method === "POST" && p === "/api/v1/apikeys") {
      const b = route.request().postDataJSON();
      const id = `${this.keys.length + 1}`.padStart(16, "0");
      const k = { id, account: who, name: b.name, scope: b.scope, hint: `fxk_${id}_…`, createdMs: 1_796_000_000_000 };
      this.keys.push(k);
      return json(route, 201, { ...k, key: `fxk_${id}_${"ab".repeat(32)}` }).then(() => true);
    }
    const rv = /^\/api\/v1\/apikeys\/([^/]+)\/revoke$/.exec(p);
    if (method === "POST" && rv) {
      const k = this.keys.find((x) => x.id === rv[1] && x.account === who);
      if (!k) return json(route, 404, "not found").then(() => true);
      k.revokedMs = 1_796_000_100_000;
      return json(route, 200, k).then(() => true);
    }
    return json(route, 404, "not found").then(() => true);
  }

  async handle(route: Route, url: URL, method: string, who: string | null): Promise<boolean> {
    const p = url.pathname;
    if (p.startsWith("/api/v1/apikeys")) return this.keysHandle(route, p, method, who);
    if (!p.startsWith("/api/v1/land/") && !p.startsWith("/api/v1/inputs/") && !p.startsWith("/api/v1/finance/")) return false;
    const body = () => route.request().postDataJSON() ?? {};
    if (method === "GET" && p === "/api/v1/land/listings") {
      const kind = url.searchParams.get("kind");
      const view = this.land
        .filter((l) => l.status === "open" && (!kind || l.kind === kind))
        .reverse()
        .map(({ owner, ...l }) => (owner === who ? { ...l, owner, mine: true } : l));
      await json(route, 200, view);
      return true;
    }
    if (method === "GET" && p === "/api/v1/finance/requests") {
      await json(route, 200, this.requests.filter((r) => r.status === "open").map(({ farmer, ...r }) => (farmer === who ? { ...r, farmer, mine: true } : r)));
      return true;
    }
    if (method === "GET" && p === "/api/v1/inputs/offers") {
      const c = url.searchParams.get("category");
      await json(route, 200, this.offers.filter((o) => o.status === "open" && (!c || o.category === c)).map((o) => ({ ...o, mine: o.supplier === who })));
      return true;
    }
    if (!who) {
      await json(route, 401, "missing bearer token");
      return true;
    }
    if (method === "GET" && p === "/api/v1/land/mine") {
      await json(route, 200, {
        listings: this.land.filter((l) => l.owner === who),
        received: this.inquiries.filter((q) => this.land.find((l) => l.id === q.listingId)?.owner === who),
        sent: this.inquiries.filter((q) => q.party === who),
      });
      return true;
    }
    if (method === "POST" && p === "/api/v1/land/listings") {
      const b = body();
      const l = { ...b, id: `ld_${this.land.length + 1}`, owner: who, status: "open", inquiries: 0, createdAt: "2026-12-04T12:00:00Z", expiresAt: "2027-06-02T12:00:00Z", disclaimer: DISCLAIMER, suitable: [] };
      this.land.push(l);
      await json(route, 201, { ...l, mine: true });
      return true;
    }
    const inq = /^\/api\/v1\/land\/listings\/([^/]+)\/inquiries$/.exec(p);
    if (method === "POST" && inq) {
      const l = this.land.find((x) => x.id === inq[1]);
      if (!l) return json(route, 404, "not found").then(() => true);
      const b = body();
      const q: Inquiry = { id: `lq_${this.inquiries.length + 1}`, listingId: l.id, listing: l.title, party: who, message: b.message, offerMinor: b.offerMinor, currency: l.currency, visit: b.visit, status: "open", createdAt: "2026-12-04T12:00:00Z" };
      this.inquiries.push(q);
      l.inquiries++;
      await json(route, 201, q);
      return true;
    }
    if (method === "GET" && p === "/api/v1/inputs/mine") {
      await json(route, 200, {
        offers: this.offers.filter((o) => o.supplier === who),
        orders: this.orders.filter((o) => o.farmer === who),
        incoming: this.orders.filter((o) => o.supplier === who),
        vouchers: this.vouchers.filter((v) => v.farmer === who),
        vouchersGiven: this.vouchers.filter((v) => v.sponsor === who),
      });
      return true;
    }
    const ord = /^\/api\/v1\/inputs\/offers\/([^/]+)\/orders$/.exec(p);
    if (method === "POST" && ord) {
      const of = this.offers.find((o) => o.id === ord[1])!;
      const b = body();
      const total = b.qty * of.priceMinor;
      const v = this.vouchers.find((x) => x.id === b.voucherId);
      const paid = v ? Math.min(v.remainingMinor, total) : 0;
      if (v) v.remainingMinor -= paid;
      const o: InputOrder = { id: `ir_${this.orders.length + 1}`, offerId: of.id, input: of.name, category: of.category, farmer: who, supplier: of.supplier, qty: b.qty, unit: of.unit, currency: of.currency, priceMinor: of.priceMinor, totalMinor: total, voucherId: v?.id, voucherMinor: paid, dueMinor: total - paid, country: b.country, place: b.place, status: "requested", createdAt: "2026-12-04T12:00:00Z" };
      this.orders.push(o);
      await json(route, 201, o);
      return true;
    }
    if (method === "GET" && p === "/api/v1/finance/mine") {
      const mine = this.requests.filter((r) => r.farmer === who);
      await json(route, 200, {
        requests: mine.map((r) => ({ ...r, mine: true })),
        received: this.finOffers.filter((o) => mine.some((r) => r.id === o.requestId)),
        made: this.finOffers.filter((o) => o.funder === who),
      });
      return true;
    }
    const fo = /^\/api\/v1\/finance\/requests\/([^/]+)\/offers$/.exec(p);
    if (method === "POST" && fo) {
      const r = this.requests.find((x) => x.id === fo[1])!;
      const b = body();
      const interest = Number((BigInt(r.amountMinor) * BigInt(b.rateBpsYear) * BigInt(r.tenorDays) + 1_825_000n) / 3_650_000n);
      const o: FinanceOffer = { id: `fo_${this.finOffers.length + 1}`, requestId: r.id, funder: who, rateBpsYear: b.rateBpsYear, feeMinor: b.feeMinor, currency: r.currency, interestMinor: interest, repayMinor: r.amountMinor + interest + b.feeMinor, costBpsYear: b.rateBpsYear, status: "open", createdAt: "2026-12-04T12:00:00Z" };
      this.finOffers.push(o);
      r.offers++;
      await json(route, 201, o);
      return true;
    }
    await json(route, 404, "not found");
    return true;
  }
}

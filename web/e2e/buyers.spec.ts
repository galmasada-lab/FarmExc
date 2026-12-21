import { expect, test, type Page, type Route } from "@playwright/test";
import { WIDTHS, axeViolations, layoutProblems, open } from "./checks";
import { mockApi } from "./fixtures";
import type { Checklist, Deal, SupplierProfile } from "../lib/buyerTrust";

// Buyer trust screens: landed cost with the lane's documents (/landed-cost/), the deal documents
// workflow (/deals/) and the supplier profile (/suppliers/). The server's rules are tested in Go
// (tradedocs, sanctions, suppliers, api); these check the screens against fixed replies.

const sim = (route: Route, status: number, data: unknown) =>
  route.fulfill({ status, contentType: "application/json", body: JSON.stringify(status < 400 ? { mode: "simulation", data } : { mode: "simulation", error: data }) });

const FX = {
  rates: {
    MYR: { currency: "MYR", day: "2026-12-03", perUsd: 4_500_000, source: "ecb", digits: 2 },
    EUR: { currency: "EUR", day: "2026-12-03", perUsd: 920_000, source: "ecb", digits: 2 },
  },
  countries: { MY: "MYR", DE: "EUR", BD: "BDT" },
  attributions: ["European Central Bank reference rates"],
};

async function routeBuyer(page: Page, extra?: (route: Route, url: URL, method: string) => Promise<boolean>) {
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (extra && (await extra(route, url, method))) return;
    if (url.pathname === "/api/v1/fx") return sim(route, 200, FX);
    if (url.pathname === "/api/v1/trade-docs/requirements") {
      const dest = url.searchParams.get("destination");
      const docs =
        url.searchParams.get("origin") === dest
          ? []
          : [
              { code: "certificate_of_origin", name: "Certificate of origin", issuer: "Chamber of commerce", purpose: "", reason: "Customs at destination need the origin to apply the right duty" },
              { code: "phytosanitary_certificate", name: "Phytosanitary certificate", issuer: "National plant protection organisation", purpose: "", reason: "Plants crossing a border need it (IPPC)" },
            ];
      return sim(route, 200, { origin: url.searchParams.get("origin"), destination: dest, category: "fresh_produce", documents: docs, note: "Default checklist." });
    }
    if (url.pathname === "/api/v1/trade-docs/catalog")
      return sim(route, 200, {
        documents: [
          { code: "phytosanitary_certificate", name: "Phytosanitary certificate", issuer: "NPPO", purpose: "" },
          { code: "certificate_of_origin", name: "Certificate of origin", issuer: "Chamber", purpose: "" },
          { code: "weight_certificate", name: "Weight certificate", issuer: "Surveyor", purpose: "" },
        ],
        categories: [],
      });
    return route.fallback();
  });
}

test("landed cost: FOB offer to Malaysia in ringgit, with the documents the seller owes", async ({ page }) => {
  await mockApi(page);
  await routeBuyer(page);
  await open(page, "/landed-cost/", 1280);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Landed cost and import documents");
  // 25 t × $300 FOB + $1,500 freight + 0.3% insurance on 110% + $400 port + $250 delivery, in MYR at 4.5
  // (the mock's escrow fee is paid by the seller, so no buyer fee).
  const lc = page.getByTestId("landed-cost");
  await expect(lc.getByText("Goods (FOB price)")).toBeVisible();
  await expect(page.getByTestId("landed-total")).toContainText("43,558.65");
  await expect(page.getByTestId("landed-per-tonne")).toContainText("1,742.35");
  const docs = page.getByTestId("required-docs");
  await expect(docs.getByText("Phytosanitary certificate")).toBeVisible();
  await expect(docs.getByText(/release conditions/)).toBeVisible();
  // CIF leaves freight and insurance in the price.
  await page.getByLabel("Delivery term (Incoterm)").selectOption("CIF");
  await expect(lc.getByText("International freight", { exact: true })).toHaveCount(0);
  await expect(lc.getByText(/Already in the CIF price: export clearance, international freight, insurance/)).toBeVisible();
  // Domestic: no documents by default.
  await page.getByLabel("From (origin)").selectOption("MY");
  await expect(docs.getByText(/None by default/)).toBeVisible();
  // Bad input is explained, not computed.
  await page.getByLabel("Quantity (tonnes)").fill("lots");
  await expect(lc.getByRole("status")).toHaveText("Enter the quantity in tonnes.");
  expect(await axeViolations(page)).toEqual([]);
});

for (const w of WIDTHS) {
  test(`landed cost has no layout problems at ${w}px`, async ({ page }) => {
    await mockApi(page);
    await routeBuyer(page);
    await open(page, "/landed-cost/", w);
    await expect(page.getByTestId("landed-total")).toBeVisible();
    expect(await layoutProblems(page)).toEqual([]);
  });
}

const deal: Deal = {
  id: "esc_1a2b",
  reference: { kind: "direct", dealId: "d-1" },
  buyer: "buyer1",
  seller: "coop1",
  amountMinor: 750_000,
  currency: "USD",
  status: "funded",
  terms: { incoterm: "FOB", requiredMilestones: ["certificate_of_origin", "phytosanitary_certificate"], corridor: { origin: "BD", destination: "MY", product: "Potatoes" } },
  createdAt: "2026-12-03T10:00:00Z",
};

function checklist(state: "submitted" | "accepted"): Checklist {
  const doc = {
    id: 7,
    dealId: deal.id,
    type: "phytosanitary_certificate",
    issuer: "Plant Quarantine Wing",
    number: "PQ-42",
    issuedOn: "2026-12-02",
    sha256: "ab".repeat(32),
    submittedBy: "coop1",
    submittedMs: 1,
    status: state,
  };
  return {
    dealId: deal.id,
    buyer: "buyer1",
    seller: "coop1",
    escrowStatus: "funded",
    corridor: deal.terms.corridor,
    items: [
      { code: "certificate_of_origin", name: "Certificate of origin", issuer: "", purpose: "", reason: "Customs need it", required: true, status: "missing", inEscrow: false },
      { code: "phytosanitary_certificate", name: "Phytosanitary certificate", issuer: "", purpose: "", reason: "IPPC", required: true, status: state, inEscrow: state === "accepted", document: doc },
    ],
    waiting: state === "accepted" ? ["certificate_of_origin"] : ["certificate_of_origin", "phytosanitary_certificate"],
    history: [doc],
  };
}

async function routeDeal(page: Page, state: { doc: "submitted" | "accepted"; handedIn: Record<string, string> | null }) {
  await routeBuyer(page, async (route, url, method) => {
    if (url.pathname === "/api/v1/deals") return (await sim(route, 200, [deal]), true);
    if (url.pathname === `/api/v1/deals/${deal.id}/documents` && method === "GET") return (await sim(route, 200, checklist(state.doc)), true);
    if (url.pathname === `/api/v1/deals/${deal.id}/documents/7/decide`) {
      const b = JSON.parse(route.request().postData() ?? "{}");
      if (b.accept) state.doc = "accepted";
      return (await sim(route, 200, { ...checklist(state.doc).history[0] }), true);
    }
    if (url.pathname === `/api/v1/deals/${deal.id}/documents` && method === "POST") {
      state.handedIn = JSON.parse(route.request().postData() ?? "{}");
      return (await sim(route, 201, { id: 8 }), true);
    }
    return false;
  });
}

test("buyer checks the seller's documents and accepts one", async ({ page }) => {
  const state = { doc: "submitted" as "submitted" | "accepted", handedIn: null };
  await mockApi(page, { signedIn: "buyer1" });
  await routeDeal(page, state);
  await open(page, "/deals/", 1280);
  const docs = page.getByTestId("deal-docs");
  await expect(docs.getByRole("status")).toHaveText("Payment to the seller waits for 2 documents.");
  await expect(page.getByRole("link", { name: "coop1" })).toHaveAttribute("href", "/suppliers/?account=coop1");
  await docs.getByRole("button", { name: "Send back" }).click();
  await expect(docs.getByRole("alert")).toContainText("Tell the seller what to fix");
  await docs.getByRole("button", { name: "Accept" }).click();
  await expect(docs.getByText("Phytosanitary certificate accepted.")).toBeVisible();
  await expect(docs.getByRole("status")).toHaveText("Payment to the seller waits for 1 document.");
  expect(await axeViolations(page)).toEqual([]);
});

test("seller hands in a document: only its fingerprint leaves the browser", async ({ page }) => {
  const state: { doc: "submitted" | "accepted"; handedIn: Record<string, string> | null } = { doc: "accepted", handedIn: null };
  await mockApi(page, { signedIn: "coop1" });
  await routeDeal(page, state);
  await open(page, "/deals/", 375);
  const form = page.getByTestId("hand-in");
  await expect(form.getByLabel("Document", { exact: true })).toHaveValue("certificate_of_origin");
  await form.getByLabel("Issued by").fill("Dhaka Chamber of Commerce");
  await form.getByLabel("Certificate number").fill("CO-77");
  await form.getByLabel("Issue date").fill("2026-12-02");
  await form.getByRole("button", { name: "Hand in" }).click();
  await expect(form.getByText(/Choose the document file/)).toBeVisible();
  await form.getByLabel(/The document file/).setInputFiles({ name: "origin.pdf", mimeType: "application/pdf", buffer: Buffer.from("abc") });
  await expect(form.getByText(/ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad/)).toBeVisible();
  await form.getByRole("button", { name: "Hand in" }).click();
  await expect(page.getByText("Document handed in.")).toBeVisible();
  expect(state.handedIn).toEqual({
    type: "certificate_of_origin",
    issuer: "Dhaka Chamber of Commerce",
    number: "CO-77",
    issuedOn: "2026-12-02",
    sha256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
  });
  expect(await layoutProblems(page)).toEqual([]);
});

test("deals page asks a signed-out visitor to sign in", async ({ page }) => {
  await mockApi(page);
  await open(page, "/deals/", 375);
  await expect(page.getByRole("link", { name: "Sign in or open an account" })).toBeVisible();
});

test("supplier profile shows verification, screening and track record, never prices", async ({ page }) => {
  const sp: SupplierProfile = {
    account: "coop1",
    name: "Bogura Potato Growers",
    accountType: "cooperative",
    country: "BD",
    verified: true,
    verifiedMs: Date.UTC(2026, 10, 2),
    memberSinceMs: Date.UTC(2026, 9, 1),
    screening: { clear: true, checkedMs: Date.UTC(2026, 11, 3), lists: ["un", "eu", "ofac"] },
    deals: { total: 5, completed: 4, open: 1, refunded: 0, cancelled: 0, disputed: 1 },
    rescue: { sales: 3, released: 3, disputed: 0 },
    documents: { submitted: 9, accepted: 8, rejected: 1, firstTimePct: 87 },
    certificates: [{ type: "organic_certificate", issuer: "Control Union", issuedOn: "2026-11-01", acceptedMs: Date.UTC(2026, 10, 20) }],
    simulated: true,
  };
  await mockApi(page);
  await routeBuyer(page, async (route, url) => {
    if (url.pathname === "/api/v1/suppliers/coop1") return (await sim(route, 200, sp), true);
    if (url.pathname === "/api/v1/suppliers/ghost") return (await sim(route, 404, "supplier not found"), true);
    return false;
  });
  await open(page, "/suppliers/?account=coop1", 1280);
  const p = page.getByTestId("supplier-profile");
  await expect(p.getByRole("heading", { level: 1 })).toHaveText("Bogura Potato Growers");
  await expect(p.getByText("Identity verified 2026-11-02")).toBeVisible();
  await expect(p.getByText(/Sanctions screened 2026-12-03: clear \(UN Security Council, European Union, US Treasury \(OFAC\)\)/)).toBeVisible();
  await expect(page.getByTestId("track-record")).toHaveText("7 deals completed · 1 disputed · documents right first time 87%");
  await expect(p.getByText(/Organic certificate/)).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
  expect(await layoutProblems(page)).toEqual([]);
  await open(page, "/suppliers/?account=ghost", 375);
  await expect(page.getByText(/No supplier with this account/)).toBeVisible();
});

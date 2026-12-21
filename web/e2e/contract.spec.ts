import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { boardOf, landOf, mockApi } from "./fixtures";

// The standard sale contract (a draft for lawyer review) and the buyer API page with its keys.

test("the blank contract is marked as a draft for lawyer review", async ({ page }) => {
  await mockApi(page);
  await open(page, "/contracts/standard/", 1280);
  await expect(page.getByTestId("draft-notice")).toContainText("DRAFT FOR LAWYER REVIEW");
  await expect(page.getByTestId("draft-notice")).toContainText("not legal advice");
  const c = page.getByTestId("contract");
  await expect(c.locator("ol > li")).toHaveCount(17);
  await expect(c).toContainText("Seller: [____]");
  await expect(page.getByText("What the lawyer needs to decide")).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
});

test("a party's deal fills the contract", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "mill-co" });
  const board = boardOf.get(ex)!;
  const l = board.listings[0]!;
  board.deals.push({
    id: "bd_77",
    listingId: l.id,
    bidId: "bb_1",
    seller: l.owner,
    buyer: "mill-co",
    fao: l.fao,
    product: l.product,
    qtyKg: 45_000,
    priceMinorPerT: 4_200_000,
    currency: "KES",
    amountMinor: 189_000_000,
    terms: l.terms,
    forward: false,
    escrowId: "esc_mock1",
    documents: ["certificate_of_origin"],
    createdAt: "2026-12-04T12:00:00Z",
  });
  await open(page, "/contracts/standard/?deal=bd_77", 1280);
  const c = page.getByTestId("contract");
  await expect(c).toContainText("Reference FX-SC1/bd_77");
  await expect(c).toContainText("FarmExc account mill-co");
  await expect(c).toContainText("45 tonnes (45,000 kg), 5% more or less");
  await expect(c).toContainText("FCA Nakuru farm gate");
  await expect(c).toContainText("Certificate of origin");
  await expect(c).toContainText("after the inspection period ends");
  await page.getByLabel("Fill from your deal").selectOption("");
  await expect(c).toContainText("Seller: [____]");
});

test("a buyer makes a read key, sees it once, and revokes it", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "mill-co" });
  await open(page, "/developers/", 1280);
  await expect(page.locator("code", { hasText: /^GET \/api\/v1\/board\/listings$/ })).toBeVisible();
  const keys = page.getByTestId("api-keys");
  await keys.getByLabel("Key name").fill("ERP purchasing");
  await keys.getByRole("button", { name: "Make a key" }).click();
  await expect(page.getByTestId("new-key")).toContainText(/^fxk_0{15}1_(ab){32}$/);
  await expect(keys.getByRole("row")).toHaveCount(2);
  await keys.getByRole("button", { name: "Revoke" }).click();
  await expect(keys).toContainText("Revoked");
  expect(landOf.get(ex)!.keys[0]!.revokedMs).toBeTruthy();
  expect(await axeViolations(page)).toEqual([]);
});

test("the OpenAPI description is served as JSON", async ({ page }) => {
  const res = await page.request.get("/developers/openapi.json");
  expect(res.ok()).toBe(true);
  const doc = await res.json();
  expect(doc.openapi).toBe("3.1.0");
  expect(doc.paths["/api/v1/board/listings"].get.summary).toContain("Open offers");
});

import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { landOf, mockApi } from "./fixtures";

// The land desk and the inputs desk: listings with area, water, title and price; an investor's
// inquiry to a farm partnership; a farmer's seed order paid partly by a voucher; and a funder's
// terms on an input credit request.

test("lists land for lease and a farm that wants an investor", async ({ page }) => {
  await mockApi(page);
  await open(page, "/land/", 1280);
  const cards = page.getByTestId("land-listing");
  await expect(cards).toHaveCount(2);
  await expect(cards.nth(0)).toContainText("Partner wanted");
  await expect(cards.nth(0)).toContainText("Seeks $80,000.00 for 7 years, 30% of the crop");
  await expect(cards.nth(1)).toContainText("40 ha");
  await expect(cards.nth(1)).toContainText("per hectare a year, 5 years");
  await expect(cards.nth(1)).toContainText("a year for 40 ha"); // KES 15,000 × 40 ha
  await expect(cards.nth(1)).toContainText("Registered freehold title (as stated by the owner)");
  await expect(cards.nth(1)).toContainText("Suits: Maize (corn), Potatoes");
  await expect(page.getByText("Open a free account")).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
});

test("an investor asks a farm about its partnership", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "fund-1" });
  await open(page, "/land/?kind=partnership", 1280);
  const card = page.getByTestId("land-listing");
  await expect(card).toHaveCount(1);
  await card.getByRole("button", { name: "I'm interested in investing" }).click();
  const form = page.getByTestId("inquiry-form");
  await form.getByLabel("Message to the owner").fill("We could fund the drip lines. Can we visit in January?");
  await form.getByLabel(/Capital you could put in/).fill("40000");
  await form.getByLabel("I would like to visit the land").check();
  const posted = page.waitForRequest((r) => r.url().endsWith("/inquiries") && r.method() === "POST");
  await form.getByRole("button", { name: "Send to the farm" }).click();
  expect((await posted).postDataJSON()).toEqual({ message: "We could fund the drip lines. Can we visit in January?", offerMinor: 4_000_000, visit: true });
  await expect(form.getByRole("status")).toContainText("your contact details are not shared");
  await expect(page.getByTestId("inquiry-sent")).toContainText("Avocado orchard expansion");
  expect(landOf.get(ex)!.inquiries).toHaveLength(1);
});

test("a landowner lists land for sale", async ({ page }) => {
  await mockApi(page, { signedIn: "owner-kamau" });
  await open(page, "/land/", 1280);
  await page.getByRole("button", { name: "List land or a partnership" }).click();
  const form = page.getByTestId("land-form");
  await form.getByLabel("Land for sale").check();
  await form.getByLabel("Headline").fill("12.5 ha tea land");
  await form.getByLabel("Country").selectOption("KE");
  await form.getByLabel("Area (hectares)").fill("12.5");
  await form.getByLabel("Currency").fill("KES");
  await form.getByLabel(/Asking price/).fill("1200000");
  const posted = page.waitForRequest((r) => r.url().endsWith("/api/v1/land/listings") && r.method() === "POST");
  await form.getByRole("button", { name: "Publish the listing" }).click();
  const body = (await posted).postDataJSON();
  expect(body).toMatchObject({ kind: "sale", areaHaE1: 125, currency: "KES", priceMinor: 120_000_000, priceBasis: "per_ha", titleStatus: "registered_freehold" });
  await expect(page.getByTestId("land-form")).toHaveCount(0);
});

test("a farmer orders seed with a voucher, and a funder offers input credit", async ({ page }) => {
  await mockApi(page, { signedIn: "farmer-amina" });
  await open(page, "/inputs/", 1280);
  const offer = page.getByTestId("input-offer");
  await expect(offer).toContainText("Hybrid maize H614");
  await expect(offer).toContainText("KEPHIS certified");
  await offer.getByRole("button", { name: "Order" }).click();
  const form = page.getByTestId("order-form");
  await form.getByLabel(/Quantity/).fill("20");
  await form.getByLabel("Delivery place").fill("Nakuru co-op store");
  // 20 kg × KES 450 = KES 9,000; the voucher pays KES 6,000.
  await expect(page.getByTestId("order-total")).toContainText("you pay KES 3,000.00");
  const posted = page.waitForRequest((r) => r.url().endsWith("/orders") && r.method() === "POST");
  await form.getByRole("button", { name: "Order", exact: true }).click();
  expect((await posted).postDataJSON()).toEqual({ qty: 20, country: "KE", place: "Nakuru co-op store", voucherId: "iv_1" });
  await expect(page.getByTestId("order-mine")).toContainText("voucher pays");

  const req = page.getByTestId("finance-request");
  await expect(req).toContainText("repaid from a forward sale of 20 t Maize (corn)");
  await req.getByRole("button", { name: "Offer terms" }).click();
  const fin = page.getByTestId("finance-offer-form");
  await fin.getByLabel("Interest (% a year)").fill("12");
  // KES 400,000 at 12% for 180 days = KES 23,671.23 interest.
  await expect(page.getByTestId("finance-preview")).toContainText("23,671.23");
  const sent = page.waitForRequest((r) => r.url().endsWith("/offers") && r.method() === "POST");
  await fin.getByRole("button", { name: "Offer terms" }).click();
  expect((await sent).postDataJSON()).toEqual({ rateBpsYear: 1200, feeMinor: 0 });
  expect(await axeViolations(page)).toEqual([]);
});

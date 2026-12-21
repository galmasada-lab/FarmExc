import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { boardOf, mockApi } from "./fixtures";

// The offer and request board: deal cards, prices in the reader's currency and unit, the
// farm-gate net price, a new listing with the product's own quality form, and a negotiation from
// bid to counter-offer to deal.

test("lists offers and requests with their deal cards, in the reader's unit and currency", async ({ page }) => {
  await mockApi(page);
  await open(page, "/board/", 1280);
  const cards = page.getByTestId("listing");
  await expect(cards).toHaveCount(2);
  await expect(cards.nth(0)).toContainText("Maize (corn), white");
  await expect(cards.nth(0)).toContainText("Moisture at most 13.5 %");
  await expect(cards.nth(0)).toContainText("into escrow");
  await expect(cards.nth(0)).toContainText("72 hours after arrival");
  await expect(cards.nth(1)).toContainText("Wanted");
  await expect(cards.nth(1)).toContainText("Open to offers");
  await expect(cards.nth(1)).toContainText("before harvest");
  // KES 42,000 a tonne = KES 3,780 per 90 kg bag; shown in US$ too.
  await page.getByLabel("per", { exact: true }).selectOption("bag90");
  await page.getByLabel("Show in").selectOption("USD");
  await expect(cards.nth(0)).toContainText("3,780.00");
  await expect(cards.nth(0)).toContainText("≈ $29.25");
  expect(await axeViolations(page)).toEqual([]);
});

test("shows the farm-gate net price for a product and country", async ({ page }) => {
  await mockApi(page);
  await open(page, "/board/", 1280);
  await page.getByLabel("Product", { exact: true }).selectOption({ label: "Maize (corn)" });
  await page.getByLabel("Country", { exact: true }).selectOption("KE");
  await page.getByLabel("per", { exact: true }).selectOption("kg");
  await expect(page.getByTestId("farm-gate-net")).toContainText("48.16");
  await expect(page.getByTestId("farm-gate")).toContainText("Trucking to market");
  await expect(page.getByTestId("farm-gate")).toContainText("World Food Programme");
});

test("a farmer lists maize with its quality form; a buyer bids, the farmer counters, the buyer accepts", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "farmer-amina" });
  await open(page, "/board/", 1280);
  await page.getByRole("button", { name: "List produce or a request" }).click();
  const form = page.getByTestId("listing-form");
  await form.getByLabel("Product", { exact: true }).selectOption({ label: "Maize (corn)" });
  await form.getByLabel("Where the produce is").selectOption("KE");
  await expect(page.getByTestId("quality-form")).toContainText("Moisture (at most, %)");
  await form.getByLabel("Quantity", { exact: true }).fill("100");
  await form.getByLabel("Unit", { exact: true }).selectOption("bag90");
  await form.getByLabel(/Price per 90 kg bag/).fill("3800");
  await form.getByLabel("Place (farm, store or port)").fill("Eldoret store");
  await form.getByLabel("Grade", { exact: true }).selectOption("Grade 1");
  await form.getByLabel("Moisture (at most, %)").fill("13.5");
  const posted = page.waitForRequest((r) => r.url().endsWith("/api/v1/board/listings") && r.method() === "POST");
  await form.getByRole("button", { name: "List for sale" }).click();
  const body = (await posted).postDataJSON();
  expect(body.qtyKg).toBe(9000);
  expect(body.currency).toBe("KES");
  expect(body.priceMinorPerT).toBe(4_222_222); // KES 3,800 per 90 kg
  expect(body.terms.quality).toEqual({ moisture_pct: 1350 });
  expect(body.terms.grade).toBe("Grade 1");
  await expect(page.getByTestId("listing").first()).toContainText("yours");

  // A buyer's bid arrives; the farmer counters and the buyer accepts.
  const board = boardOf.get(ex)!;
  const id = board.listings[0]!.id;
  board.bids.push({ id: "bb_x", listingId: id, party: "mill-co", by: "party", qtyKg: 9000, priceMinorPerT: 4_000_000, terms: board.listings[0]!.terms, status: "open", at: "2026-12-04T12:00:00Z" });
  await page.reload();
  await page.getByLabel("per", { exact: true }).selectOption("t");
  await page.getByTestId("listing").first().getByRole("button", { name: /Bids/ }).click();
  const neg = page.getByRole("region", { name: "Negotiation with mill-co" });
  await expect(neg).toContainText("mill-co:");
  await neg.getByLabel(/Price per/).fill("41000");
  await neg.getByLabel("Goods go to").selectOption("AE");
  await neg.getByRole("button", { name: "Send counter-offer" }).click();
  await expect(neg).toContainText("(countered)");
  await expect(neg).toContainText("You:");
  const counter = board.bids.find((b) => b.by === "owner")!;
  expect(counter.priceMinorPerT).toBe(4_100_000);
  expect(counter.terms.destination).toBe("AE");
  // The buyer accepts (mock), the farmer sees the deal.
  counter.status = "accepted";
  board.deals.push({ id: "bd_1", listingId: id, bidId: counter.id, seller: "farmer-amina", buyer: "mill-co", fao: 56, product: "Maize (corn)", qtyKg: 9000, priceMinorPerT: 4_100_000, currency: "KES", amountMinor: 36_900_000, terms: counter.terms, forward: false, escrowId: "esc_1", documents: ["certificate_of_origin", "phytosanitary_certificate"], createdAt: "2026-12-04T12:00:00Z" });
  await page.reload();
  await expect(page.getByTestId("board-mine")).toContainText("KES 369,000.00");
  await expect(page.getByTestId("board-mine")).toContainText("Escrow esc_1");
  await expect(page.getByTestId("deal-documents")).toContainText("Certificate of origin, Phytosanitary certificate");
  await expect(page.getByTestId("board-mine").getByRole("link", { name: "mill-co" })).toHaveCount(0);
  await expect(page.getByTestId("board-mine").getByRole("link", { name: "farmer-amina" })).toHaveAttribute("href", "/suppliers/?account=farmer-amina");
  expect(await axeViolations(page)).toEqual([]);
});

test("a buyer accepts a seller's counter-offer and gets an escrow", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "mill-co" });
  const board = boardOf.get(ex)!;
  board.bids.push(
    { id: "bb_1", listingId: "bl_maize1", party: "mill-co", by: "party", qtyKg: 9000, priceMinorPerT: 3_900_000, terms: board.listings[0]!.terms, status: "countered", at: "2026-12-04T11:00:00Z" },
    { id: "bb_2", listingId: "bl_maize1", party: "mill-co", by: "owner", qtyKg: 9000, priceMinorPerT: 4_100_000, terms: board.listings[0]!.terms, status: "open", at: "2026-12-04T11:30:00Z", replyTo: "bb_1" },
  );
  await open(page, "/board/", 1280);
  await page.getByTestId("listing").first().getByRole("button", { name: /Bid or ask/ }).click();
  const neg = page.getByRole("region", { name: "Your negotiation" });
  await expect(neg).toContainText("Lister:");
  await neg.getByRole("button", { name: "Accept" }).click();
  await expect(page.getByRole("status")).toContainText("Deal made");
  await expect(page.getByRole("status")).toContainText("esc_mock1");
});

test("a link from the farmer's home opens the board on their crop", async ({ page }) => {
  await mockApi(page);
  await open(page, "/board/?fao=56&sell=1", 375);
  await expect(page.getByLabel("Product", { exact: true })).toHaveValue("56");
});

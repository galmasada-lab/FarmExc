import { expect, test } from "@playwright/test";
import { mockApi, rescueOf } from "./fixtures";
import { COOP } from "./rescue-mock";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open } from "./checks";

// The "I have surplus" flow: report a lot, see its ranked destinations, withdraw it.
test("farmer reports surplus and sees destinations", async ({ page }) => {
  await mockApi(page, { signedIn: "farmer-a" });
  await open(page, "/rescue/", 1280);
  await expect(page.getByTestId("rescue-impact")).toContainText("168 t");
  await expect(page.getByTestId("feed-item")).toHaveCount(3);
  await expect(page.getByTestId("feed-item").first()).toContainText("4 days left");
  await expect(page.getByTestId("rescue-feed")).not.toContainText("farmer");
  await expect(page.getByTestId("my-lots")).toContainText("not reported any surplus");

  const form = page.getByTestId("surplus-form");
  await form.getByRole("button", { name: "Find destinations" }).click();
  await expect(form.getByRole("alert")).toContainText("correct the highlighted");
  await expect(form.locator('[aria-invalid="true"]')).not.toHaveCount(0);

  await form.getByLabel("Product").selectOption("potato");
  await form.getByLabel("Variety").fill("Diamant");
  await form.getByLabel("Grade").fill("A");
  await form.getByLabel("Quantity in tonnes").fill("52");
  await form.getByLabel("Where it is").fill("Bogura cold store");
  await form.getByLabel("Country").selectOption("BD");
  await form.getByLabel("Latitude").fill("24.85");
  await form.getByLabel("Longitude").fill("89.37");
  await form.getByLabel("Cold store").check();
  await form.getByLabel("Storage temperature (°C)").fill("3");
  await form.getByLabel("Harvest date").fill("2026-03-15");
  await form.getByLabel("Must be sold by").fill("2026-12-31");
  const sent = page.waitForRequest((r) => r.url().endsWith("/api/v1/rescue/lots") && r.method() === "POST");
  await form.getByRole("button", { name: "Find destinations" }).click();
  const body = (await sent).postDataJSON();
  expect(body).toMatchObject({ product: "potato", kg: 52000, storage: "cold", storageTempC: 3, location: { country: "BD", point: { latE6: 24850000, lonE6: 89370000 } } });
  await expect(page.getByTestId("surplus-done")).toContainText("lot-1");

  const card = page.getByTestId("lot-card");
  await expect(card).toHaveCount(1);
  await expect(card).toContainText("52 t");
  await card.getByRole("button", { name: "Show best destinations" }).click();
  const rows = card.getByTestId("option-row");
  await expect(rows).toHaveCount(5);
  await expect(rows.first()).toContainText("Port Klang");
  await expect(rows.first()).toContainText("$0.124/kg");
  await expect(rows.last()).toContainText("guaranteed fallback");
  await expect(card).toContainText("Not possible: 1 destination");

  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page).toHaveScreenshot("rescue-signed-in-options-1280.png", { fullPage: true });

  await card.getByRole("button", { name: "Withdraw" }).click();
  await expect(card).toContainText("Withdrawn");
});

for (const width of WIDTHS) {
  test(`rescue signed in with the surplus form, ${width}px`, async ({ page }) => {
    await mockApi(page, { signedIn: "farmer-a" });
    await open(page, "/rescue/", width);
    await expectBannerOnScreen(page);
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });
}

test("signed out visitors are sent to open an account", async ({ page }) => {
  await mockApi(page);
  await open(page, "/rescue/", 768);
  await expect(page.getByRole("link", { name: "Open a free paper account" })).toHaveAttribute("href", "/start/");
  await expect(page.getByTestId("surplus-form")).toHaveCount(0);
});

// Selling fast: an offer to the top buyers, then the whole lot to a standing order at once.
test("farmer sells a lot fast and sees the shipment", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "farmer-a" });
  const rescue = rescueOf.get(ex)!;
  rescue.standingOption = true;
  rescue.seedLot("farmer-a");
  await open(page, "/rescue/", 1280);
  await expect(page.getByTestId("not-a-buyer")).toBeVisible();
  await expect(page.getByTestId("shipments")).toContainText("No shipments yet");

  const card = page.getByTestId("lot-card");
  await card.getByRole("button", { name: "Show best destinations" }).click();
  const sell = card.getByTestId("sell-fast");
  await expect(sell.getByTestId("standing-option")).toHaveCount(1);

  await sell.getByLabel("Tonnes (empty = all)").fill("60");
  await sell.getByRole("button", { name: "Send offer" }).click();
  await expect(sell.getByRole("alert")).toContainText("Only 52,000 kg");
  await sell.getByLabel("Tonnes (empty = all)").fill("20");
  const sent = page.waitForRequest((r) => r.url().endsWith("/lots/lot-50/offers") && r.method() === "POST");
  await sell.getByRole("button", { name: "Send offer" }).click();
  expect((await sent).postDataJSON()).toEqual({ kind: "instant", kg: 20000, ttlMinutes: 60 });
  await expect(sell.getByRole("status")).toContainText("Offered 20 t to 3 buyers");
  await expect(sell.getByTestId("lot-offer")).toHaveCount(1);
  await expect(sell.getByTestId("lot-offer")).toContainText("1 h");

  await sell.getByLabel("Clock auction (price falls to your floor)").check();
  await expect(sell.getByRole("button", { name: "Start auction" })).toBeVisible();
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);

  await sell.getByTestId("standing-option").getByRole("button", { name: "Sell now" }).click();
  await expect(card).toContainText("Sold");
  await expect(card.getByTestId("sell-fast")).toHaveCount(0);
  const ship = page.getByTestId("shipment");
  await expect(ship).toHaveCount(1);
  await expect(ship).toContainText("you are the seller");
  await expect(ship.getByTestId("shipment-state")).toHaveText("Booked");
  await expect(ship.getByTestId("escrow")).toContainText("Payment held until inspection");
  // The farmer sees gross, the waived platform fee and the net before anything moves.
  const split = ship.getByTestId("shipment-split");
  await expect(split).toContainText("waived: farmers' first year");
  await expect(split.getByTestId("money-seller-net")).toHaveText(await split.getByTestId("money-gross").innerText());
  await expect(page.getByTestId("my-score")).toContainText("new (0 of 3 finished deals)");
  await expect(ship.getByRole("button", { name: "Record inspection" })).toHaveCount(0);
});

// The buyer side: a lost race, a won offer, a standing order and the arrival inspection.
test("buyer accepts an offer, places a standing order and inspects an arrival", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "buyer-b" });
  const rescue = rescueOf.get(ex)!;
  await open(page, "/rescue/", 1280);
  const desk = page.getByTestId("buyer-desk");
  await expect(desk).toContainText("You act for Simulated importer, Port Klang (Malaysia) (commercial buyer");
  const offers = desk.getByTestId("buyer-offer");
  await expect(offers).toHaveCount(2);
  await expect(offers.first()).toContainText("45 min");
  await expect(offers.first()).toContainText("traceable to the farm");
  await expect(page.getByTestId("shipment").filter({ hasText: "shp-sea" }).getByTestId("shipment-trace")).toHaveText(
    "Traceability: farm BD-BOG-0042 · plot at 24.8500, 89.3700 · co-op member m-1",
  );
  await expect(offers.last()).toContainText("2 h 5 min");
  await expect(offers.last()).toContainText("clock auction, ex-farm");
  await expect(page.getByTestId("shipment")).toHaveCount(2);

  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page).toHaveScreenshot("rescue-buyer-1280.png", { fullPage: true });

  // Someone else accepted the auction first.
  rescue.offers.find((o) => o.id === "offer-2")!.state = "accepted";
  await offers.last().getByRole("button", { name: "Accept" }).click();
  await expect(desk.getByTestId("buyer-offers").getByRole("alert")).toContainText("no longer open");
  await expect(offers).toHaveCount(1);

  await offers.first().getByRole("button", { name: "Accept" }).click();
  await expect(desk.getByTestId("buyer-offers").getByRole("status")).toContainText("You bought 52 t of potato");
  await expect(desk.getByTestId("buyer-offers")).toContainText("No open offers");
  await expect(page.getByTestId("shipment")).toHaveCount(3);

  const standing = desk.getByTestId("standing-orders");
  await expect(standing).toContainText("No live standing orders");
  await standing.getByRole("button", { name: "Place order" }).click();
  await expect(standing.getByRole("alert")).toContainText("how many tonnes");
  await standing.getByLabel("Tonnes").fill("30");
  await standing.getByLabel("Discount %").fill("12.5");
  const placed = page.waitForRequest((r) => r.url().endsWith("/standing-orders") && r.method() === "POST");
  await standing.getByRole("button", { name: "Place order" }).click();
  expect((await placed).postDataJSON()).toEqual({ destinationId: "my", kg: 30000, discountBps: 1250 });
  await expect(standing.getByTestId("standing-order")).toContainText("30 t left · 12.5% off");
  await standing.getByRole("button", { name: "Cancel" }).click();
  await expect(standing).toContainText("No live standing orders");

  // Inspection gates the simulated escrow: grade B against an agreed A opens a dispute.
  await expect(page.getByTestId("my-score")).toContainText("new (0 of 3 finished deals)");
  const arrived = page.getByTestId("shipment").filter({ hasText: "shp-arrived" });
  await expect(arrived).toContainText("1 temperature breach reported");
  await expect(arrived.getByTestId("escrow")).toContainText("Payment held until inspection");
  const insp = arrived.getByTestId("inspect-form");
  await expect(insp).toContainText("grade A or better, at most 5% out of spec");
  await expect(insp.getByLabel("Grade found")).toHaveValue("A");
  await insp.getByLabel("Grade found").fill("");
  await insp.getByRole("button", { name: "Record inspection" }).click();
  await expect(insp.getByRole("alert")).toContainText("Enter the grade");
  await insp.getByLabel("Grade found").fill("B");
  await insp.getByLabel("Defects %").fill("2");
  await insp.getByLabel("Note (optional)").fill("bruising on 2% of tubers");
  const sent = page.waitForRequest((r) => r.url().endsWith("/shp-arrived/inspect"));
  await insp.getByRole("button", { name: "Record and dispute" }).click();
  expect((await sent).postDataJSON()).toEqual({ grade: "B", defectBps: 200, note: "bruising on 2% of tubers" });
  await expect(arrived.getByTestId("shipment-state")).toHaveText("Inspected");
  await expect(arrived.getByTestId("escrow")).toContainText("Disputed: FarmExc is reviewing (grade B is below the agreed grade A)");
  await expect(arrived).toContainText("Latest note: bruising on 2% of tubers");
  await expect(arrived.getByTestId("inspect-form")).toHaveCount(0);
});

for (const width of WIDTHS) {
  test(`rescue buyer desk and shipments, ${width}px`, async ({ page }) => {
    await mockApi(page, { signedIn: "buyer-b" });
    await open(page, "/rescue/", width);
    await expect(page.getByTestId("buyer-offer")).toHaveCount(2);
    await expect(page.getByTestId("shipment")).toHaveCount(2);
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });
}

// R1 + R2: a cooperative keeps its member list and reports a member's lot with farm ID and plot;
// the buyer gets the trace with the shipment.
test("cooperative reports a traceable lot for a member", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: COOP });
  const rescue = rescueOf.get(ex)!;
  rescue.standingOption = true;
  await open(page, "/rescue/", 1280);
  const coop = page.getByTestId("coop-members");
  await expect(coop.getByTestId("coop-member")).toHaveCount(1);
  await coop.getByRole("button", { name: "Add member" }).click();
  await expect(coop.getByRole("alert")).toContainText("Member ID");
  await coop.getByLabel("Member ID").fill("m-2");
  await coop.getByLabel("Name").fill("Karima Begum");
  await coop.getByRole("button", { name: "Add member" }).click();
  await expect(coop.getByTestId("coop-member")).toHaveCount(2);
  await coop.getByRole("button", { name: "Remove Karima Begum" }).click();
  await expect(coop.getByTestId("coop-member")).toHaveCount(1);

  const form = page.getByTestId("surplus-form");
  await form.getByLabel("Product").selectOption("potato");
  await form.getByLabel("Grade").fill("A");
  await form.getByLabel("Quantity in tonnes").fill("9");
  await form.getByLabel("Where it is").fill("Shibganj store");
  await form.getByLabel("Country").selectOption("BD");
  await form.getByLabel("Latitude").fill("24.85");
  await form.getByLabel("Longitude").fill("89.37");
  await form.getByLabel("Cold store").check();
  await form.getByLabel("Storage temperature (°C)").fill("8");
  await form.getByLabel("Harvest date").fill("2026-03-15");
  await form.getByLabel("Member farmer").selectOption("m-1");
  await form.getByTestId("trace-fields").locator("summary").click();
  await form.getByLabel("Farm ID").fill("BD-BOG-0042");
  await form.getByLabel(/Field plot/).fill("24.850, 89.370; 24.851, 89.370");
  await form.getByRole("button", { name: "Find destinations" }).click();
  await expect(form.getByText("Give one point, or a polygon of 3 to 200 points.")).toBeVisible();
  await form.getByLabel(/Field plot/).fill("24.850, 89.370; 24.851, 89.370; 24.851, 89.371");
  const sent = page.waitForRequest((r) => r.url().endsWith("/api/v1/rescue/lots") && r.method() === "POST");
  await form.getByRole("button", { name: "Find destinations" }).click();
  expect((await sent).postDataJSON().trace).toEqual({
    farmId: "BD-BOG-0042",
    memberId: "m-1",
    plot: [
      { latE6: 24850000, lonE6: 89370000 },
      { latE6: 24851000, lonE6: 89370000 },
      { latE6: 24851000, lonE6: 89371000 },
    ],
  });
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);

  const card = page.getByTestId("lot-card");
  await card.getByRole("button", { name: "Show best destinations" }).click();
  await card.getByTestId("standing-option").getByRole("button", { name: "Sell now" }).click();
  await expect(page.getByTestId("shipment-trace")).toHaveText("Traceability: farm BD-BOG-0042 · plot polygon of 3 points · co-op member m-1");
});

// R3 + R4: the buyer is alerted, posts a tender and awards the lowest bid.
test("buyer reads alerts, posts a tender and awards a bid", async ({ page }) => {
  await mockApi(page, { signedIn: "buyer-b" });
  await open(page, "/rescue/", 1280);
  const alerts = page.getByTestId("rescue-alerts");
  await expect(alerts).toContainText("1 new");
  await expect(alerts.getByTestId("alert")).toContainText("traceable to the farm");
  await alerts.getByRole("button", { name: "Mark all read" }).click();
  await expect(alerts).not.toContainText("new");

  const tenders = page.getByTestId("buyer-tenders");
  const mine = tenders.getByTestId("my-tender");
  await expect(mine).toHaveCount(1);
  await expect(mine).toContainText("tender-1 · 30 t of 30 t potato, grade A+");
  await expect(mine.getByTestId("tender-bid")).toContainText("$0.285/kg · 26 t Diamant grade A");
  await expect(mine.getByTestId("tender-bid")).toContainText("seller new seller · traceable");

  await tenders.getByRole("button", { name: "Post tender" }).click();
  await expect(tenders.getByRole("alert")).toContainText("tonnes");
  await tenders.getByLabel("Tonnes").fill("10");
  await tenders.getByLabel("Max US$/kg").fill("0.25");
  await tenders.getByLabel("Deliver by").fill("2026-12-30");
  const sent = page.waitForRequest((r) => r.url().endsWith("/api/v1/rescue/tenders") && r.method() === "POST");
  await tenders.getByRole("button", { name: "Post tender" }).click();
  expect((await sent).postDataJSON()).toEqual({ destinationId: "my", kg: 10000, deliverBy: "2026-12-30", maxCentsPerT: 25000, openHours: 24 });
  await expect(tenders.getByRole("status")).toContainText("Tender tender-2 is open");
  await expect(mine).toHaveCount(2);

  const first = mine.filter({ hasText: "tender-1" });
  await first.getByRole("button", { name: "Award" }).click();
  await expect(tenders.getByRole("status")).toContainText("Awarded: 26 t at $0.285/kg");
  await expect(first).toContainText("4,000 kg of 30 t");
  await expect(first.getByTestId("tender-bid")).toContainText("Awarded");
  await expect(page.getByTestId("shipment")).toHaveCount(3);
  await mine.filter({ hasText: "tender-2" }).getByRole("button", { name: "Close" }).click();
  await expect(mine.filter({ hasText: "tender-2" })).toContainText("Closed");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("farmer bids a lot into a buyer's tender", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "farmer-a" });
  rescueOf.get(ex)!.seedLot("farmer-a");
  await open(page, "/rescue/", 1280);
  const t = page.getByTestId("open-tender");
  await expect(t).toHaveCount(1);
  await expect(t).toContainText("potato · grade A or better · 30 t");
  await expect(t).toContainText("Simulated importer, Port Klang (Malaysia) · by 2026-12-31 · up to $0.300/kg · closes in 20 h");
  await t.getByLabel("US$/kg delivered").fill("0.31");
  await t.getByRole("button", { name: "Bid" }).click();
  await expect(t.getByRole("alert")).toContainText("at most $0.300/kg");
  await t.getByLabel("Tonnes").fill("20");
  await t.getByLabel("US$/kg delivered").fill("0.28");
  const sent = page.waitForRequest((r) => r.url().endsWith("/tenders/tender-1/bids"));
  await t.getByRole("button", { name: "Bid" }).click();
  expect((await sent).postDataJSON()).toEqual({ lotId: "lot-50", kg: 20000, centsPerT: 28000 });
  await expect(page.getByTestId("open-tenders").getByRole("status")).toContainText("Bid bid-2: 20 t at $0.280/kg");
  await expect(t).toContainText("Your bid: $0.280/kg");
  await t.getByLabel("US$/kg delivered").fill("0.29");
  await t.getByRole("button", { name: "Bid" }).click();
  await expect(t.getByRole("alert")).toContainText("must be lower");
  expect(await axeViolations(page)).toEqual([]);
});

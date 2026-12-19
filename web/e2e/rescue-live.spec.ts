import { expect, test } from "@playwright/test";
import { mockApi, rescueOf } from "./fixtures";
import { axeViolations, layoutProblems, open } from "./checks";

// No Harvest Wasted: Live & Freshness on the feed, the market check (reference data kept apart),
// sharing a lot with the exchange and buying it from the board, in English and in Hebrew (RTL).

test("live feed shows freshness and the market check keeps reference data apart", async ({ page }) => {
  await mockApi(page);
  await open(page, "/rescue/", 1280);
  const feed = page.getByTestId("rescue-feed");
  await expect(feed).toHaveAttribute("data-kind", "live");
  await expect(feed.getByRole("heading", { level: 2 })).toHaveText("Live supply: tradable now");
  const rows = feed.getByTestId("feed-item");
  await expect(rows.nth(0).getByTestId("fresh-badge")).toHaveAttribute("data-status", "expiring");
  await expect(rows.nth(0)).toContainText("Expiring soon");
  await expect(rows.nth(1).getByTestId("fresh-badge")).toContainText("updated 1 h ago");
  await expect(rows.nth(1).getByTestId("feed-facts")).toContainText("Warehouse / cold store · Bogura · Oversupply · Every year");

  await rows.nth(1).getByRole("button", { name: "Market check" }).click();
  const mc = rows.nth(1).getByTestId("market-check");
  await expect(mc).toHaveAttribute("data-kind", "reference");
  await expect(mc).toContainText("Not a live offer and not tradable");
  await expect(mc.getByTestId("mc-history")).toContainText("803,827 t");
  await expect(mc.getByTestId("mc-recurring")).toContainText("a loss in each of the last 5 years");
  const markets = mc.getByTestId("mc-market");
  await expect(markets).toHaveCount(3);
  await expect(markets.nth(0).getByTestId("verdict")).toHaveText("Worth shipping fresh");
  await expect(markets.nth(1).getByTestId("verdict")).toHaveText("Borderline, time-dependent");
  await expect(markets.nth(2).getByTestId("verdict")).toHaveText("Not economic raw");
  await expect(markets.nth(2)).toContainText("price not higher than at origin");
  await expect(mc.getByTestId("mc-path").first()).toContainText("Frozen");
  await expect(mc.getByTestId("mc-sources").getByRole("link").first()).toHaveAttribute("href", /fao\.org\/faostat/);
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);

  // Hebrew: the live and reference panels turn right to left.
  await page.getByTestId("lang-picker").getByRole("button", { name: "עברית" }).click();
  await expect(feed.getByRole("heading", { level: 2 })).toHaveText("היצע חי: סחיר עכשיו");
  await expect(feed.locator("xpath=..")).toHaveAttribute("dir", "rtl");
  await expect(mc).toHaveAttribute("dir", "rtl");
  await expect(markets.nth(0).getByTestId("verdict")).toHaveText("כדאי לשילוח טרי");
  await expect(rows.nth(0)).toContainText("מתקרב לפקיעה");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("farmer confirms a lot, shares it with the exchange and a buyer takes part of it", async ({ page, context }) => {
  const ex = await mockApi(page, { signedIn: "farmer-a" });
  const rescue = rescueOf.get(ex)!;
  rescue.seedLot("farmer-a");
  await open(page, "/rescue/", 1280);
  const card = page.getByTestId("lot-card");
  await expect(card.getByTestId("lot-freshness")).toContainText("The seller confirms it every 72 h.");
  const confirmed = page.waitForRequest((r) => r.url().endsWith("/lots/lot-50/confirm") && r.method() === "POST");
  await card.getByLabel("Tonnes still left (optional)").fill("50");
  await card.getByRole("button", { name: "Still available" }).click();
  expect((await confirmed).postDataJSON()).toEqual({ kgLeft: 50000 });
  await expect(card).toContainText("50 t");

  const share = card.getByTestId("share-form");
  await share.getByRole("button", { name: "List on the exchange" }).click();
  await expect(share.getByRole("alert")).toContainText("Enter a price per kg.");
  await share.getByLabel("Asking price, US$/kg").fill("0.25");
  await share.getByLabel("Tonnes (empty = all)").fill("30");
  const shared = page.waitForRequest((r) => r.url().endsWith("/lots/lot-50/share") && r.method() === "POST");
  await share.getByRole("button", { name: "List on the exchange" }).click();
  expect((await shared).postDataJSON()).toEqual({ kg: 30000, askCentsPerT: 25000 });
  await expect(card.getByTestId("lot-listing")).toContainText("listed");
  expect(await axeViolations(page)).toEqual([]);

  // Another participant buys 10 t from the board.
  const buyer = await context.newPage();
  const ex2 = await mockApi(buyer, { signedIn: "buyer-b" });
  rescueOf.get(ex2)!.listings = rescue.listings;
  await open(buyer, "/rescue/", 1280);
  const board = buyer.getByTestId("exchange-board");
  await expect(board.getByTestId("board-listing")).toHaveCount(1);
  await expect(board).toContainText("$0.250/kg");
  await expect(board).toContainText("waived for farmers in year 1");
  await board.getByLabel("Tonnes").fill("10");
  await board.getByRole("button", { name: "Buy" }).click();
  await expect(board.getByRole("status")).toContainText("Bought: shipment");
  expect(rescue.listings[0]!.kg).toBe(20000);
});

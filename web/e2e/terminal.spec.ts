import { expect, test, type Page } from "@playwright/test";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";
import { mockApi } from "./fixtures";

// The trading screen signed in, against the in-browser mock exchange (e2e/exchange.ts): layout,
// accessibility and baselines at every width, then the order flows. The signed-out screen is in
// screens.spec.ts with the other pages; the live suite repeats the flows against farmexcd.

const FRONT = "FX-WHT-Z26";

for (const theme of ["dark", "light"] as const) {
  for (const width of WIDTHS) {
    test(`trade signed in ${theme} ${width}px`, async ({ page }) => {
      await setTheme(page, theme);
      await mockApi(page, { signedIn: "green-farm" });
      await open(page, "/trade/", width);
      await expect(page.getByTestId("preview-margin")).toContainText("$0.00 → $1,375.00");
      await expect(page.getByTestId("stream-status")).toHaveText("Live");
      await expectBannerOnScreen(page);
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
      await expectBannerOnScreen(page);
      await page.evaluate(() => window.scrollTo(0, 0));
      if (theme === "dark" || width === 375 || width === 1280) {
        await expect(page).toHaveScreenshot(`trade-in-${theme}-${width}.png`, { fullPage: true });
      }
    });
  }
}

async function signedIn(page: Page, width = 1280) {
  const ex = await mockApi(page, { signedIn: "green-farm" });
  await open(page, "/trade/", width);
  await expect(page.getByTestId("stream-status")).toHaveText("Live");
  await expect(page.getByTestId("no-orders")).toBeVisible();
  return ex;
}

const ticket = (page: Page) => page.getByTestId("ticket");

test("place, amend and cancel a resting order", async ({ page }) => {
  await signedIn(page);
  const t = ticket(page);
  await t.getByRole("textbox", { name: /Limit price/ }).fill("231.00");
  await t.getByLabel(/Quantity/).fill("3");
  await expect(page.getByTestId("preview-margin")).toContainText("$0.00 → $4,125.00");
  await t.getByRole("button", { name: `Buy 3 ${FRONT} @ 231.00` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText(/Order \d+ is working\./);

  const row = page.getByTestId("open-order");
  await expect(row).toHaveCount(1);
  await expect(row).toContainText(`Buy 3 ${FRONT} @ 231.00`);
  // The order joins the book.
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^231\.00: 3 contracts bid/ })).toBeVisible();
  await expect(page.getByTestId("account-strip")).toContainText("$4,125.00");

  await row.getByRole("button", { name: /Amend order/ }).click();
  await row.getByLabel("New price").fill("230.75");
  await row.getByLabel("Open quantity").fill("2");
  expect(await axeViolations(page)).toEqual([]);
  expect(await layoutProblems(page)).toEqual([]);
  await row.getByRole("button", { name: "Save" }).click();
  await expect(page.getByTestId("orders-result")).toHaveText(/Order \d+ amended\./);
  await expect(row).toContainText(`Buy 2 ${FRONT} @ 230.75`);
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^231\.00:/ })).toHaveCount(0);

  await row.getByRole("button", { name: /Cancel order/ }).click();
  await expect(page.getByTestId("orders-result")).toHaveText(/Order \d+ cancelled\./);
  await expect(page.getByTestId("no-orders")).toBeVisible();
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^230\.75:/ })).toHaveCount(0);
});

test("an order that crosses the book fills, shows a position and prints on the tape", async ({ page }) => {
  await signedIn(page);
  // Choosing the best offer on the ladder puts its price in the ticket.
  await page.getByTestId("ladder").getByRole("button", { name: /^233\.00: 9 contracts offered/ }).click();
  const t = ticket(page);
  await expect(t.getByRole("textbox", { name: /Limit price/ })).toHaveValue("233.00");
  await t.getByLabel(/Quantity/).fill("4");
  await t.getByRole("button", { name: `Buy 4 ${FRONT} @ 233.00` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText("Filled 4 at 233.00.");
  await expect(page.getByTestId("ticket-position")).toHaveText("Position: +4");
  await expect(page.getByTestId("tape-row").first()).toContainText("233.00");
  await expect(page.getByTestId("tape-row").first()).toContainText("Buyer");
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^233\.00: 5 contracts offered/ })).toBeVisible();
  await expect(page.getByTestId("last-price")).toHaveText("233.00");
  await expect(page.getByTestId("account-strip")).toContainText("Initial margin$5,500.00");
  await expect(page.getByTestId("no-orders")).toBeVisible();
});

test("the ticket explains invalid input and refusals", async ({ page }) => {
  await signedIn(page, 375);
  const t = ticket(page);
  await t.getByRole("textbox", { name: /Limit price/ }).fill("230.10");
  await t.getByLabel(/Quantity/).fill("0");
  await t.getByRole("button", { name: /^Buy/ }).click();
  await expect(t.getByText("The limit price must be a multiple of the 0.25 tick.")).toBeVisible();
  await expect(t.getByText(/whole number of contracts/)).toBeVisible();
  await expect(t.getByRole("textbox", { name: /Limit price/ })).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByTestId("ticket-result")).toBeEmpty();
  expect(await layoutProblems(page)).toEqual([]);

  await t.getByRole("textbox", { name: /Limit price/ }).fill("300.00");
  await expect(t.getByText("Today's limits are 205.00 to 255.00.")).toBeVisible();
  await t.getByRole("button", { name: "Limit price: one tick higher" }).click(); // stepping snaps and moves one tick
  await t.getByRole("textbox", { name: /Limit price/ }).fill("230.00");
  await t.getByRole("button", { name: "Limit price: one tick lower" }).click();
  await expect(t.getByRole("textbox", { name: /Limit price/ })).toHaveValue("229.75");

  // $1,375 initial margin per contract: 800 contracts need $1.1M of a $1M paper account.
  await t.getByLabel(/Quantity/).fill("800");
  await expect(page.getByTestId("preview-refused")).toContainText("insufficient collateral");
  await t.getByRole("button", { name: /^Buy 800/ }).click();
  await expect(page.getByTestId("ticket-result")).toContainText("Rejected: insufficient collateral");

  // A sell stop needs only the stop price.
  await t.getByText("Sell", { exact: true }).click();
  await t.getByLabel("Order type").selectOption("stop");
  await expect(t.getByRole("textbox", { name: /Limit price/ })).toHaveCount(0);
  await t.getByRole("textbox", { name: /Stop price/ }).fill("228.00");
  await t.getByLabel(/Quantity/).fill("1");
  await t.getByRole("button", { name: `Sell 1 ${FRONT}` }).click();
  await expect(page.getByTestId("open-order")).toContainText(`Sell 1 ${FRONT}`);
  await expect(page.getByTestId("open-order")).toContainText("Stop");
});

test("contract choice follows the address and the selectors", async ({ page }) => {
  await mockApi(page);
  await open(page, "/trade/?s=FX-CRN-H27", 768);
  await expect(page.getByTestId("quote")).toContainText("FX-CRN-H27");
  await expect(page.getByLabel("Product")).toHaveValue("CRN");
  await page.getByLabel("Product").selectOption("KCA");
  await expect(page.getByTestId("quote")).toContainText("FX-KCA-Z26");
  await expect(page).toHaveURL(/\?s=FX-KCA-Z26$/);
  await page.getByTestId("contract-select").selectOption("FX-KCA-SPOT");
  await expect(page.getByTestId("quote")).toContainText("FX-KCA-SPOT");
  await expect(page.getByTestId("ladder-ask")).toHaveCount(6);
  // Signed out: the ticket invites the visitor to open an account instead.
  await expect(page.getByTestId("ticket-signin")).toBeVisible();

  await page.goto("/trade/?s=FX-NOPE-Z26");
  await expect(page.getByTestId("unknown-contract")).toContainText("FX-NOPE-Z26 is not a listed contract; showing FX-WHT-Z26");
  await page.goto("/trade/?s=FX-CCO-H27");
  await expect(page.getByTestId("halted")).toBeHidden();
  await page.goto("/trade/?s=FX-CCO-Z26");
  await expect(page.getByTestId("halted")).toBeVisible();
  await expect(page.getByTestId("ticket")).toBeVisible();
});

test("market data that is not marked simulated is not shown", async ({ page }) => {
  await mockApi(page);
  await page.routeWebSocket(/\/api\/v1\/stream$/, (ws) => {
    ws.onMessage((raw) => {
      const op = JSON.parse(String(raw)) as { op: string; channels?: string[] };
      for (const ch of op.channels ?? [])
        ws.send(JSON.stringify({ mode: "live", type: "snapshot", channel: ch, seq: 1, data: ch.startsWith("trades") ? [] : { bids: [{ priceCents: 1, qty: 1, orders: 1 }], asks: [] } }));
    });
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto("/trade/");
  await expect(page.getByTestId("quote")).toContainText(FRONT);
  await page.waitForTimeout(500);
  await expect(page.getByTestId("ladder")).toContainText("Loading the order book");
  await expect(page.getByTestId("ladder-bid")).toHaveCount(0);
});

test("a dropped stream shows reconnecting and recovers", async ({ page }) => {
  let n = 0;
  await mockApi(page);
  await page.routeWebSocket(/\/api\/v1\/stream$/, (ws) => {
    n++;
    if (n === 1) {
      ws.onMessage(() => {});
      setTimeout(() => ws.close(), 200);
      return;
    }
    ws.onMessage((raw) => {
      const op = JSON.parse(String(raw)) as { channels?: string[] };
      for (const ch of op.channels ?? [])
        ws.send(JSON.stringify({ mode: "simulation", type: "snapshot", channel: ch, seq: 1, data: ch.startsWith("trades") ? [] : { bids: [], asks: [] } }));
    });
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto("/trade/");
  await expect(page.getByTestId("stream-status")).toHaveText("Reconnecting…");
  await expect(page.getByTestId("stream-status")).toHaveText("Live");
  await expect(page.getByTestId("ladder-empty")).toBeVisible();
});

test("onboarding leads straight to the trading screen, signed in", async ({ page }) => {
  await mockApi(page);
  await open(page, "/start/", 375);
  await page.getByLabel("Account name").fill("new-farm");
  await page.getByLabel("Password").fill("planting season 26");
  await page.getByLabel(/I understand/).check();
  await page.getByRole("button", { name: "Open paper account" }).click();
  await page.getByRole("link", { name: "Start trading" }).click();
  await expect(page).toHaveURL(/\/trade\/$/);
  await expect(page.getByTestId("account-strip")).toContainText("new-farm");
  await expect(page.getByTestId("account-strip")).toContainText("$1,000,000.00");
  await expect(page.getByTestId("ticket-submit")).toBeVisible();
});

test("the price chart streams bars, switches interval and updates on a fill", async ({ page }) => {
  await signedIn(page);
  const chart = page.getByTestId("chart");
  const canvas = page.getByTestId("chart-canvas");
  await expect(canvas).toHaveAttribute("data-bars", "40");
  await expect(canvas).toHaveAttribute("aria-label", /^Price chart, 1 min bars: 40 bars, last close 232\.75/);
  await expect(page.getByTestId("chart-ohlc")).toContainText("C 232.75");
  await chart.getByRole("button", { name: "1 hour bars" }).click();
  await expect(chart.getByRole("button", { name: "1 hour bars" })).toHaveAttribute("aria-pressed", "true");
  await expect(canvas).toHaveAttribute("aria-label", /^Price chart, 1 hour bars: 40 bars/);

  // Hovering a bar shows its values.
  const box = (await canvas.boundingBox())!;
  await page.mouse.move(box.x + 30, box.y + box.height / 2);
  await expect(page.getByTestId("chart-ohlc")).not.toContainText("C 232.75");
  await page.mouse.move(box.x + box.width - 80, box.y + 5);

  // Buying through the offer at 233.25 prints into the current bar.
  await page.getByTestId("ladder").getByRole("button", { name: /^233\.25: 16 contracts offered/ }).click();
  await ticket(page).getByRole("textbox", { name: /Quantity/ }).fill("12");
  await ticket(page).getByRole("button", { name: `Buy 12 ${FRONT} @ 233.25` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText("Filled 12 at 233.00–233.25.");
  await expect(canvas).toHaveAttribute("aria-label", /last close 233\.25/);
  expect(await layoutProblems(page)).toEqual([]);
});

test("seasonal pattern: cited public reference per product, separate from simulated prices", async ({ page }) => {
  await signedIn(page);
  const s = page.getByTestId("seasonality");
  await expect(s.getByTestId("season-label")).toHaveText("Real-world reference · not FarmExc prices");
  // The frozen clock is in December, so December is described and highlighted.
  await expect(s.getByTestId("season-sentence")).toHaveText(
    /^In December, this reference price was typically .* \(median of 10 years, 2015–2024\)/,
  );
  const source = s.getByRole("link", { name: "Global price of Wheat" });
  await expect(source).toHaveAttribute("href", "https://fred.stlouisfed.org/series/PWHEAMTUSDM");
  await expect(s.getByTestId("season-source")).toContainText("IMF Primary Commodity Prices via FRED");
  // Screen readers get every month as a table.
  await expect(s.getByRole("table")).toContainText("June");
  await expect(s.getByRole("row")).toHaveCount(13);

  // Hovering a month describes it; leaving returns to this month.
  await s.locator('[data-month="5"]').hover();
  await expect(s.getByTestId("season-sentence")).toHaveText(/^In June,/);
  await page.getByRole("heading", { name: "Trade", exact: true }).hover();
  await expect(s.getByTestId("season-sentence")).toHaveText(/^In December,/);

  // Lean hogs use a proxy series, said so on the page.
  await page.getByLabel("Product").selectOption("LHG");
  await expect(s.getByRole("link", { name: "Global price of Swine" })).toBeVisible();
  await expect(s.getByTestId("season-source")).toContainText("used as a reference for lean hogs");

  // A product without a public series says so instead of inventing a pattern.
  await page.getByLabel("Product").selectOption("DTE");
  await expect(s.getByTestId("season-none")).toHaveText(/No free public monthly price series is linked to medjool dates yet/);
  await expect(s.getByTestId("season-plot")).toHaveCount(0);
});

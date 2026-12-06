import { expect, test, type Page } from "@playwright/test";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";
import type { MockExchange } from "./exchange";
import { FIXED_NOW, mockApi } from "./fixtures";

// The portfolio screen signed in, against the in-browser mock exchange (e2e/exchange.ts). The
// signed-out screen is in screens.spec.ts with the other pages.

const ME = "green-farm";

/** A busy account: futures long and short, a spot purchase in delivery, a resting order, receipts. */
function seed(ex: MockExchange) {
  ex.place(ME, { symbol: "FX-WHT-Z26", side: "buy", type: "limit", tif: "gtc", priceCents: 23_300, qty: 3 });
  ex.place(ME, { symbol: "FX-KCA-Z26", side: "sell", type: "market", tif: "ioc", qty: 2 });
  ex.place(ME, { symbol: "FX-CRN-SPOT", side: "buy", type: "market", tif: "ioc", qty: 2 });
  ex.place(ME, { symbol: "FX-SOY-H27", side: "buy", type: "limit", tif: "gtc", priceCents: 39_000, qty: 4 });
  const deadline = (h: number) => new Date(FIXED_NOW.getTime() + h * 3_600_000).toISOString().replace(".000Z", "Z");
  ex.escrows.push(
    {
      id: "s1:t77",
      symbol: "FX-WHT-SPOT",
      product: "WHT",
      buyer: "mill-co",
      seller: ME,
      qty: 1,
      units: 50,
      priceCents: 22_900,
      notionalCents: 1_145_000,
      state: "inspected",
      receiptId: 12,
      deadline: deadline(-20),
    },
    {
      id: "s1:t41",
      symbol: "FX-RCE-SPOT",
      product: "RCE",
      buyer: ME,
      seller: "delta-rice",
      qty: 1,
      units: 20,
      priceCents: 41_000,
      notionalCents: 820_000,
      state: "released",
      receiptId: 9,
      deadline: deadline(-60),
    },
  );
  ex.receipts.push(
    {
      id: 9,
      product: "RCE",
      grade: "No. 2",
      units: 20,
      location: "Stuttgart, AR",
      warehouse: "Delta Grain Store",
      owner: ME,
      status: "free",
    },
    {
      id: 14,
      product: "WHT",
      grade: "Hard red winter",
      units: 100,
      location: "Kansas City, MO",
      warehouse: "Prairie Elevator",
      owner: ME,
      status: "free",
    },
  );
}

async function signedIn(page: Page, width = 1280, prepare: (ex: MockExchange) => void = seed) {
  const ex = await mockApi(page, { signedIn: ME });
  prepare(ex);
  await open(page, "/portfolio/", width);
  await expect(page.getByTestId("margin-health")).toBeVisible();
  return ex;
}

for (const theme of ["dark", "light"] as const) {
  for (const width of WIDTHS) {
    test(`portfolio signed in ${theme} ${width}px`, async ({ page }) => {
      await setTheme(page, theme);
      await signedIn(page, width);
      await expect(page.getByTestId("position-row")).toHaveCount(3);
      await expect(page.getByTestId("delivery")).toHaveCount(3);
      await expect(page.getByTestId("open-order")).toHaveCount(1);
      await expectBannerOnScreen(page);
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
      await expectBannerOnScreen(page);
      await page.evaluate(() => window.scrollTo(0, 0));
      if (theme === "dark" || width === 375 || width === 1280) {
        await expect(page).toHaveScreenshot(`portfolio-in-${theme}-${width}.png`, { fullPage: true });
      }
    });
  }
}

test("positions, margin and deliveries match the exchange's figures", async ({ page }) => {
  const ex = await signedIn(page);
  const acct = ex.account(ME);

  // Positions: largest exposure first; names, side, value; each links to its trading screen.
  const rows = page.getByTestId("position-row");
  await expect(rows.nth(0)).toContainText("FX-KCA-Z26");
  await expect(rows.nth(0)).toContainText("Short 2");
  await expect(rows.filter({ hasText: "FX-WHT-Z26" })).toContainText("Long 3");
  await expect(rows.filter({ hasText: "FX-WHT-Z26" })).toContainText("Milling wheat · 50 t per contract");
  await expect(rows.filter({ hasText: "FX-CRN-SPOT" })).toContainText("spot");
  await expect(rows.filter({ hasText: "FX-WHT-Z26" }).getByRole("link")).toHaveAttribute("href", "/trade/?s=FX-WHT-Z26");

  // Margin health uses the account's own figures.
  const health = page.getByTestId("margin-health");
  await expect(page.getByTestId("health-level")).toHaveText("Healthy");
  await expect(health).toContainText("Initial margin");
  const pct = (acct.initialMarginCents * 10000) / acct.equityCents;
  await expect(page.getByTestId("health-used")).toHaveText(`${Math.trunc(pct / 100)}.${Math.trunc((pct % 100) / 10)}%`);
  await expect(page.getByRole("meter", { name: "Share of equity used by initial margin" })).toBeVisible();

  // Deliveries: active first; each side sees its own next step; money in escrow is the spot purchase.
  const d = page.getByTestId("delivery");
  await expect(d.nth(0)).toContainText("Sold 1 FX-WHT-SPOT @ 229.00");
  await expect(d.nth(0).getByTestId("delivery-next")).toHaveText("Inspection passed: waiting for the buyer to accept.");
  await expect(d.nth(1)).toContainText("Bought 2 FX-CRN-SPOT");
  await expect(d.nth(1).getByTestId("delivery-state")).toHaveText("Paid into escrow");
  await expect(d.nth(1).getByTestId("delivery-next")).toHaveText(/^Waiting for the seller to ship \(due in 2 days\)/);
  await expect(d.nth(2).getByTestId("delivery-state")).toHaveText("Completed");
  await expect(page.getByTestId("escrow-held")).toContainText(
    `$${(acct.settlementCents / 100).toLocaleString("en-US", { minimumFractionDigits: 2 })}`,
  );
  await expect(health).toContainText("Paid into escrow");
  // Receipts the account holds.
  await expect(page.getByTestId("receipt")).toHaveCount(2);
  await expect(page.getByTestId("receipt").first()).toContainText("#9 RCE · No. 2 · 20 units");
});

test("cancel an order from the portfolio; a new fill appears without reloading", async ({ page }) => {
  const ex = await signedIn(page);
  const order = page.getByTestId("open-order");
  await expect(order).toContainText("Buy 4 FX-SOY-H27 @ 390.00");
  await order.getByRole("button", { name: /Cancel order/ }).click();
  await expect(page.getByTestId("no-orders")).toBeVisible();

  // Another trade on the account (e.g. from a second tab) streams in: positions and deliveries refresh.
  ex.place(ME, { symbol: "FX-SOY-SPOT", side: "buy", type: "market", tif: "ioc", qty: 1 });
  await expect(page.getByTestId("position-row").filter({ hasText: "FX-SOY-SPOT" })).toContainText("Long 1");
  await expect(page.getByTestId("delivery").filter({ hasText: "FX-SOY-SPOT" })).toContainText("Paid into escrow");
});

test("empty account, watch and margin-call states", async ({ page }) => {
  const ex = await signedIn(page, 768, () => {});
  await expect(page.getByTestId("health-level")).toHaveText("No margin in use");
  await expect(page.getByTestId("no-positions")).toBeVisible();
  await expect(page.getByTestId("no-deliveries")).toContainText("T+2");
  await expect(page.getByTestId("receipts")).toHaveCount(0);

  ex.accountOverrides.set(ME, { initialMarginCents: 80_000_000, maintenanceMarginCents: 72_727_272, availableCents: 20_000_000 });
  await page.reload();
  await expect(page.getByTestId("health-level")).toHaveText("Watch");
  await expect(page.getByTestId("health-used")).toHaveText("80.0%");

  ex.accountOverrides.set(ME, {
    equityCents: 50_000_000,
    initialMarginCents: 66_000_000,
    maintenanceMarginCents: 60_000_000,
    availableCents: -16_000_000,
    marginCall: true,
  });
  await page.reload();
  await expect(page.getByTestId("health-level")).toHaveText("Margin call");
  await expect(page.getByTestId("margin-call")).toBeVisible();
  await expect(page.getByTestId("health-buffer")).toHaveText("-$100,000.00");
  expect(await axeViolations(page)).toEqual([]);
});

test("signed out: invited to open a paper account", async ({ page }) => {
  await mockApi(page);
  await open(page, "/portfolio/", 375);
  await expect(page.getByTestId("portfolio-signin")).toBeVisible();
  await page.getByRole("link", { name: "Open a paper account" }).first().click();
  await expect(page).toHaveURL(/\/start\/$/);
});

test("exchange unreachable: says so instead of showing stale or empty figures", async ({ page }) => {
  await mockApi(page, { signedIn: ME });
  await page.route("**/api/v1/account", (r) => r.fulfill({ status: 502, body: "Bad gateway" }));
  await open(page, "/portfolio/", 1280);
  await expect(page.getByTestId("account-unavailable")).toContainText("Account figures are unavailable");
  await expect(page.getByTestId("margin-health")).toHaveCount(0);
});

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
      sellerFeeCents: 50,
      buyerFeeCents: 150,
      state: "inspected",
      receiptId: 12,
      deadline: deadline(-20),
    },
    {
      id: "s1:t80",
      symbol: "FX-WHT-SPOT",
      product: "WHT",
      buyer: "bakery-guild",
      seller: ME,
      qty: 1,
      units: 50,
      priceCents: 23_050,
      notionalCents: 1_152_500,
      state: "funded",
      deadline: deadline(30),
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
  ex.profiles.set(ME, {
    account: ME,
    accountType: "farmer",
    legalName: "Green Farm Cooperative",
    country: "KE",
    organisation: "",
    beneficialOwner: "Green Farm Cooperative",
    plan: "free",
    status: "approved",
    submittedMs: FIXED_NOW.getTime() - 86_400_000,
    decidedMs: FIXED_NOW.getTime() - 3_600_000,
    decidedBy: "ops",
  });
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
      await expect(page.getByTestId("delivery")).toHaveCount(4);
      await expect(page.getByTestId("ship-form")).toBeVisible();
      await expect(page.locator("[data-testid=fill-row]:visible, [data-testid=fill-card]:visible").first()).toBeVisible();
      await expect(page.getByTestId("open-order")).toHaveCount(1);
      await expect(page.getByTestId("pp-status")).toHaveText("Approved");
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
  // Gross held in escrow, this side's trading fee and the net it receives.
  await expect(d.nth(0).getByTestId("delivery-money")).toContainText("$11,450.00");
  await expect(d.nth(0).getByTestId("delivery-fee")).toHaveText("$0.50");
  await expect(d.nth(0).getByTestId("delivery-net")).toHaveText("$11,449.50");
  await expect(d.nth(1)).toContainText("Sold 1 FX-WHT-SPOT @ 230.50");
  await expect(d.nth(1).getByTestId("delivery-next")).toHaveText("Ship a warehouse receipt for 50 units (due in 1 day 6 h).");
  await expect(d.nth(2)).toContainText("Bought 2 FX-CRN-SPOT");
  await expect(d.nth(2).getByTestId("delivery-state")).toHaveText("Paid into escrow");
  await expect(d.nth(2).getByTestId("delivery-next")).toHaveText(/^Waiting for the seller to ship \(due in 2 days\)/);
  await expect(d.nth(3).getByTestId("delivery-state")).toHaveText("Completed");
  // Only the delivery this account must act on has buttons.
  await expect(d.nth(0).getByRole("button")).toHaveCount(0);
  await expect(d.nth(2).getByRole("button")).toHaveCount(0);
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

test("seller ships a warehouse receipt; a larger receipt is split", async ({ page }) => {
  const ex = await signedIn(page);
  const d = page.getByTestId("delivery").filter({ hasText: "FX-WHT-SPOT @ 230.50" });
  const form = d.getByTestId("ship-form");
  // Only free wheat receipts with enough units are offered (not the rice receipt #9).
  await expect(form.getByRole("combobox", { name: "Warehouse receipt to deliver" }).locator("option")).toHaveText([
    "#14 · 100 units · Hard red winter · Prairie Elevator",
  ]);
  await expect(form).toContainText("The receipt is split: 50 units go to the buyer, 50 stay with you.");
  await form.getByRole("button", { name: "Ship receipt" }).click();
  await expect(page.getByTestId("delivery-notice")).toHaveText("Receipt #14 shipped for delivery s1:t80.");
  await expect(d.getByTestId("delivery-state")).toHaveText("Goods shipped");
  await expect(d.getByTestId("delivery-next")).toHaveText("Waiting for the exchange's inspector to check the goods.");
  await expect(d).toContainText("receipt #15");
  await expect(d.getByRole("button")).toHaveCount(0);
  expect(ex.escrows.find((e) => e.id === "s1:t80")?.state).toBe("goods_in_transit");
  // The rest of the receipt stays with the seller; the delivered part is pledged.
  await expect(page.getByTestId("receipt").filter({ hasText: "#16" })).toContainText("50 units");
  await expect(page.getByTestId("receipt").filter({ hasText: "#16" })).toContainText("available to deliver");
  await expect(page.getByTestId("receipt").filter({ hasText: "#15" })).toContainText("pledged to a delivery");
  expect(await axeViolations(page)).toEqual([]);
});

test("seller without a suitable receipt is told why", async ({ page }) => {
  await signedIn(page, 375, (ex) => {
    seed(ex);
    ex.receipts.splice(0, ex.receipts.length);
  });
  await expect(page.getByTestId("ship-none")).toContainText("You hold no free warehouse receipt for WHT with at least 50 units");
  expect(await layoutProblems(page)).toEqual([]);
});

function buyerSeed(ex: MockExchange) {
  const deadline = new Date(FIXED_NOW.getTime() + 20 * 3_600_000).toISOString().replace(".000Z", "Z");
  const base = { product: "WHT", symbol: "FX-WHT-SPOT", buyer: ME, seller: "plains-coop", qty: 1, units: 50, priceCents: 23_000, notionalCents: 1_150_000, deadline };
  ex.escrows.push({ ...base, id: "s0:t90", state: "inspected", receiptId: 31 }, { ...base, id: "s0:t91", state: "goods_in_transit", receiptId: 32 });
}

test("buyer accepts inspected goods after confirming, and disputes a shipment", async ({ page }) => {
  const ex = await signedIn(page, 1280, buyerSeed);
  const inspected = page.getByTestId("delivery").filter({ hasText: "s0:t90" });
  const shipped = page.getByTestId("delivery").filter({ hasText: "s0:t91" });
  await expect(shipped.getByRole("button", { name: "Accept goods" })).toHaveCount(0);

  await inspected.getByRole("button", { name: "Accept goods" }).click();
  const confirm = inspected.getByRole("group", { name: "Confirm acceptance" });
  await expect(confirm).toContainText("release $11,500.00 to the seller");
  await confirm.getByRole("button", { name: "Not yet" }).click();
  await expect(confirm).toHaveCount(0);
  expect(ex.escrows.find((e) => e.id === "s0:t90")?.state).toBe("inspected");
  await inspected.getByRole("button", { name: "Accept goods" }).click();
  await inspected.getByRole("button", { name: "Yes, accept and pay" }).click();
  await expect(page.getByTestId("delivery-notice")).toHaveText("Delivery s0:t90 completed: the receipt is yours.");
  await expect(inspected.getByTestId("delivery-state")).toHaveText("Completed");

  await shipped.getByRole("button", { name: "Raise a dispute" }).click();
  const form = shipped.getByTestId("dispute-form");
  const reason = form.getByRole("textbox", { name: "What is wrong with the goods?" });
  await form.getByRole("button", { name: "Send dispute" }).click();
  await expect(shipped.getByRole("alert")).toHaveText("Describe the problem in a few words.");
  await expect(reason).toHaveAttribute("aria-invalid", "true");
  await reason.fill("Moisture 16%");
  await form.getByRole("button", { name: "Send dispute" }).click();
  await expect(shipped.getByRole("alert")).toHaveText("Use letters, digits, spaces and basic punctuation only.");
  expect(await axeViolations(page)).toEqual([]);
  await reason.fill("Moisture 16 per cent, contract max 14");
  await form.getByRole("button", { name: "Send dispute" }).click();
  await expect(page.getByTestId("delivery-notice")).toHaveText("Dispute raised on delivery s0:t91; the exchange operator will decide.");
  await expect(shipped.getByTestId("delivery-state")).toHaveText("In dispute");
  await expect(shipped.getByRole("button")).toHaveCount(0);
});

test("a refused delivery action shows the exchange's reason and changes nothing", async ({ page }) => {
  const ex = await signedIn(page, 768, buyerSeed);
  await page.route("**/api/v1/escrows/*/accept", (r) =>
    r.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error: "escrow is in the wrong state" }) }),
  );
  const inspected = page.getByTestId("delivery").filter({ hasText: "s0:t90" });
  await inspected.getByRole("button", { name: "Accept goods" }).click();
  await inspected.getByRole("button", { name: "Yes, accept and pay" }).click();
  await expect(inspected.getByRole("alert")).toHaveText("escrow is in the wrong state");
  await expect(inspected.getByTestId("delivery-state")).toHaveText("Inspected");
  await expect(page.getByTestId("delivery-notice")).toHaveCount(0);
  expect(ex.escrows.find((e) => e.id === "s0:t90")?.state).toBe("inspected");
});

test("trade history: own fills with value and fee, filter, older pages, live update", async ({ page }) => {
  const ex = await signedIn(page, 1280, (ex) => {
    seed(ex);
    // Enough trades for a second page (50 per page).
    for (let k = 0; k < 60; k++) ex.place(ME, { symbol: "FX-CRN-H27", side: k % 2 ? "sell" : "buy", type: "market", tif: "ioc", qty: 1 });
  });
  const hist = page.getByTestId("trade-history");
  const mine = ex.fills.filter((f) => f.account === ME);
  expect(mine.length).toBeGreaterThan(50);
  const rows = hist.getByTestId("fill-row");
  await expect(rows).toHaveCount(50);
  // Newest first; buy/sell, price, value and fee as the exchange reported them.
  const newest = mine[mine.length - 1]!;
  await expect(rows.first()).toContainText(`${newest.side === "buy" ? "Buy" : "Sell"} 1 FX-CRN-H27`);
  await expect(rows.first()).toContainText("$1.50");
  await expect(rows.first()).toContainText("Took liquidity");
  await expect(rows.first().getByRole("link")).toHaveAttribute("href", "/trade/?s=FX-CRN-H27");
  await hist.getByRole("button", { name: "Show older trades" }).click();
  await expect(rows).toHaveCount(mine.length);
  await expect(hist.getByRole("button", { name: "Show older trades" })).toHaveCount(0);
  const fees = mine.reduce((s, f) => s + f.feeCents, 0);
  await expect(hist.getByTestId("history-totals")).toContainText(`${mine.length} trades shown`);
  await expect(hist.getByTestId("history-totals")).toContainText(`$${(fees / 100).toFixed(2)}`);

  await hist.getByTestId("history-filter").selectOption("FX-KCA-Z26");
  await expect(rows).toHaveCount(mine.filter((f) => f.symbol === "FX-KCA-Z26").length);
  await expect(rows.first()).toContainText("Sell");
  await expect(rows.first()).toContainText("FX-KCA-Z26");

  // A new fill streams in on the account: the list refreshes without reloading the page.
  await hist.getByTestId("history-filter").selectOption("");
  ex.place(ME, { symbol: "FX-SOY-SPOT", side: "buy", type: "market", tif: "ioc", qty: 2 });
  await expect(rows.first()).toContainText("Buy 2 FX-SOY-SPOT");
  expect(await axeViolations(page)).toEqual([]);
});

test("trade history on a phone: cards; empty and unavailable states", async ({ page }) => {
  await signedIn(page, 375);
  await expect(page.getByTestId("fill-card").first()).toBeVisible();
  await expect(page.getByTestId("fill-row").first()).toBeHidden();
  expect(await layoutProblems(page)).toEqual([]);

  await page.route("**/api/v1/fills*", (r) => r.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error: "trade history unavailable" }) }));
  await page.reload();
  await expect(page.getByTestId("history-error")).toContainText("Trade history is unavailable: trade history unavailable");
});

test("trade history empty for a new account", async ({ page }) => {
  await signedIn(page, 768, () => {});
  await expect(page.getByTestId("no-fills")).toContainText("No trades yet");
});

test("participant profile: send for review, then fix it when the operator asks for changes", async ({ page }) => {
  const ex = await signedIn(page, 375, () => {});
  const pp = page.getByTestId("participant-profile");
  await expect(pp.getByTestId("pp-status")).toHaveText("Not submitted");
  await pp.getByRole("button", { name: "Send for review" }).click();
  await expect(pp.getByRole("alert")).toHaveText("Please correct the highlighted fields.");
  await expect(pp.getByText("Choose what describes you best.")).toBeVisible();
  await expect(pp.getByRole("textbox", { name: "Legal name" })).toHaveAttribute("aria-invalid", "true");
  await pp.getByRole("radio", { name: /Farmer or producer/ }).check();
  await pp.getByRole("textbox", { name: "Legal name" }).fill("  Wanjiru   Kamau ");
  await pp.getByRole("combobox", { name: "Country" }).selectOption("KE");
  await pp.getByRole("textbox", { name: /Organisation/ }).fill("Kamau <Farms>");
  await pp.getByRole("button", { name: "Send for review" }).click();
  await expect(pp.getByText(/Organisation: letters, digits/)).toBeVisible();
  await pp.getByRole("textbox", { name: /Organisation/ }).fill("Kamau Family Farms");
  expect(await axeViolations(page)).toEqual([]);
  expect(await layoutProblems(page)).toEqual([]);
  await pp.getByRole("button", { name: "Send for review" }).click();
  await expect(pp.getByTestId("pp-status")).toHaveText("Waiting for review");
  await expect(pp).toContainText("Wanjiru Kamau");
  await expect(pp).toContainText("Kenya");
  expect(ex.profiles.get(ME)).toMatchObject({ accountType: "farmer", legalName: "Wanjiru Kamau", country: "KE", organisation: "Kamau Family Farms", beneficialOwner: "Wanjiru Kamau" });

  // The operator asks for changes; the participant sees the note and resends.
  Object.assign(ex.profiles.get(ME)!, { status: "rejected", note: "Organisation name does not match the registry" });
  await page.reload();
  await expect(pp.getByTestId("pp-status")).toHaveText("Changes needed");
  await expect(pp.getByTestId("pp-note")).toHaveText("The operator asked for changes: “Organisation name does not match the registry”");
  await pp.getByRole("button", { name: "Fix and resend" }).click();
  await expect(pp.getByRole("textbox", { name: "Legal name" })).toHaveValue("Wanjiru Kamau");
  await pp.getByRole("textbox", { name: /Organisation/ }).fill("Kamau Farms Ltd");
  await pp.getByRole("textbox", { name: /Beneficial owner/ }).fill("Kamau Holdings");
  await pp.getByRole("button", { name: "Send for review" }).click();
  await expect(pp.getByTestId("pp-status")).toHaveText("Waiting for review");
  expect(ex.profiles.get(ME)).toMatchObject({ organisation: "Kamau Farms Ltd", beneficialOwner: "Kamau Holdings", status: "submitted" });
});

import { expect, test, type APIRequestContext } from "@playwright/test";
import { axeViolations, layoutProblems, open } from "./checks";

// The public screens against a real farmexcd + PostgreSQL (scripts/live-e2e.sh starts them and sets
// FARMEXC_API; the test server proxies /api/* to it, as Caddy does in production). No mocks.
test.skip(!process.env.FARMEXC_API, "needs a running farmexcd: scripts/live-e2e.sh");
test.describe.configure({ mode: "serial" });

const run = Date.now().toString(36);

/** Every test account's password (real Argon2id on the server). */
const PW = "live e2e password 2026";

/** Opens the account (create), or signs in when an earlier step already created it. */
async function signIn(request: APIRequestContext, account: string) {
  const r = await request.post("/api/v1/session", { data: { account, password: PW, create: true } });
  if (r.status() !== 409) return r;
  return request.post("/api/v1/session", { data: { account, password: PW } });
}

async function session(request: APIRequestContext, account: string): Promise<string> {
  const r = await signIn(request, account);
  expect(r.status()).toBe(200);
  expect(r.headers()["x-farmexc-mode"]).toBe("simulation");
  const body = await r.json();
  expect(body.mode).toBe("simulation");
  return body.data.token as string;
}

test("health and simulation marking through the proxy", async ({ request }) => {
  const h = await request.get("/healthz");
  expect(h.status()).toBe(200);
  const r = await request.get("/api/v1/instruments");
  expect(r.headers()["x-farmexc-mode"]).toBe("simulation");
  const body = await r.json();
  expect(body.mode).toBe("simulation");
  expect(body.data.length).toBeGreaterThan(100);
});

test("home shows the server's settlement prices, then a real simulated trade", async ({ page, request }) => {
  await open(page, "/", 1280);
  const wht = page.getByTestId("heat-WHT");
  await expect(wht).toContainText("230.00"); // simulated opening settlement (server/internal/refdata)
  await expect(page.getByTestId("market-unavailable")).toHaveCount(0);
  const front = (await page
    .getByTestId("ticker")
    .locator("ul")
    .first()
    .locator("li")
    .first()
    .locator("span")
    .first()
    .textContent())!;
  expect(front).toMatch(/^FX-WHT-[FGHJKMNQUVXZ]\d\d$/);

  // Two paper accounts trade 2 lots of the front month at 231.00 (+0.43% from 230.00).
  const seller = await session(request, `e2e-s-${run}`);
  const buyer = await session(request, `e2e-b-${run}`);
  const order = (token: string, side: string) =>
    request.post("/api/v1/orders", {
      headers: { Authorization: `Bearer ${token}` },
      data: { symbol: front, side, type: "limit", tif: "gtc", priceCents: 23_100, qty: 2 },
    });
  expect((await order(seller, "sell")).status()).toBe(200);
  const fill = await order(buyer, "buy");
  expect(fill.status()).toBe(200);
  expect(JSON.stringify(await fill.json())).toContain('"trade"');

  await page.reload();
  await expect(wht).toContainText("231.00");
  await expect(wht).toContainText("+0.43%");
  await expect(wht).toHaveAttribute("data-heat", "1");
  expect(await layoutProblems(page)).toEqual([]);
});

test("directory lists the server's contracts", async ({ page, request }) => {
  const today = new Date().toISOString().slice(0, 10);
  const all = (await (await request.get("/api/v1/instruments")).json()).data as {
    product: string;
    lastTradingDay?: string;
  }[];
  const wht = all.filter((i) => i.product === "WHT" && (!i.lastTradingDay || i.lastTradingDay >= today));
  expect(wht.length).toBeGreaterThanOrEqual(5);
  await open(page, "/markets/#WHT", 1280);
  const card = page.getByTestId("product-WHT");
  await expect(card.locator("details")).toHaveAttribute("open", "");
  await expect(card.getByRole("rowheader", { name: /FX-WHT-SPOT/ })).toBeVisible();
  await expect(card.getByRole("row")).toHaveCount(wht.length + 1); // + header row
  await expect(page.getByTestId("product-DTE").getByText("Listed contracts (spot)")).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
});

test("onboarding opens a funded paper account on the server", async ({ page }) => {
  await open(page, "/start/", 375);
  await page.getByLabel("Account name").fill(`e2e-new-${run}`);
  await page.getByLabel("Password").fill(PW);
  await page.getByLabel(/I understand/).check();
  await page.getByRole("button", { name: "Open paper account" }).click();
  const welcome = page.getByTestId("welcome");
  await expect(welcome).toContainText(`Welcome, e2e-new-${run}`);
  await expect(welcome).toContainText("$1,000,000.00");
  await page.reload();
  await expect(page.getByTestId("welcome")).toContainText("$1,000,000.00");
  // The real server checks the password: wrong one refused, right one opens the same account.
  const wrong = await page.request.post("/api/v1/session", { data: { account: `e2e-new-${run}`, password: "not the password 1" } });
  expect(wrong.status()).toBe(401);
  const again = await page.request.post("/api/v1/session", { data: { account: `e2e-new-${run}`, password: PW } });
  expect(again.status()).toBe(200);
  const taken = await page.request.post("/api/v1/session", { data: { account: `e2e-new-${run}`, password: "someone else 2026", create: true } });
  expect(taken.status()).toBe(409);
  const nopw = await page.request.post("/api/v1/session", { data: { account: `e2e-nopw-${run}` } });
  expect(nopw.status()).toBe(400);
  // A reserved name is refused by the server too, not only by the form.
  const r = await signIn(page.request, "mm-sim-x1");
  expect(r.status()).toBe(400);
});

test("trading screen: place, amend, cancel, fill, position and margin on the real exchange", async ({ page, request }) => {
  const me = `e2e-t-${run}`;
  const r = await signIn(request, me);
  const s = (await r.json()).data;
  await page.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(s));
  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; product: string; month?: string; lastTradingDay?: string }[];
  const today = new Date().toISOString().slice(0, 10);
  const front = all.filter((i) => i.product === "SOY" && i.month && i.lastTradingDay! >= today).sort((a, b) => a.month!.localeCompare(b.month!))[0]!.symbol;

  await open(page, `/trade/?s=${front}`, 1280);
  await expect(page.getByTestId("stream-status")).toHaveText("Live");
  await expect(page.getByTestId("quote")).toContainText(front);
  await expect(page.getByTestId("no-orders")).toBeVisible();
  const t = page.getByTestId("ticket");
  const price = t.getByRole("textbox", { name: /Limit price/ });
  const qty = t.getByRole("textbox", { name: /Quantity/ });

  // Resting buy 2 @ 399.00 (soybeans settle at 400.00): margin preview comes from the real risk engine.
  await price.fill("399.00");
  await qty.fill("2");
  await expect(page.getByTestId("preview-margin")).toContainText("→ $4,400.00"); // 2 × 110% × $40 × 50 t
  await t.getByRole("button", { name: `Buy 2 ${front} @ 399.00` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText(/Order \d+ is working\./);
  const row = page.getByTestId("open-order");
  await expect(row).toContainText(`Buy 2 ${front} @ 399.00`);
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^399\.00: 2 contracts bid/ })).toBeVisible();

  await row.getByRole("button", { name: /Amend order/ }).click();
  await row.getByLabel("New price").fill("398.50");
  await row.getByRole("button", { name: "Save" }).click();
  await expect(row).toContainText(`Buy 2 ${front} @ 398.50`);
  await expect(page.getByTestId("ladder").getByRole("button", { name: /^398\.50: 2 contracts bid/ })).toBeVisible();
  await row.getByRole("button", { name: /Cancel order/ }).click();
  await expect(page.getByTestId("no-orders")).toBeVisible();
  await expect(page.getByTestId("ladder-empty")).toBeVisible();

  // Another paper account offers 3 @ 401.00; buying 3 there fills, the tape prints, a position appears.
  const other = await session(request, `e2e-o-${run}`);
  const offer = await request.post("/api/v1/orders", {
    headers: { Authorization: `Bearer ${other}` },
    data: { symbol: front, side: "sell", type: "limit", tif: "gtc", priceCents: 40_100, qty: 3 },
  });
  expect(offer.status()).toBe(200);
  const ask = page.getByTestId("ladder").getByRole("button", { name: /^401\.00: 3 contracts offered/ });
  await expect(ask).toBeVisible();
  await ask.click();
  await qty.fill("3");
  await t.getByRole("button", { name: `Buy 3 ${front} @ 401.00` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText("Filled 3 at 401.00.");
  await expect(page.getByTestId("ticket-position")).toHaveText("Position: +3");
  await expect(page.getByTestId("tape-row").first()).toContainText("401.00");
  await expect(page.getByTestId("last-price")).toHaveText("401.00");
  await expect(page.getByTestId("chart-canvas")).toHaveAttribute("aria-label", /bars: 1 bar, last close 401\.00/);
  await expect(page.getByTestId("account-strip")).toContainText("Initial margin$6,600.00");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("the whole journey in one browser: open an account, find a contract, place, amend, cancel, fill, then see position and margin", async ({ page, request }) => {
  // Everything the user does here goes through the screens; only the counterparty's offer comes from another account's API session.
  const me = `e2e-j-${run}`;
  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; product: string; month?: string; lastTradingDay?: string }[];
  const today = new Date().toISOString().slice(0, 10);
  const sym = all.filter((i) => i.product === "CRN" && i.month && i.lastTradingDay! >= today).sort((a, b) => a.month!.localeCompare(b.month!))[0]!.symbol;
  const crn = (await (await request.get("/api/v1/instruments")).json()).data.find((i: { symbol: string }) => i.symbol === sym) as { settlementCents: number; tickCents: number };
  const px = crn.settlementCents;
  const fmt = (c: number) => (c / 100).toFixed(2);

  // 1. Onboard.
  await open(page, "/", 1280);
  await page.getByRole("main").getByRole("link", { name: "Open a paper account" }).first().click();
  await expect(page).toHaveURL(/\/start\/$/);
  await page.getByLabel("Account name").fill(me);
  await page.getByLabel("Password").fill(PW);
  await page.getByLabel(/I understand/).check();
  await page.getByRole("button", { name: "Open paper account" }).click();
  await expect(page.getByTestId("welcome")).toContainText("$1,000,000.00");

  // 2. View the market: directory → the corn card → the contract's trading screen.
  await page.getByRole("link", { name: "Browse contracts" }).click();
  await expect(page).toHaveURL(/\/markets\/$/);
  const card = page.getByTestId("product-CRN");
  await card.locator("summary").first().click();
  await card.getByRole("link", { name: sym }).click();
  await expect(page).toHaveURL(new RegExp(`/trade/\\?s=${sym}$`));
  await expect(page.getByTestId("stream-status")).toHaveText("Live");
  await expect(page.getByTestId("quote")).toContainText(sym);
  const t = page.getByTestId("ticket");
  const price = t.getByRole("textbox", { name: /Limit price/ });
  const qty = t.getByRole("textbox", { name: /Quantity/ });

  // 3. Place a resting bid, amend it, cancel it.
  const bid = px - 4 * crn.tickCents;
  await price.fill(fmt(bid));
  await qty.fill("1");
  await t.getByRole("button", { name: `Buy 1 ${sym} @ ${fmt(bid)}` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText(/Order \d+ is working\./);
  const row = page.getByTestId("open-order");
  await expect(row).toContainText(`Buy 1 ${sym} @ ${fmt(bid)}`);
  await row.getByRole("button", { name: /Amend order/ }).click();
  await row.getByLabel("New price").fill(fmt(bid - crn.tickCents));
  await row.getByRole("button", { name: "Save" }).click();
  await expect(row).toContainText(`Buy 1 ${sym} @ ${fmt(bid - crn.tickCents)}`);
  await row.getByRole("button", { name: /Cancel order/ }).click();
  await expect(page.getByTestId("no-orders")).toBeVisible();

  // 4. Another account offers 2; take them from the ladder: fill, tape, position, margin.
  const other = await session(request, `e2e-k-${run}`);
  const ask = px + crn.tickCents;
  const offer = await request.post("/api/v1/orders", {
    headers: { Authorization: `Bearer ${other}` },
    data: { symbol: sym, side: "sell", type: "limit", tif: "gtc", priceCents: ask, qty: 2 },
  });
  expect(offer.status()).toBe(200);
  await page.getByTestId("ladder").getByRole("button", { name: new RegExp(`^${fmt(ask).replace(".", "\\.")}: 2 contracts offered`) }).click();
  await qty.fill("2");
  await t.getByRole("button", { name: `Buy 2 ${sym} @ ${fmt(ask)}` }).click();
  await expect(page.getByTestId("ticket-result")).toHaveText(`Filled 2 at ${fmt(ask)}.`);
  await expect(page.getByTestId("ticket-position")).toHaveText("Position: +2");
  await expect(page.getByTestId("tape-row").first()).toContainText(fmt(ask));
  await expect(page.getByTestId("account-strip")).toContainText(/Initial margin\$[1-9]/);

  // 5. The portfolio, reached from the navigation, shows the same position, margin and trade.
  await page.getByRole("navigation").getByRole("link", { name: "Portfolio" }).first().click();
  await expect(page).toHaveURL(/\/portfolio\/$/);
  await expect(page.getByTestId("position-row").filter({ hasText: sym })).toContainText("Long 2");
  await expect(page.getByTestId("health-level")).toHaveText("Healthy");
  await expect(page.getByTestId("health-used")).toHaveText(/^0\.[1-9]\d*%$/); // a small but non-zero share of $1M
  const fill = page.getByTestId("fill-row").filter({ hasText: sym });
  await expect(fill).toContainText(`Buy 2 ${sym}`);
  await expect(fill).toContainText("Took liquidity");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("trading screen chart draws the real exchange's bars", async ({ page }) => {
  await open(page, "/trade/?s=FX-WHT-SPOT", 768);
  await expect(page.getByTestId("stream-status")).toHaveText("Live");
  const canvas = page.getByTestId("chart-canvas");
  await expect(canvas).toHaveAttribute("aria-label", /^Price chart, 1 min bars: (no trades yet|\d+ bars)/);
  await page.getByTestId("chart").getByRole("button", { name: "1 day bars" }).click();
  await expect(canvas).toHaveAttribute("aria-label", /^Price chart, 1 day bars/);
});

test("portfolio: position, margin, open order and spot delivery from the real exchange", async ({ page, request }) => {
  const me = `e2e-p-${run}`;
  const r = await signIn(request, me);
  const s = (await r.json()).data;
  const token = s.token as string;
  const other = await session(request, `e2e-q-${run}`);
  const sym = "FX-CRN-SPOT";
  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; settlementCents: number; tickCents: number }[];
  const crn = all.find((i) => i.symbol === sym)!;
  const px = crn.settlementCents;

  // The other account offers 2 spot lots; this account buys them: a spot trade opens an escrow.
  const offer = await request.post("/api/v1/orders", {
    headers: { Authorization: `Bearer ${other}` },
    data: { symbol: sym, side: "sell", type: "limit", tif: "gtc", priceCents: px, qty: 2 },
  });
  expect(offer.status()).toBe(200);
  const buy = await request.post("/api/v1/orders", {
    headers: { Authorization: `Bearer ${token}` },
    data: { symbol: sym, side: "buy", type: "limit", tif: "ioc", priceCents: px, qty: 2 },
  });
  expect(buy.status()).toBe(200);
  // And a resting order to manage from the portfolio.
  const rest = await request.post("/api/v1/orders", {
    headers: { Authorization: `Bearer ${token}` },
    data: { symbol: sym, side: "buy", type: "limit", tif: "gtc", priceCents: px - 10 * crn.tickCents, qty: 1 },
  });
  expect(rest.status()).toBe(200);
  // The ledger posts fills (and opens the escrow) just after the order reply, so wait for it
  // before opening the page; otherwise the page loads first and only sees it on its 15 s refresh.
  await expect
    .poll(async () => ((await (await request.get("/api/v1/escrows", { headers: { Authorization: `Bearer ${token}` } })).json()).data ?? []).length)
    .toBe(1);

  await page.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(s));
  await open(page, "/portfolio/", 1280);
  await expect(page.getByTestId("position-row").filter({ hasText: sym })).toContainText("Long 2");
  const notional = 2 * 50 * px;
  const usd = `$${(notional / 100).toLocaleString("en-US", { minimumFractionDigits: 2 })}`;
  const d = page.getByTestId("delivery");
  await expect(d).toHaveCount(1);
  await expect(d).toContainText(`Bought 2 ${sym}`);
  await expect(d.getByTestId("delivery-state")).toHaveText("Paid into escrow");
  await expect(d.getByTestId("delivery-next")).toHaveText(/^Waiting for the seller to ship \(due in (1 day 23 h|2 days)\)/);
  await expect(page.getByTestId("escrow-held")).toContainText(usd);
  await expect(page.getByTestId("margin-health")).toContainText(usd); // paid into escrow, from the ledger
  await expect(page.getByTestId("health-level")).toHaveText(/Healthy|No margin in use/);

  const order = page.getByTestId("open-order");
  await expect(order).toHaveCount(1);
  await order.getByRole("button", { name: /Cancel order/ }).click();
  await expect(page.getByTestId("no-orders")).toBeVisible();
  // Trade history from the ledger: the buy with the fee the ledger charged (taker $1.50 a contract).
  const fill = page.getByTestId("fill-row").filter({ hasText: sym });
  await expect(fill).toHaveCount(1);
  await expect(fill).toContainText(`Buy 2 ${sym}`);
  await expect(fill).toContainText("Took liquidity");
  await expect(fill).toContainText(usd);
  await expect(fill).toContainText("$3.00");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);

  // The seller's side of the same trade: asked to ship, told it holds no receipt; its own fill as maker.
  const seller = await (await signIn(request, `e2e-q-${run}`)).json();
  await page.evaluate((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(seller.data));
  await page.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(seller.data));
  await page.reload();
  await expect(page.getByTestId("delivery").getByTestId("delivery-next")).toHaveText(/^Ship a warehouse receipt for 100 units/);
  await expect(page.getByTestId("ship-none")).toContainText("You hold no free warehouse receipt for CRN");
  const sold = page.getByTestId("fill-row").filter({ hasText: sym });
  await expect(sold).toContainText(`Sell 2 ${sym}`);
  await expect(sold).toContainText("Provided liquidity");
  await expect(sold).toContainText("$1.00");
});

test("a spot delivery end to end: operator issues a receipt, seller ships, operator inspects, buyer accepts", async ({ browser, request }) => {
  const opToken = process.env.FARMEXC_E2E_ADMIN_TOKEN;
  expect(opToken, "scripts/live-e2e.sh provides an operator token").toBeTruthy();
  const run = Date.now().toString(36);
  const buyerName = `e2e-b-${run}`;
  const sellerName = `e2e-s-${run}`;
  const sess = async (account: string) => (await (await signIn(request, account)).json()).data;
  const buyer = await sess(buyerName);
  const seller = await sess(sellerName);
  const sym = "FX-DTE-SPOT";
  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; settlementCents: number; size: number }[];
  const dte = all.find((i) => i.symbol === sym)!;
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${seller.token}` }, data: { symbol: sym, side: "sell", type: "limit", tif: "gtc", priceCents: dte.settlementCents, qty: 1 } })).status()).toBe(200);
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${buyer.token}` }, data: { symbol: sym, side: "buy", type: "limit", tif: "ioc", priceCents: dte.settlementCents, qty: 1 } })).status()).toBe(200);

  const asOperator = await browser.newContext();
  const opPage = await asOperator.newPage();
  await open(opPage, "/admin/", 1280);
  await opPage.getByRole("textbox", { name: "Operator token" }).fill(opToken!);
  await opPage.getByRole("button", { name: "Open the operator desk" }).click();
  await expect(opPage.getByTestId("operator")).toContainText("e2e-ops");
  // Issue the seller a receipt for 8 t of dates (the trade needs 5 t: the receipt is split).
  const ir = opPage.getByTestId("issue-receipt");
  await ir.getByLabel("Product").selectOption("DTE");
  await ir.getByLabel("Grade").fill("Medjool Jumbo");
  await ir.getByLabel("Units (t)").fill("8");
  await ir.getByLabel("Owner account").fill(sellerName);
  await ir.getByLabel("Warehouse").fill("Arava Cold Store");
  await ir.getByLabel("Location").fill("Hatzeva");
  await ir.getByRole("button", { name: "Issue receipt" }).click();
  await expect(ir.getByTestId("ir-notice")).toContainText(`issued to ${sellerName}: 8 units of DTE`);

  const asSeller = await browser.newContext();
  await asSeller.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(seller));
  const sp = await asSeller.newPage();
  await open(sp, "/portfolio/", 1280);
  const form = sp.getByTestId("ship-form");
  await expect(form).toContainText("The receipt is split: 5 units go to the buyer, 3 stay with you.");
  await form.getByRole("button", { name: "Ship receipt" }).click();
  await expect(sp.getByTestId("delivery-state")).toHaveText("Goods shipped");

  const dd = opPage.getByTestId("delivery-desk");
  await dd.getByRole("button", { name: "Awaiting inspection" }).click();
  const item = dd.getByTestId("dd-item").filter({ hasText: sellerName });
  await item.getByRole("textbox", { name: "Grade found" }).fill("Medjool Jumbo");
  await item.getByLabel("Lab report (only its fingerprint is sent)").setInputFiles({ name: "lab.txt", mimeType: "text/plain", buffer: Buffer.from(`lab ${run}`) });
  await expect(item.getByRole("textbox", { name: "Report SHA-256" })).toHaveValue(/^[0-9a-f]{64}$/);
  await item.getByRole("button", { name: "Record pass" }).click();
  await expect(dd.getByTestId("dd-notice")).toContainText("passed inspection");

  const asBuyer = await browser.newContext();
  await asBuyer.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(buyer));
  const bp = await asBuyer.newPage();
  await open(bp, "/portfolio/", 768);
  const d = bp.getByTestId("delivery");
  await expect(d.getByTestId("delivery-state")).toHaveText("Inspected");
  await d.getByRole("button", { name: "Accept goods" }).click();
  await d.getByRole("button", { name: "Yes, accept and pay" }).click();
  await expect(d.getByTestId("delivery-state")).toHaveText("Completed");
  await expect(bp.getByTestId("receipt")).toContainText("Medjool Jumbo · 5 units");
  expect(await axeViolations(bp)).toEqual([]);

  // The seller was paid: escrow released into the seller's cash in the ledger.
  await sp.reload();
  await expect(sp.getByTestId("delivery-state")).toHaveText("Completed");
  await expect(sp.getByTestId("receipt")).toContainText("Medjool Jumbo · 3 units");
  for (const c of [asOperator, asSeller, asBuyer]) await c.close();
});

test("identity review and surveillance end to end: two accounts of one owner trade, the operator sees a wash trade", async ({ browser, request }) => {
  const opToken = process.env.FARMEXC_E2E_ADMIN_TOKEN;
  expect(opToken, "scripts/live-e2e.sh provides an operator token").toBeTruthy();
  const run = Date.now().toString(36);
  const names = [`e2e-w1-${run}`, `e2e-w2-${run}`];
  const sess = async (account: string) => (await (await signIn(request, account)).json()).data;
  const [a, b] = [await sess(names[0]!), await sess(names[1]!)];

  // Both participants fill in their profile on the portfolio, declaring the same beneficial owner.
  for (const [s, legal] of [
    [a, "Shared Owner East"],
    [b, "Shared Owner West"],
  ] as const) {
    const ctx = await browser.newContext();
    await ctx.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(s));
    const p = await ctx.newPage();
    await open(p, "/portfolio/", 1280);
    const pp = p.getByTestId("participant-profile");
    await pp.getByRole("radio", { name: /Buyer or trader/ }).check();
    await pp.getByRole("textbox", { name: "Legal name" }).fill(legal);
    await pp.getByRole("combobox", { name: "Country" }).selectOption("IL");
    await pp.getByRole("textbox", { name: /Beneficial owner/ }).fill(`Holding ${run}`);
    await pp.getByRole("button", { name: "Send for review" }).click();
    await expect(pp.getByTestId("pp-status")).toHaveText("Waiting for review");
    await ctx.close();
  }

  const asOperator = await browser.newContext();
  const op = await asOperator.newPage();
  await open(op, "/admin/", 1280);
  await op.getByRole("textbox", { name: "Operator token" }).fill(opToken!);
  await op.getByRole("button", { name: "Open the operator desk" }).click();
  const kyc = op.getByTestId("kyc-review");
  for (const n of names) {
    const item = kyc.getByTestId("kyc-item").filter({ has: op.getByTestId("kyc-account").getByText(n, { exact: true }) });
    await expect(item.getByTestId("kyc-shared")).toContainText(names.find((x) => x !== n)!);
    await item.getByRole("button", { name: "Approve" }).click();
    await expect(kyc.getByTestId("kyc-notice")).toHaveText(`${n} approved.`);
  }

  // They trade with each other on the real exchange.
  const sym = "FX-WHT-SPOT";
  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; settlementCents: number }[];
  const px = all.find((i) => i.symbol === sym)!.settlementCents;
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${a.token}` }, data: { symbol: sym, side: "sell", type: "limit", tif: "gtc", priceCents: px, qty: 1 } })).status()).toBe(200);
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${b.token}` }, data: { symbol: sym, side: "buy", type: "limit", tif: "ioc", priceCents: px, qty: 1 } })).status()).toBe(200);

  const sv = op.getByTestId("surveillance");
  const alert = sv.getByTestId("sv-item").filter({ hasText: `${names[1]} bought 1 from ${names[0]}` });
  await expect(async () => {
    await sv.getByRole("button", { name: "All" }).click();
    await sv.getByRole("button", { name: "Open" }).click();
    await expect(alert).toHaveCount(1, { timeout: 1000 });
  }).toPass({ timeout: 15_000 });
  await expect(alert.getByTestId("sv-kind")).toHaveText("Wash trade");
  await alert.getByRole("radio", { name: "Escalate for action" }).check();
  await alert.getByRole("textbox", { name: "Note (kept with the alert)" }).fill("Same holding on both sides");
  await alert.getByRole("button", { name: "Escalate" }).click();
  await expect(sv.getByTestId("sv-notice")).toContainText("escalated for action");
  expect(await axeViolations(op)).toEqual([]);
  await asOperator.close();
});

test("contract wizard on the real exchange: list a long-dated month, then trade it with the margin check", async ({ browser, request }) => {
  const opToken = process.env.FARMEXC_E2E_ADMIN_TOKEN;
  expect(opToken, "scripts/live-e2e.sh provides an operator token").toBeTruthy();
  const ctx = await browser.newContext();
  await ctx.addInitScript((t) => sessionStorage.setItem("farmexc-operator", t), opToken!);
  const page = await ctx.newPage();
  await open(page, "/admin/", 1280);
  const cw = page.getByTestId("contract-wizard");
  await cw.getByLabel("1. Product").selectOption("SOY");
  const month = cw.getByLabel(/2\. Contract month/);
  const options = await month.locator("option").allTextContents();
  const pick = options.filter((o) => o.includes("FX-SOY-")).at(-1)!; // the furthest month
  const symbol = /FX-SOY-[A-Z]\d\d/.exec(pick)![0];
  await month.selectOption(symbol);
  const suggested = await cw.getByLabel(/3\. Opening settlement price/).inputValue();
  await cw.getByRole("button", { name: `List ${symbol}` }).click();
  await expect(cw.getByTestId("cw-notice")).toContainText(`${symbol} is listed and open for trading`);
  await ctx.close();

  const all = (await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; settlementCents: number; lastTradingDay: string }[];
  const inst = all.find((i) => i.symbol === symbol)!;
  expect(inst.settlementCents).toBe(Math.round(Number(suggested) * 100));
  const tok = await session(request, `e2e-w-${run}`);
  const r = await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${tok}` }, data: { symbol, side: "buy", type: "limit", tif: "gtc", priceCents: inst.settlementCents, qty: 1 } });
  expect(r.status()).toBe(200);
  const acct = (await (await request.get("/api/v1/account", { headers: { Authorization: `Bearer ${tok}` } })).json()).data;
  expect(acct.initialMarginCents).toBeGreaterThan(0); // the risk engine margins the new contract
});

test("launch waitlist on the real server: a person joins from the form, a repeat changes nothing, the operator lists and removes it", async ({ browser, request }) => {
  const opToken = process.env.FARMEXC_E2E_ADMIN_TOKEN;
  expect(opToken, "live-e2e.sh exports an operator token").toBeTruthy();
  const email = `grower-${run}@example.org`;
  const page = await browser.newPage();
  await open(page, "/join/", 375);
  const form = page.getByTestId("waitlist-form");
  await form.getByLabel("Email", { exact: true }).fill(email.toUpperCase());
  await form.getByLabel("Name").fill("Live Grower");
  await form.getByLabel("Country").selectOption("IL");
  await form.getByLabel("What describes you best?").selectOption("farmer");
  await form.getByLabel(/What do you grow/).fill("avocados, dates");
  await form.getByLabel(/Email me once/).check();
  await form.getByRole("button", { name: "Join the launch list" }).click();
  await expect(page.getByTestId("waitlist-done")).toContainText(email);

  // The same answer for a repeat and for a bot; the server's own rules refuse bad input.
  const again = await request.post("/api/v1/waitlist", { data: { email, name: "Someone Else", country: "US", role: "buyer", produce: "", consent: true, website: "" } });
  expect(again.status()).toBe(202);
  const bot = await request.post("/api/v1/waitlist", { data: { email: `bot-${run}@spam.example`, name: "Bot", country: "US", role: "buyer", produce: "", consent: true, website: "http://spam" } });
  expect(bot.status()).toBe(202);
  const noConsent = await request.post("/api/v1/waitlist", { data: { email: `x-${run}@example.org`, name: "No Consent", country: "US", role: "buyer", produce: "", consent: false, website: "" } });
  expect(noConsent.status()).toBe(422);

  const list = async () => (await (await request.get("/api/v1/admin/waitlist", { headers: { Authorization: `Bearer ${opToken}` } })).json()).data as {
    signups: { id: number; email: string; name: string; country: string }[];
  };
  const mine = (await list()).signups.filter((x) => x.email === email);
  expect(mine).toHaveLength(1);
  expect(mine[0]).toMatchObject({ name: "Live Grower", country: "IL" }); // the repeat did not overwrite it
  expect((await list()).signups.some((x) => x.email.startsWith(`bot-${run}`))).toBe(false);

  // The operator removes it from the desk.
  const ops = await browser.newPage();
  await ops.addInitScript((t) => sessionStorage.setItem("farmexc-operator", t), opToken!);
  await open(ops, "/admin/", 1280);
  const panel = ops.getByTestId("admin-waitlist");
  await panel.getByRole("button", { name: `Remove ${email} on request` }).click();
  await panel.getByRole("button", { name: `Remove ${email}`, exact: true }).click();
  await expect(panel.getByRole("status")).toHaveText(`${email} removed from the list.`);
  expect((await list()).signups.some((x) => x.email === email)).toBe(false);
  await page.close();
  await ops.close();
});

test("fees and data choices on the real server: the fee page shows what the ledger charged, choices are kept", async ({ page, request }) => {
  const me = `e2e-f-${run}`;
  const s = (await (await signIn(request, me)).json()).data;
  const other = await session(request, `e2e-g-${run}`);
  const sym = "FX-CRN-SPOT";
  const crn = ((await (await request.get("/api/v1/instruments")).json()).data as { symbol: string; settlementCents: number }[]).find((i) => i.symbol === sym)!;
  // The other account rests an offer; this account takes it: this account pays the taker fee, the other the maker fee.
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${other}` }, data: { symbol: sym, side: "sell", type: "limit", tif: "gtc", priceCents: crn.settlementCents, qty: 1 } })).status()).toBe(200);
  expect((await request.post("/api/v1/orders", { headers: { Authorization: `Bearer ${s.token}` }, data: { symbol: sym, side: "buy", type: "limit", tif: "ioc", priceCents: crn.settlementCents, qty: 1 } })).status()).toBe(200);
  const fee = async (tok: string) => (await (await request.get("/api/v1/fills", { headers: { Authorization: `Bearer ${tok}` } })).json()).data.fills[0].feeCents as number;
  const usd = (c: number) => `$${(c / 100).toFixed(2)} per contract`;

  await open(page, "/fees/", 1280);
  const rows = page.getByTestId("fee-row");
  await expect(rows.nth(1)).toContainText(usd(await fee(s.token)));
  await expect(rows.nth(2)).toContainText(usd(await fee(other)));

  await page.addInitScript((v) => localStorage.setItem("farmexc-session", v), JSON.stringify(s));
  await open(page, "/portfolio/", 1280);
  const share = page.getByTestId("data-choices").getByRole("checkbox", { name: /Show buyers who is selling/ });
  await expect(share).not.toBeChecked();
  await share.check();
  await expect(page.getByTestId("dc-saved")).toHaveText("Show buyers who is selling: on. Saved.");
  const stored = (await (await request.get("/api/v1/profile/consent", { headers: { Authorization: `Bearer ${s.token}` } })).json()).data;
  expect(stored).toMatchObject({ shareWithBuyers: true, contactByPartners: false });
  await page.reload();
  await expect(page.getByTestId("data-choices").getByRole("checkbox", { name: /Show buyers who is selling/ })).toBeChecked();
});

test("settlement prices and the stock report on the real server (G4, G5): no error, no account names", async ({ page, request }) => {
  const st = await request.get("/api/v1/settlements");
  expect(st.status()).toBe(200);
  expect((await st.json()).data.methodology).toMatch(/simulated/i);
  expect((await request.get("/api/v1/settlements?date=yesterday")).status()).toBe(422);
  const rep = await request.get("/api/v1/reports/stocks");
  expect(rep.status()).toBe(200);
  expect(JSON.stringify(await rep.json())).not.toContain(`e2e-`);

  await open(page, "/markets/settlement/", 1280);
  await expect(page.getByTestId("settlement-unavailable")).toHaveCount(0);
  await expect(page.getByTestId("settlement-methodology")).toBeVisible();
  await open(page, "/markets/stocks/", 1280);
  await expect(page.getByTestId("stocks-unavailable")).toHaveCount(0);
  await expect(page.getByTestId("stocks-week")).toContainText(/^Week \d{4}-W\d{2}/);
  expect(await axeViolations(page)).toEqual([]);
});

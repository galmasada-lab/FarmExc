import { expect, test, type Page } from "@playwright/test";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";
import type { Profile } from "../lib/compliance";
import type { MockExchange } from "./exchange";
import type { Shipment } from "../lib/rescue-market";
import { FIXED_NOW, liquidityOf, mockApi, operatorToken, rescueOf, signInOperator } from "./fixtures";

// The operator desk (/admin/) against the in-browser mock exchange. The signed-out sign-in screen is
// in screens.spec.ts with the other pages; the endpoints' rules are tested in Go (api, delivery).

const deadline = (h: number) => new Date(FIXED_NOW.getTime() + h * 3_600_000).toISOString().replace(".000Z", "Z");

function seed(ex: MockExchange) {
  const base = { symbol: "FX-WHT-SPOT", product: "WHT", qty: 1, units: 50, priceCents: 23_000, notionalCents: 1_150_000 };
  ex.escrows.push(
    { ...base, id: "s0:t11", buyer: "mill-co", seller: "plains-coop", state: "disputed", receiptId: 21, deadline: deadline(-30) },
    { ...base, id: "s0:t12", buyer: "bakery-guild", seller: "late-farm", state: "disputed", deadline: deadline(-2) },
    { ...base, id: "s1:t13", buyer: "mill-co", seller: "green-farm", state: "goods_in_transit", receiptId: 22, deadline: deadline(20) },
    { ...base, id: "s1:t14", buyer: "mill-co", seller: "green-farm", state: "funded", deadline: deadline(40) },
  );
  const t = FIXED_NOW.getTime();
  ex.alerts.push(
    {
      id: 1,
      ref: "s0:t5001:wash_trade",
      kind: "wash_trade",
      symbol: "FX-WHT-Z26",
      accounts: ["mill-co", "mill-co-2"],
      timeMs: t - 3_600_000,
      summary: "mill-co bought 3 from mill-co-2 at $231.25; both accounts have the same beneficial owner",
      detail: { tradeId: 5001, qty: 3, priceCents: 23_125 },
      status: "open",
    },
    {
      id: 2,
      ref: "s1:q812:spoofing",
      kind: "spoofing",
      symbol: "FX-SOY-H27",
      accounts: ["fast-trader"],
      timeMs: t - 600_000,
      summary: "fast-trader cancelled 40 lots of buy orders 1.2 s after its 2-lot sell fill",
      detail: { fillQty: 2, cancelledQty: 40, cancelledOrders: 1, priceLevels: 1, msPlacedBeforeFill: 3400, msCancelledAfterFill: 1200 },
      status: "open",
    },
  );
  const profile = (account: string, accountType: Profile["accountType"], legalName: string, country: string, beneficialOwner: string, status: Profile["status"], h: number): Profile => ({
    account,
    accountType,
    legalName,
    country,
    organisation: "",
    beneficialOwner,
    plan: "free",
    status,
    submittedMs: t - h * 3_600_000,
  });
  for (const p of [
    profile("mill-co", "trader", "Mill Company Ltd", "US", "Grain Holdings Inc", "approved", 40),
    profile("mill-co-2", "trader", "Mill Company East", "US", "grain holdings inc", "submitted", 5),
    profile("green-farm", "farmer", "Green Farm Cooperative", "KE", "Green Farm Cooperative", "submitted", 3),
  ])
    ex.profiles.set(p.account, p);
}

async function desk(page: Page, width = 1280, prepare: (ex: MockExchange) => void = seed) {
  const ex = await mockApi(page);
  prepare(ex);
  await signInOperator(page, ex);
  await open(page, "/admin/", width);
  await expect(page.getByTestId("operator")).toContainText("ops");
  await expect(page.getByTestId("dd-item").first().or(page.getByTestId("dd-empty"))).toBeVisible();
  await expect(page.getByTestId("mc-row").first()).toBeVisible();
  await expect(page.getByTestId("sv-item").first().or(page.getByTestId("sv-empty"))).toBeVisible();
  await expect(page.getByTestId("kyc-item").first().or(page.getByTestId("kyc-empty"))).toBeVisible();
  await expect(page.getByTestId("liq-WHT")).toBeVisible();
  return ex;
}

for (const theme of ["dark", "light"] as const) {
  for (const width of WIDTHS) {
    test(`operator desk ${theme} ${width}px`, async ({ page }) => {
      await setTheme(page, theme);
      await desk(page, width);
      await expect(page.getByTestId("dd-item")).toHaveCount(2);
      await expect(page.getByTestId("sv-item")).toHaveCount(2);
      await expect(page.getByTestId("kyc-item")).toHaveCount(2);
      await expectBannerOnScreen(page);
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
      await expectBannerOnScreen(page);
      await page.evaluate(() => window.scrollTo(0, 0));
      if (theme === "dark" || width === 375 || width === 1280) {
        await expect(page).toHaveScreenshot(`admin-in-${theme}-${width}.png`, { fullPage: true });
      }
    });
  }
}

test("sign in with a pasted operator token; bad, trader, expired and unknown tokens are explained", async ({ page }) => {
  const ex = await mockApi(page);
  await open(page, "/admin/", 1280);
  const signin = page.getByTestId("operator-signin");
  const box = page.getByRole("textbox", { name: "Operator token" });
  const go = page.getByRole("button", { name: "Open the operator desk" });
  await box.fill("hello");
  await go.click();
  await expect(signin.getByRole("alert")).toContainText("That is not an operator token");
  await expect(box).toHaveAttribute("aria-invalid", "true");
  await box.fill(operatorToken("ops", undefined, "trader"));
  await go.click();
  await expect(signin.getByRole("alert")).toHaveText("This is a trader token, not an operator token.");
  await box.fill(operatorToken("ops", FIXED_NOW.getTime() / 1000 - 1));
  await go.click();
  await expect(signin.getByRole("alert")).toContainText("The token has expired");
  // Well-formed but not signed by this exchange: the server refuses it.
  await box.fill(operatorToken("ops"));
  await go.click();
  await expect(signin.getByRole("alert")).toContainText("The exchange did not accept this token");
  expect(await axeViolations(page)).toEqual([]);

  const tok = operatorToken("gal-ops");
  ex.operators.add(tok);
  await box.fill(`  ${tok}\n`);
  await go.click();
  await expect(page.getByTestId("operator")).toContainText("gal-ops");
  await expect(page.getByTestId("operator")).toContainText("token valid until 2026-12-05 00:00 UTC");
  // Kept for this tab: a reload stays signed in; signing out forgets it.
  await page.reload();
  await expect(page.getByTestId("operator")).toContainText("gal-ops");
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByTestId("operator-signin")).toBeVisible();
  await page.reload();
  await expect(page.getByTestId("operator-signin")).toBeVisible();
});

test("halt a contract with a reason, then resume it", async ({ page }) => {
  const ex = await desk(page);
  const mc = page.getByTestId("market-controls");
  await expect(mc.getByTestId("mc-halted-count")).toHaveText("(1 halted)"); // the fixture's halted cocoa contract
  const row = mc.getByTestId("mc-row").filter({ hasText: "FX-WHT-SPOT" });
  await row.getByRole("button", { name: "Halt…" }).click();
  await row.getByRole("button", { name: "Halt FX-WHT-SPOT" }).click();
  await expect(row.getByRole("alert")).toContainText("at least 3 characters");
  await row.getByRole("textbox", { name: "Reason (recorded in the journal)" }).fill("Port strike review");
  await row.getByRole("button", { name: "Halt FX-WHT-SPOT" }).click();
  await expect(mc.getByTestId("mc-notice")).toHaveText("FX-WHT-SPOT halted.");
  await expect(row.getByTestId("mc-status")).toHaveText("Halted");
  await expect(mc.getByTestId("mc-halted-count")).toHaveText("(2 halted)");
  expect(ex.haltLog).toEqual(["FX-WHT-SPOT: Port strike review"]);
  expect(await axeViolations(page)).toEqual([]);

  await mc.getByRole("combobox", { name: "Show" }).selectOption("halted");
  await expect(mc.getByTestId("mc-row")).toHaveCount(2);
  await mc.getByTestId("mc-row").filter({ hasText: "FX-WHT-SPOT" }).getByRole("button", { name: "Resume trading" }).click();
  await expect(mc.getByTestId("mc-notice")).toHaveText("FX-WHT-SPOT resumed.");
  await expect(mc.getByTestId("mc-row")).toHaveCount(1);
  expect(ex.bySymbol.get("FX-WHT-SPOT")?.status).toBe("open");
});

test("decide disputes: release when goods were delivered, refund otherwise", async ({ page }) => {
  const ex = await desk(page);
  const dd = page.getByTestId("delivery-desk");
  const delivered = dd.getByTestId("dd-item").filter({ hasText: "s0:t11" });
  const undelivered = dd.getByTestId("dd-item").filter({ hasText: "s0:t12" });
  await expect(undelivered.getByRole("button", { name: "Release payment to seller" })).toHaveCount(0);
  await expect(undelivered).toContainText("Nothing was shipped, so only a refund is possible.");
  await delivered.getByRole("button", { name: "Release payment to seller" }).click();
  await expect(delivered.getByRole("alert")).toHaveText("Decision note is required.");
  await delivered.getByRole("textbox", { name: /Decision note/ }).fill("Lab report confirms grade No. 2");
  await delivered.getByRole("button", { name: "Release payment to seller" }).click();
  await expect(dd.getByTestId("dd-notice")).toHaveText("Delivery s0:t11: payment released to the seller.");
  await expect(dd.getByTestId("dd-item")).toHaveCount(1);
  await undelivered.getByRole("textbox", { name: /Decision note/ }).fill("Seller missed the T+2 deadline");
  await undelivered.getByRole("button", { name: "Refund the buyer" }).click();
  await expect(dd.getByTestId("dd-empty")).toBeVisible();
  expect(ex.escrows.map((e) => e.state)).toEqual(["released", "refunded", "goods_in_transit", "funded"]);
});

test("inspect shipped goods: the lab report's fingerprint is computed in the browser", async ({ page }) => {
  const ex = await desk(page, 768);
  const dd = page.getByTestId("delivery-desk");
  await dd.getByRole("button", { name: "Awaiting inspection" }).click();
  const item = dd.getByTestId("dd-item");
  await expect(item).toHaveCount(1);
  await expect(item).toContainText("Seller green-farm → buyer mill-co");
  await item.getByRole("button", { name: "Record pass" }).click();
  await expect(item.getByRole("alert")).toHaveText("Grade is required.");
  await item.getByRole("textbox", { name: "Grade found" }).fill("No. 2 hard red winter");
  await item.getByRole("button", { name: "Record pass" }).click();
  await expect(item.getByRole("alert")).toContainText("SHA-256 fingerprint");
  await item.getByLabel("Lab report (only its fingerprint is sent)").setInputFiles({ name: "lab.txt", mimeType: "text/plain", buffer: Buffer.from("abc") });
  // SHA-256("abc")
  await expect(item.getByRole("textbox", { name: "Report SHA-256" })).toHaveValue("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
  expect(await axeViolations(page)).toEqual([]);
  await item.getByRole("button", { name: "Record pass" }).click();
  await expect(dd.getByTestId("dd-notice")).toHaveText("Delivery s1:t13 passed inspection; the buyer can now accept.");
  await expect(dd.getByTestId("dd-empty")).toBeVisible();
  expect(ex.escrows.find((e) => e.id === "s1:t13")?.state).toBe("inspected");
  // The "All" queue shows every delivery with its state.
  await dd.getByRole("button", { name: "All" }).click();
  await expect(dd.getByTestId("dd-item")).toHaveCount(4);
});

test("issue a warehouse receipt to a trader", async ({ page }) => {
  const ex = await desk(page, 375, () => {});
  const f = page.getByTestId("issue-receipt");
  await f.getByRole("button", { name: "Issue receipt" }).click();
  await expect(f.getByRole("alert")).toHaveText("Grade is required.");
  await f.getByLabel("Product").selectOption("CRN");
  await f.getByLabel("Grade").fill("US No. 2 yellow");
  await f.getByLabel("Units (t)").fill("100");
  await f.getByLabel("Owner account").fill("Green Farm");
  await f.getByLabel("Warehouse").fill("Prairie Elevator");
  await f.getByLabel("Location").fill("Kansas City, MO");
  await f.getByRole("button", { name: "Issue receipt" }).click();
  await expect(f.getByRole("alert")).toContainText("Owner:");
  await f.getByLabel("Owner account").fill("green-farm");
  await f.getByRole("button", { name: "Issue receipt" }).click();
  await expect(f.getByTestId("ir-notice")).toHaveText("Receipt #1 issued to green-farm: 100 units of CRN.");
  expect(ex.receipts).toEqual([
    { id: 1, product: "CRN", grade: "US No. 2 yellow", units: 100, location: "Kansas City, MO", warehouse: "Prairie Elevator", owner: "green-farm", status: "free" },
  ]);
  expect(await layoutProblems(page)).toEqual([]);
});

test("review surveillance alerts: dismiss or escalate with a note; reviewed alerts keep the decision", async ({ page }) => {
  const ex = await desk(page);
  const sv = page.getByTestId("surveillance");
  await expect(sv.getByTestId("sv-open-count")).toHaveText("(2 open)");
  const spoof = sv.getByTestId("sv-item").filter({ hasText: "Spoofing" });
  const wash = sv.getByTestId("sv-item").filter({ hasText: "Wash trade" });
  // Newest first, with the figures in plain units.
  await expect(sv.getByTestId("sv-kind").first()).toHaveText("Spoofing");
  await expect(spoof).toContainText("Cancelled (lots)40");
  await expect(spoof).toContainText("Placed before the fill3.4 s");
  await expect(wash).toContainText("Price$231.25");
  await expect(wash).toContainText("Accounts: mill-co, mill-co-2");
  await spoof.getByRole("button", { name: "Dismiss alert" }).click();
  await expect(spoof.getByRole("alert")).toContainText("Write a short note");
  await spoof.getByRole("textbox", { name: "Note (kept with the alert)" }).fill("Genuine hedge, bid pulled after news");
  await spoof.getByRole("button", { name: "Dismiss alert" }).click();
  await expect(sv.getByTestId("sv-notice")).toHaveText("Alert #2 dismissed.");
  await expect(sv.getByTestId("sv-item")).toHaveCount(1);
  await wash.getByRole("radio", { name: "Escalate for action" }).check();
  await wash.getByRole("textbox", { name: "Note (kept with the alert)" }).fill("Same owner; account suspended for review");
  await wash.getByRole("button", { name: "Escalate" }).click();
  await expect(sv.getByTestId("sv-empty")).toHaveText("No open alerts. The exchange is watching every trade and cancel.");
  await expect(sv.getByTestId("sv-open-count")).toHaveText("(0 open)");
  expect(ex.alerts.map((a) => a.status)).toEqual(["escalated", "dismissed"]);
  await sv.getByRole("button", { name: "Reviewed" }).click();
  await expect(sv.getByTestId("sv-outcome")).toHaveCount(2);
  await expect(sv.getByTestId("sv-outcome").first()).toContainText("Dismissed by ops");
  await expect(sv.getByTestId("sv-outcome").last()).toContainText("“Same owner; account suspended for review”");
  expect(await axeViolations(page)).toEqual([]);
});

test("identity review: shared owners are flagged; approve, or ask for changes with a note", async ({ page }) => {
  const ex = await desk(page, 768);
  const kyc = page.getByTestId("kyc-review");
  await expect(kyc.getByTestId("kyc-waiting")).toHaveText("(2 waiting)");
  const twin = kyc.getByTestId("kyc-item").filter({ hasText: "mill-co-2" });
  const farm = kyc.getByTestId("kyc-item").filter({ hasText: "green-farm" });
  await expect(twin.getByTestId("kyc-shared")).toContainText("Same beneficial owner as mill-co.");
  await expect(farm.getByTestId("kyc-shared")).toHaveCount(0);
  await expect(farm).toContainText("Kenya (KE)");
  await twin.getByRole("button", { name: "Ask for changes" }).click();
  await expect(twin.getByRole("alert")).toHaveText("Tell the participant what to fix (3-120 characters).");
  await twin.getByRole("textbox", { name: /Note to the participant/ }).fill("Explain the link to Mill Company Ltd");
  await twin.getByRole("button", { name: "Ask for changes" }).click();
  await expect(kyc.getByTestId("kyc-notice")).toHaveText("mill-co-2 asked for changes.");
  await farm.getByRole("button", { name: "Approve" }).click();
  await expect(kyc.getByTestId("kyc-notice")).toHaveText("green-farm approved.");
  await expect(kyc.getByTestId("kyc-empty")).toHaveText("No profile is waiting for review.");
  await expect(kyc.getByTestId("kyc-waiting")).toHaveText("(0 waiting)");
  expect(ex.profiles.get("mill-co-2")).toMatchObject({ status: "rejected", note: "Explain the link to Mill Company Ltd" });
  expect(ex.profiles.get("green-farm")).toMatchObject({ status: "approved" });
  await kyc.getByRole("button", { name: "Changes needed" }).click();
  await expect(kyc.getByTestId("kyc-item")).toHaveCount(1);
  await expect(kyc.getByTestId("kyc-item")).toContainText("note: “Explain the link to Mill Company Ltd”");
  await kyc.getByRole("button", { name: "All" }).click();
  await expect(kyc.getByTestId("kyc-item")).toHaveCount(3);
  expect(await axeViolations(page)).toEqual([]);
  expect(await layoutProblems(page)).toEqual([]);
});

test("market maker: summary, switch off and on, invalid spread explained, pause a product", async ({ page }) => {
  const ex = await mockApi(page);
  await signInOperator(page, ex);
  await open(page, "/admin/", 1280);
  const mm = page.getByTestId("market-maker");
  await expect(mm.getByTestId("mm-summary")).toContainText("quoting 4 of 4 books · 1,284 simulated customer trades");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);

  await mm.getByTestId("mm-toggle").click();
  await expect(mm.getByTestId("mm-notice")).toHaveText("Market maker switched off; its quotes are withdrawn.");
  await expect(mm.getByTestId("mm-summary")).toContainText("(off ·");
  await mm.getByTestId("mm-toggle").click();
  await expect(mm.getByTestId("mm-summary")).toContainText("quoting 4 of 4 books");

  await mm.getByLabel("Spread (bp)").fill("1");
  await mm.getByRole("button", { name: "Save settings" }).click();
  await expect(mm.getByRole("alert")).toHaveText("Spread must be a whole number from 2 to 2,000 basis points.");
  await mm.getByLabel("Spread (bp)").fill("60");
  await mm.getByText(/Products \(0 paused\)/).click();
  await mm.getByLabel(/WHT Milling wheat/).uncheck();
  await expect(mm.getByText(/Products \(1 paused\)/)).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
  await mm.getByRole("button", { name: "Save settings" }).click();
  await expect(mm.getByTestId("mm-notice")).toHaveText("Market maker settings saved.");
  await expect(mm.getByTestId("mm-summary")).toContainText("quoting 2 of 4 books");
  const last = ex.mmUpdates.at(-1) as { spreadBps: number; paused: string[]; enabled: boolean };
  expect(last).toMatchObject({ spreadBps: 60, paused: ["WHT"], enabled: true });
  for (const w of [375, 768]) {
    await page.setViewportSize({ width: w, height: 900 });
    expect(await layoutProblems(page)).toEqual([]);
  }
});

test("contract wizard: product, month, opening price checks, list, then it trades in the directory", async ({ page }) => {
  const ex = await mockApi(page);
  await signInOperator(page, ex);
  await open(page, "/admin/", 768);
  const cw = page.getByTestId("contract-wizard");
  await cw.getByLabel("1. Product").selectOption("DTE");
  await expect(cw.getByTestId("cw-none")).toContainText("trades spot only");
  await cw.getByLabel("1. Product").selectOption("WHT");
  await expect(cw.getByTestId("cw-spec")).toContainText("50 t");
  await expect(cw.getByTestId("cw-spec")).toContainText("FIFO");
  await cw.getByLabel(/2\. Contract month/).selectOption("FX-WHT-Z28");
  const price = cw.getByLabel(/3\. Opening settlement price/);
  await expect(price).toHaveValue("230.00");
  await price.fill("230.10");
  await expect(cw.getByRole("alert")).toContainText("tick");
  await expect(cw.getByRole("button", { name: "List FX-WHT-Z28" })).toBeDisabled();
  await price.fill("600");
  await expect(cw.getByRole("alert")).toHaveText("Stay within half and double the suggested price.");
  await price.fill("232.25");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
  await cw.getByRole("button", { name: "List FX-WHT-Z28" }).click();
  await expect(cw.getByTestId("cw-notice")).toHaveText("FX-WHT-Z28 is listed and open for trading at an opening price of 232.25.");
  expect(ex.listed).toEqual([{ symbol: "FX-WHT-Z28", openingCents: 23_225 }]);
  // No longer offered.
  await expect(cw.getByLabel(/2\. Contract month/).locator("option", { hasText: "FX-WHT-Z28" })).toHaveCount(0);
  // And the public directory shows it.
  await open(page, "/markets/#WHT", 1280);
  await expect(page.getByText("FX-WHT-Z28").first()).toBeVisible();
});

test("liquidity panel: figures per product, the opening rule, and an override needs a reason", async ({ page }) => {
  const ex = await desk(page);
  const liq = page.getByTestId("liquidity");
  await expect(liq.getByRole("heading")).toContainText("1 of 21 books live");
  const wht = page.getByTestId("liq-WHT");
  await expect(wht).toContainText("Live");
  await expect(wht).toContainText("74.2%");
  await expect(wht).toContainText("0.18%");
  await expect(page.getByTestId("liq-CRN")).toContainText("Building");
  await expect(page.getByTestId("liq-CRN")).toContainText("needs");
  await liq.getByRole("button", { name: "Run the rule now" }).click();
  await expect(liq.getByRole("status")).toContainText("The opening rule ran");
  await liq.getByRole("button", { name: "Override Yellow corn" }).click();
  const form = page.getByTestId("liq-override");
  await expect(form.getByRole("combobox", { name: "Mode" })).toHaveValue("open");
  await form.getByRole("button", { name: "Save" }).click();
  await expect(liq.getByRole("alert")).toContainText("Give a reason");
  await form.getByRole("textbox", { name: /Reason/ }).fill("launch partner committed");
  await form.getByRole("button", { name: "Save" }).click();
  await expect(liq.getByRole("status")).toContainText("Yellow corn: forced open; shown as live.");
  await expect(page.getByTestId("liq-CRN")).toContainText("(forced)");
  await expect(liq.getByRole("heading")).toContainText("2 of 21 books live");
  expect(liquidityOf.get(ex)?.modes).toEqual([{ product: "CRN", mode: "open", reason: "launch partner committed" }]);
  expect(await axeViolations(page)).toEqual([]);
});

test("rescue disputes: a failed inspection is settled with a note for both parties", async ({ page }) => {
  let sh: Shipment | undefined;
  await desk(page, 1280, (ex) => {
    seed(ex);
    sh = rescueOf.get(ex)!.shipments.find((s) => s.id === "shp-arrived")!;
    sh.state = "inspected";
    sh.escrow = { ...sh.escrow, state: "disputed", inspection: { grade: "B", defectBps: 200, note: "bruising", passed: false, reason: "grade B is below the agreed grade A", tsMs: 1 } };
  });
  const panel = page.getByTestId("admin-rescue-disputes");
  const row = panel.getByTestId("rescue-dispute");
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("Found grade B, 2% defects: grade B is below the agreed grade A. Buyer: “bruising”");
  await row.getByRole("button", { name: "Pay the farmer" }).click();
  await expect(row.getByRole("alert")).toContainText("short note");
  await row.getByLabel("Decision note (shown to both)").fill("surveyor found grade A after sorting");
  await row.getByRole("button", { name: "Pay the farmer" }).click();
  await expect(panel.getByRole("status")).toContainText("shp-arrived: paid to the farmer.");
  await expect(panel).toContainText("No open disputes.");
  expect(sh?.escrow).toMatchObject({ state: "released", resolution: "surveyor found grade A after sorting" });
  expect(await axeViolations(page)).toEqual([]);
});

test("rescue disputes: the operator settles part to the farmer, with gross and net shown first", async ({ page }) => {
  let sh: Shipment | undefined;
  await desk(page, 1280, (ex) => {
    seed(ex);
    sh = rescueOf.get(ex)!.shipments.find((s) => s.id === "shp-arrived")!;
    sh.state = "inspected";
    sh.escrow = { ...sh.escrow, state: "disputed", inspection: { grade: "A", defectBps: 2_000, passed: false, reason: "20% out of spec is above the agreed 5%", tsMs: 1 } };
  });
  const row = page.getByTestId("admin-rescue-disputes").getByTestId("rescue-dispute");
  const gross = sh!.escrow.amountCents;
  const split = row.getByTestId("dispute-split");
  await expect(split.getByTestId("money-gross")).toHaveText(`$${(gross / 100).toLocaleString("en-US", { minimumFractionDigits: 2 })}`);
  await expect(split).toContainText("waived: farmers' first year");
  await expect(row.getByRole("button", { name: "Settle" })).toBeDisabled();
  const part = Math.round((gross * 0.6) / 100); // whole dollars
  await row.getByTestId("settle-amount").fill(String(part));
  await expect(row.getByTestId("settle-preview")).toContainText(`Farmer receives $${part.toLocaleString("en-US")}.00`);
  await row.getByLabel("Decision note (shown to both)").fill("60% usable after sorting");
  await row.getByRole("button", { name: "Settle" }).click();
  await expect(page.getByTestId("admin-rescue-disputes").getByRole("status")).toContainText("settled:");
  expect(sh?.escrow).toMatchObject({ state: "settled", resolution: "60% usable after sorting" });
  expect(sh?.escrow.totals?.toSellerMinor).toBe(part * 100);
  expect(await axeViolations(page)).toEqual([]);
});

test("deal escrows: each deal shows gross, both sides' fees and the net", async ({ page }) => {
  await desk(page, 1280, (ex) => {
    seed(ex);
    ex.dealEscrows.push({
      id: "esc_1",
      provider: "sandbox",
      reference: { kind: "direct", dealId: "po-7" },
      buyer: "mill-co",
      seller: "plains-coop",
      amountMinor: 1_000_000,
      currency: "USD",
      split: {
        grossMinor: 1_000_000,
        buyerFeeMinor: 5_000,
        sellerFeeMinor: 5_000,
        platformMinor: 10_000,
        providerFeeMinor: 3_000,
        providerFeePaidBy: "platform",
        otherBuyerFeesMinor: 0,
        otherSellerFeesMinor: 0,
        buyerPaysMinor: 1_005_000,
        sellerNetMinor: 995_000,
        platformNetMinor: 7_000,
        fees: [],
      },
      payouts: [],
      totals: { releasedGoodsMinor: 300_000, refundedGoodsMinor: 0, toSellerMinor: 298_500, toBuyerMinor: 0, platformMinor: 3_000, providerFeeMinor: 900, otherFeesMinor: 0, heldMinor: 703_500 },
      status: "in_transit",
    });
  });
  const row = page.getByTestId("admin-deal-escrows").getByTestId("deal-escrow");
  await expect(row).toHaveCount(1);
  const s = row.getByTestId("deal-split");
  await expect(s.getByTestId("money-gross")).toHaveText("$10,000.00");
  await expect(s.getByTestId("money-buyer-fee")).toHaveText("$50.00");
  await expect(s.getByTestId("money-seller-fee")).toHaveText("$50.00");
  await expect(s.getByTestId("money-provider-fee")).toHaveText("$30.00");
  await expect(s).toContainText("paid by FarmExc");
  await expect(s.getByTestId("money-buyer-pays")).toHaveText("$10,050.00");
  await expect(s.getByTestId("money-seller-net")).toHaveText("$9,950.00");
  await expect(s.getByTestId("money-paid-seller")).toHaveText("$2,985.00");
  await expect(s.getByTestId("money-held")).toHaveText("$7,035.00");
  await expect(row.getByRole("button", { name: "Release part" })).toBeDisabled();
  expect(await axeViolations(page)).toEqual([]);
});

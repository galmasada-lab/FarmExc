import { expect, test, type Page } from "@playwright/test";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";
import type { MockExchange } from "./exchange";
import { FIXED_NOW, mockApi, operatorToken, signInOperator } from "./fixtures";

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
}

async function desk(page: Page, width = 1280, prepare: (ex: MockExchange) => void = seed) {
  const ex = await mockApi(page);
  prepare(ex);
  await signInOperator(page, ex);
  await open(page, "/admin/", width);
  await expect(page.getByTestId("operator")).toContainText("ops");
  await expect(page.getByTestId("dd-item").first().or(page.getByTestId("dd-empty"))).toBeVisible();
  await expect(page.getByTestId("mc-row").first()).toBeVisible();
  return ex;
}

for (const theme of ["dark", "light"] as const) {
  for (const width of WIDTHS) {
    test(`operator desk ${theme} ${width}px`, async ({ page }) => {
      await setTheme(page, theme);
      await desk(page, width);
      await expect(page.getByTestId("dd-item")).toHaveCount(2);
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

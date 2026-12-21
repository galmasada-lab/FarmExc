import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";
import { open } from "./checks";
import { FIXED_NOW, mockApi, reportsOf } from "./fixtures";

// G3 verified badge, G4 daily settlement prices with CSV, G5 warehouse stock report (BACKLOG.md).
// Page-wide checks (banner, axe, layout, screenshots) run from checks.ts PAGES.

test("settlement table, date picker, methodology and a CSV that matches the table", async ({ page }) => {
  await mockApi(page);
  await open(page, "/markets/settlement/", 1280);
  const rows = page.getByTestId("settlement-row");
  await expect(rows).toHaveCount(3);
  await expect(rows.filter({ hasText: "FX-WHT-MAR27" })).toContainText("230.25");
  await expect(rows.filter({ hasText: "FX-WHT-SPOT" })).toContainText("Spot");
  await expect(page.getByTestId("settlement-methodology")).toContainText(/volume-weighted average price/);
  await expect(page.getByTestId("settlement-methodology")).toContainText(/simulated/i);

  const table = await rows.evaluateAll((trs) => trs.map((tr) => [...tr.querySelectorAll("td")].map((td) => td.textContent ?? "")));
  const [dl] = await Promise.all([page.waitForEvent("download"), page.getByTestId("settlement-csv").click()]);
  expect(dl.suggestedFilename()).toBe("farmexc-settlements-2026-12-04.csv");
  const csv = (await readFile((await dl.path())!, "utf8")).trim().split("\n");
  expect(csv[0]).toBe("Date,Contract,Product,Delivery month,Unit,Method,Settlement (USD)");
  const body = csv.slice(1).map((l) => l.split(","));
  expect(body.map((c) => c.slice(1))).toEqual(table);
  expect(body.every((c) => c[0] === "2026-12-04")).toBe(true);

  await page.getByTestId("settlement-date").selectOption("2026-12-03");
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText("229.50");
  await expect(page.getByRole("heading", { name: "Settlement prices for 2026-12-03" })).toBeVisible();
});

test("settlement page before the first close and when the server is down", async ({ page }) => {
  const ex = await mockApi(page);
  reportsOf.get(ex)!.days = {};
  await open(page, "/markets/settlement/", 375);
  await expect(page.getByTestId("settlement-empty")).toBeVisible();
  await expect(page.getByTestId("settlement-csv")).toHaveCount(0);
  reportsOf.get(ex)!.down = true;
  await page.reload();
  await expect(page.getByTestId("settlement-unavailable")).toBeVisible();
});

test("stock report shows aggregates only, with no holder names", async ({ page }) => {
  await mockApi(page);
  await open(page, "/markets/stocks/", 1280);
  await expect(page.getByTestId("stocks-week")).toContainText("2026-W49");
  await expect(page.getByTestId("stock-row")).toHaveCount(3);
  await expect(page.getByTestId("stock-total").filter({ hasText: "Milling wheat" })).toContainText("3,000");
  await expect(page.locator("main")).not.toContainText(/owner|account/i);
});

test("verified badge: own approved account and a verified counterparty, never a real-world claim", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "green-farm" });
  const approved = { legalName: "X Ltd", country: "KE", organisation: "", beneficialOwner: "X Ltd", plan: "free", submittedMs: FIXED_NOW.getTime() };
  ex.profiles.set("green-farm", { ...approved, account: "green-farm", accountType: "farmer", status: "approved" });
  ex.profiles.set("mill-co", { ...approved, account: "mill-co", accountType: "trader", status: "approved" });
  ex.profiles.set("plains-coop", { ...approved, account: "plains-coop", accountType: "cooperative", status: "submitted" });
  const deadline = new Date(FIXED_NOW.getTime() + 20 * 3_600_000).toISOString().replace(".000Z", "Z");
  const base = { product: "WHT", symbol: "FX-WHT-SPOT", qty: 1, units: 50, priceCents: 23_000, notionalCents: 1_150_000, deadline, state: "funded" };
  ex.escrows.push({ ...base, id: "s0:t1", buyer: "mill-co", seller: "green-farm" }, { ...base, id: "s0:t2", buyer: "green-farm", seller: "plains-coop" });
  await open(page, "/portfolio/", 1280);
  const badges = page.getByTestId("verified-badge");
  await expect(badges).toHaveCount(2);
  await expect(page.getByText("Paper account green-farm")).toContainText("Verified (simulated) · Farmer or producer");
  const sold = page.getByTestId("delivery").filter({ hasText: "s0:t1" });
  await expect(sold.getByTestId("delivery-counterparty")).toContainText("Buyer mill-co");
  await expect(sold.getByTestId("verified-badge")).toHaveText("Verified (simulated) · Buyer or trader");
  // Waiting for review: no badge.
  await expect(page.getByTestId("delivery").filter({ hasText: "s0:t2" }).getByTestId("verified-badge")).toHaveCount(0);
  for (const t of await badges.allTextContents()) expect(t).toMatch(/\(simulated\)/);
});

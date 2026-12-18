import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { mockApi } from "./fixtures";

// Official market prices (server/internal/marketintel): commodities, latest figures per series,
// history on demand and source credits.

test("shows official wheat figures, their history and the sources", async ({ page }) => {
  await mockApi(page);
  await open(page, "/markets/official/", 1280);
  await expect(page.getByRole("button", { name: /Wheat/ })).toHaveAttribute("aria-pressed", "true");
  const rows = page.getByTestId("off-table").locator("tbody tr");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(0)).toContainText("European Commission");
  await expect(rows.nth(0)).toContainText("239.65");
  await expect(rows.nth(0)).toContainText("EUR/t");
  await expect(rows.nth(0)).toContainText("−0.5%");
  await expect(rows.nth(1)).toContainText("World");
  await expect(rows.nth(2)).toContainText("49.00");
  await rows.nth(0).getByRole("button", { name: "812 since 2010" }).click();
  await expect(page.getByTestId("off-history")).toContainText("3 observations from 2026-11-09 to 2026-12-07");
  await expect(page.getByTestId("off-history")).toContainText("European Commission");
  await page.getByTestId("off-country").selectOption("US");
  await expect(rows).toHaveCount(1);
  await expect(page.getByTestId("off-sources")).toContainText("not switched on yet");
  const nav = page.getByRole("navigation", { name: "Main" });
  await expect(nav.getByRole("link", { name: "Official prices" })).toHaveAttribute("aria-current", "page");
  await expect(nav.getByRole("link", { name: "Markets", exact: true })).not.toHaveAttribute("aria-current", "page");
  expect(await axeViolations(page)).toEqual([]);
});

test("switches commodity", async ({ page }) => {
  await mockApi(page);
  await open(page, "/markets/official/", 1280);
  await page.getByRole("button", { name: /Food price index/ }).click();
  const rows = page.getByTestId("off-table").locator("tbody tr");
  await expect(rows).toHaveCount(1);
  await expect(rows.nth(0)).toContainText("132.00");
  await expect(rows.nth(0)).toContainText("2014-2016=100");
});

import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { mockApi } from "./fixtures";

// Product pages (/products/, /products/{slug}/, /products/{slug}/?c=XX): FAOSTAT figures, official
// prices, exchange contracts and rescue lots, in every language.

test("product index lists every FAO product and searches in any language", async ({ page }) => {
  await mockApi(page);
  await open(page, "/products/", 1280);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Farm products");
  await expect(page.getByTestId("pg-list-cereals").getByRole("link", { name: /Wheat/ })).toHaveAttribute("href", "/products/wheat/");
  await expect(page.locator("main a[href^='/products/']")).toHaveCount(299);
  await page.getByTestId("lang-picker").getByRole("button", { name: "עברית" }).click();
  await page.getByTestId("product-search").fill("תפוחי אדמה");
  await expect(page.getByRole("link", { name: /תפוחי אדמה/ })).toHaveAttribute("href", "/products/potatoes/");
  await expect(page.getByTestId("pg-list-cereals")).toHaveCount(0);
  const nav = page.getByRole("navigation", { name: "Main" });
  await expect(nav.getByRole("link", { name: "Products" })).toHaveAttribute("aria-current", "page");
  expect(await axeViolations(page)).toEqual([]);
});

test("product page shows world production, producers, prices, markets and exchange", async ({ page }) => {
  await mockApi(page);
  await open(page, "/products/wheat/", 1280);
  await expect(page.getByTestId("product-name")).toHaveText("Wheat");
  await expect(page.getByTestId("p-world")).toContainText("800M t");
  await expect(page.getByTestId("p-world")).toContainText("+1.3%"); // 790 → 800 million t
  const rows = page.getByTestId("p-producers").locator("tbody tr");
  await expect(rows).toHaveCount(3);
  await expect(rows.first()).toContainText("China");
  await expect(rows.first()).toContainText("140,000,000");
  await expect(rows.first()).toContainText("17.5%");
  await expect(rows.nth(1)).toContainText("+10.0%");
  await expect(page.getByTestId("p-prices")).toContainText("230.00");
  await expect(page.getByTestId("p-official")).toContainText("Rouen");
  await expect(page.getByTestId("p-exchange")).toContainText("Milling wheat");
  await expect(page.getByTestId("p-where").getByRole("link", { name: "Kenya" })).toHaveAttribute("href", "/products/wheat/?c=KE");
  const chart = page.getByTestId("year-chart");
  const box = (await chart.boundingBox())!;
  await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2);
  await expect(page.getByTestId("year-chart-tip")).toContainText("2024");
  expect(await axeViolations(page)).toEqual([]);
});

test("product in one country: history, rank, price, in Hebrew right to left", async ({ page }) => {
  await mockApi(page);
  await open(page, "/products/wheat/?c=IN&lang=he", 1280);
  await expect(page.getByTestId("product-name")).toHaveText("חיטה בהודו");
  await expect(page.locator("div[dir=rtl]").first()).toBeVisible();
  await expect(page.getByTestId("p-rank")).toContainText("2 מתוך 3");
  await expect(page.getByTestId("pc-table").locator("tbody tr")).toHaveCount(3);
  await expect(page.getByTestId("pc-table")).toContainText("270.40");
  await expect(page).toHaveTitle(/חיטה בהודו/);
  expect(await axeViolations(page)).toEqual([]);
  await open(page, "/products/wheat/?c=KE&lang=en", 1280);
  await expect(page.getByTestId("p-no-country")).toBeVisible();
});

test("a product FAO has no figures for yet says so", async ({ page }) => {
  await mockApi(page);
  await open(page, "/products/quinoa/", 1280);
  await expect(page.getByTestId("product-name")).toHaveText("Quinoa");
  await expect(page.getByText("FAO has no figures for this product yet")).toBeVisible();
});

test("country page lists what the country produces, linking to product pages", async ({ page }) => {
  await mockApi(page);
  await open(page, "/countries/?c=BD", 1280);
  const list = page.getByTestId("c-products");
  await expect(list).toContainText("What Bangladesh produces");
  await expect(list.getByRole("link")).toHaveCount(2); // the "All vegetables" total is left out
  await expect(list.getByRole("link").first()).toHaveText("Rice (paddy)");
  await expect(list.getByRole("link", { name: "Potatoes" })).toHaveAttribute("href", "/products/potatoes/?c=BD");
});

test("product page shows daily national market prices named in any language", async ({ page }) => {
  await mockApi(page);
  await open(page, "/products/tomatoes/", 1280);
  const off = page.getByTestId("p-official");
  await expect(off).toContainText("Taipei 1");
  await expect(off.locator("tbody tr").first()).toContainText("Tomatoes");
  await expect(off).toContainText("TOMATO");
  await expect(off).not.toContainText("甘藍");
  // Research comparison: one kilo, one currency, the same trade level only.
  const cmp = page.getByTestId("p-compare");
  await expect(cmp.getByTestId("p-compare-wholesale").locator("tbody tr")).toHaveCount(2);
  await expect(cmp.getByTestId("p-compare-wholesale").locator("tbody tr").first()).toContainText("$0.68"); // TWD 21.80 at 32 per US$
  await expect(cmp.getByTestId("p-compare-retail")).toContainText("$1.74"); // MYR 7.75 at 4.45
  await expect(cmp.getByTestId("p-compare-retail")).toContainText("MYR 7.75");
  await cmp.getByLabel("Show in").selectOption("EUR");
  await expect(cmp.getByTestId("p-compare-retail")).toContainText("€1.66");
  // Without VAT by default: Malaysia's fresh food carries none, Taiwan's wholesale price is net.
  await expect(cmp.getByTestId("p-compare-net")).toBeChecked();
  await expect(cmp.getByTestId("p-compare-retail").getByTestId("p-compare-vat")).toHaveText("0%");
  await expect(cmp.getByTestId("p-compare-wholesale").getByTestId("p-compare-vat").first()).toContainText("none");
  await expect(cmp.getByRole("link", { name: "VAT rules by country" })).toHaveAttribute("href", "/taxes/");
  await open(page, "/products/tomatoes/?c=TW", 1280);
  await expect(page.getByTestId("p-official")).toContainText("番茄-黑柿");
  await expect(page.getByTestId("p-official")).not.toContainText("TOMATO");
  // A reader in Hebrew sees the product in Hebrew, the publisher's own name small beneath it.
  await page.getByTestId("lang-picker").getByRole("button", { name: "עברית" }).click();
  await expect(page.getByTestId("p-official").locator("tbody tr").first()).toContainText("עגבניות");
  await expect(page.getByTestId("p-official").getByTestId("original-name").first()).toContainText("番茄");
});

test("VAT page lists every country's food rates and how prices are put on one basis", async ({ page }) => {
  await open(page, "/taxes/", 1280);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("VAT on farm products by country");
  const t = page.getByTestId("vat-table");
  await expect(t.locator("tbody tr")).toHaveCount(122);
  const cl = t.locator("tr#CL");
  await expect(cl).toContainText("IVA");
  await expect(cl).toContainText("19");
  await cl.getByText("Chile").click();
  await expect(cl).toContainText("Sources:");
  await expect(page.getByText("cl-odepa: price includes the tax")).toBeVisible();
});

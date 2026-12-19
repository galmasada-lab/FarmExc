import { expect, test } from "@playwright/test";
import { axeViolations, open } from "./checks";
import { mockApi } from "./fixtures";

// Food index (/food-index/) and country pages (/countries/?c=XX): published figures only, in every
// language the assistant speaks.

test("food index shows the FAO index, its groups, world and local prices", async ({ page }) => {
  await mockApi(page);
  await open(page, "/food-index/", 1280);
  await expect(page.getByTestId("fi-headline")).toContainText("132.00");
  await expect(page.getByTestId("fi-headline")).toContainText("−1.3%"); // 133.70 → 132.00
  await expect(page.getByTestId("fi-headline")).toContainText("+10.0%"); // 120.00 a year earlier
  await expect(page.getByTestId("fi-groups").locator("li")).toHaveCount(5);
  await expect(page.getByTestId("fi-world")).toContainText("Rice, Thai 5%");
  await expect(page.getByTestId("fi-world")).not.toContainText("Urea");
  await expect(page.getByTestId("fi-rises").locator("tbody tr").first()).toContainText("Dhaka");
  await expect(page.getByTestId("fi-falls")).toContainText("Bogura");
  await expect(page.getByTestId("fi-countries").getByRole("link")).toHaveCount(2);
  await expect(page.getByTestId("fi-sources")).toContainText("CC BY-IGO");
  const chart = page.getByTestId("index-chart");
  const box = (await chart.boundingBox())!;
  await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2);
  await expect(page.getByTestId("index-tip")).toContainText("2026-11");
  const nav = page.getByRole("navigation", { name: "Main" });
  await expect(nav.getByRole("link", { name: "Food index" })).toHaveAttribute("aria-current", "page");
  expect(await axeViolations(page)).toEqual([]);
});

test("food index switches language, right to left for Hebrew", async ({ page }) => {
  await mockApi(page);
  await open(page, "/food-index/", 1280);
  await page.getByTestId("lang-picker").getByRole("button", { name: "עברית" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("מדד מחירי המזון העולמי");
  await expect(page.locator("div[dir=rtl]").first()).toBeVisible();
  await expect(page.getByTestId("fi-groups")).toContainText("דגנים");
  // Remembered on the next page.
  await page.goto("/countries/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("מדינות");
  expect(await axeViolations(page)).toEqual([]);
});

test("country page brings prices, weather, exchange, surplus and organisations together", async ({ page }) => {
  await mockApi(page);
  await open(page, "/countries/?c=BD", 1280);
  await expect(page.getByTestId("country-name")).toHaveText("Bangladesh");
  await expect(page.getByTestId("c-official")).toContainText("Potatoes (diamond)");
  await expect(page.getByTestId("c-official")).toContainText("Dhaka");
  await expect(page.getByTestId("c-weather")).toContainText("Bogura");
  await expect(page.getByTestId("c-exchange")).toContainText("Rough rice");
  await expect(page.getByTestId("c-rescue")).toContainText("Potato");
  await expect(page.getByTestId("c-rescue")).toContainText("52,000 kg");
  await expect(page.getByTestId("c-orgs").getByRole("link", { name: "Join link" })).toHaveAttribute("href", "https://farmexc.com/farmers/?i=bgpc2345");
  await expect(page.getByTestId("c-orgs")).toContainText("12 joined");
  expect(await axeViolations(page)).toEqual([]);
});

test("country index lists countries with data and opens one", async ({ page }) => {
  await mockApi(page);
  await open(page, "/countries/?lang=fr", 1280);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pays");
  await expect(page.getByTestId("ci-list").getByRole("link")).toHaveCount(3);
  await page.getByTestId("ci-list").getByRole("link", { name: /Kenya/ }).click();
  await expect(page.getByTestId("country-name")).toHaveText("Kenya");
  await expect(page.getByTestId("c-orgs")).toContainText("Aucune organisation");
  await page.getByLabel("Choisir un pays").selectOption("FR");
  await page.getByTestId("country-form").getByRole("button").click();
  await expect(page.getByTestId("country-name")).toHaveText("France");
  await expect(page.getByTestId("c-official")).toContainText("Rouen");
});

test("country pages show daily national prices per product, linked to the product page", async ({ page }) => {
  await mockApi(page);
  await open(page, "/countries/", 1280);
  await expect(page.getByTestId("ci-daily")).toContainText("Taiwan");
  await expect(page.getByTestId("ci-daily")).toContainText("2 countries");
  await page
    .getByTestId("ci-daily")
    .getByRole("link", { name: /Taiwan/ })
    .click();
  await expect(page.getByTestId("country-name")).toHaveText("Taiwan");
  const daily = page.getByTestId("c-daily");
  await expect(daily).toContainText("番茄-牛番茄");
  await expect(daily).toContainText("21.80");
  await expect(daily.getByRole("link", { name: "Tomatoes" })).toHaveAttribute("href", "/products/tomatoes/?c=TW");
  await expect(page.getByTestId("c-official")).not.toContainText("番茄");
  expect(await axeViolations(page)).toEqual([]);
});

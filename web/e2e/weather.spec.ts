import { expect, test } from "@playwright/test";
import { axeViolations, layoutProblems, open, WIDTHS } from "./checks";
import { mockApi } from "./fixtures";

// Weather and crop risk (server/internal/agdata): forecast, risk signals, rain against the normal,
// satellite field mapping, credits and the African-language catalogue.

test("shows the forecast, crop risks and credits for the first place", async ({ page }) => {
  await mockApi(page);
  await open(page, "/weather/", 1280);
  const signals = page.getByTestId("wx-signals").locator("li");
  await expect(signals).toHaveCount(3);
  await expect(signals.nth(0)).toContainText("Heat stress watch");
  await expect(signals.nth(1)).toContainText("Heavy rain warning");
  await expect(signals.nth(2)).toContainText("Drought watch");
  // Africa: the TomorrowNow value replaces the global one for that day.
  const rows = page.getByTestId("wx-forecast").locator("tbody tr");
  await expect(rows).toHaveCount(9);
  await expect(rows.nth(2)).toContainText("70.2");
  await expect(page.getByTestId("wx-rain30")).toContainText("31.2 mm, 30% of the long-term normal (104.0 mm)");
  await expect(page.getByTestId("wx-credits")).toContainText("MET Norway");
  await expect(page.getByTestId("wx-credits")).toContainText("TomorrowNow");
  await expect(page.getByTestId("wx-fields")).toContainText("not switched on yet");
  await expect(page.getByRole("heading", { name: "11 African languages for the FarmExc assistant" })).toBeVisible();
  await expect(page.getByTestId("wx-languages")).toContainText("research use only");
  expect(await axeViolations(page)).toEqual([]);
});

test("another place: satellite fields and crops; bad coordinates are refused", async ({ page }) => {
  await mockApi(page);
  await open(page, "/weather/", 1280);
  await page.getByRole("button", { name: "Pune, India" }).click();
  await expect(page.getByTestId("wx-fields")).toContainText("41 fields covering 61.2 ha");
  await expect(page.getByTestId("wx-fields")).toContainText("sugarcane: 20 fields, 35.0 ha");
  await expect(page.getByTestId("wx-credits")).not.toContainText("TomorrowNow");
  await page.getByTestId("wx-lat").fill("95");
  await page.getByTestId("wx-go").click();
  await expect(page.getByTestId("wx-error")).toContainText("Latitude must be -90 to 90");
  await page.getByTestId("wx-lat").fill("0");
  await page.getByTestId("wx-lon").fill("0");
  await page.getByTestId("wx-go").click();
  await expect(page.getByTestId("wx-error")).toContainText("weather sources unavailable");
  await expect(page.getByTestId("wx-report")).toHaveCount(0);
});

test("uses the browser position, rounded to about 1 km", async ({ page, context }) => {
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 12.00431, longitude: 8.51672 });
  await mockApi(page);
  await open(page, "/weather/", 1280);
  const req = page.waitForRequest((r) => r.url().includes("/api/v1/agdata/weather?lat=12.00&lon=8.52"));
  await page.getByTestId("wx-here").click();
  await req;
  await expect(page.getByTestId("wx-lat")).toHaveValue("12.00");
});

for (const width of WIDTHS) {
  test(`weather page has no layout problems at ${width}px`, async ({ page }) => {
    await mockApi(page);
    await open(page, "/weather/", width);
    await expect(page.getByTestId("wx-forecast")).toBeVisible();
    expect(await layoutProblems(page)).toEqual([]);
  });
}

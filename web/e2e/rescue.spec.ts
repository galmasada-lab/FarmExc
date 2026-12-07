import { expect, test } from "@playwright/test";
import { mockApi } from "./fixtures";
import { WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open } from "./checks";

// The "I have surplus" flow: report a lot, see its ranked destinations, withdraw it.
test("farmer reports surplus and sees destinations", async ({ page }) => {
  await mockApi(page, { signedIn: "farmer-a" });
  await open(page, "/rescue/", 1280);
  await expect(page.getByTestId("rescue-impact")).toContainText("168 t");
  await expect(page.getByTestId("feed-item")).toHaveCount(3);
  await expect(page.getByTestId("feed-item").first()).toContainText("4 days left");
  await expect(page.getByTestId("rescue-feed")).not.toContainText("farmer");
  await expect(page.getByTestId("my-lots")).toContainText("not reported any surplus");

  const form = page.getByTestId("surplus-form");
  await form.getByRole("button", { name: "Find destinations" }).click();
  await expect(form.getByRole("alert")).toContainText("correct the highlighted");
  await expect(form.locator('[aria-invalid="true"]')).not.toHaveCount(0);

  await form.getByLabel("Product").selectOption("potato");
  await form.getByLabel("Variety").fill("Diamant");
  await form.getByLabel("Grade").fill("A");
  await form.getByLabel("Quantity in tonnes").fill("52");
  await form.getByLabel("Where it is").fill("Bogura cold store");
  await form.getByLabel("Country").selectOption("BD");
  await form.getByLabel("Latitude").fill("24.85");
  await form.getByLabel("Longitude").fill("89.37");
  await form.getByLabel("Cold store").check();
  await form.getByLabel("Storage temperature (°C)").fill("3");
  await form.getByLabel("Harvest date").fill("2026-03-15");
  await form.getByLabel("Must be sold by").fill("2026-12-31");
  const sent = page.waitForRequest((r) => r.url().endsWith("/api/v1/rescue/lots") && r.method() === "POST");
  await form.getByRole("button", { name: "Find destinations" }).click();
  const body = (await sent).postDataJSON();
  expect(body).toMatchObject({ product: "potato", kg: 52000, storage: "cold", storageTempC: 3, location: { country: "BD", point: { latE6: 24850000, lonE6: 89370000 } } });
  await expect(page.getByTestId("surplus-done")).toContainText("lot-1");

  const card = page.getByTestId("lot-card");
  await expect(card).toHaveCount(1);
  await expect(card).toContainText("52 t");
  await card.getByRole("button", { name: "Show best destinations" }).click();
  const rows = card.getByTestId("option-row");
  await expect(rows).toHaveCount(5);
  await expect(rows.first()).toContainText("Port Klang");
  await expect(rows.first()).toContainText("$0.124/kg");
  await expect(rows.last()).toContainText("guaranteed fallback");
  await expect(card).toContainText("Not possible: 1 destination");

  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page).toHaveScreenshot("rescue-signed-in-options-1280.png", { fullPage: true });

  await card.getByRole("button", { name: "Withdraw" }).click();
  await expect(card).toContainText("Withdrawn");
});

for (const width of WIDTHS) {
  test(`rescue signed in with the surplus form, ${width}px`, async ({ page }) => {
    await mockApi(page, { signedIn: "farmer-a" });
    await open(page, "/rescue/", width);
    await expectBannerOnScreen(page);
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });
}

test("signed out visitors are sent to open an account", async ({ page }) => {
  await mockApi(page);
  await open(page, "/rescue/", 768);
  await expect(page.getByRole("link", { name: "Open a free paper account" })).toHaveAttribute("href", "/start/");
  await expect(page.getByTestId("surplus-form")).toHaveCount(0);
});

import { expect, test } from "@playwright/test";
import { axeViolations, layoutProblems, open } from "./checks";
import { mockApi, signInOperator } from "./fixtures";

// The public launch waitlist (/join/) and its operator panel, against the mock exchange.

test("home leads to the launch list, which explains problems, then joins", async ({ page }) => {
  const ex = await mockApi(page);
  await open(page, "/", 375);
  await page.getByRole("main").getByRole("link", { name: "Join the launch list" }).click();
  await expect(page).toHaveURL(/\/join\/$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Join the launch list");

  const form = page.getByTestId("waitlist-form");
  await form.getByRole("button", { name: "Join the launch list" }).click();
  await expect(form.getByRole("alert")).toHaveText("Please correct the highlighted fields.");
  await expect(form.getByLabel("Email", { exact: true })).toHaveAttribute("aria-invalid", "true");
  await expect(form.getByText("Tick the box so we may email you when FarmExc opens.")).toBeVisible();
  expect(ex.waitlistPosts).toHaveLength(0); // nothing sent while the form has problems
  expect(await axeViolations(page)).toEqual([]);

  await form.getByLabel("Email", { exact: true }).fill("  Nadia@Farm-Example.MA ");
  await form.getByLabel("Name").fill("Nadia  Benali");
  await form.getByLabel("Country").selectOption("MA");
  await form.getByLabel("What describes you best?").selectOption("farmer");
  await form.getByLabel(/What do you grow/).fill("tomatoes, citrus");
  await form.getByLabel(/Email me once/).check();
  await form.getByRole("button", { name: "Join the launch list" }).click();
  const done = page.getByTestId("waitlist-done");
  await expect(done).toContainText("You are on the list");
  await expect(done).toContainText("nadia@farm-example.ma");
  expect(ex.waitlistPosts).toEqual([
    { email: "nadia@farm-example.ma", name: "Nadia Benali", country: "MA", role: "farmer", produce: "tomatoes, citrus", consent: true, website: "" },
  ]);
  expect(ex.waitlist.at(-1)).toMatchObject({ email: "nadia@farm-example.ma", country: "MA" });
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("the hidden field is out of reach for people and keyboard users", async ({ page }) => {
  await mockApi(page);
  await open(page, "/join/", 1280);
  const hp = page.locator('input[tabindex="-1"]');
  await expect(hp).toHaveCount(1);
  expect(await hp.evaluate((el) => el.closest("[aria-hidden=true]") !== null && el.closest(".sr-only") !== null)).toBe(true);
  // Tabbing through the form never lands on it.
  await page.getByLabel("Email", { exact: true }).focus();
  for (let i = 0; i < 8; i++) {
    expect(await page.evaluate(() => document.activeElement?.getAttribute("tabindex"))).not.toBe("-1");
    await page.keyboard.press("Tab");
  }
});

test("explains when the server cannot take the sign-up", async ({ page }) => {
  await mockApi(page);
  await page.route("**/api/v1/waitlist", (r) => r.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error: "waitlist unavailable" }) }));
  await open(page, "/join/", 1280);
  const form = page.getByTestId("waitlist-form");
  await form.getByLabel("Email", { exact: true }).fill("a@example.com");
  await form.getByLabel("Name").fill("Ana");
  await form.getByLabel("Country").selectOption("ES");
  await form.getByLabel("What describes you best?").selectOption("buyer");
  await form.getByLabel(/Email me once/).check();
  await form.getByRole("button", { name: "Join the launch list" }).click();
  await expect(form.getByRole("alert")).toContainText("waitlist unavailable");
  await expect(page.getByTestId("waitlist-done")).toHaveCount(0);
});

test("operator sees the list, downloads it as CSV and removes a person on request", async ({ page }) => {
  const ex = await mockApi(page);
  await signInOperator(page, ex);
  await open(page, "/admin/", 1280);
  const panel = page.getByTestId("admin-waitlist");
  await expect(panel.getByTestId("wl-total")).toHaveText("2 people have joined.");
  await expect(panel.getByTestId("wl-countries")).toHaveText("Spain 1 · Kenya 1");
  await expect(panel.getByTestId("wl-row").first()).toContainText("j.alvarez@example.es"); // newest first

  const download = page.waitForEvent("download");
  await panel.getByRole("button", { name: "Download CSV" }).click();
  const d = await download;
  expect(d.suggestedFilename()).toMatch(/^farmexc-waitlist-\d{4}-\d{2}-\d{2}\.csv$/);
  const csv = await (await d.createReadStream()).toArray();
  const text = Buffer.concat(csv).toString("utf8");
  expect(text.split("\r\n")[0]).toBe("email,name,country,role,produce,joined_utc");
  expect(text).toContain('amina@coop-example.ke,Amina Wanjiru,KE,cooperative,"coffee, tea",2026-12-07T08:00:00.000Z');

  await panel.getByRole("button", { name: "Remove j.alvarez@example.es on request" }).click();
  await panel.getByRole("button", { name: "Keep" }).click();
  expect(ex.waitlist).toHaveLength(2);
  await panel.getByRole("button", { name: "Remove j.alvarez@example.es on request" }).click();
  await panel.getByRole("button", { name: "Remove j.alvarez@example.es", exact: true }).click();
  await expect(panel.getByRole("status")).toHaveText("j.alvarez@example.es removed from the list.");
  await expect(panel.getByTestId("wl-total")).toHaveText("1 person has joined.");
  expect(ex.waitlist.map((x) => x.email)).toEqual(["amina@coop-example.ke"]);
  expect(await axeViolations(page)).toEqual([]);
});

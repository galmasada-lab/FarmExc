import { expect, test } from "@playwright/test";
import { axeViolations, layoutProblems, open } from "./checks";
import { mockApi } from "./fixtures";

// Data terms (/data/), consent choices on the portfolio, and the public fee schedule (/fees/).

test("footer links to the policy pages; data page states the rules", async ({ page }) => {
  await mockApi(page);
  await open(page, "/", 1280);
  const policies = page.getByRole("navigation", { name: "Policies" });
  await policies.getByRole("link", { name: "Your data" }).click();
  await expect(page).toHaveURL(/\/data\/$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Your data");
  await expect(page.getByRole("heading", { name: "Only aggregated, anonymised data is shared" })).toBeVisible();
  await expect(page.getByText(/both off by default/)).toBeVisible();
  await page.getByRole("navigation", { name: "Policies" }).getByRole("link", { name: "Fees" }).click();
  await expect(page).toHaveURL(/\/fees\/$/);
});

test("onboarding links to the data page", async ({ page }) => {
  await mockApi(page);
  await open(page, "/start/", 375);
  await page.getByRole("link", { name: "How we treat your data" }).click();
  await expect(page).toHaveURL(/\/data\/$/);
});

test("fee page shows the exchange's own schedule", async ({ page }) => {
  const ex = await mockApi(page);
  ex.fees.takerCents = 175; // whatever the server says is what the page shows
  await open(page, "/fees/", 375);
  const rows = page.getByTestId("fee-row");
  await expect(rows.nth(0)).toContainText("Free");
  await expect(rows.nth(0)).toContainText("first year");
  await expect(rows.nth(1)).toContainText("$1.75 per contract");
  await expect(rows.nth(2)).toContainText("$0.50 per contract");
  await expect(rows.nth(3)).toContainText("Trading fee kept");
  // Escrowed deals and rescue sales: percentage fee, who pays it, the farmers' waiver, the provider apart.
  const esc = page.getByTestId("escrow-fee-schedule").getByTestId("fee-row");
  await expect(esc.nth(0)).toContainText("0.5% of the goods amount");
  await expect(esc.nth(0)).toContainText("Paid by the seller");
  await expect(esc.nth(1)).toContainText("Free");
  await expect(esc.nth(2)).toContainText("None");
  await expect(esc.nth(3)).toContainText("No platform fee");
  await expect(page.getByText("There are no others")).toHaveCount(0);
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("fee page shows a split fee and a provider fee as the server sets them", async ({ page }) => {
  const ex = await mockApi(page);
  ex.fees.escrow = { ...ex.fees.escrow, platformFeeBps: 100, platformFeeBuyerSharePct: 50, providerFee: { bps: 30, fixedMinor: 0, paidBy: "platform" }, farmerWaiver: false };
  await open(page, "/fees/", 1280);
  const esc = page.getByTestId("escrow-fee-schedule").getByTestId("fee-row");
  await expect(esc.nth(0)).toContainText("1% of the goods amount");
  await expect(esc.nth(0)).toContainText("the buyer pays 50% of it, the seller 50%");
  await expect(esc.nth(1)).toContainText("first year has ended");
  await expect(esc.nth(2)).toContainText("0.3% of the goods amount");
  await expect(esc.nth(2)).toContainText("FarmExc absorbs it");
});

test("fee page says so when the exchange is down", async ({ page }) => {
  await mockApi(page);
  await page.route("**/api/v1/fees", (r) => r.fulfill({ status: 502, body: "Bad gateway" }));
  await open(page, "/fees/", 1280);
  await expect(page.getByTestId("fees-error")).toContainText("could not be loaded");
  await expect(page.getByTestId("fee-schedule")).toHaveCount(0);
});

test("portfolio data choices: off by default, each saved on its own", async ({ page }) => {
  const ex = await mockApi(page, { signedIn: "farmer-ana" });
  await open(page, "/portfolio/", 1280);
  const dc = page.getByTestId("data-choices");
  const share = dc.getByRole("checkbox", { name: /Show buyers who is selling/ });
  const contact = dc.getByRole("checkbox", { name: /Let partners contact me/ });
  await expect(share).not.toBeChecked();
  await expect(contact).not.toBeChecked();
  await contact.check();
  await expect(dc.getByTestId("dc-saved")).toHaveText("Let partners contact me: on. Saved.");
  expect(ex.consents.get("farmer-ana")).toMatchObject({ shareWithBuyers: false, contactByPartners: true });
  await page.reload();
  await expect(page.getByTestId("data-choices").getByRole("checkbox", { name: /Let partners contact me/ })).toBeChecked();
  await page.getByTestId("data-choices").getByRole("checkbox", { name: /Let partners contact me/ }).uncheck();
  await expect(page.getByTestId("dc-saved")).toHaveText("Let partners contact me: off. Saved.");
  expect(ex.consents.get("farmer-ana")).toMatchObject({ shareWithBuyers: false, contactByPartners: false });
  expect(await axeViolations(page)).toEqual([]);
});

test("portfolio data choice goes back when the server cannot save it", async ({ page }) => {
  await mockApi(page, { signedIn: "farmer-bo" });
  await open(page, "/portfolio/", 375);
  await page.route("**/api/v1/profile/consent", (r) =>
    r.request().method() === "PUT" ? r.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error: "data choices unavailable" }) }) : r.fallback(),
  );
  const share = page.getByTestId("data-choices").getByRole("checkbox", { name: /Show buyers who is selling/ });
  await share.click();
  await expect(page.getByTestId("data-choices").getByRole("alert")).toContainText("data choices unavailable");
  await expect(share).not.toBeChecked();
});

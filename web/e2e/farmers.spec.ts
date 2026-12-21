import { expect, test, type Route } from "@playwright/test";
import { axeViolations, layoutProblems, open } from "./checks";
import { mockApi } from "./fixtures";

// Easy farmer onboarding (server/internal/onboard): phone + code, crop and location, then the
// ladder, free prices and weather, and the assistant.

const ok = (route: Route, data: unknown, status = 200) =>
  route.fulfill({ status, contentType: "application/json", headers: { "X-FarmExc-Mode": "simulation" }, body: JSON.stringify({ mode: "simulation", data }) });

const checks = (done: string[]) =>
  [
    ["phone", 1, 20, "Phone number confirmed"],
    ["crop", 1, 5, "Main crop named"],
    ["location", 1, 10, "Farm location shared"],
    ["name", 2, 10, "Your name"],
    ["supply", 2, 15, "What you expect to harvest, how much and when"],
    ["farm", 2, 5, "Farm size"],
    ["vouch", 3, 25, "A co-op or farmer organisation vouches for you"],
    ["identity", 3, 25, "Identity check approved"],
  ].map(([id, rung, points, label]) => ({ id, rung, points, label, done: done.includes(id as string) }));

test("a farmer joins with a phone and a code and gets prices and weather at once", async ({ page }) => {
  await mockApi(page);
  let joined = false;
  const farmer = { account: "f-0123456789ab", phone: "+254712345678", phoneVerified: true, name: "", village: "", country: "KE", lang: "en", farmHaE1: 0, channel: "web", optedOut: false, createdMs: 0 };
  const view = () =>
    joined
      ? { farmer: { ...farmer, crops: ["potatoes"], lat: "-1.2921", lon: "36.8219" }, supply: [], ladder: { rung: 1, rungName: "joined", score: 35, canSell: false, next: "name", nextHint: "Tell us your name, so buyers know who they deal with.", checks: checks(["phone", "crop", "location"]) } }
      : { farmer: { ...farmer, crops: [] }, supply: [], ladder: { rung: 0, rungName: "", score: 20, canSell: false, next: "crop", checks: checks(["phone"]) } };
  await page.route("**/api/v1/farmer/**", async (route) => {
    const u = new URL(route.request().url());
    switch (u.pathname) {
      case "/api/v1/farmer/crops":
        return ok(route, { crops: [{ id: "maize", name: "Maize (corn)" }, { id: "potatoes", name: "Potatoes" }], langs: ["en", "sw", "fr", "he"], bagKg: 50 });
      case "/api/v1/farmer/invites/k7m2q9xd":
        return ok(route, { code: "k7m2q9xd", orgName: "Molo Potato Growers", country: "KE" });
      case "/api/v1/farmer/code":
        return ok(route, { sent: false, demoCode: "482913" }, 202);
      case "/api/v1/farmer/session":
        expect(JSON.parse(route.request().postData() ?? "{}")).toEqual({ phone: "+254712345678", code: "482913", invite: "k7m2q9xd" });
        return ok(route, { token: "tok", account: farmer.account, role: "trader", expires: "2099-01-01T00:00:00Z" });
      case "/api/v1/farmer/me":
        return ok(route, view());
      case "/api/v1/farmer/join":
        joined = true;
        return ok(route, view());
      case "/api/v1/farmer/chat":
        return ok(route, { text: "What is your name?", asked: "name", ladder: view().ladder });
    }
    return route.fallback();
  });
  await page.route("**/api/v1/official/prices**", (route) =>
    ok(route, [{ source: "wfp", country: "KE", market: "Nairobi", commodity: "potatoes", item: "Potatoes (Irish)", unit: "kg", currency: "KES", freq: "M", latest: { period: "2026-11", value: 4550 }, since: "2020-01", points: 70, attribution: "WFP" }]),
  );
  await open(page, "/farmers/?i=k7m2q9xd", 375);
  await expect(page.getByTestId("invited-by")).toContainText("Molo Potato Growers");
  expect(await axeViolations(page)).toEqual([]);
  await page.getByLabel("Mobile number, with country code").fill("+254 712 345 678");
  await page.getByRole("button", { name: "Send me a code" }).click();
  await expect(page.getByTestId("demo-code")).toContainText("482913");
  await page.getByLabel("6-digit code").fill("482913");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByLabel("Main crop").selectOption("potatoes");
  await page.getByLabel("Latitude").fill("-1.2921");
  await page.getByLabel("Longitude").fill("36.8219");
  await page.getByRole("button", { name: "Get my free prices and weather" }).click();
  await expect(page.getByTestId("farmer-home")).toBeVisible();
  await expect(page.getByTestId("score")).toHaveText("Score 35/100");
  await expect(page.getByTestId("farmer-prices")).toContainText("Potatoes (Irish), KE Nairobi: 45.50 KES/kg");
  await expect(page.getByTestId("farmer-alerts")).toContainText("maximum 35.4 °C");
  await expect(page.getByTestId("chat-log")).toContainText("What is your name?");
  // A signed-in farmer gets the simple view: selling first, the exchange links hidden.
  await expect(page.getByRole("link", { name: "Sell my harvest" })).toHaveAttribute("href", "/board/?fao=116&sell=1");
  await expect(page.getByTestId("farm-gate")).toContainText("Potatoes");
  await expect(page.locator("html")).toHaveAttribute("data-simple", "");
  await expect(page.getByRole("contentinfo").getByRole("link", { name: "Trade", exact: true })).toBeHidden();
  await page.getByLabel("Simple view (hide the exchange)").uncheck();
  await expect(page.getByRole("contentinfo").getByRole("link", { name: "Trade", exact: true })).toBeVisible();
  await page.getByLabel("Simple view (hide the exchange)").check();
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("a wrong phone number is explained before anything is sent", async ({ page }) => {
  await mockApi(page);
  await open(page, "/farmers/", 1280);
  await page.getByLabel("Mobile number, with country code").fill("0712345678");
  await page.getByRole("button", { name: "Send me a code" }).click();
  await expect(page.getByTestId("farmer-join").getByRole("alert")).toContainText("with the country code");
});

test("the organisation page asks a signed-out visitor to sign in", async ({ page }) => {
  await mockApi(page);
  await open(page, "/farmers/org/", 1280);
  await expect(page.getByTestId("org-signed-out")).toContainText("Sign in with your organisation");
});

test("the join guide is in every language, right to left for Arabic and Hebrew", async ({ page }) => {
  await mockApi(page);
  await open(page, "/farmers/guide/", 375);
  await expect(page.getByTestId("join-guide")).toContainText("How to join FarmExc");
  await page.getByRole("button", { name: "Kiswahili" }).click();
  await expect(page.getByTestId("join-guide")).toContainText("Jinsi ya kujiunga");
  await page.getByRole("button", { name: "العربية" }).click();
  await expect(page.getByTestId("join-guide")).toHaveAttribute("dir", "rtl");
  await expect(page.getByTestId("join-guide")).toContainText("كيف تنضم");
  expect(await layoutProblems(page)).toEqual([]);
  expect(await axeViolations(page)).toEqual([]);
});

test("the site installs as an app: manifest, icons and offline worker are served", async ({ request }) => {
  const m = await request.get("/manifest.webmanifest");
  expect(m.ok()).toBe(true);
  const manifest = await m.json();
  expect(manifest.display).toBe("standalone");
  for (const icon of manifest.icons) expect((await request.get(icon.src)).ok()).toBe(true);
  const sw = await request.get("/sw.js");
  expect(sw.ok()).toBe(true);
  expect(await sw.text()).toContain('url.pathname.startsWith("/api/")');
});

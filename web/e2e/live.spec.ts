import { expect, test, type APIRequestContext } from "@playwright/test";
import { axeViolations, layoutProblems, open } from "./checks";

// The public screens against a real farmexcd + PostgreSQL (scripts/live-e2e.sh starts them and sets
// FARMEXC_API; the test server proxies /api/* to it, as Caddy does in production). No mocks.
test.skip(!process.env.FARMEXC_API, "needs a running farmexcd: scripts/live-e2e.sh");
test.describe.configure({ mode: "serial" });

const run = Date.now().toString(36);

async function session(request: APIRequestContext, account: string): Promise<string> {
  const r = await request.post("/api/v1/session", { data: { account } });
  expect(r.status()).toBe(200);
  expect(r.headers()["x-farmexc-mode"]).toBe("simulation");
  const body = await r.json();
  expect(body.mode).toBe("simulation");
  return body.data.token as string;
}

test("health and simulation marking through the proxy", async ({ request }) => {
  const h = await request.get("/healthz");
  expect(h.status()).toBe(200);
  const r = await request.get("/api/v1/instruments");
  expect(r.headers()["x-farmexc-mode"]).toBe("simulation");
  const body = await r.json();
  expect(body.mode).toBe("simulation");
  expect(body.data.length).toBeGreaterThan(100);
});

test("home shows the server's settlement prices, then a real simulated trade", async ({ page, request }) => {
  await open(page, "/", 1280);
  const wht = page.getByTestId("heat-WHT");
  await expect(wht).toContainText("230.00"); // simulated opening settlement (server/internal/refdata)
  await expect(page.getByTestId("market-unavailable")).toHaveCount(0);
  const front = (await page
    .getByTestId("ticker")
    .locator("ul")
    .first()
    .locator("li")
    .first()
    .locator("span")
    .first()
    .textContent())!;
  expect(front).toMatch(/^FX-WHT-[FGHJKMNQUVXZ]\d\d$/);

  // Two paper accounts trade 2 lots of the front month at 231.00 (+0.43% from 230.00).
  const seller = await session(request, `e2e-s-${run}`);
  const buyer = await session(request, `e2e-b-${run}`);
  const order = (token: string, side: string) =>
    request.post("/api/v1/orders", {
      headers: { Authorization: `Bearer ${token}` },
      data: { symbol: front, side, type: "limit", tif: "gtc", priceCents: 23_100, qty: 2 },
    });
  expect((await order(seller, "sell")).status()).toBe(200);
  const fill = await order(buyer, "buy");
  expect(fill.status()).toBe(200);
  expect(JSON.stringify(await fill.json())).toContain('"trade"');

  await page.reload();
  await expect(wht).toContainText("231.00");
  await expect(wht).toContainText("+0.43%");
  await expect(wht).toHaveAttribute("data-heat", "1");
  expect(await layoutProblems(page)).toEqual([]);
});

test("directory lists the server's contracts", async ({ page, request }) => {
  const today = new Date().toISOString().slice(0, 10);
  const all = (await (await request.get("/api/v1/instruments")).json()).data as {
    product: string;
    lastTradingDay?: string;
  }[];
  const wht = all.filter((i) => i.product === "WHT" && (!i.lastTradingDay || i.lastTradingDay >= today));
  expect(wht.length).toBeGreaterThanOrEqual(5);
  await open(page, "/markets/#WHT", 1280);
  const card = page.getByTestId("product-WHT");
  await expect(card.locator("details")).toHaveAttribute("open", "");
  await expect(card.getByRole("rowheader", { name: /FX-WHT-SPOT/ })).toBeVisible();
  await expect(card.getByRole("row")).toHaveCount(wht.length + 1); // + header row
  await expect(page.getByTestId("product-DTE").getByText("Listed contracts (spot)")).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);
});

test("onboarding opens a funded paper account on the server", async ({ page }) => {
  await open(page, "/start/", 375);
  await page.getByLabel("Account name").fill(`e2e-new-${run}`);
  await page.getByLabel(/I understand/).check();
  await page.getByRole("button", { name: "Open paper account" }).click();
  const welcome = page.getByTestId("welcome");
  await expect(welcome).toContainText(`Welcome, e2e-new-${run}`);
  await expect(welcome).toContainText("$1,000,000.00");
  await page.reload();
  await expect(page.getByTestId("welcome")).toContainText("$1,000,000.00");
  // A reserved name is refused by the server too, not only by the form.
  const r = await page.request.post("/api/v1/session", { data: { account: "mm-sim-x1" } });
  expect(r.status()).toBe(400);
});

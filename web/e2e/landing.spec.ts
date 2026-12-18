import { expect, test } from "@playwright/test";
import { axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";
import { mockApi } from "./fixtures";

// Public landing, contract directory and onboarding, against fixed simulated API data.

test.describe("ticker", () => {
  test("shows every product's front contract and can be paused", async ({ page }) => {
    await mockApi(page);
    await open(page, "/", 1280);
    const ticker = page.getByTestId("ticker");
    const first = ticker.locator("ul").first();
    await expect(first.locator("li")).toHaveCount(21);
    await expect(first.locator("li").first()).toContainText("FX-WHT-Z26");
    await expect(first.locator("li").first()).toContainText("232.75");
    await expect(first).toContainText("FX-DTE-SPOT"); // spot-only product
    const track = ticker.locator("[data-running]");
    await expect(track).toHaveAttribute("data-running", "true");
    await page.getByTestId("ticker-pause").click();
    await expect(track).toHaveAttribute("data-running", "false");
    await expect(page.getByTestId("ticker-pause")).toHaveAttribute("aria-pressed", "true");
    await expect(ticker.locator("ul")).toHaveCount(1); // the moving copy is gone
    // Stopped strip: content must stay inside its scroller (no page widening).
    expect(await layoutProblems(page)).toEqual([]);
    await page.getByTestId("ticker-pause").click();
    await expect(track).toHaveAttribute("data-running", "true");
  });

  for (const width of [375, 1280]) {
    test(`does not move with reduced motion (${width}px)`, async ({ page }) => {
      await page.emulateMedia({ reducedMotion: "reduce" });
      await mockApi(page);
      await open(page, "/", width);
      await expect(page.getByTestId("ticker").locator("[data-running]")).toHaveAttribute("data-running", "false");
      await expect(page.getByTestId("ticker-pause")).toHaveCount(0);
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
      const width2 = await page.evaluate(() => document.documentElement.scrollWidth);
      expect(width2).toBe(width);
    });
  }
});

test.describe("heatmap", () => {
  test("colours each product by its change and links to its contracts", async ({ page }) => {
    await mockApi(page);
    await open(page, "/", 1280);
    const wht = page.getByTestId("heat-WHT");
    await expect(wht).toContainText("232.75");
    await expect(wht).toContainText("+1.19%");
    await expect(wht).toHaveAttribute("data-heat", "2");
    await expect(page.getByTestId("heat-KCA")).toHaveAttribute("data-heat", "-3");
    await expect(page.getByTestId("heat-RCE")).toHaveAttribute("data-heat", "0");
    await expect(page.getByTestId("heat-CCO")).toContainText("Trading halted");
    await expect(page.getByTestId("heat-DTE")).toContainText("Spot");
    await expect(page.getByTestId("heat-DTE")).toContainText("no change yet");
    await wht.click();
    await expect(page).toHaveURL(/\/markets\/#WHT$/);
    const card = page.getByTestId("product-WHT");
    await expect(card.locator("details")).toHaveAttribute("open", "");
    await expect(card).toBeInViewport();
    await expect(card.getByRole("row")).toHaveCount(6); // header + spot + 4 months
  });

  for (const failure of ["down", "not-simulation"] as const) {
    test(`says so when prices cannot be loaded (${failure})`, async ({ page }) => {
      await mockApi(page, { instruments: failure });
      await open(page, "/", 375);
      await expect(page.getByTestId("market-unavailable")).toBeVisible();
      await expect(page.getByTestId("heat-WHT")).toContainText("No price");
      await expect(page.getByTestId("heatmap")).not.toContainText("232.75");
      await expectBannerOnScreen(page);
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});

test.describe("contract directory", () => {
  test("filters by group and search", async ({ page }) => {
    await mockApi(page);
    await open(page, "/markets/", 1280);
    const count = page.getByTestId("directory-count");
    await expect(count).toHaveText("Showing 21 of 21 products");
    await page.getByRole("button", { name: "Livestock & dairy" }).click();
    await expect(count).toHaveText("Showing 4 of 21 products");
    await expect(page.getByRole("button", { name: "Livestock & dairy" })).toHaveAttribute("aria-pressed", "true");
    await page.getByRole("button", { name: "All" }).click();
    await page.getByLabel("Search products").fill("coffee");
    await expect(count).toHaveText("Showing 1 of 21 products");
    await expect(page.getByTestId("product-KCA")).toBeVisible();
    await page.getByLabel("Search products").fill("FX-POT");
    await expect(page.getByTestId("product-POT")).toBeVisible();
    await page.getByLabel("Search products").fill("bananas");
    await expect(page.getByText("No product matches “bananas”.")).toBeVisible();
  });

  test("shows specifications, the front quote and every contract", async ({ page }) => {
    await mockApi(page);
    await open(page, "/markets/", 375);
    const wht = page.getByTestId("product-WHT");
    await expect(wht).toContainText("$0.25 per t ($12.50 per contract)");
    await expect(wht).toContainText("±$25.00 per t");
    await expect(page.getByTestId("front-WHT")).toContainText("FX-WHT-Z26");
    await expect(page.getByTestId("front-WHT")).toContainText("232.75");
    // D11: only books with enough real traders show as live markets.
    await expect(wht.getByTestId("book-state")).toHaveText("Live market");
    await expect(page.getByTestId("product-CRN").getByTestId("book-state")).toContainText("Order book building");
    const cco = page.getByTestId("product-CCO");
    await cco.getByText(/Listed contracts/).click();
    await expect(cco.getByRole("rowheader", { name: /FX-CCO-Z26/ })).toContainText("halted");
    // Every contract in the directory opens its trading screen.
    await expect(cco.getByRole("link", { name: "FX-CCO-Z26" })).toHaveAttribute("href", "/trade/?s=FX-CCO-Z26");
    await expect(page.getByTestId("product-DTE").getByText("Listed contracts (spot)")).toBeVisible();
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });

  for (const width of [375, 768, 1280, 1920]) {
    test(`expanded contracts table at ${width}px`, async ({ page }) => {
      await setTheme(page, "dark");
      await mockApi(page);
      await open(page, "/markets/#KCA", width);
      const kca = page.getByTestId("product-KCA");
      await expect(kca.locator("details")).toHaveAttribute("open", "");
      await expect(kca.getByTestId("book-state")).toHaveText("Order book building · opens with 5 active traders");
      expect(await layoutProblems(page)).toEqual([]);
      expect(await axeViolations(page)).toEqual([]);
      await expect(kca).toHaveScreenshot(`markets-kca-open-${width}.png`);
    });
  }
});

test.describe("onboarding", () => {
  test("validates, opens a paper account, survives a reload and signs out", async ({ page }) => {
    await mockApi(page);
    await open(page, "/start/", 375);
    const submit = page.getByRole("button", { name: "Open paper account" });
    await submit.click();
    await expect(page.getByText("Use at least 3 characters.")).toBeVisible();
    await expect(page.getByText("Please confirm you understand this is a simulation.")).toBeVisible();
    await expect(page.getByText("Use at least 10 characters.")).toBeVisible();
    await page.getByLabel("Account name").fill("mm-sim-me");
    await expect(page.getByText(/reserved for the simulated market maker/)).toBeVisible();
    await page.getByLabel("Account name").fill("Green Valley");
    await expect(page.getByLabel("Account name")).toHaveValue("green valley"); // lowercased as typed
    await expect(page.getByText(/Use lowercase letters/)).toBeVisible();
    await expect(page.getByLabel("Account name")).toHaveAttribute("aria-invalid", "true");
    await page.getByLabel("Account name").fill("green-valley");
    await page.getByLabel("Password").fill("green-valley-2026");
    await expect(page.getByText("Don't put the account name in the password.")).toBeVisible();
    await page.getByLabel("Password").fill("spring wheat 2026");
    await expect(page.getByLabel("Password")).toHaveAttribute("type", "password");
    await expect(page.getByLabel("Password")).toHaveAttribute("autocomplete", "new-password");
    await page.getByLabel(/I understand FarmExc is a simulated market/).check();
    expect(await axeViolations(page)).toEqual([]);
    await submit.click();

    const welcome = page.getByTestId("welcome");
    await expect(welcome).toContainText("Welcome, green-valley");
    await expect(welcome.locator('[aria-busy="true"]')).toHaveCount(0);
    await expect(welcome).toContainText("$1,000,000.00");
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
    await page.evaluate(() => window.scrollTo(0, 0)); // the taller form left the page scrolled
    await expect(welcome).toHaveScreenshot("start-welcome-375.png");

    // The session is kept on this device across a reload.
    await page.reload();
    await expect(page.getByTestId("welcome")).toContainText("$1,000,000.00");
    await page.getByRole("button", { name: "Sign out" }).click();
    await expect(page.getByTestId("onboarding-form")).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem("farmexc-session"))).toBeNull();
    // The password is never stored on the device.
    expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain(
      "spring wheat",
    );

    // Signing back in after sign-out: wrong password, then the right one.
    await expect(page.getByRole("button", { name: "Sign in", pressed: true })).toBeVisible();
    await page.getByLabel("Account name").fill("green-valley");
    await page.getByLabel("Password").fill("autumn wheat 2026");
    await expect(page.getByLabel("Password")).toHaveAttribute("autocomplete", "current-password");
    await page.getByRole("main").getByRole("button", { name: "Sign in", exact: true }).last().click();
    await expect(page.getByTestId("onboarding-error")).toContainText("Wrong account name or password.");
    await page.getByLabel("Password").fill("spring wheat 2026");
    await page.getByRole("main").getByRole("button", { name: "Sign in", exact: true }).last().click();
    await expect(page.getByTestId("welcome")).toContainText("Welcome, green-valley");
  });

  test("a taken account name says to sign in instead", async ({ page }) => {
    await mockApi(page, { passwords: { "green-valley": "someone else 2026" } });
    await open(page, "/start/", 768);
    await page.getByLabel("Account name").fill("green-valley");
    await page.getByLabel("Password").fill("spring wheat 2026");
    await page.getByLabel(/I understand/).check();
    await page.getByRole("button", { name: "Open paper account" }).click();
    await expect(page.getByTestId("onboarding-error")).toContainText("This account name is taken; sign in instead");
    expect(await layoutProblems(page)).toEqual([]);
    expect(await axeViolations(page)).toEqual([]);
  });

  test("a session the server no longer accepts returns to the form", async ({ page }) => {
    await page.addInitScript(() =>
      localStorage.setItem(
        "farmexc-session",
        JSON.stringify({ token: "tok-unknown", account: "unknown", role: "trader", expires: "2026-12-05T00:00:00Z" }),
      ),
    );
    await mockApi(page);
    await open(page, "/start/", 375);
    await expect(page.getByTestId("onboarding-error")).toContainText("Your session has ended");
    await expect(page.getByTestId("onboarding-form")).toBeVisible();
  });

  test("explains when the exchange server is down", async ({ page }) => {
    await mockApi(page, { sessionStatus: 502 });
    await open(page, "/start/", 1280);
    await page.getByLabel("Account name").fill("green-valley");
    await page.getByLabel("Password").fill("spring wheat 2026");
    await page.getByLabel(/I understand/).check();
    await page.getByRole("button", { name: "Open paper account" }).click();
    await expect(page.getByTestId("onboarding-error")).toContainText("isn't reachable right now");
    await expect(page.getByRole("button", { name: "Open paper account" })).toBeEnabled();
  });

  test("home calls to action lead to onboarding and the directory", async ({ page }) => {
    await mockApi(page);
    await open(page, "/", 1280);
    await page.getByRole("main").getByRole("link", { name: "Open a paper account" }).first().click();
    await expect(page).toHaveURL(/\/start\/$/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Open a paper account");
    await page.goBack();
    await page.getByRole("link", { name: "Browse contracts" }).click();
    await expect(page).toHaveURL(/\/markets\/$/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Contract directory");
  });
});

test.describe("quote board and search", () => {
  test("board switches market group and links to trading; search opens the directory filtered", async ({ page }) => {
    await mockApi(page);
    await open(page, "/", 1280);
    const board = page.getByTestId("quote-board");
    await expect(board.getByTestId("board-WHT")).toContainText("232.75");
    await expect(board.getByTestId("board-KCA")).toHaveCount(0);
    await board.getByRole("button", { name: "Softs" }).click();
    await expect(board.getByRole("button", { name: "Softs" })).toHaveAttribute("aria-pressed", "true");
    await expect(board.getByTestId("board-KCA")).toBeVisible();
    await expect(board.getByRole("link", { name: "FX-CCO-Z26" })).toHaveAttribute("href", "/trade/?s=FX-CCO-Z26");
    await page.getByLabel("Search contracts").fill("coffee");
    await page.getByRole("button", { name: "Search" }).click();
    await expect(page).toHaveURL(/\/markets\/\?q=coffee$/);
    await expect(page.getByTestId("directory-count")).toHaveText("Showing 1 of 21 products");
  });
});

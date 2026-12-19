import { expect, test } from "@playwright/test";
import { expectBannerOnScreen, open } from "./checks";

test("every page is marked as simulation", async ({ page }) => {
  for (const path of ["/", "/markets/", "/start/", "/simulation/", "/missing/"]) {
    const res = await page.goto(path);
    expect(res?.headers()["x-farmexc-mode"]).toBe("simulation");
    await expect(page.locator('meta[name="farmexc-mode"]')).toHaveAttribute("content", "simulation");
    await expect(page).toHaveTitle(/FarmExc/);
  }
});

test("unknown pages answer 404 with the banner", async ({ page }) => {
  const res = await page.goto("/does/not/exist/");
  expect(res?.status()).toBe(404);
  await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
  await expectBannerOnScreen(page);
});

test("theme toggle switches and is remembered", async ({ page }) => {
  await open(page, "/", 1280);
  const html = page.locator("html");
  await expect(html).not.toHaveClass(/\bdark\b/);
  await page.getByTestId("theme-toggle").click();
  await expect(html).toHaveClass(/\bdark\b/);
  await expect(page.getByTestId("theme-toggle")).toHaveAttribute("aria-label", "Switch to light theme");
  await page.reload();
  await expect(html).toHaveClass(/\bdark\b/);
  await page.getByTestId("theme-toggle").click();
  await expect(html).not.toHaveClass(/\bdark\b/);
});

test("is light when nothing is chosen, even if the system prefers dark", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await open(page, "/", 1280);
  await expect(page.locator("html")).not.toHaveClass(/\bdark\b/);
});

test("phone menu opens, navigates and closes", async ({ page }) => {
  await open(page, "/", 375);
  await expect(page.getByRole("navigation", { name: "Main" })).toBeHidden();
  await page.getByLabel("Menu").click();
  const menu = page.getByRole("navigation", { name: "Mobile" });
  await expect(menu).toBeVisible();
  await menu.getByRole("link", { name: "How the simulation works" }).click();
  await expect(page).toHaveURL(/\/simulation\/$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("How the simulation works");
  await expect(menu).toBeHidden();
});

test("desktop navigation marks the current page", async ({ page }) => {
  await open(page, "/simulation/", 1280);
  const nav = page.getByRole("navigation", { name: "Main" });
  await nav.getByText("More").click();
  await expect(nav.getByRole("link", { name: "How the simulation works" })).toHaveAttribute("aria-current", "page");
  await nav.getByRole("link", { name: "Home" }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(nav.getByRole("link", { name: "Home" })).toHaveAttribute("aria-current", "page");
});

test("skip link moves focus to the content", async ({ page }) => {
  await open(page, "/", 1280);
  await page.keyboard.press("Tab");
  const skip = page.getByRole("link", { name: "Skip to content" });
  await expect(skip).toBeFocused();
  await expect(skip).toBeInViewport();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#main$/);
});

test("no console errors on any page", async ({ page }) => {
  const errors: string[] = [];
  page.on("console", (m) => m.type() === "error" && !/404 \(Not Found\)/.test(m.text()) && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(e.message));
  for (const path of ["/", "/markets/", "/start/", "/simulation/"]) {
    await page.goto(path);
    await page.waitForLoadState("networkidle");
  }
  expect(errors).toEqual([]);
});

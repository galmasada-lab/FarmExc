import { expect, test } from "@playwright/test";
import { mockApi } from "./fixtures";
import { PAGES, WIDTHS, axeViolations, expectBannerOnScreen, layoutProblems, open, setTheme } from "./checks";

// Every screen × every width × both themes: banner on screen, clean layout, accessibility, and a
// visual baseline (dark at every width, light at phone and desktop width). The API answers with
// fixed simulated data (e2e/fixtures.ts) so the baselines are stable.
for (const p of PAGES) {
  for (const theme of ["dark", "light"] as const) {
    for (const width of WIDTHS) {
      test(`${p.name} ${theme} ${width}px`, async ({ page }) => {
        await setTheme(page, theme);
        await mockApi(page);
        await open(page, p.path, width);
        // The order-book badges (D11) arrive with their own request: wait so the baseline is stable.
        if (p.name === "markets") await expect(page.getByTestId("book-state").first()).toBeVisible();
        await expect(page.locator("html")).toHaveClass(theme === "dark" ? /\bdark\b/ : /^(?!.*\bdark\b)/);
        await expectBannerOnScreen(page);
        expect(await layoutProblems(page)).toEqual([]);
        expect(await axeViolations(page)).toEqual([]);

        // Still on screen after scrolling to the bottom (sticky header).
        await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
        await expectBannerOnScreen(page);
        await page.evaluate(() => window.scrollTo(0, 0));

        if (theme === "dark" || width === 375 || width === 1280) {
          await expect(page).toHaveScreenshot(`${p.name}-${theme}-${width}.png`, { fullPage: true });
        }
      });
    }
  }
}

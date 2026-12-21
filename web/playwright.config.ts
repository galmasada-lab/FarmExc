import { defineConfig, devices } from "@playwright/test";

const port = Number(process.env.PORT ?? 3100);

// Visual baselines are rendered with fonts bundled in the site (no system fonts), so they are
// stable across machines with the same Chromium; CI may pass --ignore-snapshots if its renderer
// differs (see web/README.md).
export default defineConfig({
  testDir: "e2e",
  outputDir: "test-results",
  snapshotPathTemplate: "{testDir}/__screenshots__/{testFilePath}/{arg}{ext}",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  expect: { toHaveScreenshot: { maxDiffPixelRatio: 0.0002, animations: "disabled", caret: "hide" } },
  // Route mocks must see every request, so the offline worker (public/sw.js) stays off in tests.
  use: { baseURL: `http://127.0.0.1:${port}`, trace: "retain-on-failure", serviceWorkers: "block" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: `node scripts/serve.mjs out`,
    url: `http://127.0.0.1:${port}/`,
    reuseExistingServer: false,
    // FARMEXC_API (set by scripts/live-e2e.sh) makes the test server proxy /api/* to a real farmexcd.
    env: { PORT: String(port), ...(process.env.FARMEXC_API ? { FARMEXC_API: process.env.FARMEXC_API } : {}) },
  },
});

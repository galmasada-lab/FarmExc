# FarmExc web

Next.js static export + TypeScript + Tailwind (ARCHITECTURE.md D6). Caddy serves `out/`; there is no
Node server in production. Simulation mode only: the "Simulated market" banner is in the sticky
header of every page.

```bash
npm ci
npm run typecheck && npm test          # types, unit tests (money, theme, product list vs ARCHITECTURE.md)
npm run build                          # writes out/
npx playwright test                    # screens, layout, accessibility, flows, visual baselines
npx playwright test --update-snapshots # only when a visual change is intended (say so in the commit)
```

Every screen is listed in `e2e/checks.ts` (`PAGES`) and checked at 375, 768, 1280 and 1920 px in
dark and light themes: banner on screen (also after scrolling), no horizontal scroll, nothing
sticking out, no clipped text, no overlapping controls, axe WCAG 2.1 AA with no violations, and a
full-page visual baseline (`e2e/__screenshots__`). `e2e/checks.spec.ts` proves the checks catch
each kind of defect. Fonts are bundled (`@fontsource-variable`), so baselines do not depend on
system fonts. CI runs everything except the pixel comparison (`--ignore-snapshots`), because its
renderer can differ slightly from the build sandbox where baselines are made and reviewed.

Pages: home (price ticker, heatmap of every product's front month), `/markets/` (contract
directory: specifications, filters, every listed contract), `/start/` (onboarding: opens a
paper-money session with `POST /api/v1/session` and shows the funded account), `/trade/` (order
book, tape, price chart, order ticket with margin preview, open orders, seasonal pattern),
`/portfolio/` (margin health, positions, open orders, spot deliveries and warehouse receipts),
`/simulation/`.

Seasonal pattern: `data/prices/*.txt` are free public monthly prices (IMF Primary Commodity Prices,
copied from FRED's table pages, 2015–2024). `node scripts/gen-seasonality.mjs` turns them into
`lib/seasonalityData.ts` (integer hundredths); a unit test fails if the two disagree. The page
labels them "Real-world reference · not FarmExc prices" and links each series.

Market data is polled from `/api/v1/instruments` every 15 s; every reply must say
`"mode":"simulation"` and carry integer cents, or it is not shown (`lib/api.ts`).

In the Playwright suite the API is answered in the browser with fixed data and a frozen clock
(`e2e/fixtures.ts`), so baselines are stable. `scripts/live-e2e.sh` runs `e2e/live.spec.ts`
against a real farmexcd and PostgreSQL instead (needs `FARMEXC_TEST_DATABASE_URL`; CI runs it).

`scripts/serve.mjs` serves `out/` like Caddy (404 page, trailing-slash redirects, `X-FarmExc-Mode`)
and proxies `/api/*` and `/healthz` to `FARMEXC_API` for end-to-end tests against farmexcd.

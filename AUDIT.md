# FarmExc — Build Status Audit (7 Dec 2026)

Read-only audit of `main` at `33f87e0` against the master plan (project file `knowledge/claude/FarmExc master plan.md`), `ARCHITECTURE.md` (D1–D11), `PROGRESS.md`, `DEPLOYMENT.md`, the code and tests, the Supabase `farmexc` schema (project `worldsift`), and the scheduled tasks. Other threads use this file to plan Phases 1–5; update it when an item is fixed.

Priority key: **P0** blocks progress now · **P1** must be done before go-live · **P2** must be done before Phase 5 is complete · **P3** after launch / backlog.

## Summary

- The code that exists is in good shape. Locally, today: engine and server `gofmt`, `go vet` and `go test -short` all pass; web typecheck, 191 unit tests and the static build pass. CI (Go race + full suites with PostgreSQL, shellcheck, bootstrap, Playwright mocked + live end-to-end) is green on `33f87e0`.
- ~~P0: nothing was building.~~ **Fixed 7 Dec 17:46 Israel:** both scheduled tasks resumed at Gal's request; the build prompt now skips items covered by open PRs, and the outreach prompt uses the new notes path (see "Automation" below).
- Real completion is Phases 1–2 done, Phase 3 about 85%, Phase 4 about 25% (docs and bootstrap only), **Phase 5 0% of code** (design docs only). PROGRESS.md's 56% overall is consistent with that.
- The biggest go-live risks are: no Docker/compose/Caddy packaging yet (go-live script stops at "not packaged yet"), and login is a password-less stub (anyone can open a session as any account name).

## Phase 1 — Blueprint · DONE

| Status | Item |
|---|---|
| Works | Contract specs (§1, 21 products, 147 contracts), topology, ledger, margin, settlement, market data, surveillance, security design; D1 simulation mode. A test keeps §1 and the code registry in sync. |
| Missing (P3) | ARCHITECTURE has no section yet for the Phase 5 data model or logistics; D11 points to `docs/research/`. Phase 5 thread should add §12 when it starts. |

## Phase 2 — Core backend, matching, clearing · DONE

| Status | Item |
|---|---|
| Works | Matching engine (FIFO/pro-rata, all order types/TIF, STP, limits, breakers), journal with hash chain + replay, `farmexcd` REST + WebSocket, PostgreSQL double-entry ledger, SPAN-style risk, daily settlement, liquidation waterfall, spot physical settlement/escrow, 11–13k orders/s measured. All tests pass. |
| Missing (P3) | Futures delivery at expiry (deferred on purpose, ARCHITECTURE §6). |

## Phase 3 — Terminal and public site · ~85%

| Status | Item |
|---|---|
| Works | Static Next.js site with simulation banner; landing (ticker, heatmap), `/markets/`, `/start/` onboarding, `/trade/` terminal (depth, tape, ticket with margin preview, amend/cancel, chart, seasonality), `/portfolio/` (margin health, positions, deliveries, receipts, trade history, participant profile), `/admin/` operator desk (halts, delivery desk, receipts, KYC queue, surveillance alerts). Playwright: 150 mocked + 9 live tests (live ones against real farmexcd + PostgreSQL), per the 7 Dec log; CI runs both. |
| Missing (P1) | Contract wizard + server endpoint (next item in PROGRESS). |
| Missing (P1) | Market-maker controls on `/admin/` (comes with the Phase 4 bot). |
| Missing (P1) | Playwright close-out item still open (the full onboard → order → fill → margin flow exists in pieces; tick it after one end-to-end flow test covers it). |
| Weak (P2) | CI runs Playwright with `--ignore-snapshots`, so visual baselines are only checked inside the build session, not on every push. Either pin a Playwright Docker image so CI can compare baselines, or note this explicitly in PROGRESS. |
| Missing (P2) | English only (`<html lang="en">`). The vision's multilingual farmer experience is not in any phase; at least the Phase 5 farmer surplus flow should be translatable (strings in one file). |

## Phase 4 — Integration, security, packaging · ~25%

| Status | Item |
|---|---|
| Works | DEPLOYMENT.md Parts A/B (Hetzner), `deploy/bootstrap.sh` (shellcheck clean, idempotent, tested in CI), `farmexc-golive`, `farmexc-update`, `farmexc-admin-token`, systemd unit. `/healthz` exists in farmexcd. WebSocket same-origin check exists and is tested. |
| Missing (P1) | **Dockerfiles, `deploy/docker-compose.yml`, Caddyfile** meeting the contract at the end of DEPLOYMENT.md (env file, `/var/lib/farmexc` paths, 80/443 + 443/udp, apex→www redirect, `/healthz` covering engine + DB + site, arm64 + amd64, `restart: unless-stopped`). Without these `farmexc-golive` stops with "not packaged yet". |
| Missing (P1) | **Real login.** `server/internal/auth` is the Phase 2 stub: `POST /api/v1/session` opens a session for any account name with no password, so on a public site anyone can act as anyone else's paper account. ARCHITECTURE §9 promises Argon2id + TOTP. Minimum before go-live: password (Argon2id) per account; TOTP for operator/admin. |
| Missing (P1) | Rate limits (per account and per IP): no limiter in the server. |
| Missing (P1) | CSP and CSRF: no Content-Security-Policy header or CSRF handling found (Caddy can set CSP; cookie-less bearer tokens reduce CSRF risk but this should be stated and tested). |
| Missing (P1) | Market-maker bot with seasonal volatility, orders labelled `mm-sim-*` (without it, the public markets will look empty). |
| Missing (P1) | Local go-live rehearsal (compose up, Caddy local cert, `/healthz`, redirects). |
| Decided 7 Dec (Gal) | Oracle Cloud Always Free if his pending account (ticket 261207-000950) is approved; if Oracle refuses, share his existing Hetzner server for now (zero cost). DEPLOYMENT.md must be updated to match (go-live thread). Original finding: Part A asks for a **new** Hetzner server (~€5–8/month). The brief says "zero-cost hosting target" and earlier notes say Gal pays ~$20/month at Hetzner for another project and does not want to pay twice. Either FarmExc shares that existing server (needs ≥4 GB free RAM; compose keeps it isolated) or Gal accepts the small new cost. This needs Gal's choice before Part A. |

## Phase 5 — No Harvest Wasted + logistics v0 · 0% code

Nothing in `engine/`, `server/` or `web/` mentions lots, surplus, rescue, shelf life or logistics yet. Design docs exist: `docs/research/surplus-rescue-engine.md`, `docs/research/logistics-engine-blueprint.md`.

| Status | Item (all P2 unless marked) |
|---|---|
| Missing | Data model: lots, shelf-life clock per product × temperature, use-pathway map, buyer/processor/food-bank/humanitarian profiles. |
| Missing | Lot intake screen and API. |
| Missing | Net-value ranking (integer money; freight estimate). |
| Missing | Optimiser v1 (open-source solver) with consolidation and fallback destinations. |
| Missing | Offers: instant offer with timer, clock auction with farmer floor, split lots, standing rescue orders. |
| Missing | Logistics v0: rate engine, mode/route selector, consolidation, corridor rules, cold-storage hold, shipment ↔ escrow states, partner connectors on mocks (DCSA schedules + T&T, Maersk, air, container tracking, reefer telemetry), Part C guide, carrier reverse auction. |
| Missing | Rescue feed for buyers, farmer "I have surplus" flow, impact counter, Playwright coverage. |
| Missing | Automatic order-book opening rule per product. |
| **Gap not in PROGRESS** | **No bridge from the Supabase research data to the app.** The exchange uses its own PostgreSQL; the outreach task fills Supabase `farmexc` (trade_flows 175 rows / 35 commodities, use_pathways 137 / 32, food_loss 149 / 18, 75 processors, 45 food banks, 74 humanitarian orgs). The rescue engine needs these as seed data. Recommended: a checked-in, versioned seed export (CSV/JSON under `server/internal/rescue/seed/`, institutional data only) generated from Supabase, with a test that loads it. No runtime dependency on Supabase. |
| **Gap not in PROGRESS** | The Bangladesh potatoes worked example (project file `knowledge/research/worked-example-bangladesh-potatoes.md`) and `humanitarian-and-rescue-buyers.md`, `food-loss-global.md`, `lessons-from-failures.md` are not in `docs/research/`, so the daily build (which reads only the repo) cannot see them. Copy them in and use the Bangladesh case as the Phase 5 acceptance test. |
| Thin data (P2) | Few importers (5) and logistics orgs (1) in Supabase; the ranking needs more commercial-buyer destinations per corridor. Feed back to the outreach task. |

## Automation and data

| Status | Item |
|---|---|
| **Fixed 7 Dec** | "FarmExc daily build" (06:12 and 14:12 Israel) is **disabled** since the 7 Dec upgrade. It needs `galmasada-lab/farmexc` added to the project's repositories, then resuming. Its prompt clones `galmasada-lab/FarmExc` (capital letters) — GitHub resolves that, fine. All dates in PROGRESS.md assume it runs; each day it is off moves every date by a day. |
| **Fixed 7 Dec** | "FarmExc outreach data collection" (4×/day) is **disabled** too. Its prompt reads and writes its notes through the old Projects tool (`claude/outreach-database.md`); in the new project that file is `/mnt/project-files/knowledge/claude/outreach-database.md`. Update the prompt before resuming. |
| Weak (P3) | The "10:00" GitHub report has been posted at ~18:47 Israel on 4, 5 and 6 Dec (GitHub's scheduled runs start hours late), and no 7 Dec report had posted by 17:15 Israel. Content is fine; timing is not 10:00. Option: let the build session post the brief itself as its last step, keeping the Action as a fallback. |
| Works | Supabase `farmexc`: 166 countries (19 pilot), every country has a ministry, 2 countries lack a farmer body, 90.6% of 651 orgs have a website/phone/email, every pilot has production stats. Schema stays locked: RLS on, no policies, no anon/authenticated grants (Supabase lists "RLS enabled, no policy" as info only — intended). `waitlist` and `campaigns` are empty, as expected. |
| Note | The Supabase advisor's warnings (SECURITY DEFINER functions callable by anon, mutable search_path, leaked-password protection off) are all in the `public` schema, i.e. WorldSift, not FarmExc. Out of scope here; worth a look in WorldSift's own work. |

## Not in Phases 1–5 (vision items, P3 backlog for the competitor/backlog thread)

- Farmer opt-in waitlist form on the public site: the decision says farmers join via an opt-in waitlist, and the Supabase `waitlist` table exists, but the site has no form. Cheap to add (simple form → farmexcd → its own table, exported later); suggest pulling into Phase 4 so the site collects sign-ups from day one. **P1 candidate.**
- Market intelligence beyond the seasonality panel (supply outlook, production reports from farmers).
- Agricultural land listings.
- Multilingual AI assistant (needs Gal's AI budget decision, already listed as open).

## Recommended order (for the other threads)

1. ~~P0: re-enable the two scheduled tasks~~ (done 7 Dec).
2. Phase 3 close-out: contract wizard, end-to-end flow test.
3. Phase 4 in this order: packaging (Dockerfiles/compose/Caddy) → real login + rate limits + CSP → market-maker bot + its admin controls → local rehearsal. Add the waitlist form.
4. Hosting decided: Oracle if approved, else the shared existing Hetzner server; update DEPLOYMENT.md accordingly.
5. Phase 5: copy the four research docs into `docs/research/`, add the Supabase → seed export, then follow PROGRESS order with the Bangladesh potatoes case as the end-to-end test.

# FarmExc — Build Progress

Resume rule: read `ARCHITECTURE.md` and this file, then continue from the first unchecked task.

<!-- brief:start -->
**Overall completion:** 62% — Phase 3 of 4 (screens: 2 of 6 done, the trading screen half built)

**Built and verified since yesterday:**
- New "Trade" page: pick any of the 147 contracts and see its live order book and recent trades, updating as they happen
- Order ticket: buy or sell, four order types, and before sending it shows how much margin the order needs and whether the exchange would accept it
- Open orders can be changed or cancelled on the page; fills, positions and account figures update by themselves
- Checked automatically at four screen widths in light and dark mode, for accessibility, and with a real trade on a real running exchange server

**Health:** all tests passing locally (server, website and checks); nothing deployed yet (no server)

**Next 24 hours:** price chart with a seasonal comparison on the trading screen, then the portfolio page (positions, orders, margin, deliveries)

**Estimated finish:** screens 9–11 Dec · ready to go live 12–16 Dec · go-live itself under 15 minutes (DEPLOYMENT.md)
<!-- brief:end -->

## Milestone estimate (re-estimate every run)

Pace assumption: one automated build session per day at 06:12 Israel time, pushed before the 10:00 report, each finishing 1–2 checklist items; large items (server, ledger, risk, terminal) take 2–3 sessions. Completion % weights: Phase 1 = 10%, Phase 2 = 40%, Phase 3 = 30%, Phase 4 = 20%; within a phase, by estimated work (sessions) done versus remaining, not by item count, because the large items come later.

| Milestone | Remaining work | Estimated finish | Depends on |
|---|---|---|---|
| Phase 1 — blueprint | none | Done 30 Nov 2026 | — |
| Phase 2 — backend, matching, clearing | none | Done 3 Dec 2026 | — |
| Phase 3 — terminal and public site | terminal chart (1), portfolio (1–2), admin (1–2), flow suite growing with each screen; ~4–5 sessions, verified by automated visual and flow tests | 9–11 Dec 2026 | — |
| Phase 4 — bot, security, packaging | 4 items left, ~3–5 sessions | 12–16 Dec 2026 (deployment-ready) | — |
| Live on farmexc.com (simulation mode) | DEPLOYMENT.md Part B | Under 15 minutes after Gal runs Part B | Gal: Part A done beforehand (Oracle account + server) |

Confidence: medium for Phase 2, lower beyond. Missed or failed sessions shift every later date by the same number of days.

Re-estimate 5 Dec: the 5 Dec session built the first half of the terminal as planned (order book, trades, order ticket with the exchange's own margin preview, amend/cancel) plus the two server endpoints it needed, so pace is at plan. The remaining terminal work (chart with seasonality) is now one session, so Phase 3 has ~4–5 sessions left. The latest dates moved 1 day earlier (range narrowed); the earliest dates did not move.

Re-estimate 4 Dec: the 4 Dec session finished the public landing item as estimated (one session) and also built the live end-to-end harness (real farmexcd + PostgreSQL behind the site), which the last Phase 3 item reuses. Screens are running at about the planned pace, not the 1.7× of the backend, so Phase 3's remaining items are estimated at plan (~5–7 sessions). The latest dates moved 2 days earlier; the earliest dates did not move.

Re-estimate 3 Dec: the 3 Dec session closed Phase 2 (throughput, estimated 1 session) and built the first Phase 3 item plus the whole screen-verification harness (responsive, accessibility, visual baselines, checker self-tests), which every later screen reuses. Pace held at about 1.7× the original estimates; Phase 3's remaining 5 items are scaled to ~6–9 sessions. Dates moved 2–5 days earlier.

Re-estimate 2 Dec: the 2 Dec session finished the ledger (estimated 1–2 sessions), the whole risk engine (estimated 2–3) and physical settlement (estimated 1), about 5 sessions of planned work; the stress test found a throughput gap that keeps Phase 2 open about one more session. Two fast days in a row, so remaining work is now scaled at about 1.7× the original estimates (was 1.5×); the screens are new territory with visual verification, so their range stays wide. Dates moved 3–5 days earlier.

Re-estimate 1 Dec: the 1 Dec session finished two items estimated at 4–5 sessions (server, market data), so remaining work was re-scaled by the observed pace (about 1.5× the original estimate, not the full 4×, since one fast day is thin evidence and the ledger adds a database dependency). Dates moved 1–2 weeks earlier.

## Blockers needing the owner
- [x] Claude GitHub App access to `galmasada-lab/farmexc` (done 2026-11-30)
- [ ] Oracle Cloud account and server: DEPLOYMENT.md Part A (any time before go-live, ~30 min once)
- [ ] Go-live: DEPLOYMENT.md Part B (GoDaddy DNS + `sudo farmexc-golive`, under 15 min) once Phase 4 is deployment-ready

## Phase 1 — Research, domain model, blueprint
- [x] Asset taxonomy and contract specifications (ARCHITECTURE.md §1)
- [x] Topology, ledger schema, margin model, settlement, market data, surveillance, security (§2–§9)
- [x] Compliance stance: simulation mode by default (D1)

## Phase 2 — Core backend, matching engine, clearing
- [x] Order book: FIFO and pro-rata, Limit/Market/Stop/StopLimit/Iceberg, GTC/DAY/IOC/FOK
- [x] Self-trade prevention, daily price limits, dynamic circuit breaker, halt/resume
- [x] Amend with priority rules, session end (DAY expiry, settlement)
- [x] Write-ahead journal and deterministic replay
- [x] Tests: scenarios, 900k-command randomized invariants and conservation, replay, race detector, throughput
- [x] Journal: fsync batching, SHA-256 hash chain, snapshots, crash and tamper recovery
- [x] Contract registry loaded from ARCHITECTURE.md §1 (ticks, sizes, months, expiry, symbols; test keeps doc and code in sync)
- [x] `farmexcd` server: REST order entry, auth stub, sharded engine goroutines with group commit (ARCHITECTURE.md §3a)
- [x] Market data: WebSocket L1/L2/L3, trade tape, OHLCV aggregation, private order stream (§7)
- [x] Postgres double-entry ledger: schema, append-only triggers, trade posting, reconciliation; persist trade tape and candles
- [x] Risk engine (split 2 Dec into three steps, all done 2 Dec):
  - [x] SPAN-style scenario margin, spread and inter-commodity credits, pre-trade check at the gateway, live account figures
  - [x] Daily close, mark-to-market and daily variation settlement posted to the ledger, margin calls (margin is computed live, not moved to `margin_locked`)
  - [x] Liquidation waterfall (block risk-increasing orders → cancel open orders → IOC liquidation inside the band → default fund layers, paper money)
- [x] Physical settlement: warehouse receipts, escrow state machine, inspection records (spot; futures delivery at expiry deferred, noted in ARCHITECTURE.md §6)
- [x] Concurrency stress test: 10,000+ orders/s through the server end to end (split 2 Dec; done 3 Dec):
  - [x] Harness: 64 HTTP clients against a full farmexcd with ledger, mixed resting and trading flow, ledger reconciled afterwards; runs in CI with a 3,000 orders/s regression floor
  - [x] Reach 10,000 orders/s with trading flow on 2 vCPUs: measured with farmexcd as its own process, 11,400–13,200 orders/s on a dedicated 2-vCPU server (CPU of farmexcd + PostgreSQL per order; clients elsewhere, as in production); Caddy TLS not included (ARCHITECTURE.md §3)

## Phase 3 — Trading terminal and public portal
Verified autonomously, no manual review gate (Gal, 2026-11-30): every screen gets Playwright visual-snapshot baselines, responsive checks at 375, 768, 1280 and 1920 px wide (no horizontal overflow, no overlapping or clipped elements, simulation banner always visible), accessibility checks, and end-to-end user-flow tests; then continue straight into Phase 4.
- [x] Next.js static app, dark mode, simulation banner (with the Playwright harness: every page × 4 widths × 2 themes)
- [x] Public landing: ticker, heatmap, contract directory, onboarding (done 4 Dec)
- [ ] Terminal (split 5 Dec into two steps):
  - [x] `/trade/`: live depth ladder, trade tape, order ticket with margin preview (server `POST /api/v1/orders/preview`), open orders with amend/cancel (`GET /api/v1/orders`), account strip; WebSocket client with resync (done 5 Dec)
  - [ ] Canvas price chart (candles from `ohlcv`) with seasonality overlay
- [ ] Portfolio, orders, positions, margin health, delivery tracker
- [ ] Admin: market-maker controls, contract wizard, breaker overrides, KYC queue, surveillance alerts
- [ ] Playwright (live harness `web/scripts/live-e2e.sh` built 4 Dec; flows grow with each screen): visual snapshots per screen, responsive viewports (375/768/1280/1920), accessibility, end-to-end flows (onboard → view market → place, amend, cancel order → see fill, position and margin)

## Phase 4 — Integration, security, simulation, deployment
- [ ] Market-maker bot with seasonal volatility (orders labelled simulated)
- [ ] Security audit: rate limits, WebSocket auth, injection, CSRF/XSS, audit log
- [x] DEPLOYMENT.md: Oracle Always Free steps, exact GoDaddy DNS records, `deploy/bootstrap.sh` (cloud-init capable), `farmexc-golive` and `farmexc-update` helpers, systemd unit; tested on Ubuntu 24.04 and in CI
- [ ] Dockerfiles, `deploy/docker-compose.yml`, Caddyfile meeting the contract at the end of DEPLOYMENT.md (arm64 + amd64)
- [ ] Rehearse the full go-live locally (compose up, Caddy with a local certificate, /healthz, redirects), then `BUILD_COMPLETE.flag`

## Log
- 2026-12-05: Terminal, first step. Server: `POST /api/v1/orders/preview` runs the pre-trade check without submitting (figures before/after, notional, maximum fee, accept/refuse with the reason; a randomised test shows it agrees with the real check on 600 orders and leaves no state) and `GET /api/v1/orders` lists open orders from the risk engine. Web: `/trade/` with contract picker (`?s=` deep links, unknown contracts explained), headline quote with daily limits and live/reconnecting status, depth ladder (10 levels, size bars, click a price to use it), recent trades, order ticket (buy/sell, limit/market/stop/stop-limit, four time-in-force choices, tick-grid and daily-limit checks, ±tick buttons, live margin preview, plain-English result such as "Filled 3 at 401.00"), open orders with amend (keeps queue priority when only lowering quantity) and cancel, paper-account strip with margin-call warning; signed-out visitors get an "Open paper account" prompt, and onboarding now ends with "Start trading". `lib/stream.ts`: one WebSocket per page, snapshot + sequenced deltas, resubscribe on a gap, reconnect with back-off, drops messages not marked simulated or with non-integer amounts. Tests: 124 unit tests (16 new for stream, ticket and order API); Playwright 95 mocked (an in-browser mock exchange answers REST and the WebSocket) + 5 live, all passing; flows cover place → amend → cancel, a fill with position, tape and last price, invalid input, an insufficient-collateral refusal, stop orders, contract switching, a non-simulated stream ignored, stream drop and recovery. The live suite trades on the trading screen against real farmexcd + PostgreSQL (the test server now passes WebSocket upgrades through like Caddy). Baselines: 12 new, 31 updated on purpose (Trade link in navigation and footer, Start trading button), reviewed by eye. Found and fixed while reviewing: truncated contract and time-in-force labels, account figures overlapping at 375 px, a depth bar reaching the card edge, a low-contrast price over a depth bar, a gap between open orders and trades at desktop width.
- 2026-12-04: Public landing done. Home: price ticker (front month of every product, spot for dates and water; slides with a pause button, stops on hover/focus, does not move with reduced motion) and a heatmap of the 21 products coloured by change from settlement (7 levels, arrows and screen-reader words, not colour alone). `/markets/`: contract directory with group filter, search, specification per product (tick value per contract, daily limit, matching, settlement), front quote, and every listed contract (bid/ask/last/settlement/last trading day; halted marked; columns adapt to width; deep links `/markets/#WHT` open the product). `/start/`: onboarding (name checked with the server's own rule, a test reads it from the Go source; simulation acknowledgement; `POST /api/v1/session`; funded paper account shown; 12-h session kept in localStorage, guarded; sign out; expired/unknown session and server-down handled). `lib/api.ts` refuses any reply not marked `"mode":"simulation"` and any non-integer amount. Tests: 101 unit tests; Playwright 69 (mocked API with fixed data and frozen clock for stable baselines; 19 new baselines, 18 existing ones updated on purpose for the new navigation, all reviewed by eye); new live suite of 4 (`web/scripts/live-e2e.sh`, in CI) runs the site against a real farmexcd + PostgreSQL, places a real simulated trade and sees the heatmap change. Found and fixed while reviewing: screen-reader-only text inside the ticker escaped its scroller and made full-page screenshots 10,000 px wide (the layout check missed it while the strip was moving; a test now checks the stopped strip), two wrapped links overlapping at 375 px, a "-0" heat level. Checker refined (with self-tests): content inside a horizontal scroller that fits the page is allowed, and a sticky header covering scrolled content is not an overlap.
- 2026-12-03: Phase 2 done. The load test now runs the real farmexcd binary as a separate process and reads its CPU time and PostgreSQL's from /proc: 86–106 ms (farmexcd) + 65–71 ms (PostgreSQL) of CPU per 1,000 orders with about half trading, so a dedicated 2-vCPU server handles 11,400–13,200 orders/s (five runs; observed rate with the generator on the same box 6,700–8,000/s; `FARMEXC_LOAD_CAPACITY_MIN=10000` enforces it). Changes: farmexcd defaults to GOGC=300 + 1.5 GiB soft memory limit (~15% less CPU; env overrides respected, tested); the test's four symbols now span both shards (the old mix put three on one). Caddy TLS is not in the figure; Always Free allows 2 more OCPUs if needed. Phase 3 started: `web/` Next.js 15.5 static export with Tailwind 3, bundled fonts, light/dark themes (no flash; boot script tested against the theme logic), sticky header with the simulation banner, phone menu, skip link, home, "How the simulation works", 404; integer-cents money helpers (randomised round-trip test); web product list tested against ARCHITECTURE.md §1 (fails on a deliberate mismatch). Playwright 1.63 + axe: every page at 375/768/1280/1920 px in both themes checks banner on screen (also after scrolling), overflow, elements outside the viewport, clipped text, overlapping controls, WCAG 2.1 AA; checker self-test proves each check catches its defect; 18 visual baselines, reviewed by eye. Found and fixed while reviewing: footer links spread across the page at desktop width, a tight figure at 375 px, a stale test server reused between runs (now never reused), and a 1% screenshot tolerance that let the footer change pass unnoticed (now 0.02%). CI gains a web job (all checks except the pixel comparison). Estimate moved 2–5 days earlier.
- 2026-12-02: Ledger built on PostgreSQL 16 (driver `lib/pq`, no other dependencies): balanced entries, append-only tables and database-maintained balances are enforced by triggers; trades are posted idempotently per shard and trade id (fees, spot escrow); paper money issued from a `sim_funding` account; trade tape persisted, positions view, candles rebuilt from it on start; reconciliation runs on every start and was shown to detect tampering with the triggers disabled. farmexcd now requires the ledger (`FARMEXC_DATABASE_URL` or the `POSTGRES_*` values in /etc/farmexc/env), posts trades after each fsynced batch, and on start replays the journal from the ledger cursor (tested on crash images with snapshots older and newer than the cursor, and through a database outage). Risk engine complete: scenario margin with spread and inter-commodity credits (20,000 random portfolios checked for invariants), pre-trade check with a per-account entry lock (40 concurrent orders cannot overspend), state rebuilt on start equals live state; daily close at 21:00 UTC (missed closes run on start) with futures variation settlement in the ledger and in memory (compared after random trading with closes); margin calls; liquidation waterfall with FarmExc's paper default fund. Stress-test harness built; throughput with trading flow is 5,300–6,400 orders/s on this 2-vCPU sandbox (10,600/s without trades), below the 10,000 target, so that sub-step stays open; the risk engine's single lock was replaced by per-account locks on the way. Physical settlement for spot trades: escrow per trade (T+2), receipts with splitting, inspections, disputes, operator resolution, money and positions moved in one transaction (concurrent accepts move money once), API endpoints with role checks. Found and fixed a market-data bug: a candle that closed mid-batch never streamed its final update (the old test clock hid it; the test now fails 10/12 runs without the fix). CI now runs a postgres:16 service and verifies go.sum against the Go checksum database (passed). Note for Phase 4 packaging: `/etc/farmexc/env` sets `FARMEXC_DATA=/var/lib/farmexc`, while farmexcd treats `FARMEXC_DATA` as the journal directory — the compose file must pass `/var/lib/farmexc/journal` to the container. Estimate moved 3–5 days earlier.
- 2026-12-01: `farmexcd` server built: shards with their own journals (products assigned in a persisted layout, data directory locked), group commit (fsync before any reply), checkpoints, REST v1 with JWT auth stub, every response marked simulation, non-simulation mode refuses to start. Market data built: own RFC 6455 WebSocket (Go module downloads are blocked in the build sandbox, so no third-party library), L1/L2/L3 + tape + candles + private order stream with sequenced snapshot/deltas. Verified: concurrent randomized tests rebuild the book from the streams and match the engine; crash/restart tests; real binary start/stop/restart; Node WebSocket interop; two deliberate bugs injected to confirm the tests catch them. Note for the ledger: Go modules can be fetched from GitHub directly (GOPROXY=direct) but sum.golang.org is blocked here, so CI must cross-check go.sum against the checksum database; PostgreSQL 16 is available locally for tests. Estimate moved 1–2 weeks earlier.
- 2026-11-30 (4): Gal removed the manual screen-review gate: Phase 3 is verified by Playwright visual snapshots, responsive viewports, accessibility and flow tests, then straight into Phase 4. DEPLOYMENT.md + deploy/bootstrap.sh + farmexc-golive/farmexc-update written; current DNS found at GoDaddy (parking A records); bootstrap tested twice on Ubuntu 24.04 (found and fixed: missing ssh-keygen package, duplicated firewall rules on re-run); CI now checks the scripts. Estimates: screens about 4 days earlier (no review wait), deployment-ready 4–10 Jan.
- 2026-11-30 (3): Contract registry: 21 products, 147 listed contracts at a 12-month horizon, tick/notional math in integer cents, expiry rule, symbol parse/format, engine specs; test cross-checks ARCHITECTURE.md (verified it fails on a deliberate mismatch). Completion method changed to work-weighted (item count overstated progress). Phase 2 estimate tightened by a day.
- 2026-11-30 (2): Daily report moved to 10:00 Israel time; build session moved to 06:12; milestone estimate added. Journal hardening done: SHA-256 hash chain, group-commit fsync, torn-tail repair, checksummed atomic snapshots, recovery = snapshot + tail; snapshot/restore proven equivalent by driving live and restored engines with the same 120k commands. Estimate unchanged.
- 2026-11-30: Blueprint written. Engine core built and verified (11 scenario tests, randomized invariants over 900k commands, deterministic replay, race-clean). Throughput 134k commands/s, p50 0.35 µs.

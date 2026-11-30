# FarmExc — Build Progress

Resume rule: read `ARCHITECTURE.md` and this file, then continue from the first unchecked task.

<!-- brief:start -->
**Overall completion:** 22% — Phase 2 of 4

**Built and verified so far:**
- System blueprint: 21 contracts specified (grains, softs, livestock, dairy, fertiliser, water, freight)
- Matching engine core: all order types, two matching methods, price limits and circuit breakers
- Crash-safe, tamper-proof order log: any edited or deleted record is detected; restart from a saved snapshot
- All 21 products set up as 147 tradable contracts (spot plus futures months), each test-traded
- Go-live guide and server setup scripts ready (free Oracle server, exact GoDaddy settings, tested)
- Speed: ~134,000 orders/second, ~147,000 with every order written to disk (target was 10,000)

**Health:** all engine tests passing; nothing deployed yet (no server)

**Next:** order entry server with live price feed, then margin and paper-money accounts

**Estimated finish:** backend 10–13 Dec · screens 26 Dec–1 Jan · ready to go live 4–10 Jan · go-live itself under 15 minutes (DEPLOYMENT.md)
<!-- brief:end -->

## Milestone estimate (re-estimate every run)

Pace assumption: one automated build session per day at 06:12 Israel time, pushed before the 10:00 report, each finishing 1–2 checklist items; large items (server, ledger, risk, terminal) take 2–3 sessions. Completion % weights: Phase 1 = 10%, Phase 2 = 40%, Phase 3 = 30%, Phase 4 = 20%; within a phase, by estimated work (sessions) done versus remaining, not by item count, because the large items come later.

| Milestone | Remaining work | Estimated finish | Depends on |
|---|---|---|---|
| Phase 1 — blueprint | none | Done 30 Nov 2026 | — |
| Phase 2 — backend, matching, clearing | 6 items, ~9–12 sessions | 10–13 Dec 2026 | — |
| Phase 3 — terminal and public site | 6 items, ~12–17 sessions, verified by automated visual and flow tests | 26 Dec 2026 – 1 Jan 2027 | — |
| Phase 4 — bot, security, packaging | 4 items left, ~6–8 sessions | 4–10 Jan 2027 (deployment-ready) | — |
| Live on farmexc.com (simulation mode) | DEPLOYMENT.md Part B | Under 15 minutes after Gal runs Part B | Gal: Part A done beforehand (Oracle account + server) |

Confidence: medium for Phase 2, lower beyond. Missed or failed sessions shift every later date by the same number of days.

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
- [ ] `farmexcd` server: REST order entry, auth stub, per-instrument goroutines
- [ ] Market data: WebSocket L1/L2/L3, trade tape, OHLCV aggregation
- [ ] Postgres double-entry ledger: schema, append-only triggers, trade posting, reconciliation
- [ ] Risk engine: SPAN-style scenario margin, pre-trade check, MTM, liquidation waterfall
- [ ] Physical settlement: warehouse receipts, escrow state machine, inspection records
- [ ] Concurrency stress test: 10,000+ orders/s through the server end to end

## Phase 3 — Trading terminal and public portal
Verified autonomously, no manual review gate (Gal, 2026-11-30): every screen gets Playwright visual-snapshot baselines, responsive checks at 375, 768, 1280 and 1920 px wide (no horizontal overflow, no overlapping or clipped elements, simulation banner always visible), accessibility checks, and end-to-end user-flow tests; then continue straight into Phase 4.
- [ ] Next.js static app, dark mode, simulation banner
- [ ] Public landing: ticker, heatmap, contract directory, onboarding
- [ ] Terminal: Canvas charts with seasonality overlay, depth ladder, tape, order ticket with margin preview
- [ ] Portfolio, orders, positions, margin health, delivery tracker
- [ ] Admin: market-maker controls, contract wizard, breaker overrides, KYC queue, surveillance alerts
- [ ] Playwright: visual snapshots per screen, responsive viewports (375/768/1280/1920), accessibility, end-to-end flows (onboard → view market → place, amend, cancel order → see fill, position and margin)

## Phase 4 — Integration, security, simulation, deployment
- [ ] Market-maker bot with seasonal volatility (orders labelled simulated)
- [ ] Security audit: rate limits, WebSocket auth, injection, CSRF/XSS, audit log
- [x] DEPLOYMENT.md: Oracle Always Free steps, exact GoDaddy DNS records, `deploy/bootstrap.sh` (cloud-init capable), `farmexc-golive` and `farmexc-update` helpers, systemd unit; tested on Ubuntu 24.04 and in CI
- [ ] Dockerfiles, `deploy/docker-compose.yml`, Caddyfile meeting the contract at the end of DEPLOYMENT.md (arm64 + amd64)
- [ ] Rehearse the full go-live locally (compose up, Caddy with a local certificate, /healthz, redirects), then `BUILD_COMPLETE.flag`

## Log
- 2026-11-30 (4): Gal removed the manual screen-review gate: Phase 3 is verified by Playwright visual snapshots, responsive viewports, accessibility and flow tests, then straight into Phase 4. DEPLOYMENT.md + deploy/bootstrap.sh + farmexc-golive/farmexc-update written; current DNS found at GoDaddy (parking A records); bootstrap tested twice on Ubuntu 24.04 (found and fixed: missing ssh-keygen package, duplicated firewall rules on re-run); CI now checks the scripts. Estimates: screens about 4 days earlier (no review wait), deployment-ready 4–10 Jan.
- 2026-11-30 (3): Contract registry: 21 products, 147 listed contracts at a 12-month horizon, tick/notional math in integer cents, expiry rule, symbol parse/format, engine specs; test cross-checks ARCHITECTURE.md (verified it fails on a deliberate mismatch). Completion method changed to work-weighted (item count overstated progress). Phase 2 estimate tightened by a day.
- 2026-11-30 (2): Daily report moved to 10:00 Israel time; build session moved to 06:12; milestone estimate added. Journal hardening done: SHA-256 hash chain, group-commit fsync, torn-tail repair, checksummed atomic snapshots, recovery = snapshot + tail; snapshot/restore proven equivalent by driving live and restored engines with the same 120k commands. Estimate unchanged.
- 2026-11-30: Blueprint written. Engine core built and verified (11 scenario tests, randomized invariants over 900k commands, deterministic replay, race-clean). Throughput 134k commands/s, p50 0.35 µs.

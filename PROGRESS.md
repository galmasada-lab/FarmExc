# FarmExc — Build Progress

Resume rule: read `ARCHITECTURE.md` and this file, then continue from the first unchecked task.

<!-- brief:start -->
**Overall completion:** 20% — Phase 2 of 4

**Built and verified so far:**
- System blueprint: 21 contracts specified (grains, softs, livestock, dairy, fertiliser, water, freight)
- Matching engine core: all order types, two matching methods, price limits and circuit breakers
- Crash-safe, tamper-proof order log: any edited or deleted record is detected; restart from a saved snapshot
- All 21 products set up as 147 tradable contracts (spot plus futures months), each test-traded
- Speed: ~134,000 orders/second, ~147,000 with every order written to disk (target was 10,000)

**Health:** all engine tests passing; nothing deployed yet (no server)

**Next:** order entry server with live price feed, then margin and paper-money accounts

**Estimated finish:** backend 10–13 Dec · screens 30 Dec–6 Jan · ready to go live 12–20 Jan (live 1–2 days after server and domain are set up)
<!-- brief:end -->

## Milestone estimate (re-estimate every run)

Pace assumption: one automated build session per day at 06:12 Israel time, pushed before the 10:00 report, each finishing 1–2 checklist items; large items (server, ledger, risk, terminal) take 2–3 sessions. Completion % weights: Phase 1 = 10%, Phase 2 = 40%, Phase 3 = 30%, Phase 4 = 20%; within a phase, by estimated work (sessions) done versus remaining, not by item count, because the large items come later.

| Milestone | Remaining work | Estimated finish | Depends on |
|---|---|---|---|
| Phase 1 — blueprint | none | Done 30 Nov 2026 | — |
| Phase 2 — backend, matching, clearing | 6 items, ~9–12 sessions | 10–13 Dec 2026 | — |
| Phase 3 — terminal and public site | 6 items, ~12–18 sessions | 30 Dec 2026 – 6 Jan 2027 | Gal's screen review (each day of waiting adds about a day) |
| Phase 4 — bot, security, packaging | 4 items, ~6–9 sessions | 12–20 Jan 2027 (deployment-ready) | — |
| Live on farmexc.com (simulation mode) | deploy + checks, 1–2 sessions | 1–2 days after the server and DNS exist | Gal: Oracle Cloud account, DNS at the registrar |

Confidence: medium for Phase 2, lower beyond. Missed or failed sessions shift every later date by the same number of days.

## Blockers needing the owner
- [x] Claude GitHub App access to `galmasada-lab/farmexc` (done 2026-11-30)
- [ ] Oracle Cloud Always Free account (or another server) for hosting — phase 4
- [ ] DNS for farmexc.com pointed at the server — phase 4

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
- [ ] Next.js static app, dark mode, simulation banner
- [ ] Public landing: ticker, heatmap, contract directory, onboarding
- [ ] Terminal: Canvas charts with seasonality overlay, depth ladder, tape, order ticket with margin preview
- [ ] Portfolio, orders, positions, margin health, delivery tracker
- [ ] Admin: market-maker controls, contract wizard, breaker overrides, KYC queue, surveillance alerts
- [ ] Playwright end-to-end tests

## Phase 4 — Integration, security, simulation, deployment
- [ ] Market-maker bot with seasonal volatility (orders labelled simulated)
- [ ] Security audit: rate limits, WebSocket auth, injection, CSRF/XSS, audit log
- [ ] Dockerfiles, docker-compose.yml, Caddyfile, systemd units
- [ ] Deploy to server, health checks, then `BUILD_COMPLETE.flag`

## Log
- 2026-11-30 (3): Contract registry: 21 products, 147 listed contracts at a 12-month horizon, tick/notional math in integer cents, expiry rule, symbol parse/format, engine specs; test cross-checks ARCHITECTURE.md (verified it fails on a deliberate mismatch). Completion method changed to work-weighted (item count overstated progress). Phase 2 estimate tightened by a day.
- 2026-11-30 (2): Daily report moved to 10:00 Israel time; build session moved to 06:12; milestone estimate added. Journal hardening done: SHA-256 hash chain, group-commit fsync, torn-tail repair, checksummed atomic snapshots, recovery = snapshot + tail; snapshot/restore proven equivalent by driving live and restored engines with the same 120k commands. Estimate unchanged.
- 2026-11-30: Blueprint written. Engine core built and verified (11 scenario tests, randomized invariants over 900k commands, deterministic replay, race-clean). Throughput 134k commands/s, p50 0.35 µs.

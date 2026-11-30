# FarmExc — Build Progress

Resume rule: read `ARCHITECTURE.md` and this file, then continue from the first unchecked task.

<!-- brief:start -->
**Overall completion:** 15% — Phase 2 of 4 started

**Built and verified so far:**
- System blueprint: 21 contracts specified (grains, softs, livestock, dairy, fertiliser, water, freight)
- Matching engine core: all order types, two matching methods, price limits and circuit breakers
- 900,000 random test orders with zero errors; crash-replay reproduces history exactly
- Speed: ~134,000 orders/second with full checks (target was 10,000)

**Health:** all engine tests passing; nothing deployed yet (no server)

**Next:** order entry server with live price feed, then margin and paper-money accounts
<!-- brief:end -->

## Blockers needing the owner
- [ ] Give the Claude GitHub App access to `galmasada-lab/farmexc` (pushes are refused until then)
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
- [ ] Journal: fsync batching, SHA-256 hash chain, snapshots
- [ ] Contract registry loaded from ARCHITECTURE.md §1 (ticks, sizes, months)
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
- 2026-11-30: Blueprint written. Engine core built and verified (11 scenario tests, randomized invariants over 900k commands, deterministic replay, race-clean). Throughput 134k commands/s, p50 0.35 µs.

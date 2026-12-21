# FarmExc — System Architecture

Status: Phase 1 blueprint, v1.0 (2026-11-30). Source of truth for schemas, contracts and topology.
Companion docs: `PROGRESS.md` (task state), FarmExc Global Master Platform Blueprint (business design).

## 0. Decisions on record

| # | Decision | Why |
|---|----------|-----|
| D1 | **Simulation mode by default.** All balances are paper money; every price, page and API response carries `"mode":"simulation"` and the site shows a "Simulated market" banner. Market-maker bot orders are tagged `account=mm-sim-*`. | Running real-money futures, margin and clearing requires licences (e.g. CFTC DCM + DCO in the US, MiFID/EMIR in the EU, Israel Securities Authority). Showing simulated flow as real trading would mislead users. The real-money switch is a config flag that stays off until licensed partners are in place. |
| D2 | Matching engine, risk and ledger posting run in **one Go process** (`farmexcd`), single-threaded per instrument shard. | Determinism and event-sourced replay are simplest with one sequencer; Go gives sub-microsecond matching on 2 vCPUs with one static binary and low memory. |
| D3 | **Integers everywhere.** Prices are integer ticks, quantities integer lots, money integer minor units (cents). No floats in matching, margin or ledger. | Exactness; reproducible replay. |
| D4 | **Event sourcing.** Every inbound command is sequenced and appended to a write-ahead journal before it is applied. State = replay(journal) from last snapshot. | Crash recovery, audit, deterministic tests. |
| D5 | **PostgreSQL 16** (tuned for 2 GB shared memory) is the system of record for ledger, accounts, KYC and history. No Redis: hot state lives in the engine's memory. | One fewer moving part; fits the free-tier footprint. |
| D6 | Frontend: **Next.js static export + TypeScript + Tailwind**, served by **Caddy** (automatic Let's Encrypt). Charts and depth ladder are custom Canvas code, no paid widgets. | No Node server process in production; lowest memory. |
| D7 | Hosting target (revised 5 Dec 2026): **Hetzner Cloud, one shared Ubuntu 24.04 server, 4–8 GB RAM (~€5–8/month), Gal's existing account**, after Oracle refused the sign-up. Originally: **Oracle Cloud Always Free, Ampere A1** (2 OCPU / 12 GB: the whole Always Free Ampere allowance after Oracle halved it in 2026), Ubuntu 24.04, Docker Compose, systemd for restart. $0/month. | Only major free tier with this much RAM. Needs an account created by the owner (credential blocker). |
| D8 | All contracts are **metric tonnes, USD**, globally standard. Other currencies settle via FX conversion with haircuts. | Global, farmer-readable units; differentiates from bushel/pound legacy contracts. |
| D9 | Market data is **self-produced** (our own trades and book) plus free public references (USDA, FAO, World Bank pink sheet) for context. No paid feeds. | Zero cost mandate. |
| D10 | **Revenue-ready, not revenue-built (6 Dec 2026).** Monetisation is post-launch (see `docs/research/revenue-streams.md` and the "Post-launch" section of PROGRESS.md) and adds no work to Phases 1–4. While building, do not close these doors: keep every account typed (farmer, buyer/trader, institution, broker) with a plan/tier field defaulting to free; record usage and fees per account in integer minor units; keep trade, price and production data queryable for aggregated, anonymised exports (never personal data); keep fees configurable per product and per account (default as today). Farmers' first year is free (owner's decision). | Gal wants revenue switchable at launch without rebuilding. Doing these now costs little; retrofitting account types, tiers and data exports later is expensive. Real-money items stay off under D1. |
| D11 | **No Harvest Wasted — surplus rescue engine is core (6 Dec 2026).** FarmExc's central use case is rescuing surplus produce in every product and every country: each lot gets a shelf-life clock and is routed to the best net-value destination (commercial buyer elsewhere → processor via the use-pathway map → humanitarian buyer → food bank → feed/compost). Design: `docs/research/surplus-rescue-engine.md`. Logistics is built on partners (live freight quotes, consolidation, corridor rules, booking/tracking) — no own fleet. All products are listed for data, surplus matching and spot deals from day one; a product's continuous order book (futures/spot book) opens automatically only once it has enough active participants, so no thin books are shown as live markets. Simulation mode (D1) applies until licensed partners handle real money. | Owner's decision: rescuing produce that would be dumped is the platform's killer use case and needs breadth across products and countries; lessons from failed exchanges show thin order books kill credibility, so breadth lives in matching and books open on liquidity. |

## 1. Asset taxonomy and contract specifications

FarmExc design values, modelled on exchange conventions; to be reviewed by a commodity specialist before any real-money launch.

| Symbol | Product | Size | Quote | Tick (value) | Daily limit (expandable 50%) | Match | Settlement |
|---|---|---|---|---|---|---|---|
| FX-WHT | Milling wheat | 50 t | USD/t | 0.25 ($12.50) | ±25 | FIFO | Physical, warehouse receipt |
| FX-CRN | Yellow corn | 50 t | USD/t | 0.25 ($12.50) | ±20 | FIFO | Physical, warehouse receipt |
| FX-SOY | Soybeans | 50 t | USD/t | 0.25 ($12.50) | ±40 | FIFO | Physical, warehouse receipt |
| FX-RCE | Rough rice | 20 t | USD/t | 0.50 ($10) | ±30 | FIFO | Physical, warehouse receipt |
| FX-BRL | Feed barley | 50 t | USD/t | 0.25 ($12.50) | ±20 | FIFO | Physical, warehouse receipt |
| FX-CNL | Canola / rapeseed | 20 t | USD/t | 0.10 ($2) | ±45 | FIFO | Physical, warehouse receipt |
| FX-KCA | Arabica coffee (green) | 10 t | USD/t | 1.00 ($10) | ±800 | Pro-rata | Physical, certified warehouse |
| FX-CCO | Cocoa beans | 10 t | USD/t | 1.00 ($10) | ±1,000 | Pro-rata | Physical, certified warehouse |
| FX-SGR | Raw sugar | 50 t | USD/t | 0.10 ($5) | ±40 | Pro-rata | Physical, FOB port |
| FX-CTN | Cotton lint | 20 t | USD/t | 0.50 ($10) | ±100 | FIFO | Physical, certified warehouse |
| FX-OLV | Extra virgin olive oil | 10 t | USD/t | 5.00 ($50) | ±600 | FIFO | Physical, bonded tank |
| FX-DTE | Medjool dates | 5 t | USD/t | 10.00 ($50) | ±800 | FIFO | Spot only, cold store receipt |
| FX-OJC | Frozen concentrated orange juice | 5 t | USD/t | 5.00 ($25) | ±400 | FIFO | Physical, cold store |
| FX-LCT | Live cattle | 20 t live weight | USD/t | 1.00 ($20) | ±150 | FIFO | Physical, approved yards |
| FX-FCT | Feeder cattle | 20 t live weight | USD/t | 1.00 ($20) | ±200 | FIFO | Cash vs FarmExc feeder index |
| FX-LHG | Lean hogs | 20 t carcass | USD/t | 1.00 ($20) | ±150 | FIFO | Cash vs FarmExc hog index |
| FX-MLK | Raw milk (3.5% fat) | 100 t | USD/t | 0.50 ($50) | ±60 | FIFO | Cash vs FarmExc milk index |
| FX-URE | Granular urea | 100 t | USD/t | 0.50 ($50) | ±60 | FIFO | Cash vs FarmExc urea index |
| FX-POT | Potash (MOP) | 100 t | USD/t | 0.50 ($50) | ±50 | FIFO | Cash vs FarmExc potash index |
| FX-H2O | Water entitlement | 10 ML | USD/ML | 1.00 ($10) | ±100 | FIFO | Spot transfer, jurisdiction-specific registry |
| FX-RFR | Reefer freight (40 ft, route index) | 1 FEU | USD/FEU | 5.00 ($5) | ±500 | FIFO | Cash vs FarmExc route index |

Contract months: grains Mar/May/Jul/Sep/Dec; softs Mar/May/Jul/Sep/Dec; livestock even months; inputs and freight monthly. Spot (`-SPOT`) instruments exist for every product with T+2 physical settlement via escrow.

Implementation (`engine/contracts/`): symbols `FX-<code>-<month letter><yy>` (e.g. `FX-WHT-Z26`) and `FX-<code>-SPOT`; months listed 12 months ahead; last trading day = the trading day before the 15th of the contract month (holidays and hours: §1a); engine prices are ticks, money is integer cents; per contract the dynamic circuit-breaker band is a quarter of the daily limit and market-order protection a tenth. A test reads this table and fails if code and document disagree.

Options (phase 3): European options on futures, Black-76 valuation, premium-style, strikes every 2% of price.

## 1a. Exchange rules (`engine/contracts/rules.go`, `server/internal/session/settle.go`, 21 Dec 2026)

FarmExc design values modelled on exchange practice, simulation only (D1); to be reviewed by a commodity specialist before any real-money launch.

- **Settlement price hierarchy** (published with the settlement table; each row shows the rule used): (1) VWAP of the session's trades when ≥ 5 contracts traded; (2) midpoint of best bid and offer at the close when both exist and are no wider than the dynamic band; (3) VWAP of a thinner session; (4) futures months with no price: prior settlement moved by the product's most active month settled by (1) or (2); (5) prior settlement. Rounded to the tick and kept inside the daily limit. Replaces "last trade", which one small order could set.
- **Daily limits follow the settlement**: the table's fixed limit applies on the listing day; from the first settlement the limit is a per-product percentage of the settlement (`limitBps`, the table limit divided by the opening reference, e.g. wheat 11%), expanded to 150% the day after a contract settles at its limit. Dynamic band = ¼ of the limit, market-order protection = 1/10. The `EndSession` command carries the next limits, so they are journalled and replayed.
- **Calendar**: exchange holidays are New Year's Day, Good Friday, Christmas Day and Boxing Day (weekend dates observed on the nearest weekday). Last trading day = the trading day before the 15th of the contract month; futures stop at 12:00 UTC that day and orders on expired contracts are refused.
- **Trading hours** (UTC, Monday–Friday on trading days): grains 01:00–19:20, softs 07:00–18:30, livestock 13:30–18:05, inputs and freight 06:00–19:00; the daily close (21:00) comes after every session. Orders and amendments outside hours are refused and the market maker stops quoting; cancels always work. `FARMEXC_TRADING_HOURS=off` only for tests and rehearsals.
- **Position limits** (contracts, net, per account): grains 600 spot month / 2,000 single month / 3,000 all months; softs and livestock 300 / 1,000 / 1,500; inputs 200 / 600 / 1,000. The spot market and a futures month inside its delivery month use the spot-month limit. The pre-trade check counts the position plus every open order on the same side; reducing orders always pass. FarmExc's own market maker (`mm-sim-*`) is exempt.
- **Large-trader reports**: a position of ≥ 50 contracts (grains) or ≥ 25 (others), in one contract or across a product's months, raises a `large_trader` surveillance alert for the operator.
- **Opening reference**: a new listing opens at the latest official world benchmark where one prices the same product (World Bank Pink Sheet via `marketintel`: wheat, maize, soybeans, barley, arabica, cocoa, sugar, cotton, urea, potash), else at the simulated value in `refdata`. A benchmark more than 3× away from the simulated value is ignored as a data error.
- **Spot refund**: when a spot delivery is refunded, the buyer (not at fault) gets their exchange trading fee back with the goods money; the seller's fee stays charged.

## 2. Topology

```
 browser ──HTTPS/WSS──► Caddy (TLS, static site, rate limits)
                           │
                           ▼
                  farmexcd (Go, one process)
   ┌────────────────────────────────────────────────────────┐
   │ API gateway (REST + WebSocket, auth, validation)        │
   │        │ commands                                       │
   │        ▼                                                │
   │ Sequencer ──► Journal (append-only file, fsync batch)    │
   │        │                                                │
   │        ▼                                                │
   │ Matching engine (one goroutine per instrument shard)     │
   │        │ events                                         │
   │   ┌────┴─────────────┬───────────────┬────────────────┐  │
   │   ▼                  ▼               ▼                ▼  │
   │ Risk & margin   Ledger writer   Market data       Surveillance
   │ (pre-trade,     (batched to     (L1/L2/L3 deltas, (wash trade,
   │  MTM, liquid.)   Postgres)       OHLCV, tape)      spoofing)
   └────────────────────────────────────────────────────────┘
                           │
                           ▼
                  PostgreSQL 16 (ledger, accounts, KYC, history)
   mm-bot (Go, separate container): simulated liquidity, labelled
```

Memory budget (12 GB): Postgres 3 GB, farmexcd 2 GB, Caddy 100 MB, bot 200 MB, OS/headroom remainder.

## 3. Matching engine (`engine/`)

- Book per instrument: price ladder per side kept as a sorted slice (best at the end), each level a doubly linked FIFO queue for O(1) cancel.
- Algorithms per instrument: **price-time FIFO** or **pro-rata** (allocation by visible size, floor, leftovers in time order).
- Order types: Limit, Market (converted to a protected limit: reference ± protection band), Stop (to market), Stop-Limit, Iceberg (display size; refill goes to the back of the queue).
- Time in force: GTC, DAY (cancelled at session end), IOC, FOK (all-or-nothing pre-check, never partially fills).
- Self-trade prevention: an incoming order never trades with its own account's resting orders; the incoming remainder is cancelled.
- Price limits: limit prices outside settlement ± daily limit are rejected; market orders are capped at the limit.
- Dynamic circuit breaker: an aggressive order may not trade more than `DynamicBand` ticks from the reference price; if it would, matching stops, the instrument halts, and the remainder is cancelled. Resume is an explicit command.
- Amend: quantity reduction keeps queue priority; price change or size increase re-enters with new priority.
- Determinism: engine assigns order and trade IDs; replaying the journal reproduces the exact event stream (tested).

Journal and recovery (`engine/journal/`):
- `journal.log`: one JSON record per command, `{"h": sha256(prev_h || command), "c": command}`. Editing, deleting or reordering any record breaks the chain and recovery refuses to start (`ErrTampered`).
- Group commit: records are buffered and fsynced every `SyncEvery` records; the server calls `Sync()` before acknowledging a batch to clients, so an acknowledged order is never lost.
- A record cut off by a crash (no trailing newline) is detected and dropped; the file is truncated and appending continues.
- `snapshot.json`: full engine state (queue priority, hidden iceberg quantity, pending stops, ID counters) with its own SHA-256 checksum and the journal chain hash at its sequence; written atomically (temp file, fsync, rename, directory fsync). Recovery = load snapshot, verify it belongs to this journal, replay only later records.
- Measured: 147,000 journalled commands/s with fsync every 1,000 records.

Commands: `AddInstrument, NewOrder, Cancel, Replace, Halt, Resume, EndSession`.
Events: `Accepted, Rejected, Trade, Cancelled, Amended, Triggered, Halted, Resumed, SessionEnded`.

Targets: internal match < 1 ms p99 (expect < 10 µs), ≥ 10,000 orders/s sustained on 2 vCPUs (expect > 500,000/s in-engine).

End-to-end measurement (`cmd/farmexcd` TestEndToEndThroughput, 2 Dec 2026, 2 vCPUs shared by farmexcd, PostgreSQL and the 64-client HTTP load generator): about 10,600 orders/s when orders do not trade; 5,300–6,400 orders/s when about half the orders trade (each trade journalled, risk-checked, streamed and posted to the ledger), p50 latency 9–11 ms, p99 27–37 ms. Profiles show the box saturated by PostgreSQL ledger posting (~0.5 core), the load generator, HTTP handling and the journal fsync in each shard's loop. Not yet at target for trading flow. An experiment with journal fsync switched off reached 8,800 orders/s, so pipelining fsync alone cannot close the gap on this box: CPU is the limit. Candidates: lighter order entry over the WebSocket (no per-order HTTP request), pipelining the shard loop (apply the next batch while the previous fsync runs), cheaper ledger posting (a statement-level balance check was tried and did not help), and measuring with the load generator on a separate machine, as production traffic would be.

Re-measured 3 Dec 2026 with the server as its own process (the real binary) so its CPU can be separated from the load generator's: farmexcd 86–106 ms and PostgreSQL 65–71 ms of CPU per 1,000 orders with about half the orders trading, which is **11,400–13,200 orders/s on a dedicated 2-vCPU server** whose clients are elsewhere (five runs; the observed rate with the generator on the same 2 vCPUs stays 6,700–8,000/s). Two changes got there: farmexcd now defaults to `GOGC=300` with a 1.5 GiB soft memory limit (the live heap is tens of MB; about 15% less CPU per order), and the load test spreads its four symbols over both shards (WHT, CRN, SOY, RCE; the old mix put three of four on shard 0). `FARMEXC_LOAD_CAPACITY_MIN=10000` makes the test enforce this. Not included: TLS termination in Caddy, which adds CPU in production; the Always Free allowance has no spare OCPUs since Oracle halved it to 2 OCPU / 12 GB in 2026, so a busy server would need a paid upgrade (owner decision).

## 3a. Server (`server/`, binary `farmexcd`)

- **Shards:** `FARMEXC_SHARDS` engine goroutines (default 2 = vCPUs), each with its own journal directory `shard-NN/` (journal + snapshot). Products, not contracts, are assigned to shards so a product's months (and later its calendar spreads) share one sequencer. The assignment is persisted in `layout.json` (new products go to the least-loaded shard; existing ones never move) and the shard count is fixed for a data directory. A `LOCK` file (flock) stops two servers using the same directory.
- **Group commit:** a shard drains every waiting request (up to 512), journals and applies each write, fsyncs once, then answers; reads run after the fsync so nobody sees unacknowledged state. A journal write or fsync failure stops writes on that shard (reads continue) until restart recovers from the durable journal.
- **Checkpoints:** snapshot every 50,000 commands and on clean shutdown (SIGTERM), so restarts replay only the tail.
- **Listing:** on start every contract in the registry (12-month horizon) that a shard lacks is added with a simulated opening settlement price (`server/internal/refdata`, cents per unit, not live data).
- **Sessions:** `POST /api/v1/session {account, password, create}` (password rules in §9) returns an HS256 JWT (12 h, `FARMEXC_JWT_SECRET` ≥ 32 bytes) with `role` trader/mm/admin and `mode:simulation`; the header is fixed, so `alg:none` and swapped claims are rejected. `mm-sim-*` names are reserved for the simulated market maker.
- **REST v1** (every response `{"mode":"simulation","data"|"error"}` plus header `X-FarmExc-Mode: simulation`; prices are integer cents per unit and must be on the tick grid; floats and unknown fields are rejected; body ≤ 8 KB):

| Method | Path | Auth | Purpose |
|---|---|---|---|
| GET | `/healthz` | — | 200 when every shard answers, the ledger database answers and ledger posting is not failing |
| POST | `/api/v1/session` | — | open a paper-money session (first session funds the account once with $1,000,000 paper money) |
| GET | `/api/v1/account` | Bearer | paper balances, equity, maintenance and initial margin, spot reserve, available, positions with mark and unrealised P&L (cents) |
| GET | `/api/v1/instruments` | — | contracts with status, last, settlement, best bid/ask |
| GET | `/api/v1/instruments/{symbol}/book?depth=N` | — | aggregated depth (1–100 levels) |
| GET | `/api/v1/instruments/{symbol}/trades?limit=N` | — | recent trades (§7) |
| GET | `/api/v1/instruments/{symbol}/candles?interval=1m` | — | OHLCV bars (§7) |
| GET | `/api/v1/stream` | token via `auth` op | WebSocket market data and private order events (§7) |
| POST | `/api/v1/orders` | Bearer | `{symbol, side, type, tif, priceCents, stopPriceCents, qty, display}` |
| POST | `/api/v1/orders/preview` | Bearer | same body; nothing is submitted: account figures before and after the order (`initialMarginCents`, `availableCents`, …), `notionalCents`, `maxFeeCents`, and whether the pre-trade check would accept it now (`accepted`, `reason`); advisory, the check runs again on submit |
| GET | `/api/v1/orders` | Bearer | the caller's open orders `{symbol, orderId, side, type, priceCents, qty, filledQty}` from the risk engine's state |
| GET | `/api/v1/fills?symbol=&limit=&before=` | Bearer | the caller's own trades from the ledger, newest first (1–500 per page, default 100): `{fills:[{id, timeMs, symbol, side, liquidity (taker/maker), priceCents, qty, notionalCents, feeCents}], next}`; `next` is the `before` cursor of the following page; the fee is what the ledger charged; counterparties are never shown |
| PATCH | `/api/v1/orders/{symbol}/{id}` | Bearer | amend `{priceCents, qty}` |
| DELETE | `/api/v1/orders/{symbol}/{id}` | Bearer | cancel |

  Participant profile and compliance endpoints (§8): `GET/PUT /api/v1/profile`; admin: `GET /api/v1/admin/kyc`, `POST /api/v1/admin/kyc/{account}/decide`, `GET /api/v1/admin/alerts`, `POST /api/v1/admin/alerts/{id}/review`.

  Operator endpoints (admin token; `server/internal/api/admin.go`): `POST /api/v1/admin/instruments/{symbol}/halt {reason}` (3–120 characters, recorded in the journal as `operator <name>: <reason>`) and `…/resume` (circuit-breaker overrides; both are engine commands, so they are journalled and survive restarts, and each is logged as a warning); `GET /api/v1/admin/escrows?state=` (every delivery, oldest deadline first, at most 500), plus the receipt, inspection and dispute endpoints of §6.
- **Operator tokens:** `farmexcd admin-token [name]` prints a 12-hour admin JWT signed with `FARMEXC_JWT_SECRET` instead of starting the server; on the server `sudo farmexc-admin-token` runs it inside the container. Only someone with a shell on the server can mint one, and no operator password exists to leak; the site's `/admin/` page (operator desk) keeps the pasted token in `sessionStorage` for that tab only. No web operator login exists (see §9, Operators).

  Order replies list only the caller's events (taker or maker side of each trade); counterparties are never disclosed. A rejection answers 422. Order IDs are unique per shard; an order is addressed by symbol + ID.
- **Config:** `FARMEXC_MODE` (anything but `simulation` refuses to start), `FARMEXC_LISTEN` (`:8080`), `FARMEXC_DATA` (`/var/lib/farmexc/journal`), `FARMEXC_SHARDS`, `FARMEXC_HORIZON`, `FARMEXC_JWT_SECRET`, `FARMEXC_SESSION_CLOSE` (`21:00` UTC), `FARMEXC_DATABASE_URL` (or `POSTGRES_HOST` [`postgres`], `POSTGRES_PORT` [5432], `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` as in `/etc/farmexc/env`); the server refuses to start without a ledger database.
- **Start-up order:** open the ledger (schema applied idempotently) → recover shards → post any journalled trades and settlements the ledger missed (catch-up) → load the risk engine → start live posting → rebuild trade tape and candles from the ledger → reconcile (logged) → run a missed daily close → serve.

## 4. Risk and margin

- SPAN-style scenario grid per contract: 16 scenarios (price move ±1/3, ±2/3, ±3/3 of the price scan range, volatility up/down, plus two extreme moves at 2× range weighted 35%). Futures only use the price dimension until options launch.
- Maintenance margin = worst scenario loss per portfolio; initial margin = 110% of maintenance.
- Credits: inter-month spread credit and inter-commodity credits (e.g. wheat–corn) from a configurable table.
- Pre-trade check: new order rejected if post-trade initial margin would exceed available collateral.
- Mark-to-market: continuous on last trade; daily variation settlement at session end.
- Liquidation waterfall: margin call → block risk-increasing orders → cancel open orders → liquidate with IOC limit orders inside the band → member collateral → member default fund contribution → FarmExc skin-in-the-game → mutualised default fund. (Paper money in simulation mode.)
- Weather shock handling: daily limits expand 50% the session after a limit-locked close.

Implementation so far (`server/internal/risk`):
- Scan range per product = its daily price limit (cents per unit) × contract size; the 16-scenario grid is evaluated on each product's net position across all its months and spot (months offset), plus an intra-commodity spread charge of 20% of one contract's scan risk per spread (min of long and short contracts). Futures-only, so volatility scenarios coincide until options launch.
- Open orders: per product the worse of "every open buy fills" and "every open sell fills".
- Inter-commodity credits (opposite directions only, and only when open orders cannot flip a product's direction): WHT–CRN 35%, WHT–BRL 30%, CRN–BRL 30%, SOY–CNL 25%, LCT–FCT 40%, LCT–LHG 15%, URE–POT 20%. A credit is Pct% of the smaller leg's remaining risk, counted once and consumed from both legs. Randomised tests check margin is never negative, symmetric long/short, never reduced by adding orders, never above the legs margined separately.
- Equity = cash + spot settlement escrow + unrealised P&L (position × mark − cost; mark = last trade, else settlement). Spot buys also need cash: open spot buy orders reserve their notional (market orders at mark + daily limit) plus the fee of every open order.
- Pre-trade check at the gateway: an order or amendment is refused (422, reason "insufficient collateral …") if afterwards initial margin > equity or spot reserve > cash; an order that raises neither initial margin nor the spot reserve is always accepted, so positions can always be reduced. One account's check-then-submit is serialised by a per-account lock; the engine's commit hook updates positions, open orders, fees and marks before the submission returns.
- Locking: each account has its own lock (checks for different accounts run in parallel); the account map and the marks have leaf locks. Removing the original single engine-wide lock cut lock contention from seconds to milliseconds per load-test run.
- State is rebuilt on start from the ledger (cash, escrow, positions and cost after catch-up) and the shards' books (open orders, marks); a test rebuilds it after random trading and compares every figure with the live state.
- Daily close (`server/internal/session`): at `FARMEXC_SESSION_CLOSE` (HH:MM UTC, default 21:00) every instrument gets `EndSession` with settlement = last traded price, else the previous settlement; DAY orders expire. `<data>/session.json` records the last close; a close missed while stopped runs once on the next start.
- Variation settlement (futures only; spot settles through escrow): at each session end every account's P&L since its cost basis, (position × settlement − cost) × size, moves into its cash in one balanced ledger entry per contract (`variation / s<shard>:q<seq>:<symbol>`), and the basis resets to position × settlement (`cost_resets` rows; `settlements` marks the session end so it is applied once, also on journal catch-up). The risk engine applies the same rule in memory, so equity is unchanged by the close; tests compare the two after random trading with closes.
- Margin is not moved into a `margin_locked` account: it is computed live from positions and orders (available = equity − initial margin). The `margin_locked` kind stays reserved for real-money clearing.
- Margin call: equity below the maintenance margin of positions alone (open orders can be cancelled). The account then cannot add risk but can always reduce it; `GET /api/v1/account` shows `marginCall`.
- Liquidation (`risk.Liquidator`, every 2 s in farmexcd): for each account under a margin call, holding its order-entry lock: cancel every open order → close positions largest risk first with IOC limit orders at the edge of the dynamic band (clipped to the daily limits; never beyond the band, so liquidation cannot halt a market), stopping as soon as the account is healthy → once flat, cover negative equity from the member's own `default_fund` contribution, then FarmExc's `farmexc/default_fund` (issued once as $5,000,000 paper money). In simulation members hold no contribution and no mutualised fund exists, so FarmExc's fund absorbs deficits. Unfilled positions are retried on the next pass. Tested through two sessions to negative equity, with and without liquidity, ledger and rebuilt risk state agreeing.

## 5. Double-entry ledger (PostgreSQL)

```
accounts(id, owner_id, currency, kind)           kind: cash|margin_locked|fees|settlement|default_fund
journal_entries(id, ts, kind, ref_type, ref_id, engine_seq)
postings(entry_id, account_id, amount_minor)     amount signed; sum per entry = 0 (deferred constraint trigger)
balances(account_id, amount_minor, as_of_entry)  maintained by trigger, read-optimised
```
- Append-only: UPDATE/DELETE revoked from the app role and blocked by trigger.
- Every engine trade produces fee and settlement entries keyed by `engine_seq`, so ledger writes are idempotent on replay.
- Daily reconciliation job: sum of all postings = 0 per currency; engine positions = ledger positions.

Implementation (`server/internal/ledger`, `server/internal/posting`; driver `github.com/lib/pq`, no other dependencies):
- Schema `schema.sql` (embedded, applied on every start under an advisory lock; idempotent). Extra kind `sim_funding`: the system account paper money is issued from (its balance is minus all paper money issued). `ledger_meta.mode` is pinned to `simulation` by a CHECK constraint.
- Enforced by the database: entries, postings, accounts and trades reject UPDATE/DELETE/TRUNCATE; every entry needs ≥ 2 postings netting to zero per currency (deferred constraint trigger, checked at commit); postings can only be added in the transaction that created their entry; `balances` is written only by the postings trigger (statement-level, one upsert per account in account order, so concurrent writers cannot deadlock).
- Entries are unique by `(ref_type, ref_id)`; a trade is `trade / s<shard>:t<tradeId>`, so re-posting is a no-op. One entry per trade: taker fee and maker fee from the traders' cash to `farmexc/fees` (simulated schedule $1.50 taker / $0.50 maker per contract); for spot instruments the buyer's cash also moves to the buyer's `settlement` escrow (released by physical settlement, §6). Futures variation margin is posted by the risk engine (§4).
- `settlements` and `cost_resets` record daily variation settlement (§4).
- `trades` persists the tape (shard, trade id, engine seq, ns timestamp, price, qty, buyer, seller, aggressor, notional); `positions` is a view over it; candles are aggregated from it on start.
- Posting path: each shard's commit hook (after fsync) queues its fills; one worker per shard posts everything queued in one transaction (≤ 5,000 fills) and advances `ledger_cursor(shard, seq)`. On database errors it retries every second and `/healthz` reports 503; queued fills stay in memory. On start, catch-up replays each shard's journal (from the snapshot if it is not newer than the cursor, else from the beginning) and posts every trade after the cursor before anything else is written.
- `Reconcile` re-checks every invariant without relying on the triggers (overall and per-entry zero sum, ≥ 2 postings, balances = Σ postings, positions net to zero per instrument, every trade has its entry, cursor not behind posted trades); it runs on every start. Tests disable the triggers as the database owner would, tamper, and check reconciliation reports each kind of damage.

## 6. Physical settlement and escrow

- Digital warehouse receipt: issued by an approved warehouse operator, unique ID, product, grade, quantity, location, encumbrance status. Delivery = transfer of receipt against payment.
- Escrow states: `funded → goods_in_transit → inspected → released | disputed → resolved`.
- Inspection record: inspector, grade results vs contract spec, photos, lab report hash.
- Real escrow requires a licensed partner; in simulation mode the state machine runs on paper balances.

Implementation (`server/internal/delivery`, tables in the ledger schema):
- Every spot trade opens an escrow `s<shard>:t<tradeId>` in the same transaction that posts the trade (buyer's notional already in the buyer's `settlement` account), with deadline T+2 (trade time + 2 days).
- `funded → goods_in_transit` (seller ships a free receipt of the same product covering the units; a larger receipt is split, the rest stays free with the seller) → `inspected` (inspection passed; failed → `disputed`) → `released` (buyer accepts). The buyer can dispute in transit or after inspection; funded escrows past the deadline move to `disputed` (checked every minute). The operator resolves a dispute: `released` (only if goods were delivered) or `refunded`.
- Release pays buyer settlement → seller cash and hands the receipt to the buyer; refund returns the money to the buyer's cash and the receipt to the seller. Both close the two spot positions (`position_adjustments`, net zero per delivery, included in positions, holdings and reconciliation). Each escrow row is locked (`FOR UPDATE`) during a transition; `escrow_events` and `inspections` are append-only history. The risk engine applies the same money and position moves after commit.
- API: `GET /api/v1/receipts`, `GET /api/v1/escrows`, `GET /api/v1/escrows/{id}` (own only; admin sees all), `POST /api/v1/escrows/{id}/ship {receiptId}`, `…/accept`, `…/dispute {reason}`; admin: `POST /api/v1/admin/receipts`, `POST /api/v1/admin/escrows/{id}/inspect {passed, grade, notes, reportSha256}`, `…/resolve {outcome: release|refund, note}`. Errors: 404 unknown or not yours, 403 wrong party, 409 wrong state, 422 invalid. Admin tokens come from `farmexcd admin-token` (§3a) until Phase 4 adds operator login.
- Futures physical delivery at expiry (receipts against expiring long positions) is not built yet; futures are cash-settled by daily variation until then.

## 6a. Escrow provider layer (`server/internal/escrow`, 9 Dec 2026)

A provider-independent escrow for deals (spot deliveries, rescue sales, tender awards, direct deals), so a licensed partner can hold real money later without changing the deal model. Its fee engine (`fees.go`) is also the one No Harvest Wasted uses (§12); the exchange's own spot escrows (§6) keep the per-contract taker/maker fee and do not use this layer yet.
- **Provider interface:** `CreateEscrow`, `MarkFunded`, `ConfirmMilestone` (shipped, delivered, inspection pass/fail, or a custom milestone such as `phytosanitary_certificate`), `PartialRelease`, `Release`, `Refund` (agreed refund), `OpenDispute`, `ResolveDispute` (release | refund | settle with the seller's goods amount), `Cancel`, `Status`. Every provider keeps its records through `Records` (validation, fee split, status machine, payouts, audit) in one `Store` (PostgreSQL `deal_escrows`; in-memory for tests).
- **Deal model:** reference (kind + FarmExc deal id + order id), buyer, seller, integer amount in the currency's minor unit, ISO currency, terms (inspection required, inspection window 1–720 h, funding window, quality spec, Incoterm, required custom milestones), fee split, payouts so far and their totals (released and refunded goods, paid to seller, refunded to buyer, platform, provider and other fees, still held).
- **States** (`machine.go`, the one machine every provider shares): `pending_funding → funded → in_transit → in_inspection → approved → released`; `pending_funding → cancelled`; `funded | in_transit | in_inspection | approved → disputed → released (only after delivery) | refunded | settled`; `funded … approved | disputed → refunded` by agreement (or `settled` if part was released before). Partial releases keep the status and the rest stays held. A failed inspection opens a dispute. Release needs a passed inspection, or the inspection window to end without a dispute, or no inspection in the terms; and every required milestone. Funding must equal the amount due (no partial funding).
- **Unified fee engine** (`fees.go`, 9 Dec 2026, Gal's decision): platform fee in basis points of the goods amount (default 50 = 0.5%; research: Tridge Pay 0.1–0.7%), rounded half up, split between buyer (`buyerFee`, added to what the buyer funds) and seller (`sellerFee`, taken from the payout) by `BuyerSharePct`; the payment/escrow **provider's fee** kept as its own line (bps + fixed, paid by seller, buyer or absorbed by FarmExc; sandbox 0); up to 5 third-party lines (inspection, logistics…); on rescue sales (`rescue_sale`) the seller's part is **waived for farmers** until `FarmerFreeUntil` (unset = waived). `Split` shows gross, each side's fee, waived amount, provider fee, other fees, `buyerPays`, `sellerNet` and FarmExc's net; `buyerPays = sellerNet + every buyer- or seller-paid fee` always.
- **Payouts** (`PayoutFor`): a release of goods g pays the seller g less the seller's fees on g and each fee on g to its party; a refund of g returns g plus every fee the buyer paid on g, so **no platform fee is charged on refunds or cancellations**; only the provider's fee on refunded goods is kept (withheld from the buyer if the buyer paid it, otherwise absorbed by FarmExc) and shown as a line. Fees on part of a deal are the full-deal lines scaled to the goods share, cumulatively, so partial releases plus a final release, refund or settlement always add up to exactly what the buyer funded (tested over policies, amounts and cut patterns).
- **Audit:** every change appends an event (actor, source api | webhook | system, from → to, payouts) to `deal_escrow_events`, SHA-256 hash-chained per escrow and append-only by trigger; the operator view reports whether the chain verifies. Each event is also logged (ids, statuses, amounts only).
- **Webhooks:** `POST /api/v1/webhooks/escrow/{provider}`. A `WebhookAdapter` per provider verifies the request (sandbox: HMAC-SHA256 header `FarmExc-Signature: t=<unix>,v1=<hex>` over `<t>.<body>`, ±5 min, constant-time) and maps its events to normalised types (`funded` with optional `providerFeeMinor` that must match the quote, `shipped`, `delivered`, `inspection_passed|failed`, `milestone`, `partially_released` and `settled` with the seller's goods `amountMinor`, `released` and `refunded` with an optional amount that must equal what is held, `disputed`, `cancelled`). Each event id is processed once (`escrow_webhooks`, body kept only as its SHA-256). An event the status machine refuses (wrong state, amount or fee) is recorded as `ignored: …` and logged as a warning for the operator. Replies: 200 processed or duplicate, 401 bad signature, 404 unknown provider, 400 bad body, 503 webhooks off or temporary failure (provider retries).
- **Tazapay adapter** (`tazapay.go`, `tazapay_webhook.go`, 9 Dec 2026, Gal chose Tazapay): off by default (`FARMEXC_ESCROW_PROVIDER=tazapay` plus keys; Tazapay's sandbox unless `FARMEXC_ESCROW_TAZAPAY_ENV=production`, which also needs `FARMEXC_ESCROW_REAL_MONEY_APPROVED=yes`, D1). Create = hosted checkout (`POST /v3/checkout`, amount = `buyerPays`, `fundingUrl` on the escrow); funding by `checkout.paid` webhook or an operator check of `GET /v3/checkout/{id}`; release/partial release = `POST /v3/payout` of `toSellerMinor` to the seller's beneficiary; refunds = `POST /v3/refund` of `toBuyerMinor`; cancel expires the checkout. Money calls run inside the escrow's locked update (`Records.ApplyWith`): if Tazapay refuses, nothing is recorded; each payout keeps Tazapay's id (`providerRef`). Webhooks: header `Signature` = base64 HMAC-SHA256 of `<event id><body><created_at>`, at most 72 h old, deduplicated; `checkout.expired` cancels; payout/refund events are `notice` receipts (failures marked `attention`). Escrows opened in the sandbox stay with the sandbox. Owner steps: `docs/tazapay.md`.
- **API:** public `GET /api/v1/escrow/config` (fee policy incl. provider fee and the farmers' waiver), `GET /api/v1/escrow/quote?amountMinor=&currency=&kind=`, and the escrow policy inside `GET /api/v1/fees`; operator `GET|POST /api/v1/admin/deal-escrows`, `GET …/{id}`, `GET …/{id}/events`, `POST …/{id}/fund|milestone|partial-release|release|refund|dispute|resolve|cancel`. Operator panel "Deal escrows" on `/admin/`.
- **Settings:** `FARMEXC_ESCROW_PROVIDER` (only `sandbox`; anything else refuses to start, D1), `FARMEXC_ESCROW_PLATFORM_FEE_BPS`, `FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT`, `FARMEXC_ESCROW_PROVIDER_FEE_BPS`, `FARMEXC_ESCROW_PROVIDER_FEE_FIXED_MINOR`, `FARMEXC_ESCROW_PROVIDER_FEE_PAID_BY` (seller | buyer | platform), `FARMEXC_FARMER_FREE_UNTIL` (YYYY-MM-DD), `FARMEXC_ESCROW_WEBHOOK_SECRET` (≥32 characters; unset = webhooks off). No setting is required. Adding a real provider: `docs/escrow-providers.md`.
- **Screens:** every deal and escrow screen shows gross, each side's fee, the provider fee and each side's net (`web/components/money/SplitBreakdown.tsx`): rescue shipments for buyer and farmer, rescue disputes (with a settlement preview), deal escrows; spot deliveries show gross, this side's trading fee and net. `/fees/` lists both models.

## 6b. Public proofs: blockchain anchoring and the shipment passport (`server/internal/anchor`, 17 Dec 2026)

Gal approved (17 Dec 2026) two blockchain features that cost nothing and need no licence: a public proof that FarmExc's records were not changed, and a shipment passport. No money, coins or tokens are involved; only SHA-256 fingerprints leave FarmExc.
- **What is anchored:** each deal escrow's latest audit-chain hash (§6a; the chain fixes every earlier entry) and each rescue shipment's passport digest. A run (`anchor.Service.RunOnce`, every `FARMEXC_ANCHOR_EVERY`, default 1 h) takes the digests not anchored yet (`anchor_leaves` is unique on kind + ref + digest, so a changed passport or a new escrow event gives a new leaf), builds one Merkle tree (leaf = SHA-256(0x00 ‖ "kind|ref|digest"), node = SHA-256(0x01 ‖ left ‖ right), an odd node is carried up) and stamps only the root.
- **Stamping:** OpenTimestamps (free, public calendars: a/b.pool.opentimestamps.org, a.pool.eternitywall.com; `FARMEXC_ANCHOR_CALENDARS` to change). `POST {calendar}/digest` returns a pending proof; the answers are merged into one timestamp (`ots.go`, the reference proof format, tested byte-for-byte against python-opentimestamps). At least one calendar must answer or the run is retried later. Once an hour per batch `GET {calendar}/timestamp/{commitment}` upgrades the proof; with a Bitcoin attestation the batch becomes `confirmed` with its block height (usually a few hours). Only calendars in the configured list are contacted. Tables `anchor_batches` (root, merged proof, status) and `anchor_leaves` (append-only by trigger).
- **Proof:** leaf, Merkle path, batch and the root's `.ots` file (header + SHA-256 + root + timestamp). Anyone checks it without FarmExc: climb the path to the root, then `ots verify -d <root> file.ots` or opentimestamps.org. The web pages repeat the Merkle and file checks in the browser (`web/lib/proof.ts`).
- **Shipment passport** (`rescue/passport.go`): origin (place, country, port, farm registration, the plot only as a SHA-256 fingerprint, co-op member only as "attributed", harvest date, storage), weight, carrier/route, timeline, temperature breaches, customs steps, the agreed spec, the arrival inspection (grade, defects, pass/fail, report fingerprint) and the escrow state. No prices, account names or personal data. Its canonical JSON is hashed; that digest is the anchored leaf. A farmer or buyer issues the public code (`POST /api/v1/rescue/shipments/{id}/passport`, 128-bit random, base32); the passport page shows a QR code of its own URL for the paperwork. Customs steps (`lodged | cleared | held | rejected`, export or import, ISO country, declaration number) are recorded by the operator until a customs connector exists: `POST /api/v1/admin/rescue/shipments/{id}/customs`, allowed before the inspection.
- **API (public):** `GET /api/v1/anchor/status`, `GET /api/v1/proofs/{escrow|passport}/{ref}`, `GET /api/v1/anchor/batches/{id}/ots`, `GET /api/v1/passports/{code}` (passport, exact body, digest, latest proof and whether it is for this version). **Screens:** `/passport/?code=` and `/verify/`; a "Shipment passport" button on each rescue shipment.
- **Settings:** `FARMEXC_ANCHOR` = `opentimestamps` (set by `deploy/docker-compose.yml`) | `off` (code default); proofs already made are served either way.
- **Not built, on purpose:** smart-contract escrow (stays simulated until a licensed partner, D1) and crop or warehouse-receipt tokens (securities law; needs a lawyer first).

## 7. Market data

- WebSocket channels: `l1:<sym>` (best bid/ask), `l2:<sym>` (aggregated depth deltas), `l3:<sym>` (order-by-order, authorised members only), `trades:<sym>`, `ohlcv:<sym>:<1m|5m|1h|1d>`.
- Snapshot + sequence-numbered deltas; clients resync on gap.

Implementation (`server/internal/marketdata`, `server/internal/ws`):
- Endpoint `GET /api/v1/stream` (WebSocket, RFC 6455, own standard-library implementation; browser origins must match the host). Client ops (JSON): `{"op":"auth","token":…}`, `{"op":"subscribe","channels":[…]}`, `{"op":"unsubscribe","channels":[…]}`, `{"op":"ping"}`. Max 200 subscriptions and 16 KB per client message; server pings every 30 s and drops a connection idle for 90 s.
- Server messages: `{"mode":"simulation","type":"snapshot|delta|event|subscribed|unsubscribed|authenticated|error|pong","channel":…,"seq":n,"data":…}`. Each channel has its own sequence: the snapshot carries the current `seq`, deltas follow as seq+1, seq+2, …; on a gap the client re-subscribes.
- Deltas: `l1` the new top of book; `l2` changed levels `{priceCents,qty,orders}` (qty 0 = level gone); `l3` changed orders `{id,side,priceCents,qty,priority}` (qty 0 = gone; queue order within a level is ascending `priority`; no accounts); `trades` new prints `{id,timeMs,priceCents,qty,aggressor}`; `ohlcv` the current bar `{time,open,high,low,close,volume,trades}` (UTC-aligned buckets).
- Private channel `orders` (needs `auth`): the account's own accepted/amended/cancelled/rejected/triggered events and fills, as taker or maker.
- Deltas are computed on the instrument's shard goroutine right after the batch is fsynced, and snapshots are taken on the same goroutine, so a subscription never misses or duplicates an update and never shows unacknowledged state. A subscriber whose 1,024-message buffer fills is disconnected (close 1008) rather than slowing the engine.
- REST history: `GET /api/v1/instruments/{sym}/trades?limit=N` (last 500 kept) and `/candles?interval=1m|5m|1h|1d` (last 500 closed bars + the current one). Served from memory; on start both are rebuilt from the ledger's `trades` table (tested equal to the live-built tape and candles).
- Tests rebuild L2, L3 (including queue order) and candles from the streams under concurrent random trading, with a late subscriber, and compare them with the engine; Node's built-in WebSocket client was used to check interoperability.

## 8. Surveillance

- Wash trades: trades between accounts with the same beneficial owner.
- Spoofing / layering: large orders cancelled within N ms of an opposite-side fill, ratio thresholds per account.
- Admin queue for alerts, KYC/AML review, circuit-breaker overrides, contract creation wizard.

Implementation (`server/internal/surveillance`, `server/internal/kyc`, `server/internal/api/compliance.go`; built 7 Dec 2026):
- **Participant profiles (simulated KYC):** `kyc_profiles` holds each account's type (`farmer`, `trader`, `institution`, `broker`; D10), legal name, ISO 3166 country, organisation, beneficial owner (normalised `owner_key`: lower case, single spaces), `plan` (default `free`, D10) and review status `submitted → approved | rejected`; a changed resubmission goes back to `submitted` (an approved account leaves the approved set at once); an unchanged one changes nothing. `kyc_events` is the append-only history. No documents or ID numbers are collected. API: `GET/PUT /api/v1/profile` (participant accounts only), `GET /api/v1/admin/kyc?status=`, `POST /api/v1/admin/kyc/{account}/decide {decision: approve|reject, note}` (a rejection needs a 3–120 character note, shown to the participant).
- **Detector:** runs in every shard's commit hook after the batch is durable (like market data), keeps its own map of open orders (tested equal to the books' resting orders under random flow) and never blocks the engine: alerts go to a 4,096-slot queue written to PostgreSQL by one goroutine, idempotent by `ref` (dropped and logged if the queue is ever full). Rules, integer thresholds (defaults): **wash trade** = a trade between two different accounts whose approved profiles share a beneficial owner; **spoofing** = the account's orders placed ≤ 10 s before its own fill on the other side and cancelled (by the trader, not IOC/STP/expiry/liquidation) ≤ 10 s after it, totalling ≥ 10 lots and ≥ 5× the fill; **layering** = the same pattern at ≥ 3 price levels; **order-to-trade** = ≥ 50 cancels in a UTC day and more than 20 per fill. The simulated market maker (`mm-sim-*`) is exempt from the order rules. After a restart the detector starts with an empty order map (orders resting from before are not judged) and reloads approved owners from the database.
- **Alerts:** `surveillance_alerts` (kind, symbol, accounts, plain-English summary, integer detail in lots/cents/ms); a trigger lets an alert be reviewed once (`open → dismissed | escalated`, operator, time, note) and never changes its facts or deletes it. API: `GET /api/v1/admin/alerts?status=open|closed|dismissed|escalated`, `POST /api/v1/admin/alerts/{id}/review {outcome, note}`.
- **Screens:** the operator desk (`/admin/`) shows surveillance alerts (review with a note) and the identity review queue (accounts sharing a beneficial owner are flagged); participants fill in and resend their profile on `/portfolio/`.

## 9. Security

TLS everywhere (Caddy), Argon2id passwords + TOTP, short-lived JWT with WebSocket auth on connect, per-account and per-IP rate limits, parameterised SQL only, CSP + CSRF tokens, hash-chained audit log of every command (journal entries chained by SHA-256).

As built (7 Dec 2026, Phase 4):
- **Passwords:** `server/internal/credentials`. Argon2id (RFC 9106, OWASP minimum m=19 MiB, t=2, p=1) PHC strings in `account_credentials` (a table check refuses anything else); at most 4 hashes at once (memory bound); unknown names take the same time as wrong passwords and get the same answer; 10 wrong passwords in 15 minutes lock that account's sign-in for the rest of the window. Policy: 10+ characters, at most 256 bytes, must not contain the account name (the web form applies the same rule; a shared test table keeps them equal). `POST /api/v1/session` takes `{account, password, create}`: create → 409 if taken; sign-in → 401 if wrong, 429 when locked.
- **Operators:** no operator passwords exist. An operator token is minted only by `farmexc-admin-token` on the server, i.e. by someone with root SSH access, which is stronger than password + TOTP; TOTP is therefore not built. Revisit if operator accounts that sign in over the web are ever added.
- **Rate limits:** `server/internal/ratelimit` token buckets. Per client address: 50 requests/s (bursts of 200) on the whole API, 10 sign-ins a minute; per account: 20 order actions/s (bursts of 60). 429 with `Retry-After`. The client address is taken from Caddy's `X-Real-IP` only when the connection comes from a private or loopback address. `/healthz` is never limited. `FARMEXC_RATE_LIMITS=off` exists for load tests only.
- **CSRF and CORS:** the API authenticates only with a bearer token the page keeps in storage, never cookies, sends no CORS headers and accepts only `application/json` bodies, so another site cannot make a signed-in browser act; tested (cookie-only request → 401, no preflight allowance, form post → 415). CSRF tokens are therefore not needed.
- **CSP and headers:** set by Caddy (`deploy/caddy-common.caddy`): `default-src 'self'`, no third-party origins, `frame-ancestors 'none'`, HSTS, nosniff, referrer and permissions policies. Inline scripts are allowed because the Next.js static export inlines its boot data; there is no user-generated HTML anywhere. Every Playwright screen test runs under this exact policy and fails on any violation.
- **WebSocket:** same-origin check on upgrade (cross-site 403, tested through Caddy); the private order stream needs the session token.
- **SQL:** parameterised queries only. **Audit:** every engine command in the SHA-256 hash-chained journal; operator actions also in the server log and append-only event tables (`kyc_events`, `escrow_events`).

## 10. Deployment

Step-by-step go-live, DNS records and scripts: `DEPLOYMENT.md` and `deploy/bootstrap.sh`.

- `docker-compose.yml`: `caddy`, `farmexcd`, `postgres`, `mm-bot`; restart `unless-stopped`; health checks on `/healthz` and WebSocket ping.
- Zero-downtime deploy: blue/green `farmexcd` behind Caddy; journal replay on start.
- DNS: `farmexc.com` and `www.farmexc.com` A records → server IP (owner action at the registrar).

## 11. Repository layout

```
engine/          Go module: order book, matching, journal, tests, benchmarks
server/          Go module: farmexcd (REST gateway, shards, auth, market data + WebSocket, Postgres ledger + posting, risk engine, daily close, liquidation, spot delivery and escrow, participant profiles, surveillance; rescue engine and logistics in internal/rescue and internal/logistics)
web/             Next.js static site: public portal, trading screen, portfolio (with participant profile), operator desk (/admin/: surveillance, identity review, deliveries, receipts, market controls); Playwright checks in web/e2e
bot/             (phase 4) market maker simulator
deploy/          bootstrap.sh (server setup + go-live helpers), docker-compose.yml, Caddyfiles, web.Dockerfile, rehearse.sh
.github/         CI and the daily 10:00 progress report (Israel time)
```

## 12. No Harvest Wasted engine and logistics (Phase 5, D11)

Design: `docs/research/surplus-rescue-engine.md`, `docs/research/logistics-engine-blueprint.md`. Acceptance test: `docs/research/worked-example-bangladesh-potatoes.md` (`server/internal/rescue/bangladesh_test.go`).

- **Packages.** `server/internal/rescue` (catalogue, clock, valuation, optimiser, offers, impact, seed data) and `server/internal/logistics` (rates, corridors, consolidation, hold, shipments, carrier auction). Pure Go, no new dependencies, no database access yet; the API and PostgreSQL tables wrap them later.
- **Units.** Money in US cents, quantities in kg, days and °C as integers (D3, D8). Distances use float64 great-circle maths rounded to whole km before touching money (road km = 1.3 × great-circle).
- **Clock.** Remaining days = product shelf life at the lot's storage − age; a cold-stored lot shipped without cold chain gets at most the ambient shelf life; `sell_by` (e.g. the new crop) caps both. A route qualifies only if it arrives with the pathway's minimum days left.
- **Valuation (per tonne).** net = delivered price − prep (grading, bagging) − freight at the full-load rate + corridor fee − duty − spoilage (loss bps/day × transit days, halved in reefer) − risk (rejection bps) − FarmExc fee (default 0, D10). The best route per destination is kept; the farmer's floor applies to commercial and processor rungs only.
- **Optimiser.** Min-cost flow (successive shortest paths, 1 t units) over lots → destinations → capacity, maximising total net; every lot has a local feed/compost fallback with unlimited capacity, so all kg are always placed. Lots on the same destination and route are pooled into loads (radius 80 km); groups whose real freight exceeds the full-load rate are charged the difference per tonne and re-solved (3 rounds, best plan kept). Remainders under 1 t go to the lot's best option with room left.
- **Fast sale.** Instant offer to the top N options (first accept wins, timer), descending clock auction that stops at the floor, standing rescue orders priced from a reference price minus a discount and turned into destinations; split lots are simply several assignments of one lot. Everything is `simulated` (D1); no code accepts on a party's behalf.
- **Logistics.** `RateSource` interface; v0 `Tables` quote road (domestic or where a corridor rule says there is a land border), and lane routes truck → port/airport → lane → truck with node charges, low/high ranges, all marked estimates. `Multi` merges sources and survives a failing one. Shipment states booked → goods_in_transit → arrived → inspected (cancel from booked), carrying the escrow id. Reverse auction: lowest bid plus up to 50% penalty for a weak partner score (on-time, temperature breaches, claims); new partners score 700/1000.
- **Fast sales (`rescue/market.go`).** Offers and auctions are stored with their full state (`rescue_offers.data`) and settled in one transaction that locks the offer and the lot: the first acceptance wins, a lot never sells more than it has (`sold_kg <= kg` is a table constraint). Only the account linked to a destination accepts for it; no agent accepts for anyone. Clock-auction prices are ex-farm. Each sale books a simulated shipment (`rescue_shipments`): carrier milestones by the operator or tracking connectors, inspection by the buyer only.
- **Market reports (BACKLOG G3–G5, `server/internal/reports`).** Settlement prices: public `GET /api/v1/settlements?date=YYYY-MM-DD` reads the `settlements` rows the daily close posts (last close of a UTC day wins; default the latest day; 30 recent dates for the picker) with a fixed methodology text; the CSV on `/markets/settlement/` is built from the same cells as the table. Stock report: public `GET /api/v1/reports/stocks` sums free and encumbered warehouse receipts by product, grade and location for the current ISO week; it never returns an account, holder or warehouse owner. Verified badge: `GET /api/v1/participants/verified?accounts=a,b` (signed in, ≤100 accounts) returns the participant type of accounts whose KYC profile is `approved`; the badge reads "Verified (simulated) · <type>" and never claims real-world verification while D1 holds.
- **Order-book opening rule (D11, `server/internal/liquidity`).** Each product is `building` or `live`. Live needs ≥5 real participants (accounts that traded or quoted) and ≥3 real deals in the trailing 7 days; a live book returns to building below 2 participants, and only after a week live. Simulated market makers never count. The rule only labels books (public `GET /api/v1/markets/status`); trading is never halted by it. The operator can force a mode with a reason, and every change is an append-only `liquidity_events` row.
- **Partner connectors.** `server/internal/logistics/connect`: DCSA Commercial Schedules and Track & Trace, Maersk spot offers (OAuth2 client credentials), air-rate and container-tracking interfaces with simulated stand-ins, reefer telemetry ingest. Live lanes plug into `Tables.Live` (`LaneSource`) and are quoted next to the table estimates with `estimate: false`. Every connector is off unless `FARMEXC_PARTNERS=live` and its keys are set (DEPLOYMENT.md Part C); connectors only read, bookings stay simulated (D1); spot prices are cached in memory only.
- **Inspection-gated escrow (R5, `rescue/escrow.go`).** Every rescue sale holds a simulated escrow (`rescue_shipments.escrow`, paper money, no payment provider) with the agreed spec: the lot's grade or better (single letters rank A best) and at most 5% out of spec. Only the buyer records the arrival inspection; a pass releases the escrow to the farmer, a fail opens a dispute that the operator settles (release or refund, with a note both see). A cancelled shipment refunds. Real money needs a licensed partner and the owner's approval (D1).
- **Counterparty score (R6, `rescue/score.go`).** Computed from the account's shipments: as seller, on-time arrival (quote days + 1) and inspections that end in release; as buyer, inspection within 48 h of arrival and disputes the operator upheld. Mean of the rates that apply; grade A ≥ 95%, B ≥ 85%, C ≥ 70%, else D; "new" below 3 finished deals. The ranking adds the buyer's grade to the destination's risk (B +1%, C +3%, D +8% of revenue), so a farmer's best option already allows for an unreliable buyer. Never stored with the destination.
- **Traceability and co-ops (R1, R2, `rescue/trace.go`).** A lot may carry a farm ID, a field plot (one point or a 3–200 point polygon) and a co-op member. Buyers see only "traceable" until they buy; the shipment then carries the full trace (`rescue_shipments.trace`). Participant type `cooperative` (KYC) keeps a member list (`rescue_coop_members`: name and village only) and registers lots for active members.
- **Tenders and alerts (R3, R4, `rescue/tender.go`, `rescue/alerts.go`).** A buyer that acts for a destination posts a tender (grade or better, quantity, delivery date, maximum delivered price, open 1–168 h). Sellers bid a lot at or below the maximum and may only lower their own bid; the engine values each bid against the destination (qualifies, clears the floor, arrives by the delivery date). The buyer awards bids, each a normal sale with shipment and escrow; a tender is filled below 100 kg left, or closed by the buyer or its time. In-app alerts (`rescue_alerts`) go to buyers whose destinations take a new lot, to sellers whose open lots match a new tender, and on bids and awards. Outside channels plug in behind `rescue.Notifier`, off until the owner approves a provider.
- **Seed data.** `rescue/seed/*.psv` is exported from Supabase `worldsift.farmexc` with `seed/export.sql` (institutional rows only; no e-mail, phone or person columns; opted-out rows excluded) and embedded; a test checks every catalogue pathway is backed by a research row.
- **Live & freshness (19 Dec 2026, `rescue/freshness.go`).** Every lot has `updated_ms` (last time the seller confirmed it is still there and how much is left; offering it also counts) and an expiry (harvest + shelf life at its storage, capped by the sell-by). Status: `live`, `urgent` (≤ a quarter of the window or 7 days), `expiring` (≤ 48 h), `expired`, `stale` (not confirmed within `ConfirmEvery`: 24 h for ambient shelf life ≤ 14 days, 72 h ≤ 90 days, else a week). Only live/urgent/expiring lots are tradable; the public feed and the exchange board never show expired or stale lots. `POST /api/v1/rescue/lots/{id}/confirm` (owner) re-confirms with the kg left.
- **Lot details and references (`rescue/details.go`).** Optional category (surplus, non-standard, by-product, fresh), chain stage (field, packhouse, warehouse, port), growing region, reason, recurrence (one-off, seasonal, yearly) and season months. Every number the screens show carries a `Ref` (source, dataset, year, link, licence); seller-entered data is marked `kind: live`, research data `kind: reference`, and the screens keep the two apart (`data-kind`).
- **Market check (`rescue/insight.go`, `GET /api/v1/rescue/lots/{id}/insight`, public).** Reference data only, from FAOSTAT (CC BY 4.0): the origin's loss history (Supply Utilization Accounts, `faostat-scl`: 5-year average, share of production, recurring, trend) and the top importing countries with origin vs destination producer price, gross margin before logistics, transit (live/table freight quote or a distance estimate), freight from the rate table only, spoilage and net. Verdict per market: `viable`, `marginal` (tight time, thin margin, no price, air only) or `not_viable` (price not higher, shelf life too short, no margin, corridor blocked, no route), plus the catalogue's processing routes with their new shelf life. No invented numbers: a missing price or freight leaves the field empty and says so.
- **Sharing to the exchange (`rescue/exchange.go`).** A trader-verified seller shares a tradable lot with quantity, ask per kg (≥ floor) and the lot's expiry (`rescue_exchange_shares`, one listed share per lot). Products with an exchange contract (wheat, maize, rice, dates) are linked to the spot book symbol and contract size; others list on the rescue board. `GET /api/v1/rescue/exchange-board` (public) shows only live listings; a stale or expired lot pauses its listing. `POST /api/v1/rescue/listings/{id}/take` sells at the ask ex-farm through the normal rescue sale (shipment, inspection-gated simulated escrow, unified fees); `withdraw` removes it. Research data is never shared to the board.

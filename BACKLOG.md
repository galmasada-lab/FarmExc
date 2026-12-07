# FarmExc — Feature Backlog from Competitor Learning

Status: v1, 7 Dec 2026. Sources: the owner's "Other Platforms" survey (CME, ICE, Euronext, DCE, Tridge, AgriDigital, Tradologie, Selina Wamucii, ProducePay, Agri Marketplace), `docs/research/revenue-streams.md` and the lessons-from-failures research (Gro Intelligence, Indigo Ag, Farmers Edge, Twiga, FBN, thin exchanges).

How to use this file:
- `PROGRESS.md` stays the task list the daily build follows. This file holds the *why* and the acceptance test for each item; PROGRESS.md points here by ID.
- Items already covered by PROGRESS.md or ARCHITECTURE.md are listed at the bottom so nobody builds them twice.
- Every item respects the decisions on record: simulation mode (D1), integers (D3), zero-cost hosting (D7), revenue-ready not revenue-built (D10), No Harvest Wasted is core and books open on liquidity (D11).

Priority tags:
- **GO-LIVE** — small items. G1–G2 are built before farmexc.com opens (about 1 session, Phase 4). G3–G5 were built on 7 Dec, before go-live, while the server was pending (Phase 5 thread), and G6 together with the Phase 5 order-book opening rule, so the go-live date does not move by more than about a day (owner left the call to Claude, 7 Dec).
- **PHASE 5** — fold into the matching Phase 5 item; needed for BUILD_COMPLETE.
- **LATER** — after BUILD_COMPLETE and the owner's go-ahead (same rule as PROGRESS.md "Post-launch").

---

## GO-LIVE (Phases 3–4)

| ID | Feature | Learned from | Why it matters | Done when |
|---|---|---|---|---|
| G1 | **Data terms page and consent flags.** _(Done 7 Dec: `/data/`, `/api/v1/profile/consent`.)_ Public `/data/` page in plain language: the farmer owns their data; only aggregated, anonymised data is ever shared or sold; anything else is opt-in. Profile gets two opt-in flags (`share_with_buyers`, `contact_by_partners`), default off, stored and journalled. | Lessons: FBN trust issues; golden rule 5 | One trust scandal ends farmer adoption. Cheap now, painful to retrofit once data exists. | Page linked from footer and onboarding; flags in `GET/PUT /api/v1/profile`; export code paths refuse non-consented personal fields (test). |
| G2 | **Public fee schedule.** _(Done 7 Dec: `/fees/`, `/api/v1/fees`.)_ `/fees/` page and `GET /api/v1/fees` rendered from the configurable per-product/per-account fee table (D10); shows the current simulated fees and "farmers: free for the first year". | Agri Marketplace (fixed, transparent fee), Tradologie | "No hidden fees" is a trust promise in the rescue-engine safeguards; buyers compare fees across platforms. | Page and endpoint read the same table the ledger uses (test asserts equality); simulation banner shown. |
| G3 | **Verified participant badge.** Approved KYC profiles show a "Verified (simulated)" badge with participant type next to the account on portfolio, delivery desk and, later, rescue offers. | Tridge supplier verification, Tradologie | Buyers on B2B platforms filter on verified counterparties; the KYC queue already exists, so this only surfaces it. | Badge appears only for `approved` status; Playwright snapshot; no badge text claims real-world verification while D1 holds. |
| G4 | **Daily settlement prices and methodology.** Public `/markets/settlement/` table and `GET /api/v1/settlements?date=` of each contract's daily settlement price, with a one-paragraph methodology (how the price is computed, simulated). CSV download. | CME, Euronext, ICE (benchmark settlement prices) | The settlement series is the seed of a future FarmExc price index and data product (revenue-streams §2.2). Publishing it from day one builds a history. | Values equal those posted by the daily close (test); CSV matches table; methodology page cited. |
| G5 | **Warehouse stock report.** Weekly public report of warehouse receipts outstanding by product, grade and location (no account names). | DCE (IoT warehouse monitoring), CME deliverable-stock reports | Visible deliverable stock deters manipulation and is free market intelligence buyers check weekly. | `GET /api/v1/reports/stocks` aggregates the receipts table; no personal data in output (test). |
| G6 | **Liquidity dashboard on the operator desk.** Per product: active counterparties (7 days), fill rate, median bid–ask spread, matched deals per week, time-to-match. | Lessons: thin exchanges (ICE Canada, ZAMACE, AgriClear); golden rule 2 | These are the kill-or-double-down signals, and they are the input for D11's automatic order-book opening rule (Phase 5). | Admin panel with figures computed from ledger and tape; unit tests on the metrics; the same functions are reused by the book-opening rule. |

## PHASE 5 additions (fold into the named PROGRESS.md item)

| ID | Feature | Learned from | Fold into | Done when |
|---|---|---|---|---|
| R1 | **Plot geolocation and farm-level traceability on every lot.** Optional field-plot polygon/point, farm ID and harvest date carried from lot → offer → shipment. | Selina Wamucii traceability; EUDR (revenue-streams §2.8) | "Data model: lots …" | Lot record holds plot geometry (PostGIS or GeoJSON text); shipment record links back to plots; EUDR export becomes a query, not a migration. |
| R2 | **Cooperative / aggregator accounts.** New participant type `cooperative` that can register lots on behalf of member farmers (member list, each lot attributed to a member farmer). | Selina Wamucii (co-op sourcing); golden rule 4 (co-ops are distribution); outreach DB already holds co-ops and unions | "Data model" and "Lot intake screen" | KYC accepts `cooperative`; a co-op can file a lot for a member; payouts and impact attributed per member farmer (test). |
| R3 | **Buyer-initiated tender (reverse auction / RFQ).** A buyer posts a need (product, grade, qty, window, destination, max price); matching sellers and rescue lots get it; sellers bid down; buyer awards. | Tradologie live reverse auctions | "Offers: instant offer …, clock auction …" | Tender with timer, bids, award and simulated escrow; same integer money rules; Playwright flow. |
| R4 | **Automatic alerts to matching buyers.** When a lot or tender appears, notify buyers whose profile specs match (in-app now; email/WhatsApp channel interface stubbed, off until the owner approves a provider). | Tradologie supplier alerts, Tridge matchmaking | "Rescue feed for buyers" | Match rules unit-tested; notification log per account; no external sends in the build. |
| R5 | **Inspection-gated escrow release.** Rescue and spot deals release simulated escrow only after an inspection record (lab report fingerprint already exists) passes the agreed spec, else go to dispute. | Agri Marketplace (escrow after QC), AgriDigital (auto-release smart contract), Tridge QC | "Shipment record linked to escrow" | State machine test: arrived → inspected(pass) → released; inspected(fail) → disputed. |
| R6 | **Counterparty performance score.** Per buyer and seller: on-time delivery, dispute rate, inspection pass rate, payment timeliness (simulated). Used by the ranking and shown as a simple grade. | ProducePay AI risk scoring | "Net-value ranking" and "partner scoring" (extend carrier scoring to trading counterparties) | Score computed from ledger/delivery history with tests; ranking down-weights low scores; farmer sees why. |

## LATER (post-launch, owner's go-ahead)

| ID | Feature | Learned from | Revenue / purpose |
|---|---|---|---|
| L1 | Product × country intelligence pages (price history, seasonality, supply outlook from farmer reports, top trade flows from free UN Comtrade/FAOSTAT data) — free summary, Pro detail | Tridge | Pro/Enterprise intelligence (revenue-streams §2.1) |
| L2 | FarmExc price indices from settlement and rescue trades, with published methodology; licence to data users | CME/S&P benchmarks | Index royalties (§2.2) |
| L3 | Public API keys for buyers (orders, lots, tenders, data) and ERP-friendly webhooks | AgriDigital ERP integration | Enterprise tier; stickiness |
| L4 | Letter-of-credit and trade-finance workflow through a licensed bank partner | Tradologie (LC integration) | Transaction fees (§2.4), D1 applies |
| L5 | Early payment to farmers ("quick pay") via a licensed financing partner, priced from R6 scores | ProducePay | Finance referral (§2.5), D1 applies |
| L6 | Third-party inspection booking marketplace (SGS/Bureau Veritas-style partners) with commission | Tridge, Selina Wamucii, Agri Marketplace | Service fees |
| L7 | Retention dashboard for the free first year: monthly active farmers, repeat deals, cohort curves; "founding member" value report sent before month 12 | Lessons: Farmers Edge free-year cliff (rule 8) | Protects the farmer base before the free year ends |
| L8 | Revenue concentration and runway report (top customer share, CAC/LTV, monthly P&L) on the admin desk | Lessons: Gro Intelligence single-client risk (rules 9, 11) | Financial discipline |
| L9 | Contract specs for regional benchmarks not yet listed (e.g. milling wheat EU, rapeseed, palm oil, eggs, live hogs, soft commodities) added via the contract wizard only when a corridor has participants | Euronext, DCE, ICE | Breadth without thin books (D11) |
| L10 | WhatsApp / voice lot intake in local languages | Lessons rule 7; rescue engine v0 design | Near-zero-effort farmer onboarding (already planned as "later stage"; listed here so it is not lost) |

## Already covered elsewhere (do not duplicate)

| Competitor feature | Where it is |
|---|---|
| Ultra-low-latency matching (Globex, Optiq) | Phase 2 engine, done |
| SPAN-style margin, real-time risk | Phase 2 risk engine, done |
| Warehouse receipts, physical delivery, inspection records | Phase 2 physical settlement + Phase 3 delivery desk, done |
| Manipulation monitoring (DCE) | Surveillance, done 7 Dec |
| Bid/ask transparency (Agri Marketplace) | Terminal and depth ladder, done |
| Cold-chain tracking (ProducePay) | Phase 5 reefer telemetry connector |
| Market-intelligence subscriptions, land listings, EUDR packs, ads | PROGRESS.md "Post-launch" |
| Escrow and transaction fees with real money | Post-launch, licensed partners only (D1) |
| Contract creation (CME/ICE product breadth) | Phase 3 contract wizard |

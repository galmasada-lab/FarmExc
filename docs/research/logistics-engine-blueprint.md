# Logistics engine blueprint — learning from the agri logistics leaders (v1, 2026-12-06)

Method: public information about how the leaders operate (market structure, operating models, published numbers), turned into design rules. No proprietary systems are copied. Build scope for Phase 5 is in PROGRESS.md ("Logistics module v0"); live partner integrations are a post-launch item.

## 1. Who moves the world's agricultural products
### Ocean — containers (incl. reefers)
| Company | HQ | Share / scale |
|---|---|---|
| MSC | Switzerland | ~21.5% of global container capacity (~7.4M TEU, Alphaliner Sept 2026); largest reefer capacity |
| Maersk | Denmark | ~13.8%; ~23.8% of its capacity is reefer; "integrator" end-to-end strategy |
| CMA CGM | France | ~12%; ~23.5% reefer; owns CEVA (forwarding) |
| COSCO, Hapag-Lloyd, ONE, Evergreen, HMM, Yang Ming, ZIM | China / Germany / Japan / Taiwan / Korea / Israel | Top 10 lines ≈ 85% of global capacity; ZIM can deploy >22% of its fleet for reefers |
| US reefer imports 2025 | — | Maersk 14.6%, MSC 13.0%, Dole 11.7%, Great White Fleet (Chiquita) 9.1%, CMA CGM 7.7% — fruit companies run their own fleets |

### Ocean — specialised reefer ships
- ~10% of seaborne reefer cargo but vital for bananas, citrus, Chilean fruit; 40% of these ships are 30+ years old.
- Cool Carriers (Cyprus): largest operator, 50+ ships, "fast, direct, dedicated"; 46.5% of Chile→US East Coast and 71.3% to Los Angeles in 2025/26, 12-day transits.
- Seatrade / GreenSea (Netherlands): main competitor.

### Ocean — bulk grain
- ABCD traders (ADM, Bunge, Cargill, Louis Dreyfus) and COFCO run integrated logistics (silos, river terminals, ports, ships).
- Cargill Ocean Transportation: ~650–700 chartered vessels, ~225 Mt of dry/wet bulk a year; sells freight and freight-risk management (FFA hedging) to others.

### Air — perishables
- Perishables ≈ 17% of air cargo by weight, ~1% of value; Latin America ≈ 26% of air perishables (1.3 Mt in 2025).
- Emirates SkyCargo: perishables its largest vertical by tonnage; ~80% of shipments booked digitally. LATAM Cargo: >1 Mt in 2025, ~30% of its region; leading flower carrier.

### Forwarders (orchestrators)
Armstrong & Associates 2025: Kuehne+Nagel and DSV joint first, then DHL Global Forwarding, Sinotrans (largest ocean volume), Nippon Express, CEVA, Expeditors.

### Cold storage
GCCA 2026: Lineage and Americold hold ~58% of the Top 25 capacity (7.76B ft³ in total).

### Inland (US example)
USDA modal share: most wheat moves by rail, corn and soybeans mainly by truck; Union Pacific auctions year-long grain shuttle contracts.

### Cautionary tale — Convoy
US digital truck broker; raised >US$1.1B, valued US$3.8B, shut down Oct 2023 — thin margins plus high fixed costs. Its software later sold for ~US$250M: the tech had value, the margin-thin, cost-heavy model did not.

## 2. Design rules
| Lesson from | Rule for FarmExc |
|---|---|
| Convoy | Orchestrate, don't broker at risk: no own trucks, no freight-price risk on our books, low fixed costs. |
| Maersk, Kuehne+Nagel, DSV | One booking end to end through partners; the farmer sees one price and one timeline. |
| MSC | Detect new surplus→deficit corridors from our data and line up capacity there early. |
| Cool Carriers | For perishables speed beats cost: mode chosen by the shelf-life clock; direct beats transshipment for short-life produce. |
| Emirates SkyCargo | Connect to booking APIs for live rates; manual quotes only as fallback. |
| Cargill | Freight indices (FX-RFR) now; hedging for big shippers later. |
| Union Pacific | Capacity marketplace: carriers bid for consolidated loads per lane and date. |
| Lineage, Americold | Storage is a routing option: "hold and sell later" vs "ship now". |
| Dole, Chiquita | Dense lanes first; consolidation is the core cost lever. |
| Bangladesh potato example | Price freight per lane; never assume it. |

## 3. Engine modules
1. Rate engine — lane rate tables now (estimates, cited), plug-in interface for live quotes later; integer money.
2. Mode & route selector — truck / rail / barge / ocean container / specialised reefer / air; direct vs transshipment; by net value under the shelf-life clock.
3. Consolidation optimiser — pools lots into full loads; pick-up order.
4. Corridor rules — phytosanitary, permits, tariffs, documents per origin–destination.
5. Capacity marketplace (post-launch) — reverse auctions, standing capacity contracts.
6. Storage option — cold-store cost per day and clock extension.
7. Execution & visibility — shipment states linked to escrow; tracking and temperature logs later.
8. Risk (post-launch) — partner scoring, freight hedging.

## 4. Partner connections — what access really needs (checked 2026-12-06)
| Connection | Technical | Access |
|---|---|---|
| Sailing schedules | DCSA Commercial Schedules open standard (OpenAPI), live with 9 carriers | carrier developer accounts |
| Ocean rates/booking (Maersk) | REST + OAuth2 client credentials; no per-call fee | needs a Maersk customer code (free customer account in FarmExc's name) |
| Air rates/booking | WebCargo / cargo.one APIs; Emirates direct API negotiated by email | WebCargo Book free, no airline account or IATA licence needed (vendor claim) |
| Container tracking | Terminal49 / Shipsgo / SeaRates APIs | self-serve; Terminal49 free developer key (~100 containers) |
| Reefer temperature | Maersk Captain Peter push API | Basic free; Integrated (API) ~US$75 per container |
| Auctions, scoring | FarmExc code | none |

The real gates are company accounts (owner opens them) and licensing: booking freight for others for a fee is freight forwarding, licensed in some countries (e.g. US OTI) — start through a licensed forwarder partner. Build all connectors now against specs and mocks; switch on with keys at launch.

All of it runs in simulation mode (ARCHITECTURE.md D1) until licensed partners are in place.

Sources: Alphaliner (via Logistics Management, SupplyChain247, Global Maritime Hub, India Seatrade News); JOC Cold Chain 2026; Drewry (via Seatrade Maritime); Cool Carriers releases; Cargill and ADM ocean transportation pages; IATA; Aevean (via Cargo Newswire); Emirates SkyCargo; Air Cargo Week; Armstrong & Associates; GCCA 2026 Top 25; USDA AMS Grain Transportation Reports; FreightWaves, Sacra, GoFreight (Convoy).

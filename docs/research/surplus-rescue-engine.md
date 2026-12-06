# FarmExc "No Harvest Wasted" — Surplus Rescue Engine (design proposal v2, 2026-12-06)

Goal: for every lot at risk of being dumped or left unharvested, find — fast enough to beat its shelf life — the destination that pays the farmer the most net value, in this order of preference: (1) commercial buyer in another region/country, (2) processor, (3) humanitarian buyer (durable goods), (4) food bank (fresh), (5) feed/compost. The order is not hard-coded: it emerges from net value, shelf life and constraints, with (3)–(5) as guaranteed fallbacks so nothing ends in the bin. All products and all countries are in scope from day one.

## 1. Core idea: every lot has a clock
Each surplus lot gets a **shelf-life clock** (remaining saleable days, which shrinks faster without cooling). Every decision is "best net value that can still arrive before the clock runs out". Price expectations fall automatically as the clock runs down (a decaying reserve price), so lots are sold rather than held until they rot.

## 2. Inputs (what the engine reads)
| Signal | Source |
|---|---|
| Lots: product, variety, grade, quantity, location, harvest date, storage (cold/ambient, temperature), photos | Farmers via app, WhatsApp or voice in their language (AI assistant turns it into structured data); co-ops, packhouses, cold stores |
| Early surplus signals before harvest | Farmers' planting/production reports; weather; price trends; news monitoring of gluts and dumping |
| Demand | Buyers' standing orders and requests; processors' capacity and specs; importer data (FAOSTAT/Comtrade); WFP and donor tenders; food-bank capacity |
| Prices | FarmExc's own trades; public wholesale prices (FAO FPMA, national markets, USDA AMS) |
| Logistics | Live freight quotes; distance and transit time; reefer/truck availability; ports; border and phytosanitary rules; tariffs |
| Quality and risk | Grade from photos; buyer rejection history; counterparty reliability |
| Shelf life | Per product × temperature × ripeness (decay curves; cold chain extends the clock) |
| Use-pathway map | What each product can become and each pathway's specs (section 11) |

## 3. The brain — five layers
1. **Early warning (forecasting).** Predict surpluses days or weeks before harvest by region and product from farmer reports, weather and price movements. Acting before harvest is the single biggest lever on shelf life.
2. **Lot valuation.** For each lot × each qualifying pathway × each destination compute net value to the farmer:
   price − harvest − packing − processing (if any, adjusted for conversion yield) − transport − duties/fees − FarmExc fee − expected spoilage (transit time vs remaining shelf life) − risk (rejection, counterparty).
   Integer money throughout (as in the exchange).
3. **Optimiser (the core).** Assign many lots to many buyers at once, respecting buyer capacity, quality specs, truck/container consolidation, deadlines and border rules. Mixed-integer / min-cost-flow optimisation with open-source solvers (e.g. Google OR-Tools), re-run every few minutes and on every new event. Food banks, humanitarian buyers and feed are always included as fallback destinations so a feasible outcome always exists.
4. **Fast-sale mechanisms.**
   - Instant offers to the top-ranked buyers ("first to accept wins", with a timer).
   - Clock auction: price steps down as the shelf-life clock runs; stops at a floor the farmer sets.
   - Split lots: part to a premium buyer, rest to a processor.
   - Standing "rescue orders": processors and buyers pre-commit to take a product at a formula price whenever surplus appears — instant matching with no negotiation.
5. **AI agents (execution).** Language-model agents send offers to buyers in their language, answer questions, gather confirmations, prepare documents (phytosanitary, EUDR), book transport through partners and track delivery. Any commitment of goods or money is confirmed by the parties; the agent never commits on their behalf.

## 4. Learning loop
Every outcome (accepted price, time to match, rejection, spoilage on arrival, buyer response rate) feeds back:
- which buyers respond to which offers (ranking learns over time),
- better shelf-life and price forecasts, and better use-pathway rules,
- better floor prices and timing.

## 5. Speed targets
- Surplus reported → valued and ranked: under 1 minute.
- First offers out to buyers: under 15 minutes.
- Matched and transport booked: within hours for fresh produce, days for durables — always inside the shelf-life clock.
- Engine is event-driven (new lot, new price, new buyer, new freight quote, clock tick) rather than batch.

## 6. The "No Harvest Wasted" sector in the platform
- **Farmer:** one button — "I have surplus / I can't sell this". Photo + quantity + location (or a voice message). Sees the best offers and the guaranteed fallback.
- **Buyer:** live feed of rescue lots filtered by product, region, grade and price; alerts; standing rescue orders.
- **Processors / food banks / humanitarian buyers:** capacity and spec profiles; automatic offers.
- **Public impact counter:** tonnes rescued, money returned to farmers, meals delivered — strong for partnerships with ministries and donors.

## 7. Fit with the current build
- Same principles as the exchange: integers, event sourcing, PostgreSQL (+ geo extension for distances), simulation mode first (simulated lots and buyers) until licensed partners handle real money (ARCHITECTURE D1).
- Uses the outreach database (ministries, co-ops, unions) for supply, and the research files for demand and loss data.
- Cost note: the optimiser and forecasting run free on the existing server; language-model agents need a paid AI API — an owner decision on budget when that stage comes.

## 8. Build stages
| Stage | What | Value |
|---|---|---|
| v0 | Lot intake (incl. WhatsApp/voice), shelf-life clock, use-pathway map (first products), net-value ranking with entered freight costs, manual offer sending with human approval | Works from day one with few users |
| v1 | Optimiser with consolidation and fallback destinations; instant offers and clock auction; standing rescue orders; live freight quotes from partners | Scale and speed |
| v2 | Early-warning forecasting; AI agents for offers, documents and logistics booking; tracking | Act before harvest; 24/7 operation |
| v3 | Learning loop, buyer ranking, price and freight indices from rescue trades | Gets smarter with every deal |

## 9. Success metrics
Tonnes rescued; % of normal price returned to the farmer; median time-to-match vs remaining shelf life; spoilage on arrival; buyer repeat rate; share of lots that needed a fallback destination.

## 10. Risks and safeguards
Quality disputes (photo grading + inspection partners), food safety and border rules per corridor, payment risk (escrow via licensed partner), trust (transparent pricing, farmer sets floor price, no hidden fees), data rules (farmer owns data; only aggregated data shared).

## 11. Use-pathway map (product knowledge base)
For every product, a structured map of what it can become and what each use requires. The engine evaluates all pathways at once (fresh destinations and every processing route) and keeps only those the lot qualifies for.

Example — potatoes:
| Pathway | Requirements | Yield / conversion | Typical buyers |
|---|---|---|---|
| Fresh table / export | Size and appearance grade, skin finish, phytosanitary status | ~100% minus grading-out | Wholesalers, importers, retailers |
| French fries / chips (crisps) | Suitable varieties, high dry matter, low reducing sugars, size | Plant-specific | Fries and crisp processors |
| Flakes, flour, starch | Most grades and sizes accepted | Product-specific dry-matter conversion | Dehydration and starch plants |
| Food banks / humanitarian | Safe, edible, shelf life covers distribution | — | Food banks, WFP local tenders |
| Feed / biogas / compost | Anything left | — | Livestock farms, biogas plants |

Why it matters: potatoes held in cold storage at low temperatures accumulate sugars and brown when fried, so chip and fry plants reject them; for such lots the right pathway is flakes/flour/starch, not crisps. Without this knowledge the engine would offer to the wrong buyer and get rejected.

Each map entry stores: specs (hard rules and preferences), conversion yield, processing cost range, processors with location and capacity, seasonality, and the data the farmer must provide (variety, storage temperature, photos, lab values if available). The map starts from public specs and processor requirements and is refined by every accepted/rejected offer.

## 12. Logistics engine (the "best in the world" part — built on partners, not trucks)
- **Live freight pricing:** quotes from forwarders, carriers and digital freight platforms (road, ocean, rail, air for high-value perishables) fed straight into net-value calculation; no fixed assumptions.
- **Consolidation:** combine many small lots (several farms, several cold stores) into full trucks or containers; pick-up routing.
- **Mode and equipment by the clock:** reefer vs ventilated vs dry; temperature setpoints per product; choose the fastest affordable mode that still beats the shelf-life clock.
- **Corridor rules:** phytosanitary requirements, import permits, tariffs and banned substances per origin–destination pair; documents generated automatically.
- **Booking and tracking:** booking through partners, shipment tracking, temperature logs, arrival inspection linked to the existing escrow flow (goods_in_transit → inspected → released/disputed).
- **Freight index:** every quoted and booked route feeds FarmExc's own freight indices (already modelled as the FX-RFR reefer route index on the exchange).
- **Today in the build:** escrow with goods-in-transit and inspection, digital warehouse receipts, and the FX-RFR index contract exist. Not yet built: freight quotes, carrier/forwarder integration, route-and-cost calculator, booking, tracking, transport documents.

## 13. Worked example
See `research/worked-example-bangladesh-potatoes.md` (Dec 2026): ~1 Mt potatoes stranded in Bangladesh cold storage; landed cost to Malaysia US$0.19–0.26/kg vs importer price ~US$0.28–0.30/kg — ocean freight decides viability; processing (flakes/flour) inside Bangladesh likely best for lower grades.

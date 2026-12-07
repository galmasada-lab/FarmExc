# FarmExc — Lessons from failed and struggling agri platforms (v1, 2026-12-06)

Purpose: learn from comparable platforms that failed or nearly failed, and turn it into rules for FarmExc. Read together with `research/revenue-streams.md`.

## Case files

| Company | What it was | What happened | Root cause |
|---|---|---|---|
| **Gro Intelligence** (US/Kenya, 2012–2024) | AI agri-data platform for food companies, investors, governments; ~$117M+ raised | Founder-CEO replaced Feb 2024, 60% layoffs, shut down mid-2024 after a bridge round | Product–market mismatch; no single "killer" use case while selling to many client types; chased bespoke consulting-like projects instead of a repeatable product; most revenue from one client (Unilever); no CFO until late, weak financial reporting |
| **Indigo Ag** (US) | Microbials → grain marketplace & logistics → carbon credits; ~$1.2–2B raised | Valuation reportedly fell ~94% ($3.5B → ~$200M, 2023); repeated layoffs; services cut by half | Pivoting between many models, none with sustainable unit economics; operational failures with farmers (messy paperwork, night pickups, missing loads); incumbents (Cargill, ADM, co-ops) built their own tools |
| **Farmers Edge** (Canada) | Precision-ag data subscription platform | IPO 2021 → penny stock → taken private at ~99% below IPO price | Could not retain subscribers; acres on platform fell from ~19M (2021) to 6.6M; sales often gave the **first year free** and customers did not stay |
| **Twiga Foods** (Kenya) | B2B fresh-produce marketplace + own logistics; ~$185M raised | Repeated restructurings, 300+ job cuts, unpaid suppliers, administration Aug 2026 | Lost money on every delivery; asset-heavy in-house logistics; scaled before unit economics worked |
| **FBN** (US) | Farmer network + inputs marketplace + finance | Survived, but layoffs, leadership exits, restructuring to asset-light; dropped $700 membership | Membership revenue was minimal; incumbents' distribution power; trust issues around data |
| **Thin exchanges** (ICE Canada grain contracts, ZAMACE Zambia, TMX AgriClear cattle 2015–2018, Tokyo rice futures) | Grain/cattle/rice trading venues | Closed or withered | No liquidity: participants already comfortable with existing cash markets; a few big players dominate; low and erratic volumes |
| **Sector-wide 2025** | 18+ agtech shutdowns analysed (Univ. of Nebraska) | Wave of failures on all continents | Economic burden of the solution vs farmers' ability to pay; unclear or small ROI vs subscription cost and data-entry burden; capital extends runway but does not fix economics |

## Golden rules for FarmExc

1. **One killer use case first, then expand.** Launch with one clear job done better than anyone (e.g. "sell my harvest to verified buyers at a transparent price" in 1–2 corridors), not "the OS for agriculture" on day one.
2. **Liquidity before breadth.** An exchange with 21 thin contracts is weaker than one with 3 liquid ones. Concentrate launch on a few products and regions where we can seed both sides (farmer unions + exporters), and measure fill rate and spread.
3. **Build a product, not a consultancy.** Say no to bespoke projects that don't become repeatable product features. Every enterprise deal must reuse the standard data/product.
4. **Partner with the incumbents' ecosystem, don't declare war on it.** Co-ops, farmer unions, ministries, traders and exporters are distribution and liquidity. Make them buyers and partners (our outreach DB is the start).
5. **Farmer trust is the asset.** Clear data terms: the farmer owns their data; only aggregated/anonymised data is sold; opt-in for anything else. One trust scandal can end adoption.
6. **Asset-light, positive unit economics.** No own trucks, warehouses or inventory; partner logistics, inspection, escrow and finance. Each matched deal must be profitable on its own before scaling spend.
7. **Fast, visible ROI with near-zero effort for the farmer.** Report production by voice/WhatsApp in the local language through the AI assistant; show a better price or a buyer within days.
8. **The free first year must not become a cliff.** Farmers Edge's free first year did not retain users. Measure monthly active farmers and repeat deals from month 1; plan what stays free (farmers) and who pays (buyers/institutions) before the year ends.
9. **No single customer above ~20% of revenue.** Gro died largely on one big client.
10. **Operational excellence over feature count.** Paperwork, payments and deliveries must work every time (Indigo lost farmers on missing loads).
11. **Financial discipline.** Monthly P&L and runway from day one, a finance owner early, cheap infrastructure (current Hetzner choice), no big hiring ahead of traction.
12. **Focus beats pivots.** Change tactics, not the core promise. Indigo's repeated model changes destroyed value.
13. **Regulation first for money.** Real-money trading, escrow, lending only with licensed partners (ARCHITECTURE D1).

## Metrics to watch from launch (kill-or-double-down signals)
- Weekly active farmers and buyers; % farmers reporting supply each season.
- Matched deals per week, repeat-deal rate, average time-to-match.
- Exchange liquidity per product: fill rate, bid–ask spread, number of active counterparties.
- Revenue concentration (top customer %), paying-customer retention, CAC vs LTV.
- Cash runway in months.

## Sources
AgFunderNews ("Ag insights platform Gro Intelligence is closing down"); TechCabal; Semafor; Startup Graveyard Africa; AgFunderNews & Bloomberg on Indigo Ag; Farms.com/WSJ on Indigo operations; The Logic on Farmers Edge; Dealroom, TechCrunch, Techpoint on Twiga Foods; AgFunderNews on FBN membership; Western Producer on ICE grain contracts; Grainews on AgriClear; AgEcon on ZAMACE; Univ. of Illinois on Tokyo rice futures; AgTechNavigator & Silicon Prairie News on Chandra & Lal (UNL) 2025 shutdown study.

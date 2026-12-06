# FarmExc — Revenue Streams Research (v1, 2026-12-06)

> **Status for the build:** reference material for post-launch monetisation. It does **not** add tasks to Phases 1–4 in PROGRESS.md. See ARCHITECTURE.md D10 for what the build must keep possible now. The master copy lives in the claude.ai FarmExc project (`research/revenue-streams.md`).

Purpose: map every realistic revenue source for FarmExc beyond farmer membership, who already pays for it today, and how much — so each stream can be switched on once the platform is live and holds data.

## תקציר בעברית
- **דמי חבר לחקלאים הם לא מקור ההכנסה.** FBN, הרשת הגדולה בצפון אמריקה, ביטלה דמי חבר של $700 לשנה, ולדבריה ההכנסה מהם הייתה זניחה. ההחלטה של גל, שנה ראשונה בחינם, נכונה. כנראה כדאי להשאיר את החקלאים בחינם גם בהמשך, ולגבות מכל השאר.
- **מקור ההכנסה הגדול הוא מכירת מידע ומודיעין שוק לגופים:** סוחרים, יצואנים, יבואנים, יצרני מזון, בנקים, קרנות, ממשלות. השוק הזה מוכח: חטיבת הסחורות של S&P Global הכניסה $2.14 מיליארד ב-2024, ו-87% מזה ממנויים.
- **עוד מקורות הכנסה:** עמלות על עסקאות ותשלומים מאובטחים, רישוי מידע לקרנות גידור, מודעות נדל"ן חקלאי, הובלה, תוכנה לעמידה ברגולציה של האיחוד האירופי (EUDR), פרסום ומימון.
- **תרחישים לשנה השלישית אחרי ההשקה (הנחות, לא תחזית):** בערך $2.1M בתרחיש השמרני, $12.9M בתרחיש הבסיס, $46M בתרחיש השאפתני.
- **אזהרה:** Gro Intelligence, פלטפורמת מידע חקלאי שגייסה כ-$120M, נסגרה ב-2024. מידע לבד, בלי מוצר שאנשים משתמשים בו ובלי מסחר, זה מודל מסוכן.

## 1. Proof that the market pays for agricultural data
| Signal | Figure | Source |
|---|---|---|
| S&P Global Commodity Insights revenue 2024 | $2,142M; 87% subscriptions; $103M "usage-based royalties" from licensing price assessments to exchanges | S&P Global FY2024 annual report (SEC) |
| Agriculture analytics market | ~$3.6B (2025) → $9.9B (2033), 13.8% CAGR (estimates vary $2.9–7.4B by firm) | Grand View Research; DataM; Precedence |
| Alternative data spend by investment managers | $2.8B in 2025 (+17%); avg buyer ~$1.6M/yr across ~20 vendors ≈ $80k per dataset; large multi-strat funds ~$5M/yr | Neudata via Hedgeweek / Business Insider |
| Tridge (closest comparable: agri-food intelligence + B2B trade) | Tridge Eye Business $249/month per seat; enterprise "Tridge Intelligence" reported $5k–25k/yr; last reported revenue $89M (2021, mostly fulfillment); $2.7B valuation 2022 | tridge.com pricing; multiples.vc; business-model blog (secondary) |
| Price-reporting agencies (Fastmarkets/AgriCensus, Expana/Mintec) | Priced per user per year, quote-only; 800+ daily grain/oilseed prices + API in AgriCensus package | agricensus.com; datarade (Expana: no public pricing) |
| Retail market-report subscriptions | StoneX reports $25–50/month; FBN Market Intelligence $199/quarter; Mercaris organic report $199/month | shop.stonex.com; fbn.com; DTN/Mercaris release |

## 2. Revenue streams — who pays, evidence, how FarmExc captures it

### 2.1 Market-intelligence subscriptions (B2B) — **largest, start first**
- **Payers:** exporters, importers, traders, food manufacturers' procurement teams, retailers, feed mills, processors, consultancies.
- **What they buy:** live prices by origin/grade, supply forecasts (FarmExc's farmer-reported production = unique "future supply" data), trade flows, buyer/seller discovery.
- **Price anchors:** $249/seat/month (Tridge Eye Business) → $5k–25k/yr enterprise; PRA subscriptions per user/year.
- **FarmExc model:** Free tier (read) → Pro ~$150–300/seat/month → Enterprise $10k–50k/yr (multi-seat, API, custom reports).

### 2.2 Data licensing, API and benchmark royalties
- **Payers:** hedge funds/CTAs, banks' commodity desks, commodity exchanges, insurers, ag-input companies, research firms.
- **Evidence:** S&P earns ~$100M/yr licensing price assessments to exchanges; alt-data buyers pay ~$80k per dataset on average; commodity price APIs sell from ~$50 to ~$5,000/month and real-time level-1 feeds ~$45k/yr.
- **FarmExc angle:** aggregated, anonymised production-intention and price datasets (never personal data); later, FarmExc price indices referenced in contracts → royalty income.

### 2.3 Governments, multilaterals, development programmes
- **Payers:** ministries of agriculture, FAO, WFP, World Bank-funded projects, IFAD, regional bodies (EU, AU, ASEAN).
- **Evidence:** FAO (FPMA, AMIS), World Bank and WFP all operate market-price monitoring systems and buy services through formal RFPs; FAO's own market-information-system guidance discusses commercial fund-raising for sustainability. Contract values not public — estimate $50k–500k per project.
- **FarmExc model:** country dashboards / early-warning feeds licensed to ministries; project contracts via tenders; also a strong *partnership* channel (ministries push farmers to register).

### 2.4 Transaction fees, escrow and trade assurance
- **Evidence:** Tridge Pay escrow 0.1–0.7% (≈0.5% total, split buyer/seller); Agri Marketplace charges both buyer and seller only after a completed deal; traditional cross-border agri payments can exceed 3% and take days.
- **FarmExc model:** 0.3–1% success fee on matched deals + escrow fee; verified-trader badge (paid KYC).
- Note: real-money trading/escrow requires licences/partners (bank, licensed escrow). Current build stays simulation-only (ARCHITECTURE D1).

### 2.5 Finance and insurance (embedded / referral)
- **Evidence:** FBN Finance has extended ~$3B in financing to growers; insurers need yield/weather data for index insurance (World Bank GFDRR).
- **FarmExc model:** referral/origination fees from lenders and insurers; data partnerships for underwriting (aggregated, opt-in).

### 2.6 Agricultural land listings
- **Evidence:** LandSearch: first listing free, Essential $349 (6 months), renewal $199, Premium +2% at close; Land Report premier listings $3,500–5,000/month, newsletter sponsorship $10,000/month; AcreTrader (farmland investing) 0.75% annual + ~2% closing + ~5% sale fee.
- **FarmExc model:** free basic listing → paid featured listings ($200–500) → broker subscriptions → success fee on investor deals (later, licensed).

### 2.7 Logistics / freight matching
- **Evidence:** brokerage gross margin typically 10–20% per load, net 3–8%; digital freight brokerage ~$6B globally.
- **FarmExc model:** commission on freight booked through partner carriers/forwarders (fits the FX-RFR reefer-freight index).

### 2.8 Compliance & traceability SaaS (EUDR and similar)
- **Evidence:** EUDR requires plot-level geolocation, risk assessment and due-diligence statements; SMEs carry the same obligations; dozens of vendors sell this (pricing "on request").
- **FarmExc angle:** farmers already report origin/plots → sell compliance packs to EU importers of coffee, cocoa, soy, palm, cattle, rubber, wood. $5k–25k/yr per importer (assumption).

### 2.9 Advertising, sponsored content, events
- **Payers:** seed, crop-protection, fertilizer, machinery companies, banks.
- **Evidence:** DTN/Progressive Farmer sells full-funnel ag advertising on a 6.8M+ audience and farmer-segment targeting; DTN also sells FarmMarket data (3M+ US farmer profiles) to marketers.
- **FarmExc model:** contextual ads and sponsored market reports by country/crop; webinars; later an annual summit.
- Caution: no sale of individual farmer data; only aggregated or opt-in audiences.

### 2.10 Farmer membership (premium tier, later)
- **Evidence:** FBN dropped a $700/yr membership to free; membership revenue had been "de minimis".
- **Recommendation:** keep farmers free (first year free is decided); optional premium (advanced price alerts, AI advisory) ~$5–20/month in richer markets only.

## 3. Illustrative revenue scenarios (year ~3 after launch)
All volumes and prices below are **assumptions** for planning, not forecasts.

| Stream | Unit assumption | Conservative | Base | Ambitious |
|---|---|---|---|---|
| Pro intelligence | $3,000/yr × 300 / 1,500 / 5,000 | $0.90M | $4.50M | $15.00M |
| Enterprise intelligence | $15,000/yr × 20 / 100 / 300 | $0.30M | $1.50M | $4.50M |
| Data licensing / API | $50,000/yr × 3 / 15 / 40 | $0.15M | $0.75M | $2.00M |
| Government / institutions | $150,000 × 1 / 5 / 15 | $0.15M | $0.75M | $2.25M |
| EUDR / traceability SaaS | $10,000/yr × 10 / 100 / 400 | $0.10M | $1.00M | $4.00M |
| Transaction fees | 0.5% of GMV $20M / $200M / $1B | $0.10M | $1.00M | $5.00M |
| Land listings | $349 × 500 / 3,000 / 10,000 | $0.17M | $1.05M | $3.49M |
| Freight commission | 10% of $1M / $10M / $50M | $0.10M | $1.00M | $5.00M |
| Advertising & sponsorship | assumption | $0.10M | $0.80M | $3.00M |
| Finance / insurance referrals | assumption | $0.05M | $0.50M | $2.00M |
| **Total** | | **≈ $2.1M** | **≈ $12.9M** | **≈ $46.2M** |

## 4. Target buyer groups
1. Commodity traders & exporters/importers.
2. Food & beverage procurement teams, retailers.
3. Hedge funds / commodity desks / CTAs (alt-data buyers).
4. Commodity exchanges & price-index users (licensing).
5. Ministries, FAO/WFP/World Bank programmes.
6. Banks, ag lenders, insurers, reinsurers.
7. Input companies & machinery makers (advertising, sponsorship).
8. EU importers subject to EUDR.
9. Land brokers, farmland funds.
10. Freight forwarders and inspection/certification firms (partners).

## 5. Lessons and risks
- Gro Intelligence (agri data, ~$120M raised) shut down in 2024: fundraising plus product-market-fit failure. → Tie data to daily workflow (trading, matching, compliance), not reports alone.
- Price anchors at the top end are quote-only (PRAs, Expana); expect long enterprise sales cycles.
- Personal-data rules: monetise aggregated/anonymised data and opt-in audiences only.
- Real-money features (escrow, payments, lending, land investing) need licences or licensed partners.

## 6. Recommended activation order
1. Launch: free farmers + free buyer read access; collect supply data.
2. +3–6 months: Pro/Enterprise intelligence, featured land listings, sponsored reports.
3. +6–12 months: API/data licensing, government dashboards, EUDR packs.
4. +12 months (with partners): escrow/transaction fees, finance & insurance referrals, freight.

## Sources
S&P Global FY2024 Form ARS & 2025 10-Qs (sec.gov); Grand View Research agriculture analytics; Neudata / Hedgeweek / Business Insider alt-data spend; Lowenstein Sandler 2025 alt-data report; tridge.com/about/data-intelligence-pricing; pay.tridge.com; multiples.vc (Tridge); agricensus.com/subscribe; shop.stonex.com; fbn.com market intelligence; AgFunderNews (FBN free membership; Gro Intelligence); fbn.com/community/blog (FBN Finance); landsearch.com/sell; Land Report 2026 media guide; AcreTrader reviews; procurementtactics.com (commodity API pricing); FreightWaves / ATS (freight margins); SAP & Tracextech (EUDR obligations); DTN media kit & FarmMarket data; FAO markets-and-trade; World Bank data & GFDRR agricultural insurance.

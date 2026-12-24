# Official agricultural data feeds (historical + live)

Researched 2026-12-18. Question from the owner: which of the bodies in the outreach database
(Supabase `worldsift`, schema `farmexc`: 166 ministries, farmer bodies, 74 WFP offices, boards)
are official/regulated publishers whose data FarmExc can use, both to **backfill history** and
to **stay current** ("hand on the pulse"), and where each plugs into the platform.

Short answer: farmer unions, co-ops and food banks do not publish usable data feeds. The value
sits in about **15 official publishers**: a handful of global bodies that already aggregate the
ministries of all 166 countries, plus the national statistics/market-news systems of the big
pilot countries. Most are free; some need a free key (an owner signup, D7 still holds: zero cost).

Licence rule for every source: store the source and licence per row, show the credit line on
the site (same pattern as `GET /api/v1/agdata/sources`), never imply endorsement. Rows marked
**verify** still need a licence read before going live.

## Tier 1 — global, covers every country in the database

| Publisher (regulated body) | What | History / freshness | Access | Licence (commercial) |
|---|---|---|---|---|
| FAO – FAOSTAT | Production (QCL), producer prices (PP), trade (TCL), food balances, land use | 1961→, yearly | Bulk CSV zips + FAOSTAT API, no key | CC BY 4.0 + FAO terms: credit, no endorsement, not "for promotion of a commercial enterprise". Using it as reference data inside the product is fine; don't put FAO in ads |
| FAO – GIEWS FPMA tool | Retail/wholesale staple prices, ~100 countries, ~1,500 series | 2000s→, monthly (some weekly) | Tool export + API | FAO DB terms (as above) — **verify** per-series third-party notes |
| FAO Food Price Index | World food / cereals / oils / dairy / meat / sugar index | 1990→, monthly (1st Friday) | CSV/XLS | FAO terms |
| WFP – VAM market prices (HDX "Global WFP food prices", Data Bridges API) | Local market prices of staples in ~90 food-insecure countries, many sub-national markets | 1990→, monthly (HDX file), weekly in some via Data Bridges | HDX CSV no key; Data Bridges API needs a WFP key | **CC BY-IGO** (HDX) — commercial OK with credit. This is the data behind the 74 WFP offices in our database |
| World Bank – Pink Sheet (CMO) | Monthly world prices: wheat, maize, rice, soy, coffee, cocoa, sugar, oils, beef, chicken, fertilizers | 1960→, monthly (2nd business day) | XLSX, no key | CC BY 4.0 |
| AMIS (G20, hosted by FAO) | Market Monitor: wheat, maize, rice, soy balances and outlook | monthly report | PDF + data tables | FAO terms; parts come from IGC (paid) — **use only the FAO/USDA-sourced numbers** |
| GEOGLAM Crop Monitor | Crop condition maps per country (favourable / watch / poor) | monthly | Web maps + downloadable layers | **verify** |
| FEWS NET (USAID) | Food-security outlook, staple prices, cross-border trade in Africa/C. America/Asia | 2000s→, monthly | FEWS NET API (public endpoints) | Attribution policy, no endorsement; some third-party series not redistributable — **verify**; note: programme status uncertain after 2025 US aid cuts |
| UN Comtrade | Bilateral trade by HS code | 1962→, monthly/yearly | API: free tier needs a key | **Restricted**: commercial API/redistribution of raw records needs a paid licence. OK only as transformed indicators (shares, rankings) or < 100k records. Keep using it as today (trade_flows seed) |

## Tier 2 — national publishers in the pilot countries (best live data)

| Country (ministry in DB) | Publisher | What | Freshness | Access | Licence |
|---|---|---|---|---|---|
| US (USDA) | **AMS Market News (MyMarketNews API)** | Daily/weekly terminal, shipping-point and auction prices: fruit, veg, grain, livestock, dairy | daily | Free API key | US public domain |
| US (USDA) | **NASS Quick Stats** | Crop progress & condition (weekly, Apr–Nov), production, acreage, prices received | 1866→, weekly | Free API key | Public domain |
| US (USDA) | **FAS PSD + WASDE** | World supply & demand by country/commodity (production, stocks, trade forecasts) | 1960→, monthly (WASDE day) | Free API key (PSD); WASDE files no key | Public domain |
| US (USDA) | ERS, FAS GATS | Costs, farm income; US trade | monthly/yearly | Bulk/no key | Public domain |
| EU 27 (ministries DE/FR/ES/IT/NL…) | **European Commission Agri-food Data Portal** | Weekly EU prices per member state: cereals, oilseeds, beef, pig, poultry, eggs, dairy, fruit & veg; production; trade | 2000s→, weekly | REST API (`agridata.ec.europa.eu/api`), no key | EU reuse decision 2011/833 (commercial OK with credit) — **verify** wording |
| EU 27 | Eurostat | Crop production, prices, farm structure | yearly/monthly | SDMX/JSON API, no key | Commercial reuse OK with credit |
| IN (Agriculture & Farmers Welfare) | **Agmarknet via data.gov.in** | Daily wholesale min/max/modal prices + arrivals, ~3,000 mandis, 300+ commodities | daily | data.gov.in API, free key | Govt Open Data Licence India (commercial OK with credit) |
| BR (MAPA) | CONAB + IBGE (SIDRA) | Crop survey (safra) estimates, prices, stocks; IBGE production | monthly | Open data portals + SIDRA API, no key | Open data — **verify** |
| AR (SAGyP) | MAGyP open-data portal | Crop estimates (weekly), production series | weekly | CSV, no key | CC BY 4.0 — **verify** |
| CA (AAFC) | Statistics Canada + AAFC market info | Production, stocks, farm prices | monthly | StatCan WDS API, no key | Open Government Licence – Canada (commercial OK) |
| AU (DAFF) | ABARES | Crop report, commodity outlooks | quarterly | XLSX | CC BY 4.0 |
| MX (SADER) | SIAP (production) + SNIIM (wholesale prices) | Monthly production; daily central-market prices | daily/monthly | Web/CSV | Libre Uso MX (commercial OK) — **verify** |
| UA (Minagro) | Ukrstat / data.gov.ua | Harvest progress, production | yearly/seasonal | CSV | Open — **verify** (wartime gaps) |
| IL (MoAG, Plants Board) | MoAG wholesale price reports, CBS | Wholesale fruit/veg prices; production | weekly | Web reports | **verify** |
| KE, NG, MA, TR | KAMIS (KE), NBS (NG), Morocco ministry, TÜİK (TR) | Prices / production | irregular | Web | **verify**; WFP + FAO cover KE/NG better |

Not useful as data feeds: farmer unions, co-ops, chambers, food banks, importers (they stay in
outreach). Paid/closed (skip, D7): IGC Grain Market Report, Euronext/CME/SAFEX real-time
futures, S&P/Argus/Kpler. CME/Euronext settlement prices published with delay may be quotable —
**verify** before any use.

## Built (December 2026)

Package `server/internal/marketintel`, page `/markets/official/` (main navigation "Official prices").

| Source id | On | Key (env) | Sync | First sync reaches back to |
|---|---|---|---|---|
| `eu-agrifood` | `FARMEXC_OPEN_DATA=live` | none | daily (weekly data) | 2010 |
| `wfp` | live | none | weekly (monthly data, every WFP country (~100) by default; `FARMEXC_WFP_COUNTRIES` narrows it, `all` = every one) | 1990s |
| `fao-ffpi` | live | none | daily (monthly index) | 1990 |
| `worldbank-pink` | live | none | weekly (monthly prices; file link read from the commodity-markets page) | 1960 |
| `usda-nass` | live + key | `FARMEXC_USDA_NASS_KEY` | daily (weekly condition, good+excellent %) | 2000 |
| `usda-psd` | live + key | `FARMEXC_USDA_FAS_KEY` (api.data.gov) | daily (world production, trade, stocks) | 2000 |
| `usda-mmn` | live + key | `FARMEXC_USDA_MMN_KEY` (My Market News profile) | every 12 h (daily cash prices; reports in `FARMEXC_USDA_MMN_REPORTS`, default Iowa and Illinois grain bids, Louisiana/Texas export bids, Kansas City wheat, national cattle/beef, Los Angeles terminal vegetables) | 1 year |
| `agmarknet` | live + key | `FARMEXC_DATA_GOV_IN_KEY` | every 6 h (today's mandi prices only, so FarmExc's own history starts on day one) | go-live |

- Storage: `ref_observations` (one row per observation, value in hundredths, upserted) and
  `ref_sync` (last good sync, rows, problem). Later syncs look back a window so revisions land.
- API (public, read-only): `GET /api/v1/official/commodities`, `/official/prices?commodity=wheat`
  (latest + previous per series), `/official/history?source&country&market&item&stage&unit`,
  `/official/sources` (licence, credit, last sync).
- Server: `farmexcd marketintel-sync [source]` syncs now and prints the result;
  `sudo farmexc-set-keys` section E takes the three keys and runs it.
- Keys: NASS and api.data.gov keys were requested for gal@farmexc.com on 18 Dec 2026 (sent by
  email). My Market News account made by the owner via Login.gov on 18 Dec 2026 (key in My
  Profile). data.gov.in dropped for now: its sign-in sends SMS only to Indian numbers.
- My Market News reports differ in their columns: the parser tries the common price columns and,
  if a report has rows but none of them, `marketintel-sync usda-mmn` fails naming the report's
  columns, so the slug list or parser can be fixed after the first live run.
- Not yet: charts on the page, wiring into the price forecast, supply board, rescue price floor
  and price alerts (next steps below).

- **Exchange rates** (`server/internal/fx`, `GET /api/v1/fx`, 21 Dec 2026): ECB euro reference rates (official, daily, about 30 currencies) plus open.er-api.com (free, no key, daily, about 160 currencies, attribution "Rates By Exchange Rate API"); ECB wins where both have a currency. Stored per day in `fx_rates` as units per US$ × 1,000,000; conversion is integer with ISO 4217 minor digits. Country → currency table for 249 countries. Fetched only with `FARMEXC_OPEN_DATA=live`. The web side (`web/lib/fx.ts`, `web/lib/units.ts`) shows prices in the reader's currency and local unit (kg, tonne, quintal, 50/60/90 kg bags, arroba, crates, lb, cwt, bushels per crop).

## Where each plugs into FarmExc

New package `server/internal/marketintel` (sibling of `agdata`, same rules: env flag
`FARMEXC_OPEN_DATA=live`, cache, `problems` list, credits endpoint). Two jobs:

1. **Backfill (one-off, then yearly)** — `farmexcd marketintel-backfill`: loads FAOSTAT QCL/PP,
   World Bank Pink Sheet, WFP HDX prices, FAO FPI into Postgres tables
   `ref_price_series(source, country, market, commodity, unit, currency, period, value_minor)`
   and `ref_supply_series(source, country, commodity, year, metric, value)` (integers, D3;
   commodity names mapped to `refdata` commodities). This becomes FarmExc's own history.
2. **Pollers (live)** — USDA AMS daily, Agmarknet daily, EU portal weekly, NASS crop condition
   weekly, WFP monthly, Pink Sheet monthly, FAO FPI monthly, PSD/WASDE monthly. Each writes new
   rows and emits a `marketdata` event so the site updates live (`marketdata/hub.go`).

Surfaces (owner wants everything visible on the site, not API-only):

| Feature | Uses |
|---|---|
| `/markets/` — "official reference price" line next to each FarmExc book, with history chart | Pink Sheet (world), EU portal / AMS / Agmarknet / WFP (local) |
| Price forecast (backlog) | Backfilled history + WASDE/PSD stocks-to-use + `agdata` weather risk |
| Supply board / "where is supply coming" | FAOSTAT production, NASS/GEOGLAM crop condition, CONAB/MAGyP estimates |
| No Harvest Wasted (rescue) price floor and buyer routing | Local wholesale price (Agmarknet, EU, WFP market) → suggested floor; FAOSTAT trade → which country imports this crop |
| Alerts (same mechanism as `rescue/weather.go`) | Price spike/drop vs 4-week average; crop condition drops to "poor"; WASDE revision |
| Assistant (later) | All of the above as grounded answers with credit lines |
| Outreach messaging | Per-country hook: "your tomato wholesale price fell 18% this month" from official data |

## Order of work

1. No key, biggest coverage: World Bank Pink Sheet, FAO FPI, WFP HDX prices, FAOSTAT bulk, EU
   agri-food portal, Eurostat. Backfill + `/markets/` reference line.
2. Free keys (owner signs up — ask first): USDA MyMarketNews, NASS Quick Stats, FAS PSD,
   data.gov.in. Keys go in via `sudo farmexc-set-keys` (new section).
3. National portals marked **verify**, then alerts and forecast.

## Food index and country pages (19 Dec 2026)

- `/food-index/`: FAO Food Price Index (headline, month and year change, monthly chart, five
  food groups), World Bank Pink Sheet world food prices, WFP local prices (countries covered,
  biggest monthly rises and falls). Published figures only.
- `/countries/` and `/countries/?c=KE`: per country, official series grouped by commodity,
  weather and crop-risk alerts for a farm region (`web/lib/regions.ts` FARM_POINTS), the FarmExc
  contracts for the country's crops (simulated), open rescue lots and the organisations with a
  farmer invite link.
- Both pages in the assistant's 7 languages (en, sw, fr, he, ar, es, pt; `web/lib/regionsI18n.ts`),
  chosen with `?lang=` or the picker, remembered in the browser.
- API: `/official/prices` now also takes `source` or `country` without `commodity`;
  `GET /api/v1/official/countries` (coverage per country); `GET /api/v1/farmer/orgs?country=KE`
  (active invites: name, join link, WhatsApp link, farmers joined; no outreach ref or account).

## Product pages (19 Dec 2026)

`/products/` lists every item of FAOSTAT "Production: Crops and livestock products" with data
since 2020: 299 products (crops, live animals, meat, dairy, eggs, honey, wool, oils, sugar, wine,
beer and FAO's group totals), each at `/products/{slug}/`, and each producing country at
`/products/{slug}/?c=XX` (21,948 pairs, all in `sitemap.xml`). Country pages list what the
country produces, linking back.

- Figures: two more marketintel sources, `faostat-qcl` (production, area, yield, animal numbers)
  and `faostat-pp` (producer prices, USD/t), CC BY 4.0, no key, on with `FARMEXC_OPEN_DATA=live`.
  Bulk zips from `bulks-faostat.fao.org` (`FARMEXC_FAOSTAT_URL`), downloaded only when FAO's
  `datasets_E.json` shows a new release; table `ref_fao` (about 1.2 million rows since 2000,
  ~20 s to load). API: `GET /api/v1/products/{faoItemCode}`, `.../countries/{cc}`,
  `GET /api/v1/countries/{cc}/products`.
- Catalogue: `web/data/products/items.psv` (slug, group, names in 7 languages, edited by hand)
  → `scripts/catalogue.py` → `catalogue.json` (adds FAO's official name, CPC code and the ISO codes
  of producing countries; no numbers). Re-run it after editing the list or once a year.
- Each page also shows the matching official market prices and USDA world supply and demand
  (`web/lib/fao.ts` ITEM_COMMODITY), FarmExc contracts (ITEM_EXCHANGE) and rescue lots (ITEM_RESCUE).
- Not yet: trade flows per country (FAOSTAT TCL is 270 MB; UN Comtrade needs a paid licence) and
  FAO food balance sheets (supply, food, feed, losses per country).

## Daily national prices (December 2026)

Owner's point (19 Dec 2026): many governments publish daily wholesale or retail prices per product.
Researched which of them are free, machine-readable and open for commercial reuse, and wired
those in. Every price is joined to its product page by FAOSTAT item code (`faomap.go`, one name
table per language: English, Chinese, Malay, Turkish, Korean), so `/products/tomatoes/` shows Taiwan's
番茄, Malaysia's TOMATO and Izmir's DOMATES side by side.

| Source id | Country | What | Freq | Licence | First run measured 19 Dec 2026 |
|---|---|---|---|---|---|
| `tw-moa` | Taiwan | Wholesale fruit and veg, 22 markets (data.moa.gov.tw FarmTransData) | daily | Open Government Data Licence 1.0 | 89,575 rows / 45 days, 53 products |
| `my-pricecatcher` | Malaysia | Retail prices from ~2,800 shops (KPDN PriceCatcher, data.gov.my); national median kept | daily | CC BY 4.0 | 1,474 rows, 35 products |
| `hk-afcd` | Hong Kong | Wholesale live pigs, cattle, chickens, eggs, vegetables (AFCD CSV, last 10 days) | daily | DATA.GOV.HK terms | 433 rows, 11 products |
| `tr-izmir` | Turkey | Izmir wholesale market (hal), ~150 fruit and veg (openapi.izmir.bel.tr) | daily | Izmir open data licence (CC BY 4.0 based) | not reachable from the build container; parser tested on the published format |
| `uk-defra` | United Kingdom | Wholesale fruit and veg, UK markets (DEFRA CSV via GOV.UK content API) | weekly | Open Government Licence v3 | 17,426 rows since 2017, 25 products |
| `eu-agrifood-sectors` | all 27 EU states | Beef, pig carcass, chicken, eggs, dairy, oilseeds, rice, olive oil (one request per state: all 27 at once is >90 MB) | weekly | EU reuse policy | 88,149 rows |
| `kr-kamis` | South Korea | KAMIS (aT) national wholesale and retail prices, ~150 products, 5 categories x 2 stages per day (`dailyPriceByCategoryList`, kg-converted) | daily | Korean public data, commercial reuse with credit | key approved 24 Dec 2026 (member id 11304); real response checked in the owner's browser: price is per the amount in the last brackets of `kind_name` (mostly 1 kg), not per `unit` (the traded package). On once `FARMEXC_KAMIS_KEY`, `FARMEXC_KAMIS_ID` are set (set-keys E5/E6) |
| `usda-mmn` (widened) | US, every state | With `FARMEXC_USDA_MMN_REPORTS` unset or `all`: every cash-market report published in the last 10 days (terminal and shipping-point produce, livestock auctions, grain bids), up to 400 | daily | public domain | needs the owner's key on the server |

`eu-agrifood` cereals now default to all 27 member states too.

API: `GET /api/v1/official/prices?fao=388[&country=TW][&freq=D]`, `GET /api/v1/official/daily`
(countries and products with a daily price in the last 14 days). Pages: product pages list
daily prices first; country pages have a "Daily market prices" block per product linking to
`/products/{slug}/?c=XX`; `/countries/` lists the countries with daily prices.

Checked and not wired (yet):

- **Colombia SIPSA (DANE)**: daily wholesale prices, SOAP web service on plain HTTP
  (appweb.dane.gov.co); next candidate, needs testing from the server.
- **France RNM (FranceAgriMer)**: daily quotes exist, but the open file on data.gouv.fr was last
  updated June 2026; the live site is not an API.
- **Japan**: e-Stat's wholesale-market survey (青果物卸売市場調査) is annual/monthly only; MAFF's
  daily market prices are published only as Power BI dashboards; the Tokyo central market open
  data (CC BY) covers FY2024 only. No daily feed, so no e-Stat key was requested.
- **India Agmarknet (data.gov.in)**: dropped (sign-in needs an Indian phone).
- **Mexico SNIIM, Kenya KAMIS, Brazil CEAGESP, Israel Plants Board, Philippines DA,
  Indonesia Panel Harga, Chile ODEPA, Argentina MCBA, Bangladesh DAM, Nepal Kalimati**:
  published as web pages or PDFs without an open-data licence statement; scraping them would
  need each licence checked first.
- **Non-EU Europe** (Norway, Switzerland, Ukraine, Serbia): no free daily feed found.

## Gap sources and cross-checking (19 Dec 2026)

Owner asked where the paid aggregator agriculturalwholesaleprices.com gets its data (it names no
source). From its own market names, start years and update lags it uses SNIIM (Mexico), USDA
Market News and NASS, Statistics Canada, FAOSTAT incl. the 1966-1990 archive, WFP in every
country, ODEPA (Chile), PriceCatcher per state (Malaysia), and single wholesale markets
(Xinfadi, Talaad Thai, Bronisze, Mercamadrid, OKAA, Joburg, CEAGESP, Kalimati). Full table:
project file `research/agriculturalwholesaleprices-sources.md`. Added:

| Source id | What | Key | First sync reaches back to |
|---|---|---|---|
| `wfp` (widened) | every country WFP publishes on HDX (88, checked 20 Dec 2026) instead of 35 | none | 1990s |
| `usda-nass-prices` | US prices received by farmers, monthly and marketing year, 23 commodities | `FARMEXC_USDA_NASS_KEY` | 1908 |
| `ca-statcan` | Canada farm product prices per province (table 32-10-0077-01), Statistics Canada Open Licence | none | 1980 |
| `cl-odepa` | Chile wholesale fruit and veg, daily, every market, CC BY (datos.odepa.gob.cl CKAN, one CSV per year) | none | 2 years (files go back to 1994) |
| `es-mercamadrid` | Mercamadrid monthly most frequent price per kg, every product, kilo-weighted over origins (datos.madrid.es CKAN, CC BY 4.0, refreshed quarterly) | none | 2019 |
| `my-pricecatcher` (widened) | median per state as well as national | none | 1 month |
| `faostat-pa` | FAOSTAT producer price archive, local currency per tonne, 1966-1990 (kept in ref_fao as `price_lcu`, not shown on product pages) | none | 1966 |

Tested on the real files 20 Dec 2026: ODEPA 2026 (UTF-8 with BOM; Fecha, Mercado, Producto,
"Variedad / Tipo", Calidad, "Unidad de comercializacion" such as "$/bandeja 18 kilos", Origen,
Volumen, Precio minimo/maximo/promedio with decimal commas) gave 9,795 daily prices for 1-11 Dec,
95% joined to a product page; rows of one market and product from several origins are
volume-weighted into one price. StatCan gave 109,756 monthly prices since 1985. Mercamadrid gave
402 product-months for Sep 2026. NASS prices received is untested until the NASS key is on the
server. If a publisher renames a column the sync fails naming the columns it found.

**Cross-check (owner's standing rule).** Every source is compared with every other source that
prices the same product (FAOSTAT code) in the same country and stage: `farmexcd
marketintel-crosscheck [days]` prints each product, the median price per kilo by source and the
spread; more than x2 is a disagreement (exit 1). The scheduled loop runs it after every round that
synced something and logs disagreements. With `FARMEXC_AWP_KEY` (free key from
agriculturalwholesaleprices.com, set-keys section G) the aggregator's latest prices are added to
the comparison, at most 40 calls a day; they are only compared, never shown or stored.

Manual check, 19 Dec 2026 (their public page vs our PriceCatcher Johor median, 16 Dec): chicken
standard 9.20 vs 8.99, chicken super 11.0 vs 11.39, green chilli 12.0 vs 11.99, red chilli Kulai
13.0 vs 12.00, red chilli Minyak 11.0 vs 10.59 MYR/kg: within 8%, and they round to 3 digits.

Licence check of the rest:

- **Mexico SNIIM**: HTML pages only, "free to the public", no licence or reuse statement. Not
  wired; ask Secretaría de Economía, or use only via WFP/FAOSTAT.
- **Mercamadrid**: CC BY 4.0 on datos.madrid.es, wired (`es-mercamadrid`).
- **Next candidates with open licences**: Brazil CONAB Prohort (covers the CEASAs incl. CEAGESP), Indonesia Bapanas monthly provincial prices on data.go.id.
- **No open licence** (not wired, would need written permission): Xinfadi, Talaad Thai, Bronisze, OKAA, Joburg Market, Kalimati official site (the CC BY copy on opendatanepal.com is a community scrape, 2013-2023).

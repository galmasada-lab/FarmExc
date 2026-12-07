# Global farm-level food loss — where, what, how much, why (v1, 2026-12-06)

Purpose: FarmExc's core mission includes rescuing produce that would be dumped or left unharvested by routing it to buyers in other regions/countries with demand. This file collects the best available numbers and the causes, and names the datasets to load into Supabase (`farmexc` schema) for live routing.

## 1. Global scale
| Measure | Figure | Source |
|---|---|---|
| Lost between harvest and retail (excl. retail) | 13.3% of production in 2023 ≈ 1.31 billion tonnes/yr (13.0% in 2015) | FAO SDG 12.3.1a |
| Lost on farms (before/during/after harvest) | ~1.2 billion tonnes ≈ 15.3% of food produced | WWF & Tesco, *Driven to Waste* (2021) |
| Total uneaten (farm → home) | ~2.5 billion tonnes ≈ 40% of food produced | WWF & Tesco |
| By product group (post-harvest → retail) | Fruits & vegetables 25.4% (2023, up from 23.2% in 2015); meat & animal products 14% | FAO |
| By region | Sub-Saharan Africa 23%; LDCs 19.9%; SIDS 19.0%; North America & Europe ~10% | FAO |
| Rich countries | On-farm losses per capita are often higher in North America, Europe and industrialised Asia | WWF |

## 2. Country data points (tonnes)
| Country | Product / scope | Loss | Year | Source |
|---|---|---|---|---|
| India | Cereals 12.49 Mt; vegetables 11.97 Mt; fruits 7.36 Mt; oilseeds 2.11 Mt; pulses 1.37 Mt (harvest + post-harvest). Total value ≈ ₹1.53 lakh crore (US$18.5B), 37% of it fruit & veg. Highest rates: guava ~15%, tomato 11.6% | 2020-21 | NABCONS for MoFPI (Rajya Sabha answer; WRI India) |
| China | Post-harvest grain loss ~50 Mt/yr, ~10% loss rate (vs 3–5% world average in that study); overall FLW rates >20% | ~2015; 2024 review | Wu et al.; Xu & Shao (Frontiers 2024) |
| USA | Farm surplus of produce 16.9M tons; ~80% left in the field after harvest; ~22.5% of what was left was marketable (labour shortage, contracts already filled); ~10M tons of specialty crops never harvested | ReFED latest; WWF | ReFED; WWF *No Food Left Behind* |
| Mexico | 28 Mt/yr total FLW, of which pre-harvest 9 Mt and post-harvest 5 Mt | — | CEC via SciELO review |
| Peru | 3.3 Mt lost in agricultural production and 2.3 Mt in post-harvest handling/storage (2007–2017) | 2007–17 | SciELO review |
| Latin America & Caribbean | 12% lost post-harvest → retail; region = 20% of global losses at that stage with 9% of population | 2019 | FAO SOFA 2019 |
| South Africa | Maize 350,215 t (14.9%) | 2020/22 | APHLIS |
| Cameroon | Maize 261,034 t (17.7%), millet 87,813 t, rice 23,441 t | 2021 | APHLIS |
| Mozambique | Maize 239,589 t (17.5%), sorghum 35,398 t | 2020 | APHLIS |
| South Sudan | Maize 44,867 t (16.5%) | 2021 | APHLIS |
| EU-27 | Primary production <5 Mt (≈8% of 58 Mt food waste, 2024). **Caveat:** EU definition excludes unharvested crops, so farm loss is under-counted | 2024 | Eurostat |
| France | 1.3 Mt at primary production ≈ 0.9% of harvest (same EU definition caveat) | 2023 | SDES |
| Israel | 2.7 Mt lost across chain (39% of food, NIS 26.6B) in 2025; ~10% of agricultural output lost at the farm stage (2024 report) | 2024–25 | Leket Israel & BDO |

## 3. Live dumping events in 2026 (examples of what FarmExc should catch in real time)
- **Bangladesh (May):** bumper onion crop, prices collapsed, stored onions rotting.
- **India (Apr–May):** onions dumped at Nashik market; potatoes and tomatoes discarded after mandi price falls while retail prices stayed high.
- **Philippines (Apr):** Nueva Vizcaya farmers dumped tonnes of tomatoes with no buyers.
- **Nepal (2026):** tomatoes and cabbage left to rot; offers of Rs 5–10/kg below picking cost.
- **Zambia (Sep):** 300+ boxes of tomatoes left to rot near Lusaka; market price below transport cost.
- **Ukraine (Oct):** onions left in fields at 3–4 UAH/kg; no wholesale buyer came all season.

## 4. Why produce is dumped or not harvested (cause → FarmExc response)
| Cause | Typical products | FarmExc response |
|---|---|---|
| Price collapse / local glut: price < cost of picking + transport | Tomatoes, onions, potatoes, cabbage, citrus | Early surplus alerts from farmer reports + price feed; route to other regions/countries, processors (paste, juice, dried), feed |
| No buyer / no market access | All perishables in remote areas | Buyer matching across borders; aggregation of small lots |
| Cosmetic / grade specs (size, shape) | Fruit & veg in rich countries | "Imperfect" grade listings for processors and discount buyers |
| Labour shortage at harvest | Fruit, vegetables | Labour/harvest-service partners; sell standing crop "as is" to buyers who harvest |
| Contract already filled ("walk-by" fields) | US/EU contract vegetables | Secondary market for surplus beyond contract |
| No storage, cold chain or drying | Cereals in Africa (maize 15–18% loss), fruit & veg in South Asia | Storage/cold-chain partner listings; sell earlier at harvest |
| Pests, moulds in storage | Maize, rice, millet | Quality/inspection partners; faster sale |
| Weather/timing shocks | All | Weather-risk alerts; pre-sale/forward contracts |
| Policy / trade barriers | Varies | Compliance data (phytosanitary, EUDR) per corridor |

Physics note: very perishable surplus (ripe tomatoes, leafy greens) rarely survives long export; the best rescue is nearby markets, processors and food banks (e.g. Leket in Israel). Durable or processable products (onions, potatoes, citrus, dates, grains, pulses, frozen/dried/concentrate) are the cross-border opportunity.

## 5. Where the demand is (shortage side)
- 41 countries need external food assistance (FAO GIEWS, July 2026), 31 of them in Africa; 13 "hunger hotspots" (FAO–WFP, Jun–Nov 2026); 39 Low-Income Food-Deficit Countries (FAO, Feb 2026).
- Commercial deficit markets (importers by product) come from FAOSTAT trade matrices / UN Comtrade — to load per product.

## 6. Datasets to load into Supabase for routing (open, free)
1. **FAO Food Loss and Waste Database** — ~40,000 data points, 167 countries, 296 commodities, loss % by stage and cause (fao.org/food-loss-and-food-waste/flw-data).
2. **FAO SDG 12.3.1a Food Loss %** by country/region (also via Our World in Data CSV).
3. **APHLIS** — cereal post-harvest losses in tonnes, %, US$ by country & province, sub-Saharan Africa.
4. **FAOSTAT production + trade matrix** — convert loss % to tonnes; find importers of each product.
5. **ReFED** (US farm surplus by crop/state), **Eurostat env_wasfw** (EU), national reports (India NABCONS, Israel Leket).
6. **FAO GIEWS / FPMA** — deficit countries and domestic price spikes (where surplus is worth most).
7. News monitoring of dumping/price-collapse events → live "surplus alerts".

## Sources
FAO SDG Data Portal 12.3.1a; FAO Statistics highlights (IDAFLW); WWF & Tesco *Driven to Waste* (2021); ReFED fact sheet & Optimize the Harvest; WWF *No Food Left Behind*; USDA ERS Amber Waves (2020); Rajya Sabha PQ 267 (Feb 2025) & WRI India (NABCONS 2022); Wu et al. (rice harvest losses, China); Xu & Shao, Frontiers 2024; SciELO review of FLW in Latin America; FAO Americas (SOFA 2019); APHLIS country tables; Eurostat food waste estimates; SDES France 2023; Leket Israel / BDO reports 2024–2025 (JPost, Times of Israel, foodwastereport.leket.org); The Daily Star (Bangladesh), Outlook Business & Down To Earth (India), DZRH (Philippines), myRepublica (Nepal), Zambian Agribusiness, UA News (Ukraine); FAO GIEWS; FAO–WFP Hunger Hotspots 2026; FAO LIFDC list Feb 2026.

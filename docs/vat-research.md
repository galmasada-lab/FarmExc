# VAT on farm products: research and how FarmExc uses it

Research 21 Dec 2026 for the 122 countries FarmExc has official prices for (EU27, UK, Turkey, Ukraine and
Central Asia; Africa; Asia and the Middle East; the Americas). Data: `web/data/vat/countries.json`
(one record per country, with sources and a confidence). `web/scripts/vat-data.py` rebuilds it and the
compact `web/lib/vatData.ts` from the research files; the page is `/taxes/`.

Per country: tax name, standard rate, the rate on a retail sale of fresh produce, grain, meat/fish,
dairy, eggs, live animals, other food and non-food; how a farmer's own sale is treated; whether shelf
prices include the tax; exceptions; sources; confidence (high/medium/low).

## Rules FarmExc follows

1. Farm gate: farmers' sales are mostly outside VAT (exempt, under threshold or flat-rate scheme) and
   official farm-gate statistics are net. Nothing is taken out.
2. Wholesale: B2B, VAT recoverable, quoted net. Exception verified: ODEPA (Chile) bulletins say
   "Precios con IVA" (19%), so `cl-odepa` is treated as tax-included.
3. Retail: shelf prices include the tax (not in the US/Canada). The rate for that kind of product is
   taken out and the result marked ≈.
4. Buy & sell deals are never adjusted.

Source treatment lives in `SOURCE_TAX` in `web/lib/vat.ts`. Mercamadrid and Izmir do not state it;
assumed net (Spanish IVA on produce 4%, Turkish KDV 1%, so the error is small).

## Known gaps

The web-fetch budget ran out during research, so 43 countries are "low" confidence (shown with * on
the site), mostly in Africa, Central Asia and the Middle East. Re-check them from the tax authority or
PwC Worldwide Tax Summaries. Pending changes to watch: Colombia's 2026 tax bill (food IVA), Hungary's
announced 5% on fruit and veg, Lebanon 11 to 12%, Liberia GST to VAT on 1 Jan 2027, Nigeria's 2027
zero-rating order, Sweden's food cut ends 31 Dec 2027.

# Outside agricultural data (package `agdata`)

Free data FarmExc reads from outside, for weather risk, supply estimates and the multilingual
assistant. Background: in September 2026 the Gates Foundation and Google committed $100M to AI
tools for 200M smallholders in Sub-Saharan Africa and South Asia (TomorrowNow weather, Google's
Agricultural Understanding / Earth AI land-use layer, open speech and text data for 40+ African
languages through Masakhane and Digital Umuganda). This package plugs FarmExc into the parts of
that work that are open, plus free global sources that fill the same gaps today.

| Source | Gives | Cost / access | State |
|---|---|---|---|
| MET Norway Locationforecast 2.0 | 9-day forecast, worldwide | Free, no key. CC BY 4.0 (commercial OK with credit). Identifying User-Agent, ≤20 req/s, respect `Expires` | On with `FARMEXC_OPEN_DATA=live` (compose default) |
| NASA POWER | Observed daily weather (last 30 days), long-term rainfall normals | Free, no key, public NASA data | On with `FARMEXC_OPEN_DATA=live` |
| TomorrowNow GAP | Farm-level forecasts for Africa (NextGen, Kenya/Nigeria products, WeatherNext) | Partner account token (`Authorization: Token …`) | Off until `FARMEXC_TOMORROWNOW_TOKEN` is set — owner step |
| Google Agricultural Understanding (ALU) | Field boundaries and areas from imagery; crop predictions where monitored | Allowlisted Google Cloud project + API key | Off until `FARMEXC_GOOGLE_ALU_KEY` is set — owner step |
| WAXAL (Google Research + African universities) | Speech data, 29 languages | CC BY 4.0 / CC BY-SA 4.0 | Catalogue |
| MAFAND-MT (Masakhane) | Translation pairs, 21 languages | **CC BY-NC 4.0: non-commercial** — evaluation only, never to train a product model | Catalogue |

## API (public, read-only)

- `GET /api/v1/agdata/weather?lat=-1.2921&lon=36.8219` — forecast (local days), Africa forecast
  when TomorrowNow is on, the last 30 observed days, 30-day rain vs normal, and risk signals:
  `frost` (min ≤ 0 °C), `heat` (max ≥ 35 °C), `heavy_rain` (≥ 50 mm/day), `dry_spell` (< 2 mm over
  ≥ 7 forecast days), `drought` (last 30 days < 50% of normal, where the normal is ≥ 20 mm).
  Rules of thumb, not crop-specific advice. Temperatures in tenths of °C, rain in tenths of mm
  (no floats, D3).
- `GET /api/v1/agdata/fields?lat=18.62&lon=73.08` — fields, area and crops in the ~1 km cell;
  `available:false` with a note while the Google key is not set.
- `GET /api/v1/agdata/languages` — 39 African languages with open data, per-dataset license.
- `GET /api/v1/agdata/sources` — every source, on/off, license and the credit line to show.

Privacy: positions are rounded to 2 decimals (~1 km) before any outside call. Answers are cached
(MET until `Expires`, NASA 12 h, TomorrowNow 3 h, fields 7 days); at most 4 outside calls run at
once. A failing source is listed in `problems`; the others still answer.

## On the site and in alerts

- `/weather/` (main navigation): place buttons, typed coordinates or the browser position
  (rounded in the browser too), crop-risk list, forecast table, 30-day rain against the normal,
  satellite fields, credits, and the African-language catalogue.
- Rescue weather alerts (`rescue/weather.go`): every 3 hours (first run a minute after start)
  each open No Harvest Wasted lot is checked; its owner gets an in-app alert (kind `weather`) for
  heavy rain in the next 3 days, and for heat or frost when the lot is not in cold storage. Once
  per lot, risk and day. Runs only with `FARMEXC_OPEN_DATA=live`.

Keys: `sudo farmexc-set-keys` asks for them (section D, typed hidden, saved only in
`/etc/farmexc/env`), restarts the engine and runs `farmexcd agdata-check`. How to request each
key: TomorrowNow via tomorrownow.org/contact ("Digital or AI platform"); Google via a Cloud
project + the allowlisting form linked from developers.google.com/agricultural-understanding/api.

Check on the server: `docker compose exec farmexcd farmexcd agdata-check`.

## Not built yet

- Fields of The World global field-boundary map (CC BY, 10 m, 241 countries,
  source.coop/ftw/global-data): offline aggregation into per-region cultivated area for supply
  estimates. Large GeoParquet files; to run on the server, not in CI.
- Using the signals in the supply board and price forecasts.
- The assistant itself (speech-to-text, translation, voice) on top of the language data.

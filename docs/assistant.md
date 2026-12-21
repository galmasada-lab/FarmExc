# Farmer chat assistant (language model)

The farmer chat (web `POST /api/v1/farmer/chat`, SMS and WhatsApp) has always answered commands
(PRICE, WEATHER, STATUS, HELP, STOP) and filled the farmer's profile with rules, no language model.
Package `server/internal/assistant` adds a real assistant for **free questions**: "should I sell my
maize now or store it?", "bei ya viazi Nairobi?", "will it rain this week?".

## How it answers

- It is Claude (Anthropic API, Go SDK). It does **not** answer from its general knowledge: it reads
  FarmExc's own data through three tools and quotes only what they return, with source and date.
  - `official_prices(product, country)`: newest official series from `ref_observations`
    (package marketintel: WFP, FAOSTAT, Taiwan MOA, Malaysia PriceCatcher, HK AFCD, EU, UK DEFRA,
    USDA, ...), with the previous period for comparison.
  - `list_products`: which products have official prices.
  - `weather`: MET Norway forecast, NASA POWER 30-day rain against the normal, and the crop-risk
    signals (frost, heat, heavy rain, dry spell, drought) at the farmer's saved location.
- It knows the farmer's language (the seven farmer languages), country, crops and whether a
  location is saved. It replies in the farmer's language, at most four short lines, plain text
  (read on basic phones).
- It never promises a price or tells a farmer to sell or hold; it explains what the data shows.
  Questions outside farming, markets and weather are declined.
- Each question stands alone (no memory of earlier questions yet).

When is it asked? Only when the rules did not understand the message and it looks like a question
(a question mark or at least three words), or the message is a question that names a crop. Commands
and harvest reports ("20 t maize in March") stay rule-based and free. If the assistant is off, over a
cap or fails, the farmer gets the usual rule-based reply.

## Off until a key is set; caps; logging

| Setting (`/etc/farmexc/env`, `sudo farmexc-set-keys` section H) | Default | Meaning |
|---|---|---|
| `FARMEXC_ANTHROPIC_KEY` | empty = **off** | Anthropic API key (console.anthropic.com) |
| `FARMEXC_ASSISTANT_MODEL` | `claude-opus-5-5` | `claude-sonnet-5-5` or `claude-haiku-5-5` cost less |
| `FARMEXC_ASSISTANT_DAILY_USD` | `5` | Platform-wide spend cap per UTC day; checked before every API call |
| `FARMEXC_ASSISTANT_PER_FARMER` | `20` | Questions per farmer per day |

- Every question is logged in table `assistant_usage` (account, channel, model, API calls, input,
  output and cache tokens, cost in billionths of a dollar, outcome: answered, refused, error,
  budget, farmer_cap). The question text and the answer are **not** stored.
- Operator report: `GET /api/v1/admin/assistant?days=30` (admin token): on/off, model, caps,
  today's spend, and per day questions, answered, farmers, tokens and dollars.
- `farmexcd assistant-check` makes one tiny call (well under a cent) to prove the key and model;
  `farmexc-set-keys` runs it after a key is entered.
- At most 4 API calls per question; the last one may not call tools. Effort `low`. System prompt and
  tools are marked for prompt caching.

## Cost estimate (Anthropic list prices, Dec 2026)

A typical question takes 2 API calls (one to read the data, one to answer): about **4,000 input and
500 output tokens**. A "conversation" is counted as **3 questions**.

| Model | Price per million tokens (in / out) | Per question | Per 1,000 conversations | Questions within the $5/day default cap |
|---|---|---|---|---|
| Claude Haiku 5.5 | $0.10 / $0.50 | ~$0.0007 | **~$2** | ~7,000 |
| Claude Sonnet 5.5 | $2 / $10 | ~$0.013 | **~$39** | ~380 |
| Claude Opus 5.5 | $4 / $20 | ~$0.026 | **~$78** | ~190 |

Prompt caching can lower these by roughly 10-25%. The Anthropic account is prepaid (credits), so the
account balance is a second hard limit.

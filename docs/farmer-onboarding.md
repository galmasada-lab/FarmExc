# Easy farmer onboarding

Status: built 18 Dec 2026 (package `server/internal/onboard`, pages `/farmers/` and `/farmers/org/`). Simulation mode (D1).

A farmer's job is farming. Joining FarmExc must take one minute, with no form and no password, and must pay off at once. After that the platform earns the rest of the profile one question at a time, until the farmer is real supply data and then a verified seller.

## The ladder

| Rung | What the farmer gives | What the farmer gets |
|---|---|---|
| 1. Joined | Phone number (confirmed by a 6-digit code, or by writing from it on SMS or WhatsApp), main crop, farm location | Official prices for the crop (package `marketintel`) and weather and crop-risk alerts for the farm (package `agdata`), at once |
| 2. Supplier | Name, and at least one expected harvest: crop, quantity, month (storage and farm size are asked too) | Counted on the supply board, where buyers look for produce |
| 3. Verified seller | A co-op or farmer organisation vouches, or the operator approves an identity check (participant profile, package `kyc`) | May list produce for sale (No Harvest Wasted lots); buyers see the score |

Confidence score (0–100, shown to the farmer and to buyers): phone 20, crop 5, location 10, name 10, expected harvest 15, farm size 5, co-op vouch 25, identity check 25 (capped at 100). Rung 3 needs rung 2 plus a vouch or an identity check; the score is information, not the gate.

**The gate:** a phone-joined farmer account (`f-` followed by 12 hex characters) must be on rung 3 to report a lot (`POST /api/v1/rescue/lots` answers 403 with the next step). Paper-trading accounts and co-op accounts are not affected.

## The assistant

One engine answers on the web (`POST /api/v1/farmer/chat`), SMS and WhatsApp. It asks the next missing thing, in English, Kiswahili, French, Arabic, Spanish, Portuguese or Hebrew (`i18n.go`; a translator adds a language without touching code), and reads what it can from every message: "I have 20 t of potatoes in March" fills crop, quantity and month at once. Quantities in t, kg or bags (a bag counts as 50 kg), months by name in any of the seven languages or as `2027-03`, farm size in hectares, acres or dunams, location as a WhatsApp location or "lat, lon". It remembers the question it asked, so a bare "March" or "3 ha" is understood. Commands: PRICE, WEATHER, STATUS, HELP, STOP, START (and their translations). None of this needs a language model. Free questions ("should I sell now?") can go to the optional language-model assistant, which answers only from FarmExc's own prices and weather; it is off until an Anthropic key is set, with a daily spend cap (docs/assistant.md).

Not built yet: voice notes (the WhatsApp webhook recognises them and asks the farmer to type; transcription comes with the African-language work in `docs/agdata.md`), USSD for phones without SMS apps, crop names in the farmer's language in replies.

## Organisations

- **Invite link per organisation.** `https://farmexc.com/farmers/?i=<code>`, or "JOIN `<code>`" by SMS or WhatsApp. It records which organisation brought each farmer. A link can be forwarded to anyone, so it does not vouch: the organisation confirms its members with one click on `/farmers/org/`.
- **For the outreach list** (651 organisations in the Supabase outreach database): the operator creates the invites in bulk with `POST /api/v1/admin/farmer-invites` `{"organisations":[{"orgName","country","ref"}]}` where `ref` is the outreach record id (the same ref always returns the same invite, so it is safe to run again). `GET /api/v1/admin/farmer-invites` shows how many farmers joined through each. When the organisation opens its own account, `POST /api/v1/admin/farmer-invites/{code}/link {"account"}` hands it the invite and the farmers who came through it.
- **Enrollment from a list.** An approved co-op or institution pastes up to 1,000 farmers (phone, name, village, crop, lat, lon). Listing a farmer is a vouch. Each farmer gets a welcome text and confirms the number by replying.
- Organisations must have an approved participant profile of type cooperative or institution.

## API

Public: `GET /api/v1/farmer/crops`, `POST /api/v1/farmer/code {phone, lang}`, `POST /api/v1/farmer/session {phone, code, invite?}`, `GET /api/v1/farmer/invites/{code}`, `GET /api/v1/farmer/supply-board`.
Farmer (bearer token): `GET /api/v1/farmer/me`, `POST /api/v1/farmer/join`, `PATCH /api/v1/farmer/profile`, `PUT /api/v1/farmer/supply` (kg 0 deletes), `POST /api/v1/farmer/chat`, `POST /api/v1/farmer/invite`.
Organisation: `GET /api/v1/org/invite`, `GET|POST /api/v1/org/farmers`, `POST /api/v1/org/farmers/{account}/vouch {vouch}`.
Operator: `GET|POST /api/v1/admin/farmer-invites`, `POST /api/v1/admin/farmer-invites/{code}/link`.
Webhooks: `GET|POST /api/v1/farmer/inbound/whatsapp` (Meta signature checked), `POST /api/v1/farmer/inbound/sms/{secret}` (Africa's Talking).

## Security and privacy

- Codes: 6 digits from a CSPRNG, stored only as an HMAC, valid 10 minutes, 5 tries, at most 5 codes per number per hour.
- The account name is an HMAC of the phone number, so it never reveals the number. Organisations see masked numbers (`+254 *** 678`). The supply board shows only groups of 3 or more phone-confirmed farmers. The exact farm location is never shown publicly.
- **Demo mode** (`FARMEXC_PHONE_DEMO=1`, on by default in `deploy/docker-compose.yml` until SMS is connected): with no SMS provider the code is shown on screen, labelled as simulation. A demo code can never open an account that an organisation enrolled or that was confirmed from the phone itself. Turn it off (`FARMEXC_PHONE_DEMO=0`) once SMS is connected.

## Connecting the channels (go-live, owner steps; both cost money per message, ask Gal first)

1. **SMS: Africa's Talking** (Kenya, Uganda, Tanzania, Rwanda, Nigeria, Ghana and more). Create an account and an app, buy a sender ID or short code, then set `FARMEXC_AT_USERNAME`, `FARMEXC_AT_API_KEY`, `FARMEXC_AT_SENDER`, and a random `FARMEXC_SMS_INBOUND_SECRET`; point the incoming-messages callback at `https://farmexc.com/api/v1/farmer/inbound/sms/<secret>`. Username `sandbox` uses their free sandbox.
2. **WhatsApp: Meta WhatsApp Business Cloud API (the cheapest channel; set it up first).** Needs a Meta Business account, a phone number for FarmExc and business verification. Set `FARMEXC_WHATSAPP_TOKEN` (system-user token), `FARMEXC_WHATSAPP_PHONE_ID`, `FARMEXC_WHATSAPP_APP_SECRET`, a random `FARMEXC_WHATSAPP_VERIFY_TOKEN` and `FARMEXC_WHATSAPP_NUMBER` (E.164); subscribe the webhook at `https://farmexc.com/api/v1/farmer/inbound/whatsapp` to `messages`.
   - **Farmer writes first.** The site and every organisation's invite show a click-to-chat link (`https://wa.me/<number>?text=JOIN%20<code>`). The farmer's own message proves the number, so no code is sent; FarmExc only replies.
   - **Cost (checked 18 Dec 2026 on Meta's and Twilio's pricing pages):** since 1 Oct 2026 Meta charges replies inside the 24-hour window ("service messages") per message, with the first 1,000 per month per business number free. Business-initiated templates, including authentication codes, are always charged. A farmer's full onboarding is about 8 replies, so roughly 100+ farmers a month onboard free; after that each reply costs a fraction of a cent to a few cents depending on the country. Welcome messages after list enrollment are business-initiated, so they go by SMS (or wait until the farmer writes).
3. WhatsApp keys go in with `sudo farmexc-set-keys` section F (docs/whatsapp-setup.md); the SMS keys go in `/etc/farmexc/env` by hand for now. Restart `farmexcd` after editing the env file.

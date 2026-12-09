# Turning on Tazapay (owner guide)

Tazapay is FarmExc's chosen escrow and payment partner (Gal, 9 Dec 2026). The adapter is built (`server/internal/escrow/tazapay.go`) and **off**: FarmExc runs the paper-money sandbox until every step below is done. Nothing here costs money until real payments flow; Tazapay charges per transaction.

## How the money moves
1. FarmExc opens an escrow: Tazapay creates a hosted checkout for what the buyer pays (goods plus any buyer fees). The payment link is on the escrow (`fundingUrl`).
2. The buyer pays (local bank transfer, card or local methods). Tazapay's `checkout.paid` webhook marks the escrow funded. The money sits in FarmExc's Tazapay balance, held by Tazapay (licensed by MAS Singapore).
3. Shipment, delivery, inspection and certificates are recorded in FarmExc, as today.
4. On release (whole or partial), FarmExc asks Tazapay to pay the seller's bank account (a Tazapay "beneficiary"). FarmExc's platform fee stays in the balance. A refund goes back to the buyer through Tazapay's refund of the original payment. A dispute settlement does both.
5. Every step is in the escrow's hash-chained audit log with Tazapay's ids (`chk_`, `pot_`, `rfd_`). Payout and refund failures arrive as webhooks and show as `notice: attention: …` for the operator.

## Owner steps (Gal; about 1 hour, plus Tazapay's review)
1. **Business account.** Sign up as a business at tazapay.com with FarmExc's company details: registration certificate, directors and owners with ID, company address, bank account for withdrawals, and a description ("B2B marketplace for agricultural goods; escrowed cross-border trade"). Tazapay does business KYB; it does not onboard individuals.
2. **Ask Tazapay** (by email, or Claude drafts it for you): (a) confirm they onboard FarmExc's company for agricultural goods; (b) a quote for our volumes; (c) which payout purpose code (PYR001–PYR036) fits payments to sellers for goods; (d) whether marketplace sub-accounts ("payouts on behalf of") are recommended for paying sellers.
3. **Sandbox keys.** In the dashboard (sandbox mode): copy the API key and API secret; under Settings → Webhooks add `https://farmexc.com/api/v1/webhooks/escrow/tazapay` and reveal the secret token.
4. **Give Claude the keys** by adding them on the server (never in chat or GitHub), in `/etc/farmexc/env`:
   ```
   FARMEXC_ESCROW_PROVIDER=tazapay
   FARMEXC_ESCROW_TAZAPAY_API_KEY=...
   FARMEXC_ESCROW_TAZAPAY_API_SECRET=...
   FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET=...
   FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE=PYR0..   # from step 2c
   ```
   then `sudo systemctl restart farmexcd`. Without `FARMEXC_ESCROW_TAZAPAY_ENV` the adapter talks to Tazapay's **sandbox**: test money only.
5. **Onboard the pilot parties.** Each seller is created as a beneficiary at Tazapay (their bank details), and each buyer's billing contact is listed. Until a database table replaces it, they go in a JSON file named by `FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE`:
   ```json
   {"buyers":  {"buyer-co":   {"name": "Buyer Co GmbH", "email": "ap@buyer.example", "country": "DE"}},
    "sellers": {"farmer-ann": "bnf_..."}}
   ```
   An escrow is refused (before any money is collected) if the buyer or seller is not in it.
6. **Test in the sandbox**: one deal end to end (checkout paid with Tazapay's test methods, release, a refund). Claude runs this with you.
7. **Real money (only with your explicit approval, ARCHITECTURE.md D1, and a lawyer's OK on the structure):** switch the dashboard to live, put the live keys in the same variables, and add
   ```
   FARMEXC_ESCROW_TAZAPAY_ENV=production
   FARMEXC_ESCROW_REAL_MONEY_APPROVED=yes
   ```
   The server refuses `production` without the second line.

## Settings reference
| Variable | Required | Meaning |
|---|---|---|
| `FARMEXC_ESCROW_PROVIDER` | yes | `tazapay` (default `sandbox`) |
| `FARMEXC_ESCROW_TAZAPAY_API_KEY`, `…_API_SECRET` | yes | Dashboard API keys (sandbox and live keys differ) |
| `FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET` | yes | Webhook secret token (≥16 characters) |
| `FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE` | yes | Payout purpose code `PYR001`–`PYR036` |
| `FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE` | for deals | Buyers' details and sellers' `bnf_` ids |
| `FARMEXC_ESCROW_TAZAPAY_RETURN_URL` | no | Where checkout returns the buyer (https; default `https://farmexc.com/deals`) |
| `FARMEXC_ESCROW_TAZAPAY_ENV` | no | `sandbox` (default) or `production` |
| `FARMEXC_ESCROW_REAL_MONEY_APPROVED` | production only | `yes`, set only after the owner's approval |
| `FARMEXC_ESCROW_PROVIDER_FEE_*` | no | Tazapay's fee as its own line (ARCHITECTURE.md §6a) |

## Known limits (check with Tazapay before live)
- Built from Tazapay's public v3 API (checkout, payout, refund, webhooks). Their older dedicated escrow API is no longer in the public docs, so FarmExc's own status machine decides when money is released, and Tazapay holds it until then. Confirm with Tazapay that this structure is acceptable to them for marketplace escrow.
- A checkout takes at most 2,147,483,647 minor units (about $21.4M); larger deals must be split.
- A dispute settlement makes a payout and then a refund. If Tazapay accepts the first and refuses the second, nothing is recorded in FarmExc and the error names what was already sent; the operator reconciles at Tazapay before retrying.
- Tazapay's published signature test vector should be checked once against a real sandbox webhook (step 6).

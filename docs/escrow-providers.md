# Connecting a real escrow provider

FarmExc's escrow layer (`server/internal/escrow`, ARCHITECTURE.md §6a) runs the **sandbox** today: no money moves and no external account is needed. This guide is for adding a licensed partner. **Tazapay is chosen and built** (9 Dec 2026, `tazapay.go`; owner steps in `docs/tazapay.md`), and it serves as the worked example. Stripe Connect and Escrow.com remain options. No partner may move real money before the owner approves it (D1).

## What stays the same
- `Deal`, its states, the fee split, the payouts (partial release, settlement, refund) and the audit chain. A partner only changes who holds the money.
- The partner's own fee goes in `FeePolicy.Provider` (`FARMEXC_ESCROW_PROVIDER_FEE_*`), never inside the platform fee. The `funded` webhook should carry the fee the partner actually charged as `providerFeeMinor`; a mismatch with the quote is refused and logged, so prices are reconciled before money moves.
- The operator API and the webhook URL shape: `/api/v1/webhooks/escrow/<provider>`.

## Steps for a developer (about one day per partner, plus the partner's own onboarding)
1. **Provider.** Add `server/internal/escrow/<name>.go` with a type that implements `Provider`. Each method first calls the partner's API (create transaction or payment intent, confirm shipment, release, refund, dispute), then records the result through `Records.Open` / `Records.Apply` with the partner's id as `providerRef` (pass the prefix to `Open` or set the full id). If the partner call fails, record nothing and return the error.
   - Stripe Connect: escrow-like flow = charge to the platform, hold, then `Transfer` to the seller's connected account on release (one transfer per `Payout` of kind release, amount `toSellerMinor`); FarmExc keeps `platformMinor`; refunds per `Payout` of kind refund (`toBuyerMinor`).
   - Tazapay (built): hosted checkout for `buyerPays`; release = payout of `toSellerMinor` to the seller's beneficiary, refund = refund of the checkout; money calls inside `Records.ApplyWith` so a refused call records nothing.
   - Escrow.com: transaction with milestones and inspection period; map `terms.inspectionHours`.
2. **Webhook adapter.** Implement `WebhookAdapter`: `Verify` with the partner's signature scheme (Stripe: `Stripe-Signature` HMAC; Tazapay and Escrow.com per their docs) and `Parse` mapping their event names to the normalised types in `webhook.go` (including `partially_released` and `settled` with the goods amount paid to the seller). Register it in `Build` (`config.go`) under the provider's name.
3. **Settings.** Add the name to `Providers` in `config.go` and read its keys from the environment only (for example `FARMEXC_ESCROW_<NAME>_API_KEY`, `FARMEXC_ESCROW_<NAME>_WEBHOOK_SECRET`); never in code or in the repository. Add them to `deploy/bootstrap.sh`'s key script the same way the logistics keys are added (DEPLOYMENT.md Part C).
4. **Tests.** Run the shared lifecycle test (`runLifecycle`) against the new provider with the partner's HTTP API faked by `httptest`, plus webhook tests with real signed sample payloads from the partner's docs. Keep the sandbox as the default in every test.
5. **Switch.** Owner approves; set `FARMEXC_ESCROW_PROVIDER=<name>` and the keys in `/etc/farmexc/env`; register the webhook URL in the partner's dashboard; restart. Escrows already open in the sandbox stay with the sandbox (each deal keeps its `provider`).

## Connecting deals to the layer
Today the exchange's spot escrows (`internal/delivery`) and rescue escrows (`internal/rescue/escrow.go`) keep paper balances themselves. When real money starts, each opens a deal escrow with `Reference{Kind: "spot_delivery" | "rescue_sale", DealID: <their id>}` at the moment they open their own escrow, and calls the matching provider method on ship, inspection, accept, dispute and resolve. `CreateEscrow` is idempotent per reference, so a retry never opens a second escrow.

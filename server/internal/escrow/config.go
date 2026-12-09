package escrow

import (
	"fmt"
	"strconv"
	"time"
)

// Config is the escrow layer's settings from the environment.
type Config struct {
	Provider string // FARMEXC_ESCROW_PROVIDER (default sandbox)
	// Fees: FARMEXC_ESCROW_PLATFORM_FEE_BPS, FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT,
	// FARMEXC_ESCROW_PROVIDER_FEE_BPS, FARMEXC_ESCROW_PROVIDER_FEE_FIXED_MINOR,
	// FARMEXC_ESCROW_PROVIDER_FEE_PAID_BY (seller | buyer | platform) and
	// FARMEXC_FARMER_FREE_UNTIL (YYYY-MM-DD, UTC; unset = farmers' waiver still on).
	Fees          FeePolicy
	WebhookSecret []byte // FARMEXC_ESCROW_WEBHOOK_SECRET (empty = webhooks off)
}

// Providers this build can run. Licensed partners (stripe, tazapay, escrowcom) are added here
// once their adapter exists and the owner has approved real money (ARCHITECTURE.md D1).
var Providers = []string{"sandbox"}

// FromEnv reads the configuration with get (os.Getenv in production). No setting is required:
// the default is the sandbox with a 0.5% platform fee paid by the seller, no provider fee, the
// farmers' rescue waiver on, and webhooks off.
func FromEnv(get func(string) string) (Config, error) {
	c := Config{Provider: "sandbox", Fees: DefaultFeePolicy}
	if v := get("FARMEXC_ESCROW_PROVIDER"); v != "" {
		if !contains(Providers, v) {
			return c, fmt.Errorf("FARMEXC_ESCROW_PROVIDER=%q: this build only runs the sandbox escrow; a real provider needs a licensed partner and the owner's approval (ARCHITECTURE.md D1)", v)
		}
		c.Provider = v
	}
	for _, s := range []struct {
		name string
		dst  *int64
	}{{"FARMEXC_ESCROW_PLATFORM_FEE_BPS", &c.Fees.Bps}, {"FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT", &c.Fees.BuyerSharePct},
		{"FARMEXC_ESCROW_PROVIDER_FEE_BPS", &c.Fees.Provider.Bps}, {"FARMEXC_ESCROW_PROVIDER_FEE_FIXED_MINOR", &c.Fees.Provider.FixedMinor}} {
		if v := get(s.name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return c, fmt.Errorf("%s must be an integer", s.name)
			}
			*s.dst = n
		}
	}
	if v := get("FARMEXC_ESCROW_PROVIDER_FEE_PAID_BY"); v != "" {
		c.Fees.Provider.PaidBy = v
	}
	if v := get("FARMEXC_FARMER_FREE_UNTIL"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return c, fmt.Errorf("FARMEXC_FARMER_FREE_UNTIL must be a date (YYYY-MM-DD)")
		}
		c.Fees.FarmerFreeUntil = t
	}
	if err := c.Fees.validate(); err != nil {
		return c, fmt.Errorf("escrow fee settings: %w", err)
	}
	if v := get("FARMEXC_ESCROW_WEBHOOK_SECRET"); v != "" {
		if len(v) < 32 {
			return c, fmt.Errorf("FARMEXC_ESCROW_WEBHOOK_SECRET must be at least 32 characters")
		}
		c.WebhookSecret = []byte(v)
	}
	return c, nil
}

// Layer is the configured escrow layer: the provider, its records and the webhook processor.
type Layer struct {
	Provider Provider
	Records  *Records
	Webhooks *Webhooks
}

// Build returns the layer for c over r (r.Fees is set from c).
func Build(c Config, r *Records) *Layer {
	r.Fees = c.Fees
	p := Provider(NewSandbox(r)) // FromEnv admits only the sandbox
	hooks := &Webhooks{Records: r, Adapters: map[string]WebhookAdapter{
		p.Name(): &HMACAdapter{Name: p.Name(), Secret: c.WebhookSecret},
	}}
	return &Layer{Provider: p, Records: r, Webhooks: hooks}
}

package escrow

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
)

// Provider is a payment and escrow provider: the sandbox, or later a licensed partner. Every
// method returns the escrow as it is after the call. Actor is the account or operator acting.
type Provider interface {
	// Name is the provider's key (sandbox, stripe, tazapay, escrowcom).
	Name() string
	// Live reports whether real money moves (false for the sandbox).
	Live() bool
	// CreateEscrow opens an escrow for a deal; status pending_funding. Creating again with the
	// same reference and terms returns the existing escrow.
	CreateEscrow(ctx context.Context, req CreateRequest) (Deal, error)
	// MarkFunded records the buyer's payment (the full BuyerPaysMinor).
	MarkFunded(ctx context.Context, id string, f Funding) (Deal, error)
	// ConfirmMilestone records shipment, delivery, an inspection result or a custom milestone.
	ConfirmMilestone(ctx context.Context, id string, m Milestone) (Deal, error)
	// PartialRelease pays the seller part of the goods amount (with the fees on that part, scaled
	// to it); the rest stays held.
	PartialRelease(ctx context.Context, id, actor string, goodsMinor int64, note string) (Deal, error)
	// Release pays the seller everything still held and the fees on it.
	Release(ctx context.Context, id, actor, note string) (Deal, error)
	// Refund returns everything still held to the buyer (agreed refund, no platform fee on it).
	Refund(ctx context.Context, id, actor, reason string) (Deal, error)
	// OpenDispute freezes the escrow until the operator resolves it.
	OpenDispute(ctx context.Context, id, actor, reason string) (Deal, error)
	// ResolveDispute ends a dispute: release, refund, or settle (r.SellerMinor of the goods to the
	// seller, the rest refunded).
	ResolveDispute(ctx context.Context, id, actor string, r Resolution) (Deal, error)
	// Cancel closes an unfunded escrow.
	Cancel(ctx context.Context, id, actor, reason string) (Deal, error)
	// Status returns the escrow.
	Status(ctx context.Context, id string) (Deal, error)
}

// Funding is a payment received into escrow.
type Funding struct {
	Actor       string `json:"-"`
	Ref         string `json:"ref,omitempty"`         // provider payment id or bank reference
	AmountMinor int64  `json:"amountMinor,omitempty"` // 0 = the full amount due
	Currency    string `json:"currency,omitempty"`
}

// Resolution is the operator's decision on a dispute.
type Resolution struct {
	Outcome     string `json:"outcome"`               // release | refund | settle
	SellerMinor int64  `json:"sellerMinor,omitempty"` // settle: goods amount paid to the seller
	Note        string `json:"note"`
}

// Milestone is a milestone confirmation.
type Milestone struct {
	Actor  string `json:"-"`
	Kind   string `json:"kind"`
	Passed bool   `json:"passed"`
	Note   string `json:"note,omitempty"`
	Ref    string `json:"ref,omitempty"`
}

// Records keeps escrows for any provider: it validates, prices (fee split), applies the status
// machine and writes the audit log through Store. Providers are thin layers over it.
type Records struct {
	Store Store
	Fees  FeePolicy
	Now   func() time.Time
	// Log receives one line per audit event (nil = slog.Default()). Only ids, statuses and
	// amounts are logged; never secrets or webhook bodies.
	Log *slog.Logger
}

func (r *Records) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Records) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// Quote returns the split of amount under the fee policy for a deal of the given kind.
func (r *Records) Quote(amount int64, kind string, extra []FeeLine) (Split, error) {
	return ComputeSplit(amount, r.Fees, QuoteOptions{Kind: kind, At: r.now(), Extra: extra})
}

// Open validates req and stores a new pending_funding escrow for provider. providerRef is the
// provider's own id; empty means "same as ours" (sandbox).
func (r *Records) Open(ctx context.Context, provider, refPrefix string, req CreateRequest) (Deal, error) {
	return r.open(ctx, provider, func(id string) string { return refPrefix + id[len("esc_"):] }, "", req)
}

// OpenExternal stores a new pending_funding escrow whose provider object already exists:
// providerRef is the provider's full id (e.g. a Tazapay checkout chk_...) and fundingURL, if any,
// is where the buyer pays.
func (r *Records) OpenExternal(ctx context.Context, provider, providerRef, fundingURL string, req CreateRequest) (Deal, error) {
	if err := validRef("providerRef", providerRef, true); err != nil {
		return Deal{}, err
	}
	return r.open(ctx, provider, func(string) string { return providerRef }, fundingURL, req)
}

// Existing returns the provider's escrow for req's reference: ErrNotFound if there is none,
// ErrConflict if there is one with different parties or amount.
func (r *Records) Existing(ctx context.Context, provider string, req CreateRequest) (Deal, error) {
	ex, err := r.Store.ByReference(ctx, provider, req.Reference.Kind, req.Reference.DealID)
	if err != nil {
		return Deal{}, err
	}
	if ex.Buyer == req.Buyer && ex.Seller == req.Seller && ex.AmountMinor == req.AmountMinor && strings.EqualFold(ex.Currency, req.Currency) {
		return ex, nil
	}
	return Deal{}, ErrConflict
}

func (r *Records) open(ctx context.Context, provider string, ref func(id string) string, fundingURL string, req CreateRequest) (Deal, error) {
	if err := req.normalize(); err != nil {
		return Deal{}, err
	}
	if req.Actor == "" {
		return Deal{}, invalid("actor is required")
	}
	split, err := r.Quote(req.AmountMinor, req.Reference.Kind, req.ExtraFees)
	if err != nil {
		return Deal{}, err
	}
	now := r.now().UTC().Truncate(time.Millisecond)
	id := newID("esc_")
	d := Deal{ID: id, Provider: provider, ProviderRef: ref(id), FundingURL: fundingURL, Reference: req.Reference,
		Buyer: req.Buyer, Seller: req.Seller, AmountMinor: req.AmountMinor, Currency: req.Currency, Terms: req.Terms,
		Split: split, Status: StatusPendingFunding, Milestones: []MilestoneRecord{}, Payouts: []Payout{}, CreatedAt: now, UpdatedAt: now,
		FundBy: now.Add(time.Duration(req.Terms.FundingHours) * time.Hour), Version: 1}
	ev := Event{DealID: id, Type: "create", To: StatusPendingFunding, Actor: req.Actor, Source: SourceAPI, AtMs: now.UnixMilli(),
		Data: map[string]any{"provider": provider, "reference": req.Reference, "amountMinor": req.AmountMinor,
			"currency": req.Currency, "split": split}}
	if d.ProviderRef != "" && provider != "sandbox" {
		ev.Data["providerRef"] = d.ProviderRef
	}
	out, err := r.Store.Insert(ctx, d, ev)
	if errors.Is(err, errDuplicateRef) {
		return r.Existing(ctx, provider, req)
	}
	if err != nil {
		return Deal{}, err
	}
	r.audit(ev)
	return out, nil
}

// Apply runs one action on the escrow under the store's lock and records its audit event.
func (r *Records) Apply(ctx context.Context, id string, a Action) (Deal, error) {
	var ev Event
	d, err := r.Store.Update(ctx, id, func(d *Deal) (Event, error) {
		var err error
		ev, err = apply(d, a, r.now())
		return ev, err
	})
	if err != nil {
		return Deal{}, err
	}
	r.audit(ev)
	return d, nil
}

// ApplyWith runs one action like Apply, but under the store's lock calls effect with the escrow
// as it would be after the action (and its new payouts, from index first on) before anything is
// saved. effect moves the real money at the provider and may set each new payout's ProviderRef;
// if it fails nothing is recorded and its error is returned.
func (r *Records) ApplyWith(ctx context.Context, id string, a Action, effect func(after *Deal, first int) error) (Deal, error) {
	var ev Event
	d, err := r.Store.Update(ctx, id, func(d *Deal) (Event, error) {
		first := len(d.Payouts)
		var err error
		if ev, err = apply(d, a, r.now()); err != nil {
			return ev, err
		}
		if err := effect(d, first); err != nil {
			return Event{}, err
		}
		if refs := payoutRefs(d.Payouts[first:]); len(refs) > 0 {
			if ev.Data == nil {
				ev.Data = map[string]any{}
			}
			ev.Data["providerRefs"] = refs
		}
		return ev, nil
	})
	if err != nil {
		return Deal{}, err
	}
	r.audit(ev)
	return d, nil
}

func payoutRefs(ps []Payout) []string {
	var out []string
	for _, p := range ps {
		if p.ProviderRef != "" {
			out = append(out, p.ProviderRef)
		}
	}
	return out
}

func (r *Records) audit(ev Event) {
	r.log().Info("escrow event", "escrow", ev.DealID, "type", ev.Type, "from", string(ev.From), "to", string(ev.To),
		"actor", ev.Actor, "source", ev.Source)
}

// Sandbox is the default provider: no money moves and no external account is needed; the
// escrow goes through the same states and fee split a licensed partner would apply.
type Sandbox struct{ R *Records }

// NewSandbox returns a sandbox provider over records.
func NewSandbox(r *Records) *Sandbox { return &Sandbox{R: r} }

// Name implements Provider.
func (s *Sandbox) Name() string { return "sandbox" }

// Live implements Provider: the sandbox never moves real money.
func (s *Sandbox) Live() bool { return false }

// CreateEscrow implements Provider.
func (s *Sandbox) CreateEscrow(ctx context.Context, req CreateRequest) (Deal, error) {
	return s.R.Open(ctx, s.Name(), "sbx_", req)
}

// MarkFunded implements Provider.
func (s *Sandbox) MarkFunded(ctx context.Context, id string, f Funding) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActFund, Actor: f.Actor, FundingRef: f.Ref, AmountMinor: f.AmountMinor, Currency: f.Currency})
}

// ConfirmMilestone implements Provider.
func (s *Sandbox) ConfirmMilestone(ctx context.Context, id string, m Milestone) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActMilestone, Actor: m.Actor, Milestone: m.Kind, Passed: m.Passed, Note: m.Note, Ref: m.Ref})
}

// PartialRelease implements Provider.
func (s *Sandbox) PartialRelease(ctx context.Context, id, actor string, goodsMinor int64, note string) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActPartialRelease, Actor: actor, AmountMinor: goodsMinor, Note: note})
}

// Refund implements Provider.
func (s *Sandbox) Refund(ctx context.Context, id, actor, reason string) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActRefund, Actor: actor, Note: reason})
}

// Release implements Provider.
func (s *Sandbox) Release(ctx context.Context, id, actor, note string) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActRelease, Actor: actor, Note: note})
}

// OpenDispute implements Provider.
func (s *Sandbox) OpenDispute(ctx context.Context, id, actor, reason string) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActDispute, Actor: actor, Note: reason})
}

// ResolveDispute implements Provider.
func (s *Sandbox) ResolveDispute(ctx context.Context, id, actor string, r Resolution) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActResolve, Actor: actor, Outcome: r.Outcome, AmountMinor: r.SellerMinor, Note: r.Note})
}

// Cancel implements Provider.
func (s *Sandbox) Cancel(ctx context.Context, id, actor, reason string) (Deal, error) {
	return s.R.Apply(ctx, id, Action{Type: ActCancel, Actor: actor, Note: reason})
}

// Status implements Provider.
func (s *Sandbox) Status(ctx context.Context, id string) (Deal, error) {
	return s.R.Store.Get(ctx, id)
}

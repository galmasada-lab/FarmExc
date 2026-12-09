package escrow

import (
	"math/bits"
	"time"
)

// The unified fee engine (ARCHITECTURE.md §6a). Escrowed deals and No Harvest Wasted sales are
// priced here, with one model: a platform fee in basis points of the goods amount, split between
// buyer and seller; the payment/escrow provider's own fee kept apart from it; optional third-party
// fees (inspection, logistics agent); and the farmers' first-year waiver for rescue sales. The
// exchange's per-contract taker/maker fee is a separate, older model (ledger.FeeSchedule) and is
// not priced here.
//
// Every amount is an integer in the currency's minor unit. Partial releases, settlements and
// refunds are priced by scaling each fee line to the goods amount concerned (Payout), so the sum
// of all payouts of a deal always equals what the buyer funded.

// Parties that receive fees.
const (
	PlatformParty = "farmexc"  // FarmExc's platform fee
	ProviderParty = "provider" // the payment/escrow provider holding the money
)

// Who pays a fee.
const (
	PaidBySeller   = "seller"   // taken from the seller's payout
	PaidByBuyer    = "buyer"    // added to what the buyer funds
	PaidByPlatform = "platform" // absorbed by FarmExc out of its platform fee (provider fee only)
)

// Fee kinds of the built-in lines; extra lines carry their own kind (inspection, logistics, ...).
const (
	KindPlatform = "platform"
	KindProvider = "provider"
)

// Waivers.
const (
	// WaiverFarmerFirstYear: the seller's part of the platform fee is waived on No Harvest Wasted
	// sales (reference kind rescue_sale) until FeePolicy.FarmerFreeUntil (D10).
	WaiverFarmerFirstYear = "farmer_first_year"
)

// FeeLine is one fee on a deal: basis points of the goods amount plus a fixed part, paid by the
// seller (taken from the payout) or the buyer (added to what the buyer funds).
type FeeLine struct {
	Party      string `json:"party"` // who receives it
	Kind       string `json:"kind"`  // inspection, logistics, insurance, ...
	Bps        int64  `json:"bps"`   // 1 bp = 0.01%
	FixedMinor int64  `json:"fixedMinor,omitempty"`
	PaidBy     string `json:"paidBy"` // seller | buyer
}

// FeeAmount is a fee line worked out for a deal, or one money movement of a payout.
type FeeAmount struct {
	Party  string `json:"party"`
	Kind   string `json:"kind"`
	PaidBy string `json:"paidBy,omitempty"`
	Minor  int64  `json:"minor"`
}

// ProviderFee is what the payment/escrow provider charges per deal. The sandbox charges nothing;
// a licensed partner's price is set here when one is chosen.
type ProviderFee struct {
	Bps        int64 `json:"bps"`
	FixedMinor int64 `json:"fixedMinor"`
	// PaidBy is seller, buyer or platform (default platform: FarmExc absorbs it).
	PaidBy string `json:"paidBy"`
}

// FeePolicy is the platform fee FarmExc charges on escrowed deals and rescue sales.
type FeePolicy struct {
	// Bps is the platform fee in basis points of the goods amount (default 50 = 0.5%).
	Bps int64 `json:"bps"`
	// BuyerSharePct is the part of the platform fee the buyer pays, 0-100 (default 0: the seller
	// pays it all from the payout; 50 splits it evenly).
	BuyerSharePct int64 `json:"buyerSharePct"`
	// Provider is the payment/escrow provider's own fee, kept apart from the platform fee.
	Provider ProviderFee `json:"provider"`
	// FarmerFreeUntil ends the farmers' first-year waiver on rescue sales. Zero: launch date not
	// set yet, so the waiver applies.
	FarmerFreeUntil time.Time `json:"farmerFreeUntil"`
}

// DefaultFeePolicy is 0.5%, paid by the seller, no provider fee (research: Tridge Pay 0.1-0.7%).
var DefaultFeePolicy = FeePolicy{Bps: 50, Provider: ProviderFee{PaidBy: PaidByPlatform}}

func (p FeePolicy) validate() error {
	if p.Bps < 0 || p.Bps > 1000 {
		return invalid("platform fee must be from 0 to 1000 bps (10%%)")
	}
	if p.BuyerSharePct < 0 || p.BuyerSharePct > 100 {
		return invalid("buyer share of the platform fee must be from 0 to 100%%")
	}
	if p.Provider.Bps < 0 || p.Provider.Bps > 1000 || p.Provider.FixedMinor < 0 || p.Provider.FixedMinor > 100_000_000 {
		return invalid("provider fee must be 0-1000 bps plus a fixed part of at most 100,000,000 minor units")
	}
	switch p.Provider.PaidBy {
	case "", PaidBySeller, PaidByBuyer, PaidByPlatform:
	default:
		return invalid("provider fee paidBy must be seller, buyer or platform")
	}
	return nil
}

// FarmerWaiverActive reports whether the farmers' first-year waiver applies at t.
func (p FeePolicy) FarmerWaiverActive(t time.Time) bool {
	return p.FarmerFreeUntil.IsZero() || t.Before(p.FarmerFreeUntil)
}

// QuoteOptions are the deal facts the price depends on besides the amount.
type QuoteOptions struct {
	// Kind is the deal's reference kind; rescue_sale gets the farmers' waiver while it lasts.
	Kind string
	// At is when the deal is priced (for the waiver); zero = now.
	At time.Time
	// Extra are fees besides the platform and provider fees (at most 5).
	Extra []FeeLine
}

// Split is how the money of a deal is divided when it is released in full: the buyer funds
// BuyerPaysMinor; the seller gets SellerNetMinor; each fee goes to its party.
// Invariant: BuyerPaysMinor = SellerNetMinor + every fee paid by the buyer or the seller.
type Split struct {
	GrossMinor int64 `json:"grossMinor"` // goods amount
	// Platform fee, by who pays it.
	BuyerFeeMinor  int64 `json:"buyerFeeMinor"`
	SellerFeeMinor int64 `json:"sellerFeeMinor"`
	PlatformMinor  int64 `json:"platformMinor"` // BuyerFeeMinor + SellerFeeMinor
	// WaivedMinor is the seller's platform fee waived (Waiver says why).
	WaivedMinor int64  `json:"waivedMinor,omitempty"`
	Waiver      string `json:"waiver,omitempty"`
	// Provider fee, apart from the platform fee.
	ProviderFeeMinor  int64  `json:"providerFeeMinor"`
	ProviderFeePaidBy string `json:"providerFeePaidBy,omitempty"`
	// Third-party fees (inspection, logistics, ...).
	OtherBuyerMinor  int64 `json:"otherBuyerFeesMinor"`
	OtherSellerMinor int64 `json:"otherSellerFeesMinor"`
	// Totals per side.
	BuyerPaysMinor int64 `json:"buyerPaysMinor"` // what the buyer funds into escrow
	SellerNetMinor int64 `json:"sellerNetMinor"` // what the seller receives on full release
	// PlatformNetMinor is FarmExc's platform fee less any provider fee it absorbs.
	PlatformNetMinor int64       `json:"platformNetMinor"`
	Fees             []FeeAmount `json:"fees"`
}

// feeOf is bps of amount plus fixed, rounded half up. amount ≤ 10^13 and bps ≤ 10^4 cannot
// overflow int64.
func feeOf(amount, bps, fixed int64) int64 {
	return (amount*bps+5_000)/10_000 + fixed
}

// ComputeSplit prices amount under the policy for a deal described by o.
func ComputeSplit(amount int64, policy FeePolicy, o QuoteOptions) (Split, error) {
	if err := policy.validate(); err != nil {
		return Split{}, err
	}
	if amount <= 0 || amount > MaxAmountMinor {
		return Split{}, invalid("amount must be from 1 to %d", int64(MaxAmountMinor))
	}
	if len(o.Extra) > 5 {
		return Split{}, invalid("at most 5 extra fees")
	}
	at := o.At
	if at.IsZero() {
		at = time.Now()
	}
	s := Split{GrossMinor: amount, BuyerPaysMinor: amount, SellerNetMinor: amount, Fees: []FeeAmount{}}
	add := func(f FeeAmount) {
		if f.Minor == 0 {
			return
		}
		s.Fees = append(s.Fees, f)
		switch f.PaidBy {
		case PaidByBuyer:
			s.BuyerPaysMinor += f.Minor
		case PaidBySeller:
			s.SellerNetMinor -= f.Minor
		}
	}
	if policy.Bps > 0 {
		fee := feeOf(amount, policy.Bps, 0)
		buyer := fee * policy.BuyerSharePct / 100
		seller := fee - buyer
		if o.Kind == "rescue_sale" && policy.FarmerWaiverActive(at) && seller > 0 {
			s.WaivedMinor, s.Waiver, seller = seller, WaiverFarmerFirstYear, 0
		}
		s.BuyerFeeMinor, s.SellerFeeMinor, s.PlatformMinor = buyer, seller, buyer+seller
		add(FeeAmount{Party: PlatformParty, Kind: KindPlatform, PaidBy: PaidByBuyer, Minor: buyer})
		add(FeeAmount{Party: PlatformParty, Kind: KindPlatform, PaidBy: PaidBySeller, Minor: seller})
	}
	if pf := feeOf(amount, policy.Provider.Bps, policy.Provider.FixedMinor); pf > 0 {
		by := policy.Provider.PaidBy
		if by == "" {
			by = PaidByPlatform
		}
		s.ProviderFeeMinor, s.ProviderFeePaidBy = pf, by
		add(FeeAmount{Party: ProviderParty, Kind: KindProvider, PaidBy: by, Minor: pf})
	}
	for _, l := range o.Extra {
		if !partyRe.MatchString(l.Party) || l.Party == PlatformParty || l.Party == ProviderParty {
			return Split{}, invalid("extra fee party must be an account name other than %s or %s", PlatformParty, ProviderParty)
		}
		if !tokenRe.MatchString(l.Kind) || l.Kind == KindPlatform || l.Kind == KindProvider {
			return Split{}, invalid("extra fee kind must be lowercase letters, digits or '_', and not platform or provider")
		}
		if l.PaidBy != PaidBySeller && l.PaidBy != PaidByBuyer {
			return Split{}, invalid("extra fee paidBy must be seller or buyer")
		}
		if l.Bps < 0 || l.Bps > 1000 || l.FixedMinor < 0 || l.FixedMinor > amount {
			return Split{}, invalid("extra fee must be 0-1000 bps plus a fixed part no larger than the amount")
		}
		f := FeeAmount{Party: l.Party, Kind: l.Kind, PaidBy: l.PaidBy, Minor: feeOf(amount, l.Bps, l.FixedMinor)}
		if f.PaidBy == PaidByBuyer {
			s.OtherBuyerMinor += f.Minor
		} else {
			s.OtherSellerMinor += f.Minor
		}
		add(f)
	}
	s.PlatformNetMinor = s.PlatformMinor
	if s.ProviderFeePaidBy == PaidByPlatform {
		s.PlatformNetMinor -= s.ProviderFeeMinor
	}
	if s.SellerNetMinor < 0 {
		return Split{}, invalid("fees paid by the seller exceed the amount")
	}
	return s, nil
}

// scale is v × num / den rounded half up, without overflow (v, num ≤ 10^13; num ≤ den).
func scale(v, num, den int64) int64 {
	if den <= 0 || v == 0 || num == 0 {
		return 0
	}
	if num >= den {
		return v
	}
	hi, lo := bits.Mul64(uint64(v), uint64(num))
	lo, c := bits.Add64(lo, uint64(den/2), 0)
	hi += c
	q, _ := bits.Div64(hi, lo, uint64(den))
	return int64(q)
}

// Payout kinds.
const (
	PayoutRelease = "release" // goods paid to the seller, with their fees
	PayoutRefund  = "refund"  // goods returned to the buyer
)

// Payout is one movement of money out of escrow for part (or all) of the goods amount.
//
// A release of goods g pays the seller g less the seller's fees on g, and each fee on g to its
// party. A refund of goods g returns to the buyer g plus every fee the buyer paid on g: no
// platform fee is charged on refunded goods, and seller-paid fees on them fall away. Only the
// provider's fee on refunded goods is kept, because the provider charged it when the money came
// in: if the buyer paid it, it is withheld from the refund (shown as a line); otherwise FarmExc
// absorbs it. Fees on part of the deal are the full-deal fee lines scaled to the goods share,
// computed cumulatively so the payouts of a closed deal add up exactly to the split.
type Payout struct {
	Kind          string      `json:"kind"`
	GoodsMinor    int64       `json:"goodsMinor"`
	ToSellerMinor int64       `json:"toSellerMinor"`
	ToBuyerMinor  int64       `json:"toBuyerMinor"`
	PlatformMinor int64       `json:"platformMinor"`    // platform fee collected by FarmExc
	ProviderMinor int64       `json:"providerFeeMinor"` // provider fee on this part
	OtherMinor    int64       `json:"otherFeesMinor"`   // third-party fees paid out
	FromEscrow    int64       `json:"fromEscrowMinor"`  // what left the escrow balance
	Lines         []FeeAmount `json:"lines"`            // every movement: party, kind, who paid
	AtMs          int64       `json:"atMs"`
	Note          string      `json:"note,omitempty"`
	// ProviderRef is the provider's id for this movement (e.g. a Tazapay payout or refund).
	ProviderRef string `json:"providerRef,omitempty"`
}

// feesAt returns each fee line scaled to cumulative goods g of the gross.
func (s Split) feesAt(g int64) []int64 {
	out := make([]int64, len(s.Fees))
	for i, f := range s.Fees {
		out[i] = scale(f.Minor, g, s.GrossMinor)
	}
	return out
}

// PayoutFor prices a release or refund of goods, given the goods already paid out (released or
// refunded) before it.
func PayoutFor(s Split, kind string, done, goods int64) (Payout, error) {
	if goods <= 0 || done < 0 || done+goods > s.GrossMinor {
		return Payout{}, invalid("payout of %d is outside the %d left in escrow", goods, s.GrossMinor-done)
	}
	if kind != PayoutRelease && kind != PayoutRefund {
		return Payout{}, invalid("payout kind must be release or refund")
	}
	before, after := s.feesAt(done), s.feesAt(done+goods)
	p := Payout{Kind: kind, GoodsMinor: goods, Lines: []FeeAmount{}}
	var sellerFees, buyerFees int64
	for i, f := range s.Fees {
		d := after[i] - before[i]
		if d == 0 {
			continue
		}
		switch f.PaidBy {
		case PaidBySeller:
			sellerFees += d
		case PaidByBuyer:
			buyerFees += d
		}
		if kind == PayoutRelease {
			p.Lines = append(p.Lines, FeeAmount{Party: f.Party, Kind: f.Kind, PaidBy: f.PaidBy, Minor: d})
			switch f.Kind {
			case KindPlatform:
				p.PlatformMinor += d
			case KindProvider:
				p.ProviderMinor += d
			default:
				p.OtherMinor += d
			}
			continue
		}
		// Refund: only the provider fee is kept.
		if f.Kind == KindProvider {
			by := PaidByPlatform
			if f.PaidBy == PaidByBuyer {
				by = PaidByBuyer
			}
			p.Lines = append(p.Lines, FeeAmount{Party: f.Party, Kind: f.Kind, PaidBy: by, Minor: d})
			p.ProviderMinor += d
		}
	}
	if kind == PayoutRelease {
		p.ToSellerMinor = goods - sellerFees
		p.Lines = append([]FeeAmount{{Party: "seller", Kind: "seller_payout", Minor: p.ToSellerMinor}}, p.Lines...)
		// A provider fee FarmExc absorbs is listed for transparency but paid out of the platform
		// fee, so it is not part of what leaves escrow.
		p.FromEscrow = goods + buyerFees
		return p, nil
	}
	providerFromBuyer := int64(0)
	for _, l := range p.Lines {
		if l.Kind == KindProvider && l.PaidBy == PaidByBuyer {
			providerFromBuyer += l.Minor
		}
	}
	p.ToBuyerMinor = goods + buyerFees - providerFromBuyer
	p.Lines = append([]FeeAmount{{Party: "buyer", Kind: "buyer_refund", Minor: p.ToBuyerMinor}}, p.Lines...)
	p.FromEscrow = goods + buyerFees
	return p, nil
}

// Totals is what a deal has paid out so far and what is still held.
type Totals struct {
	ReleasedGoodsMinor int64 `json:"releasedGoodsMinor"`
	RefundedGoodsMinor int64 `json:"refundedGoodsMinor"`
	ToSellerMinor      int64 `json:"toSellerMinor"`
	ToBuyerMinor       int64 `json:"toBuyerMinor"`
	PlatformMinor      int64 `json:"platformMinor"`
	ProviderMinor      int64 `json:"providerFeeMinor"`
	OtherMinor         int64 `json:"otherFeesMinor"`
	HeldMinor          int64 `json:"heldMinor"` // funded and not yet paid out
}

// Done is the goods amount already released or refunded.
func (t Totals) Done() int64 { return t.ReleasedGoodsMinor + t.RefundedGoodsMinor }

// Add records a payout.
func (t *Totals) Add(p Payout) {
	if p.Kind == PayoutRelease {
		t.ReleasedGoodsMinor += p.GoodsMinor
	} else {
		t.RefundedGoodsMinor += p.GoodsMinor
	}
	t.ToSellerMinor += p.ToSellerMinor
	t.ToBuyerMinor += p.ToBuyerMinor
	t.PlatformMinor += p.PlatformMinor
	t.ProviderMinor += p.ProviderMinor
	t.OtherMinor += p.OtherMinor
	t.HeldMinor -= p.FromEscrow
}

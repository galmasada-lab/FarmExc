package escrow

// PlatformParty is the party that receives the FarmExc fee.
const PlatformParty = "farmexc"

// FeeLine is one fee on a deal: basis points of the goods amount plus a fixed part, paid by the
// seller (taken from the payout) or the buyer (added to what the buyer funds).
type FeeLine struct {
	Party      string `json:"party"` // who receives it (farmexc for the platform fee)
	Kind       string `json:"kind"`  // platform, inspection, logistics, insurance, ...
	Bps        int64  `json:"bps"`   // 1 bp = 0.01%
	FixedMinor int64  `json:"fixedMinor,omitempty"`
	PaidBy     string `json:"paidBy"` // seller | buyer
}

// FeeAmount is a fee line worked out for a deal.
type FeeAmount struct {
	Party  string `json:"party"`
	Kind   string `json:"kind"`
	PaidBy string `json:"paidBy"`
	Minor  int64  `json:"minor"`
}

// Split is how the money is divided: the buyer funds BuyerPaysMinor; on release the seller gets
// SellerNetMinor and each fee goes to its party; on refund the buyer gets BuyerPaysMinor back.
// Invariant: BuyerPaysMinor = SellerNetMinor + sum(Fees).
type Split struct {
	GrossMinor     int64       `json:"grossMinor"`
	BuyerPaysMinor int64       `json:"buyerPaysMinor"`
	SellerNetMinor int64       `json:"sellerNetMinor"`
	PlatformMinor  int64       `json:"platformMinor"` // FarmExc's part of Fees
	Fees           []FeeAmount `json:"fees"`
}

// FeePolicy is the platform fee FarmExc charges on escrowed deals.
type FeePolicy struct {
	// Bps is the platform fee in basis points of the goods amount (default 50 = 0.5%).
	Bps int64
	// BuyerSharePct is the part of the platform fee the buyer pays, 0-100 (default 0: the
	// seller pays it all from the payout; 50 splits it evenly).
	BuyerSharePct int64
}

// DefaultFeePolicy is 0.5%, paid by the seller (research: Tridge Pay 0.1-0.7% total).
var DefaultFeePolicy = FeePolicy{Bps: 50}

func (p FeePolicy) validate() error {
	if p.Bps < 0 || p.Bps > 1000 {
		return invalid("platform fee must be from 0 to 1000 bps (10%%)")
	}
	if p.BuyerSharePct < 0 || p.BuyerSharePct > 100 {
		return invalid("buyer share of the platform fee must be from 0 to 100%%")
	}
	return nil
}

// feeOf is bps of amount plus fixed, rounded half up. amount ≤ 10^13 and bps ≤ 10^4 cannot
// overflow int64.
func feeOf(amount, bps, fixed int64) int64 {
	return (amount*bps+5_000)/10_000 + fixed
}

// ComputeSplit works out the split of amount under the platform policy and any extra fees.
func ComputeSplit(amount int64, policy FeePolicy, extra []FeeLine) (Split, error) {
	if err := policy.validate(); err != nil {
		return Split{}, err
	}
	if amount <= 0 || amount > MaxAmountMinor {
		return Split{}, invalid("amount must be from 1 to %d", int64(MaxAmountMinor))
	}
	s := Split{GrossMinor: amount, BuyerPaysMinor: amount, SellerNetMinor: amount, Fees: []FeeAmount{}}
	add := func(f FeeAmount) {
		if f.Minor == 0 {
			return
		}
		s.Fees = append(s.Fees, f)
		if f.PaidBy == "buyer" {
			s.BuyerPaysMinor += f.Minor
		} else {
			s.SellerNetMinor -= f.Minor
		}
		if f.Party == PlatformParty {
			s.PlatformMinor += f.Minor
		}
	}
	if policy.Bps > 0 {
		fee := feeOf(amount, policy.Bps, 0)
		buyer := fee * policy.BuyerSharePct / 100
		add(FeeAmount{Party: PlatformParty, Kind: "platform", PaidBy: "buyer", Minor: buyer})
		add(FeeAmount{Party: PlatformParty, Kind: "platform", PaidBy: "seller", Minor: fee - buyer})
	}
	for _, l := range extra {
		if !partyRe.MatchString(l.Party) || l.Party == PlatformParty {
			return Split{}, invalid("extra fee party must be an account name other than %s", PlatformParty)
		}
		if !tokenRe.MatchString(l.Kind) {
			return Split{}, invalid("extra fee kind must be lowercase letters, digits or '_'")
		}
		if l.PaidBy != "seller" && l.PaidBy != "buyer" {
			return Split{}, invalid("extra fee paidBy must be seller or buyer")
		}
		if l.Bps < 0 || l.Bps > 1000 || l.FixedMinor < 0 || l.FixedMinor > amount {
			return Split{}, invalid("extra fee must be 0-1000 bps plus a fixed part no larger than the amount")
		}
		add(FeeAmount{Party: l.Party, Kind: l.Kind, PaidBy: l.PaidBy, Minor: feeOf(amount, l.Bps, l.FixedMinor)})
	}
	if s.SellerNetMinor < 0 {
		return Split{}, invalid("fees paid by the seller exceed the amount")
	}
	return s, nil
}

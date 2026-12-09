package rescue

import (
	"context"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"slices"
	"sort"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Option is one valued way to sell a lot: a destination, a route and the per-tonne breakdown of
// what the farmer nets (§3 layer 2). Every figure is integer cents per tonne of the lot.
type Option struct {
	LotID       string          `json:"lotId"`
	DestID      string          `json:"destId"`
	DestName    string          `json:"destName"`
	Kind        Kind            `json:"kind"`
	Pathway     string          `json:"pathway"`
	Quote       logistics.Quote `json:"quote"`
	ArrivalDays int64           `json:"arrivalDays"`
	DaysLeft    int64           `json:"daysLeftAtArrival"`

	PriceCentsPerT    int64 `json:"priceCentsPerT"`
	PrepCentsPerT     int64 `json:"prepCentsPerT"`
	FreightCentsPerT  int64 `json:"freightCentsPerT"` // full-load rate; consolidation settles the real figure
	DutyCentsPerT     int64 `json:"dutyCentsPerT"`
	SpoilageCentsPerT int64 `json:"spoilageCentsPerT"`
	RiskCentsPerT     int64 `json:"riskCentsPerT"`
	FeeCentsPerT      int64 `json:"feeCentsPerT"` // the seller's platform fee (unified fee engine)
	// FeeWaiver says why the seller's platform fee is waived (farmer_first_year), if it is.
	FeeWaiver string `json:"feeWaiver,omitempty"`
	// BuyerFeeCentsPerT is the buyer's part of the platform fee, on top of the price.
	BuyerFeeCentsPerT int64 `json:"buyerFeeCentsPerT"`
	NetCentsPerT      int64 `json:"netCentsPerT"`

	Corridor  string   `json:"corridor"` // allowed | flagged
	Documents []string `json:"documents,omitempty"`
	Flags     []string `json:"flags,omitempty"`
	Fallback  bool     `json:"fallback,omitempty"`
	// BuyerGrade is the buyer's counterparty grade (R6): A–D, or "new" with fewer than 3 deals.
	BuyerGrade string `json:"buyerGrade,omitempty"`

	DestPoint logistics.Point `json:"-"`
}

// Rejection says why a destination cannot take a lot.
type Rejection struct {
	DestID string `json:"destId"`
	Reason string `json:"reason"`
}

// Rejection reasons.
const (
	RejProduct  = "destination does not take this product"
	RejPathway  = "product has no such use pathway"
	RejGrade    = "grade not accepted"
	RejColdTemp = "cold-stored below the processor's minimum temperature (sugars build up; fries brown)"
	RejCorridor = "corridor blocked"
	RejClock    = "cannot arrive with enough shelf life left"
	RejFloor    = "below the farmer's floor price"
	RejNoRoute  = "no route available"
)

func pct(v, bps int64) int64 { return v * bps / 10000 }

// Evaluate values a lot against every destination. Options come back best first: highest net,
// then the ladder order, then destination id. A guaranteed local feed/compost fallback is always
// the last option, so every lot has at least one.
func Evaluate(ctx context.Context, env Env, l Lot, dests []Destination) ([]Option, []Rejection, error) {
	p, ok := env.Catalog[l.Product]
	if !ok {
		return nil, nil, errUnknownProduct(l.Product)
	}
	reefer, ambient, _ := env.Clock(l)
	var opts []Option
	var rej []Rejection
	for _, d := range dests {
		o, reason, err := value(ctx, env, p, l, d, reefer, ambient)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			rej = append(rej, Rejection{DestID: d.ID, Reason: reason})
			continue
		}
		opts = append(opts, o)
	}
	sortOptions(opts)
	opts = append(opts, fallbackOption(p, l))
	return opts, rej, nil
}

func sortOptions(opts []Option) {
	sort.SliceStable(opts, func(i, j int) bool {
		a, b := opts[i], opts[j]
		if a.NetCentsPerT != b.NetCentsPerT {
			return a.NetCentsPerT > b.NetCentsPerT
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.DestID < b.DestID
	})
}

// FallbackID is the destination id of a lot's guaranteed local feed/compost outlet.
func FallbackID(lotID string) string { return "fallback:" + lotID }

func fallbackOption(p Product, l Lot) Option {
	code := "feed_biogas"
	for _, x := range p.Pathways {
		if x.Kind == Feed {
			code = x.Code
		}
	}
	return Option{LotID: l.ID, DestID: FallbackID(l.ID), DestName: "Local feed / biogas / compost (guaranteed fallback)",
		Kind: Feed, Pathway: code, Corridor: logistics.Allowed, Fallback: true,
		Quote: logistics.Quote{Route: "collect", Mode: logistics.Truck, LoadKg: 26000, Estimate: true}}
}

func accepts(grades []string, g string) bool { return len(grades) == 0 || slices.Contains(grades, g) }

func value(ctx context.Context, env Env, p Product, l Lot, d Destination, reefer, ambient int64) (Option, string, error) {
	if d.Product != l.Product {
		return Option{}, RejProduct, nil
	}
	pw, ok := p.Pathway(d.Pathway, d.Kind)
	if !ok {
		return Option{}, RejPathway, nil
	}
	if !accepts(pw.Grades, l.Grade) || !accepts(d.Grades, l.Grade) {
		return Option{}, RejGrade, nil
	}
	if pw.CheckColdTemp && l.Storage == Cold && l.StorageTempC < pw.MinColdStoreC {
		return Option{}, RejColdTemp, nil
	}
	rule := env.Corridors.Rule(l.Location.Country, d.Location.Country, l.Product)
	if rule.Status == logistics.Blocked {
		return Option{}, RejCorridor, nil
	}
	qs, err := env.Rates.Quotes(ctx, logistics.Request{From: l.Location, To: d.Location, Kg: l.Kg, Product: l.Product})
	if err != nil {
		return Option{}, "", err
	}
	if len(qs) == 0 {
		return Option{}, RejNoRoute, nil
	}
	var best *Option
	for _, q := range qs {
		left := ambient
		loss := p.LossBpsPerDay
		if q.Reefer {
			left, loss = reefer, loss/2 // cold chain slows decay
		}
		if left-q.Days < pw.MinDaysAtArrival {
			continue
		}
		o := Option{LotID: l.ID, DestID: d.ID, DestName: d.Name, Kind: d.Kind, Pathway: d.Pathway, Quote: q,
			ArrivalDays: q.Days, DaysLeft: left - q.Days, PriceCentsPerT: d.PriceCentsPerT, PrepCentsPerT: pw.PrepCentsPerT,
			FreightCentsPerT:  q.CentsPerTonneFull() + rule.FeeCentsPerLoad*1000/q.LoadKg,
			DutyCentsPerT:     pct(d.PriceCentsPerT, rule.TariffBps),
			SpoilageCentsPerT: d.PriceCentsPerT * loss * q.Days / 10000,
			RiskCentsPerT:     pct(d.PriceCentsPerT, d.RiskBps),
			Corridor:          rule.Status, Documents: rule.Documents, DestPoint: d.Location.Point, BuyerGrade: d.BuyerGrade}
		if d.PriceCentsPerT > 0 {
			sp, err := escrow.ComputeSplit(d.PriceCentsPerT, env.Fees, escrow.QuoteOptions{Kind: "rescue_sale", At: env.Now})
			if err != nil {
				return Option{}, "", err
			}
			o.FeeCentsPerT, o.FeeWaiver, o.BuyerFeeCentsPerT = sp.SellerFeeMinor, sp.Waiver, sp.BuyerFeeMinor
		}
		o.NetCentsPerT = o.PriceCentsPerT - o.PrepCentsPerT - o.FreightCentsPerT - o.DutyCentsPerT - o.SpoilageCentsPerT - o.RiskCentsPerT - o.FeeCentsPerT
		if rule.Status == logistics.Flagged && rule.Note != "" {
			o.Flags = append(o.Flags, rule.Note)
		}
		if q.Estimate {
			o.Flags = append(o.Flags, "freight is a table estimate; confirm with a live quote before booking")
		}
		if d.Simulated {
			o.Flags = append(o.Flags, "simulated destination")
		}
		if best == nil || o.NetCentsPerT > best.NetCentsPerT || (o.NetCentsPerT == best.NetCentsPerT && o.ArrivalDays < best.ArrivalDays) {
			best = &o
		}
	}
	if best == nil {
		return Option{}, RejClock, nil
	}
	if l.FloorCentsPerT > 0 && d.Kind <= Processor && best.NetCentsPerT < l.FloorCentsPerT {
		return Option{}, RejFloor, nil
	}
	return *best, "", nil
}

type errUnknownProduct string

func (e errUnknownProduct) Error() string { return "rescue: unknown product " + string(e) }

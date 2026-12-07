package connect

import (
	"context"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// AirRate is one airport pair's general-cargo rate. No air partner is chosen yet (forwarders such
// as the digital air-cargo marketplaces each have their own API); AirTable is the stand-in every
// such connector will replace by implementing logistics.LaneSource for logistics.Air.
type AirRate struct {
	From, To    string // IATA
	CentsPerKg  int64  // all-in, low
	CentsPerKgH int64  // all-in, high
	LoadKg      int64  // priced unit (e.g. one main-deck pallet position)
	TransitDays int64
	Reefer      bool // temperature-controlled service (e.g. cool chain)
}

// AirTable is a fixed air-rate LaneSource, simulated.
type AirTable []AirRate

// Lanes implements logistics.LaneSource.
func (t AirTable) Lanes(_ context.Context, mode logistics.Mode, from, to string, reefer bool) ([]logistics.Lane, error) {
	if mode != logistics.Air {
		return nil, nil
	}
	var out []logistics.Lane
	for _, r := range t {
		if r.From != from || r.To != to || (reefer && !r.Reefer) || r.LoadKg <= 0 {
			continue
		}
		out = append(out, logistics.Lane{Mode: logistics.Air, From: from, To: to, LoadKg: r.LoadKg,
			CentsLow: r.CentsPerKg * r.LoadKg, CentsHigh: r.CentsPerKgH * r.LoadKg, TransitDays: r.TransitDays,
			Reefer: r.Reefer, Source: "air rate (simulated)"})
	}
	return out, nil
}

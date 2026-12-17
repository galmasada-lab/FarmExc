package logistics

import (
	"errors"
	"time"
)

// Shipment states, linked to the spot escrow (ARCHITECTURE.md §6):
//
//	booked → goods_in_transit → arrived → inspected
//	booked → cancelled
//
// goods_in_transit and inspected are the moments the escrow moves to its own goods_in_transit and
// inspected states; the caller does that with the EscrowID on the shipment.
const (
	Booked         = "booked"
	GoodsInTransit = "goods_in_transit"
	Arrived        = "arrived"
	Inspected      = "inspected"
	Cancelled      = "cancelled"
)

// ErrTransition is returned for a state change the shipment does not allow.
var ErrTransition = errors.New("logistics: not allowed in the shipment's current state")

var next = map[string][]string{
	Booked:         {GoodsInTransit, Cancelled},
	GoodsInTransit: {Arrived},
	Arrived:        {Inspected},
}

// ShipmentEvent is one state change.
type ShipmentEvent struct {
	TS    time.Time `json:"ts"`
	State string    `json:"state"`
	Note  string    `json:"note,omitempty"`
}

// Shipment is one booked load. In simulation every shipment is simulated: nothing is booked with
// a real carrier and Simulated is always true until licensed partners are in place (D1).
type Shipment struct {
	ID        string          `json:"id"`
	EscrowID  string          `json:"escrowId,omitempty"`
	Quote     Quote           `json:"quote"`
	Load      Load            `json:"load"`
	Carrier   string          `json:"carrier"`
	State     string          `json:"state"`
	Events    []ShipmentEvent `json:"events"`
	Simulated bool            `json:"simulated"`
	// Temperature breaches reported by reefer telemetry; they flag the arrival inspection.
	TempBreaches int `json:"tempBreaches"`
	// Customs steps on the way (export and import), for the shipment passport.
	Customs []CustomsEntry `json:"customs,omitempty"`
}

// Customs statuses.
const (
	CustomsLodged   = "lodged"   // declaration filed
	CustomsCleared  = "cleared"  // goods released by customs
	CustomsHeld     = "held"     // held for inspection or documents
	CustomsRejected = "rejected" // entry refused
)

// CustomsStatuses lists the valid customs statuses.
var CustomsStatuses = []string{CustomsLodged, CustomsCleared, CustomsHeld, CustomsRejected}

// CustomsEntry is one customs step: where, the declaration reference and its status.
type CustomsEntry struct {
	TS        time.Time `json:"ts"`
	Country   string    `json:"country"`   // ISO 3166-1 alpha-2
	Direction string    `json:"direction"` // export | import
	Ref       string    `json:"ref"`       // declaration or entry number
	Status    string    `json:"status"`
	Note      string    `json:"note,omitempty"`
}

// Book creates a simulated shipment in state booked.
func Book(id, escrowID, carrier string, q Quote, ld Load, now time.Time) *Shipment {
	return &Shipment{ID: id, EscrowID: escrowID, Quote: q, Load: ld, Carrier: carrier, State: Booked,
		Events: []ShipmentEvent{{TS: now, State: Booked}}, Simulated: true}
}

// Advance moves the shipment to state to.
func (s *Shipment) Advance(to, note string, now time.Time) error {
	for _, n := range next[s.State] {
		if n == to {
			s.State = to
			s.Events = append(s.Events, ShipmentEvent{TS: now, State: to, Note: note})
			return nil
		}
	}
	return ErrTransition
}

// RecordTemperature records one reefer reading; a reading outside [lowC, highC] counts as a breach.
// Readings are in tenths of a degree Celsius (integers, D3).
func (s *Shipment) RecordTemperature(tenthsC, lowTenthsC, highTenthsC int64) {
	if tenthsC < lowTenthsC || tenthsC > highTenthsC {
		s.TempBreaches++
	}
}

// InspectionFlag reports whether the arrival inspection must look for temperature damage.
func (s *Shipment) InspectionFlag() bool { return s.TempBreaches > 0 }

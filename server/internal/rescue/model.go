package rescue

import (
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Lot is one surplus lot reported by a farmer, co-op, packhouse or cold store.
type Lot struct {
	ID           string             `json:"id"`
	Owner        string             `json:"owner"` // account
	Product      string             `json:"product"`
	Variety      string             `json:"variety,omitempty"`
	Grade        string             `json:"grade"`
	Kg           int64              `json:"kg"`
	Location     logistics.Location `json:"location"`
	Storage      Storage            `json:"storage"`
	StorageTempC int64              `json:"storageTempC"`
	HarvestedAt  time.Time          `json:"harvestedAt"`
	// SellBy closes the market window before the product itself spoils, e.g. when the new crop
	// arrives. Zero means no window.
	SellBy         time.Time `json:"sellBy,omitempty"`
	FloorCentsPerT int64     `json:"floorCentsPerT"` // farmer's floor for commercial rungs; 0 = none
	Photos         []string  `json:"photos,omitempty"`
	Trace          Trace     `json:"trace"` // farm, plot and co-op member (R1, R2)
	// Details says what kind of surplus this is, where in the chain it sits, why, and whether it
	// happens every season (No Harvest Wasted record fields).
	Details LotDetails `json:"details"`
}

// Destination is a buyer, processor, humanitarian buyer, food bank or feed/compost outlet with
// its delivered price, capacity and specs.
type Destination struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Kind     Kind               `json:"kind"`
	Product  string             `json:"product"`
	Pathway  string             `json:"pathway"`
	Location logistics.Location `json:"location"`
	// Delivered price per tonne of the lot as received (processors quote per input tonne).
	PriceCentsPerT int64    `json:"priceCentsPerT"`
	CapacityKg     int64    `json:"capacityKg"` // 0 = unlimited
	Grades         []string `json:"grades,omitempty"`
	RiskBps        int64    `json:"riskBps"` // expected rejection / counterparty loss on revenue
	// Account is the FarmExc participant account that acts for this buyer: it alone may accept
	// offers made to this destination or place standing orders for it. Empty: not on FarmExc yet.
	Account string `json:"account,omitempty"`
	// BuyerGrade is the account's counterparty grade (R6), set when the market is priced; never stored.
	BuyerGrade string `json:"buyerGrade,omitempty"`
	Simulated  bool   `json:"simulated"`
}

// Env is everything the engine reads besides lots and destinations.
type Env struct {
	Catalog   Catalog
	Rates     logistics.RateSource
	Corridors *logistics.Corridors
	Now       time.Time
	// Fees is the unified fee policy (package escrow): the seller's platform fee is part of every
	// option's net, waived for farmers in their first year. Zero value: no fee.
	Fees escrow.FeePolicy
}

func daysBetween(a, b time.Time) int64 { return int64(b.Sub(a) / (24 * time.Hour)) }

// Clock returns the lot's remaining saleable days at now if shipped in cold chain (reefer) and
// if shipped ambient. A lot in cold storage that leaves the cold chain has at most the product's
// ambient shelf life left. The market window (SellBy) caps both.
func (e Env) Clock(l Lot) (reefer, ambient int64, ok bool) {
	p, found := e.Catalog[l.Product]
	if !found {
		return 0, 0, false
	}
	age := max(0, daysBetween(l.HarvestedAt, e.Now))
	inStore := p.ShelfDays[l.Storage] - age
	if l.Storage == Cold {
		reefer = inStore
		ambient = min(inStore, p.ShelfDays[Ambient])
	} else {
		reefer, ambient = inStore, inStore
	}
	if !l.SellBy.IsZero() {
		w := daysBetween(e.Now, l.SellBy)
		reefer, ambient = min(reefer, w), min(ambient, w)
	}
	return max(0, reefer), max(0, ambient), true
}

// ReservePrice is the decaying reserve: it falls in a straight line from start to the farmer's
// floor as the clock runs down, so lots are sold rather than held until they rot (§1).
func ReservePrice(startCents, floorCents, remainingDays, totalDays int64) int64 {
	if totalDays <= 0 || remainingDays <= 0 {
		return floorCents
	}
	remainingDays = min(remainingDays, totalDays)
	return floorCents + (startCents-floorCents)*remainingDays/totalDays
}

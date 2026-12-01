// Package refdata holds the simulated opening reference (settlement) prices used when an
// instrument is first listed. They are FarmExc simulation values in US cents per unit, chosen
// to be in the range of recent public benchmark prices; they are not live market data (D1, D9).
package refdata

import "github.com/galmasada-lab/farmexc/engine/contracts"

// OpeningCents is the simulated opening settlement price per product, US cents per unit.
var OpeningCents = map[string]int64{
	"WHT": 23_000,  // $230.00/t
	"CRN": 19_000,  // $190.00/t
	"SOY": 40_000,  // $400.00/t
	"RCE": 32_000,  // $320.00/t
	"BRL": 20_000,  // $200.00/t
	"CNL": 48_000,  // $480.00/t
	"KCA": 850_000, // $8,500/t
	"CCO": 700_000, // $7,000/t
	"SGR": 42_000,  // $420.00/t
	"CTN": 150_000, // $1,500/t
	"OLV": 600_000, // $6,000/t
	"DTE": 500_000, // $5,000/t
	"OJC": 450_000, // $4,500/t
	"LCT": 480_000, // $4,800/t live weight
	"FCT": 650_000, // $6,500/t live weight
	"LHG": 210_000, // $2,100/t carcass
	"MLK": 45_000,  // $450.00/t
	"URE": 40_000,  // $400.00/t
	"POT": 35_000,  // $350.00/t
	"H2O": 150_000, // $1,500/ML
	"RFR": 350_000, // $3,500/FEU
}

// Opening returns the simulated opening settlement price for a contract in cents.
func Opening(c contracts.Contract) int64 { return OpeningCents[c.Product.Code] }

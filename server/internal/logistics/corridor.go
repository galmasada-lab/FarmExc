package logistics

// Corridor status for an origin–destination pair (blueprint §3 module 4).
const (
	Allowed = "allowed"
	Flagged = "flagged" // allowed, but the offer carries a warning and the listed documents
	Blocked = "blocked" // never offered
)

// CorridorRule holds the trade rules for one origin → destination country pair, optionally for
// one product. Product-specific rules win over the pair's general rule.
type CorridorRule struct {
	From, To        string   `json:"-"`
	Product         string   `json:"-"` // "" = every product
	Status          string   `json:"status"`
	TariffBps       int64    `json:"tariff_bps"`         // import duty on the delivered price
	FeeCentsPerLoad int64    `json:"fee_cents_per_load"` // permits, inspections
	Phyto           bool     `json:"phyto"`              // phytosanitary certificate required
	Documents       []string `json:"documents,omitempty"`
	LandBorder      bool     `json:"land_border"` // trucks can cross directly
	Note            string   `json:"note,omitempty"`
}

// Corridors is the corridor rules table.
type Corridors struct{ rules map[string]CorridorRule }

// NewCorridors builds the table.
func NewCorridors(rules ...CorridorRule) *Corridors {
	c := &Corridors{rules: map[string]CorridorRule{}}
	for _, r := range rules {
		c.rules[r.From+">"+r.To+">"+r.Product] = r
	}
	return c
}

// Rule returns the rule for a pair and product. Domestic moves are allowed. An international pair
// with no rule on file is flagged, not blocked: in simulation the offer is shown with a warning to
// verify import permits and phytosanitary rules first.
func (c *Corridors) Rule(from, to, product string) CorridorRule {
	if c != nil {
		if r, ok := c.rules[from+">"+to+">"+product]; ok {
			return r
		}
		if r, ok := c.rules[from+">"+to+">"]; ok {
			return r
		}
	}
	if from == to {
		return CorridorRule{From: from, To: to, Status: Allowed, LandBorder: true}
	}
	return CorridorRule{From: from, To: to, Status: Flagged, Phyto: true,
		Documents: []string{"phytosanitary certificate", "import permit (verify)"},
		Note:      "no corridor rule on file: verify import permit, phytosanitary and tariff rules before offering"}
}

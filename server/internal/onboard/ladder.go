package onboard

// Check is one step on the ladder.
type Check struct {
	ID     string `json:"id"`
	Rung   int    `json:"rung"` // the rung this step belongs to
	Done   bool   `json:"done"`
	Points int    `json:"points"`
	Label  string `json:"label"`
}

// Ladder is where a farmer stands. Score is a confidence score out of 100 that buyers see
// next to a verified seller.
type Ladder struct {
	Rung     int     `json:"rung"`     // 0 not yet joined, 1 joined, 2 supplier, 3 verified seller
	RungName string  `json:"rungName"` // "", joined, supplier, verified
	Score    int     `json:"score"`    // 0-100
	CanSell  bool    `json:"canSell"`
	Next     string  `json:"next,omitempty"` // id of the next step to do
	NextHint string  `json:"nextHint,omitempty"`
	Checks   []Check `json:"checks"`
}

// Rung names.
var rungNames = []string{"", "joined", "supplier", "verified"}

// Climb places a farmer on the ladder. identity is an approved identity review (package kyc).
func Climb(f Farmer, sup []Supply, identity bool) Ladder {
	_, hasLoc := f.Coord()
	hasSupply := false
	for _, x := range sup {
		hasSupply = hasSupply || (x.Kg > 0 && x.HarvestMonth != "")
	}
	checks := []Check{
		{ID: "phone", Rung: 1, Done: f.PhoneVerified, Points: 20, Label: "Phone number confirmed"},
		{ID: "crop", Rung: 1, Done: len(f.Crops) > 0, Points: 5, Label: "Main crop named"},
		{ID: "location", Rung: 1, Done: hasLoc, Points: 10, Label: "Farm location shared"},
		{ID: "name", Rung: 2, Done: f.Name != "", Points: 10, Label: "Your name"},
		{ID: "supply", Rung: 2, Done: hasSupply, Points: 15, Label: "What you expect to harvest, how much and when"},
		{ID: "farm", Rung: 2, Done: f.FarmHaE1 > 0, Points: 5, Label: "Farm size"},
		{ID: "vouch", Rung: 3, Done: f.VouchedBy != "", Points: 25, Label: "A co-op or farmer organisation vouches for you"},
		{ID: "identity", Rung: 3, Done: identity, Points: 25, Label: "Identity check approved"},
	}
	l := Ladder{Checks: checks}
	done := map[string]bool{}
	for _, c := range checks {
		done[c.ID] = c.Done
		if c.Done {
			l.Score += c.Points
		}
	}
	l.Score = min(l.Score, 100)
	r1 := done["phone"] && done["location"] && done["crop"]
	r2 := r1 && done["name"] && done["supply"]
	r3 := r2 && (done["vouch"] || done["identity"])
	switch {
	case r3:
		l.Rung = 3
	case r2:
		l.Rung = 2
	case r1:
		l.Rung = 1
	}
	l.RungName = rungNames[l.Rung]
	l.CanSell = r3
	// The next step: the first missing step of the lowest unfinished rung; on rung 3 either
	// the vouch or the identity check will do, so it is offered as one step.
	for _, c := range checks {
		if c.Done || c.ID == "farm" || (c.ID == "identity" && !done["vouch"]) {
			continue
		}
		if c.Rung == 3 && r3 {
			break
		}
		l.Next = c.ID
		break
	}
	l.NextHint = nextHints[l.Next]
	return l
}

var nextHints = map[string]string{
	"phone":    "Confirm your phone number with the code we send you.",
	"location": "Share your farm's location to get weather alerts for it.",
	"crop":     "Tell us your main crop to get its official prices.",
	"name":     "Tell us your name, so buyers know who they deal with.",
	"supply":   "Tell us what you expect to harvest, how much and in which month.",
	"vouch":    "Ask your co-op or farmer organisation to vouch for you on FarmExc, or ask for an identity check.",
}

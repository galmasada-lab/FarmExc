package rescue

// Impact is the public impact counter (§6): tonnes rescued, money returned to farmers and meals
// delivered. Every lot in a plan counts as rescued (none is dumped); food is what goes to
// people (commercial, processor, humanitarian, food bank), the rest to feed, biogas or compost.
type Impact struct {
	RescuedKg     int64 `json:"rescued_kg"`
	FoodKg        int64 `json:"food_kg"`
	FeedCompostKg int64 `json:"feed_compost_kg"`
	FarmerCents   int64 `json:"farmer_cents"`
	Meals         int64 `json:"meals"` // aid and food-bank kg ÷ 0.544 kg per meal (Feeding America's 1.2 lb)
	Simulated     bool  `json:"simulated"`
}

// ImpactOf computes the counter for a plan.
func ImpactOf(p *Plan) Impact {
	im := Impact{Simulated: true}
	for _, a := range p.Assignments {
		im.RescuedKg += a.Kg
		if a.Kind == Feed {
			im.FeedCompostKg += a.Kg
		} else {
			im.FoodKg += a.Kg
		}
		if a.Kind == Humanitarian || a.Kind == FoodBank {
			im.Meals += a.Kg * 1000 / 544
		}
		im.FarmerCents += a.NetCents
	}
	return im
}

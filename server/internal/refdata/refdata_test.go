package refdata

import (
	"testing"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

func TestEveryProductHasAnOnGridPrice(t *testing.T) {
	if len(OpeningCents) != len(contracts.Products) {
		t.Fatalf("%d prices for %d products", len(OpeningCents), len(contracts.Products))
	}
	for _, p := range contracts.Products {
		c, ok := OpeningCents[p.Code]
		if !ok {
			t.Fatalf("%s: no opening price", p.Code)
		}
		ticks, err := p.ToTicks(c)
		if err != nil {
			t.Fatal(err)
		}
		if ticks <= p.LimitTicks() {
			t.Errorf("%s: opening price %d ticks is not above the daily limit %d", p.Code, ticks, p.LimitTicks())
		}
	}
}

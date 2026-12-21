package options

import (
	"math"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

func TestBlack76(t *testing.T) {
	// At the money, r = 0: P = F(2N(σ√T/2) − 1) = 7.9656 for F = 100, σ = 20%, T = 1.
	p, d := Black76Put(100, 100, 1, 0.2, 0)
	if math.Abs(p-7.9656) > 1e-3 || math.Abs(d+0.4602) > 1e-3 {
		t.Fatalf("premium %.4f delta %.4f", p, d)
	}
	// Put–call parity for futures: C − P = e^{−rT}(F − K).
	f, k, tt, s, r := 230.0, 210.0, 0.5, 0.25, 0.04
	put, _ := Black76Put(f, k, tt, s, r)
	sd := s * math.Sqrt(tt)
	d1 := (math.Log(f/k) + sd*sd/2) / sd
	call := math.Exp(-r*tt) * (f*normCDF(d1) - k*normCDF(d1-sd))
	if math.Abs(call-put-math.Exp(-r*tt)*(f-k)) > 1e-9 {
		t.Fatal("parity")
	}
}

func TestQuoteAndChain(t *testing.T) {
	c, _ := contracts.ParseSymbol("FX-WHT-N27")
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if Expiry(c).Format("2006-01-02") != "2027-06-14" {
		t.Fatalf("expiry %s", Expiry(c))
	}
	q, err := Price(c, 23000, 21000, now)
	if err != nil {
		t.Fatal(err)
	}
	if q.PremiumCents <= 0 || q.FloorCents != 21000-q.PremiumCents || q.PerContract != q.PremiumCents*50 || q.Delta >= 0 {
		t.Fatalf("%+v", q)
	}
	ch, err := Chain(c, 23000, now)
	if err != nil || len(ch) != 11 || ch[len(ch)-1].StrikeCents != 23000 {
		t.Fatalf("%v %+v", err, ch)
	}
	for i := 1; i < len(ch); i++ {
		if ch[i].PremiumCents < ch[i-1].PremiumCents || ch[i].StrikeCents%25 != 0 {
			t.Fatalf("chain not increasing / off tick: %+v", ch[i])
		}
	}
	spot, _ := contracts.ParseSymbol("FX-WHT-SPOT")
	if _, err := Price(spot, 23000, 21000, now); err != ErrSpot {
		t.Fatal(err)
	}
	if _, err := Price(c, 23000, 21000, Expiry(c)); err != ErrExpired {
		t.Fatal(err)
	}
}

package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
)

func TestFillCursorRoundTrip(t *testing.T) {
	for _, c := range []FillCursor{{}, {1, 0, 1}, {1765000000123456789, 3, 99}} {
		got, err := ParseFillCursor(c.String())
		if err != nil || got != c {
			t.Fatalf("%v → %q → %v, %v", c, c.String(), got, err)
		}
	}
	for _, bad := range []string{"x", "1.2", "1.2.3.4", "-1.0.1", "1.-1.1", "1.0.0", "a.b.c", "1.0.1 "} {
		if _, err := ParseFillCursor(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

// TestAccountFills posts random futures and spot fills between four accounts and checks every
// account's history, page by page and per symbol, against a model built from the fills.
func TestAccountFills(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	rng := rand.New(rand.NewSource(7))
	accts := []string{"alice", "bob", "carol", "dave"}
	syms := []string{"FX-WHT-Z26", "FX-CRN-H27", "FX-WHT-SPOT"}
	for _, a := range accts {
		if _, err := l.Fund(ctx, a, 1e10, "initial:"+a); err != nil {
			t.Fatal(err)
		}
	}
	type want struct {
		f    AccountFill
		ns   int64
		sh   int
		tid  int64
		acct string
	}
	var model []want
	seq := map[int]uint64{}
	for i := 0; i < 300; i++ {
		sh := rng.Intn(2)
		seq[sh]++
		taker := accts[rng.Intn(4)]
		maker := accts[rng.Intn(4)]
		for maker == taker {
			maker = accts[rng.Intn(4)]
		}
		side := "buy"
		if rng.Intn(2) == 0 {
			side = "sell"
		}
		sym := syms[rng.Intn(3)]
		px := 20000 + int64(rng.Intn(500))*25
		qty := int64(1 + rng.Intn(9))
		// Several trades share a timestamp, so the cursor's tie-break on shard and id is exercised.
		ts := int64(1_765_000_000_000_000_000) + int64(i/3)*1_000_000
		f := Fill{Shard: sh, TradeID: seq[sh], Seq: seq[sh], TSNanos: ts, Symbol: sym, PriceCents: px, Qty: qty,
			Taker: taker, Maker: maker, TakerSide: side, NotionalCents: px * 50 * qty, Spot: strings.HasSuffix(sym, "-SPOT")}
		if err := l.PostTrades(ctx, sh, seq[sh], []Fill{f}); err != nil {
			t.Fatal(err)
		}
		other := map[string]string{"buy": "sell", "sell": "buy"}
		model = append(model,
			want{AccountFill{ID: fmt.Sprintf("s%d:t%d", sh, seq[sh]), TimeMs: ts / 1e6, Symbol: sym, Side: side, Liquidity: "taker", PriceCents: px, Qty: qty, NotionalCents: px * 50 * qty, FeeCents: DefaultFees.TakerCents * qty}, ts, sh, int64(seq[sh]), taker},
			want{AccountFill{ID: fmt.Sprintf("s%d:t%d", sh, seq[sh]), TimeMs: ts / 1e6, Symbol: sym, Side: other[side], Liquidity: "maker", PriceCents: px, Qty: qty, NotionalCents: px * 50 * qty, FeeCents: DefaultFees.MakerCents * qty}, ts, sh, int64(seq[sh]), maker})
	}
	sort.SliceStable(model, func(i, j int) bool {
		a, b := model[i], model[j]
		if a.ns != b.ns {
			return a.ns > b.ns
		}
		if a.sh != b.sh {
			return a.sh > b.sh
		}
		return a.tid > b.tid
	})
	strip := func(f AccountFill) AccountFill { f.TimeNanos, f.shard, f.tradeID = 0, 0, 0; return f }
	for _, a := range accts {
		for _, sym := range append([]string{""}, syms...) {
			var exp []AccountFill
			for _, m := range model {
				if m.acct == a && (sym == "" || m.f.Symbol == sym) {
					exp = append(exp, m.f)
				}
			}
			for _, page := range []int{1, 7, 50, 1000} {
				var got []AccountFill
				cur := FillCursor{}
				for n := 0; ; n++ {
					fs, next, err := l.AccountFills(ctx, a, sym, cur, page)
					if err != nil {
						t.Fatal(err)
					}
					if len(fs) > page {
						t.Fatalf("page of %d returned %d", page, len(fs))
					}
					for _, f := range fs {
						got = append(got, strip(f))
					}
					if next == (FillCursor{}) {
						break
					}
					if len(fs) != page {
						t.Fatalf("short page %d with a next cursor", len(fs))
					}
					cur = next
					if n > 2000 {
						t.Fatal("pagination does not end")
					}
				}
				if len(got) != len(exp) {
					t.Fatalf("%s %q page %d: %d fills, want %d", a, sym, page, len(got), len(exp))
				}
				for i := range exp {
					if got[i] != exp[i] {
						t.Fatalf("%s %q page %d #%d:\n got %+v\nwant %+v", a, sym, page, i, got[i], exp[i])
					}
				}
			}
		}
	}
	// The wire form names neither the counterparty nor internal fields.
	fs, _, _ := l.AccountFills(ctx, "alice", "", FillCursor{}, 5)
	b, _ := json.Marshal(fs)
	for _, a := range []string{"bob", "carol", "dave", "TimeNanos", "shard", "tradeID"} {
		if strings.Contains(string(b), a) {
			t.Fatalf("fills JSON leaks %q: %s", a, b)
		}
	}
	if fs, next, err := l.AccountFills(ctx, "nobody", "", FillCursor{}, 10); err != nil || len(fs) != 0 || next != (FillCursor{}) {
		t.Fatalf("unknown account: %v %v %v", fs, next, err)
	}
	mustReconcile(t, l)
}

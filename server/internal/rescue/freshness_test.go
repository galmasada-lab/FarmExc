package rescue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

func TestFreshnessStatuses(t *testing.T) {
	cat := DefaultCatalog()
	harvest := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tomato := Lot{Product: "tomato", Storage: Ambient, HarvestedAt: harvest} // 7 days ambient → expires 12-08
	at := func(now time.Time, updated time.Time) Freshness {
		return Env{Catalog: cat, Now: now}.Freshness(tomato, updated)
	}
	confirmed := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		now      time.Time
		updated  time.Time
		want     string
		tradable bool
	}{
		{time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC), confirmed, FreshUrgent, true}, // 7-day window: a week left is urgent
		{time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), FreshExpiring, true},
		{time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC), confirmed, FreshStale, false},   // tomatoes: confirm every 24 h
		{time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), confirmed, FreshExpired, false}, // window over beats stale
		{time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), time.Time{}, FreshStale, false}, // never confirmed
	} {
		f := at(c.now, c.updated)
		if f.Status != c.want || f.Tradable != c.tradable {
			t.Errorf("%v: %+v, want %s", c.now, f, c.want)
		}
	}
	f := at(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC), confirmed)
	if f.ConfirmEveryHours != 24 || f.AgeMinutes != 60 || f.WindowDays != 7 || f.HoursLeft != 4*24+15 ||
		f.ExpiresAtMs != time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC).UnixMilli() || f.StaleAtMs != confirmed.Add(24*time.Hour).UnixMilli() {
		t.Errorf("fields %+v", f)
	}

	// Durable goods: a long window is live, confirmed weekly; the sell-by date caps the window.
	wheat := Lot{Product: "wheat", Storage: Ambient, HarvestedAt: harvest}
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	w := Env{Catalog: cat, Now: now}.Freshness(wheat, now.Add(-6*24*time.Hour))
	if w.Status != FreshLive || w.ConfirmEveryHours != 168 {
		t.Errorf("wheat %+v", w)
	}
	wheat.SellBy = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	if w := (Env{Catalog: cat, Now: now}).Freshness(wheat, now); w.Status != FreshExpiring || w.HoursLeft != 24 {
		t.Errorf("sell-by %+v", w)
	}
	if ConfirmEvery(cat["potato"]) != 72*time.Hour {
		t.Error("potatoes keep 35 days ambient: confirm every 3 days")
	}
}

func TestDetailsValidation(t *testing.T) {
	ok := LotDetails{Category: "non_standard", ChainStage: "packhouse", Region: " Bogura ", Reason: "cosmetic_grade",
		Recurrence: "yearly", SeasonMonths: []int{4, 3}}
	d, err := validDetails(ok)
	if err != nil || d.Region != "Bogura" || d.SeasonMonths[0] != 3 {
		t.Fatalf("%+v %v", d, err)
	}
	d, _ = validDetails(LotDetails{Recurrence: "once", SeasonMonths: []int{3}})
	if d.SeasonMonths != nil {
		t.Error("season months only for yearly surplus")
	}
	for _, bad := range []LotDetails{{Category: "rotten"}, {ChainStage: "shop"}, {Reason: "x"}, {Recurrence: "weekly"},
		{Recurrence: "yearly", SeasonMonths: []int{13}}, {Recurrence: "yearly", SeasonMonths: []int{2, 2}}, {Region: "a\nb"}} {
		if _, err := validDetails(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v accepted", bad)
		}
	}
}

// fakeRef serves FAOSTAT-shaped data. Loss, production, processing, feed and trade of Bangladesh
// potatoes 2020–2024 and the importers' quantities are the real FAOSTAT SCL figures (release
// 2026-11-23); the producer prices are made up for the test only.
type fakeRef struct{ fail bool }

func h(t int64) *int64 { v := t * 100; return &v }

func (f fakeRef) FAOItemCountry(_ context.Context, item int, country string) ([]marketintel.FAOYear, error) {
	if f.fail {
		return nil, errors.New("down")
	}
	if item != 116 || country != "BD" {
		return nil, nil
	}
	prod := []int64{9606000, 9887242, 10144835, 10431736, 10601182}
	loss := []int64{723061, 743741, 763432, 789916, 803827}
	proc := []int64{95919, 98635, 101189, 105179, 107200}
	out := []marketintel.FAOYear{{Year: 2019, Price: h(150)}}
	for i := range prod {
		out = append(out, marketintel.FAOYear{Year: 2020 + i, Production: h(prod[i]), Loss: h(loss[i]), Processed: h(proc[i])})
	}
	out[len(out)-1].Price = h(180)
	return out, nil
}

func (f fakeRef) FAOImporters(_ context.Context, item, _ int) ([]marketintel.FAOMarket, error) {
	if item != 116 {
		return nil, nil
	}
	return []marketintel.FAOMarket{
		{Country: "MY", Year: 2024, Imports: 28825275 * 1, Exports: h(10299), Price: h(600), PriceYear: 2023},
		{Country: "AE", Year: 2024, Imports: 22900989, Production: h(1017), Exports: h(255)},
		{Country: "LK", Year: 2024, Imports: 18087518, Production: h(42207), Price: h(150), PriceYear: 2023},
		{Country: "BE", Year: 2024, Imports: 407622062, Price: h(900), PriceYear: 2024},
		{Country: "BD", Year: 2024, Imports: 8729933},
	}, nil
}

func TestOriginHistory(t *testing.T) {
	ys, _ := fakeRef{}.FAOItemCountry(context.Background(), 116, "BD")
	o := originHistory("BD", ys)
	if len(o.Years) != 5 || o.YearsWithLoss != 5 || !o.Recurring || o.LossAvgT != (723061+743741+763432+789916+803827)/5 {
		t.Fatalf("%+v", o)
	}
	if *o.LossAvgPermille != 75 || *o.Years[4].LossPermille != 75 || o.Trend != "rising" || o.TrendPermille != 64 {
		t.Errorf("rates %+v %d %d", o, *o.LossAvgPermille, *o.Years[4].LossPermille)
	}
	if *o.PriceCentsPerT != 18000 || o.PriceYear != 2024 || len(o.Refs) != 2 || o.Refs[0].Dataset != "Supply Utilization Accounts (SCL)" || o.Refs[0].Year != 2024 {
		t.Errorf("price/refs %+v", o)
	}
}

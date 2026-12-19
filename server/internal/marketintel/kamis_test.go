package marketintel

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFAOOfKO(t *testing.T) {
	for name, want := range map[string]int{
		"배추": 358, "양배추": 358, "배": 521, "무": 426, "무말랭이": 0, "방울토마토": 388, "토마토": 388, "깐마늘(국산)": 406,
		"고춧가루": 689, "소/안심": 867, "소고기": 867, "소금": 0, "돼지/삼겹살": 1035, "닭/육계": 1058, "계란/특란": 1062,
		"쌀": 27, "찹쌀": 27, "사과": 515, "참외": 568, "고등어": 0,
	} {
		if got := faoOfKO(name); got != want {
			t.Errorf("faoOfKO(%q) = %d, want %d", name, got, want)
		}
	}
	for k, code := range faoKO {
		if faoNames[code] == "" {
			t.Errorf("%s: FAO code %d is not a product page", k, code)
		}
	}
}

func TestParseKAMIS(t *testing.T) {
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	obs, err := parseKAMIS(fixture(t, "kamis_veg.json"), day, "wholesale")
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 3 { // 무 has no price today
		t.Fatalf("got %d rows: %+v", len(obs), obs)
	}
	o := obs[0]
	if o.Country != "KR" || o.Currency != "KRW" || o.Freq != "D" || o.Period != "2026-12-18" || o.Value != 312000 || o.FAO != 358 ||
		o.Unit != "head" || o.Stage != "wholesale" || o.Item != "배추 월동(1포기) (상품)" {
		t.Errorf("cabbage %+v", o)
	}
	if obs[1].FAO != 388 || obs[1].Unit != "kg" || obs[1].Value != 784000 {
		t.Errorf("cherry tomato %+v", obs[1])
	}
	for in, want := range map[string]string{"1kg": "kg", "20kg": "20 kg", "1포기": "head", "30구": "30 eggs", "10개": "10 pieces", "100g": "100 g", "1L": "1L"} {
		if got := kamisUnit(in); got != want {
			t.Errorf("kamisUnit(%q) = %q, want %q", in, got, want)
		}
	}
	if obs[2].FAO != 406 {
		t.Errorf("garlic %+v", obs[2])
	}
	none, err := parseKAMIS(fixture(t, "kamis_none.json"), day, "retail")
	if err != nil || len(none) != 0 {
		t.Errorf("holiday: %v %v", none, err)
	}
	if _, err := parseKAMIS([]byte(`{"data":["200"]}`), day, "retail"); err == nil {
		t.Error("error code 200 (wrong key) should fail")
	}
	if _, err := parseKAMIS([]byte(`{"data":{"error_code":"900"}}`), day, "retail"); err == nil {
		t.Error("error code 900 should fail")
	}
}

func TestFetchKAMIS(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/service/price/xml.do" || q.Get("action") != "dailyPriceByCategoryList" || q.Get("p_cert_key") != "kk" ||
			q.Get("p_cert_id") != "kid" || q.Get("p_returntype") != "json" {
			http.Error(w, "bad request "+r.URL.String(), 400)
			return
		}
		if q.Get("p_item_category_code") == "200" && q.Get("p_regday") == "2026-12-18" {
			w.Write(fixture(t, "kamis_veg.json"))
			return
		}
		w.Write(fixture(t, "kamis_none.json"))
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	c := FromEnv(func(k string) string {
		return map[string]string{"FARMEXC_OPEN_DATA": "live", "FARMEXC_KAMIS_KEY": "kk", "FARMEXC_KAMIS_ID": "kid", "FARMEXC_KAMIS_URL": srv.URL + "/"}[k]
	})
	s := New(c, nil, nil, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	on := false
	for _, src := range s.Sources() {
		if src.ID == "kr-kamis" {
			on = src.On
		}
	}
	if !on {
		t.Fatal("kr-kamis should be on with a key and id")
	}
	obs, err := fetchKAMIS(context.Background(), s, now.AddDate(0, 0, -1))
	if err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 20 { // 2 days x 2 classes x 5 categories
		t.Errorf("%d calls", n)
	}
	if len(obs) != 6 || !strings.HasPrefix(obs[0].Item, "배추") {
		t.Errorf("%d rows %+v", len(obs), obs)
	}
	off := New(FromEnv(func(k string) string {
		return map[string]string{"FARMEXC_OPEN_DATA": "live", "FARMEXC_KAMIS_KEY": "kk"}[k]
	}), nil, nil, nil, nil)
	for _, src := range off.Sources() {
		if src.ID == "kr-kamis" && src.On {
			t.Error("kr-kamis needs the member id too")
		}
	}
}

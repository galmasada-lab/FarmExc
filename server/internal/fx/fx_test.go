package fx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"database/sql"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

const ecbXML = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
<gesmes:subject>Reference rates</gesmes:subject>
<Cube><Cube time='2026-12-18'>
<Cube currency='USD' rate='1.0500'/><Cube currency='JPY' rate='157.50'/><Cube currency='GBP' rate='0.8400'/><Cube currency='ILS' rate='3.7800'/>
</Cube></Cube></gesmes:Envelope>`

const erJSON = `{"result":"success","base_code":"USD","time_last_update_unix":1797638400,
"rates":{"USD":1,"KES":129.25,"ILS":3.65,"EUR":0.95,"INR":84.123456,"BIF":2950,"KWD":0.3071,"XXX":-1,"TINY":1e-9}}`

func TestParseMicro(t *testing.T) {
	for in, want := range map[string]int64{"1": 1_000_000, "1.05": 1_050_000, "129.25": 129_250_000, "0.0000005": 1, "84.1234567": 84_123_457, "1e2": 100_000_000} {
		got, err := parseMicro(in)
		if err != nil || got != want {
			t.Errorf("parseMicro(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1", "abc", "0", "0.0000001"} {
		if _, err := parseMicro(bad); err == nil {
			t.Errorf("parseMicro(%q) accepted", bad)
		}
	}
}

func TestParseECB(t *testing.T) {
	rs, err := ParseECB([]byte(ecbXML))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range rs {
		got[r.Currency] = r.PerUSD
		if r.Day != "2026-12-18" || r.Source != "ecb" {
			t.Fatalf("bad rate %+v", r)
		}
	}
	// EUR per USD = 1/1.05; JPY per USD = 157.5/1.05 = 150
	if got["EUR"] != 952_381 || got["JPY"] != 150_000_000 || got["GBP"] != 800_000 || got["ILS"] != 3_600_000 {
		t.Fatalf("rates %v", got)
	}
	if _, ok := got["USD"]; ok {
		t.Fatal("USD should not be listed")
	}
}

func TestParseERAPI(t *testing.T) {
	rs, err := ParseERAPI([]byte(erJSON))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range rs {
		got[r.Currency] = r.PerUSD
	}
	if got["KES"] != 129_250_000 || got["INR"] != 84_123_456 || got["BIF"] != 2_950_000_000 {
		t.Fatalf("rates %v", got)
	}
	if _, ok := got["XXX"]; ok {
		t.Fatal("negative rate kept")
	}
	if _, err := ParseERAPI([]byte(`{"result":"error"}`)); err == nil {
		t.Fatal("error answer accepted")
	}
}

func TestConvert(t *testing.T) {
	r := Rates{Rates: map[string]Rate{
		"USD": {PerUSD: Micro}, "KES": {PerUSD: 129_250_000}, "JPY": {PerUSD: 150_000_000}, "KWD": {PerUSD: 307_100}, "EUR": {PerUSD: 952_381},
	}}
	cases := []struct {
		amt      int64
		from, to string
		want     int64
	}{
		{10_000, "USD", "KES", 1_292_500},   // $100 → KES 12,925.00
		{1_292_500, "KES", "USD", 10_000},   // and back
		{10_000, "USD", "JPY", 15_000},      // $100 → ¥15,000 (0 digits)
		{15_000, "JPY", "USD", 10_000},      // back
		{10_000, "USD", "KWD", 30_710},      // $100 → KWD 30.710 (3 digits)
		{-10_000, "USD", "KES", -1_292_500}, // sign kept
		{1, "KES", "USD", 0},                // KES 0.01 rounds to 0 cents
		{777, "EUR", "EUR", 777},
	}
	for _, c := range cases {
		got, err := r.Convert(c.amt, c.from, c.to)
		if err != nil || got != c.want {
			t.Errorf("Convert(%d %s→%s) = %d, %v; want %d", c.amt, c.from, c.to, got, err, c.want)
		}
	}
	if _, err := r.Convert(1, "USD", "ZZZ"); err == nil {
		t.Fatal("unknown currency converted")
	}
}

func TestCurrencyOf(t *testing.T) {
	for cc, want := range map[string]string{"KE": "KES", "il": "ILS", "FR": "EUR", "IN": "INR", "SN": "XOF", "BD": "BDT", "US": "USD", "??": "USD"} {
		if got := CurrencyOf(cc); got != want {
			t.Errorf("CurrencyOf(%s) = %s, want %s", cc, got, want)
		}
	}
	if n := len(Countries()); n < 240 {
		t.Fatalf("only %d countries", n)
	}
	if MinorDigits("JPY") != 0 || MinorDigits("KWD") != 3 || MinorDigits("KES") != 2 {
		t.Fatal("minor digits")
	}
}

func server(t *testing.T, ecbFail bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ecb":
			if ecbFail {
				http.Error(w, "down", 503)
				return
			}
			w.Write([]byte(ecbXML))
		case "/er":
			w.Write([]byte(erJSON))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func syncAndCheck(t *testing.T, db *sql.DB) {
	srv := server(t, false)
	s := New(Config{ECBURL: srv.URL + "/ecb", ERURL: srv.URL + "/er"}, db, nil, func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) }, nil)
	ctx := context.Background()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := s.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Rates["ILS"].Source != "ecb" || r.Rates["ILS"].PerUSD != 3_600_000 {
		t.Fatalf("ECB should win for ILS: %+v", r.Rates["ILS"])
	}
	if r.Rates["KES"].Source != "erapi" || r.Rates["USD"].PerUSD != Micro {
		t.Fatalf("rates %+v", r.Rates)
	}
	if len(r.Attributions) != 2 || r.Updated != "2026-12-19" {
		t.Fatalf("attributions %v updated %s", r.Attributions, r.Updated)
	}
	// A second sync on the same day replaces, it does not duplicate.
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSyncMemory(t *testing.T) { syncAndCheck(t, nil) }

func TestSyncPostgres(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	syncAndCheck(t, db)
}

func TestSyncOneSourceDown(t *testing.T) {
	srv := server(t, true)
	s := New(Config{ECBURL: srv.URL + "/ecb", ERURL: srv.URL + "/er"}, nil, nil, nil, nil)
	n, err := s.Sync(context.Background())
	if err != nil || n == 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	s2 := New(Config{ECBURL: srv.URL + "/none", ERURL: srv.URL + "/none"}, nil, nil, nil, nil)
	if _, err := s2.Sync(context.Background()); err == nil {
		t.Fatal("both sources down should fail")
	}
}

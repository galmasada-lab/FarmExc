package sanctions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// The fixtures follow each publisher's real format; the names are invented.

const unXML = `<?xml version="1.0" encoding="UTF-8"?>
<CONSOLIDATED_LIST xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" dateGenerated="2026-12-20T00:00:00">
<INDIVIDUALS>
<INDIVIDUAL><DATAID>6908001</DATAID><VERSIONNUM>1</VERSIONNUM><FIRST_NAME>KARIM</FIRST_NAME><SECOND_NAME>ABDUL</SECOND_NAME><THIRD_NAME>SAMPLEZADA</THIRD_NAME>
<UN_LIST_TYPE>Al-Qaida</UN_LIST_TYPE><REFERENCE_NUMBER>QDi.901</REFERENCE_NUMBER><LISTED_ON>2010-01-01</LISTED_ON>
<NAME_ORIGINAL_SCRIPT>كريم عبد</NAME_ORIGINAL_SCRIPT><NATIONALITY><VALUE>Afghanistan</VALUE></NATIONALITY>
<INDIVIDUAL_ALIAS><QUALITY>Good</QUALITY><ALIAS_NAME>Karim Samplezade</ALIAS_NAME></INDIVIDUAL_ALIAS>
<INDIVIDUAL_ALIAS><QUALITY>Low</QUALITY><ALIAS_NAME>Abu Karim</ALIAS_NAME></INDIVIDUAL_ALIAS>
<INDIVIDUAL_ADDRESS><COUNTRY>Pakistan</COUNTRY></INDIVIDUAL_ADDRESS>
</INDIVIDUAL>
</INDIVIDUALS>
<ENTITIES>
<ENTITY><DATAID>6908002</DATAID><VERSIONNUM>1</VERSIONNUM><FIRST_NAME>GREEN VALLEY SAMPLE TRADING COMPANY</FIRST_NAME>
<UN_LIST_TYPE>DPRK</UN_LIST_TYPE><REFERENCE_NUMBER>KPe.950</REFERENCE_NUMBER>
<ENTITY_ALIAS><QUALITY>a.k.a.</QUALITY><ALIAS_NAME>Green Valley Samples Ltd</ALIAS_NAME></ENTITY_ALIAS>
<ENTITY_ADDRESS><COUNTRY>Democratic People's Republic of Korea</COUNTRY></ENTITY_ADDRESS>
</ENTITY>
</ENTITIES>
</CONSOLIDATED_LIST>`

const euXML = `<?xml version="1.0" encoding="UTF-8"?>
<export xmlns="http://eu.europa.ec/fpi/fsd/export" generationDate="2026-12-20T00:00:00.000+01:00" globalFileId="1">
<sanctionEntity designationDetails="" unitedNationId="" euReferenceNumber="EU.9001.77" logicalId="900177">
<regulation regulationType="regulation" organisationType="council" publicationDate="2022-03-01" programme="RUS" logicalId="1"/>
<subjectType code="person" classificationCode="P"/>
<nameAlias firstName="Olga" middleName="Petrovna" lastName="Sampleova" wholeName="Olga Petrovna Sampleova" function="" gender="F" title="" nameLanguage="" strong="true" regulationLanguage="en" logicalId="2"/>
<nameAlias firstName="" middleName="" lastName="" wholeName="Ольга Петровна Сэмплова" function="" gender="F" title="" nameLanguage="RU" strong="true" regulationLanguage="en" logicalId="3"/>
<citizenship region="" countryIso2Code="RU" countryDescription="RUSSIAN FEDERATION" regulationLanguage="en" logicalId="4"/>
</sanctionEntity>
<sanctionEntity designationDetails="" unitedNationId="" euReferenceNumber="EU.9002.11" logicalId="900211">
<regulation regulationType="regulation" organisationType="council" publicationDate="2023-01-01" programme="BLR" logicalId="5"/>
<subjectType code="enterprise" classificationCode="E"/>
<nameAlias wholeName="Belgrain Sample Export JSC" strong="true" logicalId="6"/>
<address city="Minsk" countryIso2Code="BY" countryDescription="BELARUS" logicalId="7"/>
</sanctionEntity>
</export>`

const sdnCSV = "36,\"AERO SAMPLE CARIBBEAN\",-0- ,\"CUBA\",-0- ,-0- ,-0- ,-0- ,-0- ,-0- ,-0- ,-0- \r\n" +
	"7001,\"SAMPLEMAN, Diego Alberto\",\"individual\",\"SDNTK\",-0- ,-0- ,-0- ,-0- ,-0- ,-0- ,-0- ,\"DOB 01 Jan 1970.\"\r\n" +
	"7002,\"SAMPLE STAR\",\"vessel\",\"IRAN\",-0- ,\"9ABC\",\"Crude Oil Tanker\",-0- ,-0- ,\"Iran\",-0- ,-0- \r\n" +
	"\x1a\r\n"
const altCSV = "7001,101,\"aka\",\"SAMPLEMANN, Diego\",-0- \r\n36,102,\"aka\",\"AEROSAMPLE\",-0- \r\n"
const addCSV = "7001,201,-0- ,\"Culiacan, Sinaloa\",\"Mexico\",-0- \r\n36,202,-0- ,\"Havana\",\"Cuba\",-0- \r\n"

func fixtures(t *testing.T) []Entry {
	t.Helper()
	un, err := ParseUN(strings.NewReader(unXML))
	if err != nil {
		t.Fatal(err)
	}
	eu, err := ParseEU(strings.NewReader(euXML))
	if err != nil {
		t.Fatal(err)
	}
	of, err := ParseOFAC(strings.NewReader(sdnCSV), strings.NewReader(altCSV), strings.NewReader(addCSV))
	if err != nil {
		t.Fatal(err)
	}
	return append(append(un, eu...), of...)
}

func TestParsers(t *testing.T) {
	es := fixtures(t)
	if len(es) != 6 {
		t.Fatalf("want 6 entries (vessel skipped), got %d: %+v", len(es), es)
	}
	un := es[0]
	if un.Ref != "QDi.901" || un.Kind != Person || un.Name != "KARIM ABDUL SAMPLEZADA" || len(un.Aliases) != 2 || un.Programme != "Al-Qaida" ||
		strings.Join(un.Countries, "|") != "Afghanistan|Pakistan" {
		t.Errorf("UN individual: %+v", un)
	}
	if es[1].Kind != Entity || es[1].Aliases[0] != "Green Valley Samples Ltd" {
		t.Errorf("UN entity: %+v", es[1])
	}
	eu := es[2]
	if eu.Ref != "EU.9001.77" || eu.Kind != Person || eu.Name != "Olga Petrovna Sampleova" || len(eu.Aliases) != 1 || eu.Countries[0] != "RU" || eu.Programme != "RUS" {
		t.Errorf("EU person: %+v", eu)
	}
	if es[3].Kind != Entity || es[3].Countries[0] != "BY" {
		t.Errorf("EU entity: %+v", es[3])
	}
	ofp := es[5]
	if ofp.Ref != "7001" || ofp.Kind != Person || ofp.Name != "Diego Alberto SAMPLEMAN" || ofp.Aliases[0] != "Diego SAMPLEMANN" || ofp.Countries[0] != "Mexico" {
		t.Errorf("OFAC person: %+v", ofp)
	}
	if es[4].Kind != Entity || es[4].Aliases[0] != "AEROSAMPLE" || es[4].Countries[0] != "Cuba" {
		t.Errorf("OFAC entity: %+v", es[4])
	}
	if _, err := ParseUN(strings.NewReader("<CONSOLIDATED_LIST><INDIVIDUAL>")); err == nil {
		t.Error("broken UN XML accepted")
	}
}

func TestMatching(t *testing.T) {
	ix := NewIndex(fixtures(t))
	cases := []struct {
		q    string
		want string // list:ref of the best hit, "" = none
	}{
		{"Karim Abdul Samplezada", "un:QDi.901"},
		{"SAMPLEZADA, Karim Abdul", "un:QDi.901"},
		{"Karim Abdul Samplezadah", "un:QDi.901"}, // spelling variant
		{"Karim Samplezade", "un:QDi.901"},        // alias
		{"Abu Karim", ""},                         // low-quality alias not screened
		{"Olga Sampleova", "eu:EU.9001.77"},       // middle name missing
		{"Ольга Петровна Сэмплова", "eu:EU.9001.77"},
		{"Belgrain Sample Export", "eu:EU.9002.11"}, // legal form dropped
		{"Diego Samplemann", "ofac:7001"},
		{"Díego Alberto Sámpleman", "ofac:7001"}, // accents
		{"Green Valley Sample Trading Co.", "un:KPe.950"},
		{"Green Valley Farms Cooperative", ""},
		{"Karim Rahman", ""},
		{"Diego", ""},
		{"Sample Star", ""}, // vessels are not screened
		{"Rahima Begum", ""},
	}
	for _, c := range cases {
		hits := ix.Search(c.q)
		got := ""
		if len(hits) > 0 {
			got = hits[0].List + ":" + hits[0].Ref
		}
		if got != c.want {
			t.Errorf("Search(%q) = %s (%+v), want %q", c.q, got, hits, c.want)
		}
	}
	if Score([]string{"a"}, []string{"a"}) != 100 || Score(nil, []string{"a"}) != 0 {
		t.Error("score edge cases")
	}
	if jw := jaroWinkler("martha", "marhta"); jw < 0.96 || jw > 0.962 {
		t.Errorf("jaro-winkler(martha, marhta) = %f, want 0.961", jw)
	}
	if h, ok := JurisdictionHit("ir"); !ok || h.Kind != "jurisdiction" {
		t.Error("Iran not flagged")
	}
	if _, ok := JurisdictionHit("BD"); ok {
		t.Error("Bangladesh flagged")
	}
}

func TestFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if c, err := FromEnv(env(nil)); err != nil || c.Live || c.Every != 24*time.Hour {
		t.Fatalf("default: %+v %v", c, err)
	}
	if c, err := FromEnv(env(map[string]string{"FARMEXC_SANCTIONS": "live", "FARMEXC_SANCTIONS_EVERY": "6h"})); err != nil || !c.Live || c.Every != 6*time.Hour {
		t.Fatalf("live: %+v %v", c, err)
	}
	for _, m := range []map[string]string{{"FARMEXC_SANCTIONS": "on"}, {"FARMEXC_SANCTIONS_EVERY": "5m"}} {
		if _, err := FromEnv(env(m)); err == nil {
			t.Errorf("%v accepted", m)
		}
	}
}

func lowMinimums(t *testing.T) {
	old := minEntries
	minEntries = map[string]int{UN: 1, EU: 1, OFAC: 1}
	t.Cleanup(func() { minEntries = old })
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func open(t *testing.T) (*Service, *kyc.Service) {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	tick := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { tick = tick.Add(time.Second); return tick }
	s := &Service{DB: l.DB, Now: now, Log: quiet()}
	return s, &kyc.Service{DB: l.DB, Now: now, Screener: s}
}

func TestScreeningHoldsApproval(t *testing.T) {
	lowMinimums(t)
	s, k := open(t)
	ctx := context.Background()
	// No list loaded yet: recorded as not screened, approval not held.
	if _, err := k.Submit(ctx, "farmer1", kyc.Input{AccountType: "farmer", LegalName: "Rahima Begum", Country: "BD"}); err != nil {
		t.Fatal(err)
	}
	sc, ok, err := s.Latest(ctx, "farmer1")
	if err != nil || !ok || sc.Result != NotScreened || sc.Review != ReviewNone {
		t.Fatalf("before lists: %+v %v %v", sc, ok, err)
	}
	if err := s.Store(ctx, UN, UNURL, []byte(unXML), fixtures(t)[:2]); err != nil {
		t.Fatal(err)
	}
	of, _ := ParseOFAC(strings.NewReader(sdnCSV), strings.NewReader(altCSV), nil)
	if err := s.Store(ctx, OFAC, OFACURL, []byte(sdnCSV), of); err != nil {
		t.Fatal(err)
	}
	if err := s.Store(ctx, EU, EUURL, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty list stored: %v", err)
	}
	// A listed name is held for review.
	if _, err := k.Submit(ctx, "trader1", kyc.Input{AccountType: "trader", LegalName: "Diego Samplemann", Country: "MX", Organisation: "Sinaloa Fresh Produce"}); err != nil {
		t.Fatal(err)
	}
	sc, _, _ = s.Latest(ctx, "trader1")
	if sc.Result != PossibleMatch || sc.Review != ReviewPending || sc.Hits[0].Ref != "7001" || !strings.Contains(sc.Lists, "ofac:") {
		t.Fatalf("listed trader: %+v", sc)
	}
	if _, err := k.Decide(ctx, "op", "trader1", true, ""); !errors.Is(err, kyc.ErrScreening) {
		t.Fatalf("approval despite a possible match: %v", err)
	}
	if _, err := k.Decide(ctx, "op", "trader1", false, "Please provide your registry extract"); err != nil {
		t.Fatalf("rejection should still be possible: %v", err)
	}
	// Review: false positive releases the hold; an unchanged resubmission is not re-raised.
	if _, err := s.Review(ctx, "op", sc.ID, "maybe", "checked"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad outcome: %v", err)
	}
	if _, err := s.Review(ctx, "op", sc.ID, ReviewFalsePositive, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("review without note: %v", err)
	}
	r, err := s.Review(ctx, "op", sc.ID, ReviewFalsePositive, "Different date of birth on passport copy, 1988 vs 1970")
	if err != nil || r.Review != ReviewFalsePositive || r.ReviewedBy != "op" {
		t.Fatalf("review: %+v %v", r, err)
	}
	if _, err := s.Review(ctx, "op", sc.ID, ReviewConfirmed, "Changed my mind"); !errors.Is(err, ErrState) {
		t.Fatalf("second review: %v", err)
	}
	if _, err := s.Review(ctx, "op", 99999, ReviewConfirmed, "Unknown id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := k.Submit(ctx, "trader1", kyc.Input{AccountType: "trader", LegalName: "Diego Samplemann", Country: "MX", Organisation: "Sinaloa Fresh Produce"}); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := s.Latest(ctx, "trader1"); again.ID != sc.ID {
		t.Fatalf("unchanged screening recorded again: %+v", again)
	}
	if _, err := k.Decide(ctx, "op", "trader1", true, ""); err != nil {
		t.Fatalf("approval after false positive: %v", err)
	}
	// Embargoed country needs review even with a clean name.
	if _, err := k.Submit(ctx, "buyer9", kyc.Input{AccountType: "institution", LegalName: "Tehran Food Imports", Country: "IR"}); err != nil {
		t.Fatal(err)
	}
	if b, why, _ := s.Blocked(ctx, "buyer9"); !b || why == "" {
		t.Fatal("embargoed country not held")
	}
	// Clean farmer: after the lists load, a rescreen records the clear result; approval passes.
	if n, err := s.Rescreen(ctx); err != nil || n != 1 {
		t.Fatalf("rescreen: %d %v", n, err)
	}
	sc, _, _ = s.Latest(ctx, "farmer1")
	if sc.Result != Clear {
		t.Fatalf("farmer after lists: %+v", sc)
	}
	if _, err := k.Decide(ctx, "op", "farmer1", true, ""); err != nil {
		t.Fatal(err)
	}
	// Confirmed match stays blocked; records cannot be deleted or rewritten.
	sc, _, _ = s.Latest(ctx, "buyer9")
	if _, err := s.Review(ctx, "op", sc.ID, ReviewConfirmed, "Account is in a comprehensively embargoed country"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Decide(ctx, "op", "buyer9", true, ""); !errors.Is(err, kyc.ErrScreening) {
		t.Fatalf("confirmed match approved: %v", err)
	}
	if _, err := s.DB.Exec(`DELETE FROM sanctions_screenings`); err == nil {
		t.Fatal("screenings deletable")
	}
	if _, err := s.DB.Exec(`UPDATE sanctions_screenings SET hits = '[]' WHERE account = 'trader1'`); err == nil {
		t.Fatal("screenings rewritable")
	}
	q, err := s.Queue(ctx, ReviewConfirmed)
	if err != nil || len(q) != 1 || q[0].Account != "buyer9" {
		t.Fatalf("queue: %+v %v", q, err)
	}
	// A restart loads the stored lists.
	s2 := &Service{DB: s.DB, Log: quiet()}
	if err := s2.Load(ctx); err != nil || s2.idx.Len() != 4 || len(s2.Check([]string{"Karim Samplezade"}, "")) != 1 {
		t.Fatalf("reload: %v %d", err, s2.idx.Len())
	}
	st := s2.Status()
	if len(st) != 3 || st[0].Entries != 2 || st[1].FetchedMs != 0 || st[2].Entries != 2 {
		t.Fatalf("status %+v", st)
	}
}

func TestRefreshDownloads(t *testing.T) {
	lowMinimums(t)
	s, _ := open(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/un.xml":
			fmt.Fprint(w, unXML)
		case "/eu.xml":
			http.Error(w, "outage", http.StatusServiceUnavailable)
		case "/ofac/SDN.CSV":
			fmt.Fprint(w, sdnCSV)
		case "/ofac/ALT.CSV":
			fmt.Fprint(w, altCSV)
		case "/ofac/ADD.CSV":
			fmt.Fprint(w, addCSV)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldUN, oldEU, oldOFAC := UNURL, EUURL, OFACURL
	UNURL, EUURL, OFACURL = srv.URL+"/un.xml", srv.URL+"/eu.xml", srv.URL+"/ofac/"
	defer func() { UNURL, EUURL, OFACURL = oldUN, oldEU, oldOFAC }()
	errs := s.Refresh(context.Background())
	if len(errs) != 1 || errs[EU] == nil {
		t.Fatalf("errors: %v", errs)
	}
	st := s.Status()
	if st[0].Entries != 2 || st[1].LastError == "" || st[2].Entries != 2 || st[0].SHA256 == "" {
		t.Fatalf("status %+v", st)
	}
	if h := s.Check([]string{"Aero Sample Caribbean"}, ""); len(h) != 1 || h[0].List != OFAC {
		t.Fatalf("check: %+v", h)
	}
}

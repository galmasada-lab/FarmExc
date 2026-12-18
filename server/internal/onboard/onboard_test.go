package onboard

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+254 712-345 678": "+254712345678", "00254712345678": "+254712345678", "+972 (54) 123.4567": "+972541234567",
	} {
		if got, err := NormalizePhone(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "0712345678", "+0123456789", "+2547123x5678", "+1234567", "254+712345678"} {
		if _, err := NormalizePhone(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q accepted", bad)
		}
	}
	if CountryForPhone("+254712345678") != "KE" || CountryForPhone("+972541234567") != "IL" || CountryForPhone("+15551234567") != "US" {
		t.Error("country from calling code")
	}
	if m := MaskPhone("+254712345678"); m != "+254 *** 678" {
		t.Error(m)
	}
	s := &Service{Key: []byte(strings.Repeat("k", 32))}
	a := s.AccountFor("+254712345678")
	if !IsFarmerAccount(a) || a != s.AccountFor("+254712345678") || a == s.AccountFor("+254712345679") {
		t.Error("account mapping", a)
	}
	if strings.Contains(a, "254712") {
		t.Error("account must not reveal the number")
	}
}

func TestParsing(t *testing.T) {
	for in, want := range map[string]int64{
		"20 t": 20000, "I have 2.5 tons of potatoes": 2500, "tani 20": 20000, "magunia 40": 2000, "40 bags": 2000,
		"500 kg": 500, "יש לי 20 טון תפוחי אדמה": 20000, "1,5 t": 1500, "300 sacs de maïs": 15000,
	} {
		if got, ok := parseQty(in); !ok || got != want {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
	for _, none := range []string{"20 tomatoes", "hello", "20", "-1.2921, 36.8219"} {
		if got, ok := parseQty(none); ok {
			t.Errorf("%q read as %d kg", none, got)
		}
	}
	for in, want := range map[string]int64{"3 ha": 30, "2.5 hectares": 25, "10 acres": 40, "50 דונם": 50} {
		if got, ok := parseFarmHaE1(in); !ok || got != want {
			t.Errorf("%q: %d", in, got)
		}
	}
	for in, want := range map[string]string{
		"I have 20 t potatoes": "potatoes", "nina viazi": "potatoes", "mahindi tani 3": "maize", "pommes de terre": "potatoes",
		"j'ai du maïs": "maize", "תפוחי אדמה": "potatoes", "אני מגדל תמרים": "dates", "We grow coffee": "coffee",
		"price please": "", "my team": "",
	} {
		if got := FindCrop(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
	if id, ok := CropID("Maize (corn)"); !ok || id != "maize" {
		t.Error(id)
	}
	s := &Service{Now: func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }}
	for in, want := range map[string]string{"March": "2027-03", "Machi": "2027-03", "décembre": "2026-12", "מרץ": "2027-03", "2027-07": "2027-07", "mar": "2027-03"} {
		if got := s.parseMonth(in, false); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if s.parseMonth("3", true) != "2027-03" || s.parseMonth("3", false) != "" {
		t.Error("bare month number only when asked")
	}
	if MonthLabel("sw", "2027-03") != "Machi 2027" || kgLabel(2500) != "2.5 t" || kgLabel(20000) != "20 t" || kgLabel(500) != "500 kg" {
		t.Error("labels")
	}
	for _, l := range Langs {
		for k := range msgs["en"] {
			if _, ok := msgs[l][k]; !ok {
				t.Errorf("%s: missing %s", l, k)
			}
		}
	}
}

func TestClimb(t *testing.T) {
	f := Farmer{PhoneVerified: true}
	if l := Climb(f, nil, false); l.Rung != 0 || l.Next != "crop" || l.CanSell {
		t.Errorf("%+v", l)
	}
	f.Crops = []string{"maize"}
	f.latE4.Valid, f.lonE4.Valid = true, true
	if l := Climb(f, nil, false); l.Rung != 1 || l.Next != "name" || l.Score != 35 {
		t.Errorf("%+v", l)
	}
	f.Name = "Amina"
	sup := []Supply{{Product: "maize", HarvestMonth: "2027-03", Kg: 2000}}
	if l := Climb(f, sup, false); l.Rung != 2 || l.Next != "vouch" || l.CanSell || l.Score != 60 {
		t.Errorf("%+v", l)
	}
	if l := Climb(f, sup, true); l.Rung != 3 || !l.CanSell || l.Next != "" || l.Score != 85 {
		t.Errorf("identity: %+v", l)
	}
	f.VouchedBy = "coop-a"
	f.FarmHaE1 = 30
	if l := Climb(f, sup, true); l.Rung != 3 || l.Score != 100 {
		t.Errorf("full: %+v", l)
	}
	// A vouch alone does not skip the earlier rungs.
	if l := Climb(Farmer{VouchedBy: "coop-a"}, nil, false); l.Rung != 0 || l.CanSell {
		t.Errorf("%+v", l)
	}
}

type fakePrices struct{}

func (fakePrices) Latest(_ context.Context, f marketintel.Filter, _ int) ([]marketintel.Series, error) {
	if f.Commodity != "potatoes" || f.Country != "" {
		return nil, nil
	}
	return []marketintel.Series{{Source: "wfp", Country: "KE", Market: "Nairobi", Item: "Potatoes (Irish)", Unit: "kg", Currency: "KES",
		Latest: marketintel.Point{Period: "2026-11", Value: 4550}}}, nil
}

type fakeWeather struct{}

func (fakeWeather) Weather(context.Context, agdata.Coord) (agdata.Report, error) {
	return agdata.Report{Signals: []agdata.Signal{{Kind: "frost", Detail: "Frost risk on 2026-12-20 (min -1 °C)"}}}, nil
}

type sent struct{ msgs []Outbound }

func (s *sent) Send(_ context.Context, m Outbound) error { s.msgs = append(s.msgs, m); return nil }

func newSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	s := &Service{DB: db, Now: func() time.Time { return now }, Key: []byte(strings.Repeat("x", 32)), Demo: true,
		Prices: fakePrices{}, Weather: fakeWeather{}}
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(context.Background()); err != nil {
		t.Fatal("init must be repeatable:", err)
	}
	return s, &now
}

func TestSignInCodes(t *testing.T) {
	s, now := newSvc(t)
	ctx := context.Background()
	code, err := s.StartSignIn(ctx, "+254 712 345 678", "sw")
	if err != nil || len(code) != 6 {
		t.Fatal(code, err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if _, err := s.FinishSignIn(ctx, "+254712345678", wrong); !errors.Is(err, ErrCode) {
		t.Fatal("wrong code accepted", err)
	}
	acct, err := s.FinishSignIn(ctx, "+254712345678", code)
	if err != nil || acct != s.AccountFor("+254712345678") {
		t.Fatal(acct, err)
	}
	if _, err := s.FinishSignIn(ctx, "+254712345678", code); !errors.Is(err, ErrCode) {
		t.Fatal("a code works once")
	}
	v, err := s.Me(ctx, acct)
	if err != nil || !v.Farmer.PhoneVerified || v.Farmer.Country != "KE" || v.Ladder.Next != "crop" {
		t.Fatalf("%+v %v", v, err)
	}
	// Five wrong tries burn the code.
	code, _ = s.StartSignIn(ctx, "+254712345678", "")
	for i := 0; i < codeTries; i++ {
		_, _ = s.FinishSignIn(ctx, "+254712345678", "99999"+string(rune('0'+i)))
	}
	if _, err := s.FinishSignIn(ctx, "+254712345678", code); !errors.Is(err, ErrCode) && code[:5] != "99999" {
		t.Fatal("code must be burnt after 5 wrong tries")
	}
	// Expiry.
	code, _ = s.StartSignIn(ctx, "+254712345678", "")
	*now = now.Add(11 * time.Minute)
	if _, err := s.FinishSignIn(ctx, "+254712345678", code); !errors.Is(err, ErrCode) {
		t.Fatal("expired code accepted")
	}
	// Sending limit: 5 per hour (3 sent so far in this window).
	*now = now.Add(time.Hour)
	for i := 0; i < codesPerHour; i++ {
		if _, err := s.StartSignIn(ctx, "+254712345678", ""); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.StartSignIn(ctx, "+254712345678", ""); !errors.Is(err, ErrTooMany) {
		t.Fatal("6th code in an hour", err)
	}
	// No sender and no demo: closed.
	s.Demo = false
	if _, err := s.StartSignIn(ctx, "+254700000001", ""); !errors.Is(err, ErrNoChannel) {
		t.Fatal(err)
	}
	// A real sender: the code goes by SMS in the farmer's language and is never returned.
	box := &sent{}
	s.Sender = box
	*now = now.Add(2 * time.Hour)
	code, err = s.StartSignIn(ctx, "+254700000001", "sw")
	if err != nil || code != "" || len(box.msgs) != 1 || !strings.Contains(box.msgs[0].Text, "Nambari ya FarmExc") {
		t.Fatalf("%q %v %+v", code, err, box.msgs)
	}
}

func TestLadderByChat(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	code, _ := s.StartSignIn(ctx, "+254712345678", "")
	acct, err := s.FinishSignIn(ctx, "+254712345678", code)
	if err != nil {
		t.Fatal(err)
	}
	chat := func(text string, extra ...string) Reply {
		t.Helper()
		in := Inbound{Channel: ChannelWeb, Text: text}
		if len(extra) == 2 {
			in.Lat, in.Lon = extra[0], extra[1]
		}
		r, err := s.Chat(ctx, acct, in)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := chat("")
	if r.Asked != "crop" || !strings.Contains(r.Text, "FarmExc assistant") {
		t.Fatalf("%+v", r)
	}
	r = chat("Habari, nina viazi")
	if r.Asked != "location" || !strings.Contains(r.Text, "Zao limehifadhiwa: Potatoes") {
		t.Fatalf("swahili crop: %+v", r)
	}
	r = chat("", "-1.2921", "36.8219")
	if r.Ladder.Rung != 1 || r.Asked != "name" || !strings.Contains(r.Text, "Karibu FarmExc") ||
		!strings.Contains(r.Text, "45.50 KES/kg") || !strings.Contains(r.Text, "Frost risk") {
		t.Fatalf("join must give prices and weather at once: %+v", r)
	}
	r = chat("Jina langu ni Amina Wanjiru")
	if r.Asked != "qty" || !strings.Contains(r.Text, "Asante, Amina Wanjiru") {
		t.Fatalf("%+v", r)
	}
	r = chat("20")
	if r.Asked != "qty" || !strings.Contains(r.Text, "kipimo") {
		t.Fatalf("bare number needs a unit: %+v", r)
	}
	r = chat("tani 20")
	if r.Asked != "month" {
		t.Fatalf("%+v", r)
	}
	r = chat("Machi")
	if r.Asked != "storage" || r.Ladder.Rung != 2 || !strings.Contains(r.Text, "20 t, mavuno Machi 2027") {
		t.Fatalf("%+v", r)
	}
	r = chat("ghala")
	if r.Asked != "farm" || !strings.Contains(r.Text, "Uhifadhi umehifadhiwa") {
		t.Fatalf("%+v", r)
	}
	r = chat("3 ha")
	if r.Asked != "vouch" || !strings.Contains(r.Text, acct) {
		t.Fatalf("%+v", r)
	}
	// Everything in one message, in English: crop, quantity and month together.
	r = chat("I also have 500 kg of tomatoes in 2027-02")
	if r.Asked != "storage" || !strings.Contains(r.Text, "Tomatoes, 500 kg") {
		t.Fatalf("%+v", r)
	}
	v, _ := s.Me(ctx, acct)
	if len(v.Supply) != 2 || v.Supply[1].Storage != "ambient" || v.Farmer.FarmHaE1 != 30 || v.Farmer.Lang != "sw" || v.Ladder.CanSell {
		t.Fatalf("%+v", v)
	}
	if r := chat("bei"); !strings.Contains(r.Text, "Potatoes (Irish)") {
		t.Fatal(r.Text)
	}
	if r := chat("STOP"); !strings.Contains(r.Text, "Hutapokea") {
		t.Fatal(r.Text)
	}
	if v, _ := s.Me(ctx, acct); !v.Farmer.OptedOut {
		t.Fatal("stop must opt out")
	}
	// Selling needs a vouch or an identity check.
	if farmer, ok, next, err := s.CanSell(ctx, acct); !farmer || ok || err != nil || !strings.Contains(next, "co-op") {
		t.Fatal(farmer, ok, next, err)
	}
	if farmer, _, _, _ := s.CanSell(ctx, "trader-1"); farmer {
		t.Fatal("paper accounts are not farmers")
	}
	if _, err := s.Vouch(ctx, "coop-a", acct, true); err != nil {
		t.Fatal(err)
	}
	if _, ok, _, _ := s.CanSell(ctx, acct); !ok {
		t.Fatal("vouched supplier must be able to sell")
	}
	if _, err := s.Vouch(ctx, "coop-b", acct, true); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("second organisation", err)
	}
	if _, err := s.Vouch(ctx, "coop-b", acct, false); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("only the voucher withdraws", err)
	}
	s.Identity = func(context.Context, string) (bool, error) { return true, nil }
	if _, err := s.Vouch(ctx, "coop-a", acct, false); err != nil {
		t.Fatal(err)
	}
	if _, ok, _, _ := s.CanSell(ctx, acct); !ok {
		t.Fatal("identity check alone also verifies")
	}
}

func TestEnrollAndBoard(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	box := &sent{}
	s.Sender = box
	rows := []EnrollRow{
		{Phone: "+254711000001", Name: "Amina", Village: "Molo", Crop: "viazi", Lat: "-0.2500", Lon: "35.7333"},
		{Phone: "+254711000002", Name: "Juma", Crop: "potatoes"},
		{Phone: "0711000003"},
		{Phone: "+254711000004", Crop: "unobtainium"},
		{Phone: "+254711000002", Name: "Juma Again"},
	}
	res, err := s.Enroll(ctx, "coop-molo", rows)
	if err != nil {
		t.Fatal(err)
	}
	st := []string{}
	for _, r := range res {
		st = append(st, r.Status)
	}
	if strings.Join(st, ",") != "added,added,invalid,invalid,updated" || len(box.msgs) != 2 || !strings.Contains(box.msgs[0].Text, "coop-molo added you") {
		t.Fatalf("%v %+v", st, box.msgs)
	}
	ms, err := s.Members(ctx, "coop-molo")
	if err != nil || len(ms) != 2 || ms[0].Name != "Amina" || !ms[0].Vouched || ms[0].PhoneVerified || ms[0].Phone != "+254 *** 001" {
		t.Fatalf("%+v %v", ms, err)
	}
	if ms[1].Name != "Juma" {
		t.Fatal("the list must not overwrite a name already given")
	}
	// The farmer replies by SMS: the number is proven, the welcome flow continues.
	r, err := s.HandleInbound(ctx, Inbound{Channel: ChannelSMS, From: "+254711000001", Text: "tani 5 Machi"})
	if err != nil || r.Ladder.Rung != 3 || !r.Ladder.CanSell || !strings.Contains(r.Text, "verified seller") {
		t.Fatalf("%+v %v", r, err)
	}
	if last := box.msgs[len(box.msgs)-1]; last.To != "+254711000001" || last.Channel != ChannelSMS {
		t.Fatalf("reply goes back on the same channel: %+v", last)
	}
	// Demo codes can never open an enrolled farmer's account.
	s.Sender = nil
	if _, err := s.StartSignIn(ctx, "+254711000002", ""); !errors.Is(err, ErrNoChannel) {
		t.Fatal("demo sign-in into an enrolled account", err)
	}
	// The board shows a group only from MinFarmers phone-confirmed farmers on.
	for _, p := range []string{"+254711000002", "+254711000005"} {
		if _, err := s.HandleInbound(ctx, Inbound{Channel: ChannelWhatsApp, From: p, Text: "viazi tani 2 Machi"}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := s.Board(ctx)
	if err != nil || len(b) != 1 || b[0].Farmers != 3 || b[0].Kg != 9000 || b[0].Product != "potatoes" || b[0].Country != "KE" || b[0].Verified != 2 {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := s.PutSupply(ctx, s.AccountFor("+254711000005"), Supply{Product: "potatoes", HarvestMonth: "2027-03", Kg: 0}); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.Board(ctx); len(b) != 0 {
		t.Fatal("two farmers must not be shown", b)
	}
	if _, err := s.Enroll(ctx, "coop-molo", nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty list")
	}
}

func TestJoinAndProfile(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	code, _ := s.StartSignIn(ctx, "+972541234567", "he")
	acct, _ := s.FinishSignIn(ctx, "+972541234567", code)
	v, err := s.Join(ctx, acct, JoinInput{Crop: "dates", Lat: "31.2518", Lon: "34.7913", Lang: "he"})
	if err != nil || v.Ladder.Rung != 1 || v.Farmer.Lat != "31.2518" || v.Farmer.Lang != "he" || v.Farmer.Country != "IL" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := s.Join(ctx, acct, JoinInput{Crop: "dates", Lat: "91", Lon: "0"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad location")
	}
	if _, err := s.Join(ctx, acct, JoinInput{Crop: "gold", Lat: "1", Lon: "1"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad crop")
	}
	name := "Gal <script>"
	if _, err := s.Update(ctx, acct, ProfileInput{Name: &name}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad name")
	}
	if _, err := s.PutSupply(ctx, acct, Supply{Product: "dates", HarvestMonth: "2027-13", Kg: 5}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad month")
	}
	if _, err := s.Me(ctx, "f-000000000000"); !errors.Is(err, ErrNotFarmer) {
		t.Fatal(err)
	}
	r, err := s.Chat(ctx, acct, Inbound{Text: "קוראים לי גל"})
	if err != nil || !strings.Contains(r.Text, "תודה, גל") || r.Asked != "qty" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestInvites(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	xs, err := s.CreateInvites(ctx, []InviteInput{{OrgName: "Kenya National Farmers' Federation", Country: "ke", Ref: "org-17"}, {OrgName: "Molo Co-op"}})
	if err != nil || len(xs) != 2 || !codeRe.MatchString(xs[0].Code) || xs[0].Link != InviteBase+xs[0].Code || xs[0].Country != "KE" {
		t.Fatalf("%+v %v", xs, err)
	}
	again, err := s.CreateInvites(ctx, []InviteInput{{OrgName: "KENAFF", Ref: "org-17"}})
	if err != nil || again[0].Code != xs[0].Code {
		t.Fatal("same ref must give the same invite", again, err)
	}
	if _, err := s.CreateInvites(ctx, []InviteInput{{OrgName: "x"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad name")
	}
	if p, err := s.InviteInfo(ctx, strings.ToUpper(xs[0].Code)); err != nil || p.OrgName != "Kenya National Farmers' Federation" {
		t.Fatal(p, err)
	}
	if _, err := s.InviteInfo(ctx, "zzzzzzzz"); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown code")
	}
	// A farmer joins through the link, another by SMS "JOIN <code>".
	code, _ := s.StartSignIn(ctx, "+254722000001", "")
	a1, _ := s.FinishSignIn(ctx, "+254722000001", code)
	if _, err := s.UseInvite(ctx, a1, xs[0].Code); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UseInvite(ctx, a1, xs[1].Code); err != nil {
		t.Fatal(err)
	}
	r, err := s.HandleInbound(ctx, Inbound{Channel: ChannelSMS, From: "+254722000002", Text: "JOIN " + xs[0].Code})
	if err != nil || !strings.Contains(r.Text, "Invited by Kenya National") || r.Asked != "crop" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, _ := s.HandleInbound(ctx, Inbound{Channel: ChannelSMS, From: "+254722000003", Text: "join zzzzzzzz"}); !strings.Contains(r.Text, "not found") {
		t.Fatal(r.Text)
	}
	v, _ := s.Me(ctx, a1)
	if v.Farmer.Invite != xs[0].Code || v.Farmer.VouchedBy != "" {
		t.Fatalf("first invite counts and does not vouch: %+v", v.Farmer)
	}
	// Once the organisation has an account, its invited farmers are its members to vouch for.
	if _, err := s.LinkInvite(ctx, xs[0].Code, "kenaff"); err != nil {
		t.Fatal(err)
	}
	ms, err := s.Members(ctx, "kenaff")
	if err != nil || len(ms) != 2 || !ms[0].Invited || ms[0].Vouched {
		t.Fatalf("%+v %v", ms, err)
	}
	all, _ := s.Invites(ctx)
	for _, x := range all {
		if x.Code == xs[0].Code && (x.Joined != 2 || x.Confirmed != 2 || x.OrgAccount != "kenaff") {
			t.Fatalf("%+v", x)
		}
	}
	own, err := s.OrgInvite(ctx, "kenaff", "KENAFF", "KE")
	if err != nil || own.Code != xs[0].Code {
		t.Fatal("linked invite is the organisation's own", own, err)
	}
	other, err := s.OrgInvite(ctx, "coop-new", "New Co-op", "UG")
	if err != nil || other.OrgAccount != "coop-new" || other.Code == xs[0].Code {
		t.Fatal(other, err)
	}
	if again, _ := s.OrgInvite(ctx, "coop-new", "New Co-op", "UG"); again.Code != other.Code {
		t.Fatal("one invite per organisation")
	}
}

func TestMoreLanguages(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	for _, c := range []struct{ phone, first, saved, qty, month, want string }{
		{"+5491100000001", "Hola, tengo papas", "Cultivo guardado: Potatoes", "40 sacos", "marzo", "2 t, cosecha marzo 2027"},
		{"+258840000001", "Olá, tenho milho", "Cultura guardada: Maize", "3 toneladas", "abril", "3 t, colheita abril 2027"},
		{"+201000000001", "مرحبا، عندي قمح", "تم حفظ المحصول: Wheat", "20 طن", "مارس", "20 t، الحصاد مارس 2027"},
	} {
		r, err := s.HandleInbound(ctx, Inbound{Channel: ChannelWhatsApp, From: c.phone, Text: c.first})
		if err != nil || !strings.Contains(r.Text, c.saved) {
			t.Fatalf("%s: %+v %v", c.phone, r, err)
		}
		if _, err := s.HandleInbound(ctx, Inbound{Channel: ChannelWhatsApp, From: c.phone, Text: c.qty}); err != nil {
			t.Fatal(err)
		}
		r, err = s.HandleInbound(ctx, Inbound{Channel: ChannelWhatsApp, From: c.phone, Text: c.month})
		if err != nil || !strings.Contains(r.Text, c.want) {
			t.Fatalf("%s: %q %v", c.phone, r.Text, err)
		}
	}
	if kg, ok := parseQty("50 أكياس"); !ok || kg != 2500 {
		t.Fatal(kg)
	}
	if ha, ok := parseFarmHaE1("10 فدان"); !ok || ha != 42 {
		t.Fatal(ha)
	}
}

package onboard

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/assistant"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// The assistant: one question at a time, in the farmer's language, on any channel. It reads what
// it can from every message ("I have 20 t of potatoes in March" fills three answers at once) and
// remembers the question it asked last in farmers.asked, so a bare "20 t" or "March" is
// understood. Nothing here needs a language model; voice and an LLM fallback come later
// (docs/farmer-onboarding.md).

// Reply is the assistant's answer.
type Reply struct {
	Text   string `json:"text"`
	Asked  string `json:"asked,omitempty"` // the question now open
	Ladder Ladder `json:"ladder"`
}

var (
	locRe      = regexp.MustCompile(`(-?\d{1,2}\.\d{2,})\s*[,;\s]\s*(-?\d{1,3}\.\d{2,})`)
	numRe      = `(\d{1,9}(?:[.,]\d{1,3})?)`
	unitRe     = `(t|ton|tons|tonne|tonnes|tani|tonelada|toneladas|طن|أطنان|טון|טונות|kg|kgs|kilo|kilos|quilos|كغ|كيلو|ק"ג|קג|קילו|bag|bags|sack|sacks|sac|sacs|saco|sacos|bolsa|bolsas|gunia|magunia|كيس|أكياس|שק|שקים)`
	qtyNumUnit = regexp.MustCompile(`(?i)(?:^|[\s(])` + numRe + `\s*` + unitRe + `(?:$|[\s.,!?;)])`)
	qtyUnitNum = regexp.MustCompile(`(?i)(?:^|[\s(])` + unitRe + `\s+` + numRe + `(?:$|[\s.,!?;)])`)
	bareNumRe  = regexp.MustCompile(`^\s*` + numRe + `\s*$`)
	farmRe     = regexp.MustCompile(`(?i)` + numRe + `\s*(ha|hectare|hectares|hectárea|hectáreas|hekta|هكتار|הקטר|acre|acres|ekari|فدان|دونم|דונם|dunam|dunams)(?:$|[\s.,!?;)])`)
	ymRe       = regexp.MustCompile(`\b(20[2-9][0-9])-(0[1-9]|1[0-2])\b`)
)

// milli parses "2.5" or "2,5" as 2500 thousandths.
func milli(s string) (int64, bool) {
	s = strings.Replace(s, ",", ".", 1)
	whole, frac, _ := strings.Cut(s, ".")
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	f := int64(0)
	if frac != "" {
		for len(frac) < 3 {
			frac += "0"
		}
		if f, err = strconv.ParseInt(frac, 10, 64); err != nil {
			return 0, false
		}
	}
	return w*1000 + f, true
}

// BagKg is how much one bag counts for when a farmer gives a quantity in bags.
const BagKg = 50

func unitKg(u string) int64 {
	switch strings.ToLower(u) {
	case "kg", "kgs", "kilo", "kilos", "quilos", "كغ", "كيلو", `ק"ג`, "קג", "קילו":
		return 1
	case "bag", "bags", "sack", "sacks", "sac", "sacs", "saco", "sacos", "bolsa", "bolsas", "gunia", "magunia", "كيس", "أكياس", "שק", "שקים":
		return BagKg
	}
	return 1000
}

// parseQty finds a quantity with a unit and returns kilograms.
func parseQty(text string) (int64, bool) {
	var num, unit string
	if m := qtyNumUnit.FindStringSubmatch(text); m != nil {
		num, unit = m[1], m[2]
	} else if m := qtyUnitNum.FindStringSubmatch(text); m != nil {
		unit, num = m[1], m[2]
	} else {
		return 0, false
	}
	v, ok := milli(num)
	if !ok {
		return 0, false
	}
	kg := v * unitKg(unit) / 1000
	return kg, kg > 0
}

func parseFarmHaE1(text string) (int64, bool) {
	m := farmRe.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	v, ok := milli(m[1])
	if !ok {
		return 0, false
	}
	switch strings.ToLower(m[2]) {
	case "acre", "acres", "ekari":
		return v * 4047 / 1_000_000, true // 1 acre = 0.4047 ha; v is thousandths of an acre
	case "فدان":
		return v * 42 / 10_000, true // 1 feddan = 0.42 ha; v is thousandths of a feddan
	case "דונם", "دونم", "dunam", "dunams":
		return v / 1000, true // 1 dunam = 0.1 ha
	}
	return v / 100, true
}

// harvestMonth turns a month number into the next such month from now (this month counts).
func (s *Service) harvestMonth(m int) string {
	now := s.now().UTC()
	y := now.Year()
	if m < int(now.Month()) {
		y++
	}
	return fmt.Sprintf("%04d-%02d", y, m)
}

func (s *Service) parseMonth(text string, bare bool) string {
	if m := ymRe.FindStringSubmatch(text); m != nil {
		return m[1] + "-" + m[2]
	}
	if i := monthIndex(text); i > 0 {
		return s.harvestMonth(i)
	}
	if bare {
		if n, err := strconv.Atoi(strings.TrimSpace(text)); err == nil && n >= 1 && n <= 12 {
			return s.harvestMonth(n)
		}
	}
	return ""
}

func parseStorage(text string) string {
	t := strings.ToLower(text)
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("cold", "fridge", "baridi", "froid", "frío", "frio", "fria", "تبريد", "ثلاجة", "קירור", "מקרר"):
		return "cold"
	case has("field", "shamba", "champ", "campo", "حقل", "שדה"):
		return "field"
	case has("store", "warehouse", "ghala", "stoo", "magasin", "entrepôt", "entrepot", "bodega", "almacén", "almacen", "armazém", "armazem", "مخزن", "מחסן", "silo"):
		return "ambient"
	}
	return ""
}

func isWord(text string, words ...string) bool {
	t := strings.ToLower(strings.TrimSpace(strings.Trim(text, ".!?")))
	for _, w := range words {
		if t == w {
			return true
		}
	}
	return false
}

var skipWords = []string{"skip", "ruka", "passer", "saltar", "تخطي", "דלג", "no", "não", "nao", "hapana", "non", "لا", "לא", "later", "baadaye", "plus tard", "después", "depois", "لاحقا", "אחר כך"}

// detectLang guesses the language of a first message.
func detectLang(text string) string {
	t := strings.ToLower(text)
	for _, r := range t {
		if r >= 0x0590 && r <= 0x05FF {
			return "he"
		}
		if r >= 0x0600 && r <= 0x06FF {
			return "ar"
		}
	}
	for _, w := range strings.Fields(t) {
		switch strings.Trim(w, ".,!?") {
		case "habari", "jambo", "mambo", "salamu", "shikamoo", "nina", "nataka", "kiswahili", "swahili":
			return "sw"
		case "bonjour", "salut", "bonsoir", "j'ai", "français", "francais":
			return "fr"
		case "hola", "buenos", "buenas", "tengo", "español", "espanol":
			return "es"
		case "olá", "ola", "bom", "boa", "tenho", "português", "portugues":
			return "pt"
		case "hello", "hi", "english":
			return "en"
		}
	}
	return ""
}

var namePrefixes = []string{"my name is ", "i am ", "i'm ", "jina langu ni ", "naitwa ", "mimi ni ", "je m'appelle ", "je suis ",
	"moi c'est ", "me llamo ", "mi nombre es ", "soy ", "o meu nome é ", "meu nome é ", "chamo-me ", "eu sou ", "اسمي ", "أنا ",
	"קוראים לי ", "שמי ", "אני "}

// asked is stored as "step" or "step|product|kg|month".
type asked struct {
	step, product, month string
	kg                   int64
}

func parseAsked(s string) asked {
	p := strings.Split(s, "|")
	a := asked{step: p[0]}
	if len(p) > 1 {
		a.product = p[1]
	}
	if len(p) > 2 {
		a.kg, _ = strconv.ParseInt(p[2], 10, 64)
	}
	if len(p) > 3 {
		a.month = p[3]
	}
	return a
}

func (a asked) String() string {
	if a.product == "" && a.kg == 0 && a.month == "" {
		return a.step
	}
	return fmt.Sprintf("%s|%s|%d|%s", a.step, a.product, a.kg, a.month)
}

// HandleInbound answers a message that arrived on SMS or WhatsApp: the number it came from is
// proven by the channel, so the farmer is created (or the phone confirmed) on the first message.
func (s *Service) HandleInbound(ctx context.Context, in Inbound) (Reply, error) {
	acct, err := s.ensure(ctx, in.From, in.Channel, true)
	if err != nil {
		return Reply{}, err
	}
	r, err := s.Chat(ctx, acct, in)
	if err != nil {
		return r, err
	}
	if s.Sender != nil && r.Text != "" {
		if err := s.Sender.Send(ctx, Outbound{To: in.From, Channel: in.Channel, Text: r.Text}); err != nil {
			s.log().Warn("onboard: reply not sent", "account", acct, "channel", in.Channel, "err", err)
		}
	}
	return r, nil
}

// Chat reads one message from a farmer and returns the reply.
func (s *Service) Chat(ctx context.Context, account string, in Inbound) (Reply, error) {
	f, err := s.get(ctx, account)
	if err != nil {
		return Reply{}, err
	}
	before, err := s.Me(ctx, account)
	if err != nil {
		return Reply{}, err
	}
	text := strings.TrimSpace(in.Text)
	if len(text) > 1000 {
		text = text[:1000]
	}
	lang := f.Lang
	if KnownLang(in.Lang) {
		lang = in.Lang
	} else if d := detectLang(text); d != "" && (len(f.Crops) == 0 || isWord(text, "english", "kiswahili", "swahili", "français", "francais", "español", "espanol", "português", "portugues", "العربية", "عربي", "עברית")) {
		lang = d
	} else if isWord(text, "עברית") {
		lang = "he"
	}
	if lang != f.Lang {
		if _, err := s.Update(ctx, account, ProfileInput{Lang: &lang}); err != nil {
			return Reply{}, err
		}
	}
	var out []string
	say := func(key string, args ...any) { out = append(out, T(lang, key, args...)) }
	finish := func(a asked) (Reply, error) {
		if _, err := s.DB.ExecContext(ctx, `UPDATE farmers SET asked = $2 WHERE account = $1`, account, a.String()); err != nil {
			return Reply{}, err
		}
		v, err := s.Me(ctx, account)
		if err != nil {
			return Reply{}, err
		}
		return Reply{Text: strings.Join(out, "\n"), Asked: a.step, Ladder: v.Ladder}, nil
	}
	a := parseAsked(f.asked)
	if f.asked == "" && before.Ladder.Rung == 0 {
		say("hello")
	}

	// An invite code ("JOIN k7m2q9xd", or the bare code).
	if m := joinRe.FindStringSubmatch(text); m != nil {
		if p, err := s.UseInvite(ctx, account, m[1]); err == nil {
			say("invited", p.OrgName)
			text = ""
		} else if !errors.Is(err, ErrInvalid) {
			return Reply{}, err
		} else if strings.Contains(strings.ToLower(text), " ") {
			say("invite_unknown")
			text = ""
		}
	}
	// Commands.
	switch {
	case isWord(text, "stop", "acha", "arrêt", "arret", "parar", "توقف", "עצור", "הסר"):
		t := true
		if _, err := s.Update(ctx, account, ProfileInput{OptedOut: &t}); err != nil {
			return Reply{}, err
		}
		say("stopped")
		return finish(asked{})
	case isWord(text, "start", "anza", "commencer", "empezar", "começar", "comecar", "ابدأ", "התחל"):
		t := false
		if _, err := s.Update(ctx, account, ProfileInput{OptedOut: &t}); err != nil {
			return Reply{}, err
		}
		say("started")
		f.OptedOut = false
	case isWord(text, "help", "msaada", "aide", "ayuda", "ajuda", "مساعدة", "עזרה", "?"):
		say("help")
		return finish(a)
	case isWord(text, "price", "prices", "bei", "prix", "precio", "precios", "preço", "preco", "preços", "سعر", "أسعار", "מחיר", "מחירים"):
		out = append(out, s.priceLines(ctx, f, lang)...)
		return finish(a)
	case isWord(text, "weather", "hewa", "météo", "meteo", "clima", "tempo", "طقس", "الطقس", "מזג אוויר", "מזג"):
		out = append(out, s.weatherLine(ctx, f, lang))
		return finish(a)
	case isWord(text, "status", "hali", "statut", "estado", "حالة", "סטטוס"):
		l := before.Ladder
		say("status", l.Rung, T(lang, fmt.Sprintf("rung%d", l.Rung)), l.Score)
		if l.Next != "" {
			return s.ask(ctx, f, lang, out, l, finish)
		}
		return finish(a)
	}
	if in.Voice {
		say("voice")
		return finish(a)
	}

	understood := false
	// Location.
	lat, lon := in.Lat, in.Lon
	if lat == "" {
		if m := locRe.FindStringSubmatch(text); m != nil {
			lat, lon = m[1], m[2]
		}
	}
	if lat != "" {
		if c, err := agdata.ParseCoord(lat, lon); err == nil {
			if err := s.setLocation(ctx, account, c); err != nil {
				return Reply{}, err
			}
			f.latE4.Valid, f.latE4.Int64, f.lonE4.Valid, f.lonE4.Int64 = true, c.LatE4, true, c.LonE4
			say("saved_location")
			understood = true
		}
	}
	// Crop.
	crop := FindCrop(text)
	if crop == "" && a.step == "crop" {
		crop, _ = CropID(text)
	}
	if crop != "" {
		fresh := true
		for _, c := range f.Crops {
			fresh = fresh && c != crop
		}
		if fresh {
			if err := s.addCrop(ctx, f, crop); err != nil {
				return Reply{}, err
			}
			f.Crops = append(f.Crops, crop)
			say("saved_crop", CropName(crop))
		}
		understood = true
	}
	// Name, only when asked: any text could otherwise be taken for a name.
	n, prefixed := text, false
	for _, p := range namePrefixes {
		if strings.HasPrefix(strings.ToLower(n), p) {
			n, prefixed = n[len(p):], true
			break
		}
	}
	if (a.step == "name" && !understood) || (prefixed && crop == "") {
		if clean, err := cleanName("name", n, true); err == nil && !isWord(n, skipWords...) {
			if _, err := s.Update(ctx, account, ProfileInput{Name: &clean}); err != nil {
				return Reply{}, err
			}
			f.Name = clean
			say("saved_name", clean)
			understood = true
		}
	}
	// Farm size.
	if ha, ok := parseFarmHaE1(text); ok && ha > 0 {
		if _, err := s.Update(ctx, account, ProfileInput{FarmHaE1: &ha}); err != nil {
			return Reply{}, err
		}
		f.FarmHaE1 = ha
		say("saved_farm", fmt.Sprintf("%d.%d", ha/10, ha%10))
		understood = true
	} else if a.step == "farm" {
		if m := bareNumRe.FindStringSubmatch(text); m != nil {
			if v, ok := milli(m[1]); ok && v >= 100 {
				ha := v / 100
				if _, err := s.Update(ctx, account, ProfileInput{FarmHaE1: &ha}); err != nil {
					return Reply{}, err
				}
				f.FarmHaE1 = ha
				say("saved_farm", fmt.Sprintf("%d.%d", ha/10, ha%10))
				understood = true
			}
		} else if isWord(text, skipWords...) {
			f.FarmHaE1 = -1 // skipped for this conversation
			understood = true
		}
	}
	// Supply: product + quantity + month, possibly over several messages.
	product := crop
	if product == "" {
		product = a.product
	}
	if product == "" && len(f.Crops) > 0 {
		product = f.Crops[0]
	}
	var next *asked // a follow-up question about the harvest just mentioned
	kg, hasQty := parseQty(text)
	if !hasQty && a.kg > 0 && a.step == "month" {
		kg = a.kg
	}
	month := s.parseMonth(text, a.step == "month")
	if hasQty && product != "" {
		understood = true
	}
	if a.step == "qty" && !hasQty && bareNumRe.MatchString(text) {
		say("ask_unit")
		return finish(a)
	}
	if product != "" && kg > 0 && month != "" {
		if _, err := s.PutSupply(ctx, account, Supply{Product: product, HarvestMonth: month, Kg: kg}); err != nil {
			return Reply{}, err
		}
		say("saved_supply", CropName(product), kgLabel(kg), MonthLabel(lang, month))
		understood = true
		next = &asked{step: "storage", product: product, month: month}
	} else if product != "" && hasQty && month == "" {
		next = &asked{step: "month", product: product, kg: kg}
	} else if a.step == "storage" && a.product != "" {
		if st := parseStorage(text); st != "" {
			if _, err := s.DB.ExecContext(ctx, `UPDATE farmer_supply SET storage = $4, updated_ms = $5
				WHERE account = $1 AND product = $2 AND harvest_month = $3`, account, a.product, a.month, st, s.ms()); err != nil {
				return Reply{}, err
			}
			say("saved_storage")
			understood = true
		} else if isWord(text, skipWords...) {
			understood = true
		}
	}

	after, err := s.Me(ctx, account)
	if err != nil {
		return Reply{}, err
	}
	// Just joined: the free value, at once.
	if before.Ladder.Rung < 1 && after.Ladder.Rung >= 1 {
		say("welcome")
		out = append(out, s.priceLines(ctx, f, lang)...)
		out = append(out, s.weatherLine(ctx, f, lang))
	}
	if before.Ladder.Rung < 3 && after.Ladder.Rung == 3 {
		say("verified", after.Ladder.Score)
	}
	// A free question: the language-model assistant answers it from our own prices and weather,
	// when it is switched on. The open question stays open.
	// A question that names a crop ("will maize prices rise?") is asked too: the crop is saved above.
	if s.Assistant != nil && ((!understood && looksLikeQuestion(text)) || (strings.ContainsAny(text, "?¿؟") && !hasQty && lat == "")) {
		if ans, ok := s.askAssistant(ctx, f, lang, in.Channel, text); ok {
			out = append(out, ans)
			return finish(a)
		}
	}
	if !understood && len(out) == 0 && a.step != "" && f.asked != "" {
		say("not_understood")
	}
	if f.OptedOut {
		return finish(asked{})
	}
	if next != nil {
		if next.step == "storage" {
			say("ask_storage")
		} else {
			say("ask_month", CropName(next.product))
		}
		return finish(*next)
	}
	return s.ask(ctx, f, lang, out, after.Ladder, finish)
}

// ask appends the next question.
func (s *Service) ask(_ context.Context, f Farmer, lang string, out []string, l Ladder, finish func(asked) (Reply, error)) (Reply, error) {
	add := func(key string, args ...any) { out = append(out, T(lang, key, args...)) }
	var a asked
	switch l.Next {
	case "crop":
		add("ask_crop")
		a.step = "crop"
	case "location":
		add("ask_location")
		a.step = "location"
	case "name":
		add("ask_name")
		a.step = "name"
	case "supply":
		p := "crop"
		if len(f.Crops) > 0 {
			p = CropName(f.Crops[0])
			a.product = f.Crops[0]
		}
		add("ask_qty", p)
		a.step = "qty"
	case "vouch":
		if f.FarmHaE1 == 0 && parseAsked(f.asked).step != "farm" {
			add("ask_farm")
			a.step = "farm"
			break
		}
		add("ask_vouch", f.Account)
		a.step = "vouch"
	}
	// finish reads out through the closure of the caller; hand the new lines back by copying.
	return finishWith(out, a, finish)
}

// finishWith lets ask() hand back lines it appended to its own copy of out.
func finishWith(out []string, a asked, finish func(asked) (Reply, error)) (Reply, error) {
	r, err := finish(a)
	if err != nil {
		return r, err
	}
	r.Text = strings.Join(out, "\n")
	return r, nil
}

func kgLabel(kg int64) string {
	if kg >= 1000 {
		t, rest := kg/1000, kg%1000
		if rest == 0 {
			return fmt.Sprintf("%d t", t)
		}
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%03d", t, rest), "0"), ".") + " t"
	}
	return fmt.Sprintf("%d kg", kg)
}

// priceLines quotes the newest official prices for the farmer's main crop: in the farmer's
// country first, else world references.
func (s *Service) priceLines(ctx context.Context, f Farmer, lang string) []string {
	if len(f.Crops) == 0 {
		return []string{T(lang, "ask_crop")}
	}
	crop := f.Crops[0]
	if s.Prices == nil {
		return []string{T(lang, "price_none", CropName(crop))}
	}
	var xs []marketintel.Series
	var err error
	if f.Country != "" {
		xs, err = s.Prices.Latest(ctx, marketintel.Filter{Commodity: crop, Country: f.Country}, 3)
	}
	if err == nil && len(xs) == 0 {
		xs, err = s.Prices.Latest(ctx, marketintel.Filter{Commodity: crop}, 2)
	}
	if err != nil {
		s.log().Warn("onboard: prices", "err", err)
	}
	if len(xs) == 0 {
		return []string{T(lang, "price_none", CropName(crop))}
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		place := x.Country
		if x.Market != "" {
			place += " " + x.Market
		}
		unit := x.Unit
		if x.Currency != "" {
			unit = x.Currency + "/" + x.Unit
		}
		v := x.Latest.Value
		sign := ""
		if v < 0 {
			sign, v = "-", -v
		}
		out = append(out, fmt.Sprintf("%s, %s: %s%d.%02d %s (%s, %s)", x.Item, strings.TrimSpace(place), sign, v/100, v%100, unit, x.Source, x.Latest.Period))
	}
	return out
}

// weatherLine is the forecast summary or the crop-risk alerts for the farm.
func (s *Service) weatherLine(ctx context.Context, f Farmer, lang string) string {
	c, ok := f.Coord()
	if !ok {
		return T(lang, "weather_none")
	}
	if s.Weather == nil {
		return T(lang, "weather_none")
	}
	r, err := s.Weather.Weather(ctx, c)
	if err != nil {
		s.log().Warn("onboard: weather", "err", err)
		return T(lang, "weather_none")
	}
	if len(r.Signals) > 0 {
		ds := []string{}
		for i, x := range r.Signals {
			if i == 2 {
				break
			}
			ds = append(ds, x.Detail)
		}
		return T(lang, "weather_signals", strings.Join(ds, "; "))
	}
	days := []string{}
	for i, d := range r.Forecast {
		if i == 3 {
			break
		}
		p := d.Date
		if len(p) == 10 {
			p = p[5:]
		}
		if d.TmaxDeciC != nil && d.TminDeciC != nil {
			p += fmt.Sprintf(" %d°/%d°", *d.TmaxDeciC/10, *d.TminDeciC/10)
		}
		if d.RainDeciMM != nil {
			p += fmt.Sprintf(" %dmm", *d.RainDeciMM/10)
		}
		days = append(days, p)
	}
	if len(days) == 0 {
		return T(lang, "weather_none")
	}
	return T(lang, "weather_ok", strings.Join(days, ", "))
}

// looksLikeQuestion is a free question rather than a stray word: a question mark, or three words.
func looksLikeQuestion(text string) bool {
	if strings.ContainsAny(text, "?¿؟") {
		return true
	}
	return len(strings.Fields(text)) >= 3
}

// askAssistant asks the language model; ok is false when it is off, over a cap or failed, and the
// rule-based reply stands.
func (s *Service) askAssistant(ctx context.Context, f Farmer, lang, channel, text string) (string, bool) {
	q := assistant.Question{Account: f.Account, Channel: channel, Lang: lang, Text: text, Name: f.Name, Country: f.Country, Crops: f.Crops}
	if channel == "" {
		q.Channel = "web"
	}
	if c, ok := f.Coord(); ok {
		q.Location = &c
	}
	ans, err := s.Assistant.Answer(ctx, q)
	if err != nil {
		if !errors.Is(err, assistant.ErrOff) {
			s.log().Info("onboard: assistant did not answer", "account", f.Account, "err", err)
		}
		return "", false
	}
	return ans, true
}

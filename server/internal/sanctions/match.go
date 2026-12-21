package sanctions

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Threshold is the lowest score (0-100) reported as a possible match.
const Threshold = 88

// noise are words that say what kind of organisation a name is, not which one.
var noise = map[string]bool{
	"the": true, "of": true, "and": true, "ltd": true, "limited": true, "llc": true, "inc": true, "co": true, "company": true,
	"corp": true, "corporation": true, "sa": true, "sas": true, "srl": true, "gmbh": true, "ag": true, "bv": true, "nv": true,
	"plc": true, "jsc": true, "ojsc": true, "pjsc": true, "cjsc": true, "ooo": true, "zao": true, "oao": true, "llp": true,
	"lp": true, "pte": true, "pty": true, "sdn": true, "bhd": true, "fze": true, "fzco": true, "fzc": true, "est": true, "kft": true,
	"spa": true, "as": true, "ab": true, "oy": true, "sl": true, "pvt": true, "private": true,
}

var stripMarks = transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// Tokens normalises a name for matching: accents removed, lower case, punctuation as spaces,
// legal-form words dropped.
func Tokens(name string) []string {
	s, _, err := transform.String(stripMarks, name)
	if err != nil {
		s = name
	}
	s = strings.ToLower(s)
	s = strings.NewReplacer("'", "", "’", "", "`", "").Replace(s)
	f := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := f[:0]
	for _, t := range f {
		if !noise[t] {
			out = append(out, t)
		}
	}
	return out
}

// jaroWinkler is the Jaro-Winkler similarity of a and b (0..1).
func jaroWinkler(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	win := max(la, lb)/2 - 1
	if win < 0 {
		win = 0
	}
	ma, mb := make([]bool, la), make([]bool, lb)
	m := 0
	for i := range ra {
		lo, hi := max(0, i-win), min(lb, i+win+1)
		for j := lo; j < hi; j++ {
			if !mb[j] && ra[i] == rb[j] {
				ma[i], mb[j] = true, true
				m++
				break
			}
		}
	}
	if m == 0 {
		return 0
	}
	t, k := 0, 0
	for i := range ra {
		if !ma[i] {
			continue
		}
		for !mb[k] {
			k++
		}
		if ra[i] != rb[k] {
			t++
		}
		k++
	}
	fm := float64(m)
	j := (fm/float64(la) + fm/float64(lb) + (fm-float64(t)/2)/fm) / 3
	p := 0
	for p < min(4, la, lb) && ra[p] == rb[p] {
		p++
	}
	return j + float64(p)*0.1*(1-j)
}

// coverage is how well every token of a is matched by some token of b, weighted by length.
func coverage(a, b []string) float64 {
	var sum, w float64
	for _, x := range a {
		best := 0.0
		for _, y := range b {
			if s := jaroWinkler(x, y); s > best {
				best = s
			}
		}
		if best < 0.85 { // an unmatched token counts as nothing
			best = 0
		}
		l := float64(len([]rune(x)))
		sum += best * l
		w += l
	}
	if w == 0 {
		return 0
	}
	return sum / w
}

// Score compares two token lists (0-100). Equal token sets score 100. Single-token names only
// match exactly: a one-word name is too common to match fuzzily.
func Score(q, e []string) int {
	if len(q) == 0 || len(e) == 0 {
		return 0
	}
	a, b := append([]string(nil), q...), append([]string(nil), e...)
	sort.Strings(a)
	sort.Strings(b)
	if strings.Join(a, " ") == strings.Join(b, " ") {
		return 100
	}
	if len(q) < 2 || len(e) < 2 {
		return 0
	}
	short, long := q, e
	if len(e) < len(q) {
		short, long = e, q
	}
	s := 0.75*coverage(short, long) + 0.25*coverage(long, short)
	return int(s*100 + 0.5)
}

// Hit is one possible match.
type Hit struct {
	List      string   `json:"list"`
	Ref       string   `json:"ref"`
	Kind      string   `json:"kind"` // person | entity | jurisdiction
	Name      string   `json:"name"` // the listed primary name (or the jurisdiction)
	Matched   string   `json:"matched,omitempty"`
	Query     string   `json:"query"` // the screened name that matched
	Score     int      `json:"score"`
	Countries []string `json:"countries,omitempty"`
	Programme string   `json:"programme,omitempty"`
}

type indexed struct {
	entry  int
	name   string
	tokens []string
}

// Index is a searchable set of entries.
type Index struct {
	entries []Entry
	names   []indexed
	byKey   map[string][]int // token prefix → names
}

func key(t string) string {
	r := []rune(t)
	if len(r) > 3 {
		r = r[:3]
	}
	return string(r)
}

// NewIndex indexes entries.
func NewIndex(entries []Entry) *Index {
	ix := &Index{entries: entries, byKey: map[string][]int{}}
	for i, e := range entries {
		for _, n := range e.Names() {
			t := Tokens(n)
			if len(t) == 0 {
				continue
			}
			id := len(ix.names)
			ix.names = append(ix.names, indexed{entry: i, name: n, tokens: t})
			seen := map[string]bool{}
			for _, tok := range t {
				if k := key(tok); !seen[k] {
					seen[k] = true
					ix.byKey[k] = append(ix.byKey[k], id)
				}
			}
		}
	}
	return ix
}

// Len is the number of indexed entries.
func (ix *Index) Len() int {
	if ix == nil {
		return 0
	}
	return len(ix.entries)
}

// Search returns the entries whose name or an alias scores at least Threshold against name,
// best first, one hit per entry, at most 20.
func (ix *Index) Search(name string) []Hit {
	q := Tokens(name)
	if ix == nil || len(q) == 0 {
		return nil
	}
	cand := map[int]bool{}
	for _, t := range q {
		for _, id := range ix.byKey[key(t)] {
			cand[id] = true
		}
	}
	best := map[int]Hit{}
	for id := range cand {
		n := ix.names[id]
		s := Score(q, n.tokens)
		if s < Threshold {
			continue
		}
		if h, ok := best[n.entry]; ok && h.Score >= s {
			continue
		}
		e := ix.entries[n.entry]
		h := Hit{List: e.List, Ref: e.Ref, Kind: e.Kind, Name: e.Name, Query: name, Score: s, Countries: e.Countries, Programme: e.Programme}
		if n.name != e.Name {
			h.Matched = n.name
		}
		best[n.entry] = h
	}
	out := make([]Hit, 0, len(best))
	for _, h := range best {
		out = append(out, h)
	}
	SortHits(out)
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

// SortHits orders hits best first, then by list and reference.
func SortHits(h []Hit) {
	sort.Slice(h, func(i, j int) bool {
		if h[i].Score != h[j].Score {
			return h[i].Score > h[j].Score
		}
		if h[i].List != h[j].List {
			return h[i].List < h[j].List
		}
		return h[i].Ref < h[j].Ref
	})
}

// Embargoed are jurisdictions under comprehensive UN, EU or US sanctions, or broad EU and US
// restrictions on payments and trade (Russia, Belarus): an account there always needs the
// operator's review. Food and medicine often have licence exemptions, so this is a review, not a
// refusal.
var Embargoed = map[string]string{
	"CU": "Cuba (US embargo)",
	"IR": "Iran (UN, EU and US sanctions)",
	"KP": "North Korea (UN, EU and US sanctions)",
	"RU": "Russia (EU and US sectoral sanctions)",
	"BY": "Belarus (EU and US sectoral sanctions)",
}

// JurisdictionHit returns the hit for an embargoed country, if any.
func JurisdictionHit(country string) (Hit, bool) {
	n, ok := Embargoed[strings.ToUpper(country)]
	if !ok {
		return Hit{}, false
	}
	return Hit{List: "jurisdiction", Ref: strings.ToUpper(country), Kind: "jurisdiction", Name: n, Query: strings.ToUpper(country), Score: 100}, true
}

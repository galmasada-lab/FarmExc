package marketintel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ---- South Korea: KAMIS (Korea Agro-Fisheries & Food Trade Corporation) -------------------

// KAMIS publishes daily wholesale and retail prices of about 150 farm products, surveyed in
// Seoul's Garak market and in shops across the country. One request returns every product of
// one category on one day; prices are national averages in won.
//
// GET /service/price/xml.do?action=dailyPriceByCategoryList&p_product_cls_code=02&
// p_item_category_code=200&p_regday=2026-12-18&p_convert_kg_yn=Y&p_cert_key=..&p_cert_id=..&
// p_returntype=json

var (
	kamisClasses    = []struct{ code, stage string }{{"02", "wholesale"}, {"01", "retail"}}
	kamisCategories = []string{"100", "200", "300", "400", "500"} // grains, vegetables, special crops, fruit, livestock (600 = fish)
)

func fetchKAMIS(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	var out []Obs
	var problems []string
	for _, d := range s.days(since, 45) {
		day := d.Format("2006-01-02")
		for _, cls := range kamisClasses {
			for _, cat := range kamisCategories {
				q := url.Values{}
				q.Set("action", "dailyPriceByCategoryList")
				q.Set("p_product_cls_code", cls.code)
				q.Set("p_item_category_code", cat)
				q.Set("p_country_code", "")
				q.Set("p_regday", day)
				q.Set("p_convert_kg_yn", "Y")
				q.Set("p_cert_key", s.Cfg.KAMISKey)
				q.Set("p_cert_id", s.Cfg.KAMISID)
				q.Set("p_returntype", "json")
				b, err := s.get(ctx, s.Cfg.KAMISURL+"/service/price/xml.do?"+q.Encode(), map[string]string{"Accept": "application/json"}, 8<<20)
				if err != nil {
					problems = append(problems, day+" "+cat+": "+err.Error())
					continue
				}
				obs, err := parseKAMIS(b, d, cls.stage)
				if err != nil {
					problems = append(problems, day+" "+cat+": "+err.Error())
					continue
				}
				out = append(out, obs...)
			}
		}
	}
	return out, partial("KAMIS", out, problems, s)
}

// parseKAMIS reads one category of one day. "data" is an object with "item" when there are
// prices, and a bare error code (["001"] or {"error_code":"001"}) when there are none, such
// as on a holiday; that is not an error. dpr1 is the price on the day asked, "-" when missing.
func parseKAMIS(b []byte, day time.Time, stage string) ([]Obs, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, fmt.Errorf("KAMIS: %w", err)
	}
	var data struct {
		Code  string          `json:"error_code"`
		Items json.RawMessage `json:"item"`
	}
	if len(env.Data) == 0 || env.Data[0] != '{' {
		var codes []string
		_ = json.Unmarshal(env.Data, &codes)
		if len(codes) > 0 && codes[0] != "001" && codes[0] != "000" {
			return nil, fmt.Errorf("KAMIS: error code %s", codes[0])
		}
		return nil, nil
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return nil, fmt.Errorf("KAMIS: %w", err)
	}
	switch data.Code {
	case "", "000", "001": // 001 = no data
	default:
		return nil, fmt.Errorf("KAMIS: error code %s", data.Code)
	}
	type item struct {
		Name string `json:"item_name"`
		Kind string `json:"kind_name"`
		Rank string `json:"rank"`
		Unit string `json:"unit"`
		Dpr1 any    `json:"dpr1"`
	}
	var items []item
	if len(data.Items) > 0 && data.Items[0] == '{' { // a single item comes as an object
		var one item
		if err := json.Unmarshal(data.Items, &one); err == nil {
			items = []item{one}
		}
	} else if len(data.Items) > 0 {
		if err := json.Unmarshal(data.Items, &items); err != nil {
			return nil, fmt.Errorf("KAMIS items: %w", err)
		}
	}
	var out []Obs
	for _, it := range items {
		p, _ := it.Dpr1.(string)
		v, err := hundredths(p)
		if err != nil || v <= 0 {
			continue
		}
		name := strings.TrimSpace(it.Name)
		label := name
		if k := strings.TrimSpace(it.Kind); k != "" {
			label += " " + k
		}
		if r := strings.TrimSpace(it.Rank); r != "" {
			label += " (" + r + ")"
		}
		out = append(out, Obs{Source: "kr-kamis", Country: "KR", Commodity: "other", Item: label, Stage: stage,
			Unit: kamisPriceUnit(it.Kind, it.Unit), Currency: "KRW", Freq: "D", Period: day.Format("2006-01-02"), Value: v, FAO: faoOfKO(name)})
	}
	return out, nil
}

// kamisPriceUnit: the unit the price is quoted in. With p_convert_kg_yn=Y the price is per the
// amount in the last brackets of kind_name ("월동(1kg)", "다다기계통(50개)"), while "unit" still
// names the traded package ("10kg(그물망 3포기)"), so the kind wins when it has brackets.
func kamisPriceUnit(kind, unit string) string {
	kind = strings.TrimSpace(kind)
	if strings.HasSuffix(kind, ")") {
		if i := strings.LastIndex(kind, "("); i >= 0 {
			return kamisUnit(kind[i+1 : len(kind)-1])
		}
	}
	return kamisUnit(unit)
}

// kamisUnit spells the Korean count words in English: "1kg" is "kg", "1포기" is "head" and
// "30구" (eggs) is "30 eggs".
func kamisUnit(u string) string {
	u = strings.TrimSpace(u)
	words := []struct{ ko, one, many string }{{"포기", "head", "heads"}, {"포대", "sack", "sacks"}, {"개", "piece", "pieces"},
		{"마리", "bird", "birds"}, {"속", "bunch", "bunches"}, {"단", "bunch", "bunches"}, {"구", "egg", "eggs"}, {"봉", "bag", "bags"}, {"kg", "kg", "kg"}, {"g", "g", "g"}}
	for _, w := range words {
		if n, ok := strings.CutSuffix(u, w.ko); ok {
			switch n = strings.TrimSpace(n); n {
			case "", "1":
				return w.one
			default:
				return n + " " + w.many
			}
		}
	}
	return u
}

// faoKO: KAMIS item names (Korean). The name must start with the key; longest key first, so
// 방울토마토 and 토마토 both find tomatoes and 고춧가루 is not 고추.
var faoKO = map[string]int{
	"쌀": 27, "파": 402, "찹쌀": 27, "현미": 27, "콩": 236, "팥": 176, "녹두": 176, "메밀": 89, "보리": 44, "밀": 15, "옥수수": 446,
	"고구마": 122, "감자": 116, "배추": 358, "알배기배추": 358, "얼갈이배추": 358, "양배추": 358, "청경채": 358, "케일": 358,
	"시금치": 373, "상추": 372, "양상추": 372, "수박": 567, "참외": 568, "멜론": 568, "오이": 397, "호박": 394, "애호박": 394,
	"토마토": 388, "방울토마토": 388, "대추방울토마토": 388, "딸기": 544, "무": 426, "당근": 426, "열무": 463, "건고추": 689,
	"고춧가루": 689, "풋고추": 401, "꽈리고추": 401, "청양고추": 401, "붉은고추": 401, "피망": 401, "파프리카": 401, "깐마늘": 406,
	"마늘": 406, "피마늘": 406, "양파": 403, "대파": 402, "쪽파": 402, "생강": 720, "미나리": 463, "깻잎": 463, "부추": 407,
	"브로콜리": 393, "양송이버섯": 449, "느타리버섯": 449, "팽이버섯": 449, "새송이버섯": 449, "표고버섯": 449, "참깨": 289,
	"들깨": 299, "땅콩": 242, "호두": 222, "아몬드": 221, "사과": 515, "배": 521, "복숭아": 534, "포도": 560, "샤인머스캣": 560,
	"감귤": 495, "단감": 587, "바나나": 486, "참다래": 592, "키위": 592, "파인애플": 574, "오렌지": 490, "레몬": 497, "체리": 531,
	"망고": 571, "아보카도": 572, "자몽": 507, "소": 867, "한우": 867, "돼지": 1035, "닭": 1058, "계란": 1062, "달걀": 1062, "우유": 882,
}

var koKeys = func() []string {
	k := make([]string, 0, len(faoKO))
	for s := range faoKO {
		k = append(k, s)
	}
	sort.Slice(k, func(i, j int) bool { return len(k[i]) > len(k[j]) || (len(k[i]) == len(k[j]) && k[i] < k[j]) })
	return k
}()

// faoOfKO finds the FAOSTAT code of a KAMIS item name. Short keys (one syllable, such as 배
// "pear", 무 "radish", 소 "beef" and 닭 "chicken") must be the whole name or be followed by a
// space or a slash, so 배추 (cabbage) is not a pear and 소고기 still is beef through 소 + 고기.
func faoOfKO(name string) int {
	n := strings.TrimSpace(name)
	for _, k := range koKeys {
		if !strings.HasPrefix(n, k) {
			continue
		}
		rest := n[len(k):]
		if len([]rune(k)) > 1 || rest == "" || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "(") ||
			strings.HasPrefix(rest, "고기") {
			return faoKO[k]
		}
	}
	return 0
}

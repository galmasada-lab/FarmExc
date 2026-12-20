package marketintel

import (
	"sort"
	"strings"
)

// FAOSTAT item codes join an official price with its FarmExc product page (/products/{slug}/,
// web/data/products/items.psv). Each publisher names products in its own language, so there is
// one table per language; 0 means the product has no page (flowers, fish, processed food).

// faoEN: English names (EU, UK, Hong Kong, USDA, WFP, Agmarknet). Word-prefix rules, first match
// wins, so specific names come first.
var faoEN = []struct {
	code  int
	words string
}{
	{0, "flour|noodle|fish|carp|croaker|mackerel|hairtail|scad|bream|filefish|golden thread|big eyes|big head|horse head|shrimp|prawn|squid|crab|wine|soybean meal|oilcake|fertili|flower|tulip|lilies|lillies|narcissus|chrysanthemum|gladioli|peony|sweet william|alstromeria|cyclamen|geranium|poinsettia"},
	{1091, "quail egg|duck egg"},
	{1062, "egg"},
	{237, "soybean oil|soya oil|soyabean oil"},
	{268, "sunflower oil"},
	{271, "rapeseed oil|canola oil"},
	{261, "olive oil|virgin|lampante"},
	{257, "palm oil"},
	{244, "groundnut oil"},
	{60, "maize oil|corn oil"},
	{122, "sweet potato"},
	{116, "potato"},
	{388, "tomato"},
	{402, "spring onion|green onion|scallion"},
	{403, "onion|shallot"},
	{406, "garlic"},
	{407, "leek"},
	{393, "cauliflower|broccoli|calabrese"},
	{358, "cabbage|brussels|chinese leaf|chinese kale|pak choi|kale|spring greens|curly kale"},
	{372, "lettuce|chicory|rocket|babyleaf|endive|chinese lettuce"},
	{373, "spinach"},
	{397, "cucumber|gherkin"},
	{399, "eggplant|aubergine|brinjal"},
	{401, "capsicum|sweet pepper|bell pepper|chilli|chili|green pepper|pepper green"},
	{426, "carrot|turnip|swede|parsnip"},
	{430, "okra|bhindi|lady finger"},
	{449, "mushroom"},
	{394, "pumpkin|squash|courgette|zucchini|marrow|gourd"},
	{367, "asparagus"},
	{366, "artichoke"},
	{446, "sweetcorn|sweet corn|green maize"},
	{187, "dry peas|split peas|peas dry|yellow peas"},
	{417, "green peas|peas"},
	{191, "chickpea|chick pea|bengal gram|chana"},
	{201, "lentil|masur"},
	{195, "cowpea"},
	{197, "pigeon pea|arhar|tur dal|toor"},
	{181, "broad bean|faba|field bean"},
	{414, "green bean|french bean|runner bean|string bean"},
	{176, "beans|bean|kidney bean|haricot"},
	{720, "ginger"},
	{463, "celery|celeriac|watercress|water cress|coriander|beetroot|rhubarb|radish|pea shoot|garland|vegetable"},
	{79, "pearl millet"},
	{574, "pineapple"},
	{603, "custard apple|guava|dragon fruit|pitaya|durian|rambutan|lychee|litchi|longan|passion fruit|star fruit|carambola|jackfruit|mangosteen"},
	{515, "apple"},
	{521, "pear"},
	{523, "quince"},
	{526, "apricot"},
	{530, "sour cherr|morello"},
	{531, "cherr"},
	{534, "peach|nectarine"},
	{536, "plum|prune"},
	{544, "strawberr"},
	{547, "raspberr|blackberr"},
	{549, "gooseberr"},
	{550, "currant"},
	{552, "blueberr"},
	{554, "cranberr"},
	{507, "grapefruit|pomelo"},
	{560, "grape|table grape"},
	{567, "watermelon"},
	{568, "melon|cantaloupe"},
	{569, "fig"},
	{571, "mango"},
	{572, "avocado"},
	{587, "persimmon|kaki"},
	{592, "kiwi"},
	{600, "papaya"},
	{489, "plantain"},
	{486, "banana"},
	{495, "tangerine|mandarin|clementine|satsuma"},
	{497, "lemon|lime"},
	{490, "orange"},
	{249, "coconut"},
	{619, "pomegranate"},
	{15, "wheat|durum"},
	{446, "green maize"},
	{56, "maize|corn"},
	{27, "rice|paddy"},
	{44, "barley|malting"},
	{83, "sorghum|jowar"},
	{79, "millet|bajra|ragi"},
	{75, "oats"},
	{71, "rye"},
	{97, "triticale"},
	{236, "soybean|soya|soyabean"},
	{267, "sunflower"},
	{270, "rapeseed|canola|colza"},
	{242, "groundnut|peanut"},
	{333, "linseed|flaxseed"},
	{289, "sesame"},
	{157, "sugar beet"},
	{156, "sugar cane|sugarcane"},
	{162, "sugar|white sugar|raw sugar"},
	{656, "coffee|arabica|robusta"},
	{661, "cocoa"},
	{667, "tea"},
	{767, "cotton"},
	{866, "live cattle|feeder cattle|slaughter cattle|steers|heifers|cattle"},
	{1034, "live pig|live hog|barrows|gilts|feeder pig"},
	{1057, "live chicken"},
	{867, "beef|bovine|young bull|bull|cow|veal|calves|carcass beef"},
	{1035, "pork|pig|hog|swine"},
	{1080, "turkey"},
	{1069, "duck"},
	{1058, "chicken|broiler|poultry|breast fillet|whole chickens|leg quarters"},
	{977, "lamb|mutton|sheep"},
	{1017, "goat"},
	{886, "butter"},
	{898, "skimmed milk powder|skim milk powder|smp"},
	{897, "whole milk powder|wmp"},
	{900, "whey"},
	{885, "cream"},
	{901, "cheese|cheddar|emmental|gouda|edam|mozzarella"},
	{882, "raw milk|milk"},
	{1182, "honey"},
}

// faoOfEN returns the FAOSTAT item code for an English product name.
func faoOfEN(name string) int {
	s := " " + strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}), " ") + " "
	for _, r := range faoEN {
		for _, w := range strings.Split(r.words, "|") {
			if strings.Contains(s, " "+w) {
				return r.code
			}
		}
	}
	return 0
}

// faoTW: Taiwan Ministry of Agriculture crop names (the part before "-" is the crop, the rest the
// variety). Longest matching prefix wins.
var faoTW = map[string]int{
	"甘藍": 358, "包心白菜": 358, "包心白": 358, "小白菜": 358, "青江白菜": 358, "芥藍菜": 358, "芥菜": 358, "結球白菜": 358, "球莖甘藍": 358,
	"花椰菜": 393, "青花苔": 393, "番茄": 388, "小番茄": 388, "馬鈴薯": 116, "甘薯": 122, "洋蔥": 403, "青蔥": 402, "大蒜": 406,
	"韭菜": 407, "胡蘿蔔": 426, "蘿蔔": 426, "胡瓜": 397, "花胡瓜": 397, "茄子": 399, "甜椒": 401, "辣椒": 401, "黃秋葵": 430,
	"南瓜": 394, "冬瓜": 394, "絲瓜": 394, "苦瓜": 394, "扁蒲": 394, "隼人瓜": 394, "菠菜": 373, "萵苣菜": 372, "萵苣莖": 372,
	"蘆筍": 367, "玉米": 446, "豌豆": 417, "敏豆": 414, "菜豆": 414, "萊豆": 414, "薑": 720, "芋": 136, "薯蕷": 137,
	"洋菇": 449, "濕香菇": 449, "杏鮑菇": 449, "金絲菇": 449, "秀珍菇": 449, "鴻喜菇": 449, "草菇": 449, "柳松菇": 449, "蠔菇": 449,
	"珊瑚菇": 449, "其他菇類": 449, "落花生": 242, "芹菜": 463, "芫荽": 463, "竹筍": 463, "蓮藕": 463, "茭白筍": 463, "牛蒡": 463,
	"香蕉": 486, "鳳梨": 574, "芒果": 571, "木瓜": 600, "番石榴": 603, "蓮霧": 603, "釋迦": 603, "楊桃": 603, "龍眼": 603,
	"荔枝": 603, "紅毛丹": 603, "榴槤": 603, "百香果": 603, "紅龍果": 603, "火龍果": 603, "蘋果": 515, "梨": 521, "李": 536,
	"桃子": 534, "櫻桃": 531, "葡萄": 560, "葡萄柚": 507, "西瓜": 567, "洋香瓜": 568, "甜瓜": 568, "草莓": 544, "奇異果": 592,
	"柿子": 587, "酪梨": 572, "甜橙": 490, "柳橙": 490, "柑橘": 495, "椪柑": 495, "桶柑": 495, "茂谷柑": 495, "海梨柑": 495,
	"紅柑": 495, "雜柑": 495, "珍珠柑": 495, "佛利蒙柑": 495, "柚子": 507, "檸檬": 497, "椰子": 249, "棗子": 619, "石榴": 619,
	"藍莓": 552, "栗子": 220, "甘蔗": 156, "橄欖": 260,
	"油菜": 358, "大心菜": 358, "雪里紅": 358, "朴菜": 358, "濕木耳": 449, "樹葡萄": 603, "蛋黃果": 603, "黃金果": 603,
	"蕹菜": 463, "茼蒿": 463, "莧菜": 463, "菱角": 463, "豆薯": 463, "芽菜類": 463, "九層塔": 463, "皇宮菜": 463, "紅鳳菜": 463,
	"茴香": 463, "巴西利": 463, "荸薺": 463, "毛豆": 463, "桶筍": 463, "熟筍": 463, "筍乾": 463, "筍片": 463, "筍茸": 463,
	"榨菜": 463, "蕨菜": 463, "藤川七": 463, "黑甜仔菜": 463, "金針筍": 463, "晚香玉筍": 463, "半天筍": 463, "虎豆": 414, "花豆": 414,
}

var twKeys = func() []string {
	k := make([]string, 0, len(faoTW))
	for s := range faoTW {
		k = append(k, s)
	}
	sort.Slice(k, func(i, j int) bool { return len(k[i]) > len(k[j]) })
	return k
}()

func faoOfTW(name string) int {
	base, _, _ := strings.Cut(name, "-")
	if c, ok := faoTW[base]; ok {
		return c
	}
	for _, k := range twKeys {
		if strings.HasPrefix(base, k) {
			return faoTW[k]
		}
	}
	return 0
}

// faoMY: Malaysia PriceCatcher item names (Malay, upper case). The name must start with the key,
// so "JEM STRAWBERI" is not a strawberry. Longest key first.
var faoMY = map[string]int{
	"AYAM HIDUP": 1057, "AYAM TUA HIDUP": 1057, "AYAM BERSIH": 1058, "AYAM BELANDA": 1080, "DAGING LEMBU": 867, "DAGING KERBAU": 947,
	"DAGING KAMBING BEBIRI": 977, "DAGING PAHA KAMBING BEBIRI": 977, "DAGING KAMBING": 1017, "DAGING BABI": 1035, "BABI HIDUP": 1034,
	"TELUR AYAM": 1062, "TELUR ITIK": 1091, "TELUR PUYUH": 1091, "BETIK": 600, "PISANG": 486, "TEMBIKAI": 567, "DRAGON FRUIT": 603,
	"NENAS": 574, "ANGGUR": 560, "LAI ": 521, "JAMBU BATU": 603, "LIMAU NIPIS": 497, "LIMAU KASTURI": 497, "LIMAU MANIS": 490,
	"OREN": 490, "EPAL": 515, "MANGGA": 571, "DURIAN": 603, "CILI": 401, "LADA BENGGALA": 401, "HALIA": 720, "KACANG BENDI": 430,
	"KACANG BUNCIS": 414, "KACANG PANJANG": 423, "KELAPA BIJI": 249, "KUBIS": 358, "SAWI": 358, "KAILAN": 358, "BAYAM": 373,
	"LOBAK MERAH": 426, "LOBAK PUTIH": 426, "TERUNG": 399, "TIMUN": 397, "TOMATO": 388, "BAWANG BESAR": 403, "BAWANG KECIL": 403,
	"BAWANG MERAH": 403, "BAWANG PUTIH": 406, "BAWANG PERAI": 407, "UBI KENTANG": 116, "KENTANG": 116, "UBI KELEDEK": 122,
	"UBI KAYU": 125, "BERAS": 27, "SUSU SEGAR": 882, "CENDAWAN": 449, "KACANG TANAH": 242, "KACANG HIJAU": 176, "GULA": 162,
	"SALAD": 372, "SELADA": 372, "LABU": 394, "JAGUNG": 446, "KACANG SOYA": 236, "TEMBIKAI SUSU": 568,
}

var myKeys = func() []string {
	k := make([]string, 0, len(faoMY))
	for s := range faoMY {
		k = append(k, s)
	}
	sort.Slice(k, func(i, j int) bool { return len(k[i]) > len(k[j]) })
	return k
}()

func faoOfMY(name string) int {
	n := strings.ToUpper(strings.TrimSpace(name)) + " "
	for _, k := range myKeys {
		if strings.HasPrefix(n, k) {
			return faoMY[k]
		}
	}
	return 0
}

// faoTR: Izmir wholesale market (hal) names, Turkish folded to ASCII upper case. First word(s)
// decide; longest key first.
var faoTR = map[string]int{
	"ARMUT": 521, "AYVA": 523, "BADEM": 221, "CENNET ELMASI": 587, "TRABZON HURMASI": 587, "ELMA": 515, "CILEK": 544, "ERIK": 536,
	"GREYFURT": 507, "INCIR": 569, "KAYISI": 526, "KESTANE": 220, "KIRAZ": 531, "KIVI": 592, "LIMON": 497, "MANDALINA": 495,
	"MUZ": 486, "NAR": 619, "NEKTARIN": 534, "SEFTALI": 534, "PORTAKAL": 490, "MALTA": 490, "VISNE": 530, "UZUM": 560, "MUSMULA": 542,
	"ANANAS": 574, "AVAKADO": 572, "AVOKADO": 572, "MANGO": 571, "HINDISTAN CEVIZI": 249, "ZENCEFIL": 720, "PITAHAYA": 603,
	"KARPUZ": 567, "KAVUN": 568, "BAMYA": 430, "BAKLA": 420, "BEZELYE": 417, "BIBER": 401, "BROKOLI": 393, "KARNABAHAR": 393,
	"DOMATES": 388, "ENGINAR": 366, "FASULYE": 414, "BARBUNYA TAZE": 414, "BORULCE": 414, "HAVUC": 426, "ISPANAK": 373,
	"KABAK": 394, "LAHANA": 358, "MANTAR": 449, "MARUL": 372, "PATATES": 116, "PATLICAN": 399, "PIRASA": 407, "SALATALIK": 397,
	"ACUR": 397, "SARIMSAK": 406, "SOGAN TAZE": 402, "SOGAN": 403, "TURP": 426, "DARI": 446, "KEREVIZ": 463, "PANCAR": 463,
}

var trKeys = func() []string {
	k := make([]string, 0, len(faoTR))
	for s := range faoTR {
		k = append(k, s)
	}
	sort.Slice(k, func(i, j int) bool { return len(k[i]) > len(k[j]) })
	return k
}()

var trFold = strings.NewReplacer("İ", "I", "ı", "I", "Ş", "S", "ş", "S", "Ğ", "G", "ğ", "G", "Ü", "U", "ü", "U", "Ö", "O", "ö", "O", "Ç", "C", "ç", "C")

func faoOfTR(name string) int {
	n := strings.Join(strings.Fields(strings.ToUpper(trFold.Replace(name))), " ") + " "
	for _, k := range trKeys {
		if strings.HasPrefix(n, k+" ") || strings.HasPrefix(n, k+"(") || strings.HasPrefix(n, k+"-") {
			return faoTR[k]
		}
	}
	return 0
}

// faoCommodity maps a FAOSTAT item code to the coarse commodity id (commodities.go), the same
// table as web/lib/fao.ts ITEM_COMMODITY, so a price named in Chinese or Malay still lands in
// its commodity group.
var faoCommodity = map[int]string{
	15: "wheat", 56: "maize", 446: "maize", 27: "rice", 44: "barley", 83: "sorghum", 79: "millet", 236: "soybeans", 237: "soybean_oil",
	257: "palm_oil", 268: "sunflower_oil", 261: "olive_oil", 260: "olive_oil", 270: "canola", 271: "canola",
	162: "sugar", 156: "sugar", 157: "sugar", 656: "coffee", 661: "cocoa", 667: "tea", 767: "cotton",
	242: "groundnuts", 176: "beans", 181: "beans", 187: "beans", 191: "beans", 195: "beans", 197: "beans", 201: "beans",
	388: "tomatoes", 116: "potatoes", 403: "onions", 402: "onions", 125: "cassava", 486: "bananas", 489: "bananas", 490: "oranges",
	882: "milk", 1062: "eggs", 867: "beef", 866: "beef", 1035: "pork", 1034: "pork",
	1058: "chicken", 1057: "chicken", 977: "lamb", 1017: "lamb",
	358: "vegetables", 426: "vegetables", 397: "vegetables", 401: "vegetables", 430: "vegetables", 393: "vegetables",
	373: "vegetables", 399: "vegetables",
}

// withFAO fills the commodity of an observation from its FAOSTAT code when the name rules found none.
func withFAO(o Obs) Obs {
	if (o.Commodity == "" || o.Commodity == "other") && o.FAO > 0 {
		if c, ok := faoCommodity[o.FAO]; ok {
			o.Commodity = c
		}
	}
	if o.Commodity == "" {
		o.Commodity = "other"
	}
	return o
}

// faoES: Spanish product names of Latin American wholesale markets (ODEPA Chile), folded to
// ASCII lower case. The first matching key, longest first, decides.
var faoES = map[string]int{
	"palta": 572, "aguacate": 572, "tomate": 388, "papa": 116, "cebolla": 403, "ajo": 406, "zanahoria": 426, "lechuga": 372,
	"repollo": 358, "coliflor": 393, "brocoli": 393, "zapallo italiano": 394, "zapallo": 394, "pepino": 397, "pimiento": 401,
	"aji": 401, "berenjena": 399, "espinaca": 373, "acelga": 373, "choclo": 446, "maiz": 56, "poroto verde": 414, "poroto": 176,
	"arveja": 417, "haba": 420, "alcachofa": 366, "esparrago": 367, "apio": 463, "betarraga": 463, "puerro": 407, "rabano": 463,
	"champinon": 449, "manzana": 515, "pera": 521, "uva": 560, "durazno": 534, "nectarin": 534, "ciruela": 536, "cereza": 531,
	"damasco": 526, "kiwi": 592, "limon": 497, "naranja": 490, "mandarina": 495, "clementina": 495, "pomelo": 507, "platano": 486,
	"banano": 486, "pina": 574, "frutilla": 544, "fresa": 544, "frambuesa": 547, "arandano": 552, "mora": 558, "sandia": 567,
	"melon": 568, "membrillo": 523, "caqui": 587, "higo": 569, "granada": 603, "chirimoya": 603, "lucuma": 603, "mango": 571,
	"papaya": 600, "coco": 249, "camote": 122, "yuca": 125, "nuez": 222, "almendra": 221, "trigo": 15, "arroz": 27,
}

var esKeys = func() []string {
	k := make([]string, 0, len(faoES))
	for s := range faoES {
		k = append(k, s)
	}
	sort.Slice(k, func(i, j int) bool { return len(k[i]) > len(k[j]) || (len(k[i]) == len(k[j]) && k[i] < k[j]) })
	return k
}()

func faoOfES(name string) int {
	n := " " + strings.ReplaceAll(esKey(name), "_", " ") + " "
	for _, k := range esKeys {
		if strings.Contains(n, " "+k) {
			return faoES[k]
		}
	}
	return 0
}

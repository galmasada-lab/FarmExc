package onboard

import (
	"sort"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Crop is a crop or animal product a farmer can name. IDs are the official-data commodity ids
// (package marketintel), so a farmer's crop joins straight to its official prices.
type Crop struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Crops farmers can pick.
var Crops = []Crop{
	{"maize", "Maize (corn)"}, {"wheat", "Wheat"}, {"rice", "Rice"}, {"sorghum", "Sorghum"}, {"millet", "Millet"},
	{"barley", "Barley"}, {"beans", "Beans and pulses"}, {"soybeans", "Soybeans"}, {"groundnuts", "Groundnuts"},
	{"cassava", "Cassava"}, {"potatoes", "Potatoes"}, {"tomatoes", "Tomatoes"}, {"onions", "Onions"},
	{"vegetables", "Other vegetables"}, {"bananas", "Bananas and plantains"}, {"oranges", "Oranges and citrus"},
	{"dates", "Dates"}, {"coffee", "Coffee"}, {"cocoa", "Cocoa"}, {"tea", "Tea"}, {"cotton", "Cotton"},
	{"sugar", "Sugar cane"}, {"canola", "Canola (rapeseed)"}, {"olive_oil", "Olives and olive oil"},
	{"milk", "Milk"}, {"eggs", "Eggs"}, {"beef", "Cattle (beef)"}, {"chicken", "Chicken"},
	{"lamb", "Sheep and goats"}, {"pork", "Pigs"}, {"fish", "Fish"},
}

var cropNames = func() map[string]string {
	m := map[string]string{}
	for _, c := range Crops {
		m[c.ID] = c.Name
	}
	return m
}()

// CropName is the English name of a crop id.
func CropName(id string) string {
	if n, ok := cropNames[id]; ok {
		return n
	}
	return id
}

// Words in the languages the assistant speaks that name a crop, matched as whole words in free
// text (CropID also accepts names the official-data classifier knows).
var cropWords = map[string]string{
	// Swahili
	"viazi": "potatoes", "nyanya": "tomatoes", "vitunguu": "onions", "kitunguu": "onions", "mahindi": "maize",
	"mchele": "rice", "mpunga": "rice", "ngano": "wheat", "maharage": "beans", "maharagwe": "beans", "muhogo": "cassava",
	"mihogo": "cassava", "ndizi": "bananas", "machungwa": "oranges", "chungwa": "oranges", "kahawa": "coffee",
	"chai": "tea", "majani ya chai": "tea", "maziwa": "milk", "mtama": "sorghum", "uwele": "millet", "karanga": "groundnuts",
	"pamba": "cotton", "miwa": "sugar", "mayai": "eggs", "kuku": "chicken", "ng'ombe": "beef", "mbuzi": "lamb",
	"kondoo": "lamb", "nguruwe": "pork", "samaki": "fish", "tende": "dates", "soya": "soybeans", "mboga": "vegetables",
	// French
	"pomme de terre": "potatoes", "pommes de terre": "potatoes", "tomate": "tomatoes", "tomates": "tomatoes",
	"oignon": "onions", "oignons": "onions", "maïs": "maize", "riz": "rice", "blé": "wheat", "ble": "wheat",
	"haricot": "beans", "haricots": "beans", "niébé": "beans", "manioc": "cassava", "banane": "bananas", "bananes": "bananas",
	"café": "coffee", "cacao": "cocoa", "thé": "tea", "lait": "milk", "sorgho": "sorghum", "mil": "millet",
	"arachide": "groundnuts", "arachides": "groundnuts", "coton": "cotton", "canne à sucre": "sugar", "oeufs": "eggs",
	"œufs": "eggs", "poulet": "chicken", "bovins": "beef", "chèvres": "lamb", "moutons": "lamb", "porcs": "pork",
	"poisson": "fish", "dattes": "dates", "légumes": "vegetables", "agrumes": "oranges", "olives": "olive_oil",
	// Spanish
	"papa": "potatoes", "papas": "potatoes", "patata": "potatoes", "patatas": "potatoes", "cebolla": "onions",
	"cebollas": "onions", "maíz": "maize", "trigo": "wheat", "arroz": "rice", "frijol": "beans", "frijoles": "beans",
	"yuca": "cassava", "plátano": "bananas", "plátanos": "bananas", "naranja": "oranges", "naranjas": "oranges",
	"algodón": "cotton", "caña de azúcar": "sugar", "leche": "milk", "huevos": "eggs", "pollo": "chicken", "ganado": "beef",
	"cerdos": "pork", "pescado": "fish", "dátiles": "dates", "verduras": "vegetables", "hortalizas": "vegetables", "aceitunas": "olive_oil",
	"soja": "soybeans", "maní": "groundnuts", "cebada": "barley", "sorgo": "sorghum",
	// Portuguese
	"batata": "potatoes", "batatas": "potatoes", "cebola": "onions", "cebolas": "onions", "milho": "maize", "feijão": "beans",
	"feijao": "beans", "mandioca": "cassava", "laranja": "oranges", "laranjas": "oranges", "algodão": "cotton",
	"cana-de-açúcar": "sugar", "leite": "milk", "ovos": "eggs", "frango": "chicken", "gado": "beef", "porcos": "pork", "peixe": "fish",
	"tâmaras": "dates", "legumes": "vegetables", "azeitonas": "olive_oil", "amendoim": "groundnuts", "cevada": "barley", "chá": "tea",
	// Arabic
	"بطاطس": "potatoes", "بطاطا": "potatoes", "طماطم": "tomatoes", "بندورة": "tomatoes", "بصل": "onions", "ذرة": "maize",
	"قمح": "wheat", "أرز": "rice", "رز": "rice", "شعير": "barley", "فول": "beans", "فاصوليا": "beans", "عدس": "beans",
	"موز": "bananas", "برتقال": "oranges", "حمضيات": "oranges", "تمر": "dates", "تمور": "dates", "بن": "coffee", "قهوة": "coffee",
	"قطن": "cotton", "قصب السكر": "sugar", "حليب": "milk", "بيض": "eggs", "دجاج": "chicken", "أبقار": "beef", "أغنام": "lamb",
	"ماعز": "lamb", "سمك": "fish", "خضار": "vegetables", "خضروات": "vegetables", "زيتون": "olive_oil", "فول سوداني": "groundnuts",
	"ذرة رفيعة": "sorghum", "دخن": "millet", "كسافا": "cassava",
	// Hebrew
	"תפוחי אדמה": "potatoes", "תפוא": "potatoes", "עגבניות": "tomatoes", "עגבנייה": "tomatoes", "בצל": "onions",
	"תירס": "maize", "אורז": "rice", "חיטה": "wheat", "שעורה": "barley", "שעועית": "beans", "פולים": "beans",
	"בננות": "bananas", "בננה": "bananas", "תפוזים": "oranges", "הדרים": "oranges", "תמרים": "dates", "קפה": "coffee",
	"כותנה": "cotton", "חלב": "milk", "ביצים": "eggs", "עופות": "chicken", "בקר": "beef", "צאן": "lamb", "דגים": "fish",
	"ירקות": "vegetables", "זיתים": "olive_oil", "אבוקדו": "vegetables", "מלפפונים": "vegetables", "פלפלים": "vegetables",
	// English words the classifier does not know
	"potato": "potatoes", "potatoes": "potatoes", "tomato": "tomatoes", "tomatoes": "tomatoes", "onion": "onions",
	"onions": "onions", "maize": "maize", "wheat": "wheat", "rice": "rice", "paddy": "rice", "sorghum": "sorghum",
	"millet": "millet", "barley": "barley", "bean": "beans", "beans": "beans", "lentils": "beans", "chickpeas": "beans",
	"pulses": "beans", "soybeans": "soybeans", "soybean": "soybeans", "groundnuts": "groundnuts", "cassava": "cassava",
	"banana": "bananas", "bananas": "bananas", "plantain": "bananas", "plantains": "bananas", "orange": "oranges",
	"oranges": "oranges", "coffee": "coffee", "cocoa": "cocoa", "tea": "tea", "cotton": "cotton", "sugar": "sugar",
	"canola": "canola", "rapeseed": "canola", "milk": "milk", "eggs": "eggs", "beef": "beef", "chicken": "chicken",
	"chickens": "chicken", "poultry": "chicken", "lamb": "lamb", "mutton": "lamb", "pork": "pork", "fish": "fish",
	"vegetables": "vegetables", "cabbage": "vegetables", "cabbages": "vegetables", "carrots": "vegetables",
	"peppers": "vegetables", "cucumbers": "vegetables", "kale": "vegetables", "spinach": "vegetables",
	"olive": "olive_oil", "citrus": "oranges", "sugarcane": "sugar", "sugar cane": "sugar",
	"goats": "lamb", "goat": "lamb", "sheep": "lamb", "pigs": "pork", "cows": "beef", "cattle": "beef", "dairy": "milk",
	"dates": "dates", "corn": "maize", "peanuts": "groundnuts", "veg": "vegetables",
}

// longest first, so "pommes de terre" wins over "terre" and "majani ya chai" over "chai".
var cropWordList = func() []string {
	ws := make([]string, 0, len(cropWords))
	for w := range cropWords {
		ws = append(ws, w)
	}
	sort.Slice(ws, func(i, j int) bool {
		if len(ws[i]) != len(ws[j]) {
			return len(ws[i]) > len(ws[j])
		}
		return ws[i] < ws[j]
	})
	return ws
}()

// CropID turns an id, an English name or a local word into a crop id.
func CropID(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if _, ok := cropNames[s]; ok {
		return s, true
	}
	if id := FindCrop(s); id != "" {
		return id, true
	}
	if id := marketintel.Classify(s); id != "other" {
		if _, ok := cropNames[id]; ok {
			return id, true
		}
	}
	return "", false
}

// FindCrop returns the first crop named anywhere in a free-text message, or "".
func FindCrop(text string) string {
	t := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r == ' ' || r == ',' || r == '.' || r == '!' || r == '?' || r == ';' || r == ':' || r == '\n'
	}), " ") + " "
	for _, w := range cropWordList {
		if strings.Contains(t, " "+w+" ") {
			return cropWords[w]
		}
	}
	return ""
}

// Country calling codes → ISO country, for the countries FarmExc works with first. Longest code
// wins (+1 is the US and Canada; FarmExc treats it as US until the farmer says otherwise).
var callingCodes = map[string]string{
	"1": "US", "20": "EG", "27": "ZA", "30": "GR", "31": "NL", "33": "FR", "34": "ES", "39": "IT", "44": "GB",
	"49": "DE", "51": "PE", "52": "MX", "54": "AR", "55": "BR", "57": "CO", "60": "MY", "61": "AU", "62": "ID",
	"63": "PH", "66": "TH", "84": "VN", "86": "CN", "90": "TR", "91": "IN", "92": "PK", "212": "MA", "213": "DZ",
	"216": "TN", "221": "SN", "223": "ML", "225": "CI", "226": "BF", "227": "NE", "228": "TG", "229": "BJ",
	"233": "GH", "234": "NG", "237": "CM", "243": "CD", "249": "SD", "250": "RW", "251": "ET", "252": "SO",
	"254": "KE", "255": "TZ", "256": "UG", "257": "BI", "258": "MZ", "260": "ZM", "261": "MG", "263": "ZW",
	"265": "MW", "211": "SS", "880": "BD", "962": "JO", "972": "IL", "970": "PS", "977": "NP", "94": "LK",
}

func callingCodeOf(phone string) string {
	d := strings.TrimPrefix(phone, "+")
	for n := 3; n >= 1; n-- {
		if len(d) > n {
			if _, ok := callingCodes[d[:n]]; ok {
				return d[:n]
			}
		}
	}
	return ""
}

// CountryForPhone guesses the country from an E.164 number ("" when unknown).
func CountryForPhone(phone string) string { return callingCodes[callingCodeOf(phone)] }

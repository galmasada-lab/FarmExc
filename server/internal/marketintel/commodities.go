package marketintel

import "strings"

// Commodity ids used to join official series with FarmExc products. The first matching rule
// wins, so specific names come before general ones. Items no rule knows are kept as "other".
var commodityRules = []struct{ id, words string }{
	{"food_index", "food price index"},
	{"vegetables", "eggplant|brinjal|cabbage|carrot|cucumber|pepper|okra|bhindi|cauliflower|spinach|kale"},
	{"palm_oil", "palm oil"},
	{"soybean_oil", "soybean oil|soyabean oil"},
	{"sunflower_oil", "sunflower oil"},
	{"olive_oil", "olive oil"},
	{"canola", "rapeseed|canola"},
	{"vegetable_oil", "oil vegetable|vegetable oil|cooking oil|oil (cooking)|oils"},
	{"soybeans", "soybean|soya bean|soyabean|soybeans"},
	{"wheat_flour", "wheat flour|flour (wheat)|atta"},
	{"wheat", "wheat"},
	{"maize", "maize|corn"},
	{"rice", "rice|paddy"},
	{"barley", "barley"},
	{"sorghum", "sorghum|jowar"},
	{"millet", "millet|bajra|ragi"},
	{"sugar", "sugar"},
	{"coffee", "coffee"},
	{"cocoa", "cocoa"},
	{"tea", "tea"},
	{"cotton", "cotton"},
	{"groundnuts", "groundnut|peanut"},
	{"beans", "beans|bean|lentil|chickpea|pulses|peas|cowpea|gram|arhar|moong|urad|masur"},
	{"tomatoes", "tomato"},
	{"potatoes", "potato"},
	{"onions", "onion"},
	{"cassava", "cassava|gari"},
	{"bananas", "banana|plantain"},
	{"oranges", "orange"},
	{"milk", "milk|dairy"},
	{"eggs", "egg"},
	{"beef", "beef|cattle"},
	{"pork", "pork|pig|swine|hog"},
	{"chicken", "chicken|poultry|broiler"},
	{"lamb", "lamb|mutton|sheep|goat"},
	{"fish", "fish"},
	{"fertilizer", "urea|dap|potassium chloride|phosphate rock|tsp"},
	{"meat", "meat"},
	{"cereals", "cereals"},
}

// classify returns the FarmExc commodity id for a publisher's item name. Words match at the
// start of a word, so "price" is not "rice".
func classify(item string) string {
	s := " " + strings.Join(strings.FieldsFunc(strings.ToLower(item), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}), " ") + " "
	for _, r := range commodityRules {
		for _, w := range strings.Split(r.words, "|") {
			if strings.Contains(s, " "+w) {
				return r.id
			}
		}
	}
	return "other"
}

// Classify returns the FarmExc commodity id for a product name, or "other" (package onboard
// uses it to read the crop a farmer names).
func Classify(item string) string { return classify(item) }

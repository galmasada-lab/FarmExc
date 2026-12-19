package marketintel

import "sort"

// iso3to2 covers the countries WFP publishes prices for (FARMEXC_WFP_COUNTRIES).
var iso3to2 = map[string]string{
	"AFG": "AF", "AGO": "AO", "ARM": "AM", "BDI": "BI", "BEN": "BJ", "BFA": "BF", "BGD": "BD", "BOL": "BO", "BTN": "BT", "CAF": "CF",
	"CMR": "CM", "COD": "CD", "COG": "CG", "COL": "CO", "CIV": "CI", "DJI": "DJ", "DOM": "DO", "DZA": "DZ", "ECU": "EC", "EGY": "EG",
	"ETH": "ET", "GHA": "GH", "GIN": "GN", "GMB": "GM", "GNB": "GW", "GTM": "GT", "HND": "HN", "HTI": "HT", "IDN": "ID", "IND": "IN",
	"IRN": "IR", "IRQ": "IQ", "JOR": "JO", "KEN": "KE", "KGZ": "KG", "KHM": "KH", "LAO": "LA", "LBN": "LB", "LBR": "LR", "LBY": "LY",
	"LKA": "LK", "LSO": "LS", "MDA": "MD", "MDG": "MG", "MLI": "ML", "MMR": "MM", "MOZ": "MZ", "MRT": "MR", "MWI": "MW", "NER": "NE",
	"NGA": "NG", "NIC": "NI", "NPL": "NP", "PAK": "PK", "PER": "PE", "PHL": "PH", "PSE": "PS", "RWA": "RW", "SDN": "SD", "SEN": "SN",
	"SLE": "SL", "SLV": "SV", "SOM": "SO", "SSD": "SS", "SWZ": "SZ", "SYR": "SY", "TCD": "TD", "TGO": "TG", "TJK": "TJ", "TLS": "TL",
	"TUR": "TR", "TZA": "TZ", "UGA": "UG", "UKR": "UA", "VEN": "VE", "YEM": "YE", "ZAF": "ZA", "ZMB": "ZM", "ZWE": "ZW",
	// More countries HDX has WFP price files for; a country with none is skipped with a warning.
	"GEO": "GE", "AZE": "AZ", "MNG": "MN", "NAM": "NA", "BWA": "BW", "PAN": "PA", "CUB": "CU", "CPV": "CV", "GAB": "GA",
	"KAZ": "KZ", "UZB": "UZ", "VNM": "VN", "TUN": "TN", "MAR": "MA", "BRA": "BR",
}

func iso2Of(iso3 string) string {
	if v, ok := iso3to2[iso3]; ok {
		return v
	}
	return iso3
}

// allWFP is every country in iso3to2, sorted: the default for FARMEXC_WFP_COUNTRIES.
func allWFP() []string {
	out := make([]string, 0, len(iso3to2))
	for k := range iso3to2 {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// wfpList turns FARMEXC_WFP_COUNTRIES=all into every country.
func wfpList(l []string) []string {
	if len(l) == 1 && l[0] == "ALL" {
		return allWFP()
	}
	return l
}

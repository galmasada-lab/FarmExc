package onboard

import (
	"fmt"
	"strings"
)

// Langs the assistant answers in. More come with the African-language work (docs/agdata.md):
// the replies are short keyed strings so a translator can add a language without touching code.
var Langs = []string{"en", "sw", "fr", "he"}

// KnownLang reports whether the assistant speaks lang.
func KnownLang(lang string) bool {
	_, ok := msgs[lang]
	return ok
}

// T formats the message key in lang (English when the language or key is missing).
func T(lang, key string, args ...any) string {
	m, ok := msgs[lang][key]
	if !ok {
		m = msgs["en"][key]
	}
	if len(args) == 0 {
		return m
	}
	return fmt.Sprintf(m, args...)
}

var msgs = map[string]map[string]string{
	"en": {
		"invited":         "Invited by %s. Welcome!",
		"invite_unknown":  "That invite code was not found.",
		"hello":           "Hi! I am the FarmExc assistant. Answer a few short questions and get free crop prices and weather alerts for your farm.",
		"code":            "FarmExc code: %s. Valid 10 minutes. Never share it.",
		"enrolled":        "%s added you to FarmExc: free crop prices and weather alerts. Reply with your main crop to start, or STOP to opt out.",
		"welcome":         "Welcome to FarmExc! Free prices and weather for your farm, and buyers for your harvest.",
		"ask_crop":        "What is your main crop? (e.g. maize, potatoes, coffee)",
		"ask_location":    "Where is your farm? Share your location (WhatsApp: + then Location), or send latitude, longitude, e.g. -1.2921, 36.8219",
		"ask_name":        "What is your name?",
		"ask_qty":         "How much %s do you expect to harvest? e.g. 20 t, 500 kg or 40 bags",
		"ask_unit":        "Please add the unit: t, kg or bags. e.g. 20 t",
		"ask_month":       "In which month do you harvest the %s? e.g. March",
		"ask_storage":     "How will you keep it after harvest? cold store, store, or sell from the field",
		"ask_farm":        "How big is your farm, in hectares? (or say skip)",
		"ask_vouch":       "Last step to sell: ask your co-op or farmer organisation to vouch for you on FarmExc with your farmer code %s. Or ask for an identity check on the website.",
		"verified":        "You are a verified seller (score %d/100). You can now list your harvest for sale on FarmExc.",
		"saved_crop":      "Crop saved: %s.",
		"saved_location":  "Location saved.",
		"saved_name":      "Thanks, %s.",
		"saved_supply":    "Saved: %s, %s, harvest %s.",
		"saved_storage":   "Storage saved.",
		"saved_farm":      "Farm size saved: %s ha.",
		"price_none":      "No official price for %s yet. We add sources every week.",
		"weather_ok":      "Weather next days: %s. No frost, heat or heavy rain warnings.",
		"weather_signals": "Weather alert: %s",
		"weather_none":    "Share your location to get weather alerts.",
		"stopped":         "You will get no more messages. Send START to come back.",
		"started":         "Welcome back.",
		"help":            "Send PRICE for prices, WEATHER for the forecast, STATUS for your progress, STOP to stop messages. Or just tell me what you grow and how much.",
		"voice":           "Voice notes are coming soon. Please type your message for now.",
		"status":          "Step %d of 3 (%s). Score %d/100.",
		"not_understood":  "Sorry, I did not understand.",
		"rung0":           "not joined yet", "rung1": "joined", "rung2": "supplier", "rung3": "verified seller",
	},
	"sw": {
		"invited":         "Umealikwa na %s. Karibu!",
		"invite_unknown":  "Nambari hiyo ya mwaliko haijapatikana.",
		"hello":           "Habari! Mimi ni msaidizi wa FarmExc. Jibu maswali machache mafupi upate bei za mazao na tahadhari za hali ya hewa bure.",
		"code":            "Nambari ya FarmExc: %s. Inatumika dakika 10. Usimpe mtu yeyote.",
		"enrolled":        "%s amekusajili FarmExc: bei za mazao na tahadhari za hali ya hewa bure. Jibu kwa zao lako kuu kuanza, au STOP kujiondoa.",
		"welcome":         "Karibu FarmExc! Bei na hali ya hewa kwa shamba lako bure, na wanunuzi wa mavuno yako.",
		"ask_crop":        "Zao lako kuu ni lipi? (mfano mahindi, viazi, kahawa)",
		"ask_location":    "Shamba lako liko wapi? Tuma mahali (WhatsApp: + kisha Location), au tuma latitudo, longitudo, mfano -1.2921, 36.8219",
		"ask_name":        "Jina lako ni nani?",
		"ask_qty":         "Unatarajia kuvuna %s kiasi gani? mfano tani 20, kg 500 au magunia 40",
		"ask_unit":        "Tafadhali ongeza kipimo: tani, kg au magunia. mfano tani 20",
		"ask_month":       "Unavuna %s mwezi gani? mfano Machi",
		"ask_storage":     "Utahifadhi vipi baada ya kuvuna? stoo ya baridi, ghala, au kuuza shambani",
		"ask_farm":        "Shamba lako lina ukubwa gani, kwa hekta? (au sema ruka)",
		"ask_vouch":       "Hatua ya mwisho ya kuuza: omba chama chako cha ushirika au shirika la wakulima likuthibitishe kwenye FarmExc kwa namba yako ya mkulima %s. Au omba ukaguzi wa utambulisho kwenye tovuti.",
		"verified":        "Wewe ni muuzaji aliyethibitishwa (alama %d/100). Sasa unaweza kuweka mavuno yako sokoni FarmExc.",
		"saved_crop":      "Zao limehifadhiwa: %s.",
		"saved_location":  "Mahali pamehifadhiwa.",
		"saved_name":      "Asante, %s.",
		"saved_supply":    "Imehifadhiwa: %s, %s, mavuno %s.",
		"saved_storage":   "Uhifadhi umehifadhiwa.",
		"saved_farm":      "Ukubwa wa shamba umehifadhiwa: hekta %s.",
		"price_none":      "Bado hakuna bei rasmi ya %s. Tunaongeza vyanzo kila wiki.",
		"weather_ok":      "Hali ya hewa siku zijazo: %s. Hakuna tahadhari ya baridi kali, joto au mvua kubwa.",
		"weather_signals": "Tahadhari ya hali ya hewa: %s",
		"weather_none":    "Tuma mahali shamba lilipo upate tahadhari za hali ya hewa.",
		"stopped":         "Hutapokea ujumbe tena. Tuma START kurudi.",
		"started":         "Karibu tena.",
		"help":            "Tuma BEI kwa bei, HEWA kwa utabiri, HALI kwa maendeleo yako, STOP kusimamisha ujumbe. Au niambie tu unalima nini na kiasi gani.",
		"voice":           "Ujumbe wa sauti unakuja hivi karibuni. Kwa sasa tafadhali andika ujumbe wako.",
		"status":          "Hatua %d kati ya 3 (%s). Alama %d/100.",
		"not_understood":  "Samahani, sijaelewa.",
		"rung0":           "bado hujajiunga", "rung1": "umejiunga", "rung2": "msambazaji", "rung3": "muuzaji aliyethibitishwa",
	},
	"fr": {
		"invited":         "Invité par %s. Bienvenue !",
		"invite_unknown":  "Ce code d'invitation est introuvable.",
		"hello":           "Bonjour ! Je suis l'assistant FarmExc. Répondez à quelques questions courtes et recevez gratuitement les prix et les alertes météo pour votre exploitation.",
		"code":            "Code FarmExc : %s. Valable 10 minutes. Ne le partagez jamais.",
		"enrolled":        "%s vous a inscrit sur FarmExc : prix des cultures et alertes météo gratuits. Répondez avec votre culture principale pour commencer, ou STOP pour refuser.",
		"welcome":         "Bienvenue sur FarmExc ! Prix et météo gratuits pour votre exploitation, et des acheteurs pour votre récolte.",
		"ask_crop":        "Quelle est votre culture principale ? (ex. maïs, pommes de terre, café)",
		"ask_location":    "Où est votre exploitation ? Partagez votre position (WhatsApp : + puis Position), ou envoyez latitude, longitude, ex. 14.6928, -17.4467",
		"ask_name":        "Quel est votre nom ?",
		"ask_qty":         "Quelle quantité de %s pensez-vous récolter ? ex. 20 t, 500 kg ou 40 sacs",
		"ask_unit":        "Ajoutez l'unité : t, kg ou sacs. ex. 20 t",
		"ask_month":       "En quel mois récoltez-vous : %s ? ex. mars",
		"ask_storage":     "Comment la conserverez-vous après la récolte ? chambre froide, magasin, ou vente au champ",
		"ask_farm":        "Quelle est la taille de votre exploitation, en hectares ? (ou dites passer)",
		"ask_vouch":       "Dernière étape pour vendre : demandez à votre coopérative ou organisation paysanne de se porter garante de vous sur FarmExc avec votre code agriculteur %s. Ou demandez une vérification d'identité sur le site.",
		"verified":        "Vous êtes un vendeur vérifié (score %d/100). Vous pouvez maintenant mettre votre récolte en vente sur FarmExc.",
		"saved_crop":      "Culture enregistrée : %s.",
		"saved_location":  "Position enregistrée.",
		"saved_name":      "Merci, %s.",
		"saved_supply":    "Enregistré : %s, %s, récolte %s.",
		"saved_storage":   "Stockage enregistré.",
		"saved_farm":      "Taille de l'exploitation enregistrée : %s ha.",
		"price_none":      "Pas encore de prix officiel pour %s. Nous ajoutons des sources chaque semaine.",
		"weather_ok":      "Météo des prochains jours : %s. Aucune alerte gel, chaleur ou fortes pluies.",
		"weather_signals": "Alerte météo : %s",
		"weather_none":    "Partagez la position de votre exploitation pour recevoir les alertes météo.",
		"stopped":         "Vous ne recevrez plus de messages. Envoyez START pour revenir.",
		"started":         "Bon retour.",
		"help":            "Envoyez PRIX pour les prix, METEO pour les prévisions, STATUT pour votre progression, STOP pour arrêter. Ou dites-moi simplement ce que vous cultivez et combien.",
		"voice":           "Les messages vocaux arrivent bientôt. Pour l'instant, écrivez votre message.",
		"status":          "Étape %d sur 3 (%s). Score %d/100.",
		"not_understood":  "Désolé, je n'ai pas compris.",
		"rung0":           "pas encore inscrit", "rung1": "inscrit", "rung2": "fournisseur", "rung3": "vendeur vérifié",
	},
	"he": {
		"invited":         "הוזמנת על ידי %s. ברוך הבא!",
		"invite_unknown":  "קוד ההזמנה לא נמצא.",
		"hello":           "שלום! אני העוזר של FarmExc. ענה על כמה שאלות קצרות וקבל בחינם מחירי גידולים והתרעות מזג אוויר לחווה שלך.",
		"code":            "קוד FarmExc: %s. בתוקף 10 דקות. אל תמסור אותו לאף אחד.",
		"enrolled":        "%s רשם אותך ל-FarmExc: מחירי גידולים והתרעות מזג אוויר בחינם. השב עם הגידול העיקרי שלך כדי להתחיל, או STOP להסרה.",
		"welcome":         "ברוך הבא ל-FarmExc! מחירים ומזג אוויר לחווה שלך בחינם, וקונים ליבול שלך.",
		"ask_crop":        "מה הגידול העיקרי שלך? (למשל תירס, תפוחי אדמה, תמרים)",
		"ask_location":    "איפה החווה? שלח מיקום (בוואטסאפ: + ואז מיקום), או שלח קו רוחב, קו אורך, למשל 31.2518, 34.7913",
		"ask_name":        "מה שמך?",
		"ask_qty":         "כמה %s אתה מצפה לקטוף? למשל 20 טון, 500 ק\"ג או 40 שקים",
		"ask_unit":        "הוסף יחידה: טון, ק\"ג או שקים. למשל 20 טון",
		"ask_month":       "באיזה חודש הקטיף של %s? למשל מרץ",
		"ask_storage":     "איך תאחסן אחרי הקטיף? קירור, מחסן, או מכירה מהשדה",
		"ask_farm":        "מה גודל החווה בהקטרים? (או כתוב דלג)",
		"ask_vouch":       "שלב אחרון כדי למכור: בקש מהקואופרטיב או מארגון החקלאים שלך לערוב לך ב-FarmExc עם קוד החקלאי שלך %s. או בקש בדיקת זהות באתר.",
		"verified":        "אתה מוכר מאומת (ציון %d/100). מעכשיו אפשר להציע את היבול שלך למכירה ב-FarmExc.",
		"saved_crop":      "הגידול נשמר: %s.",
		"saved_location":  "המיקום נשמר.",
		"saved_name":      "תודה, %s.",
		"saved_supply":    "נשמר: %s, %s, קטיף %s.",
		"saved_storage":   "האחסון נשמר.",
		"saved_farm":      "גודל החווה נשמר: %s הקטר.",
		"price_none":      "עדיין אין מחיר רשמי עבור %s. אנחנו מוסיפים מקורות כל שבוע.",
		"weather_ok":      "מזג האוויר בימים הקרובים: %s. אין התרעות כפור, חום או גשם כבד.",
		"weather_signals": "התרעת מזג אוויר: %s",
		"weather_none":    "שלח את מיקום החווה כדי לקבל התרעות מזג אוויר.",
		"stopped":         "לא תקבל עוד הודעות. שלח START כדי לחזור.",
		"started":         "ברוך שובך.",
		"help":            "שלח מחיר למחירים, מזג אוויר לתחזית, סטטוס להתקדמות, STOP להפסקת הודעות. או פשוט ספר לי מה אתה מגדל וכמה.",
		"voice":           "הודעות קוליות יגיעו בקרוב. בינתיים כתוב את ההודעה.",
		"status":          "שלב %d מתוך 3 (%s). ציון %d/100.",
		"not_understood":  "סליחה, לא הבנתי.",
		"rung0":           "עדיין לא הצטרף", "rung1": "הצטרף", "rung2": "ספק", "rung3": "מוכר מאומת",
	},
}

// Month names in each language, January first.
var monthNames = map[string][]string{
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"sw": {"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti", "Septemba", "Oktoba", "Novemba", "Desemba"},
	"fr": {"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	"he": {"ינואר", "פברואר", "מרץ", "אפריל", "מאי", "יוני", "יולי", "אוגוסט", "ספטמבר", "אוקטובר", "נובמבר", "דצמבר"},
}

// MonthLabel formats "2027-03" as "March 2027" in lang.
func MonthLabel(lang, ym string) string {
	names, ok := monthNames[lang]
	if !ok {
		names = monthNames["en"]
	}
	var y, m int
	if _, err := fmt.Sscanf(ym, "%4d-%2d", &y, &m); err != nil || m < 1 || m > 12 {
		return ym
	}
	return fmt.Sprintf("%s %d", names[m-1], y)
}

// monthIndex finds a month name (any language, or a 3-letter English abbreviation) in text.
func monthIndex(text string) int {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r == ' ' || r == ',' || r == '.' || r == '/' })
	for _, w := range words {
		for _, names := range monthNames {
			for i, n := range names {
				n = strings.ToLower(n)
				if w == n || (len(w) >= 3 && len(n) > 3 && strings.HasPrefix(n, w) && isASCII(w) && len(w) == 3) {
					return i + 1
				}
			}
		}
	}
	return 0
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

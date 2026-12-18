package onboard

import (
	"fmt"
	"strings"
)

// Langs the assistant answers in. More come with the African-language work (docs/agdata.md):
// the replies are short keyed strings so a translator can add a language without touching code.
var Langs = []string{"en", "sw", "fr", "he", "ar", "es", "pt"}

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
	"es": {
		"hello":           "¡Hola! Soy el asistente de FarmExc. Responda unas preguntas cortas y reciba gratis precios de cultivos y alertas del clima para su finca.",
		"invited":         "Invitado por %s. ¡Bienvenido!",
		"invite_unknown":  "No encontramos ese código de invitación.",
		"code":            "Código FarmExc: %s. Válido 10 minutos. No lo comparta nunca.",
		"enrolled":        "%s lo registró en FarmExc: precios de cultivos y alertas del clima gratis. Responda con su cultivo principal para empezar, o STOP para salir.",
		"welcome":         "¡Bienvenido a FarmExc! Precios y clima gratis para su finca, y compradores para su cosecha.",
		"ask_crop":        "¿Cuál es su cultivo principal? (p. ej. maíz, papas, café)",
		"ask_location":    "¿Dónde está su finca? Comparta su ubicación (WhatsApp: + y luego Ubicación), o envíe latitud, longitud, p. ej. -12.0464, -77.0428",
		"ask_name":        "¿Cómo se llama?",
		"ask_qty":         "¿Cuánto %s espera cosechar? p. ej. 20 t, 500 kg o 40 sacos",
		"ask_unit":        "Agregue la unidad: t, kg o sacos. p. ej. 20 t",
		"ask_month":       "¿En qué mes cosecha %s? p. ej. marzo",
		"ask_storage":     "¿Cómo lo guardará después de la cosecha? cámara fría, bodega, o venta en el campo",
		"ask_farm":        "¿Qué tamaño tiene su finca, en hectáreas? (o diga saltar)",
		"ask_vouch":       "Último paso para vender: pida a su cooperativa u organización de productores que lo avale en FarmExc con su código de productor %s. O pida una verificación de identidad en el sitio web.",
		"verified":        "Usted es un vendedor verificado (puntaje %d/100). Ya puede ofrecer su cosecha en FarmExc.",
		"saved_crop":      "Cultivo guardado: %s.",
		"saved_location":  "Ubicación guardada.",
		"saved_name":      "Gracias, %s.",
		"saved_supply":    "Guardado: %s, %s, cosecha %s.",
		"saved_storage":   "Almacenamiento guardado.",
		"saved_farm":      "Tamaño de la finca guardado: %s ha.",
		"price_none":      "Todavía no hay precio oficial para %s. Agregamos fuentes cada semana.",
		"weather_ok":      "Clima de los próximos días: %s. Sin alertas de helada, calor o lluvia fuerte.",
		"weather_signals": "Alerta del clima: %s",
		"weather_none":    "Comparta la ubicación de su finca para recibir alertas del clima.",
		"stopped":         "No recibirá más mensajes. Envíe START para volver.",
		"started":         "Bienvenido de nuevo.",
		"help":            "Envíe PRECIO para precios, CLIMA para el pronóstico, ESTADO para su avance, STOP para no recibir mensajes. O simplemente dígame qué cultiva y cuánto.",
		"voice":           "Los mensajes de voz llegarán pronto. Por ahora, escriba su mensaje.",
		"status":          "Paso %d de 3 (%s). Puntaje %d/100.",
		"not_understood":  "Perdón, no entendí.",
		"rung0":           "aún no registrado",
		"rung1":           "registrado",
		"rung2":           "proveedor",
		"rung3":           "vendedor verificado",
	},
	"pt": {
		"hello":           "Olá! Sou o assistente da FarmExc. Responda a algumas perguntas curtas e receba grátis preços das culturas e alertas do tempo para a sua propriedade.",
		"invited":         "Convidado por %s. Bem-vindo!",
		"invite_unknown":  "Não encontramos esse código de convite.",
		"code":            "Código FarmExc: %s. Válido por 10 minutos. Nunca o partilhe.",
		"enrolled":        "%s registou-o na FarmExc: preços das culturas e alertas do tempo grátis. Responda com a sua cultura principal para começar, ou STOP para sair.",
		"welcome":         "Bem-vindo à FarmExc! Preços e tempo grátis para a sua propriedade, e compradores para a sua colheita.",
		"ask_crop":        "Qual é a sua cultura principal? (ex. milho, batata, café)",
		"ask_location":    "Onde fica a sua propriedade? Partilhe a localização (WhatsApp: + e depois Localização), ou envie latitude, longitude, ex. -25.9692, 32.5732",
		"ask_name":        "Qual é o seu nome?",
		"ask_qty":         "Quanto %s espera colher? ex. 20 t, 500 kg ou 40 sacos",
		"ask_unit":        "Acrescente a unidade: t, kg ou sacos. ex. 20 t",
		"ask_month":       "Em que mês colhe %s? ex. março",
		"ask_storage":     "Como vai guardar depois da colheita? câmara fria, armazém, ou venda no campo",
		"ask_farm":        "Qual é o tamanho da sua propriedade, em hectares? (ou diga saltar)",
		"ask_vouch":       "Último passo para vender: peça à sua cooperativa ou associação de agricultores que o recomende na FarmExc com o seu código de agricultor %s. Ou peça uma verificação de identidade no site.",
		"verified":        "É um vendedor verificado (pontuação %d/100). Já pode pôr a sua colheita à venda na FarmExc.",
		"saved_crop":      "Cultura guardada: %s.",
		"saved_location":  "Localização guardada.",
		"saved_name":      "Obrigado, %s.",
		"saved_supply":    "Guardado: %s, %s, colheita %s.",
		"saved_storage":   "Armazenamento guardado.",
		"saved_farm":      "Tamanho da propriedade guardado: %s ha.",
		"price_none":      "Ainda não há preço oficial para %s. Acrescentamos fontes todas as semanas.",
		"weather_ok":      "Tempo nos próximos dias: %s. Sem alertas de geada, calor ou chuva forte.",
		"weather_signals": "Alerta do tempo: %s",
		"weather_none":    "Partilhe a localização da propriedade para receber alertas do tempo.",
		"stopped":         "Não receberá mais mensagens. Envie START para voltar.",
		"started":         "Bem-vindo de volta.",
		"help":            "Envie PRECO para preços, TEMPO para a previsão, ESTADO para o seu progresso, STOP para parar as mensagens. Ou diga-me simplesmente o que cultiva e quanto.",
		"voice":           "As mensagens de voz chegam em breve. Por agora, escreva a sua mensagem.",
		"status":          "Passo %d de 3 (%s). Pontuação %d/100.",
		"not_understood":  "Desculpe, não percebi.",
		"rung0":           "ainda não registado",
		"rung1":           "registado",
		"rung2":           "fornecedor",
		"rung3":           "vendedor verificado",
	},
	"ar": {
		"hello":           "مرحبًا! أنا مساعد FarmExc. أجب عن بضعة أسئلة قصيرة واحصل مجانًا على أسعار المحاصيل وتنبيهات الطقس لمزرعتك.",
		"invited":         "تمت دعوتك من %s. أهلًا بك!",
		"invite_unknown":  "لم نجد رمز الدعوة هذا.",
		"code":            "رمز FarmExc: %s. صالح لمدة 10 دقائق. لا تشاركه مع أحد.",
		"enrolled":        "سجّلك %s في FarmExc: أسعار المحاصيل وتنبيهات الطقس مجانًا. أرسل محصولك الرئيسي للبدء، أو STOP لإلغاء الاشتراك.",
		"welcome":         "أهلًا بك في FarmExc! أسعار وطقس مجانًا لمزرعتك، ومشترون لمحصولك.",
		"ask_crop":        "ما محصولك الرئيسي؟ (مثل القمح، البطاطس، التمور)",
		"ask_location":    "أين تقع مزرعتك؟ شارك موقعك (واتساب: + ثم الموقع)، أو أرسل خط العرض، خط الطول، مثل 30.0444, 31.2357",
		"ask_name":        "ما اسمك؟",
		"ask_qty":         "كم تتوقع أن تحصد من %s؟ مثل 20 طن، 500 كغ أو 40 كيس",
		"ask_unit":        "أضف الوحدة: طن، كغ أو أكياس. مثل 20 طن",
		"ask_month":       "في أي شهر تحصد %s؟ مثل مارس",
		"ask_storage":     "كيف ستخزنه بعد الحصاد؟ تبريد، مخزن، أو البيع من الحقل",
		"ask_farm":        "ما مساحة مزرعتك بالهكتار؟ (أو اكتب تخطي)",
		"ask_vouch":       "الخطوة الأخيرة للبيع: اطلب من تعاونيتك أو منظمة المزارعين أن تزكّيك في FarmExc برمز المزارع الخاص بك %s. أو اطلب التحقق من الهوية على الموقع.",
		"verified":        "أنت بائع موثّق (النقاط %d/100). يمكنك الآن عرض محصولك للبيع على FarmExc.",
		"saved_crop":      "تم حفظ المحصول: %s.",
		"saved_location":  "تم حفظ الموقع.",
		"saved_name":      "شكرًا، %s.",
		"saved_supply":    "تم الحفظ: %s، %s، الحصاد %s.",
		"saved_storage":   "تم حفظ طريقة التخزين.",
		"saved_farm":      "تم حفظ مساحة المزرعة: %s هكتار.",
		"price_none":      "لا يوجد سعر رسمي لـ %s بعد. نضيف مصادر كل أسبوع.",
		"weather_ok":      "الطقس في الأيام القادمة: %s. لا تنبيهات صقيع أو حر أو أمطار غزيرة.",
		"weather_signals": "تنبيه طقس: %s",
		"weather_none":    "شارك موقع مزرعتك لتصلك تنبيهات الطقس.",
		"stopped":         "لن تصلك رسائل بعد الآن. أرسل START للعودة.",
		"started":         "أهلًا بعودتك.",
		"help":            "أرسل سعر للأسعار، طقس للتوقعات، حالة لمعرفة تقدمك، STOP لإيقاف الرسائل. أو أخبرني فقط بما تزرع وكم.",
		"voice":           "الرسائل الصوتية قادمة قريبًا. اكتب رسالتك الآن من فضلك.",
		"status":          "الخطوة %d من 3 (%s). النقاط %d/100.",
		"not_understood":  "عذرًا، لم أفهم.",
		"rung0":           "لم ينضم بعد",
		"rung1":           "منضم",
		"rung2":           "مورّد",
		"rung3":           "بائع موثّق",
	},
}

// Month names in each language, January first.
var monthNames = map[string][]string{
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"sw": {"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti", "Septemba", "Oktoba", "Novemba", "Desemba"},
	"fr": {"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	"ar": {"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"},
	"es": {"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"},
	"pt": {"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"},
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

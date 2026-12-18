/**
 * The farmer's "how to join" guide and the invite message organisations forward to their farmers,
 * in every language the FarmExc assistant speaks (server: internal/onboard/i18n.go Langs).
 */

export type Lang = "en" | "sw" | "fr" | "he" | "ar" | "es" | "pt";

export interface Guide {
  lang: Lang;
  name: string; // the language's own name
  dir: "ltr" | "rtl";
  title: string;
  intro: string;
  steps: string[];
  note: string;
  /** The message an organisation forwards. {org}, {link} and {wa} are filled in. */
  invite: string;
  inviteWa: string; // the WhatsApp line, added when the WhatsApp link exists
}

export const GUIDES: Guide[] = [
  {
    lang: "en",
    name: "English",
    dir: "ltr",
    title: "How to join FarmExc",
    intro: "One minute, no password and no form. Free for farmers in the first year.",
    steps: [
      "Open the link from your co-op or farmer organisation, or go to farmexc.com/farmers. On WhatsApp, send JOIN and your organisation's code.",
      "Enter your mobile number with the country code and type the 6-digit code we send you. On WhatsApp no code is needed.",
      "Choose your main crop and share your farm's location. You get free official prices and weather alerts at once.",
      "Answer the assistant's short questions: your name, what you will harvest, how much and in which month.",
      "Ask your co-op to vouch for you with your farmer code, or ask for an identity check. Then you are a verified seller and can sell your harvest.",
    ],
    note: "Your phone number and the exact location of your farm are never shown publicly. Send STOP at any time to stop messages.",
    invite: "{org} invites you to FarmExc: free crop prices and weather alerts for your farm, and buyers for your harvest. Join in one minute: {link}",
    inviteWa: "Or on WhatsApp: {wa}",
  },
  {
    lang: "sw",
    name: "Kiswahili",
    dir: "ltr",
    title: "Jinsi ya kujiunga na FarmExc",
    intro: "Dakika moja, bila nenosiri na bila fomu. Bure kwa wakulima mwaka wa kwanza.",
    steps: [
      "Fungua kiungo kutoka kwa chama chako cha ushirika au shirika la wakulima, au nenda farmexc.com/farmers. Kwenye WhatsApp, tuma JOIN na namba ya shirika lako.",
      "Andika namba yako ya simu pamoja na msimbo wa nchi, kisha andika namba ya tarakimu 6 tutakayokutumia. Kwenye WhatsApp hakuna haja ya namba hiyo.",
      "Chagua zao lako kuu na utume mahali shamba lako lilipo. Utapata bei rasmi na tahadhari za hali ya hewa bure mara moja.",
      "Jibu maswali mafupi ya msaidizi: jina lako, utakachovuna, kiasi gani na mwezi gani.",
      "Omba chama chako cha ushirika kikuthibitishe kwa namba yako ya mkulima, au omba ukaguzi wa utambulisho. Kisha utakuwa muuzaji aliyethibitishwa na unaweza kuuza mavuno yako.",
    ],
    note: "Namba yako ya simu na mahali hasa shamba lako lilipo havionyeshwi hadharani. Tuma STOP wakati wowote kusimamisha ujumbe.",
    invite: "{org} inakualika FarmExc: bei za mazao na tahadhari za hali ya hewa bure kwa shamba lako, na wanunuzi wa mavuno yako. Jiunge kwa dakika moja: {link}",
    inviteWa: "Au kwenye WhatsApp: {wa}",
  },
  {
    lang: "fr",
    name: "Français",
    dir: "ltr",
    title: "Comment rejoindre FarmExc",
    intro: "Une minute, sans mot de passe et sans formulaire. Gratuit pour les agriculteurs la première année.",
    steps: [
      "Ouvrez le lien envoyé par votre coopérative ou organisation paysanne, ou allez sur farmexc.com/farmers. Sur WhatsApp, envoyez JOIN et le code de votre organisation.",
      "Saisissez votre numéro de mobile avec l'indicatif du pays, puis le code à 6 chiffres que nous vous envoyons. Sur WhatsApp, aucun code n'est nécessaire.",
      "Choisissez votre culture principale et partagez la position de votre exploitation. Vous recevez aussitôt les prix officiels et les alertes météo, gratuitement.",
      "Répondez aux courtes questions de l'assistant : votre nom, ce que vous allez récolter, combien et en quel mois.",
      "Demandez à votre coopérative de se porter garante de vous avec votre code agriculteur, ou demandez une vérification d'identité. Vous devenez alors vendeur vérifié et pouvez vendre votre récolte.",
    ],
    note: "Votre numéro de téléphone et la position exacte de votre exploitation ne sont jamais rendus publics. Envoyez STOP à tout moment pour arrêter les messages.",
    invite: "{org} vous invite sur FarmExc : prix des cultures et alertes météo gratuits pour votre exploitation, et des acheteurs pour votre récolte. Inscription en une minute : {link}",
    inviteWa: "Ou sur WhatsApp : {wa}",
  },
  {
    lang: "ar",
    name: "العربية",
    dir: "rtl",
    title: "كيف تنضم إلى FarmExc",
    intro: "دقيقة واحدة، بلا كلمة مرور وبلا استمارة. مجانًا للمزارعين في السنة الأولى.",
    steps: [
      "افتح الرابط الذي أرسلته تعاونيتك أو منظمة المزارعين، أو اذهب إلى farmexc.com/farmers. على واتساب، أرسل JOIN ورمز منظمتك.",
      "أدخل رقم هاتفك المحمول مع رمز الدولة، ثم اكتب الرمز المكوّن من 6 أرقام الذي نرسله إليك. على واتساب لا حاجة إلى رمز.",
      "اختر محصولك الرئيسي وشارك موقع مزرعتك. تحصل فورًا وبالمجان على الأسعار الرسمية وتنبيهات الطقس.",
      "أجب عن أسئلة المساعد القصيرة: اسمك، وماذا ستحصد، وكم، وفي أي شهر.",
      "اطلب من تعاونيتك أن تزكّيك برمز المزارع الخاص بك، أو اطلب التحقق من الهوية. عندها تصبح بائعًا موثّقًا ويمكنك بيع محصولك.",
    ],
    note: "لا يُعرض رقم هاتفك ولا الموقع الدقيق لمزرعتك للعامة أبدًا. أرسل STOP في أي وقت لإيقاف الرسائل.",
    invite: "تدعوك {org} إلى FarmExc: أسعار المحاصيل وتنبيهات الطقس مجانًا لمزرعتك، ومشترون لمحصولك. انضم في دقيقة واحدة: {link}",
    inviteWa: "أو عبر واتساب: {wa}",
  },
  {
    lang: "es",
    name: "Español",
    dir: "ltr",
    title: "Cómo unirse a FarmExc",
    intro: "Un minuto, sin contraseña y sin formulario. Gratis para productores el primer año.",
    steps: [
      "Abra el enlace de su cooperativa u organización de productores, o vaya a farmexc.com/farmers. En WhatsApp, envíe JOIN y el código de su organización.",
      "Escriba su número de celular con el código del país y el código de 6 dígitos que le enviamos. En WhatsApp no hace falta código.",
      "Elija su cultivo principal y comparta la ubicación de su finca. Recibe al instante, gratis, precios oficiales y alertas del clima.",
      "Responda las preguntas cortas del asistente: su nombre, qué va a cosechar, cuánto y en qué mes.",
      "Pida a su cooperativa que lo avale con su código de productor, o pida una verificación de identidad. Así se convierte en vendedor verificado y puede vender su cosecha.",
    ],
    note: "Su número de teléfono y la ubicación exacta de su finca nunca se muestran públicamente. Envíe STOP en cualquier momento para dejar de recibir mensajes.",
    invite: "{org} lo invita a FarmExc: precios de cultivos y alertas del clima gratis para su finca, y compradores para su cosecha. Únase en un minuto: {link}",
    inviteWa: "O por WhatsApp: {wa}",
  },
  {
    lang: "pt",
    name: "Português",
    dir: "ltr",
    title: "Como aderir à FarmExc",
    intro: "Um minuto, sem palavra-passe e sem formulário. Grátis para agricultores no primeiro ano.",
    steps: [
      "Abra a ligação enviada pela sua cooperativa ou associação de agricultores, ou vá a farmexc.com/farmers. No WhatsApp, envie JOIN e o código da sua organização.",
      "Escreva o seu número de telemóvel com o indicativo do país e o código de 6 dígitos que lhe enviamos. No WhatsApp não é preciso código.",
      "Escolha a sua cultura principal e partilhe a localização da sua propriedade. Recebe logo, grátis, preços oficiais e alertas do tempo.",
      "Responda às perguntas curtas do assistente: o seu nome, o que vai colher, quanto e em que mês.",
      "Peça à sua cooperativa que o recomende com o seu código de agricultor, ou peça uma verificação de identidade. Passa a ser vendedor verificado e pode vender a sua colheita.",
    ],
    note: "O seu número de telefone e a localização exata da sua propriedade nunca são mostrados publicamente. Envie STOP a qualquer momento para parar as mensagens.",
    invite: "{org} convida-o para a FarmExc: preços das culturas e alertas do tempo grátis para a sua propriedade, e compradores para a sua colheita. Adira num minuto: {link}",
    inviteWa: "Ou pelo WhatsApp: {wa}",
  },
  {
    lang: "he",
    name: "עברית",
    dir: "rtl",
    title: "איך מצטרפים ל-FarmExc",
    intro: "דקה אחת, בלי סיסמה ובלי טופס. חינם לחקלאים בשנה הראשונה.",
    steps: [
      "פותחים את הלינק מהקואופרטיב או מארגון החקלאים, או נכנסים ל-farmexc.com/farmers. בוואטסאפ שולחים JOIN ואת קוד הארגון.",
      "מקלידים את מספר הנייד עם קידומת המדינה, ואת הקוד בן 6 הספרות שנשלח אליכם. בוואטסאפ לא צריך קוד.",
      "בוחרים את הגידול העיקרי ומשתפים את מיקום החווה. מיד מקבלים בחינם מחירים רשמיים והתרעות מזג אוויר.",
      "עונים על השאלות הקצרות של העוזר: שם, מה תקטפו, כמה ובאיזה חודש.",
      "מבקשים מהקואופרטיב לערוב לכם עם קוד החקלאי שלכם, או מבקשים בדיקת זהות. אז אתם מוכרים מאומתים ויכולים למכור את היבול.",
    ],
    note: "מספר הטלפון והמיקום המדויק של החווה לא מוצגים לציבור אף פעם. שלחו STOP בכל רגע כדי להפסיק הודעות.",
    invite: "{org} מזמין אתכם ל-FarmExc: מחירי גידולים והתרעות מזג אוויר בחינם לחווה שלכם, וקונים ליבול. מצטרפים בדקה: {link}",
    inviteWa: "או בוואטסאפ: {wa}",
  },
];

/** The invite message for an organisation in one language. */
export function inviteMessage(g: Guide, org: string, link: string, wa?: string): string {
  const main = g.invite.replace("{org}", org).replace("{link}", link);
  return wa ? `${main}\n${g.inviteWa.replace("{wa}", wa)}` : main;
}

package words

import (
	"fmt"

	"github.com/kiff/cloud/contract"
)

// A call that asks every call for what its answer hands out, or for a value
// it carries out, held with the line that says which: a read whose answer
// holds a link or a key that opens without signing in (a charge read's
// receipt link), or a browser call that sends a value from the owner's records
// to a site. As a held reason each starts with a capital, as EachCallAsks
// does, and names no tool. Kept apart from Cards, whose lines a language must
// have whole: a language adds its line here, and one without it says
// EachCallAsks, never English and never that the call moves money.
var handsOutRead = map[*Words]string{
	&en: "This only reads, but its answer holds a link or a key that opens without signing in, so check what it reads before you approve it",
	&de: "Damit wird nur gelesen, aber die Antwort enthält einen Link oder Schlüssel, der sich ohne Anmeldung öffnen lässt; prüfe also, was gelesen wird, bevor du es genehmigst",
	&es: "Esto solo lee, pero su respuesta contiene un enlace o una clave que se abre sin iniciar sesión, así que comprueba qué lee antes de aprobarlo",
	&fr: "Ceci ne fait que lire, mais sa réponse contient un lien ou une clé qui s'ouvre sans connexion, alors vérifiez ce qu'il lit avant de l'approuver",
	&it: "Questo legge soltanto, ma la sua risposta contiene un link o una chiave che si apre senza accedere, quindi controlla cosa legge prima di approvarlo",
	&nl: "Dit leest alleen, maar het antwoord bevat een link of sleutel die zonder inloggen opent, dus controleer wat het leest voordat je het goedkeurt",
	&pl: "To tylko odczytuje, ale odpowiedź zawiera link lub klucz, który otwiera się bez logowania, więc sprawdź, co odczytuje, zanim to zatwierdzisz",
	&pt: "Isto apenas lê, mas a resposta contém um link ou uma chave que abre sem iniciar sessão, por isso verifique o que lê antes de o aprovar",
}

// handOver is the line for a read connected to hand its links over: the yes to
// it is what lets them through, so it says who gets them.
var handOver = map[*Words]string{
	&en: "This gives your agent the links and codes in what it reads, and whoever has one can use it, so check what it reads before you approve it",
	&de: "Damit bekommt dein Agent die Links und Codes aus dem, was er liest, und wer einen hat, kann ihn benutzen; prüfe also, was gelesen wird, bevor du es genehmigst",
	&es: "Esto le da a tu agente los enlaces y códigos de lo que lee, y quien tenga uno puede usarlo, así que comprueba qué lee antes de aprobarlo",
	&fr: "Ceci donne à votre agent les liens et les codes de ce qu'il lit, et quiconque en a un peut s'en servir, alors vérifiez ce qu'il lit avant de l'approuver",
	&it: "Questo dà al tuo agente i link e i codici di ciò che legge, e chi ne ha uno può usarlo, quindi controlla cosa legge prima di approvarlo",
	&nl: "Dit geeft je agent de links en codes in wat hij leest, en wie er een heeft kan die gebruiken, dus controleer wat hij leest voordat je het goedkeurt",
	&pl: "To przekazuje Twojemu agentowi linki i kody z tego, co odczytuje, a każdy, kto je ma, może ich użyć, więc sprawdź, co odczytuje, zanim to zatwierdzisz",
	&pt: "Isto dá ao seu agente os links e os códigos do que lê, e quem tiver um pode usá-lo, por isso verifique o que lê antes de o aprovar",
}

var recordsOut = map[*Words]string{
	&en: "This sends a value from your records to a site, so check what it sends before you approve it",
	&de: "Damit wird ein Wert aus deinen Unterlagen an eine Website gesendet; prüfe also, was gesendet wird, bevor du es genehmigst",
	&es: "Esto envía un dato de tus registros a un sitio, así que comprueba qué envía antes de aprobarlo",
	&fr: "Ceci envoie une valeur de vos dossiers à un site, alors vérifiez ce qu'il envoie avant de l'approuver",
	&it: "Questo invia un dato dei tuoi archivi a un sito, quindi controlla cosa invia prima di approvarlo",
	&nl: "Dit stuurt een gegeven uit je administratie naar een site, dus controleer wat het verstuurt voordat je het goedkeurt",
	&pl: "To wysyła wartość z Twoich danych do witryny, więc sprawdź, co wysyła, zanim to zatwierdzisz",
	&pt: "Isto envia um dado dos seus registos para um site, por isso verifique o que envia antes de o aprovar",
}

// HeldHandsOutRead is w's line for a held read whose answer hands out access,
// or "" when w has none yet.
func (w *Words) HeldHandsOutRead() string {
	return heldLine(handsOutRead, handsOutReadVariant, w)
}

// HeldHandOver is w's line for a held read that hands its links over, or ""
// when w has none yet.
func (w *Words) HeldHandOver() string {
	return heldLine(handOver, handOverVariant, w)
}

// HeldRecordsOut is w's line for a held call carrying a value from the
// owner's records to a site, or "" when w has none yet.
func (w *Words) HeldRecordsOut() string {
	return heldLine(recordsOut, recordsOutVariant, w)
}

// recordsOut naming what's sent and the site: one value, two, or the first and how many others, which is 2 or more. Each is a
// sentence of its own, since no language's "and 1 more" is right in all. A language has the three or none, and one without them
// keeps recordsOut.
var (
	recordsOutOne = map[*Words]string{
		&en: "This sends \"%s\" to %s, so check it before you approve it",
		&de: "Damit wird „%s“ an %s gesendet; prüfe es also, bevor du es genehmigst",
		&es: "Esto envía «%s» a %s, así que compruébalo antes de aprobarlo",
		&fr: "Ceci envoie « %s » à %s, alors vérifiez-le avant de l'approuver",
		&it: "Questo invia «%s» a %s, quindi controllalo prima di approvarlo",
		&nl: "Dit stuurt “%s” naar %s, dus controleer het voordat je het goedkeurt",
		&pl: "To wysyła „%s” do %s, więc sprawdź to, zanim to zatwierdzisz",
		&pt: "Isto envia «%s» para %s, por isso verifique-o antes de o aprovar",
	}
	recordsOutTwo = map[*Words]string{
		&en: "This sends \"%s\" and \"%s\" to %s, so check them before you approve it",
		&de: "Damit werden „%s“ und „%s“ an %s gesendet; prüfe sie also, bevor du es genehmigst",
		&es: "Esto envía «%s» y «%s» a %s, así que compruébalos antes de aprobarlo",
		&fr: "Ceci envoie « %s » et « %s » à %s, alors vérifiez-les avant de l'approuver",
		&it: "Questo invia «%s» e «%s» a %s, quindi controllali prima di approvarlo",
		&nl: "Dit stuurt “%s” en “%s” naar %s, dus controleer ze voordat je het goedkeurt",
		&pl: "To wysyła „%s” i „%s” do %s, więc sprawdź je, zanim to zatwierdzisz",
		&pt: "Isto envia «%s» e «%s» para %s, por isso verifique-os antes de o aprovar",
	}
	recordsOutMany = map[*Words]string{
		&en: "This sends \"%s\" and %d more to %s, so check them before you approve it",
		&de: "Damit werden „%s“ und %d weitere an %s gesendet; prüfe sie also, bevor du es genehmigst",
		&es: "Esto envía «%s» y %d más a %s, así que compruébalos antes de aprobarlo",
		&fr: "Ceci envoie « %s » et %d autres à %s, alors vérifiez-les avant de l'approuver",
		&it: "Questo invia «%s» e altri %d a %s, quindi controllali prima di approvarlo",
		&nl: "Dit stuurt “%s” en nog %d naar %s, dus controleer ze voordat je het goedkeurt",
		&pl: "To wysyła „%s” i jeszcze %d do %s, więc sprawdź je, zanim to zatwierdzisz",
		&pt: "Isto envia «%s» e mais %d para %s, por isso verifique-os antes de o aprovar",
	}
	recordsOutOneVariant = map[Lang]string{
		"pt-BR": "Isso envia \"%s\" para %s, então confira antes de aprovar",
		"ar":    "يرسل هذا «%s» إلى %s، لذا تحقق منه قبل أن توافق عليه",
		"az":    "Bu, “%s” dəyərini %s saytına göndərir, ona görə də təsdiqləməzdən əvvəl onu yoxlayın",
		"bg":    "Това изпраща „%s“ до %s, затова го проверете, преди да одобрите",
		"bn":    "এটি “%s” পাঠায় %s-এ, তাই অনুমোদনের আগে এটি দেখে নিন",
		"ca":    "Això envia «%s» a %s, així que comprova-ho abans d'aprovar-ho",
		"cs":    "Tímto se odešle „%s“ na %s, proto to před schválením zkontrolujte",
		"dv":    "މިއިން “%s” ފޮނުވާނީ %s އަށް، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން އެ ބައްލަވާ",
		"dz":    "འདི་གིས་ “%s” འདི་ %s ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ བལྟ།",
		"el":    "Αυτό στέλνει «%s» στο %s, οπότε ελέγξτε το πριν το εγκρίνετε",
		"et":    "See saadab „%s“ saidile %s, nii et kontrolli seda enne kinnitamist",
		"he":    "זה שולח את \"%s\" אל %s, לכן כדאי לבדוק לפני שמאשרים",
		"hi":    "यह “%s” को %s पर भेजता है, इसलिए मंज़ूरी देने से पहले इसे जाँच लें",
		"hr":    "Ovime se „%s” šalje na %s, zato to provjerite prije odobrenja",
		"hu":    "Ez elküldi ezt: „%s” ide: %s, ezért jóváhagyás előtt nézd meg",
		"hy":    "Սա ուղարկում է «%s» %s կայքին, ուստի ստուգեք այն հաստատելուց առաջ",
		"id":    "Ini mengirim “%s” ke %s, jadi periksa dulu sebelum Anda menyetujuinya",
		"ja":    "これは「%s」を%sに送信します。承認する前に確認してください",
		"ka":    "ეს „%s“-ს აგზავნის %s-ზე, ამიტომ დამტკიცებამდე შეამოწმეთ",
		"km":    "សកម្មភាពនេះផ្ញើ “%s” ទៅ %s ដូច្នេះសូមពិនិត្យវាមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 “%s”을(를) %s(으)로 보내므로 승인하기 전에 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງ “%s” ໄປຫາ %s ສະນັ້ນກວດເບິ່ງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia „%s“ į %s, todėl prieš patvirtindami tai patikrinkite",
		"lv":    "Tas nosūta “%s” uz %s, tāpēc pirms apstiprināšanas to pārbaudi",
		"mk":    "Ова испраќа „%s“ до %s, затоа проверете го пред да одобрите",
		"mn":    "Энэ нь “%s”-г %s руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө шалгаарай",
		"ne":    "यसले “%s” %s मा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
		"ro":    "Aceasta trimite „%s” către %s, așa că verificați înainte să aprobați",
		"si":    "මෙය “%s” %s වෙත යවයි, එබැවින් අනුමත කිරීමට පෙර එය පරීක්ෂා කරන්න",
		"sk":    "Týmto sa odošle „%s“ na %s, preto to pred schválením skontrolujte",
		"sl":    "To pošlje „%s“ na %s, zato to preverite, preden odobrite",
		"sq":    "Kjo dërgon “%s” te %s, ndaj kontrollojeni para se ta miratoni",
		"sr":    "Ovim se „%s“ šalje na %s, zato to proverite pre odobrenja",
		"ta":    "இது “%s”-ஐ %s-க்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
		"tg":    "Ин «%s»-ро ба %s мефиристад, пас пеш аз тасдиқ онро санҷед",
		"th":    "การนี้ส่ง “%s” ไปที่ %s จึงควรตรวจสอบก่อนอนุมัติ",
		"tk":    "Bu “%s” bahasyny %s saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
		"tr":    "Bu, “%s” değerini %s sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
		"ur":    "یہ “%s” کو %s پر بھیجتا ہے، اس لیے منظوری سے پہلے اسے جانچ لیں",
		"vi":    "Thao tác này gửi “%s” đến %s, vì vậy hãy kiểm tra trước khi phê duyệt",
		"zh":    "這會將「%s」傳送到 %s，請在核准前先確認",
	}
	recordsOutTwoVariant = map[Lang]string{
		"pt-BR": "Isso envia \"%s\" e \"%s\" para %s, então confira antes de aprovar",
		"ar":    "يرسل هذا «%s» و«%s» إلى %s، لذا تحقق منهما قبل أن توافق عليه",
		"az":    "Bu, “%s” və “%s” dəyərlərini %s saytına göndərir, ona görə də təsdiqləməzdən əvvəl onları yoxlayın",
		"bg":    "Това изпраща „%s“ и „%s“ до %s, затова ги проверете, преди да одобрите",
		"bn":    "এটি “%s” ও “%s” পাঠায় %s-এ, তাই অনুমোদনের আগে সেগুলো দেখে নিন",
		"ca":    "Això envia «%s» i «%s» a %s, així que comprova-ho abans d'aprovar-ho",
		"cs":    "Tímto se odešle „%s“ a „%s“ na %s, proto je před schválením zkontrolujte",
		"dv":    "މިއިން “%s” އާއި “%s” ފޮނުވާނީ %s އަށް، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން އެ ބައްލަވާ",
		"dz":    "འདི་གིས་ “%s” དང་ “%s” འདི་ %s ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ བལྟ།",
		"el":    "Αυτό στέλνει «%s» και «%s» στο %s, οπότε ελέγξτε τα πριν το εγκρίνετε",
		"et":    "See saadab „%s“ ja „%s“ saidile %s, nii et kontrolli neid enne kinnitamist",
		"he":    "זה שולח את \"%s\" ואת \"%s\" אל %s, לכן כדאי לבדוק לפני שמאשרים",
		"hi":    "यह “%s” और “%s” को %s पर भेजता है, इसलिए मंज़ूरी देने से पहले इन्हें जाँच लें",
		"hr":    "Ovime se „%s” i „%s” šalju na %s, zato ih provjerite prije odobrenja",
		"hu":    "Ez elküldi ezeket: „%s” és „%s” ide: %s, ezért jóváhagyás előtt nézd meg őket",
		"hy":    "Սա ուղարկում է «%s» և «%s» %s կայքին, ուստի ստուգեք դրանք հաստատելուց առաջ",
		"id":    "Ini mengirim “%s” dan “%s” ke %s, jadi periksa dulu sebelum Anda menyetujuinya",
		"ja":    "これは「%s」と「%s」を%sに送信します。承認する前に確認してください",
		"ka":    "ეს „%s“-ს და „%s“-ს აგზავნის %s-ზე, ამიტომ დამტკიცებამდე შეამოწმეთ",
		"km":    "សកម្មភាពនេះផ្ញើ “%s” និង “%s” ទៅ %s ដូច្នេះសូមពិនិត្យវាមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 “%s”와(과) “%s”을(를) %s(으)로 보내므로 승인하기 전에 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງ “%s” ແລະ “%s” ໄປຫາ %s ສະນັ້ນກວດເບິ່ງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia „%s“ ir „%s“ į %s, todėl prieš patvirtindami juos patikrinkite",
		"lv":    "Tas nosūta “%s” un “%s” uz %s, tāpēc pirms apstiprināšanas tos pārbaudi",
		"mk":    "Ова испраќа „%s“ и „%s“ до %s, затоа проверете ги пред да одобрите",
		"mn":    "Энэ нь “%s” болон “%s”-г %s руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө шалгаарай",
		"ne":    "यसले “%s” र “%s” %s मा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
		"ro":    "Aceasta trimite „%s” și „%s” către %s, așa că verificați-le înainte să aprobați",
		"si":    "මෙය “%s” සහ “%s” %s වෙත යවයි, එබැවින් අනුමත කිරීමට පෙර ඒවා පරීක්ෂා කරන්න",
		"sk":    "Týmto sa odošle „%s“ a „%s“ na %s, preto ich pred schválením skontrolujte",
		"sl":    "To pošlje „%s“ in „%s“ na %s, zato ju preverite, preden odobrite",
		"sq":    "Kjo dërgon “%s” dhe “%s” te %s, ndaj kontrollojini para se ta miratoni",
		"sr":    "Ovim se „%s“ i „%s“ šalju na %s, zato ih proverite pre odobrenja",
		"ta":    "இது “%s”, “%s” ஆகியவற்றை %s-க்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
		"tg":    "Ин «%s» ва «%s»-ро ба %s мефиристад, пас пеш аз тасдиқ онҳоро санҷед",
		"th":    "การนี้ส่ง “%s” และ “%s” ไปที่ %s จึงควรตรวจสอบก่อนอนุมัติ",
		"tk":    "Bu “%s” we “%s” bahalaryny %s saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
		"tr":    "Bu, “%s” ve “%s” değerlerini %s sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
		"ur":    "یہ “%s” اور “%s” کو %s پر بھیجتا ہے، اس لیے منظوری سے پہلے انہیں جانچ لیں",
		"vi":    "Thao tác này gửi “%s” và “%s” đến %s, vì vậy hãy kiểm tra trước khi phê duyệt",
		"zh":    "這會將「%s」和「%s」傳送到 %s，請在核准前先確認",
	}
	recordsOutManyVariant = map[Lang]string{
		"pt-BR": "Isso envia \"%s\" e mais %d para %s, então confira antes de aprovar",
		"ar":    "يرسل هذا «%s» و%d غيرها إلى %s، لذا تحقق منها قبل أن توافق عليه",
		"az":    "Bu, “%s” və daha %d dəyəri %s saytına göndərir, ona görə də təsdiqləməzdən əvvəl onları yoxlayın",
		"bg":    "Това изпраща „%s“ и още %d до %s, затова ги проверете, преди да одобрите",
		"bn":    "এটি “%s” এবং আরও %dটি পাঠায় %s-এ, তাই অনুমোদনের আগে সেগুলো দেখে নিন",
		"ca":    "Això envia «%s» i %d més a %s, així que comprova-ho abans d'aprovar-ho",
		"cs":    "Tímto se odešle „%s“ a další (%d) na %s, proto je před schválením zkontrolujte",
		"dv":    "މިއިން “%s” އާއި އިތުރު %d ފޮނުވާނީ %s އަށް، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން އެ ބައްލަވާ",
		"dz":    "འདི་གིས་ “%s” དང་ ལེ་ཤ་ %d འདི་ %s ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ བལྟ།",
		"el":    "Αυτό στέλνει «%s» και %d ακόμη στο %s, οπότε ελέγξτε τα πριν το εγκρίνετε",
		"et":    "See saadab „%s“ ja veel %d saidile %s, nii et kontrolli neid enne kinnitamist",
		"he":    "זה שולח את \"%s\" ועוד %d אל %s, לכן כדאי לבדוק לפני שמאשרים",
		"hi":    "यह “%s” और %d अन्य को %s पर भेजता है, इसलिए मंज़ूरी देने से पहले इन्हें जाँच लें",
		"hr":    "Ovime se „%s” i još %d šalju na %s, zato ih provjerite prije odobrenja",
		"hu":    "Ez elküldi ezeket: „%s” és még %d ide: %s, ezért jóváhagyás előtt nézd meg őket",
		"hy":    "Սա ուղարկում է «%s» և ևս %d %s կայքին, ուստի ստուգեք դրանք հաստատելուց առաջ",
		"id":    "Ini mengirim “%s” dan %d lainnya ke %s, jadi periksa dulu sebelum Anda menyetujuinya",
		"ja":    "これは「%s」とほか%d件を%sに送信します。承認する前に確認してください",
		"ka":    "ეს „%s“-ს და კიდევ %d-ს აგზავნის %s-ზე, ამიტომ დამტკიცებამდე შეამოწმეთ",
		"km":    "សកម្មភាពនេះផ្ញើ “%s” និង %d ទៀតទៅ %s ដូច្នេះសូមពិនិត្យវាមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 “%s” 외 %d개를 %s(으)로 보내므로 승인하기 전에 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງ “%s” ແລະ ອີກ %d ໄປຫາ %s ສະນັ້ນກວດເບິ່ງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia „%s“ ir dar %d į %s, todėl prieš patvirtindami juos patikrinkite",
		"lv":    "Tas nosūta “%s” un vēl %d uz %s, tāpēc pirms apstiprināšanas tos pārbaudi",
		"mk":    "Ова испраќа „%s“ и уште %d до %s, затоа проверете ги пред да одобрите",
		"mn":    "Энэ нь “%s” болон өөр %d-г %s руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө шалгаарай",
		"ne":    "यसले “%s” र थप %d %s मा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
		"ro":    "Aceasta trimite „%s” și încă %d către %s, așa că verificați-le înainte să aprobați",
		"si":    "මෙය “%s” සහ තවත් %d %s වෙත යවයි, එබැවින් අනුමත කිරීමට පෙර ඒවා පරීක්ෂා කරන්න",
		"sk":    "Týmto sa odošle „%s“ a ďalšie (%d) na %s, preto ich pred schválením skontrolujte",
		"sl":    "To pošlje „%s“ in še %d na %s, zato jih preverite, preden odobrite",
		"sq":    "Kjo dërgon “%s” dhe %d të tjera te %s, ndaj kontrollojini para se ta miratoni",
		"sr":    "Ovim se „%s“ i još %d šalju na %s, zato ih proverite pre odobrenja",
		"ta":    "இது “%s” மற்றும் மேலும் %d-ஐ %s-க்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
		"tg":    "Ин «%s» ва боз %d-ро ба %s мефиристад, пас пеш аз тасдиқ онҳоро санҷед",
		"th":    "การนี้ส่ง “%s” และอีก %d รายการไปที่ %s จึงควรตรวจสอบก่อนอนุมัติ",
		"tk":    "Bu “%s” we ýene %d bahany %s saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
		"tr":    "Bu, “%s” ve %d değer daha %s sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
		"ur":    "یہ “%s” اور مزید %d کو %s پر بھیجتا ہے، اس لیے منظوری سے پہلے انہیں جانچ لیں",
		"vi":    "Thao tác này gửi “%s” và %d mục khác đến %s, vì vậy hãy kiểm tra trước khi phê duyệt",
		"zh":    "這會將「%s」及另外 %d 項傳送到 %s，請在核准前先確認",
	}
)

// HeldSends is w's line for a held call that sends values, each as it's shown, to site, or "" when w has none yet.
func (w *Words) HeldSends(values []string, site string) string {
	one, two, many := heldLine(recordsOutOne, recordsOutOneVariant, w), heldLine(recordsOutTwo, recordsOutTwoVariant, w), heldLine(recordsOutMany, recordsOutManyVariant, w)
	if one == "" || two == "" || many == "" {
		return ""
	}
	switch len(values) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf(one, values[0], site)
	case 2:
		return fmt.Sprintf(two, values[0], values[1], site)
	}
	return fmt.Sprintf(many, values[0], len(values)-1, site)
}

// learnedSince says what a tool does, by its class, where KIFF has learned it after the Card was signed. A language with no such line
// keeps EachCallAsks.
var learnedSince = map[string]map[*Words]string{
	contract.ClassMoney: {
		&en: "This moves money. KIFF learned this after the Card was signed, so it asks you each time",
		&de: "Damit wird Geld bewegt. KIFF hat das erst nach der Unterzeichnung der Card erfahren, deshalb fragt es dich jedes Mal",
		&es: "Esto mueve dinero. KIFF lo supo después de que se firmara la Card, así que te pregunta cada vez",
		&fr: "Ceci déplace de l'argent. KIFF l'a appris après la signature de la Card, alors il vous demande à chaque fois",
		&it: "Questo sposta denaro. KIFF l'ha saputo dopo la firma della Card, quindi ti chiede ogni volta",
		&nl: "Dit verplaatst geld. KIFF weet dit pas sinds de Card is ondertekend, dus vraagt het je elke keer",
		&pl: "To przesyła pieniądze. KIFF dowiedział się o tym po podpisaniu Card, więc pyta Cię za każdym razem",
		&pt: "Isto movimenta dinheiro. O KIFF soube disto depois de a Card ter sido assinada, por isso pergunta-lhe sempre",
	},
	contract.ClassDelete: {
		&en: "This deletes something. KIFF learned this after the Card was signed, so it asks you each time",
		&de: "Damit wird etwas gelöscht. KIFF hat das erst nach der Unterzeichnung der Card erfahren, deshalb fragt es dich jedes Mal",
		&es: "Esto borra algo. KIFF lo supo después de que se firmara la Card, así que te pregunta cada vez",
		&fr: "Ceci supprime quelque chose. KIFF l'a appris après la signature de la Card, alors il vous demande à chaque fois",
		&it: "Questo elimina qualcosa. KIFF l'ha saputo dopo la firma della Card, quindi ti chiede ogni volta",
		&nl: "Dit verwijdert iets. KIFF weet dit pas sinds de Card is ondertekend, dus vraagt het je elke keer",
		&pl: "To coś usuwa. KIFF dowiedział się o tym po podpisaniu Card, więc pyta Cię za każdym razem",
		&pt: "Isto apaga algo. O KIFF soube disto depois de a Card ter sido assinada, por isso pergunta-lhe sempre",
	},
	contract.ClassIrreversible: {
		&en: "This can't be undone. KIFF learned this after the Card was signed, so it asks you each time",
		&de: "Das lässt sich nicht rückgängig machen. KIFF hat das erst nach der Unterzeichnung der Card erfahren, deshalb fragt es dich jedes Mal",
		&es: "Esto no se puede deshacer. KIFF lo supo después de que se firmara la Card, así que te pregunta cada vez",
		&fr: "Ceci est irréversible. KIFF l'a appris après la signature de la Card, alors il vous demande à chaque fois",
		&it: "Questo non si può annullare. KIFF l'ha saputo dopo la firma della Card, quindi ti chiede ogni volta",
		&nl: "Dit kan niet ongedaan worden gemaakt. KIFF weet dit pas sinds de Card is ondertekend, dus vraagt het je elke keer",
		&pl: "Tego nie da się cofnąć. KIFF dowiedział się o tym po podpisaniu Card, więc pyta Cię za każdym razem",
		&pt: "Isto não pode ser desfeito. O KIFF soube disto depois de a Card ter sido assinada, por isso pergunta-lhe sempre",
	},
}

// learnedSinceVariant is the same line in a regional variant's own words, and in the languages beyond the eight.
var learnedSinceVariant = map[string]map[Lang]string{
	contract.ClassMoney: {
		"pt-BR": "Isso movimenta dinheiro. O KIFF soube disso depois que a Card foi assinada, então pergunta a você toda vez",
		"ar":    "هذا ينقل أموالًا. عرف KIFF ذلك بعد توقيع الـ Card، لذا يسألك في كل مرة",
		"az":    "Bu, pul köçürür. KIFF bunu Card imzalandıqdan sonra öyrənib, ona görə də hər dəfə sizdən soruşur",
		"bg":    "Това прехвърля пари. KIFF научи това след подписването на Card, затова ви пита всеки път",
		"bn":    "এটি টাকা সরায়। Card সই হওয়ার পরে KIFF এটা জেনেছে, তাই প্রতিবার আপনাকে জিজ্ঞেস করে",
		"ca":    "Això mou diners. KIFF ho ha sabut després que se signés la Card, així que et pregunta cada vegada",
		"cs":    "Tímto se přesouvají peníze. KIFF to zjistil až po podepsání Card, proto se vás ptá pokaždé",
		"dv":    "މިއިން ފައިސާ ބަދަލުކުރެވޭ. Card ސޮއިކުރުމަށްފަހުގައި KIFF އަށް މިކަން އެނގުނީ، އެހެންކަމުން ކޮންމެ ފަހަރަކު ތިޔަބައިމީހާއާ ސުވާލުކުރޭ",
		"dz":    "འདི་གིས་ དངུལ་སྤོ་འོང་། Card ལུ་མིང་རྟགས་བཀོད་ཞིནམ་ལས་ KIFF གིས་ འདི་ཤེས་ཅི། དེ་འབདཝ་ལས་ ཚར་རེ་རེ་ལུ་ ཁྱེད་ལུ་དྲིཝ་ཨིན",
		"el":    "Αυτό μετακινεί χρήματα. Το KIFF το έμαθε μετά την υπογραφή της Card, οπότε σας ρωτά κάθε φορά",
		"et":    "See liigutab raha. KIFF sai sellest teada alles pärast Cardi allkirjastamist, seega küsib ta sinult iga kord",
		"he":    "זה מעביר כסף. KIFF למד זאת אחרי שה-Card נחתם, ולכן הוא שואל בכל פעם",
		"hi":    "यह पैसे भेजता है। KIFF को यह Card पर हस्ताक्षर होने के बाद पता चला, इसलिए वह हर बार आपसे पूछता है",
		"hr":    "Ovime se prenosi novac. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"hu":    "Ez pénzt mozgat. A KIFF ezt a Card aláírása után tudta meg, ezért minden alkalommal megkérdez",
		"hy":    "Սա փող է փոխանցում։ KIFF-ը սա իմացավ Card-ի ստորագրումից հետո, ուստի ամեն անգամ հարցնում է ձեզ",
		"id":    "Ini memindahkan uang. KIFF baru mengetahuinya setelah Card ditandatangani, jadi ia bertanya kepada Anda setiap kali",
		"ja":    "これはお金を動かします。 KIFFはCardの署名後にこれを把握したため、毎回確認します",
		"ka":    "ეს ფულს გადარიცხავს. KIFF-მა ეს Card-ის ხელმოწერის შემდეგ გაიგო, ამიტომ ყოველ ჯერზე გეკითხებათ",
		"km":    "នេះផ្ទេរប្រាក់។ KIFF ដឹងរឿងនេះក្រោយពេល Card ត្រូវបានចុះហត្ថលេខា ដូច្នេះវាសួរអ្នករាល់ដង",
		"ko":    "이것은 돈을 옮깁니다. KIFF가 Card에 서명한 뒤에 이를 알게 되었으므로 매번 묻습니다",
		"lo":    "ອັນນີ້ໂອນເງິນ. KIFF ຮູ້ເລື່ອງນີ້ຫຼັງຈາກ Card ຖືກລົງນາມແລ້ວ ສະນັ້ນຈຶ່ງຖາມທ່ານທຸກເທື່ອ",
		"lt":    "Tai perveda pinigus. KIFF tai sužinojo tik po to, kai Card buvo pasirašytas, todėl klausia jūsų kiekvieną kartą",
		"lv":    "Tas pārskaita naudu. KIFF to uzzināja pēc Card parakstīšanas, tāpēc jautā tev katru reizi",
		"mk":    "Ова префрла пари. KIFF го дозна ова откако Card беше потпишан, па ве прашува секој пат",
		"mn":    "Энэ нь мөнгө шилжүүлнэ. KIFF үүнийг Card гарын үсэг зурагдсаны дараа мэдсэн тул тань руу бүр асууна",
		"ne":    "यसले पैसा सार्छ। Card मा हस्ताक्षर भएपछि मात्र KIFF ले यो थाहा पायो, त्यसैले हरेक पटक तपाईंलाई सोध्छ",
		"ro":    "Aceasta mută bani. KIFF a aflat asta după ce Card a fost semnat, așa că vă întreabă de fiecare dată",
		"si":    "මෙය මුදල් මාරු කරයි. Card අත්සන් කළ පසු KIFF මෙය දැනගත් බැවින්, සෑම වරම ඔබෙන් අසයි",
		"sk":    "Týmto sa presúvajú peniaze. KIFF to zistil až po podpísaní Card, preto sa vás pýta zakaždým",
		"sl":    "To premakne denar. KIFF je to izvedel po podpisu Card, zato vas vpraša vsakič",
		"sq":    "Kjo lëviz para. KIFF e mësoi këtë pasi u nënshkrua Card, ndaj ju pyet çdo herë",
		"sr":    "Ovim se prenosi novac. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"ta":    "இது பணத்தை நகர்த்துகிறது. Card கையொப்பமிட்ட பிறகுதான் KIFF இதை அறிந்தது, எனவே ஒவ்வொரு முறையும் உங்களிடம் கேட்கும்",
		"tg":    "Ин пул интиқол медиҳад. KIFF инро баъди имзо шудани Card фаҳмид, бинобар ин ҳар дафъа аз шумо мепурсад",
		"th":    "การนี้โอนเงิน KIFF เพิ่งทราบเรื่องนี้หลังจากลงนามใน Card แล้ว จึงถามคุณทุกครั้ง",
		"tk":    "Bu pul geçirýär. KIFF muny Card gol çekilenden soň bildi, şonuň üçin her gezek sizden soraýar",
		"tr":    "Bu, para aktarır. KIFF bunu Card imzalandıktan sonra öğrendi, bu yüzden size her seferinde sorar",
		"ur":    "یہ رقم منتقل کرتا ہے۔ KIFF کو یہ Card پر دستخط کے بعد معلوم ہوا، اس لیے وہ ہر بار آپ سے پوچھتا ہے",
		"vi":    "Thao tác này chuyển tiền. KIFF chỉ biết điều này sau khi Card được ký, nên sẽ hỏi bạn mỗi lần",
		"zh":    "這會移動資金。 KIFF 是在 Card 簽署後才得知這點，因此每次都會詢問您",
	},
	contract.ClassDelete: {
		"pt-BR": "Isso apaga algo. O KIFF soube disso depois que a Card foi assinada, então pergunta a você toda vez",
		"ar":    "هذا يحذف شيئًا. عرف KIFF ذلك بعد توقيع الـ Card، لذا يسألك في كل مرة",
		"az":    "Bu, nəyisə silir. KIFF bunu Card imzalandıqdan sonra öyrənib, ona görə də hər dəfə sizdən soruşur",
		"bg":    "Това изтрива нещо. KIFF научи това след подписването на Card, затова ви пита всеки път",
		"bn":    "এটি কিছু মুছে ফেলে। Card সই হওয়ার পরে KIFF এটা জেনেছে, তাই প্রতিবার আপনাকে জিজ্ঞেস করে",
		"ca":    "Això esborra alguna cosa. KIFF ho ha sabut després que se signés la Card, així que et pregunta cada vegada",
		"cs":    "Tímto se něco smaže. KIFF to zjistil až po podepsání Card, proto se vás ptá pokaždé",
		"dv":    "މިއިން އެއްޗެއް ފޮހެލެވޭ. Card ސޮއިކުރުމަށްފަހުގައި KIFF އަށް މިކަން އެނގުނީ، އެހެންކަމުން ކޮންމެ ފަހަރަކު ތިޔަބައިމީހާއާ ސުވާލުކުރޭ",
		"dz":    "འདི་གིས་ ག་ཅི་ཅིག་ བཏོན་གཏང་འོང་། Card ལུ་མིང་རྟགས་བཀོད་ཞིནམ་ལས་ KIFF གིས་ འདི་ཤེས་ཅི། དེ་འབདཝ་ལས་ ཚར་རེ་རེ་ལུ་ ཁྱེད་ལུ་དྲིཝ་ཨིན",
		"el":    "Αυτό διαγράφει κάτι. Το KIFF το έμαθε μετά την υπογραφή της Card, οπότε σας ρωτά κάθε φορά",
		"et":    "See kustutab midagi. KIFF sai sellest teada alles pärast Cardi allkirjastamist, seega küsib ta sinult iga kord",
		"he":    "זה מוחק משהו. KIFF למד זאת אחרי שה-Card נחתם, ולכן הוא שואל בכל פעם",
		"hi":    "यह कुछ हटा देता है। KIFF को यह Card पर हस्ताक्षर होने के बाद पता चला, इसलिए वह हर बार आपसे पूछता है",
		"hr":    "Ovime se nešto briše. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"hu":    "Ez töröl valamit. A KIFF ezt a Card aláírása után tudta meg, ezért minden alkalommal megkérdez",
		"hy":    "Սա ինչ-որ բան է ջնջում։ KIFF-ը սա իմացավ Card-ի ստորագրումից հետո, ուստի ամեն անգամ հարցնում է ձեզ",
		"id":    "Ini menghapus sesuatu. KIFF baru mengetahuinya setelah Card ditandatangani, jadi ia bertanya kepada Anda setiap kali",
		"ja":    "これは何かを削除します。 KIFFはCardの署名後にこれを把握したため、毎回確認します",
		"ka":    "ეს რაღაცას შლის. KIFF-მა ეს Card-ის ხელმოწერის შემდეგ გაიგო, ამიტომ ყოველ ჯერზე გეკითხებათ",
		"km":    "នេះលុបអ្វីមួយ។ KIFF ដឹងរឿងនេះក្រោយពេល Card ត្រូវបានចុះហត្ថលេខា ដូច្នេះវាសួរអ្នករាល់ដង",
		"ko":    "이것은 무언가를 삭제합니다. KIFF가 Card에 서명한 뒤에 이를 알게 되었으므로 매번 묻습니다",
		"lo":    "ອັນນີ້ລຶບບາງຢ່າງ. KIFF ຮູ້ເລື່ອງນີ້ຫຼັງຈາກ Card ຖືກລົງນາມແລ້ວ ສະນັ້ນຈຶ່ງຖາມທ່ານທຸກເທື່ອ",
		"lt":    "Tai kažką ištrina. KIFF tai sužinojo tik po to, kai Card buvo pasirašytas, todėl klausia jūsų kiekvieną kartą",
		"lv":    "Tas kaut ko izdzēš. KIFF to uzzināja pēc Card parakstīšanas, tāpēc jautā tev katru reizi",
		"mk":    "Ова брише нешто. KIFF го дозна ова откако Card беше потпишан, па ве прашува секој пат",
		"mn":    "Энэ нь ямар нэг зүйл устгана. KIFF үүнийг Card гарын үсэг зурагдсаны дараа мэдсэн тул тань руу бүр асууна",
		"ne":    "यसले केही मेटाउँछ। Card मा हस्ताक्षर भएपछि मात्र KIFF ले यो थाहा पायो, त्यसैले हरेक पटक तपाईंलाई सोध्छ",
		"ro":    "Aceasta șterge ceva. KIFF a aflat asta după ce Card a fost semnat, așa că vă întreabă de fiecare dată",
		"si":    "මෙය යමක් මකා දමයි. Card අත්සන් කළ පසු KIFF මෙය දැනගත් බැවින්, සෑම වරම ඔබෙන් අසයි",
		"sk":    "Týmto sa niečo vymaže. KIFF to zistil až po podpísaní Card, preto sa vás pýta zakaždým",
		"sl":    "To nekaj izbriše. KIFF je to izvedel po podpisu Card, zato vas vpraša vsakič",
		"sq":    "Kjo fshin diçka. KIFF e mësoi këtë pasi u nënshkrua Card, ndaj ju pyet çdo herë",
		"sr":    "Ovim se nešto briše. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"ta":    "இது ஒன்றை நீக்குகிறது. Card கையொப்பமிட்ட பிறகுதான் KIFF இதை அறிந்தது, எனவே ஒவ்வொரு முறையும் உங்களிடம் கேட்கும்",
		"tg":    "Ин чизеро нест мекунад. KIFF инро баъди имзо шудани Card фаҳмид, бинобар ин ҳар дафъа аз шумо мепурсад",
		"th":    "การนี้ลบบางอย่าง KIFF เพิ่งทราบเรื่องนี้หลังจากลงนามใน Card แล้ว จึงถามคุณทุกครั้ง",
		"tk":    "Bu bir zady pozýar. KIFF muny Card gol çekilenden soň bildi, şonuň üçin her gezek sizden soraýar",
		"tr":    "Bu, bir şeyi siler. KIFF bunu Card imzalandıktan sonra öğrendi, bu yüzden size her seferinde sorar",
		"ur":    "یہ کچھ حذف کرتا ہے۔ KIFF کو یہ Card پر دستخط کے بعد معلوم ہوا، اس لیے وہ ہر بار آپ سے پوچھتا ہے",
		"vi":    "Thao tác này xóa một thứ gì đó. KIFF chỉ biết điều này sau khi Card được ký, nên sẽ hỏi bạn mỗi lần",
		"zh":    "這會刪除某些內容。 KIFF 是在 Card 簽署後才得知這點，因此每次都會詢問您",
	},
	contract.ClassIrreversible: {
		"pt-BR": "Isso não pode ser desfeito. O KIFF soube disso depois que a Card foi assinada, então pergunta a você toda vez",
		"ar":    "لا يمكن التراجع عن هذا. عرف KIFF ذلك بعد توقيع الـ Card، لذا يسألك في كل مرة",
		"az":    "Bunu geri qaytarmaq olmur. KIFF bunu Card imzalandıqdan sonra öyrənib, ona görə də hər dəfə sizdən soruşur",
		"bg":    "Това не може да се отмени. KIFF научи това след подписването на Card, затова ви пита всеки път",
		"bn":    "এটি আর ফেরানো যায় না। Card সই হওয়ার পরে KIFF এটা জেনেছে, তাই প্রতিবার আপনাকে জিজ্ঞেস করে",
		"ca":    "Això no es pot desfer. KIFF ho ha sabut després que se signés la Card, així que et pregunta cada vegada",
		"cs":    "Tohle nejde vrátit zpět. KIFF to zjistil až po podepsání Card, proto se vás ptá pokaždé",
		"dv":    "މިއީ އަނބުރާ ނުގެނެވޭނެ ކަމެއް. Card ސޮއިކުރުމަށްފަހުގައި KIFF އަށް މިކަން އެނގުނީ، އެހެންކަމުން ކޮންމެ ފަހަރަކު ތިޔަބައިމީހާއާ ސުވާލުކުރޭ",
		"dz":    "འདི་ ལོག་མ་ཚུགས། Card ལུ་མིང་རྟགས་བཀོད་ཞིནམ་ལས་ KIFF གིས་ འདི་ཤེས་ཅི། དེ་འབདཝ་ལས་ ཚར་རེ་རེ་ལུ་ ཁྱེད་ལུ་དྲིཝ་ཨིན",
		"el":    "Αυτό δεν αναιρείται. Το KIFF το έμαθε μετά την υπογραφή της Card, οπότε σας ρωτά κάθε φορά",
		"et":    "Seda ei saa tagasi võtta. KIFF sai sellest teada alles pärast Cardi allkirjastamist, seega küsib ta sinult iga kord",
		"he":    "אי אפשר לבטל את זה. KIFF למד זאת אחרי שה-Card נחתם, ולכן הוא שואל בכל פעם",
		"hi":    "इसे वापस नहीं किया जा सकता। KIFF को यह Card पर हस्ताक्षर होने के बाद पता चला, इसलिए वह हर बार आपसे पूछता है",
		"hr":    "Ovo se ne može poništiti. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"hu":    "Ez nem vonható vissza. A KIFF ezt a Card aláírása után tudta meg, ezért minden alkalommal megkérdez",
		"hy":    "Սա հնարավոր չէ հետ շրջել։ KIFF-ը սա իմացավ Card-ի ստորագրումից հետո, ուստի ամեն անգամ հարցնում է ձեզ",
		"id":    "Ini tidak dapat dibatalkan. KIFF baru mengetahuinya setelah Card ditandatangani, jadi ia bertanya kepada Anda setiap kali",
		"ja":    "これは元に戻せません。 KIFFはCardの署名後にこれを把握したため、毎回確認します",
		"ka":    "ამის გაუქმება შეუძლებელია. KIFF-მა ეს Card-ის ხელმოწერის შემდეგ გაიგო, ამიტომ ყოველ ჯერზე გეკითხებათ",
		"km":    "នេះមិនអាចត្រឡប់វិញបានទេ។ KIFF ដឹងរឿងនេះក្រោយពេល Card ត្រូវបានចុះហត្ថលេខា ដូច្នេះវាសួរអ្នករាល់ដង",
		"ko":    "이것은 되돌릴 수 없습니다. KIFF가 Card에 서명한 뒤에 이를 알게 되었으므로 매번 묻습니다",
		"lo":    "ອັນນີ້ຍົກເລີກຄືນບໍ່ໄດ້. KIFF ຮູ້ເລື່ອງນີ້ຫຼັງຈາກ Card ຖືກລົງນາມແລ້ວ ສະນັ້ນຈຶ່ງຖາມທ່ານທຸກເທື່ອ",
		"lt":    "To negalima atšaukti. KIFF tai sužinojo tik po to, kai Card buvo pasirašytas, todėl klausia jūsų kiekvieną kartą",
		"lv":    "To nevar atsaukt. KIFF to uzzināja pēc Card parakstīšanas, tāpēc jautā tev katru reizi",
		"mk":    "Ова не може да се врати. KIFF го дозна ова откако Card беше потпишан, па ве прашува секој пат",
		"mn":    "Үүнийг буцаах боломжгүй. KIFF үүнийг Card гарын үсэг зурагдсаны дараа мэдсэн тул тань руу бүр асууна",
		"ne":    "यसलाई फर्काउन सकिँदैन। Card मा हस्ताक्षर भएपछि मात्र KIFF ले यो थाहा पायो, त्यसैले हरेक पटक तपाईंलाई सोध्छ",
		"ro":    "Aceasta nu poate fi anulată. KIFF a aflat asta după ce Card a fost semnat, așa că vă întreabă de fiecare dată",
		"si":    "මෙය ආපසු හැරවිය නොහැක. Card අත්සන් කළ පසු KIFF මෙය දැනගත් බැවින්, සෑම වරම ඔබෙන් අසයි",
		"sk":    "Toto sa nedá vrátiť späť. KIFF to zistil až po podpísaní Card, preto sa vás pýta zakaždým",
		"sl":    "Tega ni mogoče razveljaviti. KIFF je to izvedel po podpisu Card, zato vas vpraša vsakič",
		"sq":    "Kjo nuk mund të zhbëhet. KIFF e mësoi këtë pasi u nënshkrua Card, ndaj ju pyet çdo herë",
		"sr":    "Ovo ne može da se poništi. KIFF je to saznao nakon što je Card potpisan, zato vas pita svaki put",
		"ta":    "இதை மாற்றியமைக்க முடியாது. Card கையொப்பமிட்ட பிறகுதான் KIFF இதை அறிந்தது, எனவே ஒவ்வொரு முறையும் உங்களிடம் கேட்கும்",
		"tg":    "Инро баргардонидан мумкин нест. KIFF инро баъди имзо шудани Card фаҳмид, бинобар ин ҳар дафъа аз шумо мепурсад",
		"th":    "การนี้ย้อนกลับไม่ได้ KIFF เพิ่งทราบเรื่องนี้หลังจากลงนามใน Card แล้ว จึงถามคุณทุกครั้ง",
		"tk":    "Muny yzyna gaýtaryp bolmaýar. KIFF muny Card gol çekilenden soň bildi, şonuň üçin her gezek sizden soraýar",
		"tr":    "Bu geri alınamaz. KIFF bunu Card imzalandıktan sonra öğrendi, bu yüzden size her seferinde sorar",
		"ur":    "اسے واپس نہیں کیا جا سکتا۔ KIFF کو یہ Card پر دستخط کے بعد معلوم ہوا، اس لیے وہ ہر بار آپ سے پوچھتا ہے",
		"vi":    "Thao tác này không thể hoàn tác. KIFF chỉ biết điều này sau khi Card được ký, nên sẽ hỏi bạn mỗi lần",
		"zh":    "這無法復原。 KIFF 是在 Card 簽署後才得知這點，因此每次都會詢問您",
	},
}

// HeldLearnedSince is w's line for a held call of class, which KIFF took for another when its Card was signed, or "" when w has none
// yet.
func (w *Words) HeldLearnedSince(class string) string {
	return heldLine(learnedSince[class], learnedSinceVariant[class], w)
}

// The three lines in a regional variant's own words, and in the languages beyond
// the eight that have one.
var (
	handsOutReadVariant = map[Lang]string{
		"pt-BR": "Isso só lê, mas a resposta tem um link ou uma chave que abre sem entrar, então confira o que lê antes de aprovar",
	}
	handOverVariant = map[Lang]string{
		"pt-BR": "Isso dá ao seu agente os links e os códigos do que ele lê, e quem tiver um pode usar, então confira o que ele lê antes de aprovar",
		"ar":    "يمنح هذا وكيلك الروابط والرموز الموجودة فيما يقرؤه، ويمكن لأي شخص يملك أحدها استخدامه، لذا تحقق مما يقرؤه قبل أن توافق عليه",
		"az":    "Bu, agentinizə oxuduqlarındakı linkləri və kodları verir və onlardan birinə sahib olan hər kəs onu istifadə edə bilər, ona görə də təsdiqləməzdən əvvəl nəyi oxuduğunu yoxlayın",
		"bg":    "Така вашият агент получава връзките и кодовете в това, което чете, и всеки, който има такъв, може да го използва, затова проверете какво чете, преди да одобрите",
		"bn":    "এতে আপনার এজেন্ট যা পড়ে তার লিঙ্ক ও কোড পায়, আর যার কাছে একটি থাকে সে-ই তা ব্যবহার করতে পারে, তাই অনুমোদন করার আগে দেখে নিন এটি কী পড়ছে",
		"ca":    "Això dona al teu agent els enllaços i els codis del que llegeix, i qualsevol que en tingui un el pot fer servir, així que comprova què llegeix abans d'aprovar-ho",
		"cs":    "Tím váš agent dostane odkazy a kódy z toho, co čte, a kdokoli je má, je může použít, proto si před schválením zkontrolujte, co čte",
		"dv":    "މިއިން ތިޔަބައިމީހާގެ އޭޖެންޓަށް އޭގެ ކިޔާ އެއްޗެހީގައިވާ ލިންކްތަކާއި ކޯޑުތައް ލިބޭނެ، އަދި އެއްވެސް މީހަކަށް އެއް ލިބިއްޖެނަމަ އެ ބޭނުންކުރެވޭނެ، އެހެންކަމުން އެޕްރޫވް ކުރެއްވުމުގެ ކުރިން ކިޔާ އެއްޗެއް ޗެކް ކުރައްވާ",
		"el":    "Έτσι ο πράκτοράς σας παίρνει τους συνδέσμους και τους κωδικούς από ό,τι διαβάζει, και όποιος έχει κάποιον μπορεί να τον χρησιμοποιήσει, γι' αυτό ελέγξτε τι διαβάζει πριν το εγκρίνετε",
		"et":    "Nii saab sinu agent lingid ja koodid sellest, mida ta loeb, ja igaüks, kellel see on, saab seda kasutada, seega kontrolli enne kinnitamist, mida ta loeb",
		"he":    "כך הסוכן שלך מקבל את הקישורים והקודים שבמה שהוא קורא, וכל מי שיש לו אחד מהם יכול להשתמש בו, לכן כדאי לבדוק מה הוא קורא לפני שמאשרים",
		"hi":    "इससे आपके एजेंट को वह जो पढ़ता है उसमें मौजूद लिंक और कोड मिल जाते हैं, और जिसके पास भी इनमें से कोई हो, वह उसका इस्तेमाल कर सकता है, इसलिए मंज़ूरी देने से पहले देख लें कि वह क्या पढ़ता है",
		"hr":    "Time vaš agent dobiva poveznice i kodove iz onoga što čita, a svatko tko ga ima može ga upotrijebiti, zato prije odobrenja provjerite što čita",
		"hu":    "Így az ügynököd megkapja a linkeket és kódokat abból, amit olvas, és bárki használhatja, akinél van egy, ezért jóváhagyás előtt nézd meg, mit olvas",
		"hy":    "Սրանով ձեր գործակալը ստանում է իր կարդացածի մեջ եղած հղումներն ու կոդերը, և ցանկացած մեկը, ով ունի դրանցից մեկը, կարող է օգտագործել այն, ուստի հաստատելուց առաջ ստուգեք, թե ինչ է այն կարդում",
		"id":    "Ini memberi agen Anda tautan dan kode dalam apa yang dibacanya, dan siapa pun yang memilikinya dapat menggunakannya, jadi periksa apa yang dibacanya sebelum Anda menyetujuinya",
		"ja":    "これにより、エージェントは読み取った内容に含まれるリンクやコードを受け取ります。それを持っている人は誰でも使えるため、承認する前に何を読み取るか確認してください",
		"ka":    "ამით თქვენი აგენტი იღებს ბმულებსა და კოდებს იმიდან, რასაც კითხულობს, და ნებისმიერს, ვისაც ერთ-ერთი აქვს, შეუძლია მისი გამოყენება, ამიტომ დამტკიცებამდე შეამოწმეთ, რას კითხულობს",
		"km":    "ការនេះផ្ដល់ឱ្យភ្នាក់ងាររបស់អ្នកនូវតំណ និងកូដនៅក្នុងអ្វីដែលវាអាន ហើយអ្នកណាដែលមានវាអាចប្រើវាបាន ដូច្នេះសូមពិនិត្យមើលអ្វីដែលវាអាន មុនពេលអ្នកយល់ព្រម",
		"ko":    "이렇게 하면 에이전트가 읽는 내용에 있는 링크와 코드를 받게 되며, 그것을 가진 사람은 누구나 사용할 수 있으므로 승인하기 전에 무엇을 읽는지 확인하세요",
		"lo":    "ການນີ້ເຮັດໃຫ້ຕົວແທນຂອງທ່ານໄດ້ຮັບລິ້ງ ແລະ ລະຫັດໃນສິ່ງທີ່ມັນອ່ານ ແລະ ຜູ້ໃດກໍຕາມທີ່ມີມັນສາມາດໃຊ້ມັນໄດ້ ສະນັ້ນ ກະລຸນາກວດເບິ່ງວ່າມັນອ່ານຫຍັງກ່ອນທີ່ທ່ານຈະອະນຸມັດ",
		"lt":    "Taip jūsų agentas gauna nuorodas ir kodus iš to, ką skaito, ir bet kas, kas jį turi, gali juo pasinaudoti, todėl prieš patvirtindami patikrinkite, ką jis skaito",
		"lv":    "Tā jūsu aģents saņem saites un kodus no tā, ko tas lasa, un ikviens, kam tāds ir, to var izmantot, tāpēc pirms apstiprināšanas pārbaudiet, ko tas lasa",
		"mk":    "Со ова вашиот агент ги добива врските и кодовите од она што го чита, и секој што има еден може да го користи, затоа пред да одобрите проверете што чита",
		"mn":    "Ингэснээр таны агент уншиж буй зүйлийнх нь холбоос, кодыг авна, мөн тэдгээрийн аль нэгийг нь авсан хэн ч ашиглаж болно, тиймээс зөвшөөрөхөөс өмнө юу уншиж байгааг шалгана уу",
		"ne":    "यसले तपाईंको एजेन्टलाई उसले पढ्ने कुरामा भएका लिंक र कोडहरू दिन्छ, र जोसँग ती मध्ये एउटा छ उसले त्यो प्रयोग गर्न सक्छ, त्यसैले स्वीकृत गर्नुअघि यसले के पढ्छ जाँच गर्नुहोस्",
		"ro":    "Astfel agentul tău primește linkurile și codurile din ce citește, și oricine are unul îl poate folosi, așa că verifică ce citește înainte să aprobi",
		"si":    "මෙයින් ඔබේ නියෝජිතයාට එය කියවන දේවල ඇති සබැඳි සහ කේත ලැබේ, ඒවායින් එකක් ඇති ඕනෑම කෙනෙකුට එය භාවිත කළ හැක, එබැවින් අනුමත කිරීමට පෙර එය කියවන්නේ කුමක්දැයි පරීක්ෂා කරන්න",
		"dz":    "འདི་གིས་ ཁྱེད་ཀྱི་ལས་གྲོགས་ལུ་ དེ་གིས་ལྷགཔ་ཨིན་མིའི་ནང་གི་ འབྲེལ་མཐུད་དང་ ཀོཌི་ཚུ་བྱིནམ་ཨིན། དེ་ཚུ་གི་ནང་ལས་ གཅིག་ཡོད་མི་ མི་ག་གིས་ཡང་ ལག་ལེན་འཐབ་ཚུགས། དེ་འབདཝ་ལས་ ཁྱེད་ཀྱིས་ ཆ་འཇོག་མ་འབད་བའི་ཧེ་མ་ དེ་གིས་ ག་ཅི་ལྷགཔ་ཨིན་ན་ བརྟག་ཞིབ་འབད",
		"sk":    "Tým váš agent dostane odkazy a kódy z toho, čo číta, a ktokoľvek ich má, ich môže použiť, preto si pred schválením skontrolujte, čo číta",
		"sl":    "S tem vaš agent dobi povezave in kode iz tega, kar bere, in kdor koli ga ima, ga lahko uporabi, zato pred odobritvijo preverite, kaj bere",
		"sq":    "Kështu agjenti juaj merr lidhjet dhe kodet në atë që lexon, dhe kushdo që ka një prej tyre mund ta përdorë, prandaj kontrolloni çfarë lexon përpara se ta miratoni",
		"sr":    "Time vaš agent dobija linkove i kodove iz onoga što čita, a svako ko ima jedan može da ga koristi, zato pre odobravanja proverite šta čita",
		"ta":    "இதன் மூலம் உங்கள் முகவர் அது படிப்பவற்றில் உள்ள இணைப்புகளையும் குறியீடுகளையும் பெறுகிறது, அவற்றில் ஒன்றை வைத்திருக்கும் எவரும் அதைப் பயன்படுத்தலாம், எனவே ஒப்புதல் அளிக்கும் முன் அது என்ன படிக்கிறது என்பதைச் சரிபார்க்கவும்",
		"tg":    "Бо ин агенти шумо пайвандҳо ва рамзҳоеро, ки дар хондаҳояш ҳастанд, мегирад ва ҳар касе, ки яке аз онҳоро дорад, метавонад онро истифода барад, бинобар ин пеш аз тасдиқ санҷед, ки он чӣ мехонад",
		"th":    "การนี้จะให้ลิงก์และรหัสในสิ่งที่เอเจนต์ของคุณอ่านแก่เอเจนต์ และใครก็ตามที่มีลิงก์หรือรหัสนั้นก็ใช้ได้ ดังนั้นโปรดตรวจสอบว่าเอเจนต์อ่านอะไรก่อนอนุมัติ",
		"tk":    "Bu, agentiňize okaýan zatlaryndaky baglanyşyklary we kodlary berýär, olaryň birine eýe bolan islendik adam ony ulanyp biler, şonuň üçin tassyklamazdan öň onuň näme okaýandygyny barlaň",
		"tr":    "Bu, ajanınıza okuduğu içerikteki bağlantıları ve kodları verir ve bunlardan birine sahip olan herkes onu kullanabilir; bu yüzden onaylamadan önce ne okuduğunu kontrol edin",
		"ur":    "اس سے آپ کے ایجنٹ کو وہ لنکس اور کوڈز مل جاتے ہیں جو اس کے پڑھے ہوئے مواد میں ہیں، اور جس کے پاس بھی ان میں سے کوئی ہو وہ اسے استعمال کر سکتا ہے، اس لیے منظوری دینے سے پہلے دیکھ لیں کہ یہ کیا پڑھتا ہے",
		"vi":    "Việc này đưa cho tác nhân của bạn các liên kết và mã trong những gì nó đọc, và bất kỳ ai có một trong số đó đều có thể dùng nó, vì vậy hãy kiểm tra nó đọc gì trước khi bạn phê duyệt",
		"zh":    "這會讓您的代理取得它所讀取內容中的連結和代碼，而任何持有其中之一的人都能使用，因此請在核准前確認它讀取的內容",
	}
	recordsOutVariant = map[Lang]string{
		"pt-BR": "Isso envia um dado dos seus registros para um site, então confira o que envia antes de aprovar",
		"ar":    "يرسل هذا قيمة من سجلاتك إلى موقع، لذا تحقق مما يرسله قبل أن توافق عليه",
		"az":    "Bu, qeydlərinizdən bir dəyəri sayta göndərir, ona görə də təsdiqləməzdən əvvəl nəyi göndərdiyini yoxlayın",
		"bg":    "Това изпраща стойност от вашите записи до сайт, затова проверете какво изпраща, преди да одобрите",
		"bn":    "এটি আপনার রেকর্ড থেকে একটি মান একটি সাইটে পাঠায়, তাই অনুমোদনের আগে কী পাঠাচ্ছে দেখে নিন",
		"ca":    "Això envia una dada dels teus registres a un lloc web, així que comprova què envia abans d'aprovar-ho",
		"cs":    "Tímto se odešle hodnota z vašich záznamů na web, proto před schválením zkontrolujte, co se odesílá",
		"dv":    "މިއިން ތިޔަބައިމީހާގެ ރެކޯޑުތަކުން އަގެއް ސައިޓަކަށް ފޮނުވޭ، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން ފޮނުވާ އެއްޗެއް ބައްލަވާ",
		"dz":    "འདི་གིས་ ཁྱེད་ཀྱི་ཐོ་ཡིག་ནང་ལས་ གནས་གོང་ཅིག་ ས་ཁོངས་ཅིག་ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ ག་ཅི་གཏང་ནི་ཨིན་ན་བལྟ།",
		"el":    "Αυτό στέλνει μια τιμή από τα αρχεία σας σε έναν ιστότοπο, οπότε ελέγξτε τι στέλνει πριν το εγκρίνετε",
		"et":    "See saadab väärtuse sinu andmetest saidile, nii et kontrolli enne kinnitamist, mida see saadab",
		"he":    "זה שולח ערך מהרשומות שלכם לאתר, לכן כדאי לבדוק מה נשלח לפני שמאשרים",
		"hi":    "यह आपके रिकॉर्ड से एक मान किसी साइट पर भेजता है, इसलिए मंज़ूरी देने से पहले जाँच लें कि यह क्या भेजता है",
		"hr":    "Ovime se vrijednost iz vaših zapisa šalje na web-mjesto, zato prije odobrenja provjerite što se šalje",
		"hu":    "Ez egy értéket küld az adataidból egy webhelyre, ezért jóváhagyás előtt nézd meg, mit küld",
		"hy":    "Սա ձեր գրառումներից մի արժեք է ուղարկում կայքին, ուստի հաստատելուց առաջ ստուգեք, թե ինչ է ուղարկում",
		"id":    "Ini mengirim satu nilai dari catatan Anda ke sebuah situs, jadi periksa apa yang dikirim sebelum Anda menyetujuinya",
		"ja":    "これは記録の値をサイトに送信します。承認する前に、何を送信するか確認してください",
		"ka":    "ეს თქვენი ჩანაწერებიდან მნიშვნელობას აგზავნის საიტზე, ამიტომ დამტკიცებამდე შეამოწმეთ, რას აგზავნის",
		"km":    "សកម្មភាពនេះផ្ញើតម្លៃមួយពីកំណត់ត្រារបស់អ្នកទៅគេហទំព័រ ដូច្នេះសូមពិនិត្យមើលអ្វីដែលវាផ្ញើមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 기록에 있는 값을 사이트로 보내므로 승인하기 전에 무엇을 보내는지 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງຄ່າໜຶ່ງຈາກບັນທຶກຂອງທ່ານໄປຫາເວັບໄຊ ສະນັ້ນກວດເບິ່ງວ່າມັນສົ່ງຫຍັງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia reikšmę iš jūsų įrašų į svetainę, todėl prieš patvirtindami patikrinkite, ką siunčia",
		"lv":    "Tas nosūta vērtību no taviem ierakstiem uz vietni, tāpēc pirms apstiprināšanas pārbaudi, ko tas sūta",
		"mk":    "Ова испраќа вредност од вашите записи до сајт, затоа проверете што испраќа пред да одобрите",
		"mn":    "Энэ нь таны бүртгэлээс нэг утгыг сайт руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө юу илгээж байгааг шалгаарай",
		"ne":    "यसले तपाईंको रेकर्डबाट एउटा मान कुनै साइटमा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि के पठाउँछ जाँच्नुहोस्",
		"ro":    "Aceasta trimite o valoare din evidențele dvs. către un site, așa că verificați ce trimite înainte să aprobați",
		"si":    "මෙය ඔබගේ වාර්තාවලින් අගයක් වෙබ් අඩවියකට යවයි, එබැවින් අනුමත කිරීමට පෙර එය යවන්නේ කුමක්දැයි පරීක්ෂා කරන්න",
		"sk":    "Týmto sa odošle hodnota z vašich záznamov na web, preto pred schválením skontrolujte, čo sa odosiela",
		"sl":    "To pošlje vrednost iz vaših zapisov na spletno mesto, zato pred odobritvijo preverite, kaj pošlje",
		"sq":    "Kjo dërgon një vlerë nga të dhënat tuaja te një sajt, ndaj kontrolloni çfarë dërgon para se ta miratoni",
		"sr":    "Ovim se vrednost iz vaših zapisa šalje na sajt, zato pre odobrenja proverite šta se šalje",
		"ta":    "இது உங்கள் பதிவுகளிலிருந்து ஒரு மதிப்பை ஒரு தளத்திற்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் எதை அனுப்புகிறது என்பதைச் சரிபார்க்கவும்",
		"tg":    "Ин қиматеро аз сабтҳои шумо ба сайт мефиристад, пас пеш аз тасдиқ санҷед, ки чӣ мефиристад",
		"th":    "การนี้ส่งค่าหนึ่งจากบันทึกของคุณไปยังเว็บไซต์ จึงควรตรวจสอบว่าส่งอะไรก่อนอนุมัติ",
		"tk":    "Bu siziň ýazgylaryňyzdan bir bahany saýta iberýär, şonuň üçin tassyklamazdan öň nämäni iberýändigini barlaň",
		"tr":    "Bu, kayıtlarınızdan bir değeri bir siteye gönderir, bu yüzden onaylamadan önce ne gönderdiğini kontrol edin",
		"ur":    "یہ آپ کے ریکارڈ سے ایک قدر کسی سائٹ پر بھیجتا ہے، اس لیے منظوری سے پہلے دیکھ لیں کہ یہ کیا بھیجتا ہے",
		"vi":    "Thao tác này gửi một giá trị từ hồ sơ của bạn đến một trang web, vì vậy hãy kiểm tra những gì được gửi trước khi phê duyệt",
		"zh":    "這會將您記錄中的一個值傳送到網站，請在核准前先確認傳送的內容",
	}
)

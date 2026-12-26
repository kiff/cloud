package words

import "strings"

// A held step on a web page whose form goes to another site than the page's
// own, said with both: the browser read where the form is sent, and that is the
// one thing about the step its owner can check. {to} is the site that gets what's
// in the form, {from} the page's. The line decides nothing: the step waits
// as it does without it. A language with no line here says
// HeldUnknownPageStep, which is as true.
var formSentTo = map[*Words]string{
	&en: "This step sends what's in the form to {to}, and not to {from}, so check it before you approve it",
	&de: "Dieser Schritt sendet den Inhalt des Formulars an {to} und nicht an {from}; prüfe das also, bevor du es genehmigst",
	&es: "Este paso envía lo que hay en el formulario a {to}, y no a {from}, así que compruébalo antes de aprobarlo",
	&fr: "Cette étape envoie le contenu du formulaire à {to}, et non à {from}, alors vérifiez-la avant de l'approuver",
	&it: "Questo passaggio invia il contenuto del modulo a {to}, e non a {from}, quindi controllalo prima di approvarlo",
	&nl: "Deze stap stuurt wat in het formulier staat naar {to}, en niet naar {from}, dus controleer dit voordat je het goedkeurt",
	&pl: "Ten krok wysyła zawartość formularza do witryny {to}, a nie do {from}, więc sprawdź to, zanim to zatwierdzisz",
	&pt: "Este passo envia o conteúdo do formulário para {to}, e não para {from}, por isso verifique-o antes de o aprovar",
}

var formSentToVariant = map[Lang]string{
	"pt-BR": "Esta etapa envia o que está no formulário para {to}, e não para {from}, então confira antes de aprovar",
	"ar":    "ترسل هذه الخطوة ما في النموذج إلى الموقع {to}، وليس إلى {from}، لذا تحقق منها قبل الموافقة عليها",
	"az":    "Bu addım formadakıları {from} saytına deyil, {to} saytına göndərir, ona görə də təsdiqləməzdən əvvəl yoxlayın",
	"bg":    "Тази стъпка изпраща съдържанието на формуляра до сайта {to}, а не до {from}, затова я проверете, преди да я одобрите",
	"bn":    "এই ধাপটি ফর্মে যা আছে তা {from} সাইটে নয়, {to} সাইটে পাঠায়, তাই অনুমোদন করার আগে দেখে নিন",
	"ca":    "Aquest pas envia el contingut del formulari al lloc {to}, i no a {from}, així que comprova-ho abans d'aprovar-ho",
	"cs":    "Tento krok odešle obsah formuláře na web {to}, a ne na {from}, proto to před schválením zkontrolujte",
	"dv":    "މި ފިޔަވަޅުން ފޯމުގައިވާ ތަކެތި ފޮނުވަނީ {from} އަށް ނޫން، {to} އަށް، އެހެންކަމުން ހުއްދަދެއްވުމުގެ ކުރިން ތިޔަބައިމީހާ އެކަން ބައްލަވާ",
	"dz":    "གོ་རིམ་འདི་གིས་ འབྲི་ཤོག་ནང་ཡོད་མི་ཚུ་ {from} ལུ་མེན་པར་ {to} ལུ་ གཏངམ་ཨིན། དེ་འབདཝ་ལས་ ཆ་འཇོག་མ་འབད་བའི་ཧེ་མ་ ཁྱེད་ཀྱིས་ ཞིབ་དཔྱད་འབད་གནང་།",
	"el":    "Αυτό το βήμα στέλνει ό,τι υπάρχει στη φόρμα στον ιστότοπο {to} και όχι στον {from}, γι' αυτό ελέγξτε το πριν το εγκρίνετε",
	"et":    "See samm saadab vormi sisu saidile {to}, mitte saidile {from}, seega kontrolli seda enne kinnitamist",
	"he":    "הצעד הזה שולח את מה שבטופס לאתר {to}, ולא לאתר {from}, לכן כדאי לבדוק אותו לפני האישור",
	"hi":    "यह कदम फ़ॉर्म में जो है उसे {from} साइट को नहीं, {to} साइट को भेजता है, इसलिए मंज़ूरी देने से पहले इसे जाँच लें",
	"hr":    "Ovaj korak šalje sadržaj obrasca na stranicu {to}, a ne na {from}, zato ga provjerite prije odobrenja",
	"hu":    "Ez a lépés az űrlap tartalmát a következő oldalra küldi: {to}, és nem ide: {from}, ezért jóváhagyás előtt nézd meg",
	"hy":    "Այս քայլը ձևաթղթի պարունակությունն ուղարկում է {to} կայք, և ոչ թե {from} կայք, ուստի ստուգեք այն մինչև հաստատելը",
	"id":    "Langkah ini mengirim isi formulir ke situs {to}, bukan ke {from}, jadi periksa sebelum Anda menyetujuinya",
	"ja":    "この操作は、フォームの内容を {from} ではなく {to} に送信します。承認する前に確認してください",
	"ka":    "ეს ნაბიჯი ფორმის შიგთავსს აგზავნის საიტზე {to} და არა საიტზე {from}, ამიტომ დამტკიცებამდე შეამოწმეთ",
	"km":    "ជំហាននេះផ្ញើអ្វីដែលមានក្នុងទម្រង់ទៅគេហទំព័រ {to} មិនមែនទៅ {from} ទេ ដូច្នេះសូមពិនិត្យមុនពេលអនុម័ត",
	"ko":    "이 단계는 양식에 입력된 내용을 {from} 사이트가 아니라 {to} 사이트로 보내므로 승인하기 전에 확인하세요",
	"lo":    "ຂັ້ນຕອນນີ້ສົ່ງສິ່ງທີ່ຢູ່ໃນແບບຟອມໄປຫາເວັບໄຊ {to} ບໍ່ແມ່ນ {from} ສະນັ້ນກວດເບິ່ງກ່ອນອະນຸມັດ",
	"lt":    "Šis žingsnis siunčia formos turinį į svetainę {to}, o ne į {from}, todėl patikrinkite jį prieš patvirtindami",
	"lv":    "Šis solis nosūta veidlapas saturu uz vietni {to}, nevis uz {from}, tāpēc pārbaudi to pirms apstiprināšanas",
	"mk":    "Овој чекор ја испраќа содржината на формуларот до страницата {to}, а не до {from}, затоа проверете го пред да го одобрите",
	"mn":    "Энэ алхам маягт дахь мэдээллийг {from} сайт руу биш, {to} сайт руу илгээдэг тул зөвшөөрөхөөсөө өмнө шалгаарай",
	"ne":    "यो कदमले फारममा भएको कुरा {from} साइटमा होइन, {to} साइटमा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
	"ro":    "Acest pas trimite conținutul formularului către site-ul {to}, și nu către {from}, așa că verifică-l înainte să îl aprobi",
	"si":    "මෙම පියවර පෝරමයේ ඇති දේ {from} වෙබ් අඩවියට නොව {to} වෙබ් අඩවියට යවයි, එබැවින් අනුමත කිරීමට පෙර එය පරීක්ෂා කරන්න",
	"sk":    "Tento krok odošle obsah formulára na web {to}, a nie na {from}, preto to pred schválením skontrolujte",
	"sl":    "Ta korak pošlje vsebino obrazca na spletno mesto {to} in ne na {from}, zato ga pred odobritvijo preverite",
	"sq":    "Ky hap e dërgon përmbajtjen e formularit te sajti {to}, dhe jo te {from}, prandaj kontrollojeni para se ta miratoni",
	"sr":    "Ovaj korak šalje sadržaj obrasca na sajt {to}, a ne na {from}, zato ga proverite pre odobrenja",
	"ta":    "இந்தப் படி படிவத்தில் உள்ளதை {from} தளத்திற்கு அல்ல, {to} தளத்திற்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
	"tg":    "Ин қадам мундариҷаи варақаро ба сомонаи {to} мефиристад, на ба {from}, бинобар ин пеш аз тасдиқ онро санҷед",
	"th":    "ขั้นตอนนี้ส่งข้อมูลในแบบฟอร์มไปยังเว็บไซต์ {to} ไม่ใช่ {from} โปรดตรวจสอบก่อนอนุมัติ",
	"tk":    "Bu ädim formadaky maglumatlary {from} saýtyna däl-de, {to} saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
	"tr":    "Bu adım formdakileri {from} sitesine değil, {to} sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
	"ur":    "یہ قدم فارم میں موجود چیزیں {from} کو نہیں بلکہ سائٹ {to} کو بھیجتا ہے، اس لیے منظوری دینے سے پہلے اسے دیکھ لیں",
	"vi":    "Bước này gửi nội dung trong biểu mẫu đến trang {to}, không phải đến {from}, nên hãy kiểm tra trước khi phê duyệt",
	"zh":    "此步驟會將表單內容傳送到 {to}，而不是 {from}，因此請在核准前先檢查",
}

// HeldFormSentTo is w's line for a held step whose form goes to the site to,
// from a page on the site from, or "" when w has none, when either is unknown,
// or when they are one site: then there is nothing to say of it. Each site keeps
// its own direction inside a right-to-left line.
func (w *Words) HeldFormSentTo(to, from string) string {
	if to == "" || from == "" || to == from {
		return ""
	}
	line := heldLine(formSentTo, formSentToVariant, w)
	return strings.NewReplacer("{to}", "\u2068"+to+"\u2069", "{from}", "\u2068"+from+"\u2069").Replace(line)
}

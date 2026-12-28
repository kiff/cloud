package words

import "strings"

// connects is the line for a connection a draft's one approval also makes: the app, the account it's signed in as, and
// what the taf gets to use there. No ending hangs on the app's name, which may end in any sound. It's read beside the
// Card's own lines, which say what runs and what asks first.
var connects = map[*Words]string{
	&en: "Connects {app} ({account}), to use: {tools}",
	&de: "Verbindet {app} ({account}), zur Nutzung von: {tools}",
	&es: "Conecta {app} ({account}), para usar: {tools}",
	&fr: "Connecte {app} ({account}), pour utiliser : {tools}",
	&it: "Collega {app} ({account}), per usare: {tools}",
	&nl: "Verbindt {app} ({account}), voor gebruik van: {tools}",
	&pl: "Łączy {app} ({account}), aby używać: {tools}",
	&pt: "Liga {app} ({account}), para usar: {tools}",
}

var connectsVariant = map[Lang]string{
	"pt-BR": "Conecta {app} ({account}) para usar: {tools}",
	"ar":    "يربط {app} ({account})، لاستخدام: {tools}",
	"az":    "{app} ({account}) qoşulur, istifadə üçün: {tools}",
	"bg":    "Свързва {app} ({account}), за да използва: {tools}",
	"bn":    "{app} ({account}) সংযুক্ত করে, ব্যবহারের জন্য: {tools}",
	"ca":    "Connecta {app} ({account}), per fer servir: {tools}",
	"cs":    "Připojí {app} ({account}), aby používal: {tools}",
	"dv":    "{app} ({account}) ގުޅުވައެވެ، ބޭނުންކުރަން: {tools}",
	"el":    "Συνδέει {app} ({account}), για χρήση: {tools}",
	"et":    "Ühendab {app} ({account}), et kasutada: {tools}",
	"he":    "מחבר את {app} ({account}), לשימוש ב: {tools}",
	"hi":    "{app} ({account}) को जोड़ता है, इनके इस्तेमाल के लिए: {tools}",
	"hr":    "Povezuje {app} ({account}), za korištenje: {tools}",
	"hu":    "Csatlakoztatja: {app} ({account}), ezek használatához: {tools}",
	"hy":    "Միացնում է {app} ({account})՝ օգտագործելու համար. {tools}",
	"id":    "Menghubungkan {app} ({account}), untuk memakai: {tools}",
	"ja":    "{app}（{account}）を接続し、次を使います：{tools}",
	"ka":    "აკავშირებს {app} ({account}), გამოსაყენებლად: {tools}",
	"km":    "ភ្ជាប់ {app} ({account}) ដើម្បីប្រើ៖ {tools}",
	"ko":    "{app}({account}) 연결, 사용할 기능: {tools}",
	"lo":    "ເຊື່ອມຕໍ່ {app} ({account}) ເພື່ອໃຊ້: {tools}",
	"lt":    "Prijungia {app} ({account}), kad naudotų: {tools}",
	"lv":    "Savieno {app} ({account}), lai lietotu: {tools}",
	"mk":    "Поврзува {app} ({account}), за да користи: {tools}",
	"mn":    "{app} ({account}) холбогдоно, ашиглах нь: {tools}",
	"ne":    "{app} ({account}) जोड्छ, यी प्रयोग गर्न: {tools}",
	"ro":    "Conectează {app} ({account}), pentru a folosi: {tools}",
	"si":    "{app} ({account}) සම්බන්ධ කරයි, භාවිත කිරීමට: {tools}",
	"dz":    "{app} ({account}) མཐུདཔ་ཨིན། ལག་ལེན་འཐབ་ནིའི་དོན་ལུ: {tools}",
	"sk":    "Pripojí {app} ({account}), aby používal: {tools}",
	"sl":    "Poveže {app} ({account}), za uporabo: {tools}",
	"sq":    "Lidh {app} ({account}), për të përdorur: {tools}",
	"sr":    "Povezuje {app} ({account}), da bi koristio: {tools}",
	"ta":    "{app} ({account}) இணைக்கப்படுகிறது, பயன்படுத்த: {tools}",
	"tg":    "{app} ({account})-ро пайваст мекунад, барои истифодаи: {tools}",
	"th":    "เชื่อมต่อ {app} ({account}) เพื่อใช้: {tools}",
	"tk":    "{app} ({account}) birikdirilýär, ulanmak üçin: {tools}",
	"tr":    "{app} ({account}) bağlanır, kullanmak için: {tools}",
	"ur":    "{app} ({account}) کو جوڑتا ہے، استعمال کے لیے: {tools}",
	"vi":    "Kết nối {app} ({account}), để dùng: {tools}",
	"zh":    "連接 {app}（{account}），用於：{tools}",
}

// connectsAlone is the same line where the tools have lines of their own, each by its name, in the group where its calls go.
var connectsAlone = map[*Words]string{
	&en: "Connects {app} ({account})",
	&de: "Verbindet {app} ({account})",
	&es: "Conecta {app} ({account})",
	&fr: "Connecte {app} ({account})",
	&it: "Collega {app} ({account})",
	&nl: "Verbindt {app} ({account})",
	&pl: "Łączy {app} ({account})",
	&pt: "Liga {app} ({account})",
}

var connectsAloneVariant = map[Lang]string{
	"pt-BR": "Conecta {app} ({account})",
	"ar":    "يربط {app} ({account})",
	"az":    "{app} ({account}) qoşulur",
	"bg":    "Свързва {app} ({account})",
	"bn":    "{app} ({account}) সংযুক্ত করে",
	"ca":    "Connecta {app} ({account})",
	"cs":    "Připojí {app} ({account})",
	"dv":    "{app} ({account}) ގުޅުވައެވެ",
	"el":    "Συνδέει {app} ({account})",
	"et":    "Ühendab {app} ({account})",
	"he":    "מחבר את {app} ({account})",
	"hi":    "{app} ({account}) को जोड़ता है",
	"hr":    "Povezuje {app} ({account})",
	"hu":    "Csatlakoztatja: {app} ({account})",
	"hy":    "Միացնում է {app} ({account})",
	"id":    "Menghubungkan {app} ({account})",
	"ja":    "{app}（{account}）を接続します",
	"ka":    "აკავშირებს {app} ({account})",
	"km":    "ភ្ជាប់ {app} ({account})",
	"ko":    "{app}({account}) 연결",
	"lo":    "ເຊື່ອມຕໍ່ {app} ({account})",
	"lt":    "Prijungia {app} ({account})",
	"lv":    "Savieno {app} ({account})",
	"mk":    "Поврзува {app} ({account})",
	"mn":    "{app} ({account}) холбогдоно",
	"ne":    "{app} ({account}) जोड्छ",
	"ro":    "Conectează {app} ({account})",
	"si":    "{app} ({account}) සම්බන්ධ කරයි",
	"dz":    "{app} ({account}) མཐུདཔ་ཨིན།",
	"sk":    "Pripojí {app} ({account})",
	"sl":    "Poveže {app} ({account})",
	"sq":    "Lidh {app} ({account})",
	"sr":    "Povezuje {app} ({account})",
	"ta":    "{app} ({account}) இணைக்கப்படுகிறது",
	"tg":    "{app} ({account})-ро пайваст мекунад",
	"th":    "เชื่อมต่อ {app} ({account})",
	"tk":    "{app} ({account}) birikdirilýär",
	"tr":    "{app} ({account}) bağlanır",
	"ur":    "{app} ({account}) کو جوڑتا ہے",
	"vi":    "Kết nối {app} ({account})",
	"zh":    "連接 {app}（{account}）",
}

// accountUnsaid stands where the account would, for an app that names nobody: its person is told, never shown a blank.
var accountUnsaid = map[*Words]string{
	&en: "this app doesn't say which account",
	&de: "diese App sagt nicht, welches Konto",
	&es: "esta app no dice qué cuenta",
	&fr: "cette app ne dit pas quel compte",
	&it: "questa app non dice quale account",
	&nl: "deze app zegt niet welk account",
	&pl: "ta aplikacja nie podaje, które konto",
	&pt: "esta app não diz qual é a conta",
}

var accountUnsaidVariant = map[Lang]string{
	"pt-BR": "este app não diz qual é a conta",
	"ar":    "هذا التطبيق لا يذكر أي حساب",
	"az":    "bu tətbiq hansı hesab olduğunu demir",
	"bg":    "това приложение не казва кой акаунт",
	"bn":    "এই অ্যাপ কোন অ্যাকাউন্ট তা জানায় না",
	"ca":    "aquesta app no diu quin compte",
	"cs":    "tato aplikace neuvádí, který účet",
	"dv":    "މި އެޕުން ކޮން އެކައުންޓެއްކަން ނުބުނޭ",
	"el":    "αυτή η εφαρμογή δεν λέει ποιος λογαριασμός",
	"et":    "see rakendus ei ütle, milline konto",
	"he":    "האפליקציה הזו לא אומרת איזה חשבון",
	"hi":    "यह ऐप नहीं बताता कि कौन सा खाता है",
	"hr":    "ova aplikacija ne kaže koji račun",
	"hu":    "ez az app nem mondja meg, melyik fiók",
	"hy":    "այս հավելվածը չի ասում, թե որ հաշիվն է",
	"id":    "aplikasi ini tidak menyebut akun yang mana",
	"ja":    "このアプリはどのアカウントかを示しません",
	"ka":    "ეს აპი არ ამბობს, რომელი ანგარიშია",
	"km":    "កម្មវិធីនេះមិនប្រាប់ថាគណនីណាទេ",
	"ko":    "이 앱은 어떤 계정인지 알려주지 않음",
	"lo":    "ແອັບນີ້ບໍ່ບອກວ່າບັນຊີໃດ",
	"lt":    "ši programa nesako, kuri paskyra",
	"lv":    "šī lietotne nepasaka, kurš konts",
	"mk":    "оваа апликација не кажува која сметка",
	"mn":    "энэ апп аль бүртгэл болохыг хэлдэггүй",
	"ne":    "यो एपले कुन खाता हो भन्दैन",
	"ro":    "această aplicație nu spune ce cont",
	"si":    "මෙම යෙදුම කුමන ගිණුමදැයි නොකියයි",
	"dz":    "ཨེཔ་འདི་གིས་ རྩིས་ཐོ་ ག་འདི་ཨིན་ན་ མི་སླབ",
	"sk":    "táto aplikácia neuvádza, ktorý účet",
	"sl":    "ta aplikacija ne pove, kateri račun",
	"sq":    "ky aplikacion nuk thotë cila llogari",
	"sr":    "ova aplikacija ne kaže koji nalog",
	"ta":    "எந்தக் கணக்கு என்று இந்த ஆப் சொல்லவில்லை",
	"tg":    "ин барнома намегӯяд, ки кадом ҳисоб",
	"th":    "แอปนี้ไม่บอกว่าเป็นบัญชีใด",
	"tk":    "bu programma haýsy hasapdygyny aýtmaýar",
	"tr":    "bu uygulama hangi hesap olduğunu söylemiyor",
	"ur":    "یہ ایپ نہیں بتاتی کہ کون سا اکاؤنٹ ہے",
	"vi":    "ứng dụng này không cho biết tài khoản nào",
	"zh":    "此應用程式未說明是哪個帳戶",
}

// Connects is w's line for a connection made by a draft's approval, or "" where w has no words for it. own is the app's
// name as KIFF holds it, "" where it holds none: then the line says what the connection is called, app, between marks,
// since whoever runs a server may call it anything. account is "" where the app names nobody. What comes from outside is
// written as a name (named).
func (w *Words) Connects(own, app, account, tools string) string {
	if tools == "" {
		return ""
	}
	return strings.ReplaceAll(w.connecting(heldLine(connects, connectsVariant, w), own, app, account), toolsHere, tools)
}

// ConnectsAlone is Connects without the tools, for a card that names each of them on a line of its own.
func (w *Words) ConnectsAlone(own, app, account string) string {
	return w.connecting(heldLine(connectsAlone, connectsAloneVariant, w), own, app, account)
}

// toolsHere is where a line names the tools. No name from outside can hold it: a name keeps no braces (named, inMarks).
const toolsHere = "{tools}"

func (w *Words) connecting(line, own, app, account string) string {
	if own = named(own); own == "" {
		own = w.inMarks(app)
	}
	if account == "" {
		account = heldLine(accountUnsaid, accountUnsaidVariant, w)
	} else {
		account = named(account)
	}
	if line == "" || own == "" || account == "" {
		return ""
	}
	return strings.NewReplacer("{app}", own, "{account}", account).Replace(line)
}

// noAccount takes the account out of a line, with the brackets it stands in.
var noAccount = strings.NewReplacer(" ({account})", "", "({account})", "", "（{account}）", "")

// ConnectsSites is w's line for a browser that opens sites, or "" as Connects has it. A site isn't an app that keeps who's
// signed in to itself: nobody is signed in anywhere by this yes, so no account is said, nor that one is missing.
func (w *Words) ConnectsSites(sites, tools string) string {
	if tools == "" {
		return ""
	}
	return strings.ReplaceAll(w.connectingSites(heldLine(connects, connectsVariant, w), sites), toolsHere, tools)
}

// ConnectsSitesAlone is ConnectsSites without the tools, as ConnectsAlone is Connects.
func (w *Words) ConnectsSitesAlone(sites string) string {
	return w.connectingSites(heldLine(connectsAlone, connectsAloneVariant, w), sites)
}

func (w *Words) connectingSites(line, sites string) string {
	if sites = w.inMarks(sites); line == "" || sites == "" {
		return ""
	}
	return strings.ReplaceAll(noAccount.Replace(line), "{app}", sites)
}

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
	recordsOutOneVariant  = map[Lang]string{"pt-BR": "Isso envia \"%s\" para %s, então confira antes de aprovar"}
	recordsOutTwoVariant  = map[Lang]string{"pt-BR": "Isso envia \"%s\" e \"%s\" para %s, então confira antes de aprovar"}
	recordsOutManyVariant = map[Lang]string{"pt-BR": "Isso envia \"%s\" e mais %d para %s, então confira antes de aprovar"}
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
	contract.ClassMoney:        {&en: "This moves money. KIFF has learned that since you signed, so it asks you each time"},
	contract.ClassDelete:       {&en: "This deletes something. KIFF has learned that since you signed, so it asks you each time"},
	contract.ClassIrreversible: {&en: "This can't be undone. KIFF has learned that since you signed, so it asks you each time"},
}

// HeldLearnedSince is w's line for a held call of class, which KIFF took for another when its Card was signed, or "" when w has none
// yet.
func (w *Words) HeldLearnedSince(class string) string { return heldLine(learnedSince[class], nil, w) }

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
	}
)

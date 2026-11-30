package pages

// bankDataWords is the item for bank data from a connected bank, per language,
// in /privacy's categories of personal data and /tafs/privacy's list of what
// tafs collects: its label and its text. Qonto is the one bank in planque's
// catalog (deploy/guides/qonto.md), and at launch it isn't offered to customer
// accounts: planque refuses a Qonto grant or call for any account but the one
// it lists (qonto_unavailable), by sign-in and by API key alike, so nothing is
// read from a customer's bank. The item says so, about customers' banks only:
// the one listed account reads its own. Before connecting a bank opens to customers, this text changes in
// the same change to say what a taf reads there. Its wording before launch, for
// that change (with qontoScopes: organization.read for the business, its
// accounts, balances, IBANs, transactions and team; the client, invoice,
// e-invoicing, product and attachment scopes; no scope that moves money):
//
//	if you connect your bank, such as Qonto, a taf can read what you allow
//	there: your business's accounts, balances, IBANs and transactions, the
//	team members your bank lists, and your clients, client and supplier
//	invoices and credit notes with their e-invoicing status, products and
//	attachments. It can also add and change clients and draft client invoices,
//	which you send yourself. Your bank may ask you to agree that it lifts its
//	banking secrecy to share this with us. We use it only for the tafs you set
//	up. Like any tool's result, it goes to our AI provider as part of the run
//	and is kept the same way. planque asks your bank for no access that moves
//	money, and no taf can make a payment or a transfer through it. This data
//	can show other people's details, such as your customers' and suppliers';
//	KIFF processes them for you, as processor.
type bankDataItem struct{ Label, Text string }

func bankDataWords(lang string) bankDataItem {
	if w, ok := bankDataText[lang]; ok {
		return w
	}
	return bankDataText["en"]
}

var bankDataText = map[string]bankDataItem{
	"en":    {"Your bank:", "connecting a bank, such as Qonto, isn't open to customers yet. Before it opens, this item will say exactly what a taf can read there, and nothing is read from a customer's bank until then."},
	"de":    {"Deine Bank:", "Eine Bank wie Qonto zu verbinden, ist für Kunden noch nicht möglich. Bevor es möglich wird, sagt dieser Punkt genau, was ein taf dort lesen kann, und bis dahin wird nichts aus der Bank eines Kunden gelesen."},
	"es":    {"Tu banco:", "conectar un banco, por ejemplo Qonto, aún no está abierto a los clientes. Antes de que se abra, este punto dirá exactamente qué puede leer allí un taf, y hasta entonces no se lee nada del banco de ningún cliente."},
	"fr":    {"Votre banque :", "la connexion d'une banque, par exemple Qonto, n'est pas encore ouverte aux clients. Avant son ouverture, ce point dira précisément ce qu'un taf peut y lire, et rien n'est lu dans la banque d'un client d'ici là."},
	"it":    {"La tua banca:", "collegare una banca, per esempio Qonto, non è ancora aperto ai clienti. Prima che lo sia, questo punto dirà esattamente cosa può leggere lì un taf, e fino ad allora non si legge nulla dalla banca di nessun cliente."},
	"nl":    {"Je bank:", "een bank koppelen, bijvoorbeeld Qonto, is nog niet open voor klanten. Voordat het opengaat, zegt dit punt precies wat een taf daar kan lezen, en tot dan wordt er niets uit de bank van een klant gelezen."},
	"pl":    {"Twój bank:", "połączenie banku, na przykład Qonto, nie jest jeszcze dostępne dla klientów. Zanim będzie, ten punkt powie dokładnie, co taf może tam czytać, a do tego czasu nic nie jest czytane z banku żadnego klienta."},
	"pt":    {"O seu banco:", "ligar um banco, por exemplo o Qonto, ainda não está aberto aos clientes. Antes de abrir, este ponto dirá exatamente o que um taf pode ler lá, e até lá nada é lido do banco de nenhum cliente."},
	"pt-br": {"Seu banco:", "conectar um banco, por exemplo o Qonto, ainda não está aberto para clientes. Antes de abrir, este item vai dizer exatamente o que um taf pode ler lá, e até lá nada é lido do banco de nenhum cliente."},
	"ko":    {"사용자의 은행:", "Qonto 같은 은행 연결은 아직 고객에게 열려 있지 않습니다. 열리기 전에 이 항목에서 taf가 그곳에서 무엇을 읽을 수 있는지 정확히 알려 드리며, 그때까지 고객의 은행에서는 아무것도 읽지 않습니다."},
	"ja":    {"あなたの銀行：", "Qontoなどの銀行の接続は、まだお客様に提供していません。提供を始める前に、tafがそこで何を読めるかをこの項目で正確にお知らせします。それまでお客様の銀行からは何も読みません。"},
	"et":    {"Teie pank:", "panga, näiteks Qonto, ühendamine ei ole klientidele veel avatud. Enne avamist ütleb see punkt täpselt, mida taf seal lugeda saab, ja seni ei loeta ühegi kliendi pangast midagi."},
	"ar":    {"مصرفك:", "ربط مصرف، مثل Qonto، غير متاح للعملاء بعد. قبل إتاحته، سيذكر هذا البند بدقة ما يمكن لـ taf أن يقرأه هناك، ولا يُقرأ أي شيء من مصرف أي عميل حتى ذلك الحين."},
	"az":    {"Bankınız:", "Qonto kimi bankın qoşulması hələ müştərilər üçün açıq deyil. Açılmazdan əvvəl bu bənd taf-ın orada nəyi oxuya biləcəyini dəqiq bildirəcək və o vaxta qədər heç bir müştərinin bankından heç nə oxunmur."},
	"bg":    {"Вашата банка:", "свързването на банка, например Qonto, още не е отворено за клиенти. Преди да бъде отворено, тази точка ще казва точно какво може да чете taf там, а дотогава нищо не се чете от банката на клиент."},
	"bn":    {"আপনার ব্যাংক:", "Qonto-র মতো কোনো ব্যাংক সংযুক্ত করা এখনও গ্রাহকদের জন্য খোলা নয়। খোলার আগে এই অংশে ঠিক কী একটি taf সেখানে পড়তে পারে তা বলা থাকবে, আর ততদিন কোনো গ্রাহকের ব্যাংক থেকে কিছুই পড়া হয় না।"},
	"ca":    {"El vostre banc:", "connectar un banc, per exemple Qonto, encara no està obert als clients. Abans que s'obri, aquest punt dirà exactament què hi pot llegir un taf, i fins aleshores no es llegeix res del banc de cap client."},
	"cs":    {"Vaše banka:", "připojení banky, například Qonto, zatím není zákazníkům otevřené. Než se otevře, tento bod přesně řekne, co tam taf může číst, a do té doby se z banky žádného zákazníka nic nečte."},
	"dv":    {"ތިބާގެ ބޭންކު:", "Qonto ފަދަ ބޭންކެއް ގުޅުމަކީ އަދި ކަސްޓަމަރުންނަށް ހުޅުވާލާފައިވާ ކަމެއް ނޫން. ހުޅުވާލުމުގެ ކުރިން، taf އަކަށް އެތަނުން ކިޔޭނީ ކޮންކަމެއްކަން މި ބައިގައި ތަފްސީލުކޮށް ބުނާނެ، އަދި އެހިނދަކާހިސާބަށް އެއްވެސް ކަސްޓަމަރެއްގެ ބޭންކުން އެއްވެސް އެއްޗެއް ނުކިޔޭނެ."},
	"dz":    {"ཁྱོད་ཀྱི་དངུལ་ཁང་:", "Qonto བཟུམ་གྱི་དངུལ་ཁང་མཐུད་ནི་འདི་ ད་ལྟོ་ཚུན་ཚོད་ ཉོ་མཁན་ཚུ་གི་དོན་ལུ་ ཁ་ཕྱེ་མ་ཚར། ཁ་མ་ཕྱེ་བའི་ཧེ་མ་ taf གིས་ དེ་ཁར་ག་ཅི་ལྷག་ཚུགས་ག་ དོན་ཚན་འདི་ནང་ ངེས་ཏིག་སྦེ་ སླབ་འོང་། དེ་ཚུན་ཚོད་ ཉོ་མཁན་ག་གི་དངུལ་ཁང་ལས་ཡང་ ག་ཅི་ཡང་ མི་ལྷག"},
	"el":    {"Η τράπεζά σας:", "η σύνδεση μιας τράπεζας, για παράδειγμα της Qonto, δεν είναι ακόμη ανοιχτή στους πελάτες. Πριν ανοίξει, αυτό το σημείο θα λέει ακριβώς τι μπορεί να διαβάσει εκεί ένα taf, και ως τότε δεν διαβάζεται τίποτα από την τράπεζα κανενός πελάτη."},
	"he":    {"הבנק שלכם:", "חיבור בנק, למשל Qonto, עדיין אינו פתוח ללקוחות. לפני שייפתח, הסעיף הזה יאמר בדיוק מה taf יכול לקרוא שם, ועד אז לא נקרא דבר מהבנק של לקוח כלשהו."},
	"hi":    {"आपका बैंक:", "किसी बैंक, जैसे Qonto, को जोड़ना अभी ग्राहकों के लिए खुला नहीं है। खुलने से पहले यह बिंदु ठीक-ठीक बताएगा कि एक taf वहाँ क्या पढ़ सकता है, और तब तक किसी ग्राहक के बैंक से कुछ भी नहीं पढ़ा जाता।"},
	"hr":    {"Vaša banka:", "povezivanje banke, na primjer Qonto, još nije otvoreno za kupce. Prije otvaranja ova će stavka točno reći što taf ondje može čitati, a do tada se iz banke nijednog kupca ništa ne čita."},
	"hu":    {"Az Ön bankja:", "egy bank, például a Qonto összekapcsolása még nem érhető el az ügyfelek számára. Mielőtt elérhető lesz, ez a pont pontosan megmondja, mit olvashat ott egy taf, és addig egyetlen ügyfél bankjából sem olvasunk semmit."},
	"hy":    {"Ձեր բանկը.", "բանկի, օրինակ՝ Qonto-ի միացումը դեռ բաց չէ հաճախորդների համար։ Մինչ այն կբացվի, այս կետը ճշգրիտ կասի, թե taf-ը ինչ կարող է կարդալ այնտեղ, և մինչ այդ ոչ մի հաճախորդի բանկից ոչինչ չի կարդացվում։"},
	"id":    {"Bank Anda:", "menghubungkan bank, misalnya Qonto, belum dibuka untuk pelanggan. Sebelum dibuka, poin ini akan menyebutkan dengan tepat apa yang dapat dibaca taf di sana, dan sampai saat itu tidak ada yang dibaca dari bank pelanggan mana pun."},
	"ka":    {"თქვენი ბანკი:", "ბანკის, მაგალითად Qonto-ს, დაკავშირება კლიენტებისთვის ჯერ არ არის ხელმისაწვდომი. მანამდე ეს პუნქტი ზუსტად იტყვის, რისი წაკითხვა შეუძლია იქ taf-ს, და მანამდე არცერთი კლიენტის ბანკიდან არაფერი იკითხება."},
	"km":    {"ធនាគាររបស់អ្នក៖", "ការភ្ជាប់ធនាគារ ដូចជា Qonto មិនទាន់បើកសម្រាប់អតិថិជននៅឡើយទេ។ មុនពេលបើក ចំណុចនេះនឹងប្រាប់ឲ្យច្បាស់ថា taf អាចអានអ្វីខ្លះនៅទីនោះ ហើយរហូតដល់ពេលនោះ គ្មានអ្វីត្រូវបានអានពីធនាគាររបស់អតិថិជនណាម្នាក់ទេ។"},
	"lo":    {"ທະນາຄານຂອງທ່ານ:", "ການເຊື່ອມຕໍ່ທະນາຄານ ເຊັ່ນ Qonto ຍັງບໍ່ທັນເປີດໃຫ້ລູກຄ້າ. ກ່ອນເປີດ, ຂໍ້ນີ້ຈະບອກຢ່າງຊັດເຈນວ່າ taf ສາມາດອ່ານຫຍັງໄດ້ຢູ່ທີ່ນັ້ນ, ແລະຈົນກວ່າຈະຮອດເວລານັ້ນ ຈະບໍ່ມີການອ່ານຫຍັງຈາກທະນາຄານຂອງລູກຄ້າຄົນໃດເລີຍ."},
	"lt":    {"Jūsų bankas:", "banko, pavyzdžiui, „Qonto“, prijungimas klientams dar neatvertas. Prieš jį atveriant, šis punktas tiksliai nurodys, ką taf ten gali skaityti, o iki tol iš jokio kliento banko nieko neskaitoma."},
	"lv":    {"Jūsu banka:", "bankas, piemēram, Qonto, pievienošana klientiem vēl nav atvērta. Pirms tā tiks atvērta, šis punkts precīzi pateiks, ko taf tur var lasīt, un līdz tam no neviena klienta bankas nekas netiek lasīts."},
	"mk":    {"Вашата банка:", "поврзувањето банка, на пример Qonto, сè уште не е отворено за клиентите. Пред да се отвори, оваа точка точно ќе каже што може taf да чита таму, а дотогаш ништо не се чита од банката на ниеден клиент."},
	"mn":    {"Таны банк:", "Qonto зэрэг банк холбох нь харилцагчдад хараахан нээгдээгүй байна. Нээгдэхээс өмнө taf тэндээс юу уншиж болохыг энэ зүйлд яг тодорхой хэлнэ, тэр болтол ямар ч харилцагчийн банкнаас юу ч уншихгүй."},
	"ne":    {"तपाईंको बैंक:", "Qonto जस्तो बैंक जोड्ने सुविधा अझै ग्राहकहरूका लागि खुला छैन। खुल्नुअघि यो बुँदाले taf ले त्यहाँ के पढ्न सक्छ भनेर ठ्याक्कै बताउनेछ, र त्यतिन्जेल कुनै पनि ग्राहकको बैंकबाट केही पनि पढिँदैन।"},
	"ro":    {"Banca ta:", "conectarea unei bănci, de exemplu Qonto, nu este încă deschisă clienților. Înainte să se deschidă, acest punct va spune exact ce poate citi acolo un taf, iar până atunci nu se citește nimic din banca niciunui client."},
	"si":    {"ඔබේ බැංකුව:", "Qonto වැනි බැංකුවක් සම්බන්ධ කිරීම තවම පාරිභෝගිකයින්ට විවෘත කර නැත. එය විවෘත කිරීමට පෙර, taf එකකට එහි කියවිය හැක්කේ කුමක්දැයි මෙම කොටසේ නිශ්චිතව සඳහන් කරනු ඇත, එතෙක් කිසිදු පාරිභෝගිකයෙකුගේ බැංකුවකින් කිසිවක් කියවනු නොලැබේ."},
	"sk":    {"Vaša banka:", "pripojenie banky, napríklad Qonto, zatiaľ nie je zákazníkom otvorené. Pred jeho otvorením tento bod presne povie, čo tam taf môže čítať, a dovtedy sa z banky žiadneho zákazníka nič nečíta."},
	"sl":    {"Vaša banka:", "povezava banke, na primer Qonto, za stranke še ni odprta. Preden bo odprta, bo ta točka natančno povedala, kaj lahko taf tam bere, do takrat pa se iz banke nobene stranke nič ne bere."},
	"sq":    {"Banka juaj:", "lidhja e një banke, për shembull Qonto, ende nuk është e hapur për klientët. Para se të hapet, kjo pikë do të thotë saktësisht çfarë mund të lexojë atje një taf, dhe deri atëherë nuk lexohet asgjë nga banka e asnjë klienti."},
	"sr":    {"Vaša banka:", "povezivanje banke, na primer Qonto, još nije otvoreno za kupce. Pre nego što se otvori, ova stavka će tačno reći šta taf tamo može da čita, a do tada se iz banke nijednog kupca ništa ne čita."},
	"ta":    {"உங்கள் வங்கி:", "Qonto போன்ற வங்கியை இணைப்பது இன்னும் வாடிக்கையாளர்களுக்குத் திறக்கப்படவில்லை. திறக்கப்படுவதற்கு முன், ஒரு taf அங்கு என்ன படிக்க முடியும் என்பதை இந்தப் பகுதி துல்லியமாகச் சொல்லும்; அதுவரை எந்த வாடிக்கையாளரின் வங்கியிலிருந்தும் எதுவும் படிக்கப்படாது."},
	"tg":    {"Бонки шумо:", "пайваст кардани бонк, масалан Qonto, ҳоло барои мизоҷон кушода нест. Пеш аз кушода шудан, ин банд дақиқ мегӯяд, ки taf дар он ҷо чиро хонда метавонад, ва то он вақт аз бонки ягон мизоҷ чизе хонда намешавад."},
	"th":    {"ธนาคารของคุณ:", "การเชื่อมต่อธนาคาร เช่น Qonto ยังไม่เปิดให้ลูกค้าใช้ ก่อนเปิด ข้อนี้จะบอกอย่างชัดเจนว่า taf อ่านอะไรได้บ้างที่นั่น และจนถึงตอนนั้นจะไม่มีการอ่านข้อมูลใดจากธนาคารของลูกค้าเลย"},
	"tk":    {"Siziň bankyňyz:", "Qonto ýaly bankyň birikdirilmegi entek müşderiler üçin açyk däl. Açylmazdan öň bu bent taf-yň ol ýerde näme okap biljekdigini takyk aýdar, şoňa çenli hiç bir müşderiniň bankyndan hiç zat okalmaýar."},
	"tr":    {"Bankanız:", "Qonto gibi bir bankayı bağlamak henüz müşterilere açık değil. Açılmadan önce bu madde, bir taf'ın orada neyi okuyabileceğini tam olarak söyleyecek; o zamana kadar hiçbir müşterinin bankasından hiçbir şey okunmaz."},
	"ur":    {"آپ کا بینک:", "کسی بینک، جیسے Qonto، کو جوڑنا ابھی صارفین کے لیے کھلا نہیں ہے۔ کھلنے سے پہلے یہ نکتہ ٹھیک ٹھیک بتائے گا کہ ایک taf وہاں کیا پڑھ سکتا ہے، اور تب تک کسی صارف کے بینک سے کچھ نہیں پڑھا جاتا۔"},
	"vi":    {"Ngân hàng của bạn:", "việc kết nối ngân hàng, chẳng hạn Qonto, chưa mở cho khách hàng. Trước khi mở, mục này sẽ nói chính xác một taf có thể đọc gì ở đó, và cho đến lúc đó, không có gì được đọc từ ngân hàng của bất kỳ khách hàng nào."},
	"zh":    {"您的銀行：", "連接銀行（例如 Qonto）尚未對客戶開放。開放之前，本項會準確說明 taf 能在那裡讀取哪些內容；在那之前，不會從任何客戶的銀行讀取任何資料。"},
}

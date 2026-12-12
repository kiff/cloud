package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// DataExportShown is true once the apps' Download my data row (tafs's
// TAFS_DATA_EXPORT) is offered: /tafs/privacy then names it in Your rights,
// in place of Export my chats, and says in How long we keep it that the
// download and the record of the request go 24 hours after it was asked for.
// It's page first: data_export.json turns true, and its deploy is live,
// before TAFS_DATA_EXPORT is on for anyone, and only once every part of the
// download is live (tafs cloud's job, kiff/agents' exports, and planque's
// approvals and admin part). While it's false, the page reads as before.
var DataExportShown = mustDataExport(dataExportJSON)

//go:embed data_export.json
var dataExportJSON []byte

func mustDataExport(b []byte) bool {
	var v struct {
		Shown *bool `json:"shown"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil || v.Shown == nil || d.More() {
		panic("pages: data_export.json: want {\"shown\": true|false}")
	}
	return *v.Shown
}

type dataExportItem struct{ Rights, Kept string }

// dataExportText is, per language, what /tafs/privacy says of Download my
// data. Each line rests on the code: the download holds a person's chats and
// notes (each attached file by name, type and size, not the file), their
// approvals and devices, and what their role lets them see of the account's
// tafs, Cards and connections; the file and the record of the request are
// kept 24 hours from the tap (tafs cloud's DATA_EXPORT_KEPT_MS, kiff/agents'
// exports.Kept), then deleted automatically by the store's own expiry (S3's
// lifecycle rule, DynamoDB's TTL), which can take a few days.
var dataExportText = map[string]dataExportItem{
	"ar": {
		Rights: "وفي التطبيق، يمنحك الحساب ← تنزيل بياناتي محادثاتك وملاحظاتك، وموافقاتك وأجهزتك، وما يتيح لك دورك رؤيته من tafs الحساب والـ Cards والاتصالات، في تنزيل واحد.",
		Kept:   "التنزيل الذي تطلبه عبر تنزيل بياناتي: الملف وسجل طلبك، لمدة 24 ساعة من وقت طلبك، ثم يُحذفان تلقائيًا خلال أيام قليلة.",
	},
	"az": {
		Rights: "Tətbiqdə Hesab → Məlumatlarımı endir söhbətlərinizi və qeydlərinizi, təsdiqlərinizi və cihazlarınızı, həmçinin rolunuzun hesabın taf-larından, Card-larından və qoşulmalarından görməyə imkan verdiklərini bir endirmədə verir.",
		Kept:   "Məlumatlarımı endir ilə istədiyiniz endirmə: fayl və sorğunuzun qeydi, istədiyiniz andan 24 saat, sonra bir neçə gün ərzində avtomatik silinir.",
	},
	"bg": {
		Rights: "В приложението Акаунт → Изтегляне на моите данни ви дава в едно изтегляне вашите чатове и бележки, вашите одобрения и устройства и това, което ролята ви позволява да виждате от tafs, Cards и връзките на акаунта.",
		Kept:   "Изтегляне, което поискате с Изтегляне на моите данни: файлът и записът за заявката ви, 24 часа от момента на заявката, след което се изтриват автоматично в рамките на няколко дни.",
	},
	"bn": {
		Rights: "অ্যাপে অ্যাকাউন্ট → ‘আমার ডেটা ডাউনলোড করুন’ এক ডাউনলোডে আপনাকে দেয় আপনার চ্যাট ও নোট, আপনার অনুমোদন ও ডিভাইস, এবং অ্যাকাউন্টের taf, Card ও সংযোগের যতটুকু আপনার ভূমিকা আপনাকে দেখতে দেয়।",
		Kept:   "‘আমার ডেটা ডাউনলোড করুন’ দিয়ে চাওয়া ডাউনলোড: ফাইল এবং আপনার অনুরোধের রেকর্ড, চাওয়ার সময় থেকে 24 ঘণ্টা, তারপর কয়েক দিনের মধ্যে স্বয়ংক্রিয়ভাবে মুছে ফেলা হয়।",
	},
	"ca": {
		Rights: "A l'aplicació, Compte → Baixa les meves dades us dona, en una sola baixada, els vostres xats i notes, les vostres aprovacions i dispositius, i el que el vostre rol us deixa veure dels taf, les Card i les connexions del compte.",
		Kept:   "Una baixada que demaneu amb Baixa les meves dades: el fitxer i el registre de la vostra sol·licitud, 24 hores des que la vau demanar, i després s'esborren automàticament en pocs dies.",
	},
	"cs": {
		Rights: "V aplikaci vám Účet → Stáhnout moje data dá v jednom stažení vaše chaty a poznámky, vaše schválení a zařízení a to, co vám vaše role dovoluje vidět z tafů, Card a připojení účtu.",
		Kept:   "Stažení, o které požádáte přes Stáhnout moje data: soubor a záznam o vaší žádosti, 24 hodin od žádosti, potom se automaticky smažou během několika dní.",
	},
	"de": {
		Rights: "In der App gibt dir Konto → Meine Daten herunterladen in einem Download deine Chats und Notizen, deine Genehmigungen und Geräte und das, was deine Rolle dich von den tafs, Cards und Verbindungen des Kontos sehen lässt.",
		Kept:   "Ein Download, den du mit Meine Daten herunterladen anforderst: die Datei und der Eintrag deiner Anfrage, 24 Stunden ab der Anfrage, dann innerhalb weniger Tage automatisch gelöscht.",
	},
	"dv": {
		Rights: "އެޕްގައި، އެކައުންޓް → އަހަރެންގެ ޑޭޓާ ޑައުންލޯޑް ކުރޭ އިން، އެއް ޑައުންލޯޑެއްގައި ތިބާއަށް ދެއެވެ: ތިބާގެ ބަހުސްތަކާއި ނޯޓުތައް، ތިބާގެ އެޕްރޫވަލްތަކާއި ޑިވައިސްތައް، އަދި އެކައުންޓުގެ tafs، Cards އަދި ކަނެކްޝަންތަކުން ތިބާގެ ރޯލަށް ފެންނަން ދޫކޮށްދޭ ކަންތައްތައް.",
		Kept:   "އަހަރެންގެ ޑޭޓާ ޑައުންލޯޑް ކުރޭ އިން އެދޭ ޑައުންލޯޑެއް: ފައިލާއި ތިބާގެ އެދުމުގެ ރެކޯޑު، އެދުނު ވަގުތުން ފެށިގެން 24 ގަޑިއިރު، ދެން ދުވަސް ކިހާވަރެއްގެ ތެރޭގައި އޮޓޯމެޓިކުން ފޮހެލެވެއެވެ.",
	},
	"dz": {
		Rights: "ཨེཔ་ནང་ རྩིས་ཐོ་ → ངའི་གནད་སྡུད་ཕབ་ལེན་འབད་ ཟེར་མི་གིས་ ཕབ་ལེན་གཅིག་ནང་ ཁྱོད་ལུ་ ཁྱོད་རང་གི་གྲོས་ཚོགས་དང་ དྲན་ཐོ་ཚུ་ ཁྱོད་ཀྱི་ཆོག་ཐམ་དང་ཐབས་འཕྲུལ་ཚུ་ དེ་ལས་ རྩིས་ཐོ་གི་ tafs དང་ Cards མཐུད་ལམ་ཚུ་ལས་ ཁྱོད་ཀྱི་འགན་ཁུར་གྱིས་བལྟ་ཚུགས་མི་ཚུ་བྱིནམ་ཨིན།",
		Kept:   "ངའི་གནད་སྡུད་ཕབ་ལེན་འབད་ ཟེར་མི་གིས་ཞུ་བའི་ཕབ་ལེན་: ཡིག་སྣོད་དང་ ཁྱོད་ཀྱི་ཞུ་བའི་དྲན་ཐོ་ ཞུ་བ་ཕུལ་བའི་དུས་ལས་ཆུ་ཚོད་ 24 དེ་ལས་ ཉིནམ་ཁ་ཙམ་གྱི་ནང་ རང་བཞིན་གྱིས་བཏོན་གཏངམ་ཨིན།",
	},
	"el": {
		Rights: "Στην εφαρμογή, το Λογαριασμός → Λήψη των δεδομένων μου σάς δίνει σε μία λήψη τις συνομιλίες και τις σημειώσεις σας, τις εγκρίσεις και τις συσκευές σας, και ό,τι σας επιτρέπει ο ρόλος σας να βλέπετε από τα tafs, τα Cards και τις συνδέσεις του λογαριασμού.",
		Kept:   "Μια λήψη που ζητάτε με τη Λήψη των δεδομένων μου: το αρχείο και η καταγραφή του αιτήματός σας, 24 ώρες από τη στιγμή που το ζητήσατε, και μετά διαγράφονται αυτόματα μέσα σε λίγες ημέρες.",
	},
	"en": {
		Rights: "In the app, Account → Download my data gives you your chats and notes, your approvals and devices, and what your role lets you see of the account's tafs, Cards and connections, in one download.",
		Kept:   "A download you ask for with Download my data: the file and the record of your request, 24 hours from when you asked, then deleted automatically, within a few days.",
	},
	"es": {
		Rights: "En la app, Cuenta → Descargar mis datos te da, en una sola descarga, tus chats y notas, tus aprobaciones y dispositivos, y lo que tu rol te deja ver de los tafs, las Cards y las conexiones de la cuenta.",
		Kept:   "Una descarga que pides con Descargar mis datos: el archivo y el registro de tu solicitud, 24 horas desde que la pediste, y luego se borran automáticamente en unos pocos días.",
	},
	"et": {
		Rights: "Rakenduses annab Konto → Laadi minu andmed alla teile ühes allalaadimises teie vestlused ja märkmed, teie kinnitused ja seadmed ning selle, mida teie roll lubab teil näha konto tafidest, Cardidest ja ühendustest.",
		Kept:   "Allalaadimine, mille küsite valikuga Laadi minu andmed alla: fail ja teie päringu kirje, 24 tundi küsimisest, seejärel kustutatakse automaatselt mõne päeva jooksul.",
	},
	"fr": {
		Rights: "Dans l'app, Compte → Télécharger mes données vous donne, en un seul téléchargement, vos chats et vos notes, vos approbations et vos appareils, et ce que votre rôle vous permet de voir des tafs, des Cards et des connexions du compte.",
		Kept:   "Un téléchargement demandé avec Télécharger mes données : le fichier et la trace de votre demande, 24 heures à partir de la demande, puis supprimés automatiquement en quelques jours.",
	},
	"he": {
		Rights: "באפליקציה, חשבון ← הורדת הנתונים שלי נותן בהורדה אחת את השיחות וההערות שלכם, את האישורים וההתקנים שלכם, ואת מה שהתפקיד שלכם מאפשר לכם לראות מה-taf, ה-Card והחיבורים של החשבון.",
		Kept:   "הורדה שמבקשים דרך הורדת הנתונים שלי: הקובץ ותיעוד הבקשה, 24 שעות מרגע הבקשה, ואז הם נמחקים אוטומטית בתוך כמה ימים.",
	},
	"hi": {
		Rights: "ऐप में, खाता → मेरा डेटा डाउनलोड करें एक डाउनलोड में आपको आपकी चैट और नोट, आपकी मंज़ूरियाँ और डिवाइस, और खाते के taf, Card और कनेक्शन में से जितना आपकी भूमिका आपको देखने देती है, देता है।",
		Kept:   "मेरा डेटा डाउनलोड करें से माँगा गया डाउनलोड: फ़ाइल और आपके अनुरोध का रिकॉर्ड, माँगने के समय से 24 घंटे, फिर कुछ ही दिनों में अपने आप हटा दिए जाते हैं।",
	},
	"hr": {
		Rights: "U aplikaciji opcija Račun → Preuzmi moje podatke daje vam u jednom preuzimanju vaše razgovore i bilješke, vaša odobrenja i uređaje te ono što vam vaša uloga dopušta vidjeti od tafova, Cardova i veza računa.",
		Kept:   "Preuzimanje koje zatražite opcijom Preuzmi moje podatke: datoteka i zapis o vašem zahtjevu, 24 sata od zahtjeva, a zatim se automatski brišu u roku od nekoliko dana.",
	},
	"hu": {
		Rights: "Az alkalmazásban a Fiók → Adataim letöltése menüpont egyetlen letöltésben adja oda a saját csevegéseit és jegyzeteit, jóváhagyásait és eszközeit, valamint mindazt, amit a szerepköre megenged látnia a fiók tafjaiból, Cardjaiból és kapcsolataiból.",
		Kept:   "Az Adataim letöltése menüponttal kért letöltés: a fájl és a kérése nyilvántartása, a kéréstől számított 24 óráig, utána néhány napon belül automatikusan törlődnek.",
	},
	"hy": {
		Rights: "Հավելվածում Հաշիվ → Ներբեռնել իմ տվյալները մեկ ներբեռնումով տալիս է ձեր զրույցներն ու նշումները, ձեր հաստատումներն ու սարքերը, և այն, ինչ ձեր դերը թույլ է տալիս տեսնել հաշվի taf-երից, Card-երից և կապերից։",
		Kept:   "Ներբեռնել իմ տվյալները կետով խնդրված ներբեռնում՝ ֆայլը և ձեր հարցման գրառումը, խնդրելու պահից 24 ժամ, ապա ինքնաշխատ ջնջվում են մի քանի օրվա ընթացքում։",
	},
	"id": {
		Rights: "Di aplikasi, Akun → Unduh data saya memberi Anda, dalam satu unduhan, obrolan dan catatan Anda, persetujuan dan perangkat Anda, serta apa yang boleh Anda lihat sesuai peran Anda dari tafs, Card, dan koneksi akun.",
		Kept:   "Unduhan yang Anda minta dengan Unduh data saya: file dan catatan permintaan Anda, 24 jam sejak Anda memintanya, lalu dihapus otomatis dalam beberapa hari.",
	},
	"it": {
		Rights: "Nell'app, Account → Scarica i miei dati ti dà, in un unico download, le tue chat e note, le tue approvazioni e i tuoi dispositivi, e ciò che il tuo ruolo ti permette di vedere dei tafs, delle Card e dei collegamenti dell'account.",
		Kept:   "Un download che chiedi con Scarica i miei dati: il file e la registrazione della tua richiesta, 24 ore da quando l'hai chiesto, poi eliminati automaticamente entro pochi giorni.",
	},
	"ja": {
		Rights: "アプリでは、アカウント → データをダウンロードで、チャットとメモ、承認とデバイス、そしてアカウントのtafs、Card、接続のうちあなたの役割で見られるものを、ひとつのダウンロードで受け取れます。",
		Kept:   "データをダウンロードで依頼したダウンロード：ファイルと依頼の記録。依頼から24時間保管し、その後数日以内に自動的に削除します。",
	},
	"ka": {
		Rights: "აპში, ანგარიში → ჩემი მონაცემების ჩამოტვირთვა ერთ ჩამოტვირთვაში გაძლევთ თქვენს ჩატებსა და ჩანაწერებს, თქვენს დამტკიცებებსა და მოწყობილობებს, და იმას, რისი ნახვის უფლებასაც თქვენი როლი გაძლევთ ანგარიშის taf-ებიდან, Card-ებიდან და კავშირებიდან.",
		Kept:   "ჩამოტვირთვა, რომელსაც ჩემი მონაცემების ჩამოტვირთვით ითხოვთ: ფაილი და თქვენი მოთხოვნის ჩანაწერი, მოთხოვნიდან 24 საათი, შემდეგ ავტომატურად იშლება რამდენიმე დღეში.",
	},
	"km": {
		Rights: "នៅក្នុងកម្មវិធី គណនី → ទាញយកទិន្នន័យរបស់ខ្ញុំ ផ្តល់ឱ្យអ្នកក្នុងការទាញយកតែមួយ នូវការសន្ទនា និងកំណត់ត្រារបស់អ្នក ការអនុម័ត និងឧបករណ៍របស់អ្នក និងអ្វីដែលតួនាទីរបស់អ្នកអនុញ្ញាតឱ្យអ្នកមើលពី taf, Card និងការតភ្ជាប់របស់គណនី។",
		Kept:   "ការទាញយកដែលអ្នកស្នើតាម ទាញយកទិន្នន័យរបស់ខ្ញុំ៖ ឯកសារ និងកំណត់ត្រានៃសំណើរបស់អ្នក រយៈពេល 24 ម៉ោងពីពេលអ្នកស្នើ បន្ទាប់មកត្រូវលុបដោយស្វ័យប្រវត្តិក្នុងរយៈពេលពីរបីថ្ងៃ។",
	},
	"ko": {
		Rights: "앱에서는 계정 → 내 데이터 다운로드로 이용자 본인의 채팅과 메모, 승인과 기기, 그리고 계정의 tafs, Card, 연결 중 본인의 역할로 볼 수 있는 내용을 한 번에 다운로드할 수 있습니다.",
		Kept:   "내 데이터 다운로드로 요청한 다운로드: 파일과 요청 기록, 요청한 때부터 24시간, 그 후 며칠 내에 자동으로 삭제됩니다.",
	},
	"lo": {
		Rights: "ໃນແອັບ, ບັນຊີ → ດາວໂຫຼດຂໍ້ມູນຂອງຂ້ອຍ ໃຫ້ທ່ານໃນການດາວໂຫຼດດຽວ ການສົນທະນາ ແລະ ບັນທຶກຂອງທ່ານ, ການອະນຸມັດ ແລະ ອຸປະກອນຂອງທ່ານ, ແລະ ສິ່ງທີ່ບົດບາດຂອງທ່ານອະນຸຍາດໃຫ້ເຫັນຈາກ taf, Card ແລະ ການເຊື່ອມຕໍ່ຂອງບັນຊີ.",
		Kept:   "ການດາວໂຫຼດທີ່ທ່ານຂໍຜ່ານ ດາວໂຫຼດຂໍ້ມູນຂອງຂ້ອຍ: ໄຟລ໌ ແລະ ບັນທຶກຄຳຂໍຂອງທ່ານ, 24 ຊົ່ວໂມງນັບແຕ່ທ່ານຂໍ, ຈາກນັ້ນຈະຖືກລຶບອັດຕະໂນມັດພາຍໃນສອງສາມມື້.",
	},
	"lt": {
		Rights: "Programėlėje „Paskyra“ → „Atsisiųsti mano duomenis“ viename atsisiuntime pateikia jūsų pokalbius ir pastabas, jūsų patvirtinimus ir įrenginius bei tai, ką jūsų vaidmuo leidžia matyti iš paskyros taf, Card ir ryšių.",
		Kept:   "Atsisiuntimas, kurio paprašote per „Atsisiųsti mano duomenis“: failas ir jūsų užklausos įrašas, 24 valandas nuo užklausos, paskui automatiškai ištrinami per kelias dienas.",
	},
	"lv": {
		Rights: "Lietotnē Konts → Lejupielādēt manus datus vienā lejupielādē dod jūsu sarunas un piezīmes, jūsu apstiprinājumus un ierīces, un to, ko jūsu loma ļauj jums redzēt no konta taf, Card un savienojumiem.",
		Kept:   "Lejupielāde, ko pieprasāt ar Lejupielādēt manus datus: fails un jūsu pieprasījuma ieraksts, 24 stundas no pieprasījuma, pēc tam tiek automātiski dzēsti dažu dienu laikā.",
	},
	"mk": {
		Rights: "Во апликацијата, Сметка → Преземи ги моите податоци ви ги дава во едно преземање вашите разговори и белешки, вашите одобрувања и уреди, и она што вашата улога ви дозволува да го гледате од tafовите, Card и врските на сметката.",
		Kept:   "Преземање што го барате со Преземи ги моите податоци: датотеката и записот за вашето барање, 24 часа од барањето, потоа автоматски се бришат за неколку дена.",
	},
	"mn": {
		Rights: "Аппад Бүртгэл → Миний өгөгдлийг татах нь таны чат, тэмдэглэл, таны зөвшөөрөл, төхөөрөмж, мөн бүртгэлийн taf, Card, холболтоос таны үүрэг харахыг зөвшөөрсөн бүхнийг нэг таталтаар өгнө.",
		Kept:   "Миний өгөгдлийг татах-аар хүссэн таталт: файл болон таны хүсэлтийн бүртгэл, хүссэнээс хойш 24 цаг, дараа нь хэдхэн хоногийн дотор автоматаар устгагдана.",
	},
	"ne": {
		Rights: "एपमा, खाता → मेरो डेटा डाउनलोड गर्नुहोस् ले एउटै डाउनलोडमा तपाईंका च्याट र टिपोट, तपाईंका स्वीकृति र उपकरणहरू, र खाताका taf, Card र जडानमध्ये तपाईंको भूमिकाले देख्न दिने सबै दिन्छ।",
		Kept:   "मेरो डेटा डाउनलोड गर्नुहोस् बाट माग्नुभएको डाउनलोड: फाइल र तपाईंको अनुरोधको अभिलेख, माग्नुभएदेखि 24 घण्टा, त्यसपछि केही दिनभित्र स्वतः मेटाइन्छ।",
	},
	"nl": {
		Rights: "In de app geeft Account → Mijn gegevens downloaden je in één download je chats en notities, je goedkeuringen en apparaten, en wat je rol je laat zien van de tafs, Cards en koppelingen van het account.",
		Kept:   "Een download die je vraagt met Mijn gegevens downloaden: het bestand en de vastlegging van je verzoek, 24 uur vanaf je verzoek, daarna binnen een paar dagen automatisch verwijderd.",
	},
	"pl": {
		Rights: "W aplikacji Konto → Pobierz moje dane daje Ci w jednym pobraniu Twoje czaty i notatki, Twoje zatwierdzenia i urządzenia oraz to, co Twoja rola pozwala Ci widzieć z tafs, Card i połączeń konta.",
		Kept:   "Pobranie, o które prosisz przez Pobierz moje dane: plik i zapis Twojej prośby, 24 godziny od prośby, potem są automatycznie usuwane w ciągu kilku dni.",
	},
	"pt": {
		Rights: "Na app, Conta → Transferir os meus dados dá-lhe, numa só transferência, os seus chats e notas, as suas aprovações e dispositivos, e o que a sua função lhe permite ver dos tafs, Cards e ligações da conta.",
		Kept:   "Uma transferência que pede com Transferir os meus dados: o ficheiro e o registo do seu pedido, 24 horas a partir do pedido, depois apagados automaticamente em poucos dias.",
	},
	"pt-br": {
		Rights: "No app, Conta → Baixar meus dados te dá, em um só download, os seus chats e notas, as suas aprovações e dispositivos, e o que a sua função deixa você ver dos tafs, Cards e conexões da conta.",
		Kept:   "Um download que você pede com Baixar meus dados: o arquivo e o registro do seu pedido, 24 horas a partir do pedido, depois apagados automaticamente em poucos dias.",
	},
	"ro": {
		Rights: "În aplicație, Cont → Descărcați datele mele vă oferă, într-o singură descărcare, conversațiile și notițele dumneavoastră, aprobările și dispozitivele dumneavoastră, și ce vă lasă rolul să vedeți din tafurile, Cardurile și conexiunile contului.",
		Kept:   "O descărcare pe care o cereți cu Descărcați datele mele: fișierul și înregistrarea cererii dumneavoastră, 24 de ore de la cerere, apoi șterse automat în câteva zile.",
	},
	"si": {
		Rights: "යෙදුමේ, ගිණුම → මගේ දත්ත බාගන්න මඟින් එක් බාගැනීමකින් ඔබේ සංවාද සහ සටහන්, ඔබේ අනුමැතීන් සහ උපාංග, සහ ගිණුමේ tafs, Cards සහ සම්බන්ධතා අතරින් ඔබේ භූමිකාවට බැලීමට ඉඩ දෙන දේ ලබා දෙයි.",
		Kept:   "මගේ දත්ත බාගන්න මඟින් ඔබ ඉල්ලන බාගැනීමක්: ගොනුව සහ ඔබේ ඉල්ලීමේ වාර්තාව, ඉල්ලූ මොහොතේ සිට පැය 24ක්, ඉන්පසු දින කිහිපයක් ඇතුළත ස්වයංක්‍රීයව මකා දමයි.",
	},
	"sk": {
		Rights: "V aplikácii vám Účet → Stiahnuť moje údaje dá v jednom stiahnutí vaše chaty a poznámky, vaše schválenia a zariadenia a to, čo vám vaša rola dovoľuje vidieť z tafov, Card a pripojení účtu.",
		Kept:   "Stiahnutie, o ktoré požiadate cez Stiahnuť moje údaje: súbor a záznam o vašej žiadosti, 24 hodín od žiadosti, potom sa automaticky vymažú v priebehu niekoľkých dní.",
	},
	"sl": {
		Rights: "V aplikaciji vam Račun → Prenesi moje podatke v enem prenosu da vaše klepete in zapiske, vaše odobritve in naprave ter tisto, kar vam vaša vloga dovoli videti od tafov, Card in povezav računa.",
		Kept:   "Prenos, ki ga zahtevate s Prenesi moje podatke: datoteka in zapis vaše zahteve, 24 ur od zahteve, nato se samodejno izbrišeta v nekaj dneh.",
	},
	"sq": {
		Rights: "Në aplikacion, Llogaria → Shkarkoni të dhënat e mia ju jep, në një shkarkim të vetëm, bisedat dhe shënimet tuaja, miratimet dhe pajisjet tuaja, dhe çfarë ju lejon roli juaj të shihni nga tafs-et, Card-et dhe lidhjet e llogarisë.",
		Kept:   "Një shkarkim që e kërkoni me Shkarkoni të dhënat e mia: skedari dhe regjistrimi i kërkesës suaj, 24 orë nga kërkesa, pastaj fshihen automatikisht brenda pak ditësh.",
	},
	"sr": {
		Rights: "U aplikaciji, Nalog → Preuzmi moje podatke vam daje u jednom preuzimanju vaše razgovore i beleške, vaša odobrenja i uređaje i ono što vam vaša uloga dozvoljava da vidite od tafova, Cardova i veza naloga.",
		Kept:   "Preuzimanje koje zatražite opcijom Preuzmi moje podatke: datoteka i zapis o vašem zahtevu, 24 sata od zahteva, a zatim se automatski brišu u roku od nekoliko dana.",
	},
	"ta": {
		Rights: "செயலியில், கணக்கு → என் தரவைப் பதிவிறக்கு ஒரே பதிவிறக்கத்தில் உங்கள் உரையாடல்கள், குறிப்புகள், உங்கள் ஒப்புதல்கள், சாதனங்கள், கணக்கின் tafs, Cards, இணைப்புகளில் உங்கள் பங்கு பார்க்க அனுமதிப்பவை ஆகியவற்றைத் தருகிறது.",
		Kept:   "என் தரவைப் பதிவிறக்கு மூலம் நீங்கள் கேட்கும் பதிவிறக்கம்: கோப்பும் உங்கள் கோரிக்கையின் பதிவும், கேட்ட நேரத்திலிருந்து 24 மணிநேரம், பின்னர் சில நாட்களுக்குள் தானாக நீக்கப்படும்.",
	},
	"tg": {
		Rights: "Дар барнома Ҳисоб → Боргирии маълумоти ман дар як боргирӣ ба шумо сӯҳбатҳо ва ёддоштҳои шумо, тасдиқҳо ва дастгоҳҳои шумо ва он чиро медиҳад, ки нақши шумо аз tafs, Cards ва пайвастҳои ҳисоб дидан иҷозат медиҳад.",
		Kept:   "Боргирие, ки бо Боргирии маълумоти ман мепурсед: файл ва сабти дархости шумо, 24 соат аз лаҳзаи дархост, баъд дар давоми чанд рӯз худкор нест карда мешаванд.",
	},
	"th": {
		Rights: "ในแอป บัญชี → ดาวน์โหลดข้อมูลของฉัน ให้แชตและบันทึกของคุณ การอนุมัติและอุปกรณ์ของคุณ และสิ่งที่บทบาทของคุณให้ดูได้จาก taf, Card และการเชื่อมต่อของบัญชี ในการดาวน์โหลดครั้งเดียว",
		Kept:   "การดาวน์โหลดที่คุณขอผ่าน ดาวน์โหลดข้อมูลของฉัน: ไฟล์และบันทึกคำขอของคุณ 24 ชั่วโมงนับจากที่ขอ จากนั้นจะถูกลบโดยอัตโนมัติภายในไม่กี่วัน",
	},
	"tk": {
		Rights: "Programmada Hasap → Maglumatlarymy ýükläp al size bir ýüklemede söhbetdeşlikleriňizi we bellikleriňizi, tassyklamalaryňyzy we enjamlaryňyzy, şeýle hem rolüňiziň hasabyň tafs-laryndan, Card-laryndan we birikmelerinden görmäge rugsat berýän zatlaryny berýär.",
		Kept:   "Maglumatlarymy ýükläp al arkaly soraýan ýüklemäňiz: faýl we haýyşyňyzyň ýazgysy, soran wagtyňyzdan 24 sagat, soň birnäçe günüň içinde awtomatiki pozulýar.",
	},
	"tr": {
		Rights: "Uygulamada Hesap → Verilerimi indir, tek bir indirmede size sohbetlerinizi ve notlarınızı, onaylarınızı ve cihazlarınızı, ayrıca rolünüzün hesabın tafs'larından, Card'larından ve bağlantılarından görmenize izin verdiklerini verir.",
		Kept:   "Verilerimi indir ile istediğiniz indirme: dosya ve isteğinizin kaydı, istediğiniz andan itibaren 24 saat, sonra birkaç gün içinde otomatik olarak silinir.",
	},
	"ur": {
		Rights: "ایپ میں، اکاؤنٹ ← میرا ڈیٹا ڈاؤن لوڈ کریں ایک ڈاؤن لوڈ میں آپ کو آپ کی چیٹس اور نوٹس، آپ کی منظوریاں اور ڈیوائسز، اور اکاؤنٹ کے tafs، Cards اور کنکشنز میں سے جو کچھ آپ کا کردار آپ کو دیکھنے دیتا ہے، دیتا ہے۔",
		Kept:   "میرا ڈیٹا ڈاؤن لوڈ کریں سے مانگا گیا ڈاؤن لوڈ: فائل اور آپ کی درخواست کا ریکارڈ، مانگنے کے وقت سے 24 گھنٹے، پھر چند دنوں کے اندر خود بخود حذف کر دیے جاتے ہیں۔",
	},
	"vi": {
		Rights: "Trong ứng dụng, Tài khoản → Tải xuống dữ liệu của tôi cho bạn, trong một lần tải xuống, các cuộc trò chuyện và ghi chú của bạn, các phê duyệt và thiết bị của bạn, cùng những gì vai trò của bạn cho phép bạn xem về các taf, Card và kết nối của tài khoản.",
		Kept:   "Bản tải xuống bạn yêu cầu bằng Tải xuống dữ liệu của tôi: tệp và bản ghi yêu cầu của bạn, 24 giờ kể từ lúc bạn yêu cầu, sau đó tự động bị xóa trong vòng vài ngày.",
	},
	"zh": {
		Rights: "在應用程式中，「帳號」→「下載我的資料」會一次下載您的對話和備註，您的核准和裝置，以及您的角色可查看的帳號 taf、Card 和連線。",
		Kept:   "透過「下載我的資料」要求的下載：檔案與您的要求紀錄，自要求時起保留 24 小時，之後在幾天內自動刪除。",
	},
}

// dataExportWords is lang's Download my data lines, English when lang has none.
func dataExportWords(lang string) dataExportItem {
	if w, ok := dataExportText[lang]; ok {
		return w
	}
	return dataExportText["en"]
}

// dataExportNow is each page's sentence about exporting chats as it reads
// today, shown until the switch is on.
var dataExportNow = map[string]string{
	"ar":    "وفي التطبيق، يحمّل الحساب ← تصدير محادثاتي محادثاتك وملاحظاتك أنت.",
	"az":    "Tətbiqdə Hesab → Söhbətlərimi ixrac et öz söhbətlərinizi və qeydlərinizi yükləyir.",
	"bg":    "В приложението Акаунт → Експортиране на моите чатове изтегля вашите собствени чатове и бележки.",
	"bn":    "অ্যাপে অ্যাকাউন্ট → ‘আমার চ্যাট এক্সপোর্ট করুন’ আপনার নিজের চ্যাট ও নোট ডাউনলোড করে।",
	"ca":    "A l'aplicació, Compte → Exporta els meus xats baixa els vostres xats i notes.",
	"cs":    "V aplikaci si v části Účet → Exportovat mé chaty stáhnete své vlastní chaty a poznámky.",
	"de":    "In der App lädt Konto → Meine Chats exportieren deine eigenen Chats und Notizen herunter.",
	"dv":    "އެޕްގައި، އެކައުންޓް → ބަހުސްތައް އެކްސްޕޯޓް ކުރޭ އިން ތިބާގެ އަމިއްލަ ބަހުސްތަކާއި ނޯޓުތައް ޑައުންލޯޑް ކުރެއެވެ.",
	"dz":    "ཨེཔ་ནང་ རྩིས་ཐོ་ → ངའི་གྲོས་ཚོགས་ཚུ་ཕྱིར་འདྲེན་འབད་ ཁྱོད་རང་གི་གྲོས་ཚོགས་དང་དྲན་ཐོ་ཚུ་ཕབ་ལེན་འབད།",
	"el":    "Στην εφαρμογή, το Λογαριασμός → Εξαγωγή των συνομιλιών μου κατεβάζει τις δικές σας συνομιλίες και σημειώσεις.",
	"en":    "In the app, Account → Export my chats downloads your own chats and notes.",
	"es":    "En la app, Cuenta → Exportar mis chats descarga tus propios chats y notas.",
	"et":    "Rakenduses laadib Konto → Ekspordi minu vestlused alla teie enda vestlused ja märkmed.",
	"fr":    "Dans l'app, Compte → Exporter mes chats télécharge vos propres chats et vos notes.",
	"he":    "באפליקציה, חשבון ← ייצוא השיחות שלי מוריד את השיחות וההערות שלכם.",
	"hi":    "ऐप में, खाता → मेरी चैट निर्यात करें आपकी अपनी चैट और नोट डाउनलोड करता है।",
	"hr":    "U aplikaciji opcija Račun → Izvezi moje razgovore preuzima vaše vlastite razgovore i bilješke.",
	"hu":    "Az alkalmazásban a Fiók → Csevegéseim exportálása menüpont letölti a saját csevegéseit és jegyzeteit.",
	"hy":    "Հավելվածում Հաշիվ → Արտահանել իմ զրույցները ներբեռնում է ձեր սեփական զրույցներն ու նշումները։",
	"id":    "Di aplikasi, Akun → Ekspor obrolan saya mengunduh percakapan dan catatan Anda sendiri.",
	"it":    "Nell'app, Account → Esporta le mie chat scarica le tue chat e le tue note.",
	"ja":    "アプリでは、アカウント → チャットをエクスポートで、あなた自身のチャットとメモをダウンロードできます。",
	"ka":    "აპში, ანგარიში → ჩემი ჩატების ექსპორტი ჩამოტვირთავს თქვენს საკუთარ საუბრებსა და ჩანაწერებს.",
	"km":    "នៅក្នុងកម្មវិធី គណនី → នាំចេញការសន្ទនារបស់ខ្ញុំ ទាញយកការជជែក និងកំណត់ត្រារបស់អ្នកផ្ទាល់។",
	"ko":    "앱에서는 계정 → 내 채팅 내보내기로 이용자 본인의 채팅과 메모를 다운로드할 수 있습니다.",
	"lo":    "ໃນແອັບ, ບັນຊີ → ສົ່ງອອກການສົນທະນາຂອງຂ້ອຍ ດາວໂຫຼດການສົນທະນາ ແລະ ບັນທຶກຂອງທ່ານເອງ.",
	"lt":    "Programėlėje „Paskyra“ → „Eksportuoti mano pokalbius“ atsisiunčia jūsų pačių pokalbius ir pastabas.",
	"lv":    "Lietotnē Konts → Eksportēt manas sarunas lejupielādē jūsu pašu sarunas un piezīmes.",
	"mk":    "Во апликацијата, Сметка → Извези ги моите разговори ги презема вашите разговори и белешки.",
	"mn":    "Аппад Бүртгэл → Миний чатыг экспортлох нь таны өөрийн чат болон тэмдэглэлийг татаж авна.",
	"ne":    "एपमा, खाता → मेरा च्याट निर्यात गर्नुहोस् ले तपाईंका आफ्नै च्याट र नोट डाउनलोड गर्छ।",
	"nl":    "In de app downloadt Account → Mijn chats exporteren je eigen chats en notities.",
	"pl":    "W aplikacji Konto → Eksportuj moje czaty pobiera Twoje własne czaty i notatki.",
	"pt":    "Na app, Conta → Exportar os meus chats transfere os seus próprios chats e notas.",
	"pt-br": "No app, Conta → Exportar meus chats baixa os seus próprios chats e notas.",
	"ro":    "În aplicație, Cont → Exportați conversațiile mele descarcă propriile dumneavoastră conversații și note.",
	"si":    "යෙදුමේ, ගිණුම → මගේ සංවාද නිර්යාත කරන්න මඟින් ඔබේම සංවාද සහ සටහන් බාගත කරයි.",
	"sk":    "V aplikácii si cez Účet → Exportovať moje chaty stiahnete svoje vlastné chaty a poznámky.",
	"sl":    "V aplikaciji Račun → Izvozi moje klepete prenese vaše lastne klepete in zapiske.",
	"sq":    "Në aplikacion, Llogaria → Eksportoni bisedat e mia shkarkon bisedat dhe shënimet tuaja.",
	"sr":    "U aplikaciji, Nalog → Izvezi moje razgovore preuzima vaše sopstvene razgovore i beleške.",
	"ta":    "செயலியில், கணக்கு → என் உரையாடல்களை ஏற்றுமதி செய் உங்கள் சொந்த உரையாடல்களையும் குறிப்புகளையும் பதிவிறக்குகிறது.",
	"tg":    "Дар барнома Ҳисоб → Содироти сӯҳбатҳои ман сӯҳбатҳо ва ёддоштҳои худи шуморо боргирӣ мекунад.",
	"th":    "ในแอป บัญชี → ส่งออกแชตของฉัน ดาวน์โหลดแชตและบันทึกของคุณเอง",
	"tk":    "Programmada Hasap → Söhbetdeşliklerimi eksport etmek siziň öz söhbetdeşliklerinizi we bellikleriňizi ýükleýär.",
	"tr":    "Uygulamada Hesap → Sohbetlerimi dışa aktar, kendi sohbetlerinizi ve notlarınızı indirir.",
	"ur":    "ایپ میں، اکاؤنٹ ← میری چیٹس ایکسپورٹ کریں آپ کی اپنی چیٹس اور نوٹس ڈاؤن لوڈ کرتا ہے۔",
	"vi":    "Trong ứng dụng, Tài khoản → Xuất các cuộc trò chuyện của tôi tải xuống các cuộc trò chuyện và ghi chú của chính bạn.",
	"zh":    "在應用程式中，「帳號」→「匯出我的對話」會下載您自己的對話與備註。",
}

// dataExportRights is the rights paragraph's last sentence: today's while the
// switch is off, the Download my data line once it is on.
func dataExportRights(lang string) string {
	if DataExportShown {
		return dataExportWords(lang).Rights
	}
	if s, ok := dataExportNow[lang]; ok {
		return s
	}
	return dataExportNow["en"]
}

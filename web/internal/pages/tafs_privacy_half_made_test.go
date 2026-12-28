package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// §8 (How long we keep it) names how long the name Coach gave a taf whose setup stopped partway is kept: 180 days, or until
// the taf is made or its setup is discarded, the two places that remove it (tafs cloud's HALF_MADE_KEPT_MS, the made taf, and
// discardHalfMade), in every language, once, beside Coach's short notes.
func TestTafsPrivacyRetentionNamesAHalfMadeTafsName(t *testing.T) {
	pages := map[string]struct {
		page templ.Component
		line string
	}{
		"ar":   {TafsPrivacyAR(), "الاسم الذي أعطاه Coach لـ taf توقّف إعداده في منتصف الطريق، حتى تظل قائمة tafs لديك تعرضه لتكمله: 180 يومًا، أو إلى أن يُنشأ الـ taf أو يُتجاهل إعداده."},
		"az":   {TafsPrivacyAZ(), "Qurulması yarıda dayanmış taf-a Coach-un verdiyi ad, tafs siyahınız onu tamamlamağınız üçün göstərməyə davam etsin deyə: 180 gün və ya taf yaradılana, yaxud onun qurulması atılana qədər."},
		"bg":   {TafsPrivacyBG(), "Името, което Coach е дал на taf, чиято настройка е спряла по средата, за да може списъкът ви с tafs да го показва, за да я довършите: 180 дни или докато taf-ът бъде създаден или настройката му бъде отхвърлена."},
		"bn":   {TafsPrivacyBN(), "যে taf-এর সেটআপ মাঝপথে থেমে গেছে, Coach তাকে যে নাম দিয়েছে, যাতে আপনার tafs-এর তালিকা সেটি শেষ করার জন্য দেখাতে থাকে: 180 দিন, অথবা taf-টি তৈরি না হওয়া বা তার সেটআপ বাতিল না হওয়া পর্যন্ত।"},
		"ca":   {TafsPrivacyCA(), "El nom que Coach ha donat a un taf la configuració del qual s'ha aturat a mig camí, perquè la vostra llista de tafs el continuï mostrant i la pugueu acabar: 180 dies, o fins que es creï el taf o se'n descarti la configuració."},
		"cs":   {TafsPrivacyCS(), "Název, který Coach dal tafu, jehož nastavení se zastavilo v půli, aby ho váš seznam tafs dál ukazoval k dokončení: 180 dní, nebo dokud taf nevznikne nebo se jeho nastavení nezahodí."},
		"de":   {TafsPrivacyDE(), "Der Name, den Coach einem taf gegeben hat, dessen Einrichtung mittendrin stehen geblieben ist, damit deine Liste der tafs ihn dir zum Fertigstellen weiter zeigt: 180 Tage, oder bis der taf erstellt oder seine Einrichtung verworfen ist."},
		"dv":   {TafsPrivacyDV(), "ސެޓަޕް ދެމެދުގައި ހުއްޓުނު taf އަކަށް Coach ދިން ނަން، ތިޔަބައިމީހާގެ tafs ލިސްޓުގައި އެ ނިންމުމަށް ދައްކަމުން ދިއުމަށް: 180 ދުވަސް، ނުވަތަ އެ taf ހެދެންދެން ނުވަތަ އޭގެ ސެޓަޕް ދޫކޮށްލެވެންދެން."},
		"dz":   {TafsPrivacyDZ(), "སྒྲིག་བཀོད་བར་ནང་ལུ་བཀག་སོང་མི་ taf ཅིག་ལུ་ Coach གིས་བཏགས་མི་མིང་། ཁྱོད་ཀྱི་ tafs ཐོ་ཡིག་ནང་ མཇུག་བསྡུ་ནིའི་དོན་ལུ་ སྟོན་དོན་ལུ་: ཉིནམ་ 180 ཡང་ན་ taf དེ་ བཟོ་ཚུན་ ཡང་ན་ དེའི་སྒྲིག་བཀོད་བཏང་བཞག་ཚུན།"},
		"el":   {TafsPrivacyEL(), "Το όνομα που έδωσε ο Coach σε ένα taf του οποίου η ρύθμιση σταμάτησε στη μέση, ώστε η λίστα σας με τα tafs να το δείχνει ακόμη για να την ολοκληρώσετε: 180 ημέρες ή μέχρι να δημιουργηθεί το taf ή να απορριφθεί η ρύθμισή του."},
		"es":   {TafsPrivacyES(), "El nombre que Coach dio a un taf cuya configuración se detuvo a medias, para que tu lista de tafs lo siga mostrando y puedas terminarla: 180 días, o hasta que se cree el taf o se descarte su configuración."},
		"et":   {TafsPrivacyET(), "Nimi, mille Coach andis tafile, mille seadistamine poole peal pooleli jäi, et sinu tafide loend seda lõpetamiseks endiselt näitaks: 180 päeva või kuni taf on loodud või selle seadistamine kõrvale jäetakse."},
		"fr":   {TafsPrivacyFR(), "Le nom que Coach a donné à un taf dont la configuration s'est arrêtée en cours de route, pour que votre liste de tafs le montre encore afin que vous la terminiez : 180 jours, ou jusqu'à ce que le taf soit créé ou que sa configuration soit abandonnée."},
		"he":   {TafsPrivacyHE(), "השם ש-Coach נתן ל-taf שההגדרה שלו נעצרה באמצע, כדי שרשימת ה-tafs שלכם תמשיך להציג אותו כדי שתשלימו אותה: 180 ימים, או עד שה-taf ייווצר או שההגדרה שלו תימחק."},
		"hi":   {TafsPrivacyHI(), "जिस taf का सेटअप बीच में रुक गया, उसे Coach ने जो नाम दिया, ताकि आपकी tafs की सूची उसे पूरा करने के लिए दिखाती रहे: 180 दिन, या जब तक taf बन न जाए या उसका सेटअप छोड़ न दिया जाए।"},
		"hr":   {TafsPrivacyHR(), "Naziv koji je Coach dao tafu čije je postavljanje stalo napola, kako bi ga vaš popis tafs i dalje prikazivao da ga dovršite: 180 dana ili dok se taf ne napravi ili se njegovo postavljanje ne odbaci."},
		"hu":   {TafsPrivacyHU(), "Az a név, amelyet Coach egy félbemaradt beállítású tafnak adott, hogy a tafs listád továbbra is mutassa, és befejezhesd: 180 napig, vagy amíg a taf el nem készül, vagy a beállítását el nem veted."},
		"hy":   {TafsPrivacyHY(), "Այն անունը, որ Coach-ը տվել է taf-ին, որի կարգավորումը կիսատ է մնացել, որպեսզի ձեր tafs-ի ցանկը շարունակի ցույց տալ այն՝ ավարտելու համար. 180 օր կամ մինչև taf-ը ստեղծվի կամ դրա կարգավորումը մերժվի։"},
		"id":   {TafsPrivacyID(), "Nama yang diberikan Coach untuk taf yang penyiapannya berhenti di tengah jalan, agar daftar tafs Anda tetap menampilkannya untuk Anda selesaikan: 180 hari, atau sampai taf itu dibuat atau penyiapannya dibuang."},
		"it":   {TafsPrivacyIT(), "Il nome che Coach ha dato a un taf la cui configurazione si è fermata a metà, perché il tuo elenco di tafs continui a mostrarlo e tu possa completarla: 180 giorni, o finché il taf non viene creato o la sua configurazione non viene scartata."},
		"ja":   {TafsPrivacyJA(), "セットアップが途中で止まったtafにCoachが付けた名前（tafsの一覧に表示し続け、続きを完了できるようにするため）：180日間、またはそのtafが作成されるか、セットアップが破棄されるまで。"},
		"ka":   {TafsPrivacyKA(), "სახელი, რომელიც Coach-მა მისცა taf-ს, რომლის დაყენებაც შუა გზაზე შეჩერდა, რათა თქვენმა tafs-ის სიამ ის კვლავ აჩვენოს დასასრულებლად: 180 დღე, ან სანამ taf შეიქმნება ან მისი დაყენება გაუქმდება."},
		"km":   {TafsPrivacyKM(), "ឈ្មោះដែល Coach បានដាក់ឱ្យ taf ដែលការរៀបចំរបស់វាបានឈប់ពាក់កណ្តាលទី ដើម្បីឱ្យបញ្ជី tafs របស់អ្នកនៅតែបង្ហាញវាឱ្យអ្នកបញ្ចប់៖ 180 ថ្ងៃ ឬរហូតដល់ taf ត្រូវបានបង្កើត ឬការរៀបចំរបស់វាត្រូវបានបោះបង់។"},
		"ko":   {TafsPrivacyKO(), "설정이 도중에 멈춘 taf에 Coach가 붙인 이름(tafs 목록에 계속 표시되어 마저 끝낼 수 있도록): 180일 동안, 또는 그 taf가 만들어지거나 설정이 취소될 때까지."},
		"lo":   {TafsPrivacyLO(), "ຊື່ທີ່ Coach ໃຫ້ກັບ taf ທີ່ການຕັ້ງຄ່າຢຸດເຄິ່ງທາງ, ເພື່ອໃຫ້ລາຍການ tafs ຂອງທ່ານຍັງສະແດງມັນໃຫ້ທ່ານເຮັດໃຫ້ສຳເລັດ: 180 ມື້, ຫຼື ຈົນກວ່າ taf ຈະຖືກສ້າງ ຫຼື ການຕັ້ງຄ່າຂອງມັນຈະຖືກຍົກເລີກ."},
		"lt":   {TafsPrivacyLT(), "Pavadinimas, kurį Coach suteikė tafui, kurio nustatymas sustojo pusiaukelėje, kad jūsų tafs sąrašas jį vis dar rodytų, kad galėtumėte užbaigti: 180 dienų arba kol tafas bus sukurtas ar jo nustatymas bus atmestas."},
		"lv":   {TafsPrivacyLV(), "Nosaukums, ko Coach devis tafam, kura iestatīšana apstājās pusceļā, lai tavs tafs saraksts to joprojām rādītu un tu to varētu pabeigt: 180 dienas vai līdz tafs tiek izveidots vai tā iestatīšana tiek atmesta."},
		"mk":   {TafsPrivacyMK(), "Името што Coach му го дал на taf чие поставување запрело на половина пат, за вашиот список на tafs и понатаму да го прикажува за да го довршите: 180 дена, или додека taf-от не биде направен или неговото поставување не биде отфрлено."},
		"mn":   {TafsPrivacyMN(), "Тохируулга нь дундуур зогссон taf-д Coach-ийн өгсөн нэр, таны tafs-ийн жагсаалт үүнийг дуусгахад тань үргэлжлүүлэн харуулахын тулд: 180 хоног, эсвэл taf үүсэх, эсвэл тохируулгыг нь хаях хүртэл."},
		"ne":   {TafsPrivacyNE(), "जुन taf को सेटअप बीचमै रोकियो, त्यसलाई Coach ले दिएको नाम, ताकि तपाईंको tafs को सूचीले त्यसलाई पूरा गर्न देखाइरहोस्: 180 दिन, वा taf नबनेसम्म वा त्यसको सेटअप नत्यागिएसम्म।"},
		"nl":   {TafsPrivacyNL(), "De naam die Coach gaf aan een taf waarvan het instellen halverwege bleef steken, zodat je lijst met tafs het nog toont om af te maken: 180 dagen, of tot het taf is gemaakt of het instellen ervan is weggegooid."},
		"pl":   {TafsPrivacyPL(), "Nazwa, którą Coach nadał tafowi, którego konfiguracja zatrzymała się w połowie, aby Twoja lista tafs nadal go pokazywała do dokończenia: 180 dni albo do czasu, gdy taf powstanie lub jego konfiguracja zostanie odrzucona."},
		"pt":   {TafsPrivacyPT(), "O nome que o Coach deu a um taf cuja configuração parou a meio, para que a sua lista de tafs continue a mostrá-lo para a terminar: 180 dias, ou até o taf ser criado ou a sua configuração ser descartada."},
		"ptbr": {TafsPrivacyPTBR(), "O nome que o Coach deu a um taf cuja configuração parou no meio do caminho, para que a sua lista de tafs continue a mostrá-lo para você terminar: 180 dias, ou até o taf ser criado ou a configuração dele ser descartada."},
		"ro":   {TafsPrivacyRO(), "Numele pe care Coach l-a dat unui taf a cărui configurare s-a oprit la jumătate, ca lista ta de tafs să-l arate în continuare ca s-o termini: 180 de zile sau până când tafful este creat sau configurarea lui este abandonată."},
		"si":   {TafsPrivacySI(), "සැකසීම අඩක් ගිය විට නැවතුණු taf එකකට Coach දුන් නම, ඔබගේ tafs ලැයිස්තුව එය සම්පූර්ණ කිරීමට දිගටම පෙන්වන ලෙස: දින 180ක්, නැතහොත් taf එක සාදන තුරු හෝ එහි සැකසීම ඉවත දමන තුරු."},
		"sk":   {TafsPrivacySK(), "Názov, ktorý Coach dal tafu, ktorého nastavenie sa zastavilo v polovici, aby ho váš zoznam tafs stále zobrazoval na dokončenie: 180 dní alebo kým taf nevznikne alebo sa jeho nastavenie nezahodí."},
		"sl":   {TafsPrivacySL(), "Ime, ki ga je Coach dal tafu, katerega nastavitev se je ustavila na pol poti, da ga vaš seznam tafs še naprej prikazuje, da ga dokončate: 180 dni ali dokler taf ni ustvarjen ali njegova nastavitev ni zavržena."},
		"sq":   {TafsPrivacySQ(), "Emri që Coach i dha një taf-i, konfigurimi i të cilit u ndal në mes, që lista juaj e tafs ta tregojë ende për ta përfunduar: 180 ditë, ose derisa taf-i të krijohet ose konfigurimi i tij të hidhet poshtë."},
		"sr":   {TafsPrivacySR(), "Naziv koji je Coach dao tafu čije se podešavanje zaustavilo na pola puta, kako bi ga vaša lista tafs i dalje prikazivala da ga završite: 180 dana ili dok se taf ne napravi ili se njegovo podešavanje ne odbaci."},
		"ta":   {TafsPrivacyTA(), "அமைப்பு பாதியில் நின்றுபோன ஒரு taf க்கு Coach கொடுத்த பெயர், உங்கள் tafs பட்டியல் அதை நீங்கள் முடிக்கும்படி தொடர்ந்து காட்டுவதற்காக: 180 நாட்கள், அல்லது அந்த taf உருவாக்கப்படும் வரை அல்லது அதன் அமைப்பு கைவிடப்படும் வரை."},
		"en":   {TafsPrivacy(), "The name Coach gave a taf whose setup stopped partway, so that your list of tafs still shows it for you to finish: 180 days, or until the taf is made or its setup is discarded."},
		"tg":   {TafsPrivacyTG(), "Номе, ки Coach ба taf-е дод, ки танзимаш дар нимароҳ қатъ шуд, то рӯйхати tafs-и шумо онро барои анҷом додан нишон диҳад: 180 рӯз ё то он даме, ки taf сохта шавад ё танзимаш партофта шавад."},
		"th":   {TafsPrivacyTH(), "ชื่อที่ Coach ตั้งให้ taf ที่การตั้งค่าหยุดกลางคัน เพื่อให้รายการ tafs ของคุณยังแสดงไว้ให้คุณทำต่อจนเสร็จ: 180 วัน หรือจนกว่าจะสร้าง taf เสร็จหรือการตั้งค่าจะถูกทิ้งไป"},
		"tk":   {TafsPrivacyTK(), "Gurnalyşy ýarym ýolda duran taf-a Coach-yň beren ady, tafs sanawyňyz ony tamamlamagyňyz üçin görkezmegini dowam etdirer ýaly: 180 gün ýa-da taf döredilýänçä ýa-da onuň gurnalyşy taşlanýança."},
		"tr":   {TafsPrivacyTR(), "Kurulumu yarıda kalan bir taf'a Coach'un verdiği ad, tafs listeniz onu tamamlamanız için göstermeye devam etsin diye: 180 gün ya da taf oluşturulana veya kurulumu bırakılana kadar."},
		"ur":   {TafsPrivacyUR(), "وہ نام جو Coach نے ایسے taf کو دیا جس کا سیٹ اپ آدھے راستے میں رک گیا، تاکہ آپ کی tafs کی فہرست اسے مکمل کرنے کے لیے دکھاتی رہے: 180 دن، یا جب تک taf بن نہ جائے یا اس کا سیٹ اپ ترک نہ کر دیا جائے۔"},
		"vi":   {TafsPrivacyVI(), "Tên Coach đặt cho một taf có phần thiết lập dừng giữa chừng, để danh sách tafs của bạn vẫn hiện nó cho bạn hoàn tất: 180 ngày, hoặc cho đến khi taf được tạo hoặc phần thiết lập của nó bị bỏ đi."},
		"zh":   {TafsPrivacyZH(), "Coach 為設定中途停止的 taf 所取的名稱，讓您的 tafs 清單仍顯示它以便您完成設定：180 天，或直到該 taf 建立完成或其設定被捨棄為止。"},
	}
	if len(pages) != 49 {
		t.Fatalf("%d languages, want every one of the 49", len(pages))
	}
	for lang, p := range pages {
		var b bytes.Buffer
		if err := p.page.Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		s := strings.ReplaceAll(b.String(), "&#39;", "'")
		start := strings.Index(s, `id="retention"`)
		if start < 0 {
			t.Fatalf("%s: no #retention section", lang)
		}
		sec := s[start : start+strings.Index(s[start:], "</section>")]
		if strings.Count(sec, "<li>"+p.line+"</li>") != 1 {
			t.Errorf("%s: §8 doesn't name a half-made taf's name, and its 180 days, once", lang)
		}
	}
}

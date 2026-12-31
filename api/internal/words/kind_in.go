package words

import "strings"

// KindIn is what a line by category is about, with the apps it's about in the
// sentence ("Read in Outlook"), and a change that takes something away called a
// delete. "" where a language doesn't have it yet: the line then reads the
// category's own words, with the apps after them (cardwords.CategoryWords).
// Every %s is one or more apps' names, as their people know them.
func (w *Words) KindIn(category, act string, apps []string) string {
	k := kindsOf(w)
	if act != "" {
		category = act
	}
	if len(apps) == 0 {
		return map[string]string{"delete": k.deleteAny, "formula": k.formulaAny}[act]
	}
	form := map[string]string{"read": k.read, "change": k.change, "delete": k.delete, "formula": k.formula, "send": k.send, "data_out": k.dataOut, "money": k.money}[category]
	if form == "" {
		return ""
	}
	return strings.Replace(form, "%s", strings.Join(apps, ", "), 1)
}

// ReadAny is a look whose app isn't known, in w's language, or "" where it has no word for one.
func (w *Words) ReadAny() string { return kindsOf(w).readAny }

// kindsOf is w's words, a regional variant's own or its base's.
func kindsOf(w *Words) kindIn {
	if k, ok := kindsIn[w]; ok {
		return k
	}
	if k, ok := kindsInLang[w.lang]; ok {
		return k
	}
	return kindsIn[catalogs[variantBase[w.lang]]]
}

type kindIn struct {
	read, readAny, change, delete, deleteAny, send, dataOut, money string
	// formula: a write whose text may run as a formula there (a cell that reads others and can send them away);
	// formulaAny with no app named. Never a delete: nothing is taken out.
	formula, formulaAny string
}

var kindsIn = map[*Words]kindIn{
	&en: {read: "Read in %s", readAny: "Read", change: "Add or change something in %s", delete: "Delete something in %s", deleteAny: "Delete something",
		send: "Send with %s", dataOut: "Share something, or invite someone or let them in, with %s", money: "Move money with %s", formula: "Add text that may run as a formula in %s", formulaAny: "Add text that may run as a formula"},
	&de: {read: "In %s lesen", readAny: "Lesen", change: "In %s etwas hinzufügen oder ändern", delete: "In %s etwas löschen", deleteAny: "Etwas löschen",
		send: "Mit %s senden", dataOut: "Mit %s etwas teilen, jemanden einladen oder Zugang geben", money: "Mit %s Geld bewegen", formula: "In %s Text hinzufügen, der als Formel laufen kann", formulaAny: "Text hinzufügen, der als Formel laufen kann"},
	&es: {read: "Leer en %s", readAny: "Leer", change: "Añadir o cambiar algo en %s", delete: "Borrar algo en %s", deleteAny: "Borrar algo",
		send: "Enviar con %s", dataOut: "Compartir algo, o invitar o dar acceso a alguien, con %s", money: "Mover dinero con %s", formula: "Añadir en %s texto que puede ejecutarse como fórmula", formulaAny: "Añadir texto que puede ejecutarse como fórmula"},
	&fr: {read: "Lire dans %s", readAny: "Lire", change: "Ajouter ou modifier quelque chose dans %s", delete: "Supprimer quelque chose dans %s", deleteAny: "Supprimer quelque chose",
		send: "Envoyer avec %s", dataOut: "Partager quelque chose, ou inviter quelqu'un ou lui donner accès, avec %s", money: "Déplacer de l'argent avec %s", formula: "Ajouter dans %s du texte qui peut s'exécuter comme une formule", formulaAny: "Ajouter du texte qui peut s'exécuter comme une formule"},
	&it: {read: "Leggere in %s", readAny: "Leggere", change: "Aggiungere o modificare qualcosa in %s", delete: "Eliminare qualcosa in %s", deleteAny: "Eliminare qualcosa",
		send: "Inviare con %s", dataOut: "Condividere qualcosa, o invitare o dare accesso a qualcuno, con %s", money: "Spostare denaro con %s", formula: "Aggiungere in %s testo che può essere eseguito come formula", formulaAny: "Aggiungere testo che può essere eseguito come formula"},
	&nl: {read: "Lezen in %s", readAny: "Lezen", change: "Iets toevoegen of wijzigen in %s", delete: "Iets verwijderen in %s", deleteAny: "Iets verwijderen",
		send: "Versturen met %s", dataOut: "Iets delen, of iemand uitnodigen of toegang geven, met %s", money: "Geld verplaatsen met %s", formula: "Tekst toevoegen in %s die als formule kan worden uitgevoerd", formulaAny: "Tekst toevoegen die als formule kan worden uitgevoerd"},
	&pl: {read: "Odczyt: %s", readAny: "Odczyt", change: "Dodawanie lub zmiana: %s", delete: "Usuwanie: %s", deleteAny: "Usuwanie czegoś",
		send: "Wysyłanie: %s", dataOut: "Udostępnianie, zapraszanie lub dawanie dostępu: %s", money: "Przesyłanie pieniędzy: %s", formula: "Dodawanie tekstu, który może działać jak formuła: %s", formulaAny: "Dodawanie tekstu, który może działać jak formuła"},
	&pt: {read: "Ler em %s", readAny: "Ler", change: "Acrescentar ou alterar algo em %s", delete: "Eliminar algo em %s", deleteAny: "Eliminar algo",
		send: "Enviar com %s", dataOut: "Partilhar algo, ou convidar ou dar acesso a alguém, com %s", money: "Movimentar dinheiro com %s", formula: "Acrescentar em %s texto que pode ser executado como fórmula", formulaAny: "Acrescentar texto que pode ser executado como fórmula"},
}

// kindsInLang are the languages beyond the eight.
var kindsInLang = map[Lang]kindIn{
	"pt-BR": {read: "Ler em %s", readAny: "Ler", change: "Adicionar ou alterar algo em %s", delete: "Excluir algo em %s", deleteAny: "Excluir algo",
		send: "Enviar com %s", dataOut: "Compartilhar algo, ou convidar ou dar acesso a alguém, com %s", money: "Movimentar dinheiro com %s", formula: "Adicionar em %s texto que pode ser executado como fórmula", formulaAny: "Adicionar texto que pode ser executado como fórmula"},
	"ar": {read: "القراءة في: %s", readAny: "القراءة", change: "إضافة شيء أو تغييره في: %s", delete: "حذف شيء في: %s", deleteAny: "حذف شيء",
		send: "الإرسال عبر: %s", dataOut: "مشاركة شيء، أو دعوة أحد أو منحه الوصول، عبر: %s", money: "تحويل المال عبر: %s", formula: "إضافة نص قد يعمل كصيغة في: %s", formulaAny: "إضافة نص قد يعمل كصيغة"},
	"az": {read: "Oxumaq: %s", readAny: "Oxumaq", change: "Nəyisə əlavə etmək və ya dəyişmək: %s", delete: "Nəyisə silmək: %s", deleteAny: "Nəyisə silmək",
		send: "Göndərmək: %s", dataOut: "Nəyisə paylaşmaq, kimisə dəvət etmək və ya giriş vermək: %s", money: "Pul köçürmək: %s", formula: "Düstur kimi işləyə bilən mətn əlavə etmək: %s", formulaAny: "Düstur kimi işləyə bilən mətn əlavə etmək"},
	"bg": {read: "Четене: %s", readAny: "Четене", change: "Добавяне или промяна на нещо: %s", delete: "Изтриване на нещо: %s", deleteAny: "Изтриване на нещо",
		send: "Изпращане: %s", dataOut: "Споделяне на нещо, покана или даване на достъп на някого: %s", money: "Преместване на пари: %s", formula: "Добавяне на текст, който може да се изпълни като формула: %s", formulaAny: "Добавяне на текст, който може да се изпълни като формула"},
	"bn": {read: "পড়া: %s", readAny: "পড়া", change: "কিছু যোগ বা পরিবর্তন করা: %s", delete: "কিছু মুছে ফেলা: %s", deleteAny: "কিছু মুছে ফেলা",
		send: "পাঠানো: %s", dataOut: "কিছু শেয়ার করা, বা কাউকে আমন্ত্রণ বা প্রবেশাধিকার দেওয়া: %s", money: "টাকা স্থানান্তর: %s", formula: "সূত্র হিসেবে চলতে পারে এমন লেখা যোগ করা: %s", formulaAny: "সূত্র হিসেবে চলতে পারে এমন লেখা যোগ করা"},
	"ca": {read: "Llegir a %s", readAny: "Llegir", change: "Afegir o canviar alguna cosa a %s", delete: "Esborrar alguna cosa a %s", deleteAny: "Esborrar alguna cosa",
		send: "Enviar amb %s", dataOut: "Compartir alguna cosa, o convidar algú o donar-li accés, amb %s", money: "Moure diners amb %s", formula: "Afegir a %s text que es pot executar com a fórmula", formulaAny: "Afegir text que es pot executar com a fórmula"},
	"cs": {read: "Čtení: %s", readAny: "Čtení", change: "Přidání nebo změna něčeho: %s", delete: "Smazání něčeho: %s", deleteAny: "Smazání něčeho",
		send: "Odeslání: %s", dataOut: "Sdílení, pozvání nebo udělení přístupu: %s", money: "Přesun peněz: %s", formula: "Přidání textu, který se může spustit jako vzorec: %s", formulaAny: "Přidání textu, který se může spustit jako vzorec"},
	"dv": {read: "ކިޔުން: %s", readAny: "ކިޔުން", change: "އެއްޗެއް އިތުރުކުރުން ނުވަތަ ބަދަލުކުރުން: %s", delete: "އެއްޗެއް ފޮހެލުން: %s", deleteAny: "އެއްޗެއް ފޮހެލުން",
		send: "ފޮނުވުން: %s", dataOut: "އެއްޗެއް ހިއްސާކުރުން، ނުވަތަ މީހަކަށް ދައުވަތު ދިނުން ނުވަތަ ވަދެވޭނެ ހުއްދަ ދިނުން: %s", money: "ފައިސާ ބަދަލުކުރުން: %s", formula: "ފޯމިއުލާއެއްގެ ގޮތުގައި ހިނގިދާނެ ލިޔުމެއް އިތުރުކުރުން: %s", formulaAny: "ފޯމިއުލާއެއްގެ ގޮތުގައި ހިނގިދާނެ ލިޔުމެއް އިތުރުކުރުން"},
	"el": {read: "Ανάγνωση: %s", readAny: "Ανάγνωση", change: "Προσθήκη ή αλλαγή: %s", delete: "Διαγραφή: %s", deleteAny: "Διαγραφή κάποιου στοιχείου",
		send: "Αποστολή: %s", dataOut: "Κοινοποίηση, πρόσκληση ή παροχή πρόσβασης: %s", money: "Μεταφορά χρημάτων: %s", formula: "Προσθήκη κειμένου που μπορεί να εκτελεστεί ως τύπος: %s", formulaAny: "Προσθήκη κειμένου που μπορεί να εκτελεστεί ως τύπος"},
	"et": {read: "Lugemine: %s", readAny: "Lugemine", change: "Millegi lisamine või muutmine: %s", delete: "Millegi kustutamine: %s", deleteAny: "Millegi kustutamine",
		send: "Saatmine: %s", dataOut: "Jagamine, kellegi kutsumine või juurdepääsu andmine: %s", money: "Raha liigutamine: %s", formula: "Teksti lisamine, mis võib toimida valemina: %s", formulaAny: "Teksti lisamine, mis võib toimida valemina"},
	"he": {read: "קריאה: %s", readAny: "קריאה", change: "הוספה או שינוי: %s", delete: "מחיקה: %s", deleteAny: "מחיקת משהו",
		send: "שליחה: %s", dataOut: "שיתוף, הזמנה או מתן גישה: %s", money: "העברת כסף: %s", formula: "הוספת טקסט שעשוי לפעול כנוסחה: %s", formulaAny: "הוספת טקסט שעשוי לפעול כנוסחה"},
	"hi": {read: "पढ़ना: %s", readAny: "पढ़ना", change: "कुछ जोड़ना या बदलना: %s", delete: "कुछ मिटाना: %s", deleteAny: "कुछ मिटाना",
		send: "भेजना: %s", dataOut: "कुछ साझा करना, या किसी को आमंत्रित करना या पहुँच देना: %s", money: "पैसों का लेन-देन: %s", formula: "ऐसा टेक्स्ट जोड़ना जो फ़ॉर्मूले की तरह चल सकता है: %s", formulaAny: "ऐसा टेक्स्ट जोड़ना जो फ़ॉर्मूले की तरह चल सकता है"},
	"hr": {read: "Čitanje: %s", readAny: "Čitanje", change: "Dodavanje ili promjena nečega: %s", delete: "Brisanje nečega: %s", deleteAny: "Brisanje nečega",
		send: "Slanje: %s", dataOut: "Dijeljenje, pozivanje ili davanje pristupa: %s", money: "Premještanje novca: %s", formula: "Dodavanje teksta koji se može izvršiti kao formula: %s", formulaAny: "Dodavanje teksta koji se može izvršiti kao formula"},
	"hu": {read: "Olvasás: %s", readAny: "Olvasás", change: "Hozzáadás vagy módosítás: %s", delete: "Törlés: %s", deleteAny: "Valaminek a törlése",
		send: "Küldés: %s", dataOut: "Megosztás, meghívás vagy hozzáférés adása: %s", money: "Pénzmozgatás: %s", formula: "Képletként futtatható szöveg hozzáadása: %s", formulaAny: "Képletként futtatható szöveg hozzáadása"},
	"hy": {read: "Կարդալ. %s", readAny: "Կարդալ", change: "Ինչ-որ բան ավելացնել կամ փոխել. %s", delete: "Ինչ-որ բան ջնջել. %s", deleteAny: "Ինչ-որ բան ջնջել",
		send: "Ուղարկել. %s", dataOut: "Կիսվել ինչ-որ բանով, հրավիրել կամ մուտք տալ. %s", money: "Գումար տեղափոխել. %s", formula: "Բանաձևի պես գործարկվող տեքստ ավելացնել. %s", formulaAny: "Բանաձևի պես գործարկվող տեքստ ավելացնել"},
	"id": {read: "Membaca di %s", readAny: "Membaca", change: "Menambah atau mengubah sesuatu di %s", delete: "Menghapus sesuatu di %s", deleteAny: "Menghapus sesuatu",
		send: "Mengirim dengan %s", dataOut: "Membagikan sesuatu, atau mengundang atau memberi akses kepada seseorang, dengan %s", money: "Memindahkan uang dengan %s", formula: "Menambahkan teks yang bisa berjalan sebagai rumus di %s", formulaAny: "Menambahkan teks yang bisa berjalan sebagai rumus"},
	"ja": {read: "%sで読む", readAny: "読む", change: "%sで何かを追加・変更する", delete: "%sで何かを削除する", deleteAny: "何かを削除する",
		send: "%sで送信する", dataOut: "%sで何かを共有する、または誰かを招待・アクセスを許可する", money: "%sでお金を動かす", formula: "%sに数式として実行されうるテキストを追加する", formulaAny: "数式として実行されうるテキストを追加する"},
	"ka": {read: "კითხვა: %s", readAny: "კითხვა", change: "რაიმეს დამატება ან შეცვლა: %s", delete: "რაიმეს წაშლა: %s", deleteAny: "რაიმეს წაშლა",
		send: "გაგზავნა: %s", dataOut: "გაზიარება, მოწვევა ან წვდომის მიცემა: %s", money: "ფულის გადატანა: %s", formula: "ტექსტის დამატება, რომელიც შეიძლება ფორმულად შესრულდეს: %s", formulaAny: "ტექსტის დამატება, რომელიც შეიძლება ფორმულად შესრულდეს"},
	"km": {read: "អាននៅក្នុង %s", readAny: "អាន", change: "បន្ថែម ឬកែប្រែអ្វីមួយនៅក្នុង %s", delete: "លុបអ្វីមួយនៅក្នុង %s", deleteAny: "លុបអ្វីមួយ",
		send: "ផ្ញើតាម %s", dataOut: "ចែករំលែកអ្វីមួយ ឬអញ្ជើញ ឬផ្តល់សិទ្ធិចូលដល់នរណាម្នាក់ តាម %s", money: "ផ្ទេរប្រាក់តាម %s", formula: "បន្ថែមអត្ថបទដែលអាចដំណើរការជារូបមន្តនៅក្នុង %s", formulaAny: "បន្ថែមអត្ថបទដែលអាចដំណើរការជារូបមន្ត"},
	"ko": {read: "%s에서 읽기", readAny: "읽기", change: "%s에서 항목 추가 또는 변경", delete: "%s에서 항목 삭제", deleteAny: "항목 삭제",
		send: "%s에서 보내기", dataOut: "%s에서 공유, 초대 또는 접근 권한 부여", money: "%s에서 돈 이동", formula: "%s에 수식으로 실행될 수 있는 텍스트 추가", formulaAny: "수식으로 실행될 수 있는 텍스트 추가"},
	"lo": {read: "ອ່ານໃນ %s", readAny: "ອ່ານ", change: "ເພີ່ມ ຫຼື ປ່ຽນແປງບາງຢ່າງໃນ %s", delete: "ລຶບບາງຢ່າງໃນ %s", deleteAny: "ລຶບບາງຢ່າງ",
		send: "ສົ່ງດ້ວຍ %s", dataOut: "ແບ່ງປັນບາງຢ່າງ ຫຼື ເຊີນ ຫຼື ໃຫ້ສິດເຂົ້າເຖິງແກ່ຜູ້ໃດຜູ້ໜຶ່ງ ດ້ວຍ %s", money: "ຍ້າຍເງິນດ້ວຍ %s", formula: "ເພີ່ມຂໍ້ຄວາມທີ່ອາດເຮັດວຽກເປັນສູດໃນ %s", formulaAny: "ເພີ່ມຂໍ້ຄວາມທີ່ອາດເຮັດວຽກເປັນສູດ"},
	"lt": {read: "Skaitymas: %s", readAny: "Skaitymas", change: "Ko nors pridėjimas ar keitimas: %s", delete: "Ko nors trynimas: %s", deleteAny: "Ko nors trynimas",
		send: "Siuntimas: %s", dataOut: "Bendrinimas, kvietimas ar prieigos suteikimas: %s", money: "Pinigų pervedimas: %s", formula: "Teksto, kuris gali veikti kaip formulė, pridėjimas: %s", formulaAny: "Teksto, kuris gali veikti kaip formulė, pridėjimas"},
	"lv": {read: "Lasīšana: %s", readAny: "Lasīšana", change: "Kaut kā pievienošana vai mainīšana: %s", delete: "Kaut kā dzēšana: %s", deleteAny: "Kaut kā dzēšana",
		send: "Sūtīšana: %s", dataOut: "Kopīgošana, uzaicināšana vai piekļuves piešķiršana: %s", money: "Naudas pārvietošana: %s", formula: "Teksta, kas var darboties kā formula, pievienošana: %s", formulaAny: "Teksta, kas var darboties kā formula, pievienošana"},
	"mk": {read: "Читање: %s", readAny: "Читање", change: "Додавање или менување нешто: %s", delete: "Бришење нешто: %s", deleteAny: "Бришење нешто",
		send: "Испраќање: %s", dataOut: "Споделување, покана или давање пристап: %s", money: "Префрлање пари: %s", formula: "Додавање текст што може да се изврши како формула: %s", formulaAny: "Додавање текст што може да се изврши како формула"},
	"mn": {read: "Унших: %s", readAny: "Унших", change: "Ямар нэг зүйл нэмэх эсвэл өөрчлөх: %s", delete: "Ямар нэг зүйл устгах: %s", deleteAny: "Ямар нэг зүйл устгах",
		send: "Илгээх: %s", dataOut: "Хуваалцах, урих эсвэл хандах эрх өгөх: %s", money: "Мөнгө шилжүүлэх: %s", formula: "Томьёо болж ажиллаж болох текст нэмэх: %s", formulaAny: "Томьёо болж ажиллаж болох текст нэмэх"},
	"ne": {read: "पढ्ने: %s", readAny: "पढ्ने", change: "केही थप्ने वा बदल्ने: %s", delete: "केही मेटाउने: %s", deleteAny: "केही मेटाउने",
		send: "पठाउने: %s", dataOut: "केही साझा गर्ने, वा कसैलाई निम्त्याउने वा पहुँच दिने: %s", money: "पैसा सार्ने: %s", formula: "सूत्रझैँ चल्न सक्ने पाठ थप्ने: %s", formulaAny: "सूत्रझैँ चल्न सक्ने पाठ थप्ने"},
	"ro": {read: "Citire în %s", readAny: "Citire", change: "Adăugare sau modificare în %s", delete: "Ștergere în %s", deleteAny: "Ștergerea unui element",
		send: "Trimitere cu %s", dataOut: "Partajare, invitare sau acordare de acces cu %s", money: "Mutare de bani cu %s", formula: "Adăugare în %s de text care poate rula ca formulă", formulaAny: "Adăugare de text care poate rula ca formulă"},
	"si": {read: "කියවීම: %s", readAny: "කියවීම", change: "යමක් එකතු කිරීම හෝ වෙනස් කිරීම: %s", delete: "යමක් මකා දැමීම: %s", deleteAny: "යමක් මකා දැමීම",
		send: "යැවීම: %s", dataOut: "යමක් බෙදා ගැනීම, හෝ කෙනෙකුට ආරාධනා කිරීම හෝ ප්‍රවේශය දීම: %s", money: "මුදල් මාරු කිරීම: %s", formula: "සූත්‍රයක් ලෙස ක්‍රියාත්මක විය හැකි පෙළ එකතු කිරීම: %s", formulaAny: "සූත්‍රයක් ලෙස ක්‍රියාත්මක විය හැකි පෙළ එකතු කිරීම"},
	"dz": {read: "ལྷག་ནི: %s", readAny: "ལྷག་ནི", change: "ཅ་ཆས་ཅིག་ ཁ་སྐོང་ ཡང་ན་ བསྒྱུར་ནི: %s", delete: "ཅ་ཆས་ཅིག་ བཏོན་གཏང་ནི: %s", deleteAny: "ཅ་ཆས་ཅིག་ བཏོན་གཏང་ནི",
		send: "གཏང་ནི: %s", dataOut: "ཅ་ཆས་ཅིག་ བགོ་བཤའ་རྐྱབ་ནི་ ཡང་ན་ མི་ཅིག་ལུ་ མགྲོན་བརྡ་བཏང་ནི་ ཡང་ན་ འཛུལ་སྤྱོད་བྱིན་ནི: %s", money: "དངུལ་ སྤོ་བཤུད་འབད་ནི: %s", formula: "ཐབས་རྟགས་ཅིག་སྦེ་ལཱ་འབད་ཚུགས་པའི་ཡིག་ཐོག་ ཁ་སྐོང་ནི: %s", formulaAny: "ཐབས་རྟགས་ཅིག་སྦེ་ལཱ་འབད་ཚུགས་པའི་ཡིག་ཐོག་ ཁ་སྐོང་ནི"},
	"sk": {read: "Čítanie: %s", readAny: "Čítanie", change: "Pridanie alebo zmena niečoho: %s", delete: "Vymazanie niečoho: %s", deleteAny: "Vymazanie niečoho",
		send: "Odoslanie: %s", dataOut: "Zdieľanie, pozvanie alebo udelenie prístupu: %s", money: "Presun peňazí: %s", formula: "Pridanie textu, ktorý sa môže spustiť ako vzorec: %s", formulaAny: "Pridanie textu, ktorý sa môže spustiť ako vzorec"},
	"sl": {read: "Branje: %s", readAny: "Branje", change: "Dodajanje ali spreminjanje: %s", delete: "Brisanje: %s", deleteAny: "Brisanje nečesa",
		send: "Pošiljanje: %s", dataOut: "Deljenje, povabilo ali dodelitev dostopa: %s", money: "Premikanje denarja: %s", formula: "Dodajanje besedila, ki se lahko izvede kot formula: %s", formulaAny: "Dodajanje besedila, ki se lahko izvede kot formula"},
	"sq": {read: "Lexim në %s", readAny: "Lexim", change: "Shtim ose ndryshim i diçkaje në %s", delete: "Fshirje e diçkaje në %s", deleteAny: "Fshirje e diçkaje",
		send: "Dërgim me %s", dataOut: "Ndarje e diçkaje, ose ftesë ose dhënie qasjeje dikujt, me %s", money: "Lëvizje parash me %s", formula: "Shtim në %s i tekstit që mund të ekzekutohet si formulë", formulaAny: "Shtim i tekstit që mund të ekzekutohet si formulë"},
	"sr": {read: "Čitanje: %s", readAny: "Čitanje", change: "Dodavanje ili promena nečega: %s", delete: "Brisanje nečega: %s", deleteAny: "Brisanje nečega",
		send: "Slanje: %s", dataOut: "Deljenje, pozivanje ili davanje pristupa: %s", money: "Premeštanje novca: %s", formula: "Dodavanje teksta koji može da se izvrši kao formula: %s", formulaAny: "Dodavanje teksta koji može da se izvrši kao formula"},
	"ta": {read: "படித்தல்: %s", readAny: "படித்தல்", change: "ஏதாவது சேர்த்தல் அல்லது மாற்றுதல்: %s", delete: "ஏதாவது நீக்குதல்: %s", deleteAny: "ஏதாவது நீக்குதல்",
		send: "அனுப்புதல்: %s", dataOut: "பகிர்தல், அழைத்தல் அல்லது அணுகல் வழங்குதல்: %s", money: "பணம் மாற்றுதல்: %s", formula: "சூத்திரமாக இயங்கக்கூடிய உரையைச் சேர்த்தல்: %s", formulaAny: "சூத்திரமாக இயங்கக்கூடிய உரையைச் சேர்த்தல்"},
	"tg": {read: "Хондан: %s", readAny: "Хондан", change: "Илова ё тағйир додани чизе: %s", delete: "Нест кардани чизе: %s", deleteAny: "Нест кардани чизе",
		send: "Фиристодан: %s", dataOut: "Мубодила, даъват ё додани дастрасӣ: %s", money: "Интиқоли пул: %s", formula: "Илова кардани матне, ки метавонад ҳамчун формула иҷро шавад: %s", formulaAny: "Илова кардани матне, ки метавонад ҳамчун формула иҷро шавад"},
	"th": {read: "อ่านใน %s", readAny: "อ่าน", change: "เพิ่มหรือเปลี่ยนแปลงบางอย่างใน %s", delete: "ลบบางอย่างใน %s", deleteAny: "ลบบางอย่าง",
		send: "ส่งด้วย %s", dataOut: "แชร์บางอย่าง หรือเชิญหรือให้สิทธิ์เข้าถึงแก่ผู้อื่น ด้วย %s", money: "โอนย้ายเงินด้วย %s", formula: "เพิ่มข้อความที่อาจทำงานเป็นสูตรใน %s", formulaAny: "เพิ่มข้อความที่อาจทำงานเป็นสูตร"},
	"tk": {read: "Okamak: %s", readAny: "Okamak", change: "Bir zady goşmak ýa-da üýtgetmek: %s", delete: "Bir zady pozmak: %s", deleteAny: "Bir zady pozmak",
		send: "Ibermek: %s", dataOut: "Bir zady paýlaşmak, kimdir birini çagyrmak ýa-da giriş bermek: %s", money: "Pul geçirmek: %s", formula: "Formula hökmünde işläp biljek tekst goşmak: %s", formulaAny: "Formula hökmünde işläp biljek tekst goşmak"},
	"tr": {read: "Okuma: %s", readAny: "Okuma", change: "Bir şey ekleme veya değiştirme: %s", delete: "Bir şey silme: %s", deleteAny: "Bir şey silme",
		send: "Gönderme: %s", dataOut: "Bir şey paylaşma, birini davet etme veya erişim verme: %s", money: "Para aktarma: %s", formula: "Formül olarak çalışabilecek metin ekleme: %s", formulaAny: "Formül olarak çalışabilecek metin ekleme"},
	"ur": {read: "پڑھنا: %s", readAny: "پڑھنا", change: "کچھ شامل کرنا یا بدلنا: %s", delete: "کچھ حذف کرنا: %s", deleteAny: "کچھ حذف کرنا",
		send: "بھیجنا: %s", dataOut: "کچھ شیئر کرنا، یا کسی کو مدعو کرنا یا رسائی دینا: %s", money: "رقم منتقل کرنا: %s", formula: "ایسا متن شامل کرنا جو فارمولے کی طرح چل سکے: %s", formulaAny: "ایسا متن شامل کرنا جو فارمولے کی طرح چل سکے"},
	"vi": {read: "Đọc trong %s", readAny: "Đọc", change: "Thêm hoặc thay đổi gì đó trong %s", delete: "Xóa gì đó trong %s", deleteAny: "Xóa gì đó",
		send: "Gửi bằng %s", dataOut: "Chia sẻ gì đó, hoặc mời hay cấp quyền truy cập cho ai đó, bằng %s", money: "Chuyển tiền bằng %s", formula: "Thêm văn bản có thể chạy như công thức trong %s", formulaAny: "Thêm văn bản có thể chạy như công thức"},
	"zh": {read: "在 %s 中讀取", readAny: "讀取", change: "在 %s 中新增或變更內容", delete: "在 %s 中刪除內容", deleteAny: "刪除內容",
		send: "用 %s 傳送", dataOut: "用 %s 分享內容、邀請他人或授予存取權", money: "用 %s 轉移資金", formula: "在 %s 中新增可能作為公式執行的文字", formulaAny: "新增可能作為公式執行的文字"},
}

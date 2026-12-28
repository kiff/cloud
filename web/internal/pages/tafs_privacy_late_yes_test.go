package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// §8 (How long we keep it) names what tafs cloud keeps of a yes to a new taf that came after its person wrote to Coach again:
// which chat the yes came in and the taf's name, so that Coach says there that it's set up. At most 7 days, and it goes with
// that chat (the record kept beside the yes, tenant#late-yes#person). In every language, once, right after the half-made
// taf's name.
func TestTafsPrivacyRetentionNamesAYesThatCameAfterAMessage(t *testing.T) {
	pages := map[string]struct {
		page templ.Component
		line string
	}{
		"ar":   {TafsPrivacyAR(), "حين توافق على taf جديد بعد أن كتبت إلى Coach مرة أخرى: المحادثة التي جاءت فيها موافقتك واسم الـ taf، حتى يخبرك Coach فيها بأنه أُعدّ: 7 أيام على الأكثر، وأقل من ذلك إذا حُذفت تلك المحادثة."},
		"az":   {TafsPrivacyAZ(), "Coach-a yenidən yazdıqdan sonra yeni taf-a razılıq verəndə: razılığın gəldiyi söhbət və taf-ın adı, Coach orada onun qurulduğunu sizə deyə bilsin deyə: ən çoxu 7 gün, o söhbət silinərsə daha tez."},
		"bg":   {TafsPrivacyBG(), "Когато одобрите нов taf, след като отново сте писали на Coach: в кой чат е дошло одобрението и името на taf-а, за да може Coach да ви каже там, че е настроен: най-много 7 дни и по-рано, ако този чат бъде изтрит."},
		"bn":   {TafsPrivacyBN(), "Coach-কে আবার লেখার পরে আপনি যখন একটি নতুন taf-এ হ্যাঁ বলেন: হ্যাঁ কোন চ্যাটে এসেছে এবং taf-টির নাম, যাতে Coach সেখানে আপনাকে জানাতে পারে যে এটি সেট আপ হয়েছে: সর্বোচ্চ 7 দিন, এবং সেই চ্যাট মুছে ফেলা হলে তার আগেই।"},
		"ca":   {TafsPrivacyCA(), "Quan doneu el sí a un taf nou després d'haver tornat a escriure a Coach: en quin xat ha arribat el sí i el nom del taf, perquè Coach us hi pugui dir que ja està configurat: com a màxim 7 dies, i abans si s'esborra aquell xat."},
		"cs":   {TafsPrivacyCS(), "Když schválíte nový taf poté, co jste Coachovi znovu napsali: ve kterém chatu schválení přišlo a název tafu, aby vám tam Coach mohl říct, že je nastavený: nejvýše 7 dní, a dříve, pokud se ten chat smaže."},
		"de":   {TafsPrivacyDE(), "Wenn du einem neuen taf zustimmst, nachdem du Coach erneut geschrieben hast: in welchem Chat die Zustimmung kam und der Name des taf, damit Coach dir dort sagen kann, dass er eingerichtet ist: höchstens 7 Tage, und früher, wenn dieser Chat gelöscht wird."},
		"dv":   {TafsPrivacyDV(), "Coach އަށް އަލުން ލިޔުމަށްފަހު އާ taf އަކަށް ތިޔަބައިމީހާ އާން ކިޔާއިރު: އާން ލިބުނީ ކޮން ޗެޓެއްގައިކަމާއި taf ގެ ނަން، އެ ސެޓަޕްވެއްޖެކަން Coach އަށް އެތަނުގައި ތިޔަބައިމީހާއަށް ބުނެވޭނޭހެން: ގިނަވެގެން 7 ދުވަސް، އަދި އެ ޗެޓް ފޮހެލައިފިނަމަ އެއަށްވުރެ ކުރިން."},
		"dz":   {TafsPrivacyDZ(), "Coach ལུ་ ལོག་སྟེ་ འབྲི་ཞིནམ་ལས་ taf གསརཔ་ཅིག་ལུ་ ཁྱོད་ཀྱིས་ ཨིན་ ཟེར་བའི་སྐབས་: ཨིན་ ཟེར་མི་ ཁ་བཀོད་ག་ཅི་ནང་ འོང་ཡི་ག་དང་ taf གི་མིང་། Coach གིས་ དེ་ སྒྲིག་བཀོད་འབད་ཡོདཔ་ སྡེ་ཚན་དེ་ནང་ ཁྱོད་ལུ་ སླབ་ཚུགས་ནིའི་དོན་ལུ་: ཉིནམ་ 7 ལས་ མ་བཟད་ ཁ་བཀོད་དེ་ བཏོན་གཏང་པ་ཅིན་ དེ་ལས་ ཧེ་མ་།"},
		"el":   {TafsPrivacyEL(), "Όταν εγκρίνετε ένα νέο taf αφού έχετε γράψει ξανά στον Coach: σε ποια συνομιλία ήρθε η έγκριση και το όνομα του taf, ώστε ο Coach να σας πει εκεί ότι ρυθμίστηκε: το πολύ 7 ημέρες, και νωρίτερα αν διαγραφεί εκείνη η συνομιλία."},
		"en":   {TafsPrivacy(), "When you say yes to a new taf after writing to Coach again: which chat the yes came in and the taf's name, so that Coach can tell you there that it's set up: at most 7 days, and sooner if that chat is deleted."},
		"es":   {TafsPrivacyES(), "Cuando das el sí a un taf nuevo después de volver a escribir a Coach: en qué chat llegó el sí y el nombre del taf, para que Coach pueda decirte allí que ya está configurado: 7 días como máximo, y antes si se borra ese chat."},
		"et":   {TafsPrivacyET(), "Kui kinnitad uue tafi pärast seda, kui oled Coachile uuesti kirjutanud: millises vestluses kinnitus tuli ja tafi nimi, et Coach saaks sulle seal öelda, et see on seadistatud: kõige rohkem 7 päeva, ja varem, kui see vestlus kustutatakse."},
		"fr":   {TafsPrivacyFR(), "Quand vous dites oui à un nouveau taf après avoir de nouveau écrit à Coach : la conversation où votre oui est arrivé et le nom du taf, pour que Coach puisse vous y dire qu'il est configuré : 7 jours au plus, et moins si cette conversation est supprimée."},
		"he":   {TafsPrivacyHE(), "כשאתם מאשרים taf חדש אחרי שכתבתם שוב ל-Coach: באיזה צ'אט הגיע האישור ושם ה-taf, כדי ש-Coach יוכל לומר לכם שם שהוא הוגדר: 7 ימים לכל היותר, ופחות אם הצ'אט הזה נמחק."},
		"hi":   {TafsPrivacyHI(), "जब आप Coach को फिर से लिखने के बाद किसी नए taf को हाँ कहते हैं: हाँ किस चैट में आई और taf का नाम, ताकि Coach आपको वहीं बता सके कि वह सेट हो गया है: अधिक से अधिक 7 दिन, और वह चैट मिटाए जाने पर उससे पहले।"},
		"hr":   {TafsPrivacyHR(), "Kada odobrite novi taf nakon što ste ponovno pisali Coachu: u kojem je razgovoru stiglo odobrenje i naziv tafa, kako bi vam Coach ondje mogao reći da je postavljen: najviše 7 dana, a prije ako se taj razgovor izbriše."},
		"hu":   {TafsPrivacyHU(), "Ha egy új tafot azután hagysz jóvá, hogy újra írtál Coachnak: melyik csevegésben jött a jóváhagyás, és a taf neve, hogy Coach ott elmondhassa neked, hogy be van állítva: legfeljebb 7 napig, és előbb, ha azt a csevegést törlöd."},
		"hy":   {TafsPrivacyHY(), "Երբ հաստատում եք նոր taf՝ Coach-ին կրկին գրելուց հետո. որ զրույցում է եկել հաստատումը և taf-ի անունը, որպեսզի Coach-ը կարողանա այնտեղ ձեզ ասել, որ այն կարգավորված է. առավելագույնը 7 օր, և ավելի շուտ, եթե այդ զրույցը ջնջվի։"},
		"id":   {TafsPrivacyID(), "Saat Anda menyetujui taf baru setelah menulis lagi kepada Coach: di obrolan mana persetujuan itu datang dan nama taf-nya, agar Coach dapat memberi tahu Anda di sana bahwa taf itu sudah disiapkan: paling lama 7 hari, dan lebih cepat jika obrolan itu dihapus."},
		"it":   {TafsPrivacyIT(), "Quando dici sì a un nuovo taf dopo aver scritto di nuovo a Coach: in quale chat è arrivato il sì e il nome del taf, perché Coach possa dirti lì che è configurato: al massimo 7 giorni, e prima se quella chat viene eliminata."},
		"ja":   {TafsPrivacyJA(), "Coachにもう一度書いたあとで新しいtafを承認したとき：承認がどのチャットで届いたかとtafの名前（Coachがそのチャットで設定が済んだことを伝えるため）：最長7日間、そのチャットが削除されればそれより早く。"},
		"ka":   {TafsPrivacyKA(), "როცა ახალ taf-ს ამტკიცებთ მას შემდეგ, რაც Coach-ს ხელახლა მისწერეთ: რომელ ჩატში მოვიდა დამტკიცება და taf-ის სახელი, რათა Coach-მა იქ გითხრათ, რომ ის მზადაა: მაქსიმუმ 7 დღე, და უფრო ადრე, თუ ის ჩატი წაიშლება."},
		"km":   {TafsPrivacyKM(), "ពេលអ្នកយល់ព្រមលើ taf ថ្មី បន្ទាប់ពីបានសរសេរទៅ Coach ម្តងទៀត៖ ការជជែកណាដែលការយល់ព្រមបានមក និងឈ្មោះ taf ដើម្បីឱ្យ Coach អាចប្រាប់អ្នកនៅទីនោះថាវាត្រូវបានរៀបចំហើយ៖ យូរបំផុត 7 ថ្ងៃ ហើយលឿនជាងនេះ ប្រសិនបើការជជែកនោះត្រូវបានលុប។"},
		"ko":   {TafsPrivacyKO(), "Coach에게 다시 쓴 뒤 새 taf를 승인할 때: 승인이 어느 대화에서 왔는지와 taf의 이름(Coach가 그 대화에서 설정이 끝났다고 알려 드리도록): 최대 7일, 그 대화가 삭제되면 그보다 빨리."},
		"lo":   {TafsPrivacyLO(), "ເມື່ອທ່ານອະນຸມັດ taf ໃໝ່ ຫຼັງຈາກຂຽນຫາ Coach ອີກ: ການອະນຸມັດມາໃນການສົນທະນາໃດ ແລະ ຊື່ຂອງ taf, ເພື່ອໃຫ້ Coach ບອກທ່ານຢູ່ທີ່ນັ້ນໄດ້ວ່າມັນຕັ້ງຄ່າແລ້ວ: ດົນສຸດ 7 ມື້, ແລະ ໄວກວ່ານັ້ນຖ້າການສົນທະນານັ້ນຖືກລຶບ."},
		"lt":   {TafsPrivacyLT(), "Kai patvirtinate naują tafą po to, kai vėl parašėte Coach: kuriame pokalbyje atėjo patvirtinimas ir tafo pavadinimas, kad Coach galėtų jums ten pasakyti, kad jis nustatytas: ne ilgiau kaip 7 dienas, o anksčiau, jei tas pokalbis ištrinamas."},
		"lv":   {TafsPrivacyLV(), "Kad apstiprini jaunu tafu pēc jaunas ziņas Coach: kurā tērzēšanā pienāca apstiprinājums un tafa nosaukums, lai Coach tur varētu tev pateikt, ka tas ir iestatīts: ne ilgāk kā 7 dienas, un ātrāk, ja šī tērzēšana tiek dzēsta."},
		"mk":   {TafsPrivacyMK(), "Кога ќе одобрите нов taf откако повторно сте му пишале на Coach: во кој разговор стигнало одобрувањето и името на taf-от, за Coach да може таму да ви каже дека е поставен: најмногу 7 дена, а порано ако тој разговор се избрише."},
		"mn":   {TafsPrivacyMN(), "Coach-д дахин бичсэнийхээ дараа шинэ taf-ийг зөвшөөрөхөд: зөвшөөрөл аль чатад ирсэн, taf-ийн нэр, Coach тэнд танд тохируулагдсан гэдгийг хэлж чадахын тулд: хамгийн ихдээ 7 хоног, тэр чатыг устгавал түүнээс өмнө."},
		"ne":   {TafsPrivacyNE(), "Coach लाई फेरि लेखेपछि तपाईंले नयाँ taf लाई हो भन्दा: हो कुन च्याटमा आयो र taf को नाम, ताकि Coach ले त्यहीँ तपाईंलाई त्यो सेट भयो भनेर भन्न सकोस्: बढीमा 7 दिन, र त्यो च्याट मेटाइए त्योभन्दा अघि।"},
		"nl":   {TafsPrivacyNL(), "Als je ja zegt tegen een nieuw taf nadat je Coach opnieuw hebt geschreven: in welke chat het ja binnenkwam en de naam van het taf, zodat Coach je daar kan zeggen dat het is ingesteld: hoogstens 7 dagen, en eerder als die chat wordt verwijderd."},
		"pl":   {TafsPrivacyPL(), "Gdy zatwierdzasz nowego tafa po ponownym napisaniu do Coacha: w którym czacie przyszło zatwierdzenie i nazwa tafa, aby Coach mógł Ci tam powiedzieć, że jest skonfigurowany: najwyżej 7 dni, a wcześniej, jeśli ten czat zostanie usunięty."},
		"pt":   {TafsPrivacyPT(), "Quando diz sim a um taf novo depois de voltar a escrever ao Coach: em que conversa chegou o sim e o nome do taf, para que o Coach lhe possa dizer lá que está configurado: no máximo 7 dias, e menos se essa conversa for eliminada."},
		"ptbr": {TafsPrivacyPTBR(), "Quando você diz sim a um taf novo depois de escrever de novo para o Coach: em qual conversa o sim chegou e o nome do taf, para que o Coach possa te dizer ali que ele está configurado: no máximo 7 dias, e menos se essa conversa for excluída."},
		"ro":   {TafsPrivacyRO(), "Când spui da unui taf nou după ce i-ai scris din nou lui Coach: în ce conversație a venit acel da și numele tafului, ca Coach să-ți poată spune acolo că e configurat: cel mult 7 zile, și mai devreme dacă acea conversație e ștearsă."},
		"si":   {TafsPrivacySI(), "ඔබ Coach ට නැවත ලියා පසු නව taf එකකට ඔව් කියන විට: ඔව් පැමිණියේ කුමන කතාබහේද සහ taf එකේ නම, Coach ට එය සැකසූ බව ඔබට එහිදී පැවසිය හැකි වන ලෙස: උපරිම දින 7ක්, එම කතාබහ මකා දැමුවහොත් ඊට පෙර."},
		"sk":   {TafsPrivacySK(), "Keď schválite nový taf potom, čo ste Coachovi znova napísali: v ktorom chate schválenie prišlo a názov tafu, aby vám tam Coach mohol povedať, že je nastavený: najviac 7 dní, a skôr, ak sa ten chat vymaže."},
		"sl":   {TafsPrivacySL(), "Ko odobrite nov taf, potem ko ste Coachu znova pisali: v katerem klepetu je prišla odobritev in ime tafa, da vam Coach tam lahko pove, da je nastavljen: največ 7 dni, in prej, če se ta klepet izbriše."},
		"sq":   {TafsPrivacySQ(), "Kur i jepni miratimin një taf-i të ri pasi i keni shkruar sërish Coach-it: në cilën bisedë erdhi miratimi dhe emri i taf-it, që Coach t'ju thotë atje se është konfiguruar: jo më shumë se 7 ditë, dhe më herët nëse ajo bisedë fshihet."},
		"sr":   {TafsPrivacySR(), "Kada odobrite novi taf nakon što ste ponovo pisali Coachu: u kom razgovoru je stiglo odobrenje i naziv tafa, kako bi vam Coach tamo mogao reći da je podešen: najviše 7 dana, a ranije ako se taj razgovor izbriše."},
		"ta":   {TafsPrivacyTA(), "Coach க்கு மீண்டும் எழுதிய பிறகு ஒரு புதிய taf க்கு நீங்கள் ஒப்புதல் அளிக்கும்போது: ஒப்புதல் எந்த அரட்டையில் வந்தது, அந்த taf இன் பெயர், அது அமைக்கப்பட்டதை Coach அங்கே உங்களுக்குச் சொல்வதற்காக: அதிகபட்சம் 7 நாட்கள், அந்த அரட்டை நீக்கப்பட்டால் அதற்கு முன்பே."},
		"tg":   {TafsPrivacyTG(), "Вақте ки пас аз дубора ба Coach навиштан ба taf-и нав розигӣ медиҳед: розигӣ дар кадом сӯҳбат омад ва номи taf, то Coach дар он ҷо ба шумо гӯяд, ки он танзим шудааст: на зиёда аз 7 рӯз, ва пештар, агар он сӯҳбат нест карда шавад."},
		"th":   {TafsPrivacyTH(), "เมื่อคุณอนุมัติ taf ใหม่หลังจากเขียนถึง Coach อีกครั้ง: การอนุมัติมาในแชทใด และชื่อของ taf เพื่อให้ Coach บอกคุณในแชทนั้นได้ว่าตั้งค่าเสร็จแล้ว: นานสุด 7 วัน และเร็วกว่านั้นหากแชทนั้นถูกลบ"},
		"tk":   {TafsPrivacyTK(), "Coach-a täzeden ýazanyňyzdan soň täze taf-a razylyk berseňiz: razylygyň haýsy söhbetdeşlikde gelendigi we taf-yň ady, Coach size şol ýerde onuň sazlanandygyny aýdyp biler ýaly: iň köp 7 gün, şol söhbetdeşlik pozulsa ondan has ir."},
		"tr":   {TafsPrivacyTR(), "Coach'a yeniden yazdıktan sonra yeni bir taf'a onay verdiğinizde: onayın hangi sohbette geldiği ve taf'ın adı, Coach size orada kurulduğunu söyleyebilsin diye: en çok 7 gün, o sohbet silinirse daha erken."},
		"ur":   {TafsPrivacyUR(), "جب آپ Coach کو دوبارہ لکھنے کے بعد کسی نئے taf کو ہاں کہتے ہیں: ہاں کس چیٹ میں آئی اور taf کا نام، تاکہ Coach آپ کو وہیں بتا سکے کہ وہ سیٹ اپ ہو گیا ہے: زیادہ سے زیادہ 7 دن، اور وہ چیٹ حذف ہونے پر اس سے پہلے۔"},
		"vi":   {TafsPrivacyVI(), "Khi bạn đồng ý với một taf mới sau khi đã viết lại cho Coach: cuộc trò chuyện mà lời đồng ý đến và tên của taf, để Coach có thể báo cho bạn ở đó rằng nó đã được thiết lập: tối đa 7 ngày, và sớm hơn nếu cuộc trò chuyện đó bị xóa."},
		"zh":   {TafsPrivacyZH(), "在您再次寫訊息給 Coach 之後才核准新的 taf 時：核准是在哪個對話中送達，以及該 taf 的名稱，好讓 Coach 能在那裡告訴您它已設定完成：最多 7 天，若該對話被刪除則更早。"},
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
			t.Errorf("%s: §8 doesn't name what's kept of a yes that came after a message, and its 7 days, once", lang)
		}
	}
}

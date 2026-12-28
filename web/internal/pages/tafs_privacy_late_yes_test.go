package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// §8 (How long we keep it) names what tafs cloud keeps of a yes to a new taf that came after its person wrote to Coach again:
// which chat the yes came in and the taf's name, so that its person hears in that chat if it couldn't be made. At most 7 days, and it goes with
// that chat (the record kept beside the yes, tenant#late-yes#person). In every language, once, right after the half-made
// taf's name.
func TestTafsPrivacyRetentionNamesAYesThatCameAfterAMessage(t *testing.T) {
	pages := map[string]struct {
		page templ.Component
		line string
	}{
		"ar":   {TafsPrivacyAR(), "حين توافق على taf جديد بعد أن كتبت إلى Coach مرة أخرى: المحادثة التي جاءت فيها موافقتك واسم الـ taf، حتى تعرف في تلك المحادثة إن تعذّر إنشاؤه: 7 أيام على الأكثر، وأقل من ذلك إذا حُذفت تلك المحادثة."},
		"az":   {TafsPrivacyAZ(), "Coach-a yenidən yazdıqdan sonra yeni taf-a razılıq verəndə: razılığın gəldiyi söhbət və taf-ın adı, o yaradıla bilməsə, bunu həmin söhbətdə eşidəsiniz deyə: ən çoxu 7 gün, o söhbət silinərsə daha tez."},
		"bg":   {TafsPrivacyBG(), "Когато одобрите нов taf, след като отново сте писали на Coach: в кой чат е дошло одобрението и името на taf-а, за да научите в този чат, ако не е могъл да бъде създаден: най-много 7 дни и по-рано, ако този чат бъде изтрит."},
		"bn":   {TafsPrivacyBN(), "Coach-কে আবার লেখার পরে আপনি যখন একটি নতুন taf-এ হ্যাঁ বলেন: হ্যাঁ কোন চ্যাটে এসেছে এবং taf-টির নাম, যাতে এটি তৈরি করা না গেলে আপনি সেই চ্যাটেই তা জানতে পারেন: সর্বোচ্চ 7 দিন, এবং সেই চ্যাট মুছে ফেলা হলে তার আগেই।"},
		"ca":   {TafsPrivacyCA(), "Quan doneu el sí a un taf nou després d'haver tornat a escriure a Coach: en quin xat ha arribat el sí i el nom del taf, perquè, si no s'ha pogut crear, ho sapigueu en aquell xat: com a màxim 7 dies, i abans si s'esborra aquell xat."},
		"cs":   {TafsPrivacyCS(), "Když schválíte nový taf poté, co jste Coachovi znovu napsali: ve kterém chatu schválení přišlo a název tafu, abyste se v tom chatu dozvěděli, pokud ho nešlo vytvořit: nejvýše 7 dní, a dříve, pokud se ten chat smaže."},
		"de":   {TafsPrivacyDE(), "Wenn du einem neuen taf zustimmst, nachdem du Coach erneut geschrieben hast: in welchem Chat die Zustimmung kam und der Name des taf, damit du in diesem Chat erfährst, wenn er nicht erstellt werden konnte: höchstens 7 Tage, und früher, wenn dieser Chat gelöscht wird."},
		"dv":   {TafsPrivacyDV(), "Coach އަށް އަލުން ލިޔުމަށްފަހު އާ taf އަކަށް ތިޔަބައިމީހާ އާން ކިޔާއިރު: އާން ލިބުނީ ކޮން ޗެޓެއްގައިކަމާއި taf ގެ ނަން، އެ ހެދޭނެ ނުވެއްޖެނަމަ، އެ ޗެޓުގައި ތިޔަބައިމީހާއަށް އެކަން އެނގޭނޭހެން: ގިނަވެގެން 7 ދުވަސް، އަދި އެ ޗެޓް ފޮހެލައިފިނަމަ އެއަށްވުރެ ކުރިން."},
		"dz":   {TafsPrivacyDZ(), "Coach ལུ་ ལོག་སྟེ་ འབྲི་ཞིནམ་ལས་ taf གསརཔ་ཅིག་ལུ་ ཁྱོད་ཀྱིས་ ཨིན་ ཟེར་བའི་སྐབས་: ཨིན་ ཟེར་མི་ ཁ་བཀོད་ག་ཅི་ནང་ འོང་ཡི་ག་དང་ taf གི་མིང་། དེ་ བཟོ་མ་ཚུགས་པ་ཅིན་ ཁ་བཀོད་དེ་ནང་ ཁྱོད་ཀྱིས་ ཤེས་ཚུགས་ནིའི་དོན་ལུ་: ཉིནམ་ 7 ལས་ མ་བཟད་ ཁ་བཀོད་དེ་ བཏོན་གཏང་པ་ཅིན་ དེ་ལས་ ཧེ་མ་།"},
		"el":   {TafsPrivacyEL(), "Όταν εγκρίνετε ένα νέο taf αφού έχετε γράψει ξανά στον Coach: σε ποια συνομιλία ήρθε η έγκριση και το όνομα του taf, ώστε να μάθετε σε εκείνη τη συνομιλία αν δεν μπόρεσε να δημιουργηθεί: το πολύ 7 ημέρες, και νωρίτερα αν διαγραφεί εκείνη η συνομιλία."},
		"en":   {TafsPrivacy(), "When you say yes to a new taf after writing to Coach again: which chat the yes came in and the taf's name, so that you hear in that chat if it couldn't be made: at most 7 days, and sooner if that chat is deleted."},
		"es":   {TafsPrivacyES(), "Cuando das el sí a un taf nuevo después de volver a escribir a Coach: en qué chat llegó el sí y el nombre del taf, para que, si no se pudo crear, te enteres en ese chat: 7 días como máximo, y antes si se borra ese chat."},
		"et":   {TafsPrivacyET(), "Kui kinnitad uue tafi pärast seda, kui oled Coachile uuesti kirjutanud: millises vestluses kinnitus tuli ja tafi nimi, et kuuleksid selles vestluses, kui seda ei õnnestunud luua: kõige rohkem 7 päeva, ja varem, kui see vestlus kustutatakse."},
		"fr":   {TafsPrivacyFR(), "Quand vous dites oui à un nouveau taf après avoir de nouveau écrit à Coach : la conversation où votre oui est arrivé et le nom du taf, pour que vous l'appreniez dans cette conversation s'il n'a pas pu être créé : 7 jours au plus, et moins si cette conversation est supprimée."},
		"he":   {TafsPrivacyHE(), "כשאתם מאשרים taf חדש אחרי שכתבתם שוב ל-Coach: באיזה צ'אט הגיע האישור ושם ה-taf, כדי שתשמעו בצ'אט הזה אם לא ניתן היה ליצור אותו: 7 ימים לכל היותר, ופחות אם הצ'אט הזה נמחק."},
		"hi":   {TafsPrivacyHI(), "जब आप Coach को फिर से लिखने के बाद किसी नए taf को हाँ कहते हैं: हाँ किस चैट में आई और taf का नाम, ताकि अगर वह बन न सका हो, तो आपको उसी चैट में पता चले: अधिक से अधिक 7 दिन, और वह चैट मिटाए जाने पर उससे पहले।"},
		"hr":   {TafsPrivacyHR(), "Kada odobrite novi taf nakon što ste ponovno pisali Coachu: u kojem je razgovoru stiglo odobrenje i naziv tafa, kako biste u tom razgovoru saznali ako ga nije bilo moguće napraviti: najviše 7 dana, a prije ako se taj razgovor izbriše."},
		"hu":   {TafsPrivacyHU(), "Ha egy új tafot azután hagysz jóvá, hogy újra írtál Coachnak: melyik csevegésben jött a jóváhagyás, és a taf neve, hogy abban a csevegésben megtudd, ha nem sikerült elkészíteni: legfeljebb 7 napig, és előbb, ha azt a csevegést törlöd."},
		"hy":   {TafsPrivacyHY(), "Երբ հաստատում եք նոր taf՝ Coach-ին կրկին գրելուց հետո. որ զրույցում է եկել հաստատումը և taf-ի անունը, որպեսզի այդ զրույցում իմանաք, եթե այն հնարավոր չեղավ ստեղծել. առավելագույնը 7 օր, և ավելի շուտ, եթե այդ զրույցը ջնջվի։"},
		"id":   {TafsPrivacyID(), "Saat Anda menyetujui taf baru setelah menulis lagi kepada Coach: di obrolan mana persetujuan itu datang dan nama taf-nya, agar Anda tahu di obrolan itu jika taf tersebut tidak dapat dibuat: paling lama 7 hari, dan lebih cepat jika obrolan itu dihapus."},
		"it":   {TafsPrivacyIT(), "Quando dici sì a un nuovo taf dopo aver scritto di nuovo a Coach: in quale chat è arrivato il sì e il nome del taf, perché tu sappia in quella chat se non è stato possibile crearlo: al massimo 7 giorni, e prima se quella chat viene eliminata."},
		"ja":   {TafsPrivacyJA(), "Coachにもう一度書いたあとで新しいtafを承認したとき：承認がどのチャットで届いたかとtafの名前（作成できなかった場合に、そのチャットでお知らせするため）：最長7日間、そのチャットが削除されればそれより早く。"},
		"ka":   {TafsPrivacyKA(), "როცა ახალ taf-ს ამტკიცებთ მას შემდეგ, რაც Coach-ს ხელახლა მისწერეთ: რომელ ჩატში მოვიდა დამტკიცება და taf-ის სახელი, რათა იმ ჩატში გაიგოთ, თუ მისი შექმნა ვერ მოხერხდა: მაქსიმუმ 7 დღე, და უფრო ადრე, თუ ის ჩატი წაიშლება."},
		"km":   {TafsPrivacyKM(), "ពេលអ្នកយល់ព្រមលើ taf ថ្មី បន្ទាប់ពីបានសរសេរទៅ Coach ម្តងទៀត៖ ការជជែកណាដែលការយល់ព្រមបានមក និងឈ្មោះ taf ដើម្បីឱ្យអ្នកដឹងនៅក្នុងការជជែកនោះ ប្រសិនបើវាមិនអាចបង្កើតបាន៖ យូរបំផុត 7 ថ្ងៃ ហើយលឿនជាងនេះ ប្រសិនបើការជជែកនោះត្រូវបានលុប។"},
		"ko":   {TafsPrivacyKO(), "Coach에게 다시 쓴 뒤 새 taf를 승인할 때: 승인이 어느 대화에서 왔는지와 taf의 이름(만들지 못했을 때 그 대화에서 알려 드리도록): 최대 7일, 그 대화가 삭제되면 그보다 빨리."},
		"lo":   {TafsPrivacyLO(), "ເມື່ອທ່ານອະນຸມັດ taf ໃໝ່ ຫຼັງຈາກຂຽນຫາ Coach ອີກ: ການອະນຸມັດມາໃນການສົນທະນາໃດ ແລະ ຊື່ຂອງ taf, ເພື່ອໃຫ້ທ່ານຮູ້ໃນການສົນທະນານັ້ນ ຖ້າມັນສ້າງບໍ່ໄດ້: ດົນສຸດ 7 ມື້, ແລະ ໄວກວ່ານັ້ນຖ້າການສົນທະນານັ້ນຖືກລຶບ."},
		"lt":   {TafsPrivacyLT(), "Kai patvirtinate naują tafą po to, kai vėl parašėte Coach: kuriame pokalbyje atėjo patvirtinimas ir tafo pavadinimas, kad tame pokalbyje sužinotumėte, jei jo nepavyko sukurti: ne ilgiau kaip 7 dienas, o anksčiau, jei tas pokalbis ištrinamas."},
		"lv":   {TafsPrivacyLV(), "Kad apstiprini jaunu tafu pēc jaunas ziņas Coach: kurā tērzēšanā pienāca apstiprinājums un tafa nosaukums, lai tu tajā tērzēšanā uzzinātu, ja to neizdevās izveidot: ne ilgāk kā 7 dienas, un ātrāk, ja šī tērzēšana tiek dzēsta."},
		"mk":   {TafsPrivacyMK(), "Кога ќе одобрите нов taf откако повторно сте му пишале на Coach: во кој разговор стигнало одобрувањето и името на taf-от, за да дознаете во тој разговор ако не можел да се направи: најмногу 7 дена, а порано ако тој разговор се избрише."},
		"mn":   {TafsPrivacyMN(), "Coach-д дахин бичсэнийхээ дараа шинэ taf-ийг зөвшөөрөхөд: зөвшөөрөл аль чатад ирсэн, taf-ийн нэр, үүсгэж чадаагүй бол та тэр чатаас мэдэхийн тулд: хамгийн ихдээ 7 хоног, тэр чатыг устгавал түүнээс өмнө."},
		"ne":   {TafsPrivacyNE(), "Coach लाई फेरि लेखेपछि तपाईंले नयाँ taf लाई हो भन्दा: हो कुन च्याटमा आयो र taf को नाम, ताकि त्यो बन्न सकेन भने तपाईंले त्यही च्याटमा थाहा पाउनुहोस्: बढीमा 7 दिन, र त्यो च्याट मेटाइए त्योभन्दा अघि।"},
		"nl":   {TafsPrivacyNL(), "Als je ja zegt tegen een nieuw taf nadat je Coach opnieuw hebt geschreven: in welke chat het ja binnenkwam en de naam van het taf, zodat je in die chat hoort als het niet gemaakt kon worden: hoogstens 7 dagen, en eerder als die chat wordt verwijderd."},
		"pl":   {TafsPrivacyPL(), "Gdy zatwierdzasz nowego tafa po ponownym napisaniu do Coacha: w którym czacie przyszło zatwierdzenie i nazwa tafa, aby w tym czacie pojawiła się informacja, jeśli nie udało się go utworzyć: najwyżej 7 dni, a wcześniej, jeśli ten czat zostanie usunięty."},
		"pt":   {TafsPrivacyPT(), "Quando diz sim a um taf novo depois de voltar a escrever ao Coach: em que conversa chegou o sim e o nome do taf, para que saiba nessa conversa se não foi possível criá-lo: no máximo 7 dias, e menos se essa conversa for eliminada."},
		"ptbr": {TafsPrivacyPTBR(), "Quando você diz sim a um taf novo depois de escrever de novo para o Coach: em qual conversa o sim chegou e o nome do taf, para que você saiba nessa conversa se não foi possível criá-lo: no máximo 7 dias, e menos se essa conversa for excluída."},
		"ro":   {TafsPrivacyRO(), "Când spui da unui taf nou după ce i-ai scris din nou lui Coach: în ce conversație a venit acel da și numele tafului, ca să afli în acea conversație dacă nu a putut fi creat: cel mult 7 zile, și mai devreme dacă acea conversație e ștearsă."},
		"si":   {TafsPrivacySI(), "ඔබ Coach ට නැවත ලියා පසු නව taf එකකට ඔව් කියන විට: ඔව් පැමිණියේ කුමන කතාබහේද සහ taf එකේ නම, එය සෑදිය නොහැකි වූයේ නම්, ඔබට එම කතාබහේදී එය දැනගත හැකි වන ලෙස: උපරිම දින 7ක්, එම කතාබහ මකා දැමුවහොත් ඊට පෙර."},
		"sk":   {TafsPrivacySK(), "Keď schválite nový taf potom, čo ste Coachovi znova napísali: v ktorom chate schválenie prišlo a názov tafu, aby ste sa v tom chate dozvedeli, ak ho nebolo možné vytvoriť: najviac 7 dní, a skôr, ak sa ten chat vymaže."},
		"sl":   {TafsPrivacySL(), "Ko odobrite nov taf, potem ko ste Coachu znova pisali: v katerem klepetu je prišla odobritev in ime tafa, da v tem klepetu izveste, če ga ni bilo mogoče ustvariti: največ 7 dni, in prej, če se ta klepet izbriše."},
		"sq":   {TafsPrivacySQ(), "Kur i jepni miratimin një taf-i të ri pasi i keni shkruar sërish Coach-it: në cilën bisedë erdhi miratimi dhe emri i taf-it, që ta mësoni në atë bisedë nëse nuk mund të krijohej: jo më shumë se 7 ditë, dhe më herët nëse ajo bisedë fshihet."},
		"sr":   {TafsPrivacySR(), "Kada odobrite novi taf nakon što ste ponovo pisali Coachu: u kom razgovoru je stiglo odobrenje i naziv tafa, kako biste u tom razgovoru saznali ako nije mogao da se napravi: najviše 7 dana, a ranije ako se taj razgovor izbriše."},
		"ta":   {TafsPrivacyTA(), "Coach க்கு மீண்டும் எழுதிய பிறகு ஒரு புதிய taf க்கு நீங்கள் ஒப்புதல் அளிக்கும்போது: ஒப்புதல் எந்த அரட்டையில் வந்தது, அந்த taf இன் பெயர், அதை உருவாக்க முடியாவிட்டால், அந்த அரட்டையிலேயே நீங்கள் அறிவதற்காக: அதிகபட்சம் 7 நாட்கள், அந்த அரட்டை நீக்கப்பட்டால் அதற்கு முன்பே."},
		"tg":   {TafsPrivacyTG(), "Вақте ки пас аз дубора ба Coach навиштан ба taf-и нав розигӣ медиҳед: розигӣ дар кадом сӯҳбат омад ва номи taf, то агар сохта нашуда бошад, шумо дар он сӯҳбат хабар ёбед: на зиёда аз 7 рӯз, ва пештар, агар он сӯҳбат нест карда шавад."},
		"th":   {TafsPrivacyTH(), "เมื่อคุณอนุมัติ taf ใหม่หลังจากเขียนถึง Coach อีกครั้ง: การอนุมัติมาในแชทใด และชื่อของ taf เพื่อให้คุณทราบในแชทนั้นหากสร้างไม่ได้: นานสุด 7 วัน และเร็วกว่านั้นหากแชทนั้นถูกลบ"},
		"tk":   {TafsPrivacyTK(), "Coach-a täzeden ýazanyňyzdan soň täze taf-a razylyk berseňiz: razylygyň haýsy söhbetdeşlikde gelendigi we taf-yň ady, ol döredilip bilinmese, siz muny şol söhbetdeşlikde eşider ýaly: iň köp 7 gün, şol söhbetdeşlik pozulsa ondan has ir."},
		"tr":   {TafsPrivacyTR(), "Coach'a yeniden yazdıktan sonra yeni bir taf'a onay verdiğinizde: onayın hangi sohbette geldiği ve taf'ın adı, oluşturulamadıysa bunu o sohbette öğrenesiniz diye: en çok 7 gün, o sohbet silinirse daha erken."},
		"ur":   {TafsPrivacyUR(), "جب آپ Coach کو دوبارہ لکھنے کے بعد کسی نئے taf کو ہاں کہتے ہیں: ہاں کس چیٹ میں آئی اور taf کا نام، تاکہ اگر وہ بن نہ سکا ہو تو آپ کو اسی چیٹ میں پتا چلے: زیادہ سے زیادہ 7 دن، اور وہ چیٹ حذف ہونے پر اس سے پہلے۔"},
		"vi":   {TafsPrivacyVI(), "Khi bạn đồng ý với một taf mới sau khi đã viết lại cho Coach: cuộc trò chuyện mà lời đồng ý đến và tên của taf, để bạn biết trong cuộc trò chuyện đó nếu không thể tạo nó: tối đa 7 ngày, và sớm hơn nếu cuộc trò chuyện đó bị xóa."},
		"zh":   {TafsPrivacyZH(), "在您再次寫訊息給 Coach 之後才核准新的 taf 時：核准是在哪個對話中送達，以及該 taf 的名稱，好讓您在無法建立時於該對話中得知：最多 7 天，若該對話被刪除則更早。"},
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

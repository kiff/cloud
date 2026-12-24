package pages

// bankDataWords is the item for bank data, per language, in /privacy's
// categories of personal data and /tafs/privacy's list of what tafs collects:
// its label and its text. No bank, nor any other account that holds a person's
// own money, can be connected (planque refuses each way in since 24 December
// 2026), so the item names no bank and says a taf reads nothing there. A
// connection's record made before that day is said where tafs/privacy speaks
// of connection records.
type bankDataItem struct{ Label, Text string }

func bankDataWords(lang string) bankDataItem {
	if w, ok := bankDataText[lang]; ok {
		return w
	}
	return bankDataText["en"]
}

var bankDataText = map[string]bankDataItem{
	"en":    {"Your bank:", "no bank, and no other account that holds a person's own money, can be connected, so a taf reads nothing there."},
	"de":    {"Deine Bank:", "Keine Bank und kein anderes Konto, auf dem das eigene Geld einer Person liegt, kann verbunden werden, daher liest ein taf dort nichts."},
	"es":    {"Tu banco:", "no se puede conectar ningún banco ni ninguna otra cuenta que guarde el dinero propio de una persona, así que un taf no lee nada allí."},
	"fr":    {"Votre banque :", "aucune banque, ni aucun autre compte qui détient l'argent d'une personne, ne peut être connecté : un taf n'y lit donc rien."},
	"it":    {"La tua banca:", "non si può collegare nessuna banca né nessun altro conto che custodisce il denaro di una persona, quindi un taf non vi legge nulla."},
	"nl":    {"Je bank:", "geen bank en geen andere rekening waarop iemands eigen geld staat, kan worden gekoppeld, dus een taf leest daar niets."},
	"pl":    {"Twój bank:", "nie można połączyć żadnego banku ani innego konta, na którym są własne pieniądze danej osoby, więc taf nic tam nie czyta."},
	"pt":    {"O seu banco:", "não é possível ligar nenhum banco, nem nenhuma outra conta que guarde o dinheiro de uma pessoa, por isso um taf não lê nada aí."},
	"pt-br": {"Seu banco:", "não é possível conectar nenhum banco, nem nenhuma outra conta que guarde o dinheiro de uma pessoa, então um taf não lê nada lá."},
	"ko":    {"사용자의 은행:", "은행이나 개인의 돈을 보관하는 다른 계좌는 연결할 수 없으므로 taf는 그곳에서 아무것도 읽지 않습니다."},
	"ja":    {"あなたの銀行：", "銀行や、個人のお金を預けているほかの口座は接続できないため、tafがそこから読むものはありません。"},
	"et":    {"Teie pank:", "ühtegi panka ega muud kontot, kus hoitakse inimese enda raha, ei saa ühendada, nii et taf ei loe sealt midagi."},
	"ar":    {"مصرفك:", "لا يمكن ربط أي مصرف، ولا أي حساب آخر يحفظ مال الشخص نفسه، لذلك لا يقرأ taf شيئًا هناك."},
	"az":    {"Bankınız:", "heç bir bank və ya şəxsin öz pulunu saxlayan başqa hesab qoşula bilməz, ona görə də taf orada heç nə oxumur."},
	"bg":    {"Вашата банка:", "не може да се свърже нито банка, нито друга сметка, в която се пазят собствените пари на човек, затова taf не чете нищо там."},
	"bn":    {"আপনার ব্যাংক:", "কোনো ব্যাংক, বা কোনো ব্যক্তির নিজের টাকা রাখা অন্য কোনো অ্যাকাউন্ট, সংযুক্ত করা যায় না, তাই একটি taf সেখানে কিছুই পড়ে না।"},
	"ca":    {"El vostre banc:", "no es pot connectar cap banc ni cap altre compte que guardi els diners propis d'una persona, així que un taf no hi llegeix res."},
	"cs":    {"Vaše banka:", "žádnou banku ani jiný účet, na kterém jsou vlastní peníze člověka, nelze připojit, takže taf tam nic nečte."},
	"dv":    {"ތިބާގެ ބޭންކު:", "އެއްވެސް ބޭންކެއް، ނުވަތަ މީހެއްގެ އަމިއްލަ ފައިސާ ރައްކާކުރާ އެހެން އެކައުންޓެއް ގުޅޭކަށް ނެތް، އެހެންކަމުން taf އަކަށް އެތަނުން އެއްވެސް އެއްޗެއް ނުކިޔޭ."},
	"dz":    {"ཁྱོད་ཀྱི་དངུལ་ཁང་:", "དངུལ་ཁང་ ཡང་ན་ མི་རང་གི་དངུལ་བཞག་སའི་རྩིས་ཐོ་གཞན་ག་ཡང་ མཐུད་མི་ཚུགས། དེ་འབདཝ་ལས་ taf གིས་ དེ་ཁར་ ག་ནི་ཡང་ མི་ལྷག"},
	"el":    {"Η τράπεζά σας:", "καμία τράπεζα, ούτε άλλος λογαριασμός που κρατά τα χρήματα ενός ατόμου, δεν μπορεί να συνδεθεί, οπότε ένα taf δεν διαβάζει τίποτα εκεί."},
	"he":    {"הבנק שלך:", "אי אפשר לחבר שום בנק, וגם לא חשבון אחר שמחזיק את הכסף של אדם, ולכן taf לא קורא שם דבר."},
	"hi":    {"आपका बैंक:", "कोई बैंक, या किसी व्यक्ति का अपना पैसा रखने वाला कोई दूसरा खाता, जोड़ा नहीं जा सकता, इसलिए एक taf वहाँ से कुछ नहीं पढ़ता।"},
	"hr":    {"Vaša banka:", "nijedna banka ni drugi račun na kojem je nečiji novac ne može se povezati, pa taf ondje ništa ne čita."},
	"hu":    {"Az Ön bankja:", "sem bankot, sem más olyan számlát, amelyen egy személy saját pénze van, nem lehet összekapcsolni, így egy taf ott semmit sem olvas."},
	"hy":    {"Ձեր բանկը.", "ոչ մի բանկ, ոչ էլ անձի սեփական գումարը պահող այլ հաշիվ չի կարող միացվել, ուստի taf-ն այնտեղ ոչինչ չի կարդում։"},
	"id":    {"Bank Anda:", "tidak ada bank, maupun akun lain yang menyimpan uang milik seseorang, yang dapat dihubungkan, jadi taf tidak membaca apa pun di sana."},
	"ka":    {"თქვენი ბანკი:", "ვერც ერთი ბანკი და ვერც სხვა ანგარიში, სადაც პირის საკუთარი ფული ინახება, ვერ დაუკავშირდება, ამიტომ taf იქ არაფერს კითხულობს."},
	"km":    {"ធនាគាររបស់អ្នក៖", "មិនអាចភ្ជាប់ធនាគារ ឬគណនីផ្សេងទៀតដែលរក្សាលុយផ្ទាល់ខ្លួនរបស់មនុស្សបានទេ ដូច្នេះ taf មិនអានអ្វីនៅទីនោះទេ។"},
	"lo":    {"ທະນາຄານຂອງທ່ານ:", "ບໍ່ສາມາດເຊື່ອມຕໍ່ທະນາຄານ ຫຼື ບັນຊີອື່ນທີ່ເກັບເງິນຂອງບຸກຄົນໄດ້, ດັ່ງນັ້ນ taf ບໍ່ອ່ານຫຍັງຢູ່ທີ່ນັ້ນ."},
	"lt":    {"Jūsų bankas:", "negalima prijungti nei banko, nei kitos sąskaitos, kurioje laikomi asmens pinigai, todėl taf ten nieko neskaito."},
	"lv":    {"Jūsu banka:", "nevar pievienot nevienu banku vai citu kontu, kurā glabājas personas nauda, tāpēc taf tur neko nelasa."},
	"mk":    {"Вашата банка:", "не може да се поврзе ниту банка, ниту друга сметка во која се чуваат сопствените пари на лицето, па taf таму не чита ништо."},
	"mn":    {"Таны банк:", "ямар ч банк, эсвэл хүний өөрийн мөнгийг хадгалдаг өөр данс холбох боломжгүй тул taf тэндээс юу ч уншихгүй."},
	"ne":    {"तपाईंको बैंक:", "कुनै बैंक, वा व्यक्तिको आफ्नै पैसा राख्ने अर्को कुनै खाता जोड्न सकिँदैन, त्यसैले taf ले त्यहाँबाट केही पढ्दैन।"},
	"ro":    {"Banca ta:", "nu se poate conecta nicio bancă și niciun alt cont care păstrează banii unei persoane, așa că un taf nu citește nimic acolo."},
	"si":    {"ඔබේ බැංකුව:", "කිසිදු බැංකුවක්, හෝ පුද්ගලයෙකුගේම මුදල් තබා ඇති වෙනත් ගිණුමක්, සම්බන්ධ කළ නොහැක, එබැවින් taf එකක් එහි කිසිවක් නොකියවයි."},
	"sk":    {"Vaša banka:", "žiadnu banku ani iný účet, na ktorom sú vlastné peniaze človeka, nemožno pripojiť, takže taf tam nič nečíta."},
	"sl":    {"Vaša banka:", "nobene banke in nobenega drugega računa, na katerem je denar osebe, ni mogoče povezati, zato taf tam ničesar ne bere."},
	"sq":    {"Banka juaj:", "asnjë bankë dhe asnjë llogari tjetër që mban paratë e një personi nuk mund të lidhet, ndaj një taf nuk lexon asgjë atje."},
	"sr":    {"Vaša banka:", "nijedna banka ni drugi račun na kome se čuva novac osobe ne može da se poveže, pa taf tamo ništa ne čita."},
	"ta":    {"உங்கள் வங்கி:", "எந்த வங்கியையும், ஒருவரின் சொந்தப் பணத்தை வைத்திருக்கும் வேறு எந்தக் கணக்கையும் இணைக்க முடியாது, எனவே taf அங்கு எதையும் படிப்பதில்லை."},
	"tg":    {"Бонки шумо:", "ягон бонк ё ҳисоби дигаре, ки пули худи шахсро нигоҳ медорад, пайваст карда намешавад, бинобар ин taf дар он ҷо ҳеҷ чиз намехонад."},
	"th":    {"ธนาคารของคุณ:", "ไม่สามารถเชื่อมต่อธนาคาร หรือบัญชีอื่นที่เก็บเงินของบุคคลได้ ดังนั้น taf จึงไม่อ่านอะไรจากที่นั่น"},
	"tk":    {"Siziň bankyňyz:", "hiç bir bank ýa-da adamyň öz pulyny saklaýan başga hasap birikdirilip bilinmeýär, şonuň üçin taf ol ýerden hiç zat okamaýar."},
	"tr":    {"Bankanız:", "hiçbir banka ya da kişinin kendi parasını tutan başka bir hesap bağlanamaz, bu yüzden bir taf orada hiçbir şey okumaz."},
	"ur":    {"آپ کا بینک:", "کوئی بینک، یا کسی شخص کی اپنی رقم رکھنے والا کوئی اور اکاؤنٹ، جوڑا نہیں جا سکتا، اس لیے taf وہاں سے کچھ نہیں پڑھتا۔"},
	"vi":    {"Ngân hàng của bạn:", "không thể kết nối ngân hàng nào, hay tài khoản nào khác giữ tiền của một người, nên taf không đọc gì ở đó."},
	"zh":    {"您的銀行：", "無法連接任何銀行，或任何存放個人自有資金的其他帳戶，因此 taf 不會從那裡讀取任何內容。"},
}

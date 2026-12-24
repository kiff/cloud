package pages

// bankDataWords is the item for bank data, per language, in /privacy's
// categories of personal data and /tafs/privacy's list of what tafs collects:
// its label and its text. No bank, nor any other account that holds a person's
// own money, is offered to connect (planque refuses each way in since 24
// December 2026), and one that turns up among the apps is taken out once it's
// seen: the item says that, which holds on any day, and names no bank. A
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
	"en":    {"Your bank:", "tafs doesn't offer a bank, or any other account that holds a person's own money, to connect; one that turns up among the apps a taf can use is taken out as soon as we've seen it."},
	"de":    {"Deine Bank:", "tafs bietet keine Bank und kein anderes Konto, auf dem das eigene Geld einer Person liegt, zum Verbinden an; taucht eines unter den Apps auf, die ein taf nutzen kann, nehmen wir es heraus, sobald wir es gesehen haben."},
	"es":    {"Tu banco:", "tafs no ofrece conectar un banco ni ninguna otra cuenta que guarde el dinero propio de una persona; si aparece una entre las apps que un taf puede usar, la retiramos en cuanto la vemos."},
	"fr":    {"Votre banque :", "tafs ne propose de connecter ni banque ni aucun autre compte qui détient l'argent d'une personne ; s'il en apparaît un parmi les apps qu'un taf peut utiliser, nous le retirons dès que nous l'avons vu."},
	"it":    {"La tua banca:", "tafs non offre di collegare una banca né alcun altro conto che custodisce il denaro di una persona; se ne compare uno tra le app che un taf può usare, lo togliamo appena lo vediamo."},
	"nl":    {"Je bank:", "tafs biedt geen bank of andere rekening waarop iemands eigen geld staat aan om te koppelen; duikt er een op tussen de apps die een taf kan gebruiken, dan halen we die weg zodra we hem zien."},
	"pl":    {"Twój bank:", "tafs nie oferuje połączenia z bankiem ani z innym kontem, na którym są własne pieniądze danej osoby; jeśli takie pojawi się wśród aplikacji, z których taf może korzystać, usuwamy je, gdy tylko je zauważymy."},
	"pt":    {"O seu banco:", "o tafs não oferece ligar um banco, nem outra conta que guarde o dinheiro de uma pessoa; se aparecer uma entre as apps que um taf pode usar, retiramo-la assim que a vemos."},
	"pt-br": {"Seu banco:", "o tafs não oferece conectar um banco, nem outra conta que guarde o dinheiro de uma pessoa; se aparecer uma entre os apps que um taf pode usar, nós a retiramos assim que a vemos."},
	"ko":    {"사용자의 은행:", "tafs는 은행이나 개인의 돈을 보관하는 다른 계좌의 연결을 제공하지 않습니다. taf가 사용할 수 있는 앱 중에 그런 것이 나타나면 확인하는 즉시 제외합니다."},
	"ja":    {"あなたの銀行：", "tafsは、銀行や、個人のお金を預けているほかの口座の接続を提供していません。tafが使えるアプリの中にそうしたものが現れた場合は、確認しだい取り除きます。"},
	"et":    {"Teie pank:", "tafs ei paku ühendamiseks panka ega muud kontot, kus hoitakse inimese enda raha; kui selline ilmub rakenduste hulka, mida taf saab kasutada, eemaldame selle kohe, kui seda näeme."},
	"ar":    {"مصرفك:", "لا يتيح tafs ربط أي مصرف أو أي حساب آخر يحفظ مال الشخص نفسه؛ وإذا ظهر أحدها بين التطبيقات التي يمكن لـ taf استخدامها، نزيله بمجرد أن نراه."},
	"az":    {"Bankınız:", "tafs bankı və ya şəxsin öz pulunu saxlayan başqa hesabı qoşmağı təklif etmir; taf-ın istifadə edə biləcəyi tətbiqlər arasında belə biri peyda olarsa, onu görən kimi çıxarırıq."},
	"bg":    {"Вашата банка:", "tafs не предлага свързване на банка или друга сметка, в която се пазят собствените пари на човек; ако такава се появи сред приложенията, които taf може да използва, я премахваме веднага щом я видим."},
	"bn":    {"আপনার ব্যাংক:", "tafs কোনো ব্যাংক, বা কোনো ব্যক্তির নিজের টাকা রাখা অন্য কোনো অ্যাকাউন্ট সংযুক্ত করার সুযোগ দেয় না; একটি taf যে অ্যাপগুলো ব্যবহার করতে পারে তার মধ্যে এমন কিছু দেখা দিলে, আমরা দেখামাত্র তা সরিয়ে দিই।"},
	"ca":    {"El vostre banc:", "tafs no ofereix connectar cap banc ni cap altre compte que guardi els diners propis d'una persona; si n'apareix un entre les apps que un taf pot fer servir, el retirem tan bon punt el veiem."},
	"cs":    {"Vaše banka:", "tafs nenabízí připojení banky ani jiného účtu, na kterém jsou vlastní peníze člověka; pokud se takový objeví mezi aplikacemi, které taf může používat, odebereme ho, jakmile ho uvidíme."},
	"dv":    {"ތިބާގެ ބޭންކު:", "tafs އިން ބޭންކެއް، ނުވަތަ މީހެއްގެ އަމިއްލަ ފައިސާ ރައްކާކުރާ އެހެން އެކައުންޓެއް ގުޅުމަށް ހުށަނާޅާ؛ taf އަކަށް ބޭނުންކުރެވޭ އެޕްތަކުގެ ތެރޭގައި އެފަދަ އެއްޗެއް ފެނިއްޖެނަމަ، އަހަރެމެންނަށް ފެނުނު ވަގުތު އެ ނަގާލަމެވެ."},
	"dz":    {"ཁྱོད་ཀྱི་དངུལ་ཁང་:", "tafs གིས་ དངུལ་ཁང་ ཡང་ན་ མི་རང་གི་དངུལ་བཞག་སའི་རྩིས་ཐོ་གཞན་ མཐུད་ནིའི་གོ་སྐབས་ མི་བྱིན། taf གིས་ལག་ལེན་འཐབ་ཚུགས་པའི་ཨེཔ་ནང་ དེ་བཟུམ་ཅིག་ཐོན་པ་ཅིན་ ང་བཅས་ཀྱིས་ མཐོང་ཚར་བའི་ཤུལ་ལས་ ཕྱིར་བཏོནམ་ཨིན།"},
	"el":    {"Η τράπεζά σας:", "το tafs δεν προσφέρει σύνδεση με τράπεζα ή με άλλο λογαριασμό που κρατά τα χρήματα ενός ατόμου· αν εμφανιστεί κάποιος ανάμεσα στις εφαρμογές που μπορεί να χρησιμοποιήσει ένα taf, τον αφαιρούμε μόλις τον δούμε."},
	"he":    {"הבנק שלך:", "tafs לא מציעה לחבר בנק או כל חשבון אחר שמחזיק את הכסף של אדם; אם חשבון כזה מופיע בין האפליקציות ש-taf יכול להשתמש בהן, אנחנו מסירים אותו ברגע שראינו אותו."},
	"hi":    {"आपका बैंक:", "tafs किसी बैंक, या किसी व्यक्ति का अपना पैसा रखने वाले किसी दूसरे खाते को जोड़ने की सुविधा नहीं देता; अगर ऐसा कोई उन ऐप्स में दिखे जिन्हें एक taf इस्तेमाल कर सकता है, तो हम उसे देखते ही हटा देते हैं।"},
	"hr":    {"Vaša banka:", "tafs ne nudi povezivanje banke ni drugog računa na kojem je nečiji novac; ako se takav pojavi među aplikacijama koje taf može koristiti, uklanjamo ga čim ga vidimo."},
	"hu":    {"Az Ön bankja:", "a tafs nem kínálja bank vagy más olyan számla összekapcsolását, amelyen egy személy saját pénze van; ha ilyen megjelenik az alkalmazások között, amelyeket egy taf használhat, amint látjuk, eltávolítjuk."},
	"hy":    {"Ձեր բանկը.", "tafs-ը չի առաջարկում միացնել բանկ կամ անձի սեփական գումարը պահող այլ հաշիվ. եթե այդպիսին հայտնվի այն հավելվածների մեջ, որոնք taf-ը կարող է օգտագործել, մենք այն հեռացնում ենք՝ հենց տեսնենք։"},
	"id":    {"Bank Anda:", "tafs tidak menawarkan penghubungan bank atau akun lain yang menyimpan uang milik seseorang; jika ada yang muncul di antara aplikasi yang dapat digunakan taf, kami menghapusnya begitu kami melihatnya."},
	"ka":    {"თქვენი ბანკი:", "tafs არ გთავაზობთ ბანკის ან სხვა ანგარიშის დაკავშირებას, სადაც პირის საკუთარი ფული ინახება; თუ ასეთი გამოჩნდება იმ აპებს შორის, რომლებიც taf-ს შეუძლია გამოიყენოს, ვხსნით, როგორც კი დავინახავთ."},
	"km":    {"ធនាគាររបស់អ្នក៖", "tafs មិនផ្តល់ការភ្ជាប់ធនាគារ ឬគណនីផ្សេងទៀតដែលរក្សាលុយផ្ទាល់ខ្លួនរបស់មនុស្សទេ។ បើមានគណនីបែបនេះលេចឡើងក្នុងចំណោមកម្មវិធីដែល taf អាចប្រើបាន យើងដកវាចេញភ្លាមៗពេលយើងឃើញ។"},
	"lo":    {"ທະນາຄານຂອງທ່ານ:", "tafs ບໍ່ໃຫ້ເຊື່ອມຕໍ່ທະນາຄານ ຫຼື ບັນຊີອື່ນທີ່ເກັບເງິນຂອງບຸກຄົນ; ຖ້າມີອັນໃດປາກົດໃນບັນດາແອັບທີ່ taf ໃຊ້ໄດ້, ພວກເຮົາຈະເອົາອອກທັນທີທີ່ເຫັນ."},
	"lt":    {"Jūsų bankas:", "tafs nesiūlo prijungti banko ar kitos sąskaitos, kurioje laikomi asmens pinigai; jei tokia atsiranda tarp programėlių, kuriomis taf gali naudotis, ją pašaliname, vos tik pamatome."},
	"lv":    {"Jūsu banka:", "tafs nepiedāvā pievienot banku vai citu kontu, kurā glabājas personas nauda; ja tāds parādās starp lietotnēm, ko taf var izmantot, mēs to noņemam, tiklīdz to ieraugām."},
	"mk":    {"Вашата банка:", "tafs не нуди поврзување банка или друга сметка во која се чуваат сопствените пари на лицето; ако таква се појави меѓу апликациите што taf може да ги користи, ја отстрануваме штом ќе ја видиме."},
	"mn":    {"Таны банк:", "tafs банк, эсвэл хүний өөрийн мөнгийг хадгалдаг өөр данс холбохыг санал болгодоггүй; taf ашиглаж болох аппуудын дунд ийм зүйл гарч ирвэл бид харсан даруйдаа хасна."},
	"ne":    {"तपाईंको बैंक:", "tafs ले कुनै बैंक, वा व्यक्तिको आफ्नै पैसा राख्ने अर्को खाता जोड्ने सुविधा दिँदैन; taf ले प्रयोग गर्न सक्ने एपहरूमा त्यस्तो कुनै देखा परे, हामीले देख्नेबित्तिकै हटाउँछौं।"},
	"ro":    {"Banca ta:", "tafs nu oferă conectarea unei bănci sau a altui cont care păstrează banii unei persoane; dacă unul apare printre aplicațiile pe care un taf le poate folosi, îl eliminăm imediat ce îl vedem."},
	"si":    {"ඔබේ බැංකුව:", "tafs බැංකුවක්, හෝ පුද්ගලයෙකුගේම මුදල් තබා ඇති වෙනත් ගිණුමක් සම්බන්ධ කිරීමට ඉඩ නොදේ; taf එකකට භාවිත කළ හැකි යෙදුම් අතර එවැන්නක් දිස් වුවහොත්, අප දුටු වහාම එය ඉවත් කරමු."},
	"sk":    {"Vaša banka:", "tafs neponúka pripojenie banky ani iného účtu, na ktorom sú vlastné peniaze človeka; ak sa taký objaví medzi aplikáciami, ktoré taf môže používať, odoberieme ho, hneď ako ho uvidíme."},
	"sl":    {"Vaša banka:", "tafs ne ponuja povezave banke ali drugega računa, na katerem je denar osebe; če se tak pojavi med aplikacijami, ki jih taf lahko uporablja, ga odstranimo, takoj ko ga opazimo."},
	"sq":    {"Banka juaj:", "tafs nuk ofron lidhjen e një banke ose të një llogarie tjetër që mban paratë e një personi; nëse një e tillë shfaqet mes aplikacioneve që një taf mund të përdorë, e heqim sapo ta shohim."},
	"sr":    {"Vaša banka:", "tafs ne nudi povezivanje banke ni drugog računa na kome se čuva novac osobe; ako se takav pojavi među aplikacijama koje taf može da koristi, uklanjamo ga čim ga vidimo."},
	"ta":    {"உங்கள் வங்கி:", "tafs எந்த வங்கியையும், ஒருவரின் சொந்தப் பணத்தை வைத்திருக்கும் வேறு எந்தக் கணக்கையும் இணைக்க வழங்குவதில்லை; ஒரு taf பயன்படுத்தக்கூடிய செயலிகளில் அப்படி ஒன்று தோன்றினால், பார்த்தவுடன் அதை நீக்குகிறோம்."},
	"tg":    {"Бонки шумо:", "tafs пайваст кардани бонк ё ҳисоби дигареро, ки пули худи шахсро нигоҳ медорад, пешниҳод намекунад; агар чунин ҳисобе дар байни барномаҳое, ки taf истифода бурда метавонад, пайдо шавад, мо онро фавран пас аз дидан хориҷ мекунем."},
	"th":    {"ธนาคารของคุณ:", "tafs ไม่มีการเชื่อมต่อธนาคาร หรือบัญชีอื่นที่เก็บเงินของบุคคล หากมีบัญชีลักษณะนี้ปรากฏในแอปที่ taf ใช้ได้ เราจะนำออกทันทีที่เห็น"},
	"tk":    {"Siziň bankyňyz:", "tafs bank ýa-da adamyň öz pulyny saklaýan başga hasaby birikdirmegi hödürlemeýär; taf-yň ulanyp biljek programmalarynyň arasynda şeýle biri peýda bolsa, ony gören badymyza aýyrýarys."},
	"tr":    {"Bankanız:", "tafs bir bankayı ya da kişinin kendi parasını tutan başka bir hesabı bağlamayı sunmaz; bir taf'ın kullanabileceği uygulamalar arasında böyle biri görünürse, görür görmez kaldırırız."},
	"ur":    {"آپ کا بینک:", "tafs کسی بینک، یا کسی شخص کی اپنی رقم رکھنے والے کسی اور اکاؤنٹ کو جوڑنے کی سہولت نہیں دیتا؛ اگر ایسا کوئی ان ایپس میں نظر آئے جنہیں taf استعمال کر سکتا ہے، تو ہم دیکھتے ہی اسے ہٹا دیتے ہیں۔"},
	"vi":    {"Ngân hàng của bạn:", "tafs không cung cấp việc kết nối ngân hàng hay tài khoản nào khác giữ tiền của một người; nếu có tài khoản như vậy xuất hiện trong các ứng dụng mà taf có thể dùng, chúng tôi gỡ nó ngay khi thấy."},
	"zh":    {"您的銀行：", "tafs 不提供連接銀行，或任何存放個人自有資金的其他帳戶；若這類帳戶出現在 taf 可使用的應用程式中，我們一發現就會將其移除。"},
}

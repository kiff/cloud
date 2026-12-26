package words

// What a taf that buys does on the shop's pages, said in two: what it does by itself, which only says how it buys, and what asks
// first there, which its person decides by. A language with no lines here says both in one sentence, FillsInToBuy, and that one
// never stands under Details.
type fillsIn struct{ byItself, asks string }

var fillsInApart = map[*Words]fillsIn{
	&en: {"to buy, it fills in and clicks on the shop's pages by itself", "if a shop's form wants your details, it asks you first"},
	&de: {"zum Kaufen füllt er auf den Seiten des Shops selbst Felder aus und klickt", "will ein Formular des Shops deine Daten, fragt er dich zuerst"},
	&es: {"para comprar, rellena y hace clic en las páginas de la tienda por sí solo", "si un formulario de la tienda quiere tus datos, te pregunta antes"},
	&fr: {"pour acheter, il remplit et clique lui-même sur les pages de la boutique", "si un formulaire de la boutique veut vos informations, il vous demande d'abord"},
	&it: {"per acquistare compila e fa clic da solo sulle pagine del negozio", "se un modulo del negozio vuole i tuoi dati, prima lo chiede a te"},
	&nl: {"om te kopen vult hij zelf velden in en klikt hij op de pagina's van de winkel", "wil een formulier van de winkel je gegevens, dan vraagt hij het je eerst"},
	&pl: {"aby kupić, sam wypełnia i klika na stronach sklepu", "jeśli formularz sklepu chce Twoich danych, najpierw pyta Ciebie"},
	&pt: {"para comprar, preenche e clica sozinho nas páginas da loja", "se um formulário da loja quiser os seus dados, pergunta-lhe primeiro"},
}

// The other languages', each split from its own FillsInToBuy, with what asks said first: written by language, read in each.
var fillsInApartVariant = map[Lang]fillsIn{
	"ar":    {"للشراء، يملأ الحقول وينقر في صفحات المتجر بنفسه", "إذا طلب نموذج المتجر بياناتك، يسألك أولاً"},
	"az":    {"almaq üçün mağazanın səhifələrində özü doldurur və klikləyir", "mağazanın forması məlumatlarınızı istəsə, əvvəlcə sizdən soruşur"},
	"bg":    {"за да купи, сам попълва и натиска в страниците на магазина", "ако формуляр на магазина иска ваши данни, първо ви пита"},
	"bn":    {"কেনার জন্য দোকানের পাতায় নিজেই পূরণ করে ও ক্লিক করে", "দোকানের কোনো ফর্ম আপনার তথ্য চাইলে, আগে আপনাকে জিজ্ঞেস করে"},
	"ca":    {"per comprar, omple camps i fa clic a les pàgines de la botiga tot sol", "si un formulari de la botiga demana les teves dades, primer et pregunta"},
	"cs":    {"k nákupu sama vyplňuje a kliká na stránkách obchodu", "když formulář obchodu chce vaše údaje, nejdřív se vás zeptá"},
	"dv":    {"ގަތުމަށްޓަކައި، ފިހާރައިގެ ޞަފްޙާތަކުގައި އަމިއްލައަށް ފުރިހަމަކޮށް ކްލިކްކުރެއެވެ", "ފިހާރައިގެ ފޯމެއް ތިޔަބައިމީހާގެ މަޢުލޫމާތު އެދިއްޖެނަމަ، ފުރަތަމަ ތިޔަބައިމީހާގެ ހުއްދަ ހޯދޭ"},
	"dz":    {"ཉོ་ནི་ལུ་ ཚོང་ཁང་གི་ཤོག་ལེབ་ནང་ རང་གིས་བཀང་སྟེ་ ཨེབ་གཏང་འབདཝ་ཨིན", "ཚོང་ཁང་གི་འབྲི་ཤོག་གིས་ ཁྱེད་ཀྱི་ཁ་གསལ་འདྲི་བ་ཅིན་ ཧེ་མ་ ཁྱེད་ལུ་དྲིཝ་ཨིན"},
	"el":    {"για να αγοράσει, συμπληρώνει και πατά στις σελίδες του καταστήματος μόνο του", "αν μια φόρμα του καταστήματος ζητά τα στοιχεία σου, σε ρωτά πρώτα"},
	"et":    {"ostmiseks täidab ja klõpsab ise poe lehtedel", "kui poe vorm küsib sinu andmeid, küsib see enne sinult"},
	"he":    {"כדי לקנות, ממלא ולוחץ בדפי החנות בעצמו", "אם טופס של החנות מבקש את הפרטים שלכם, הוא שואל אתכם קודם"},
	"hi":    {"खरीदने के लिए दुकान के पेजों पर खुद भरता और क्लिक करता है", "अगर दुकान का कोई फ़ॉर्म आपकी जानकारी माँगे, तो पहले आपसे पूछता है"},
	"hr":    {"za kupnju sam ispunjava i klika na stranicama trgovine", "ako obrazac trgovine traži vaše podatke, prvo pita vas"},
	"hu":    {"a vásárláshoz magától tölt ki és kattint a bolt oldalain", "ha a bolt egy űrlapja az adataidat kéri, előbb téged kérdez"},
	"hy":    {"գնելու համար ինքն է լրացնում և սեղմում խանութի էջերում", "եթե խանութի ձևը խնդրում է ձեր տվյալները, նախ հարցնում է ձեզ"},
	"id":    {"untuk membeli, mengisi dan mengeklik sendiri di halaman toko", "jika formulir toko meminta data Anda, bertanya kepada Anda dulu"},
	"ja":    {"購入のために店のページでの入力とクリックは自分で行います", "店のフォームがあなたの情報を求めるときは、先にあなたに確認します"},
	"ka":    {"საყიდლად მაღაზიის გვერდებზე თვითონ ავსებს და აჭერს", "თუ მაღაზიის ფორმა თქვენს მონაცემებს ითხოვს, ჯერ გეკითხებათ"},
	"km":    {"ដើម្បីទិញ បំពេញ និងចុចលើទំព័រហាងដោយខ្លួនឯង", "បើទម្រង់របស់ហាងសុំព័ត៌មានរបស់អ្នក សួរអ្នកជាមុន"},
	"ko":    {"구매하기 위해 상점 페이지에서 스스로 입력하고 클릭합니다", "상점 양식이 내 정보를 요구하면 먼저 나에게 묻습니다"},
	"lo":    {"ເພື່ອຊື້ ຕື່ມຂໍ້ມູນ ແລະ ຄລິກໃນໜ້າຂອງຮ້ານເອງ", "ຖ້າແບບຟອມຂອງຮ້ານຂໍຂໍ້ມູນຂອງທ່ານ ຖາມທ່ານກ່ອນ"},
	"lt":    {"pirkdama pati pildo ir spaudžia parduotuvės puslapiuose", "jei parduotuvės forma prašo jūsų duomenų, pirmiausia klausia jūsų"},
	"lv":    {"lai pirktu, pats aizpilda un klikšķina veikala lapās", "ja veikala veidlapa prasa tavus datus, vispirms jautā tev"},
	"mk":    {"за да купи, сам пополнува и кликнува на страниците на продавницата", "ако образец на продавницата бара твои податоци, прво те прашува"},
	"mn":    {"худалдан авахын тулд дэлгүүрийн хуудсууд дээр өөрөө бөглөж, дардаг", "дэлгүүрийн маягт таны мэдээллийг асуувал эхлээд танаас асууна"},
	"ne":    {"किन्नका लागि पसलका पृष्ठहरूमा आफैं भर्छ र क्लिक गर्छ", "पसलको फारमले तपाईंको विवरण मागेमा, पहिले तपाईंलाई सोध्छ"},
	"pt-BR": {"para comprar, preenche e clica sozinho nas páginas da loja", "se um formulário da loja pedir seus dados, pergunta a você primeiro"},
	"ro":    {"pentru a cumpăra, completează și apasă singur în paginile magazinului", "dacă un formular al magazinului vă cere datele, vă întreabă mai întâi"},
	"si":    {"මිලදී ගැනීමට, සාප්පුවේ පිටුවල තනිවම පුරවා ක්ලික් කරයි", "සාප්පුවේ පෝරමයක් ඔබේ තොරතුරු ඉල්ලන්නේ නම්, පළමුව ඔබෙන් අසයි"},
	"sk":    {"na nákup sama vypĺňa a kliká na stránkach obchodu", "keď formulár obchodu chce vaše údaje, najprv sa vás opýta"},
	"sl":    {"za nakup sam izpolnjuje in klika na straneh trgovine", "če obrazec trgovine zahteva vaše podatke, vas najprej vpraša"},
	"sq":    {"për të blerë, plotëson dhe klikon vetë në faqet e dyqanit", "nëse një formular i dyqanit kërkon të dhënat tuaja, ju pyet më parë"},
	"sr":    {"za kupovinu sam popunjava i klikće na stranicama prodavnice", "ako obrazac prodavnice traži vaše podatke, prvo pita vas"},
	"ta":    {"வாங்க, கடையின் பக்கங்களில் தானாக நிரப்பிக் கிளிக் செய்கிறது", "கடையின் படிவம் உங்கள் விவரங்களைக் கேட்டால், முதலில் உங்களிடம் கேட்கும்"},
	"tg":    {"барои харидан худаш дар саҳифаҳои мағоза пур мекунад ва пахш мекунад", "агар варақаи мағоза маълумоти шуморо пурсад, аввал аз шумо мепурсад"},
	"th":    {"เพื่อซื้อ จะกรอกและคลิกในหน้าของร้านเอง", "ถ้าแบบฟอร์มของร้านขอข้อมูลของคุณ จะถามคุณก่อน"},
	"tk":    {"satyn almak üçin dükanyň sahypalarynda özi doldurýar we basýar", "dükanyň formasy maglumatlaryňyzy sorasa, ilki sizden soraýar"},
	"tr":    {"satın almak için mağazanın sayfalarında kendisi doldurur ve tıklar", "mağazanın bir formu bilgilerinizi isterse, önce size sorar"},
	"ur":    {"خریدنے کے لیے دکان کے صفحات پر خود خانے بھرتا اور کلک کرتا ہے", "اگر دکان کا کوئی فارم آپ کی تفصیلات مانگے تو پہلے آپ سے پوچھتا ہے"},
	"vi":    {"để mua, tự điền và nhấp trên các trang của cửa hàng", "nếu biểu mẫu của cửa hàng yêu cầu thông tin của bạn, sẽ hỏi bạn trước"},
	"zh":    {"為了購買，會自行在商店頁面上填寫和點按", "商店的表單要求您的資料時，會先詢問您"},
}

// FillsInApart is what it does by itself on the shop's pages, and what asks first there; both "" where w says them in one.
func (w *Words) FillsInApart() (byItself, asks string) {
	one := func(of func(fillsIn) string) string {
		lines, variants := map[*Words]string{}, map[Lang]string{}
		for k, v := range fillsInApart {
			lines[k] = of(v)
		}
		for k, v := range fillsInApartVariant {
			variants[k] = of(v)
		}
		return heldLine(lines, variants, w)
	}
	return one(func(f fillsIn) string { return f.byItself }), one(func(f fillsIn) string { return f.asks })
}

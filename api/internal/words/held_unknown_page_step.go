package words

// A held step on a web page (a fill, a click) that KIFF holds as
// irreversible with no amount read (Cards.HeldUnknownPageStep), in KIFF's
// Card languages: KIFF can't tell what the step will do there, or whether it
// can be undone, so it waits for the owner each time. It replaces
// HeldUnknownMoney for a browser step, which isn't a payment: the reason comes
// from the call's structure (the browser's act tool, held as
// OwnerAskUnknownMoney, no amount read), never from its words. Each line
// starts with a capital letter or in a script without case, so it needs no
// capitalising, and keeps its language's register from HeldUnknownMoney. It
// names no tool, no app, no site and no vendor.
var unknownPageStep = map[*Words]string{
	&en: "KIFF can't tell what this step on the page will do, or whether it can be undone, so it waits for your approval each time",
	&de: "KIFF kann nicht erkennen, was dieser Schritt auf der Seite bewirkt oder ob er sich rückgängig machen lässt, daher wartet es jedes Mal auf deine Genehmigung",
	&fr: "KIFF ne peut pas savoir ce que cette étape fera sur la page, ni si elle peut être annulée, donc elle attend votre approbation à chaque fois",
	&es: "KIFF no puede saber qué hará este paso en la página ni si se puede deshacer, así que espera tu aprobación cada vez",
	&it: "KIFF non può sapere cosa farà questo passaggio sulla pagina né se si può annullare, quindi attende la tua approvazione ogni volta",
	&pt: "O KIFF não consegue saber o que este passo fará na página, nem se pode ser desfeito, por isso espera pela sua aprovação de cada vez",
	&nl: "KIFF kan niet zien wat deze stap op de pagina doet of dat die ongedaan kan worden gemaakt, dus het wacht elke keer op je goedkeuring",
	&pl: "KIFF nie potrafi stwierdzić, co ten krok zrobi na stronie ani czy da się go cofnąć, więc za każdym razem czeka na Twoją zgodę",
}

// unknownPageStepMore is the same line in the languages beyond the eight,
// laid into their Card lines (EmailMore) before any is built.
var unknownPageStepMore = map[string]string{
	"ar": "لا يستطيع KIFF أن يعرف ما الذي ستفعله هذه الخطوة في الصفحة، ولا هل يمكن التراجع عنها، لذا ينتظر موافقتك في كل مرة",
	"he": "KIFF לא יכול לדעת מה הצעד הזה יעשה בדף, או אם אפשר לבטל אותו, ולכן הוא ממתין לאישור שלך בכל פעם",
	"ur": "KIFF یہ نہیں جان سکتا کہ صفحے پر یہ قدم کیا کرے گا، یا اسے واپس کیا جا سکتا ہے یا نہیں، اس لیے یہ ہر بار آپ کی منظوری کا انتظار کرتا ہے",
	"bg": "KIFF не може да определи какво ще направи тази стъпка на страницата, нито дали може да бъде отменена, затова всеки път чака вашето одобрение",
	"ca": "KIFF no pot saber què farà aquest pas a la pàgina ni si es pot desfer, així que espera la teva aprovació cada vegada",
	"cs": "KIFF nedokáže poznat, co tento krok na stránce udělá, ani zda jde vrátit zpět, proto pokaždé čeká na vaše schválení",
	"el": "Το KIFF δεν μπορεί να καταλάβει τι θα κάνει αυτό το βήμα στη σελίδα ούτε αν αναιρείται, γι' αυτό περιμένει την έγκρισή σας κάθε φορά",
	"et": "KIFF ei oska öelda, mida see samm lehel teeb või kas seda saab tagasi võtta, seega ootab see iga kord sinu kinnitust",
	"hr": "KIFF ne može znati što će ovaj korak učiniti na stranici ni može li se poništiti, pa svaki put čeka vaše odobrenje",
	"hu": "A KIFF nem tudja megállapítani, mit tesz ez a lépés az oldalon, és hogy visszavonható-e, ezért minden alkalommal a jóváhagyásodra vár",
	"lt": "KIFF negali nustatyti, ką šis žingsnis padarys puslapyje ir ar jį galima atšaukti, todėl kiekvieną kartą laukia jūsų patvirtinimo",
	"lv": "KIFF nevar noteikt, ko šis solis lapā izdarīs un vai to var atsaukt, tāpēc tas katru reizi gaida tavu apstiprinājumu",
	"ro": "KIFF nu își poate da seama ce va face acest pas pe pagină sau dacă poate fi anulat, așa că așteaptă de fiecare dată aprobarea ta",
	"sk": "KIFF nevie zistiť, čo tento krok na stránke urobí, ani či sa dá vrátiť späť, preto to zakaždým čaká na vaše schválenie",
	"sl": "KIFF ne more ugotoviti, kaj bo ta korak naredil na strani in ali ga je mogoče razveljaviti, zato vsakič čaka na vašo odobritev",
	"az": "KIFF bu addımın səhifədə nə edəcəyini və geri qaytarıla biləcəyini müəyyən edə bilmir, buna görə hər dəfə sizin təsdiqinizi gözləyir",
	"bn": "KIFF বুঝতে পারে না পেজে এই ধাপটি কী করবে বা এটি ফেরানো যাবে কি না, তাই প্রতিবার আপনার অনুমোদনের অপেক্ষা করে",
	"hi": "KIFF नहीं बता सकता कि पेज पर यह कदम क्या करेगा या इसे पलटा जा सकता है या नहीं, इसलिए यह हर बार आपकी मंज़ूरी का इंतज़ार करता है",
	"hy": "KIFF-ը չի կարող որոշել, թե այս քայլն ինչ կանի էջում, կամ արդյոք այն հնարավոր է հետ շրջել, ուստի ամեն անգամ սպասում է ձեր հաստատմանը",
	"id": "KIFF tidak bisa memastikan apa yang akan dilakukan langkah ini di halaman, atau apakah bisa dibatalkan, jadi ini menunggu persetujuan Anda setiap kali",
	"ja": "このページでの操作が何をするのか、元に戻せるのかを KIFF は判断できないため、毎回あなたの承認を待ちます",
	"ka": "KIFF ვერ არკვევს, რას გააკეთებს ეს ნაბიჯი გვერდზე და შესაძლებელია თუ არა მისი გაუქმება, ამიტომ ყოველ ჯერზე თქვენს დადასტურებას ელოდება",
	"km": "KIFF មិនអាចដឹងថាជំហាននេះនឹងធ្វើអ្វីនៅលើទំព័រ ឬអាចត្រឡប់វិញបានឬទេ ដូច្នេះវារង់ចាំការយល់ព្រមរបស់អ្នករាល់ពេល",
	"ko": "KIFF는 이 페이지 단계가 무엇을 할지, 되돌릴 수 있는지 알 수 없으므로 매번 승인을 기다립니다",
	"lo": "KIFF ບໍ່ສາມາດບອກໄດ້ວ່າຂັ້ນຕອນນີ້ຈະເຮັດຫຍັງໃນໜ້າ ຫຼື ຍົກເລີກຄືນໄດ້ບໍ່ ສະນັ້ນມັນຈຶ່ງລໍຖ້າການອະນຸມັດຂອງທ່ານທຸກຄັ້ງ",
	"mk": "KIFF не може да утврди што ќе направи овој чекор на страницата, ниту дали може да се поништи, па секој пат чека ваше одобрување",
	"mn": "KIFF энэ алхам хуудсан дээр юу хийхийг, мөн буцааж болох эсэхийг тодорхойлж чадахгүй тул тухай бүр таны зөвшөөрлийг хүлээдэг",
	"ne": "यो कदमले पेजमा के गर्छ वा यसलाई उल्टाउन सकिन्छ कि सकिँदैन भनेर KIFF ले थाहा पाउन सक्दैन, त्यसैले हरेक पटक तपाईंको स्वीकृति पर्खन्छ",
	"sq": "KIFF nuk mund të dallojë çfarë do të bëjë ky hap në faqe, as nëse mund të zhbëhet, prandaj pret miratimin tuaj çdo herë",
	"sr": "KIFF ne može da utvrdi šta će ovaj korak uraditi na stranici ni da li se može poništiti, pa svaki put čeka vaše odobrenje",
	"th": "KIFF บอกไม่ได้ว่าขั้นตอนนี้จะทำอะไรบนหน้า หรือย้อนกลับได้หรือไม่ จึงรอการอนุมัติของคุณทุกครั้ง",
	"tk": "KIFF bu ädimiň sahypada näme etjekdigini ýa-da yzyna gaýtaryp bolýandygyny anyklap bilmeýär, şonuň üçin her gezek siziň tassyklamaňyza garaşýar",
	"tr": "KIFF bu adımın sayfada ne yapacağını ya da geri alınıp alınamayacağını anlayamaz, bu yüzden her seferinde onayınızı bekler",
	"vi": "KIFF không thể biết bước này sẽ làm gì trên trang, hay có hoàn tác được không, nên mỗi lần nó đều chờ bạn phê duyệt",
	"zh": "KIFF 無法判斷此頁面步驟會做什麼，或能否復原，因此每次都會等待您的核准",
	"dv": "ޞަފްޙާގައި މި ފިޔަވަޅުން ކުރާނީ ކޮންކަމެއްކަން، ނުވަތަ އެކަން އަނބުރާ ބަދަލުކުރެވޭނެތޯ KIFF އަށް ނޭނގޭ، އެހެންކަމުން ކޮންމެ ފަހަރަކުވެސް ތިޔަބައިމީހާގެ ހުއްދައަށް މަޑުކުރޭ",
	"si": "පිටුවේ මෙම පියවර කරන්නේ කුමක්දැයි හෝ එය ආපසු හැරවිය හැකිදැයි KIFF ට කිව නොහැක, එබැවින් එය සෑම වරම ඔබේ අනුමැතිය බලා සිටියි",
	"dz": "KIFF གིས་ ཤོག་ལེབ་གུ་ གོ་རིམ་འདི་གིས་ ག་ཅི་འབདཝ་ཨིན་ན་ ཡང་ན་ ལོག་འབད་ཚུགས་ག་ མ་ཚུགས་ག་ ངེས་གཏན་བཟོ་མི་ཚུགས། དེ་འབདཝ་ལས་ ཚར་རེ་རེ་ ཁྱེད་ཀྱི་ཆ་འཇོག་ལུ་སྒུགཔ་ཨིན",
	"ta": "பக்கத்தில் இந்தப் படி என்ன செய்யும், அல்லது அதைத் திரும்பப் பெற முடியுமா என்று KIFF-ஆல் சொல்ல முடியாது, எனவே இது ஒவ்வொரு முறையும் உங்கள் ஒப்புதலுக்குக் காத்திருக்கும்",
	"tg": "KIFF гуфта наметавонад, ки ин қадам дар саҳифа чӣ мекунад ё онро бекор кардан мумкин аст, бинобар ин ҳар дафъа тасдиқи шуморо интизор мешавад",
}

func init() {
	for w, line := range unknownPageStep {
		w.HeldUnknownPageStep = line
	}
	for code, line := range unknownPageStepMore {
		if lines, ok := EmailMore[code]; ok {
			lines["HeldUnknownPageStep"] = line
		}
	}
}

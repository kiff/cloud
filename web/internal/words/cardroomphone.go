package words

// CardRoomPhone is the line the extra-room form of the web app shows when
// apps/api refuses extra room with critical_key_required. Extra room widens
// the Card, so only the phone's approval key gives it, and the refusal
// changes nothing. Unlike the other Card changes, the apps don't offer extra
// room on their own: they offer it as the answer to a call the Card holds at
// its limit (a Card exception's change-card), so the line says so rather
// than sending the person to the app to "make it" (CardPhone).
//
// Same languages, pick and Card spellings as CardPhone.
func CardRoomPhone(lang string) string {
	if s, ok := cardRoomPhone[lang]; ok {
		return s
	}
	return cardRoomPhone["en"]
}

var cardRoomPhone = map[string]string{
	"en":    "Extra room allows more than this Card does now, so it can't be given on the web, and nothing was changed. When this Card holds a call at its limit, the tafs app on your phone offers extra room, and you approve it with your fingerprint or face.",
	"de":    "Zusätzlicher Spielraum erlaubt mehr als diese Card bisher, deshalb kann er nicht im Web gegeben werden, und es wurde nichts geändert. Wenn diese Card einen Aufruf an ihrem Limit anhält, bietet die tafs-App auf deinem Telefon zusätzlichen Spielraum an, und du genehmigst ihn mit deinem Fingerabdruck oder Gesicht.",
	"fr":    "Une marge supplémentaire autorise plus que cette Card actuellement, elle ne peut donc pas être accordée sur le web, et rien n'a été modifié. Quand cette Card retient un appel à sa limite, l'app tafs sur votre téléphone propose une marge supplémentaire, et vous l'approuvez avec votre empreinte ou votre visage.",
	"es":    "Un margen adicional permite más que esta Card ahora, así que no se puede dar en la web y no se ha cambiado nada. Cuando esta Card retiene una llamada en su límite, la app tafs de tu teléfono ofrece margen adicional, y lo apruebas con tu huella o tu cara.",
	"it":    "Un margine extra consente più di quanto consenta ora questa Card, quindi non si può concedere sul web e non è stato cambiato nulla. Quando questa Card trattiene una chiamata al suo limite, l'app tafs sul tuo telefono offre un margine extra, e lo approvi con la tua impronta o il tuo volto.",
	"pt":    "Uma margem adicional permite mais do que este Card permite agora, por isso não pode ser dada na web e nada foi alterado. Quando este Card retém uma chamada no seu limite, a app tafs do seu telemóvel oferece margem adicional, e aprova-a com a sua impressão digital ou o seu rosto.",
	"nl":    "Extra ruimte staat meer toe dan deze Card nu, dus die kan niet op het web worden gegeven en er is niets gewijzigd. Wanneer deze Card een oproep op de limiet vasthoudt, biedt de tafs-app op je telefoon extra ruimte aan, en je keurt die goed met je vingerafdruk of gezicht.",
	"pl":    "Dodatkowy zapas pozwala na więcej niż ta Card teraz, więc nie można go przyznać w przeglądarce i nic nie zostało zmienione. Gdy ta Card wstrzyma wywołanie na swoim limicie, aplikacja tafs na telefonie zaproponuje dodatkowy zapas, a Ty zatwierdzisz go odciskiem palca lub twarzą.",
	"ko":    "추가 여유는 지금 이 Card보다 더 많은 것을 허용하므로 웹에서 줄 수 없으며, 아무것도 변경되지 않았습니다. 이 Card가 한도에서 호출을 보류하면 휴대폰의 tafs 앱이 추가 여유를 제안하고, 지문 또는 얼굴로 승인합니다.",
	"ja":    "追加の余裕は今のこの Card で許可されている範囲を超えるため、Web では付与できず、何も変更されていません。この Card が上限で呼び出しを保留すると、スマートフォンの tafs アプリが追加の余裕を提示し、指紋または顔で承認します。",
	"et":    "Lisaruum lubab rohkem kui see Card praegu, seega ei saa seda veebis anda ja midagi ei muudetud. Kui see Card peatab kõne oma limiidil, pakub sinu telefoni tafsi rakendus lisaruumi ja sina kinnitad selle sõrmejälje või näoga.",
	"lt":    "Papildoma erdvė leidžia daugiau nei ši Card dabar, todėl jos negalima suteikti žiniatinklyje, ir niekas nepakeista. Kai ši Card sulaiko iškvietimą ties savo limitu, tafs programėlė jūsų telefone pasiūlo papildomos erdvės, o jūs ją patvirtinate piršto atspaudu arba veidu.",
	"lv":    "Papildu rezerve atļauj vairāk nekā šī Card pašlaik, tāpēc to nevar piešķirt tīmeklī, un nekas netika mainīts. Kad šī Card aiztur izsaukumu pie sava limita, tafs lietotne tavā tālrunī piedāvā papildu rezervi, un tu to apstiprini ar pirksta nospiedumu vai seju.",
	"cs":    "Rezerva navíc povoluje víc než tato Card teď, proto ji nelze udělit na webu a nic se nezměnilo. Když tato Card zadrží volání na svém limitu, aplikace tafs ve vašem telefonu nabídne rezervu navíc a vy ji schválíte otiskem prstu nebo obličejem.",
	"sk":    "Rezerva navyše povoľuje viac než táto Card teraz, preto ju nemožno udeliť na webe a nič sa nezmenilo. Keď táto Card zadrží volanie na svojom limite, aplikácia tafs vo vašom telefóne ponúkne rezervu navyše a vy ju schválite odtlačkom prsta alebo tvárou.",
	"sl":    "Dodatni prostor dovoljuje več kot ta Card zdaj, zato ga ni mogoče dati na spletu in nič ni bilo spremenjeno. Ko ta Card zadrži klic pri svoji omejitvi, aplikacija tafs v vašem telefonu ponudi dodatni prostor, vi pa ga odobrite s prstnim odtisom ali obrazom.",
	"hu":    "A plusz keret többet enged meg, mint ez a Card most, ezért a weben nem adható meg, és semmi sem változott. Amikor ez a Card a limitjénél visszatart egy hívást, a telefonodon a tafs alkalmazás plusz keretet ajánl, te pedig az ujjlenyomatoddal vagy az arcoddal hagyod jóvá.",
	"ro":    "Spațiul suplimentar permite mai mult decât acest Card acum, așa că nu poate fi acordat pe web și nu s-a schimbat nimic. Când acest Card reține un apel la limita sa, aplicația tafs de pe telefon oferă spațiu suplimentar, iar dvs. îl aprobați cu amprenta sau fața.",
	"bg":    "Допълнителният резерв позволява повече от тази Card сега, затова не може да бъде даден в уеб и нищо не е променено. Когато тази Card задържи повикване на своя лимит, приложението tafs на телефона ви предлага допълнителен резерв и вие го одобрявате с пръстов отпечатък или лице.",
	"hr":    "Dodatni prostor dopušta više od ove Card sada, pa ga nije moguće dati na webu i ništa nije promijenjeno. Kad ova Card zadrži poziv na svom limitu, aplikacija tafs na vašem telefonu nudi dodatni prostor, a vi ga odobravate otiskom prsta ili licem.",
	"tr":    "Ek alan bu Card'ın şu an izin verdiğinden fazlasına izin verdiği için web'de verilemez ve hiçbir şey değiştirilmedi. Bu Card bir çağrıyı limitinde beklettiğinde telefonunuzdaki tafs uygulaması ek alan önerir; siz de parmak iziniz ya da yüzünüzle onaylarsınız.",
	"id":    "Ruang tambahan mengizinkan lebih dari Card ini saat ini, jadi tidak bisa diberikan di web, dan tidak ada yang diubah. Saat Card ini menahan panggilan di batasnya, aplikasi tafs di ponsel Anda menawarkan ruang tambahan, dan Anda menyetujuinya dengan sidik jari atau wajah Anda.",
	"vi":    "Phần dư thêm cho phép nhiều hơn Card này hiện tại, nên không thể cấp trên web và chưa có gì được thay đổi. Khi Card này giữ một lệnh gọi ở hạn mức, ứng dụng tafs trên điện thoại sẽ đề xuất phần dư thêm, và bạn phê duyệt bằng vân tay hoặc khuôn mặt.",
	"th":    "พื้นที่เพิ่มเติมอนุญาตมากกว่า Card นี้ในตอนนี้ จึงให้บนเว็บไม่ได้ และยังไม่มีอะไรเปลี่ยน เมื่อ Card นี้พักการเรียกไว้ที่ขีดจำกัด แอป tafs บนโทรศัพท์ของคุณจะเสนอพื้นที่เพิ่มเติม และคุณอนุมัติด้วยลายนิ้วมือหรือใบหน้า",
	"zh":    "額外額度允許的範圍超過這張 Card 目前的範圍，因此無法在網頁上給予，也沒有任何變更。當這張 Card 在上限暫停一個呼叫時，手機上的 tafs App 會提供額外額度，您再用指紋或臉部核准。",
	"ar":    "تسمح المساحة الإضافية بأكثر مما تسمح به هذه الـ Card الآن، لذا لا يمكن منحها على الويب، ولم يتغيّر شيء. عندما توقف هذه الـ Card مكالمة عند حدّها، يعرض تطبيق tafs على هاتفك مساحة إضافية، وتوافق عليها ببصمة إصبعك أو وجهك.",
	"sr":    "Dodatni prostor dozvoljava više od ove Card sada, pa ga nije moguće dati na vebu i ništa nije promenjeno. Kad ova Card zadrži poziv na svom limitu, aplikacija tafs na vašem telefonu nudi dodatni prostor, a vi ga odobravate otiskom prsta ili licem.",
	"sq":    "Hapësira shtesë lejon më shumë se ky Card tani, ndaj nuk mund të jepet në ueb dhe asgjë nuk u ndryshua. Kur ky Card mban një thirrje te kufiri i tij, aplikacioni tafs në telefonin tuaj ofron hapësirë shtesë dhe ju e miratoni me gjurmën e gishtit ose fytyrën.",
	"ka":    "დამატებითი მარაგი იმაზე მეტს უშვებს, ვიდრე ეს Card ახლა, ამიტომ მისი მიცემა ვებში შეუძლებელია და არაფერი შეცვლილა. როცა ეს Card ლიმიტზე ზარს შეაჩერებს, ტელეფონის tafs-ის აპი დამატებით მარაგს შემოგთავაზებთ და თქვენ მას თითის ანაბეჭდით ან სახით დაამტკიცებთ.",
	"hy":    "Լրացուցիչ պաշարը թույլ է տալիս ավելին, քան այս Card-ը հիմա, ուստի այն հնարավոր չէ տրամադրել վեբում, և ոչինչ չի փոխվել։ Երբ այս Card-ը իր սահմանին պահում է կանչը, ձեր հեռախոսի tafs հավելվածն առաջարկում է լրացուցիչ պաշար, և դուք այն հաստատում եք մատնահետքով կամ դեմքով։",
	"az":    "Əlavə ehtiyat bu Card-ın hazırda icazə verdiyindən çoxuna icazə verir, ona görə də vebdə verilə bilməz və heç nə dəyişdirilmədi. Bu Card limitində bir çağırışı saxladıqda telefonunuzdakı tafs tətbiqi əlavə ehtiyat təklif edir, siz də onu barmaq iziniz və ya üzünüzlə təsdiqləyirsiniz.",
	"bn":    "অতিরিক্ত জায়গা এখন এই Card-এর চেয়ে বেশি অনুমতি দেয়, তাই ওয়েবে এটি দেওয়া যাবে না, এবং কিছুই বদলানো হয়নি। এই Card তার সীমায় কোনো কল আটকে রাখলে আপনার ফোনের tafs অ্যাপ অতিরিক্ত জায়গা দিতে চাইবে, আর আপনি আঙুলের ছাপ বা মুখ দিয়ে তা অনুমোদন করবেন।",
	"he":    "מרווח נוסף מתיר יותר ממה שה-Card הזה מתיר עכשיו, ולכן אי אפשר לתת אותו באתר, ושום דבר לא שונה. כשה-Card הזה מעכב קריאה במגבלה שלו, אפליקציית tafs בטלפון מציעה מרווח נוסף, ומאשרים אותו בטביעת אצבע או בפנים.",
	"ca":    "Un marge addicional permet més que aquesta Card ara, així que no es pot donar al web i no s'ha canviat res. Quan aquesta Card reté una crida al seu límit, l'app tafs del teu telèfon ofereix marge addicional, i l'aproves amb la teva empremta o la teva cara.",
	"mk":    "Дополнителниот простор дозволува повеќе од оваа Card сега, па не може да се даде на веб и ништо не е променето. Кога оваа Card ќе задржи повик на својот лимит, апликацијата tafs на вашиот телефон нуди дополнителен простор, а вие го одобрувате со отпечаток од прст или лице.",
	"mn":    "Нэмэлт зай нь энэ Card-ын одоогийнхоос илүү эрх олгох тул вэб дээр өгөх боломжгүй бөгөөд юу ч өөрчлөгдөөгүй. Энэ Card хязгаартаа дуудлагыг саатуулахад утасны tafs апп нэмэлт зай санал болгох ба та хурууны хээ эсвэл царайгаараа зөвшөөрнө.",
	"ne":    "अतिरिक्त ठाउँले अहिले यो Card भन्दा बढी अनुमति दिन्छ, त्यसैले वेबमा यो दिन सकिँदैन, र केही पनि परिवर्तन गरिएको छैन। यो Card ले आफ्नो सीमामा कुनै कल रोकेपछि तपाईंको फोनको tafs एपले अतिरिक्त ठाउँ प्रस्ताव गर्छ, र तपाईं औँठाछाप वा अनुहारले स्वीकृत गर्नुहुन्छ।",
	"km":    "កន្លែងបន្ថែមអនុញ្ញាតច្រើនជាង Card នេះឥឡូវ ដូច្នេះមិនអាចផ្ដល់នៅលើវេបបានទេ ហើយគ្មានអ្វីត្រូវបានផ្លាស់ប្ដូរទេ។ នៅពេល Card នេះរក្សាការហៅមួយនៅដែនកំណត់របស់វា កម្មវិធី tafs លើទូរសព្ទរបស់អ្នកនឹងផ្ដល់កន្លែងបន្ថែម ហើយអ្នកអនុម័តវាដោយស្នាមម្រាមដៃ ឬមុខ។",
	"lo":    "ພື້ນທີ່ເພີ່ມເຕີມອະນຸຍາດຫຼາຍກວ່າ Card ນີ້ໃນຕອນນີ້ ຈຶ່ງບໍ່ສາມາດໃຫ້ຢູ່ໃນເວັບໄດ້ ແລະ ບໍ່ມີຫຍັງຖືກປ່ຽນແປງ. ເມື່ອ Card ນີ້ພັກການເອີ້ນໄວ້ທີ່ຂີດຈຳກັດ ແອັບ tafs ເທິງໂທລະສັບຂອງທ່ານຈະສະເໜີພື້ນທີ່ເພີ່ມເຕີມ ແລະ ທ່ານອະນຸມັດດ້ວຍລາຍນິ້ວມື ຫຼື ໃບໜ້າ.",
	"tk":    "Goşmaça ätiýaçlyk bu Card-yň häzirki rugsat berýäninden köp zada rugsat berýär, şonuň üçin ony web-de berip bolmaýar we hiç zat üýtgedilmedi. Bu Card öz çäginde bir jaňy saklanda, telefonyňyzdaky tafs programmasy goşmaça ätiýaçlyk hödürleýär, siz hem ony barmak yzyňyz ýa-da ýüzüňiz bilen tassyklaýarsyňyz.",
	"hi":    "अतिरिक्त गुंजाइश अभी इस Card से ज़्यादा की अनुमति देती है, इसलिए इसे वेब पर नहीं दिया जा सकता, और कुछ भी नहीं बदला गया। जब यह Card अपनी सीमा पर किसी कॉल को रोकता है, तो आपके फ़ोन का tafs ऐप अतिरिक्त गुंजाइश देता है, और आप इसे अपने फ़िंगरप्रिंट या चेहरे से मंज़ूर करते हैं।",
	"ur":    "اضافی گنجائش اس وقت اس Card سے زیادہ کی اجازت دیتی ہے، اس لیے اسے ویب پر نہیں دیا جا سکتا، اور کچھ بھی تبدیل نہیں کیا گیا۔ جب یہ Card اپنی حد پر کسی کال کو روکتا ہے تو آپ کے فون کی tafs ایپ اضافی گنجائش پیش کرتی ہے، اور آپ اسے اپنے فنگر پرنٹ یا چہرے سے منظور کرتے ہیں۔",
	"pt-BR": "Uma margem adicional permite mais do que este Card permite agora, então não pode ser dada na web, e nada foi alterado. Quando este Card retém uma chamada no limite, o app tafs do seu celular oferece margem adicional, e você a aprova com sua impressão digital ou seu rosto.",
}

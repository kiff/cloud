package words

// CardPhone is the line a Cards page of the web app shows when apps/api
// refuses a change with critical_key_required: the change widens what the
// holder's Cards allow (a new grant, a higher limit, a Card beside one in
// force, an opening), and only the phone's approval key, behind its
// fingerprint or face, signs that. The web can narrow a Card or keep it as
// it is; anything wider is finished in the tafs app.
//
// It is in the languages /upgrade speaks (UpgradeLanguages), picked the same
// way (UpgradeFromHeader, UpgradeTag). "Fingerprint or face" is the app's own
// words for it, as the approval window's lines write it, and Card keeps the
// spelling of each language's coach lines.
func CardPhone(lang string) string {
	if s, ok := cardPhone[lang]; ok {
		return s
	}
	return cardPhone["en"]
}

var cardPhone = map[string]string{
	"en":    "This change allows more than your Cards do now, so it can't be approved on the web. Finish it in the tafs app on your phone, with your fingerprint or face.",
	"de":    "Diese Änderung erlaubt mehr als deine Cards bisher, deshalb kann sie nicht im Web genehmigt werden. Schließ sie in der tafs-App auf deinem Telefon ab, mit deinem Fingerabdruck oder Gesicht.",
	"fr":    "Cette modification autorise plus que vos Cards actuelles, elle ne peut donc pas être approuvée sur le web. Terminez-la dans l'app tafs sur votre téléphone, avec votre empreinte ou votre visage.",
	"es":    "Este cambio permite más que tus Cards actuales, así que no se puede aprobar en la web. Termínalo en la app tafs de tu teléfono, con tu huella o tu cara.",
	"it":    "Questa modifica consente più delle tue Card attuali, quindi non si può approvare sul web. Completala nell'app tafs sul tuo telefono, con la tua impronta o il tuo volto.",
	"pt":    "Esta alteração permite mais do que os seus Cards atuais, por isso não pode ser aprovada na web. Conclua-a na app tafs do seu telemóvel, com a sua impressão digital ou o seu rosto.",
	"nl":    "Deze wijziging staat meer toe dan je Cards nu, dus die kan niet op het web worden goedgekeurd. Rond de wijziging af in de tafs-app op je telefoon, met je vingerafdruk of gezicht.",
	"pl":    "Ta zmiana pozwala na więcej niż Twoje obecne Cards, więc nie można jej zatwierdzić w przeglądarce. Dokończ ją w aplikacji tafs na telefonie, odciskiem palca lub twarzą.",
	"ko":    "이 변경은 지금의 Card보다 더 많은 것을 허용하므로 웹에서 승인할 수 없습니다. 휴대폰의 tafs 앱에서 지문 또는 얼굴로 마무리하세요.",
	"ja":    "この変更は今の Card で許可されている範囲を超えるため、Web では承認できません。スマートフォンの tafs アプリで、指紋または顔を使って完了してください。",
	"et":    "See muudatus lubab rohkem kui sinu praegused Cardid, seega ei saa seda veebis kinnitada. Lõpeta see oma telefonis tafsi rakenduses sõrmejälje või näoga.",
	"lt":    "Šis pakeitimas leidžia daugiau nei jūsų dabartinės Cards, todėl jo negalima patvirtinti žiniatinklyje. Užbaikite jį tafs programėlėje savo telefone piršto atspaudu arba veidu.",
	"lv":    "Šīs izmaiņas atļauj vairāk nekā tavas pašreizējās Cards, tāpēc tās nevar apstiprināt tīmeklī. Pabeidz tās tafs lietotnē savā tālrunī ar pirksta nospiedumu vai seju.",
	"cs":    "Tato změna povoluje víc než vaše současné Cards, proto ji nelze schválit na webu. Dokončete ji v aplikaci tafs v telefonu otiskem prstu nebo obličejem.",
	"sk":    "Táto zmena povoľuje viac než vaše súčasné Cards, preto ju nemožno schváliť na webe. Dokončite ju v aplikácii tafs v telefóne odtlačkom prsta alebo tvárou.",
	"sl":    "Ta sprememba dovoljuje več kot vaše sedanje Cards, zato je ni mogoče odobriti na spletu. Dokončajte jo v aplikaciji tafs v telefonu s prstnim odtisom ali obrazom.",
	"hu":    "Ez a módosítás többet enged meg, mint a jelenlegi Cards, ezért a weben nem hagyható jóvá. Fejezd be a telefonodon, a tafs alkalmazásban, az ujjlenyomatoddal vagy az arcoddal.",
	"ro":    "Această modificare permite mai mult decât Cards-urile dvs. de acum, așa că nu poate fi aprobată pe web. Finalizați-o în aplicația tafs de pe telefon, cu amprenta sau fața.",
	"bg":    "Тази промяна позволява повече от сегашните ви Cards, затова не може да бъде одобрена в уеб. Завършете я в приложението tafs на телефона си с пръстов отпечатък или лице.",
	"hr":    "Ova promjena dopušta više od vaših sadašnjih Cards, pa je nije moguće odobriti na webu. Dovršite je u aplikaciji tafs na telefonu otiskom prsta ili licem.",
	"tr":    "Bu değişiklik şu anki Card'larınızdan daha fazlasına izin verdiği için web'de onaylanamaz. Telefonunuzdaki tafs uygulamasında parmak iziniz ya da yüzünüzle tamamlayın.",
	"id":    "Perubahan ini mengizinkan lebih dari Card Anda saat ini, jadi tidak bisa disetujui di web. Selesaikan di aplikasi tafs di ponsel Anda, dengan sidik jari atau wajah Anda.",
	"vi":    "Thay đổi này cho phép nhiều hơn các Card hiện tại của bạn, nên không thể phê duyệt trên web. Hãy hoàn tất trong ứng dụng tafs trên điện thoại, bằng vân tay hoặc khuôn mặt của bạn.",
	"th":    "การเปลี่ยนแปลงนี้อนุญาตมากกว่า Card ที่คุณมีอยู่ตอนนี้ จึงอนุมัติบนเว็บไม่ได้ ทำให้เสร็จในแอป tafs บนโทรศัพท์ของคุณ ด้วยลายนิ้วมือหรือใบหน้า",
	"zh":    "這項變更允許的範圍超過您目前的 Card，因此無法在網頁上核准。請在手機上的 tafs App 中，用指紋或臉部完成。",
	"ar":    "يسمح هذا التغيير بأكثر مما تسمح به الـ Cards الحالية، لذا لا يمكن الموافقة عليه على الويب. أكمله في تطبيق tafs على هاتفك، ببصمة إصبعك أو وجهك.",
	"sr":    "Ova promena dozvoljava više od vaših sadašnjih Cards, pa je nije moguće odobriti na vebu. Dovršite je u aplikaciji tafs na telefonu otiskom prsta ili licem.",
	"sq":    "Ky ndryshim lejon më shumë se Cards tuaja të tanishme, ndaj nuk mund të miratohet në ueb. Përfundojeni në aplikacionin tafs në telefonin tuaj, me gjurmën e gishtit ose fytyrën.",
	"ka":    "ეს ცვლილება იმაზე მეტს უშვებს, ვიდრე თქვენი ამჟამინდელი Cards, ამიტომ მისი დამტკიცება ვებში შეუძლებელია. დაასრულეთ ის ტელეფონის tafs-ის აპში, თითის ანაბეჭდით ან სახით.",
	"hy":    "Այս փոփոխությունը թույլ է տալիս ավելին, քան ձեր ներկայիս Cards-ը, ուստի այն հնարավոր չէ հաստատել վեբում։ Ավարտեք այն ձեր հեռախոսի tafs հավելվածում՝ մատնահետքով կամ դեմքով։",
	"az":    "Bu dəyişiklik hazırkı Cards-dan daha çoxuna icazə verir, ona görə də vebdə təsdiqlənə bilməz. Onu telefonunuzdakı tafs tətbiqində barmaq iziniz və ya üzünüzlə tamamlayın.",
	"bn":    "এই পরিবর্তনটি আপনার বর্তমান Card-এর চেয়ে বেশি অনুমতি দেয়, তাই ওয়েবে এটি অনুমোদন করা যাবে না। আপনার ফোনের tafs অ্যাপে আঙুলের ছাপ বা মুখ দিয়ে এটি শেষ করুন।",
	"he":    "השינוי הזה מתיר יותר ממה שה-Cards שלך מתירים עכשיו, ולכן אי אפשר לאשר אותו באתר. משלימים אותו באפליקציית tafs בטלפון, בטביעת אצבע או בפנים.",
	"ca":    "Aquest canvi permet més que les teves Cards actuals, així que no es pot aprovar al web. Acaba'l a l'app tafs del teu telèfon, amb la teva empremta o la teva cara.",
	"mk":    "Оваа промена дозволува повеќе од вашите сегашни Cards, па не може да се одобри на веб. Довршете ја во апликацијата tafs на телефонот, со отпечаток од прст или лице.",
	"mn":    "Энэ өөрчлөлт таны одоогийн Cards-аас илүү эрх олгох тул вэб дээр зөвшөөрөх боломжгүй. Утасныхаа tafs аппаар хурууны хээ эсвэл царайгаараа дуусгаарай.",
	"ne":    "यो परिवर्तनले तपाईंका हालका Cards भन्दा बढी अनुमति दिन्छ, त्यसैले वेबमा यसलाई स्वीकृत गर्न सकिँदैन। आफ्नो फोनको tafs एपमा औँठाछाप वा अनुहारले यसलाई पूरा गर्नुहोस्।",
	"km":    "ការផ្លាស់ប្ដូរនេះអនុញ្ញាតច្រើនជាង Cards បច្ចុប្បន្នរបស់អ្នក ដូច្នេះមិនអាចអនុម័តនៅលើវេបបានទេ។ សូមបញ្ចប់វានៅក្នុងកម្មវិធី tafs លើទូរសព្ទរបស់អ្នក ដោយស្នាមម្រាមដៃ ឬមុខ។",
	"lo":    "ການປ່ຽນແປງນີ້ອະນຸຍາດຫຼາຍກວ່າ Cards ປັດຈຸບັນຂອງທ່ານ ຈຶ່ງບໍ່ສາມາດອະນຸມັດຢູ່ໃນເວັບໄດ້. ກະລຸນາເຮັດໃຫ້ສຳເລັດໃນແອັບ tafs ເທິງໂທລະສັບຂອງທ່ານ ດ້ວຍລາຍນິ້ວມື ຫຼື ໃບໜ້າ.",
	"tk":    "Bu üýtgeşme häzirki Cards-dan has köp zada rugsat berýär, şonuň üçin ony web-de tassyklap bolmaýar. Ony telefonyňyzdaky tafs programmasynda barmak yzyňyz ýa-da ýüzüňiz bilen tamamlaň.",
	"hi":    "यह बदलाव आपके मौजूदा Cards से ज़्यादा की अनुमति देता है, इसलिए इसे वेब पर मंज़ूर नहीं किया जा सकता। इसे अपने फ़ोन के tafs ऐप में, अपने फ़िंगरप्रिंट या चेहरे से पूरा करें।",
	"ur":    "یہ تبدیلی آپ کے موجودہ Cards سے زیادہ کی اجازت دیتی ہے، اس لیے اسے ویب پر منظور نہیں کیا جا سکتا۔ اسے اپنے فون کی tafs ایپ میں، اپنے فنگر پرنٹ یا چہرے سے مکمل کریں۔",
	"pt-BR": "Esta alteração permite mais do que seus Cards atuais, então não pode ser aprovada na web. Conclua no app tafs do seu celular, com sua impressão digital ou seu rosto.",
}

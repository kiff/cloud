package words

// CardPhone is the line a Cards page of the web app shows when apps/api
// refuses a change with critical_key_required: the change widens what the
// holder's Cards allow (a new grant, a higher limit, a Card beside one in
// force, an opening), and only the phone's approval key, behind its
// fingerprint or face, signs that. The web can narrow a Card or keep it as
// it is; the refusal changes nothing, and anything wider is made in the
// tafs app, where the person approves it.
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
	"en":    "This change allows more than your Cards do now, so it can't be approved on the web, and nothing was changed. Make it in the tafs app on your phone, where you approve it with your fingerprint or face.",
	"de":    "Diese Änderung erlaubt mehr als deine Cards bisher, deshalb kann sie nicht im Web genehmigt werden, und es wurde nichts geändert. Nimm sie in der tafs-App auf deinem Telefon vor, wo du sie mit deinem Fingerabdruck oder Gesicht genehmigst.",
	"fr":    "Cette modification autorise plus que vos Cards actuelles, elle ne peut donc pas être approuvée sur le web, et rien n'a été modifié. Faites-la dans l'app tafs sur votre téléphone, où vous l'approuvez avec votre empreinte ou votre visage.",
	"es":    "Este cambio permite más que tus Cards actuales, así que no se puede aprobar en la web y no se ha cambiado nada. Hazlo en la app tafs de tu teléfono, donde lo apruebas con tu huella o tu cara.",
	"it":    "Questa modifica consente più delle tue Card attuali, quindi non si può approvare sul web e non è stato cambiato nulla. Falla nell'app tafs sul tuo telefono, dove la approvi con la tua impronta o il tuo volto.",
	"pt":    "Esta alteração permite mais do que os seus Cards atuais, por isso não pode ser aprovada na web e nada foi alterado. Faça-a na app tafs do seu telemóvel, onde a aprova com a sua impressão digital ou o seu rosto.",
	"nl":    "Deze wijziging staat meer toe dan je Cards nu, dus die kan niet op het web worden goedgekeurd en er is niets gewijzigd. Voer de wijziging uit in de tafs-app op je telefoon, waar je die goedkeurt met je vingerafdruk of gezicht.",
	"pl":    "Ta zmiana pozwala na więcej niż Twoje obecne Cards, więc nie można jej zatwierdzić w przeglądarce i nic nie zostało zmienione. Wprowadź ją w aplikacji tafs na telefonie, gdzie zatwierdzisz ją odciskiem palca lub twarzą.",
	"ko":    "이 변경은 지금의 Card보다 더 많은 것을 허용하므로 웹에서 승인할 수 없으며, 아무것도 변경되지 않았습니다. 휴대폰의 tafs 앱에서 변경하고, 지문 또는 얼굴로 승인하세요.",
	"ja":    "この変更は今の Card で許可されている範囲を超えるため、Web では承認できず、何も変更されていません。スマートフォンの tafs アプリで変更し、指紋または顔で承認してください。",
	"et":    "See muudatus lubab rohkem kui sinu praegused Cardid, seega ei saa seda veebis kinnitada ja midagi ei muudetud. Tee see oma telefonis tafsi rakenduses, kus kinnitad selle sõrmejälje või näoga.",
	"lt":    "Šis pakeitimas leidžia daugiau nei jūsų dabartinės Cards, todėl jo negalima patvirtinti žiniatinklyje, ir niekas nepakeista. Atlikite jį tafs programėlėje savo telefone, kur jį patvirtinsite piršto atspaudu arba veidu.",
	"lv":    "Šīs izmaiņas atļauj vairāk nekā tavas pašreizējās Cards, tāpēc tās nevar apstiprināt tīmeklī, un nekas netika mainīts. Veic tās tafs lietotnē savā tālrunī, kur tās apstiprini ar pirksta nospiedumu vai seju.",
	"cs":    "Tato změna povoluje víc než vaše současné Cards, proto ji nelze schválit na webu a nic se nezměnilo. Proveďte ji v aplikaci tafs v telefonu, kde ji schválíte otiskem prstu nebo obličejem.",
	"sk":    "Táto zmena povoľuje viac než vaše súčasné Cards, preto ju nemožno schváliť na webe a nič sa nezmenilo. Urobte ju v aplikácii tafs v telefóne, kde ju schválite odtlačkom prsta alebo tvárou.",
	"sl":    "Ta sprememba dovoljuje več kot vaše sedanje Cards, zato je ni mogoče odobriti na spletu in nič ni bilo spremenjeno. Izvedite jo v aplikaciji tafs v telefonu, kjer jo odobrite s prstnim odtisom ali obrazom.",
	"hu":    "Ez a módosítás többet enged meg, mint a jelenlegi Cards, ezért a weben nem hagyható jóvá, és semmi sem változott. Végezd el a telefonodon, a tafs alkalmazásban, ahol az ujjlenyomatoddal vagy az arcoddal hagyod jóvá.",
	"ro":    "Această modificare permite mai mult decât Cards-urile dvs. de acum, așa că nu poate fi aprobată pe web și nu s-a schimbat nimic. Faceți-o în aplicația tafs de pe telefon, unde o aprobați cu amprenta sau fața.",
	"bg":    "Тази промяна позволява повече от сегашните ви Cards, затова не може да бъде одобрена в уеб и нищо не е променено. Направете я в приложението tafs на телефона си, където я одобрявате с пръстов отпечатък или лице.",
	"hr":    "Ova promjena dopušta više od vaših sadašnjih Cards, pa je nije moguće odobriti na webu i ništa nije promijenjeno. Napravite je u aplikaciji tafs na telefonu, gdje je odobravate otiskom prsta ili licem.",
	"tr":    "Bu değişiklik şu anki Card'larınızdan daha fazlasına izin verdiği için web'de onaylanamaz ve hiçbir şey değiştirilmedi. Değişikliği telefonunuzdaki tafs uygulamasında yapın; orada parmak iziniz ya da yüzünüzle onaylarsınız.",
	"id":    "Perubahan ini mengizinkan lebih dari Card Anda saat ini, jadi tidak bisa disetujui di web, dan tidak ada yang diubah. Lakukan di aplikasi tafs di ponsel Anda, tempat Anda menyetujuinya dengan sidik jari atau wajah Anda.",
	"vi":    "Thay đổi này cho phép nhiều hơn các Card hiện tại của bạn, nên không thể phê duyệt trên web và chưa có gì được thay đổi. Hãy thực hiện trong ứng dụng tafs trên điện thoại, nơi bạn phê duyệt bằng vân tay hoặc khuôn mặt.",
	"th":    "การเปลี่ยนแปลงนี้อนุญาตมากกว่า Card ที่คุณมีอยู่ตอนนี้ จึงอนุมัติบนเว็บไม่ได้ และยังไม่มีอะไรเปลี่ยน ทำการเปลี่ยนแปลงในแอป tafs บนโทรศัพท์ของคุณ แล้วอนุมัติด้วยลายนิ้วมือหรือใบหน้า",
	"zh":    "這項變更允許的範圍超過您目前的 Card，因此無法在網頁上核准，也沒有任何變更。請在手機上的 tafs App 中進行這項變更，並用指紋或臉部核准。",
	"ar":    "يسمح هذا التغيير بأكثر مما تسمح به الـ Cards الحالية، لذا لا يمكن الموافقة عليه على الويب، ولم يتغيّر شيء. أجرِه في تطبيق tafs على هاتفك، حيث توافق عليه ببصمة إصبعك أو وجهك.",
	"sr":    "Ova promena dozvoljava više od vaših sadašnjih Cards, pa je nije moguće odobriti na vebu i ništa nije promenjeno. Napravite je u aplikaciji tafs na telefonu, gde je odobravate otiskom prsta ili licem.",
	"sq":    "Ky ndryshim lejon më shumë se Cards tuaja të tanishme, ndaj nuk mund të miratohet në ueb dhe asgjë nuk u ndryshua. Bëjeni në aplikacionin tafs në telefonin tuaj, ku e miratoni me gjurmën e gishtit ose fytyrën.",
	"ka":    "ეს ცვლილება იმაზე მეტს უშვებს, ვიდრე თქვენი ამჟამინდელი Cards, ამიტომ მისი დამტკიცება ვებში შეუძლებელია და არაფერი შეცვლილა. შეიტანეთ ის ტელეფონის tafs-ის აპში, სადაც მას თითის ანაბეჭდით ან სახით დაამტკიცებთ.",
	"hy":    "Այս փոփոխությունը թույլ է տալիս ավելին, քան ձեր ներկայիս Cards-ը, ուստի այն հնարավոր չէ հաստատել վեբում, և ոչինչ չի փոխվել։ Կատարեք այն ձեր հեռախոսի tafs հավելվածում, որտեղ այն կհաստատեք մատնահետքով կամ դեմքով։",
	"az":    "Bu dəyişiklik hazırkı Cards-dan daha çoxuna icazə verir, ona görə də vebdə təsdiqlənə bilməz və heç nə dəyişdirilmədi. Onu telefonunuzdakı tafs tətbiqində edin, orada barmaq iziniz və ya üzünüzlə təsdiqləyirsiniz.",
	"bn":    "এই পরিবর্তনটি আপনার বর্তমান Card-এর চেয়ে বেশি অনুমতি দেয়, তাই ওয়েবে এটি অনুমোদন করা যাবে না, এবং কিছুই বদলানো হয়নি। আপনার ফোনের tafs অ্যাপে এটি করুন, সেখানে আঙুলের ছাপ বা মুখ দিয়ে অনুমোদন করবেন।",
	"he":    "השינוי הזה מתיר יותר ממה שה-Cards שלך מתירים עכשיו, ולכן אי אפשר לאשר אותו באתר, ושום דבר לא שונה. עושים אותו באפליקציית tafs בטלפון, ושם מאשרים בטביעת אצבע או בפנים.",
	"ca":    "Aquest canvi permet més que les teves Cards actuals, així que no es pot aprovar al web i no s'ha canviat res. Fes-lo a l'app tafs del teu telèfon, on l'aproves amb la teva empremta o la teva cara.",
	"mk":    "Оваа промена дозволува повеќе од вашите сегашни Cards, па не може да се одобри на веб и ништо не е променето. Направете ја во апликацијата tafs на телефонот, каде што ја одобрувате со отпечаток од прст или лице.",
	"mn":    "Энэ өөрчлөлт таны одоогийн Cards-аас илүү эрх олгох тул вэб дээр зөвшөөрөх боломжгүй бөгөөд юу ч өөрчлөгдөөгүй. Утасныхаа tafs аппад үүнийг хийж, хурууны хээ эсвэл царайгаараа зөвшөөрөөрэй.",
	"ne":    "यो परिवर्तनले तपाईंका हालका Cards भन्दा बढी अनुमति दिन्छ, त्यसैले वेबमा यसलाई स्वीकृत गर्न सकिँदैन, र केही पनि परिवर्तन गरिएको छैन। आफ्नो फोनको tafs एपमा यो गर्नुहोस्, जहाँ औँठाछाप वा अनुहारले स्वीकृत गर्नुहुन्छ।",
	"km":    "ការផ្លាស់ប្ដូរនេះអនុញ្ញាតច្រើនជាង Cards បច្ចុប្បន្នរបស់អ្នក ដូច្នេះមិនអាចអនុម័តនៅលើវេបបានទេ ហើយគ្មានអ្វីត្រូវបានផ្លាស់ប្ដូរទេ។ សូមធ្វើវានៅក្នុងកម្មវិធី tafs លើទូរសព្ទរបស់អ្នក ដែលអ្នកអនុម័តវាដោយស្នាមម្រាមដៃ ឬមុខ។",
	"lo":    "ການປ່ຽນແປງນີ້ອະນຸຍາດຫຼາຍກວ່າ Cards ປັດຈຸບັນຂອງທ່ານ ຈຶ່ງບໍ່ສາມາດອະນຸມັດຢູ່ໃນເວັບໄດ້ ແລະ ບໍ່ມີຫຍັງຖືກປ່ຽນແປງ. ກະລຸນາເຮັດມັນໃນແອັບ tafs ເທິງໂທລະສັບຂອງທ່ານ ບ່ອນທີ່ທ່ານອະນຸມັດດ້ວຍລາຍນິ້ວມື ຫຼື ໃບໜ້າ.",
	"tk":    "Bu üýtgeşme häzirki Cards-dan has köp zada rugsat berýär, şonuň üçin ony web-de tassyklap bolmaýar we hiç zat üýtgedilmedi. Ony telefonyňyzdaky tafs programmasynda ediň, şol ýerde barmak yzyňyz ýa-da ýüzüňiz bilen tassyklaýarsyňyz.",
	"hi":    "यह बदलाव आपके मौजूदा Cards से ज़्यादा की अनुमति देता है, इसलिए इसे वेब पर मंज़ूर नहीं किया जा सकता, और कुछ भी नहीं बदला गया। इसे अपने फ़ोन के tafs ऐप में करें, जहाँ आप इसे अपने फ़िंगरप्रिंट या चेहरे से मंज़ूर करते हैं।",
	"ur":    "یہ تبدیلی آپ کے موجودہ Cards سے زیادہ کی اجازت دیتی ہے، اس لیے اسے ویب پر منظور نہیں کیا جا سکتا، اور کچھ بھی تبدیل نہیں کیا گیا۔ اسے اپنے فون کی tafs ایپ میں کریں، جہاں آپ اسے اپنے فنگر پرنٹ یا چہرے سے منظور کرتے ہیں۔",
	"pt-BR": "Esta alteração permite mais do que seus Cards atuais, então não pode ser aprovada na web, e nada foi alterado. Faça a alteração no app tafs do seu celular, onde você a aprova com sua impressão digital ou seu rosto.",
}

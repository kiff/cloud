package words

// emailWindowMore is the "window" group (the approval window's four lines: what the next tap asks for) in the app's
// languages beyond the eight, laid over each language's core lines as emailCardLinesMore is. "Fingerprint or face" is
// each app's own words for it (onboarding.control_lead_android), in the app's register. WindowNoneMinutes is forms
// where the language writes "minute" differently by count, by its CLDR plural categories; {0} is the count. The API
// says "the next minute" below two minutes, so a count is 2 or more in practice, but every form is written.
func init() {
	for code, lines := range emailWindowMore {
		core, ok := EmailMore[code]
		if !ok {
			continue
		}
		for k, v := range lines {
			core[k] = v
		}
	}
}

var emailWindowMore = map[string]EmailLines{
	"ar": {
		"WindowNextApproval":     "بصمة إصبعك أو وجهك عند الموافقة التالية",
		"WindowAgainUnderMinute": "بصمة إصبعك أو وجهك مجددًا بعد أقل من دقيقة",
		"WindowNoneNextMinute":   "دون بصمة إصبع أو وجه خلال الدقيقة القادمة",
		"WindowNoneMinutes":      "zero=دون بصمة إصبع أو وجه خلال {0} دقيقة|one=دون بصمة إصبع أو وجه خلال دقيقة واحدة|two=دون بصمة إصبع أو وجه خلال الدقيقتين القادمتين|few=دون بصمة إصبع أو وجه خلال {0} دقائق|many=دون بصمة إصبع أو وجه خلال {0} دقيقة|other=دون بصمة إصبع أو وجه خلال {0} دقيقة",
	},
	"az": {
		"WindowNextApproval":     "Növbəti təsdiqdə barmaq iziniz və ya üzünüz",
		"WindowAgainUnderMinute": "Bir dəqiqədən az müddətdə yenidən barmaq iziniz və ya üzünüz",
		"WindowNoneNextMinute":   "Növbəti bir dəqiqə ərzində barmaq izi və ya üz lazım deyil",
		"WindowNoneMinutes":      "Növbəti {0} dəqiqə ərzində barmaq izi və ya üz lazım deyil",
	},
	"bg": {
		"WindowNextApproval":     "Вашият пръстов отпечатък или лице при следващото одобрение",
		"WindowAgainUnderMinute": "Пръстов отпечатък или лице отново след по-малко от минута",
		"WindowNoneNextMinute":   "Без пръстов отпечатък или лице през следващата минута",
		"WindowNoneMinutes":      "one=Без пръстов отпечатък или лице през следващата {0} минута|other=Без пръстов отпечатък или лице през следващите {0} минути",
	},
	"bn": {
		"WindowNextApproval":     "পরের অনুমোদনে আপনার আঙুলের ছাপ বা মুখ",
		"WindowAgainUnderMinute": "এক মিনিটের কম সময়ে আবার আপনার আঙুলের ছাপ বা মুখ",
		"WindowNoneNextMinute":   "পরের এক মিনিট আঙুলের ছাপ বা মুখ লাগবে না",
		"WindowNoneMinutes":      "পরের {0} মিনিট আঙুলের ছাপ বা মুখ লাগবে না",
	},
	"ca": {
		"WindowNextApproval":     "La teva empremta digital o la teva cara a la propera aprovació",
		"WindowAgainUnderMinute": "La teva empremta digital o la teva cara de nou d'aquí a menys d'un minut",
		"WindowNoneNextMinute":   "Sense empremta digital ni cara durant el proper minut",
		"WindowNoneMinutes":      "one=Sense empremta digital ni cara durant el proper {0} minut|other=Sense empremta digital ni cara durant els propers {0} minuts",
	},
	"cs": {
		"WindowNextApproval":     "Váš otisk prstu nebo obličej při příštím schválení",
		"WindowAgainUnderMinute": "Otisk prstu nebo obličej znovu za méně než minutu",
		"WindowNoneNextMinute":   "Příští minutu bez otisku prstu nebo obličeje",
		"WindowNoneMinutes":      "one=Příští {0} minutu bez otisku prstu nebo obličeje|few=Příští {0} minuty bez otisku prstu nebo obličeje|other=Příštích {0} minut bez otisku prstu nebo obličeje",
	},
	"el": {
		"WindowNextApproval":     "Το δακτυλικό σου αποτύπωμα ή το πρόσωπό σου στην επόμενη έγκριση",
		"WindowAgainUnderMinute": "Το δακτυλικό σου αποτύπωμα ή το πρόσωπό σου ξανά σε λιγότερο από ένα λεπτό",
		"WindowNoneNextMinute":   "Χωρίς δακτυλικό αποτύπωμα ή πρόσωπο για το επόμενο λεπτό",
		"WindowNoneMinutes":      "one=Χωρίς δακτυλικό αποτύπωμα ή πρόσωπο για το επόμενο {0} λεπτό|other=Χωρίς δακτυλικό αποτύπωμα ή πρόσωπο για τα επόμενα {0} λεπτά",
	},
	"et": {
		"WindowNextApproval":     "Sinu sõrmejälg või nägu järgmisel kinnitamisel",
		"WindowAgainUnderMinute": "Sinu sõrmejälg või nägu uuesti vähem kui minuti pärast",
		"WindowNoneNextMinute":   "Järgmise minuti jooksul pole sõrmejälge ega nägu vaja",
		"WindowNoneMinutes":      "Järgmise {0} minuti jooksul pole sõrmejälge ega nägu vaja",
	},
	"he": {
		"WindowNextApproval":     "טביעת האצבע או הפנים שלך באישור הבא",
		"WindowAgainUnderMinute": "טביעת האצבע או הפנים שלך שוב בעוד פחות מדקה",
		"WindowNoneNextMinute":   "בלי טביעת אצבע או פנים בדקה הקרובה",
		"WindowNoneMinutes":      "one=בלי טביעת אצבע או פנים במשך {0} דקה|two=בלי טביעת אצבע או פנים ב-{0} הדקות הקרובות|many=בלי טביעת אצבע או פנים ב-{0} הדקות הקרובות|other=בלי טביעת אצבע או פנים ב-{0} הדקות הקרובות",
	},
	"hi": {
		"WindowNextApproval":     "अगली मंज़ूरी पर आपका फ़िंगरप्रिंट या चेहरा",
		"WindowAgainUnderMinute": "एक मिनट से कम में फिर से आपका फ़िंगरप्रिंट या चेहरा",
		"WindowNoneNextMinute":   "अगले एक मिनट तक फ़िंगरप्रिंट या चेहरे की ज़रूरत नहीं",
		"WindowNoneMinutes":      "अगले {0} मिनट तक फ़िंगरप्रिंट या चेहरे की ज़रूरत नहीं",
	},
	"hr": {
		"WindowNextApproval":     "Vaš otisak prsta ili lice pri sljedećem odobrenju",
		"WindowAgainUnderMinute": "Otisak prsta ili lice ponovno za manje od minute",
		"WindowNoneNextMinute":   "Bez otiska prsta ili lica sljedeću minutu",
		"WindowNoneMinutes":      "one=Bez otiska prsta ili lica sljedeću {0} minutu|few=Bez otiska prsta ili lica sljedeće {0} minute|other=Bez otiska prsta ili lica sljedećih {0} minuta",
	},
	"hu": {
		"WindowNextApproval":     "Az ujjlenyomatod vagy az arcod a következő jóváhagyásnál",
		"WindowAgainUnderMinute": "Az ujjlenyomatod vagy az arcod újra kevesebb mint egy perc múlva",
		"WindowNoneNextMinute":   "A következő percben nem kell ujjlenyomat vagy arc",
		"WindowNoneMinutes":      "A következő {0} percben nem kell ujjlenyomat vagy arc",
	},
	"hy": {
		"WindowNextApproval":     "Ձեր մատնահետքը կամ դեմքը հաջորդ հաստատման ժամանակ",
		"WindowAgainUnderMinute": "Ձեր մատնահետքը կամ դեմքը կրկին՝ մեկ րոպեից քիչ անց",
		"WindowNoneNextMinute":   "Հաջորդ մեկ րոպեի ընթացքում առանց մատնահետքի կամ դեմքի",
		"WindowNoneMinutes":      "Հաջորդ {0} րոպեի ընթացքում առանց մատնահետքի կամ դեմքի",
	},
	"id": {
		"WindowNextApproval":     "Sidik jari atau wajah Anda pada persetujuan berikutnya",
		"WindowAgainUnderMinute": "Sidik jari atau wajah Anda lagi dalam waktu kurang dari semenit",
		"WindowNoneNextMinute":   "Tanpa sidik jari atau wajah selama semenit ke depan",
		"WindowNoneMinutes":      "Tanpa sidik jari atau wajah selama {0} menit ke depan",
	},
	"ja": {
		"WindowNextApproval":     "次の承認時に指紋または顔",
		"WindowAgainUnderMinute": "1分以内に再び指紋または顔",
		"WindowNoneNextMinute":   "この先1分間は指紋も顔も不要",
		"WindowNoneMinutes":      "この先{0}分間は指紋も顔も不要",
	},
	"ka": {
		"WindowNextApproval":     "თქვენი თითის ანაბეჭდი ან სახე შემდეგი დამტკიცებისას",
		"WindowAgainUnderMinute": "თქვენი თითის ანაბეჭდი ან სახე ისევ ერთ წუთზე ნაკლებ დროში",
		"WindowNoneNextMinute":   "მომდევნო ერთი წუთის განმავლობაში თითის ანაბეჭდი ან სახე არ დაგჭირდებათ",
		"WindowNoneMinutes":      "მომდევნო {0} წუთის განმავლობაში თითის ანაბეჭდი ან სახე არ დაგჭირდებათ",
	},
	"km": {
		"WindowNextApproval":     "ស្នាមម្រាមដៃ ឬមុខរបស់អ្នក នៅការអនុម័តបន្ទាប់",
		"WindowAgainUnderMinute": "ស្នាមម្រាមដៃ ឬមុខរបស់អ្នកម្តងទៀត ក្នុងរយៈពេលតិចជាងមួយនាទី",
		"WindowNoneNextMinute":   "មិនត្រូវការស្នាមម្រាមដៃ ឬមុខ ក្នុងរយៈពេលមួយនាទីខាងមុខ",
		"WindowNoneMinutes":      "មិនត្រូវការស្នាមម្រាមដៃ ឬមុខ ក្នុងរយៈពេល {0} នាទីខាងមុខ",
	},
	"ko": {
		"WindowNextApproval":     "다음 승인 시 지문 또는 얼굴",
		"WindowAgainUnderMinute": "1분 안에 다시 지문 또는 얼굴",
		"WindowNoneNextMinute":   "앞으로 1분간 지문이나 얼굴 필요 없음",
		"WindowNoneMinutes":      "앞으로 {0}분간 지문이나 얼굴 필요 없음",
	},
	"lo": {
		"WindowNextApproval":     "ລາຍນິ້ວມື ຫຼື ໃບໜ້າຂອງທ່ານ ໃນການອະນຸມັດຄັ້ງຕໍ່ໄປ",
		"WindowAgainUnderMinute": "ລາຍນິ້ວມື ຫຼື ໃບໜ້າຂອງທ່ານອີກ ໃນເວລາບໍ່ຮອດໜຶ່ງນາທີ",
		"WindowNoneNextMinute":   "ບໍ່ຕ້ອງໃຊ້ລາຍນິ້ວມື ຫຼື ໃບໜ້າ ໃນໜຶ່ງນາທີຂ້າງໜ້າ",
		"WindowNoneMinutes":      "ບໍ່ຕ້ອງໃຊ້ລາຍນິ້ວມື ຫຼື ໃບໜ້າ ໃນ {0} ນາທີຂ້າງໜ້າ",
	},
	"lt": {
		"WindowNextApproval":     "Jūsų piršto atspaudas arba veidas kito patvirtinimo metu",
		"WindowAgainUnderMinute": "Piršto atspaudas arba veidas vėl po mažiau nei minutės",
		"WindowNoneNextMinute":   "Kitą minutę be piršto atspaudo ar veido",
		"WindowNoneMinutes":      "one=Kitą {0} minutę be piršto atspaudo ar veido|few=Kitas {0} minutes be piršto atspaudo ar veido|other=Kitas {0} minučių be piršto atspaudo ar veido",
	},
	"lv": {
		"WindowNextApproval":     "Tavs pirksta nospiedums vai seja nākamajā apstiprināšanā",
		"WindowAgainUnderMinute": "Tavs pirksta nospiedums vai seja atkal pēc mazāk nekā minūtes",
		"WindowNoneNextMinute":   "Nākamo minūti bez pirksta nospieduma vai sejas",
		"WindowNoneMinutes":      "zero=Nākamās {0} minūtes bez pirksta nospieduma vai sejas|one=Nākamo {0} minūti bez pirksta nospieduma vai sejas|other=Nākamās {0} minūtes bez pirksta nospieduma vai sejas",
	},
	"mk": {
		"WindowNextApproval":     "Твојот отпечаток од прст или лице при следното одобрување",
		"WindowAgainUnderMinute": "Отпечаток од прст или лице повторно за помалку од минута",
		"WindowNoneNextMinute":   "Без отпечаток од прст или лице следната минута",
		"WindowNoneMinutes":      "one=Без отпечаток од прст или лице следната {0} минута|other=Без отпечаток од прст или лице следните {0} минути",
	},
	"mn": {
		"WindowNextApproval":     "Дараагийн зөвшөөрөлд таны хурууны хээ эсвэл царай",
		"WindowAgainUnderMinute": "Нэг минут хүрэхгүй хугацааны дараа дахин таны хурууны хээ эсвэл царай",
		"WindowNoneNextMinute":   "Дараагийн нэг минутад хурууны хээ, царай шаардахгүй",
		"WindowNoneMinutes":      "Дараагийн {0} минутад хурууны хээ, царай шаардахгүй",
	},
	"ne": {
		"WindowNextApproval":     "अर्को स्वीकृतिमा तपाईंको औँठाछाप वा अनुहार",
		"WindowAgainUnderMinute": "एक मिनेटभन्दा कम समयमा फेरि तपाईंको औँठाछाप वा अनुहार",
		"WindowNoneNextMinute":   "अर्को एक मिनेट औँठाछाप वा अनुहार चाहिँदैन",
		"WindowNoneMinutes":      "अर्को {0} मिनेट औँठाछाप वा अनुहार चाहिँदैन",
	},
	"ro": {
		"WindowNextApproval":     "Amprenta sau fața dvs. la următoarea aprobare",
		"WindowAgainUnderMinute": "Amprenta sau fața dvs. din nou în mai puțin de un minut",
		"WindowNoneNextMinute":   "Fără amprentă sau față în următorul minut",
		"WindowNoneMinutes":      "one=Fără amprentă sau față în următorul {0} minut|few=Fără amprentă sau față în următoarele {0} minute|other=Fără amprentă sau față în următoarele {0} de minute",
	},
	"sk": {
		"WindowNextApproval":     "Váš odtlačok prsta alebo tvár pri ďalšom schválení",
		"WindowAgainUnderMinute": "Odtlačok prsta alebo tvár znova o menej ako minútu",
		"WindowNoneNextMinute":   "Nasledujúcu minútu bez odtlačku prsta alebo tváre",
		"WindowNoneMinutes":      "one=Nasledujúcu {0} minútu bez odtlačku prsta alebo tváre|few=Nasledujúce {0} minúty bez odtlačku prsta alebo tváre|other=Nasledujúcich {0} minút bez odtlačku prsta alebo tváre",
	},
	"sl": {
		"WindowNextApproval":     "Vaš prstni odtis ali obraz pri naslednji odobritvi",
		"WindowAgainUnderMinute": "Prstni odtis ali obraz znova čez manj kot minuto",
		"WindowNoneNextMinute":   "Naslednjo minuto brez prstnega odtisa ali obraza",
		"WindowNoneMinutes":      "one=Naslednjo {0} minuto brez prstnega odtisa ali obraza|two=Naslednji {0} minuti brez prstnega odtisa ali obraza|few=Naslednje {0} minute brez prstnega odtisa ali obraza|other=Naslednjih {0} minut brez prstnega odtisa ali obraza",
	},
	"sq": {
		"WindowNextApproval":     "Gjurma e gishtit ose fytyra juaj në miratimin e radhës",
		"WindowAgainUnderMinute": "Gjurma e gishtit ose fytyra juaj përsëri pas më pak se një minute",
		"WindowNoneNextMinute":   "Pa gjurmë gishti ose fytyrë për minutën e ardhshme",
		"WindowNoneMinutes":      "one=Pa gjurmë gishti ose fytyrë për {0} minutën e ardhshme|other=Pa gjurmë gishti ose fytyrë për {0} minutat e ardhshme",
	},
	"sr": {
		"WindowNextApproval":     "Vaš otisak prsta ili lice pri sledećem odobrenju",
		"WindowAgainUnderMinute": "Otisak prsta ili lice ponovo za manje od minuta",
		"WindowNoneNextMinute":   "Bez otiska prsta ili lica sledeći minut",
		"WindowNoneMinutes":      "one=Bez otiska prsta ili lica sledeći {0} minut|few=Bez otiska prsta ili lica sledeća {0} minuta|other=Bez otiska prsta ili lica sledećih {0} minuta",
	},
	"th": {
		"WindowNextApproval":     "ลายนิ้วมือหรือใบหน้าของคุณ ในการอนุมัติครั้งถัดไป",
		"WindowAgainUnderMinute": "ลายนิ้วมือหรือใบหน้าของคุณอีกครั้ง ภายในไม่ถึงหนึ่งนาที",
		"WindowNoneNextMinute":   "ไม่ต้องใช้ลายนิ้วมือหรือใบหน้าในหนึ่งนาทีข้างหน้า",
		"WindowNoneMinutes":      "ไม่ต้องใช้ลายนิ้วมือหรือใบหน้าใน {0} นาทีข้างหน้า",
	},
	"tk": {
		"WindowNextApproval":     "Indiki tassyklamada barmak yzyňyz ýa-da ýüzüňiz",
		"WindowAgainUnderMinute": "Bir minutdan az wagtda ýene barmak yzyňyz ýa-da ýüzüňiz",
		"WindowNoneNextMinute":   "Indiki bir minutda barmak yzy ýa-da ýüz gerek däl",
		"WindowNoneMinutes":      "Indiki {0} minutda barmak yzy ýa-da ýüz gerek däl",
	},
	"tr": {
		"WindowNextApproval":     "Sonraki onayda parmak iziniz ya da yüzünüz",
		"WindowAgainUnderMinute": "Bir dakikadan kısa sürede yeniden parmak iziniz ya da yüzünüz",
		"WindowNoneNextMinute":   "Sonraki bir dakika boyunca parmak izi ya da yüz gerekmez",
		"WindowNoneMinutes":      "Sonraki {0} dakika boyunca parmak izi ya da yüz gerekmez",
	},
	"ur": {
		"WindowNextApproval":     "اگلی منظوری پر آپ کا فنگر پرنٹ یا چہرہ",
		"WindowAgainUnderMinute": "ایک منٹ سے کم میں دوبارہ آپ کا فنگر پرنٹ یا چہرہ",
		"WindowNoneNextMinute":   "اگلے ایک منٹ تک فنگر پرنٹ یا چہرہ نہیں",
		"WindowNoneMinutes":      "اگلے {0} منٹ تک فنگر پرنٹ یا چہرہ نہیں",
	},
	"vi": {
		"WindowNextApproval":     "Vân tay hoặc khuôn mặt của bạn ở lần phê duyệt tiếp theo",
		"WindowAgainUnderMinute": "Vân tay hoặc khuôn mặt của bạn lần nữa sau chưa đầy một phút",
		"WindowNoneNextMinute":   "Không cần vân tay hay khuôn mặt trong một phút tới",
		"WindowNoneMinutes":      "Không cần vân tay hay khuôn mặt trong {0} phút tới",
	},
	"zh": {
		"WindowNextApproval":     "下次核准時需要您的指紋或臉部",
		"WindowAgainUnderMinute": "不到一分鐘後再次需要您的指紋或臉部",
		"WindowNoneNextMinute":   "接下來一分鐘無需指紋或臉部",
		"WindowNoneMinutes":      "接下來 {0} 分鐘無需指紋或臉部",
	},
}

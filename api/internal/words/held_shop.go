package words

import "fmt"

// Why a step that sends a delivery address to a site asks, where that site isn't a shop the Card names (named: the Card
// names shops) or where the Card names none. As a held reason each starts with a capital and has no closing period, as
// EachCallAsks, and names the site, never a tool. A language with no line keeps EachCallAsks.
var (
	addressGoesNotNamed = map[*Words]string{
		&en: "This sends your delivery address to %s, which isn't on the Card, so check it before you approve it",
		&de: "Damit wird deine Lieferadresse an %s gesendet, das nicht auf der Card steht; prüfe es also, bevor du es genehmigst",
		&es: "Esto envía tu dirección de entrega a %s, que no está en la Card, así que compruébalo antes de aprobarlo",
		&fr: "Ceci envoie votre adresse de livraison à %s, qui n'est pas sur la Card, alors vérifiez-le avant de l'approuver",
		&it: "Questo invia il tuo indirizzo di consegna a %s, che non è sulla Card, quindi controllalo prima di approvarlo",
		&nl: "Dit stuurt je afleveradres naar %s, dat niet op de Card staat, dus controleer het voordat je het goedkeurt",
		&pl: "To wysyła Twój adres dostawy do %s, którego nie ma na Card, więc sprawdź to, zanim to zatwierdzisz",
		&pt: "Isto envia o seu endereço de entrega para %s, que não está na Card, por isso verifique-o antes de o aprovar",
	}
	addressGoesNotNamedVariant = map[Lang]string{
		"pt-BR": "Isso envia seu endereço de entrega para %s, que não está na Card, então confira antes de aprovar",
		"ar":    "يرسل هذا عنوان التسليم الخاص بك إلى %s، وهو غير موجود في الـ Card، لذا تحقق منه قبل أن توافق عليه",
		"az":    "Bu, çatdırılma ünvanınızı Card-da olmayan %s saytına göndərir, ona görə də təsdiqləməzdən əvvəl yoxlayın",
		"bg":    "Това изпраща адреса ви за доставка до %s, който не е в Card, затова го проверете, преди да одобрите",
		"bn":    "এটি আপনার ডেলিভারির ঠিকানা %s-এ পাঠায়, যা Card-এ নেই, তাই অনুমোদনের আগে এটি দেখে নিন",
		"ca":    "Això envia la teva adreça de lliurament a %s, que no és a la Card, així que comprova-ho abans d'aprovar-ho",
		"cs":    "Tímto se vaše doručovací adresa odešle na %s, který není na Card, proto to před schválením zkontrolujte",
		"dv":    "މިއިން ތިޔަބައިމީހާގެ ޑެލިވަރީ އެޑްރެސް ފޮނުވާނީ Card ގައި ނެތް %s އަށް، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން އެ ބައްލަވާ",
		"dz":    "འདི་གིས་ ཁྱེད་ཀྱི་སྐྱེལ་སྤྲོད་ཁ་བྱང་ Card ནང་མེད་པའི་ %s ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ བལྟ།",
		"el":    "Αυτό στέλνει τη διεύθυνση παράδοσής σας στο %s, που δεν είναι στην Card, οπότε ελέγξτε το πριν το εγκρίνετε",
		"et":    "See saadab sinu tarneaadressi saidile %s, mida Cardil pole, nii et kontrolli seda enne kinnitamist",
		"he":    "זה שולח את כתובת המשלוח שלך אל %s, שאינה ב-Card, לכן כדאי לבדוק לפני שמאשרים",
		"hi":    "यह आपका डिलीवरी पता %s पर भेजता है, जो Card पर नहीं है, इसलिए मंज़ूरी देने से पहले इसे जाँच लें",
		"hr":    "Ovime se vaša adresa dostave šalje na %s, koje nije na Card, zato to provjerite prije odobrenja",
		"hu":    "Ez elküldi a szállítási címedet ide: %s, amely nincs a Cardon, ezért jóváhagyás előtt nézd meg",
		"hy":    "Սա ուղարկում է ձեր առաքման հասցեն %s կայքին, որը Card-ում չէ, ուստի ստուգեք այն հաստատելուց առաջ",
		"id":    "Ini mengirim alamat pengiriman Anda ke %s, yang tidak ada di Card, jadi periksa dulu sebelum Anda menyetujuinya",
		"ja":    "これは配送先住所を、Cardにない%sに送信します。承認する前に確認してください",
		"ka":    "ეს თქვენს მიწოდების მისამართს აგზავნის %s-ზე, რომელიც Card-ზე არ არის, ამიტომ დამტკიცებამდე შეამოწმეთ",
		"km":    "សកម្មភាពនេះផ្ញើអាសយដ្ឋានដឹកជញ្ជូនរបស់អ្នកទៅ %s ដែលមិនមាននៅលើ Card ដូច្នេះសូមពិនិត្យវាមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 배송지 주소를 Card에 없는 %s(으)로 보내므로 승인하기 전에 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງທີ່ຢູ່ຈັດສົ່ງຂອງທ່ານໄປຫາ %s ເຊິ່ງບໍ່ມີຢູ່ໃນ Card ສະນັ້ນກວດເບິ່ງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia jūsų pristatymo adresą į %s, kurios nėra Card, todėl prieš patvirtindami tai patikrinkite",
		"lv":    "Tas nosūta tavu piegādes adresi uz %s, kas nav Card, tāpēc pirms apstiprināšanas to pārbaudi",
		"mk":    "Ова ја испраќа вашата адреса за испорака до %s, што не е на Card, затоа проверете ја пред да одобрите",
		"mn":    "Энэ нь таны хүргэлтийн хаягийг Card дээр байхгүй %s руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө шалгаарай",
		"ne":    "यसले तपाईंको डेलिभरी ठेगाना %s मा पठाउँछ, जुन Card मा छैन, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
		"ro":    "Aceasta trimite adresa dvs. de livrare către %s, care nu este pe Card, așa că verificați înainte să aprobați",
		"si":    "මෙය ඔබගේ බෙදාහැරීමේ ලිපිනය Card හි නැති %s වෙත යවයි, එබැවින් අනුමත කිරීමට පෙර එය පරීක්ෂා කරන්න",
		"sk":    "Týmto sa vaša doručovacia adresa odošle na %s, ktorý nie je na Card, preto to pred schválením skontrolujte",
		"sl":    "To pošlje vaš naslov za dostavo na %s, ki ga ni na Card, zato to preverite, preden odobrite",
		"sq":    "Kjo dërgon adresën tuaj të dorëzimit te %s, që nuk është në Card, ndaj kontrollojeni para se ta miratoni",
		"sr":    "Ovim se vaša adresa za dostavu šalje na %s, koje nije na Card, zato to proverite pre odobrenja",
		"ta":    "இது உங்கள் டெலிவரி முகவரியை Card இல் இல்லாத %s-க்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
		"tg":    "Ин суроғаи расонидани шуморо ба %s мефиристад, ки дар Card нест, пас пеш аз тасдиқ онро санҷед",
		"th":    "การนี้ส่งที่อยู่จัดส่งของคุณไปที่ %s ซึ่งไม่อยู่ใน Card จึงควรตรวจสอบก่อนอนุมัติ",
		"tk":    "Bu siziň eltip bermek salgyňyzy Card-da ýok %s saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
		"tr":    "Bu, teslimat adresinizi Card'da olmayan %s sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
		"ur":    "یہ آپ کا ڈیلیوری پتا %s پر بھیجتا ہے، جو Card پر نہیں ہے، اس لیے منظوری سے پہلے اسے جانچ لیں",
		"vi":    "Thao tác này gửi địa chỉ giao hàng của bạn đến %s, nơi không có trên Card, vì vậy hãy kiểm tra trước khi phê duyệt",
		"zh":    "這會將您的送貨地址傳送到不在 Card 上的 %s，請在核准前先確認",
	}
	addressGoesNoShop = map[*Words]string{
		&en: "This sends your delivery address to %s, so check it before you approve it",
		&de: "Damit wird deine Lieferadresse an %s gesendet; prüfe es also, bevor du es genehmigst",
		&es: "Esto envía tu dirección de entrega a %s, así que compruébalo antes de aprobarlo",
		&fr: "Ceci envoie votre adresse de livraison à %s, alors vérifiez-le avant de l'approuver",
		&it: "Questo invia il tuo indirizzo di consegna a %s, quindi controllalo prima di approvarlo",
		&nl: "Dit stuurt je afleveradres naar %s, dus controleer het voordat je het goedkeurt",
		&pl: "To wysyła Twój adres dostawy do %s, więc sprawdź to, zanim to zatwierdzisz",
		&pt: "Isto envia o seu endereço de entrega para %s, por isso verifique-o antes de o aprovar",
	}
	addressGoesNoShopVariant = map[Lang]string{
		"pt-BR": "Isso envia seu endereço de entrega para %s, então confira antes de aprovar",
		"ar":    "يرسل هذا عنوان التسليم الخاص بك إلى %s، لذا تحقق منه قبل أن توافق عليه",
		"az":    "Bu, çatdırılma ünvanınızı %s saytına göndərir, ona görə də təsdiqləməzdən əvvəl yoxlayın",
		"bg":    "Това изпраща адреса ви за доставка до %s, затова го проверете, преди да одобрите",
		"bn":    "এটি আপনার ডেলিভারির ঠিকানা %s-এ পাঠায়, তাই অনুমোদনের আগে এটি দেখে নিন",
		"ca":    "Això envia la teva adreça de lliurament a %s, així que comprova-ho abans d'aprovar-ho",
		"cs":    "Tímto se vaše doručovací adresa odešle na %s, proto to před schválením zkontrolujte",
		"dv":    "މިއިން ތިޔަބައިމީހާގެ ޑެލިވަރީ އެޑްރެސް ފޮނުވާނީ %s އަށް، އެހެންކަމުން ހުއްދަ ދިނުމުގެ ކުރިން އެ ބައްލަވާ",
		"dz":    "འདི་གིས་ ཁྱེད་ཀྱི་སྐྱེལ་སྤྲོད་ཁ་བྱང་ %s ལུ་གཏང་འོང་། དེ་འབདཝ་ལས་ ངོས་ལེན་མ་འབད་བའི་ཧེ་མ་ བལྟ།",
		"el":    "Αυτό στέλνει τη διεύθυνση παράδοσής σας στο %s, οπότε ελέγξτε το πριν το εγκρίνετε",
		"et":    "See saadab sinu tarneaadressi saidile %s, nii et kontrolli seda enne kinnitamist",
		"he":    "זה שולח את כתובת המשלוח שלך אל %s, לכן כדאי לבדוק לפני שמאשרים",
		"hi":    "यह आपका डिलीवरी पता %s पर भेजता है, इसलिए मंज़ूरी देने से पहले इसे जाँच लें",
		"hr":    "Ovime se vaša adresa dostave šalje na %s, zato to provjerite prije odobrenja",
		"hu":    "Ez elküldi a szállítási címedet ide: %s, ezért jóváhagyás előtt nézd meg",
		"hy":    "Սա ուղարկում է ձեր առաքման հասցեն %s կայքին, ուստի ստուգեք այն հաստատելուց առաջ",
		"id":    "Ini mengirim alamat pengiriman Anda ke %s, jadi periksa dulu sebelum Anda menyetujuinya",
		"ja":    "これは配送先住所を%sに送信します。承認する前に確認してください",
		"ka":    "ეს თქვენს მიწოდების მისამართს აგზავნის %s-ზე, ამიტომ დამტკიცებამდე შეამოწმეთ",
		"km":    "សកម្មភាពនេះផ្ញើអាសយដ្ឋានដឹកជញ្ជូនរបស់អ្នកទៅ %s ដូច្នេះសូមពិនិត្យវាមុនពេលអ្នកយល់ព្រម",
		"ko":    "이것은 배송지 주소를 %s(으)로 보내므로 승인하기 전에 확인하세요",
		"lo":    "ອັນນີ້ສົ່ງທີ່ຢູ່ຈັດສົ່ງຂອງທ່ານໄປຫາ %s ສະນັ້ນກວດເບິ່ງກ່ອນທ່ານອະນຸມັດ",
		"lt":    "Tai siunčia jūsų pristatymo adresą į %s, todėl prieš patvirtindami tai patikrinkite",
		"lv":    "Tas nosūta tavu piegādes adresi uz %s, tāpēc pirms apstiprināšanas to pārbaudi",
		"mk":    "Ова ја испраќа вашата адреса за испорака до %s, затоа проверете ја пред да одобрите",
		"mn":    "Энэ нь таны хүргэлтийн хаягийг %s руу илгээнэ, тиймээс зөвшөөрөхөөсөө өмнө шалгаарай",
		"ne":    "यसले तपाईंको डेलिभरी ठेगाना %s मा पठाउँछ, त्यसैले स्वीकृत गर्नुअघि जाँच्नुहोस्",
		"ro":    "Aceasta trimite adresa dvs. de livrare către %s, așa că verificați înainte să aprobați",
		"si":    "මෙය ඔබගේ බෙදාහැරීමේ ලිපිනය %s වෙත යවයි, එබැවින් අනුමත කිරීමට පෙර එය පරීක්ෂා කරන්න",
		"sk":    "Týmto sa vaša doručovacia adresa odošle na %s, preto to pred schválením skontrolujte",
		"sl":    "To pošlje vaš naslov za dostavo na %s, zato to preverite, preden odobrite",
		"sq":    "Kjo dërgon adresën tuaj të dorëzimit te %s, ndaj kontrollojeni para se ta miratoni",
		"sr":    "Ovim se vaša adresa za dostavu šalje na %s, zato to proverite pre odobrenja",
		"ta":    "இது உங்கள் டெலிவரி முகவரியை %s-க்கு அனுப்புகிறது, எனவே ஒப்புதல் அளிக்கும் முன் சரிபார்க்கவும்",
		"tg":    "Ин суроғаи расонидани шуморо ба %s мефиристад, пас пеш аз тасдиқ онро санҷед",
		"th":    "การนี้ส่งที่อยู่จัดส่งของคุณไปที่ %s จึงควรตรวจสอบก่อนอนุมัติ",
		"tk":    "Bu siziň eltip bermek salgyňyzy %s saýtyna iberýär, şonuň üçin tassyklamazdan öň barlaň",
		"tr":    "Bu, teslimat adresinizi %s sitesine gönderir, bu yüzden onaylamadan önce kontrol edin",
		"ur":    "یہ آپ کا ڈیلیوری پتا %s پر بھیجتا ہے، اس لیے منظوری سے پہلے اسے جانچ لیں",
		"vi":    "Thao tác này gửi địa chỉ giao hàng của bạn đến %s, vì vậy hãy kiểm tra trước khi phê duyệt",
		"zh":    "這會將您的送貨地址傳送到 %s，請在核准前先確認",
	}
)

// HeldAddressGoes is w's line for a step that sends the delivery address to host: named when the Card names shops and host
// isn't one of them, else the Card names none. "" when w has no line yet.
func (w *Words) HeldAddressGoes(host string, named bool) string {
	lines, variants := addressGoesNoShop, addressGoesNoShopVariant
	if named {
		lines, variants = addressGoesNotNamed, addressGoesNotNamedVariant
	}
	line := heldLine(lines, variants, w)
	if line == "" {
		return ""
	}
	return fmt.Sprintf(line, host)
}

// BuysOnlyAt is a purchase rule's line for its shops, by their hosts: one's line, or several's with the hosts joined as w
// joins a list. "" for none.
func (w *Words) BuysOnlyAt(shops []string) string {
	switch len(shops) {
	case 0:
		return ""
	case 1:
		return w.BuysOnlyAtOne(shops[0])
	}
	list := shops[0]
	for _, s := range shops[1:] {
		list += w.ListSep + s
	}
	return w.BuysOnlyAtSeveral(list)
}

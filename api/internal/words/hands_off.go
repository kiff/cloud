package words

import (
	"strings"
	"unicode"
)

// handsOff is the line for a taf that gets another's result when it's done: which one, and that it acts by its own Card, since
// being handed work gives it no right it hadn't.
var handsOff = map[*Words]string{
	&en: "When it's done, it hands its result to \"{taf}\", which acts under its own Card.",
	&de: "Wenn er fertig ist, übergibt er sein Ergebnis an „{taf}“, der mit seiner eigenen Card handelt.",
	&es: "Cuando termine, entrega su resultado a «{taf}», que actúa con su propia Card.",
	&fr: "Une fois terminé, il transmet son résultat à « {taf} », qui agit sous sa propre Card.",
	&it: "Quando ha finito, passa il suo risultato a «{taf}», che agisce con la propria Card.",
	&nl: "Als het klaar is, geeft het zijn resultaat door aan \"{taf}\", dat met een eigen Card handelt.",
	&pl: "Po zakończeniu przekazuje swój wynik do „{taf}”, który działa na podstawie własnej Card.",
	&pt: "Quando terminar, entrega o seu resultado a «{taf}», que age com o seu próprio Card.",
}

var handsOffVariant = map[Lang]string{
	"pt-BR": "Quando terminar, entrega o resultado a \"{taf}\", que age com o próprio Card.",
	"ar":    "عند انتهائه، يسلّم نتيجته إلى \"{taf}\"، الذي يعمل وفق Card خاصة به.",
	"az":    "Bitirdikdə nəticəsini \"{taf}\" tafına ötürür; o da öz Card-ı ilə işləyir.",
	"bg":    "Когато приключи, предава резултата си на „{taf}“, който действа по собствената си Card.",
	"bn":    "কাজ শেষ হলে এটি এর ফলাফল \"{taf}\"-কে দেয়, যা নিজের Card অনুযায়ী কাজ করে।",
	"ca":    "Quan acaba, passa el seu resultat a «{taf}», que actua amb la seva pròpia Card.",
	"cs":    "Až skončí, předá svůj výsledek tafu „{taf}“, který jedná podle vlastní Card.",
	"dv":    "ނިމުމުން، ނަތީޖާ \"{taf}\" އަށް ހަވާލުކުރެއެވެ. އެ މަސައްކަތްކުރަނީ އޭގެ އަމިއްލަ Card ގެ ދަށުންނެވެ.",
	"el":    "Όταν τελειώσει, παραδίδει το αποτέλεσμά του στο «{taf}», που ενεργεί με τη δική του Card.",
	"et":    "Kui see on valmis, annab see oma tulemuse tafile „{taf}”, mis tegutseb oma Cardi alusel.",
	"he":    "בסיום, הוא מעביר את התוצאה שלו אל \"{taf}\", שפועל לפי ה-Card שלו.",
	"hi":    "काम पूरा होने पर यह अपना नतीजा \"{taf}\" को देता है, जो अपने खुद के Card के तहत काम करता है।",
	"hr":    "Kad završi, predaje svoj rezultat tafu „{taf}“, koji djeluje prema vlastitom Cardu.",
	"hu":    "Amikor végez, átadja az eredményét a(z) „{taf}” tafnak, amely a saját Cardja szerint jár el.",
	"hy":    "Ավարտելուց հետո իր արդյունքը հանձնում է «{taf}»-ին, որը գործում է իր սեփական Card-ով։",
	"id":    "Setelah selesai, taf ini menyerahkan hasilnya ke \"{taf}\", yang bertindak dengan Card miliknya sendiri.",
	"ja":    "完了すると、結果を「{taf}」に渡します。渡された側は自身のCardに従って動作します。",
	"ka":    "დასრულებისას თავის შედეგს გადასცემს „{taf}“-ს, რომელიც საკუთარი Card-ით მოქმედებს.",
	"km":    "ពេលរួចរាល់ វាប្រគល់លទ្ធផលរបស់វាទៅ \"{taf}\" ដែលធ្វើការតាម Card ផ្ទាល់ខ្លួនរបស់វា។",
	"ko":    "완료되면 결과를 \"{taf}\"에 넘기고, 넘겨받은 taf는 자체 Card에 따라 동작합니다.",
	"lo":    "ເມື່ອສຳເລັດແລ້ວ ມັນສົ່ງຜົນໄດ້ຮັບຂອງມັນໃຫ້ \"{taf}\" ເຊິ່ງເຮັດວຽກຕາມ Card ຂອງຕົນເອງ.",
	"lt":    "Baigęs jis perduoda savo rezultatą taf „{taf}“, kuris veikia pagal savo Card.",
	"lv":    "Kad darbs ir paveikts, tas nodod savu rezultātu taf „{taf}”, kas darbojas pēc sava Card.",
	"mk":    "Кога ќе заврши, го предава својот резултат на „{taf}“, кој работи според сопствената Card.",
	"mn":    "Дууссаны дараа үр дүнгээ \"{taf}\"-д өгөх ба тэр нь өөрийн Card-ын дагуу ажиллана.",
	"ne":    "सकिएपछि यसले आफ्नो नतिजा \"{taf}\" लाई दिन्छ, जसले आफ्नै Card अनुसार काम गर्छ।",
	"ro":    "Când termină, își predă rezultatul către „{taf}”, care acționează pe baza propriului Card.",
	"si":    "අවසන් වූ විට, එය තම ප්‍රතිඵලය \"{taf}\" වෙත භාර දෙයි; එය ක්‍රියා කරන්නේ තමන්ගේම Card යටතේය.",
	"sk":    "Keď skončí, odovzdá svoj výsledok tafu „{taf}“, ktorý koná podľa vlastnej Card.",
	"sl":    "Ko konča, preda svoj rezultat tafu „{taf}“, ki deluje po svojem Card.",
	"sq":    "Kur mbaron, ia dorëzon rezultatin e vet \"{taf}\", që vepron sipas Card-it të vet.",
	"sr":    "Kada završi, predaje svoj rezultat tafu „{taf}“, koji radi po sopstvenoj Card.",
	"ta":    "முடிந்ததும், தன் முடிவை \"{taf}\"-க்கு ஒப்படைக்கிறது; அது தன் சொந்த Card-ன் கீழ் செயல்படுகிறது.",
	"tg":    "Пас аз анҷом натиҷаи худро ба «{taf}» месупорад, ки мувофиқи Card-и худ амал мекунад.",
	"th":    "เมื่อเสร็จแล้ว taf นี้จะส่งผลลัพธ์ให้ \"{taf}\" ซึ่งทำงานภายใต้ Card ของตนเอง",
	"tk":    "Gutaranda netijesini \"{taf}\" tafyna berýär; ol öz Card-y bilen işleýär.",
	"tr":    "İşi bitince sonucunu \"{taf}\" taf'ına verir; o da kendi Card'ı ile çalışır.",
	"ur":    "مکمل ہونے پر یہ اپنا نتیجہ \"{taf}\" کو دیتا ہے، جو اپنے Card کے تحت کام کرتا ہے۔",
	"vi":    "Khi xong, taf này chuyển kết quả cho \"{taf}\", taf đó hành động theo Card riêng của mình.",
	"zh":    "完成後，它會將結果交給「{taf}」，由其依自己的 Card 行事。",
}

// quotes are the marks a language writes a name between. An apostrophe isn't one: names have them.
const quotes = "\"“”„‟«»「」『』〝〞〟＂"

// HandsOff is w's line for handing the result to taf, or "" where w has no words for it, or the name has nothing to read. The
// name stands between marks, and somebody chose it: with marks of its own it would close them and go on as KIFF's sentence,
// so it's written without any.
func (w *Words) HandsOff(taf string) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if strings.ContainsRune(quotes, r) {
			return -1
		}
		return r
	}, taf)), " ")
	line := heldLine(handsOff, handsOffVariant, w)
	if line == "" || !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		return ""
	}
	return strings.Replace(line, "{taf}", name, 1)
}

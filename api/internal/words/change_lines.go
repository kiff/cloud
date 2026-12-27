package words

// changeWords are what a change's card says of what its yes takes away and of what it leaves alone, in one language. Each stands
// beside a tool's, a limit's or an app's own words with the language's LabelSep between, so none bends to what it names.
type changeWords struct{ noLonger, asBefore, everythingElse string }

var changeLines = map[Lang]changeWords{
	EN:      {"No longer", "as before", "Everything else"},
	DE:      {"Nicht mehr", "wie bisher", "Alles andere"},
	FR:      {"Retiré", "comme avant", "Tout le reste"},
	ES:      {"Ya no", "como antes", "Todo lo demás"},
	IT:      {"Non più", "come prima", "Tutto il resto"},
	PT:      {"Já não", "como antes", "Todo o resto"},
	"pt-BR": {"Não mais", "como antes", "Todo o resto"},
	NL:      {"Niet meer", "zoals voorheen", "Al het andere"},
	PL:      {"Już nie", "bez zmian", "Wszystko inne"},
	"ar":    {"أُزيل", "كما كان", "كل ما عدا ذلك"},
	"he":    {"הוסר", "כמו קודם", "כל השאר"},
	"ur":    {"ہٹا دیا گیا", "پہلے کی طرح", "باقی سب"},
	"az":    {"Artıq yoxdur", "əvvəlki kimi", "Qalan hər şey"},
	"bn":    {"আর থাকছে না", "আগের মতোই", "বাকি সব"},
	"hi":    {"अब नहीं", "पहले जैसा", "बाकी सब"},
	"hy":    {"Այլևս չկա", "ինչպես նախկինում", "Մնացած ամեն ինչ"},
	"id":    {"Tidak lagi", "seperti sebelumnya", "Selebihnya"},
	"ja":    {"なくなるもの", "変更なし", "その他すべて"},
	"ka":    {"აღარ", "როგორც ადრე", "დანარჩენი ყველაფერი"},
	"km":    {"លែងមាន", "ដូចមុន", "អ្វីៗផ្សេងទៀត"},
	"ko":    {"더 이상 없음", "이전과 같음", "그 밖의 모든 항목"},
	"lo":    {"ບໍ່ມີອີກ", "ຄືເກົ່າ", "ອື່ນໆທັງໝົດ"},
	"mk":    {"Веќе не", "како досега", "Сѐ друго"},
	"mn":    {"Цаашид байхгүй", "өмнөх шигээ", "Бусад бүгд"},
	"ne":    {"अब छैन", "पहिलेजस्तै", "बाँकी सबै"},
	"sq":    {"Jo më", "si më parë", "Gjithçka tjetër"},
	"sr":    {"Više ne", "kao do sada", "Sve ostalo"},
	"th":    {"ไม่มีอีกต่อไป", "เหมือนเดิม", "อย่างอื่นทั้งหมด"},
	"tk":    {"Indi ýok", "öňküsi ýaly", "Galan hemme zat"},
	"tr":    {"Artık yok", "eskisi gibi", "Geri kalan her şey"},
	"vi":    {"Không còn", "như trước", "Mọi thứ khác"},
	"zh":    {"不再包含", "維持不變", "其他所有項目"},
	"dv":    {"އިތުރަށް ނެތް", "ކުރިން ހުރި ގޮތަށް", "އެހެން ހުރިހާ އެއްޗެއް"},
	"si":    {"තවදුරටත් නැත", "පෙර පරිදිම", "අනෙක් සියල්ල"},
	"dz":    {"ད་ལས་ཕར་མེད", "ཧེ་མ་བཞིན", "གཞན་ཆ་མཉམ"},
	"ta":    {"இனி இல்லை", "முன்பு போலவே", "மற்ற அனைத்தும்"},
	"tg":    {"Дигар нест", "мисли пештара", "Ҳамаи дигар"},
	"bg":    {"Вече не", "както досега", "Всичко останало"},
	"ca":    {"Ja no", "com abans", "Tota la resta"},
	"cs":    {"Už ne", "beze změny", "Vše ostatní"},
	"el":    {"Όχι πια", "όπως πριν", "Όλα τα υπόλοιπα"},
	"et":    {"Enam mitte", "nagu varem", "Kõik muu"},
	"hr":    {"Više ne", "kao dosad", "Sve ostalo"},
	"hu":    {"Már nem", "mint eddig", "Minden más"},
	"lt":    {"Nebėra", "kaip anksčiau", "Visa kita"},
	"lv":    {"Vairs ne", "kā līdz šim", "Viss pārējais"},
	"ro":    {"Nu mai", "ca până acum", "Tot restul"},
	"sk":    {"Už nie", "bez zmeny", "Všetko ostatné"},
	"sl":    {"Ne več", "kot doslej", "Vse drugo"},
}

func (w *Words) change() changeWords {
	if c, ok := changeLines[w.lang]; ok {
		return c
	}
	if c, ok := changeLines[variantBase[w.lang]]; ok {
		return c
	}
	return changeLines[EN]
}

// NoLonger is w's line for what a yes takes away: a tool or a limit, by its own words.
func (w *Words) NoLonger(what string) string { return w.change().noLonger + w.LabelSep + what }

// AsBefore is w's line for what a yes leaves alone: apps or tools, by name.
func (w *Words) AsBefore(what string) string { return what + w.LabelSep + w.change().asBefore }

// RestAsBefore is AsBefore for everything no other line is about.
func (w *Words) RestAsBefore() string { return w.AsBefore(w.change().everythingElse) }

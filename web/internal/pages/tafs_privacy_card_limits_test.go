package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tafs Privacy's Google item says what happens past a Card's limits as the Card says it: a call over
// a limit waits for the owner's approval or is refused, since a Card can refuse past a figure or a
// day's total (on_exceed refuse), and never promises an approval a refused call doesn't get. Both
// of the item's versions say it, in every language.
var cardLimitsRefused = map[string]string{
	"":     "waits for your approval or is refused, as the Card says",
	"ar":   "ينتظر موافقتك أو يُرفض، كما تنص Card",
	"az":   "təsdiqinizi gözləyir və ya rədd edilir, Card-da yazıldığı kimi",
	"bg":   "изчаква вашето одобрение или бива отказано, както е посочено в Card",
	"bn":   "Card যেমন বলে সেই অনুযায়ী আপনার অনুমোদনের অপেক্ষায় থাকে বা প্রত্যাখ্যাত হয়",
	"ca":   "espera la vostra aprovació o es rebutja, segons el que digui el Card",
	"cs":   "čeká na vaše schválení, nebo je odmítnuto, jak stanoví Card",
	"de":   "wartet auf deine Genehmigung oder wird abgelehnt, wie die Card es festlegt",
	"dv":   "Card ގައި ބުނާ ގޮތަށް ތިބާގެ ރުހުމަށް ތިބެއެވެ ނުވަތަ ރައްދުކުރެވެއެވެ",
	"dz":   "Card གིས་སྟོན་དོ་བཟུམ་ ཁྱོད་ཀྱི་ཆ་འཇོག་ལུ་སྒུགཔ་ཨིན་ ཡང་ན་ བཀག་ཆ་འབདཝ་ཨིན།",
	"el":   "περιμένει την έγκρισή σας ή απορρίπτεται, όπως ορίζει η Card",
	"es":   "espera tu aprobación o se rechaza, según diga la Card",
	"et":   "ootab teie kinnitust või lükatakse tagasi, nagu Card ütleb",
	"fr":   "attend votre approbation ou est refusé, selon ce que dit la Card",
	"he":   "ממתין לאישור שלך או נדחה, כפי שהכרטיס קובע",
	"hi":   "Card के अनुसार आपकी मंज़ूरी का इंतज़ार करता है या अस्वीकार कर दिया जाता है",
	"hr":   "čeka vaše odobrenje ili se odbija, kako Card određuje",
	"hu":   "az Ön jóváhagyására vár, vagy elutasításra kerül, ahogy a Card előírja",
	"hy":   "սպասում է ձեր հաստատմանը կամ մերժվում է, ինչպես սահմանում է Card-ը",
	"id":   "menunggu persetujuan Anda atau ditolak, sesuai ketentuan Card",
	"it":   "aspetta la tua approvazione o viene rifiutato, come dice la Card",
	"ja":   "Cardの定めに従い、あなたの承認を待つか、拒否されます",
	"ka":   "ელოდება თქვენს დამტკიცებას ან უარიყოფა, როგორც Card ადგენს",
	"km":   "រង់ចាំការអនុម័តរបស់អ្នក ឬត្រូវបានបដិសេធ តាមអ្វីដែល Card កំណត់",
	"ko":   "Card에 정한 대로 이용자의 승인을 기다리거나 거부됩니다",
	"lo":   "ລໍຖ້າການອະນຸມັດຂອງທ່ານ ຫຼື ຖືກປະຕິເສດ ຕາມທີ່ Card ກຳນົດ",
	"lt":   "laukia jūsų patvirtinimo arba yra atmetama, kaip nurodo Card",
	"lv":   "gaida jūsu apstiprinājumu vai tiek noraidīts, kā nosaka Card",
	"mk":   "чека на вашето одобрение или се одбива, како што одредува Card-от",
	"mn":   "Card-д заасны дагуу таны зөвшөөрлийг хүлээх эсвэл татгалзагдана",
	"ne":   "Card ले भनेअनुसार तपाईंको स्वीकृति पर्खन्छ वा अस्वीकार गरिन्छ",
	"nl":   "wacht op je goedkeuring of wordt geweigerd, zoals de Card zegt",
	"pl":   "czeka na Twoje zatwierdzenie albo jest odrzucane, tak jak stanowi Card",
	"pt":   "espera pela sua aprovação ou é recusado, conforme o Card indica",
	"ptbr": "aguarda a sua aprovação ou é recusado, conforme o Card indica",
	"ro":   "așteaptă aprobarea dumneavoastră sau este refuzat, așa cum prevede Cardul",
	"si":   "Card එකේ සඳහන් පරිදි ඔබේ අනුමැතිය සඳහා රැඳී සිටී හෝ ප්‍රතික්ෂේප කෙරේ",
	"sk":   "čaká na vaše schválenie alebo je zamietnuté, ako určuje Card",
	"sl":   "čaka na vašo odobritev ali je zavrnjeno, kot določa Card",
	"sq":   "pret miratimin tuaj ose refuzohet, siç e cakton Card-i",
	"sr":   "čeka vaše odobrenje ili se odbija, kako Card određuje",
	"ta":   "Card கூறுவதுபோல், உங்கள் ஒப்புதலுக்காகக் காத்திருக்கும் அல்லது மறுக்கப்படும்",
	"tg":   "мувофиқи Card интизори тасдиқи шумо мемонад ё рад карда мешавад",
	"th":   "รอการอนุมัติของคุณหรือถูกปฏิเสธ ตามที่ Card กำหนด",
	"tk":   "Card-da aýdylyşy ýaly, siziň tassyklamaňyza garaşýar ýa-da ret edilýär",
	"tr":   "Card'da belirtildiği gibi onayınızı bekler veya reddedilir",
	"ur":   "Card کے مطابق آپ کی منظوری کا انتظار کرتا ہے یا مسترد کر دیا جاتا ہے",
	"vi":   "đều chờ sự phê duyệt của bạn hoặc bị từ chối, theo quy định của Card",
	"zh":   "都依 Card 所定，等候您的核准或遭拒絕",
}

func TestTafsPrivacyCardLimitsWaitOrAreRefused(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cardLimitsRefused) {
		t.Fatalf("%d tafs privacy pages, %d languages in the test", len(files), len(cardLimitsRefused))
	}
	for _, f := range files {
		lang := strings.TrimSuffix(strings.TrimSuffix(f, "tafs_privacy.templ"), "_")
		want, ok := cardLimitsRefused[lang]
		if !ok {
			t.Errorf("%s: no line for %q", f, lang)
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), want); n != 2 {
			t.Errorf("%s: %q appears %d times, want 2 (both versions of the Google item)", f, want, n)
		}
	}
	en, err := os.ReadFile("tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(en), "waits for your approval.") {
		t.Error("tafs_privacy.templ: a limit still only \"waits for your approval.\", which a refused call never gets")
	}
}

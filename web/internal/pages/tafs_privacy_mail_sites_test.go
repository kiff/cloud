package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tafs Privacy no longer names mail or health among the sites tafs treats apart, in every
// language: tafs recognises neither, so Coach reads the page in front on one and a taf may take
// its picture. Two sentences named them: the page-in-front exception for a message to Coach, and
// the list tafs recognises sites by. Each row holds, for both sentences, the words with mail and
// the later words with health only; both must be gone (the owner's list replaced them).
var privacyNoMailSites = map[string][4]string{
	"":     {"bank, payment, mail or health site", "bank, payment or health site", "payment, mail, health and government", "payment, health and government"},
	"ar":   {"أو الدفع أو البريد أو الصحة", "أو الدفع أو الصحة", "والمدفوعات والبريد والصحة", "والمدفوعات والصحة"},
	"az":   {"ödəniş, poçt və ya sağlamlıq", "ödəniş və ya sağlamlıq", "ödəniş, poçt, səhiyyə", "ödəniş, səhiyyə"},
	"bg":   {"плащания, поща или здраве", "плащания или здраве", "плащания, поща, здравеопазване", "плащания, здравеопазване"},
	"bn":   {"পেমেন্ট, মেইল বা স্বাস্থ্য", "পেমেন্ট বা স্বাস্থ্য", "পেমেন্ট, মেইল, স্বাস্থ্য", "পেমেন্ট, স্বাস্থ্য"},
	"ca":   {"pagaments, correu o salut", "pagaments o salut", "pagaments, correu, salut", "pagaments, salut"},
	"cs":   {"plateb, pošty nebo zdraví", "plateb nebo zdraví", "plateb, pošty, zdravotnictví", "plateb, zdravotnictví"},
	"de":   {"Bank-, Zahlungs-, Mail- oder Gesundheitsseite", "Bank-, Zahlungs- oder Gesundheitsseite", "Zahlungen, E-Mail, Gesundheit", "Zahlungen, Gesundheit"},
	"dv":   {"ފައިސާ ދެއްކުމުގެ، މެއިލް ނުވަތަ ސިއްހީ", "ފައިސާ ދެއްކުމުގެ ނުވަތަ ސިއްހީ", "ޕޭމަންޓް، މެއިލް، ސިއްޙީ", "ޕޭމަންޓް، ސިއްޙީ"},
	"dz":   {"དངུལ་སྤྲོད་ གློག་འཕྲིན་ ཡང་ན་ འཕྲོད་བསྟེན", "དངུལ་སྤྲོད་ ཡང་ན་ འཕྲོད་བསྟེན", "དངུལ་སྤྲོད་ གློག་འཕྲིན་ འཕྲོད་བསྟེན་ དེ་ལས་", "དངུལ་སྤྲོད་ འཕྲོད་བསྟེན་ དེ་ལས་"},
	"el":   {"πληρωμών, αλληλογραφίας ή υγείας", "πληρωμών ή υγείας", "πληρωμών, αλληλογραφίας, υγείας", "πληρωμών, υγείας"},
	"es":   {"pagos, correo o salud", "pagos o salud", "pagos, correo, salud", "pagos, salud"},
	"et":   {"maksete, posti või tervise", "maksete või tervise", "maksete, posti, tervise", "maksete, tervise"},
	"fr":   {"de paiement, de messagerie ou de santé", "de paiement ou de santé", "de paiement, de messagerie, de santé", "de paiement, de santé"},
	"he":   {"תשלומים, דואר או בריאות", "תשלומים או בריאות", "תשלומים, דואר, בריאות", "תשלומים, בריאות"},
	"hi":   {"भुगतान, मेल या स्वास्थ्य", "भुगतान या स्वास्थ्य", "भुगतान, मेल, स्वास्थ्य", "भुगतान, स्वास्थ्य"},
	"hr":   {"plaćanja, pošte ili zdravlja", "plaćanja ili zdravlja", "plaćanja, pošte, zdravstva", "plaćanja, zdravstva"},
	"hu":   {"fizetési, levelezési vagy egészségügyi", "fizetési vagy egészségügyi", "fizetések, levelezés, egészségügy", "fizetések, egészségügy"},
	"hy":   {"վճարման, փոստի կամ առողջության", "վճարման կամ առողջության", "վճարումների, փոստի, առողջության", "վճարումների, առողջության"},
	"id":   {"pembayaran, email, atau kesehatan", "pembayaran, atau kesehatan", "pembayaran, email, kesehatan", "pembayaran, kesehatan"},
	"it":   {"pagamenti, posta o salute", "pagamenti o salute", "pagamenti, posta, salute", "pagamenti, salute"},
	"ja":   {"決済、メール、健康のサイト", "決済、健康のサイト", "決済、メール、健康、行政", "決済、健康、行政"},
	"ka":   {"გადახდის, ფოსტის ან ჯანმრთელობის", "გადახდის ან ჯანმრთელობის", "გადახდების, ფოსტის, ჯანდაცვისა", "გადახდების, ჯანდაცვისა"},
	"km":   {"ការទូទាត់ សំបុត្រ ឬសុខភាព", "ការទូទាត់ ឬសុខភាព", "ការទូទាត់ សំបុត្រ សុខភាព", "ការទូទាត់ សុខភាព"},
	"ko":   {"결제, 메일, 건강 사이트", "결제, 건강 사이트", "결제, 메일, 건강, 정부", "결제, 건강, 정부"},
	"lo":   {"ການຈ່າຍເງິນ, ອີເມວ ຫຼື ສຸຂະພາບ", "ການຈ່າຍເງິນ ຫຼື ສຸຂະພາບ", "ການຊຳລະເງິນ, ອີເມວ, ສຸຂະພາບ", "ການຊຳລະເງິນ, ສຸຂະພາບ"},
	"lt":   {"mokėjimų, pašto ar sveikatos", "mokėjimų ar sveikatos", "mokėjimų, pašto, sveikatos", "mokėjimų, sveikatos"},
	"lv":   {"maksājumu, pasta vai veselības", "maksājumu vai veselības", "maksājumu, pasta, veselības", "maksājumu, veselības"},
	"mk":   {"плаќања, пошта или здравје", "плаќања или здравје", "плаќања, пошта, здравство", "плаќања, здравство"},
	"mn":   {"төлбөр, шуудан эсвэл эрүүл", "төлбөр эсвэл эрүүл", "төлбөр, шуудан, эрүүл мэнд", "төлбөр, эрүүл мэнд"},
	"ne":   {"भुक्तानी, मेल वा स्वास्थ्य", "भुक्तानी वा स्वास्थ्य", "भुक्तानी, मेल, स्वास्थ्य", "भुक्तानी, स्वास्थ्य"},
	"nl":   {"bank-, betaal-, mail- of gezondheidssite", "bank-, betaal- of gezondheidssite", "betalingen, mail, gezondheid", "betalingen, gezondheid"},
	"pl":   {"płatności, poczty lub zdrowia", "płatności lub zdrowia", "płatności, poczty, zdrowia", "płatności, zdrowia"},
	"pt":   {"pagamentos, correio ou saúde", "pagamentos ou saúde", "pagamentos, correio, saúde", "pagamentos, saúde"},
	"ptbr": {"pagamento, e-mail ou saúde", "pagamento ou saúde", "pagamentos, e-mail, saúde", "pagamentos, saúde"},
	"ro":   {"plăți, e-mail sau sănătate", "plăți sau sănătate", "plăților, poștei electronice, sănătății", "plăților, sănătății"},
	"si":   {"ගෙවීම්, තැපැල් හෝ සෞඛ්‍ය", "ගෙවීම් හෝ සෞඛ්‍ය", "ගෙවීම්, තැපැල්, සෞඛ්‍ය", "ගෙවීම්, සෞඛ්‍ය"},
	"sk":   {"platieb, pošty alebo zdravia", "platieb alebo zdravia", "platieb, pošty, zdravotníctva", "platieb, zdravotníctva"},
	"sl":   {"plačil, pošte ali zdravja", "plačil ali zdravja", "plačil, pošte, zdravstva", "plačil, zdravstva"},
	"sq":   {"pagesash, poste ose shëndeti", "pagesash ose shëndeti", "pagesave, postës, shëndetësisë", "pagesave, shëndetësisë"},
	"sr":   {"plaćanja, pošte ili zdravlja", "plaćanja ili zdravlja", "plaćanja, pošte, zdravstva", "plaćanja, zdravstva"},
	"ta":   {"பணம் செலுத்துதல், அஞ்சல் அல்லது சுகாதாரத்", "பணம் செலுத்துதல் அல்லது சுகாதாரத்", "பணம் செலுத்துதல், அஞ்சல், சுகாதாரம்", "பணம் செலுத்துதல், சுகாதாரம்"},
	"tg":   {"пардохт, почта ё тандурустӣ", "пардохт ё тандурустӣ", "пардохт, почта, тандурустӣ", "пардохт, тандурустӣ"},
	"th":   {"การชำระเงิน อีเมล หรือสุขภาพ", "การชำระเงิน หรือสุขภาพ", "การชำระเงิน อีเมล สุขภาพ", "การชำระเงิน สุขภาพ"},
	"tk":   {"töleg, poçta ýa-da saglyk", "töleg ýa-da saglyk", "töleg, poçta, saglyk", "töleg, saglyk"},
	"tr":   {"ödeme, e-posta veya sağlık", "ödeme veya sağlık", "ödeme, e-posta, sağlık", "ödeme, sağlık"},
	"ur":   {"ادائیگی، میل یا صحت", "ادائیگی یا صحت", "ادائیگیوں، میل، صحت", "ادائیگیوں، صحت"},
	"vi":   {"thanh toán, thư hoặc sức khỏe", "thanh toán hoặc sức khỏe", "thanh toán, thư, y tế", "thanh toán, y tế"},
	"zh":   {"付款、郵件或健康網站", "付款或健康網站", "密碼管理工具、付款、郵件、健康和政府", "密碼管理工具、付款、健康和政府"},
}

func TestTafsPrivacyNamesNoMailSites(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(privacyNoMailSites) {
		t.Fatalf("%d tafs privacy pages, %d languages in the test", len(files), len(privacyNoMailSites))
	}
	for _, f := range files {
		lang := strings.TrimSuffix(strings.TrimSuffix(f, "tafs_privacy.templ"), "_")
		row, ok := privacyNoMailSites[lang]
		if !ok {
			t.Errorf("%s: no row for %q", f, lang)
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		page := string(b)
		for i := 0; i < 4; i += 2 {
			if strings.Contains(page, row[i]) {
				t.Errorf("%s: still names mail sites: %q", f, row[i])
			}
			if strings.Contains(page, row[i+1]) {
				t.Errorf("%s: still names health sites: %q", f, row[i+1])
			}
		}
	}
}

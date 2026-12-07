package pages

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// exportAppWords is, for every language the tafs app ships, the app's own
// Account screen title (settings.title) and its export row (export.row), as
// tafs's app/strings/<lang>/settings.json and export.json hold them. The legal
// pages tell a person where to export their chats, so they name the path with
// the app's words. Copied from tafs main; when the app renames either, change
// it here and on the pages. pt-BR has no settings.title of its own and reads
// pt's. Keyed by the pages' file prefix (ptbr, sr, zh).
var exportAppWords = map[string]struct{ account, export string }{
	"ar":   {"الحساب", "تصدير محادثاتي"},                      // ar
	"az":   {"Hesab", "Söhbətlərimi ixrac et"},                // az
	"bg":   {"Акаунт", "Експортиране на моите чатове"},        // bg
	"bn":   {"অ্যাকাউন্ট", "আমার চ্যাট এক্সপোর্ট করুন"},       // bn
	"ca":   {"Compte", "Exporta els meus xats"},               // ca
	"cs":   {"Účet", "Exportovat mé chaty"},                   // cs
	"de":   {"Konto", "Meine Chats exportieren"},              // de
	"el":   {"Λογαριασμός", "Εξαγωγή των συνομιλιών μου"},     // el
	"en":   {"Account", "Export my chats"},                    // en
	"es":   {"Cuenta", "Exportar mis chats"},                  // es
	"et":   {"Konto", "Ekspordi minu vestlused"},              // et
	"fr":   {"Compte", "Exporter mes chats"},                  // fr
	"he":   {"חשבון", "ייצוא השיחות שלי"},                     // he
	"hi":   {"खाता", "मेरी चैट निर्यात करें"},                 // hi
	"hr":   {"Račun", "Izvezi moje razgovore"},                // hr
	"hu":   {"Fiók", "Csevegéseim exportálása"},               // hu
	"hy":   {"Հաշիվ", "Արտահանել իմ զրույցները"},              // hy
	"id":   {"Akun", "Ekspor obrolan saya"},                   // id
	"it":   {"Account", "Esporta le mie chat"},                // it
	"ja":   {"アカウント", "チャットをエクスポート"},                          // ja
	"ka":   {"ანგარიში", "ჩემი ჩატების ექსპორტი"},             // ka
	"km":   {"គណនី", "នាំចេញការសន្ទនារបស់ខ្ញុំ"},              // km
	"ko":   {"계정", "내 채팅 내보내기"},                               // ko
	"lo":   {"ບັນຊີ", "ສົ່ງອອກການສົນທະນາຂອງຂ້ອຍ"},             // lo
	"lt":   {"Paskyra", "Eksportuoti mano pokalbius"},         // lt
	"lv":   {"Konts", "Eksportēt manas sarunas"},              // lv
	"mk":   {"Сметка", "Извези ги моите разговори"},           // mk
	"mn":   {"Бүртгэл", "Миний чатыг экспортлох"},             // mn
	"ne":   {"खाता", "मेरा च्याट निर्यात गर्नुहोस्"},          // ne
	"nl":   {"Account", "Mijn chats exporteren"},              // nl
	"pl":   {"Konto", "Eksportuj moje czaty"},                 // pl
	"pt":   {"Conta", "Exportar os meus chats"},               // pt
	"ptbr": {"Conta", "Exportar meus chats"},                  // pt-BR
	"ro":   {"Cont", "Exportați conversațiile mele"},          // ro
	"sk":   {"Účet", "Exportovať moje chaty"},                 // sk
	"sl":   {"Račun", "Izvozi moje klepete"},                  // sl
	"sq":   {"Llogaria", "Eksportoni bisedat e mia"},          // sq
	"sr":   {"Nalog", "Izvezi moje razgovore"},                // sr-Latn
	"th":   {"บัญชี", "ส่งออกแชตของฉัน"},                      // th
	"tk":   {"Hasap", "Söhbetdeşliklerimi eksport etmek"},     // tk
	"tr":   {"Hesap", "Sohbetlerimi dışa aktar"},              // tr
	"ur":   {"اکاؤنٹ", "میری چیٹس ایکسپورٹ کریں"},             // ur
	"vi":   {"Tài khoản", "Xuất các cuộc trò chuyện của tôi"}, // vi
	"zh":   {"帳號", "匯出我的對話"},                                  // zh-Hant
}

var (
	exportTag   = regexp.MustCompile(`<[^>]+>`)
	exportSpace = regexp.MustCompile(`\s+`)
)

// exportPageText is a page's text as a reader sees it: every file of the page
// (the Terms of a few languages continue in <lang>_terms_more.templ), with
// markup and entities resolved and runs of white space made one space. For
// tafs_privacy it adds the sentence data_export.go puts in the page.
func exportPageText(t *testing.T, prefix, page string) string {
	t.Helper()
	name := page
	if prefix != "en" {
		name = prefix + "_" + page
	}
	files, err := filepath.Glob(name + "*.templ")
	if err != nil || len(files) == 0 {
		t.Fatalf("%s: no page files for %s", prefix, name)
	}
	var b strings.Builder
	for _, f := range files {
		if rest := strings.TrimPrefix(f, name); rest != ".templ" && rest != "_more.templ" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(src)
		b.WriteByte(' ')
	}
	if page == "tafs_privacy" {
		// The rights paragraph's last sentence comes from data_export.go:
		// today's while data_export.json is off.
		code := prefix
		if code == "ptbr" {
			code = "pt-br"
		}
		b.WriteString(dataExportRights(code))
	}
	return exportSpace.ReplaceAllString(html.UnescapeString(exportTag.ReplaceAllString(b.String(), "")), " ")
}

func TestLegalPagesNameTheExportAsTheAppDoes(t *testing.T) {
	for prefix, w := range exportAppWords {
		for _, page := range []string{"privacy", "tafs_privacy", "terms", "tafs_terms"} {
			s := exportPageText(t, prefix, page)
			if !strings.Contains(s, w.export) {
				t.Errorf("%s %s: doesn't name the app's export row %q", prefix, page, w.export)
			}
			if !strings.Contains(s, w.account) {
				t.Errorf("%s %s: doesn't name the app's Account screen %q", prefix, page, w.account)
			}
		}
	}
}

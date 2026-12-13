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
// Account screen title (settings.title), its old export row (export.row) and
// the row that replaced it where tafs cloud offers it (export.download_row), as
// tafs's app/strings/<lang>/settings.json and export.json hold them. The legal
// pages tell a person where to export their chats, so they name the path with
// the app's words. Copied from tafs main; when the app renames either, change
// it here and on the pages. pt-BR has no settings.title of its own and reads
// pt's. Keyed by the pages' file prefix (ptbr, sr, zh).
var exportAppWords = map[string]struct{ account, export, download string }{
	"ar":   {"الحساب", "تصدير محادثاتي", "تنزيل بياناتي"},                                  // ar
	"az":   {"Hesab", "Söhbətlərimi ixrac et", "Məlumatlarımı endir"},                      // az
	"bg":   {"Акаунт", "Експортиране на моите чатове", "Изтегляне на моите данни"},         // bg
	"bn":   {"অ্যাকাউন্ট", "আমার চ্যাট এক্সপোর্ট করুন", "আমার ডেটা ডাউনলোড করুন"},          // bn
	"ca":   {"Compte", "Exporta els meus xats", "Baixa les meves dades"},                   // ca
	"cs":   {"Účet", "Exportovat mé chaty", "Stáhnout moje data"},                          // cs
	"de":   {"Konto", "Meine Chats exportieren", "Meine Daten herunterladen"},              // de
	"el":   {"Λογαριασμός", "Εξαγωγή των συνομιλιών μου", "Λήψη των δεδομένων μου"},        // el
	"en":   {"Account", "Export my chats", "Download my data"},                             // en
	"es":   {"Cuenta", "Exportar mis chats", "Descargar mis datos"},                        // es
	"et":   {"Konto", "Ekspordi minu vestlused", "Laadi minu andmed alla"},                 // et
	"fr":   {"Compte", "Exporter mes chats", "Télécharger mes données"},                    // fr
	"he":   {"חשבון", "ייצוא השיחות שלי", "הורדת הנתונים שלי"},                             // he
	"hi":   {"खाता", "मेरी चैट निर्यात करें", "मेरा डेटा डाउनलोड करें"},                    // hi
	"hr":   {"Račun", "Izvezi moje razgovore", "Preuzmi moje podatke"},                     // hr
	"hu":   {"Fiók", "Csevegéseim exportálása", "Adataim letöltése"},                       // hu
	"hy":   {"Հաշիվ", "Արտահանել իմ զրույցները", "Ներբեռնել իմ տվյալները"},                 // hy
	"id":   {"Akun", "Ekspor obrolan saya", "Unduh data saya"},                             // id
	"it":   {"Account", "Esporta le mie chat", "Scarica i miei dati"},                      // it
	"ja":   {"アカウント", "チャットをエクスポート", "データをダウンロード"},                                         // ja
	"ka":   {"ანგარიში", "ჩემი ჩატების ექსპორტი", "ჩემი მონაცემების ჩამოტვირთვა"},          // ka
	"km":   {"គណនី", "នាំចេញការសន្ទនារបស់ខ្ញុំ", "ទាញយកទិន្នន័យរបស់ខ្ញុំ"},                 // km
	"ko":   {"계정", "내 채팅 내보내기", "내 데이터 다운로드"},                                              // ko
	"lo":   {"ບັນຊີ", "ສົ່ງອອກການສົນທະນາຂອງຂ້ອຍ", "ດາວໂຫຼດຂໍ້ມູນຂອງຂ້ອຍ"},                  // lo
	"lt":   {"Paskyra", "Eksportuoti mano pokalbius", "Atsisiųsti mano duomenis"},          // lt
	"lv":   {"Konts", "Eksportēt manas sarunas", "Lejupielādēt manus datus"},               // lv
	"mk":   {"Сметка", "Извези ги моите разговори", "Преземи ги моите податоци"},           // mk
	"mn":   {"Бүртгэл", "Миний чатыг экспортлох", "Миний өгөгдлийг татах"},                 // mn
	"ne":   {"खाता", "मेरा च्याट निर्यात गर्नुहोस्", "मेरो डेटा डाउनलोड गर्नुहोस्"},        // ne
	"nl":   {"Account", "Mijn chats exporteren", "Mijn gegevens downloaden"},               // nl
	"pl":   {"Konto", "Eksportuj moje czaty", "Pobierz moje dane"},                         // pl
	"pt":   {"Conta", "Exportar os meus chats", "Transferir os meus dados"},                // pt
	"ptbr": {"Conta", "Exportar meus chats", "Baixar meus dados"},                          // pt-BR
	"ro":   {"Cont", "Exportați conversațiile mele", "Descărcați datele mele"},             // ro
	"sk":   {"Účet", "Exportovať moje chaty", "Stiahnuť moje údaje"},                       // sk
	"sl":   {"Račun", "Izvozi moje klepete", "Prenesi moje podatke"},                       // sl
	"sq":   {"Llogaria", "Eksportoni bisedat e mia", "Shkarkoni të dhënat e mia"},          // sq
	"sr":   {"Nalog", "Izvezi moje razgovore", "Preuzmi moje podatke"},                     // sr-Latn
	"th":   {"บัญชี", "ส่งออกแชตของฉัน", "ดาวน์โหลดข้อมูลของฉัน"},                          // th
	"tk":   {"Hasap", "Söhbetdeşliklerimi eksport etmek", "Maglumatlarymy ýükläp al"},      // tk
	"tr":   {"Hesap", "Sohbetlerimi dışa aktar", "Verilerimi indir"},                       // tr
	"ur":   {"اکاؤنٹ", "میری چیٹس ایکسپورٹ کریں", "میرا ڈیٹا ڈاؤن لوڈ کریں"},               // ur
	"vi":   {"Tài khoản", "Xuất các cuộc trò chuyện của tôi", "Tải xuống dữ liệu của tôi"}, // vi
	"zh":   {"帳號", "匯出我的對話", "下載我的資料"},                                                     // zh-Hant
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
			if !strings.Contains(s, w.download) {
				t.Errorf("%s %s: doesn't name the app's Download my data row %q", prefix, page, w.download)
			}
			// An app that tafs cloud doesn't offer the download still shows
			// Export my chats, so the pages that tell how to export name it
			// too; /tafs/privacy's rights sentence names only the download.
			if page != "tafs_privacy" && !strings.Contains(s, w.export) {
				t.Errorf("%s %s: doesn't name the app's export row %q", prefix, page, w.export)
			}
			if !strings.Contains(s, w.account) {
				t.Errorf("%s %s: doesn't name the app's Account screen %q", prefix, page, w.account)
			}
		}
	}
}

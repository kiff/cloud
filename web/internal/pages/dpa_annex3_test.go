package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// subprocessorCells returns the purpose and data cells of the /subprocessors row with this id.
func subprocessorCells(t *testing.T, file, id string) (string, string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<tr id="` + id + `">\s*<td>[^<]*</td>\s*<td>([^<]*)</td>\s*<td>([^<]*)</td>`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("%s: no row %q", file, id)
	}
	return strings.TrimSpace(string(m[1])), strings.TrimSpace(string(m[2]))
}

// The DPA's Annex 3 keeps step with /subprocessors for push, in every language the DPA is in:
// Apple's row names its EEA entity and says what /subprocessors says Apple gets, and Google has a
// row for Firebase Cloud Messaging with the push data /subprocessors gives Google. tafs sends to
// both (runtime/src/cloud/apns.ts and fcm.ts), and both drop a token their service reports gone,
// as Annex 4 says. Google Play's billing stays out of the table, with a note: under Google Play's
// Developer Distribution Agreement Google is the merchant of record for those purchases, under
// Google's Controller-Controller Data Protection Terms, so it isn't a Sub-processor. /subprocessors
// says the same: its Google row is push only, and Play billing is under "Who is not on the list".
func TestDPAAnnex3PushRowsMatchSubprocessors(t *testing.T) {
	files, err := filepath.Glob("*dpa.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 8 {
		t.Fatalf("got %d DPA files, want 8", len(files))
	}
	for _, f := range files {
		sub := "subprocessors.templ"
		if f != "dpa.templ" {
			sub = strings.TrimSuffix(f, "dpa.templ") + "subprocessors.templ"
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, entity := range []string{"Apple Distribution International Ltd. / Apple Inc.", "Google LLC / Google Ireland Limited"} {
			if strings.Count(s, "<td>"+entity+"</td>") != 1 {
				t.Errorf("%s: Annex 3 should have one row for %q", f, entity)
			}
		}
		applePurpose, appleData := subprocessorCells(t, sub, "apple")
		// Apple's purpose, past its first letter (the row lowercases it after "tafs only: ").
		if _, rest, _ := strings.Cut(applePurpose, ": "); !strings.Contains(s, rest) {
			t.Errorf("%s: Apple's row lacks the alerts %s lists: %q", f, sub, rest)
		}
		googlePurpose, push := subprocessorCells(t, sub, "google")
		google := regexp.MustCompile(`<td>Google LLC / Google Ireland Limited</td>\s*<td>([^<]*)</td>`).FindStringSubmatch(s)
		if google == nil {
			t.Fatalf("%s: no Google row", f)
		}
		for _, want := range []string{"Firebase Cloud Messaging", push} {
			if !strings.Contains(google[1], want) {
				t.Errorf("%s: Google's row lacks %q", f, want)
			}
		}
		// Play billing isn't a Sub-processor on either page: /subprocessors' Google row is push
		// only, and its "Who is not on the list" names Play billing with the same reason.
		for _, row := range []string{google[1], googlePurpose, push} {
			if strings.Contains(row, "Google Play") || strings.Contains(row, ";") {
				t.Errorf("%s: a Google row still lists Play purchases as sub-processing: %q", f, row)
			}
		}
		subBytes, err := os.ReadFile(sub)
		if err != nil {
			t.Fatal(err)
		}
		_, notListed, _ := strings.Cut(string(subBytes), `id="not-listed"`)
		for _, want := range []string{"Google Play", "Developer Distribution Agreement", "Controller-Controller Data Protection Terms"} {
			if !strings.Contains(notListed, want) {
				t.Errorf("%s: \"Who is not on the list\" lacks %q (Play billing)", sub, want)
			}
		}
		if !strings.Contains(s, appleData) {
			t.Errorf("%s: Annex 3 lacks what %s says Apple gets: %q", f, sub, appleData)
		}
		if !strings.Contains(s, "Controller-Controller Data Protection Terms") || !strings.Contains(s, "Developer Distribution Agreement") {
			t.Errorf("%s: Annex 3 lacks the note on Google Play's billing", f)
		}
		if strings.Contains(s, "<td>Apple Inc.</td>") {
			t.Errorf("%s: Apple's row still names Apple Inc. alone", f)
		}
	}
}

// §16 names the web server's access logs (90 days, as /security says), §4's survival list names
// no indemnity (the DPA has none), and §7 says the Processor informs the Controller immediately
// (Article 28(3), last paragraph), in every language.
func TestDPARetentionSurvivalAndInstructionWords(t *testing.T) {
	want := map[string][]string{
		"dpa.templ":    {"web server's access logs, which include IP addresses, within 90 days", "(audit, governing law)", "it will immediately inform the Controller"},
		"de_dpa.templ": {"Zugriffslogs des Webservers, die IP-Adressen enthalten, innerhalb von 90 Tagen", "(Audit, anwendbares Recht)", "unverzüglich mit"},
		"es_dpa.templ": {"logs de acceso del servidor web, que incluyen direcciones IP, en un plazo de 90 días", "(auditoría, ley aplicable)", "informará inmediatamente al Responsable"},
		"fr_dpa.templ": {"journaux d'accès du serveur web, qui contiennent des adresses IP, sous 90 jours", "(audit, droit applicable)", "elle en informera immédiatement"},
		"it_dpa.templ": {"log di accesso del server web, che contengono indirizzi IP, entro 90 giorni", "(audit, legge applicabile)", "ne informerà immediatamente il Titolare"},
		"nl_dpa.templ": {"toegangslogs van de webserver, met IP-adressen, binnen 90 dagen", "(audit, toepasselijk recht)", "onmiddellijk op de hoogte stellen"},
		"pl_dpa.templ": {"logi dostępu serwera WWW, zawierające adresy IP, w ciągu 90 dni", "(audyt, prawo właściwe)", "niezwłocznie zawiadomi"},
		"pt_dpa.templ": {"registos de acesso do servidor web, que incluem endereços IP, no prazo de 90 dias", "(auditoria, lei aplicável)", "informará imediatamente o Responsável"},
	}
	space := regexp.MustCompile(`\s+`)
	for f, ws := range want {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := space.ReplaceAllString(string(b), " ")
		for _, w := range ws {
			if !strings.Contains(s, w) {
				t.Errorf("%s lacks %q", f, w)
			}
		}
	}
}

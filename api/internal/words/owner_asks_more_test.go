package words

import (
	"sort"
	"strings"
	"testing"
	"unicode"
)

// cardLanguages are the languages beyond the eight that have the Card's lines.
func cardLanguages(t *testing.T) []string {
	t.Helper()
	var langs []string
	for l, lines := range EmailMore {
		if _, ok := lines["HeldUnknownMoney"]; ok {
			langs = append(langs, l)
		}
	}
	sort.Strings(langs)
	if len(langs) < 35 {
		t.Fatalf("only %d languages have the Card's lines", len(langs))
	}
	return langs
}

var invoiceWithNumber = map[string]string{"number": "F-0042", "client": "Acme SARL", "amount": "1 250,00", "currency": "EUR",
	"recipients": "billing.acme.example", "subject": "Facture F-0042", "message": "Merci"}

// No Card language beyond the eight gives a person English's line for any
// owner ask, the "did this happen" reason or an invoice ask.
func TestNoCardLanguageGivesEnglishOwnerAsks(t *testing.T) {
	noNumber := map[string]string{}
	for k, v := range invoiceWithNumber {
		if k != "number" && k != "subject" && k != "message" {
			noNumber[k] = v
		}
	}
	for _, l := range cardLanguages(t) {
		w := Of(Lang(l))
		if w == &en {
			t.Fatalf("%s: English", l)
		}
		for code, english := range en.OwnerAsks {
			got := w.OwnerAskText(code, nil)
			if got == "" || got == english {
				t.Errorf("%s %s: %q", l, code, got)
			}
			if strings.HasSuffix(got, ".") || strings.Contains(got, "%") {
				t.Errorf("%s %s: not a clause: %q", l, code, got)
			}
		}
		if w.OwnerAsks[OwnerAskOther] != w.OwnerAsks[OwnerAskEachCall] {
			t.Errorf("%s: other isn't each_call's line", l)
		}
		if w.WhyProbation == "" || w.WhyProbation == en.WhyProbation {
			t.Errorf("%s: WhyProbation %q", l, w.WhyProbation)
		}
		for _, v := range []map[string]string{invoiceWithNumber, noNumber} {
			for name, ask := range map[string]string{"finalise": w.OwnerAskText(OwnerAskInvoiceFinalise, v), "send": w.OwnerAskText(OwnerAskInvoiceSend, v)} {
				if ask == en.OwnerAskText(code(name), v) || strings.Contains(ask, "%!") || !strings.Contains(ask, "Acme SARL") || !strings.Contains(ask, "1 250,00 EUR") {
					t.Errorf("%s %s ask: %q", l, name, ask)
				}
				if name == "send" && !strings.Contains(ask, "billing.acme.example") {
					t.Errorf("%s send ask names no recipients: %q", l, ask)
				}
				if v["number"] != "" && !strings.Contains(ask, "F-0042") {
					t.Errorf("%s %s ask names no number: %q", l, name, ask)
				}
			}
		}
		send := w.OwnerAskText(OwnerAskInvoiceSend, invoiceWithNumber)
		if !strings.Contains(send, "Facture F-0042") || !strings.Contains(send, "Merci") || strings.Count(send, "\n") != 2 {
			t.Errorf("%s send ask's subject and message: %q", l, send)
		}
	}
}

func code(name string) string {
	if name == "send" {
		return OwnerAskInvoiceSend
	}
	return OwnerAskInvoiceFinalise
}

// The lines are laid over only when whole, and English's map is never changed.
func TestOwnerAsksAreWholeOrNone(t *testing.T) {
	before := make(map[string]string, len(en.OwnerAsks))
	for k, v := range en.OwnerAsks {
		before[k] = v
	}
	for _, l := range cardLanguages(t) {
		Of(Lang(l))
	}
	for k, v := range before {
		if en.OwnerAsks[k] != v {
			t.Fatalf("English's %s changed to %q", k, en.OwnerAsks[k])
		}
	}
	for _, l := range cardLanguages(t) {
		full := ownerAsksMore[l]
		short := full
		short.Asks = map[string]string{}
		for k, v := range full.Asks {
			if k != OwnerAskPurchase {
				short.Asks[k] = v
			}
		}
		w := en
		ownerAsksMore[l] = short
		laid := setOwnerAsks(&w, l)
		ownerAsksMore[l] = full
		if laid || w.OwnerAsks[OwnerAskSealedMoney] != en.OwnerAsks[OwnerAskSealedMoney] {
			t.Errorf("%s: laid over with a code missing", l)
		}
	}
}

// Every Card language has its lines, and no other language does.
func TestOwnerAsksMoreAreTheCardLanguages(t *testing.T) {
	langs := cardLanguages(t)
	if len(ownerAsksMore) != len(langs) {
		t.Fatalf("%d languages have owner-ask lines, %d have the Card's", len(ownerAsksMore), len(langs))
	}
	for _, l := range langs {
		if _, ok := ownerAsksMore[l]; !ok {
			t.Errorf("%s has no owner-ask lines", l)
		}
	}
}

// A language whose "did this happen" reason or any invoice template is
// missing isn't laid over at all, and neither is one whose held lines are
// still English's: its unknown_money and run_record reasons would be English.
func TestOwnerAsksNeedEveryLineAndTheirOwnHeldLines(t *testing.T) {
	for _, l := range cardLanguages(t) {
		full := ownerAsksMore[l]
		blank := []func(*OwnerAskLines){
			func(x *OwnerAskLines) { x.WhyProbation = "" },
			func(x *OwnerAskLines) { x.FinaliseNumber = "" },
			func(x *OwnerAskLines) { x.Finalise = "" },
			func(x *OwnerAskLines) { x.SendNumber = "" },
			func(x *OwnerAskLines) { x.Send = "" },
			func(x *OwnerAskLines) { x.Subject = "" },
			func(x *OwnerAskLines) { x.Message = "" },
			func(x *OwnerAskLines) { x.NoMessage = "" },
		}
		for i, b := range blank {
			short := full
			b(&short)
			ownerAsksMore[l] = short
			w := *Of(Lang(l))
			w.OwnerAsks = en.OwnerAsks
			laid := setOwnerAsks(&w, l)
			ownerAsksMore[l] = full
			if laid {
				t.Errorf("%s: laid over with line %d empty", l, i)
			}
		}
		w := en // English's held lines
		if setOwnerAsks(&w, l) {
			t.Errorf("%s: laid over with English's held lines", l)
		}
	}
}

// scriptOf is the writing system most of line's letters are in.
func scriptOf(line string) string {
	scripts := []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Arabic, unicode.Hebrew,
		unicode.Devanagari, unicode.Bengali, unicode.Armenian, unicode.Georgian, unicode.Han, unicode.Hiragana,
		unicode.Katakana, unicode.Hangul, unicode.Khmer, unicode.Lao, unicode.Thai, unicode.Thaana, unicode.Sinhala, unicode.Tamil, unicode.Tibetan}
	names := []string{"Latin", "Cyrillic", "Greek", "Arabic", "Hebrew", "Devanagari", "Bengali", "Armenian", "Georgian",
		"Han", "Han", "Han", "Hangul", "Khmer", "Lao", "Thai", "Thaana", "Sinhala", "Tamil", "Tibetan"}
	count := map[string]int{}
	for _, r := range line {
		for i, s := range scripts {
			if unicode.Is(s, r) {
				count[names[i]]++
				break
			}
		}
	}
	best := ""
	for name, n := range count {
		if best == "" || n > count[best] || (n == count[best] && name < best) {
			best = name
		}
	}
	return best
}

// Each line is written mostly in its language's own script, the one its
// held line is in: an English line, however worded, fails every language
// not written in Latin letters.
func TestOwnerAskLinesAreInTheirLanguagesScript(t *testing.T) {
	for _, l := range cardLanguages(t) {
		x := ownerAsksMore[l]
		want := scriptOf(EmailMore[l]["HeldUnknownMoney"])
		lines := []string{x.WhyProbation, x.FinaliseNumber, x.Finalise, x.SendNumber, x.Send, x.Subject, x.Message, x.NoMessage}
		for _, line := range x.Asks {
			lines = append(lines, line)
		}
		for _, line := range lines {
			if got := scriptOf(line); got != want {
				t.Errorf("%s: %q is in %s, not %s", l, line, got, want)
			}
		}
	}
}

package words

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/kiff/cloud/contract"
)

// What a look at somebody else's record reads (contract.ClassArgAbout), as its person signs it and as a held one asks: whose it
// is, and each thing its answer is about. By language, and in each the line and the words that go in it.
//
//go:embed others_record.json
var othersRecordJSON []byte

var othersRecord = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(othersRecordJSON, &m); err != nil {
		panic("words: others_record.json: " + err.Error())
	}
	return m
}()

// readsWhoPaid is the line of a look at a payment that tells who made it (contract.AboutPayer), by language.
//
//go:embed reads_who_paid.json
var readsWhoPaidJSON []byte

var readsWhoPaid = func() map[Lang]string {
	m := map[Lang]string{}
	if err := json.Unmarshal(readsWhoPaidJSON, &m); err != nil {
		panic("words: reads_who_paid.json: " + err.Error())
	}
	return m
}()

// OthersRecord is the line for about, "" for one KIFF doesn't have. In a language with no words of its own yet it's English, as
// a Card's other lines are: a line that isn't said would hide whose record is read.
func (w *Words) OthersRecord(about string) string {
	if about == contract.AboutPayer {
		return cmp.Or(readsWhoPaid[w.lang], readsWhoPaid[EN])
	}
	said, own := othersRecord[w.lang]
	if !own {
		said, w = othersRecord[EN], Of(EN)
	}
	var parts []string
	for _, a := range contract.AboutWords(about) {
		if said[a] == "" {
			return ""
		}
		parts = append(parts, said[a])
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Replace(said["line"], "%s", strings.Join(parts, w.ListSep), 1)
}

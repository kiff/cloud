package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

// KIFF's two digests of what an owner reads before agreeing to a draft (NOW 10 (a), the KIFF half). A sheet that draws
// a draft's rows sends them back in the approval its owner signs, so KIFF's record proves which rows they saw:
//
//   - kiff_rows_digest binds the Cards as stored and each grant's gate, KIFF's own evaluation of it (card_gate.go):
//     no words, so it's the same in every language, and a gate that changes after the preview is refused.
//   - kiff_lines_digest binds the words KIFF served beside them, each Card's lines and the draft's lines by category,
//     with the language they were worded in (replyLanguage): a line changed or swapped is refused, in any language.
//
// Neither changes what a Card enforces. A draft and an approval that carry neither are taken as before.

// kiffRowsGateKeys are the language-free fields of a grant's gate that kiff_rows_digest binds, in no order: the
// canonical encoding sorts keys.
var kiffRowsGateKeys = []string{"gate", "gate_why", "gate_else", "gate_when", "gate_limit", "gate_from", "gate_within"}

// kiffDigestVersion names the encoding below; a change to what's bound is a new version.
const kiffDigestVersion = 1

// kiffDigests is what a preview serves and a draft holds: both digests and the language the lines were worded in.
type kiffDigests struct {
	Rows  string `json:"kiff_rows_digest,omitempty"`
	Lines string `json:"kiff_lines_digest,omitempty"`
	Lang  string `json:"kiff_lines_lang,omitempty"`
}

func (d kiffDigests) empty() bool { return d.Rows == "" && d.Lines == "" && d.Lang == "" }

func (d kiffDigests) whole() bool { return d.Rows != "" && d.Lines != "" && d.Lang != "" }

// kiffDigestsOf is a preview's digests: cards is the Cards as they would be stored, shown each Card as served (its
// grants with their gates, and its lines), and categoryLines the draft's lines by category as served, in lang.
func kiffDigestsOf(lang string, cards []byte, shown []any, categoryLines any) kiffDigests {
	// The Cards by their canonical JSON, not their bytes: a device rebuilds it from the Cards it decoded.
	var body any
	if err := json.Unmarshal(cards, &body); err != nil {
		return kiffDigests{}
	}
	rows := make([]any, 0, len(shown))
	lines := make([]any, 0, len(shown))
	for _, c := range shown {
		m, _ := c.(map[string]any)
		grants := []any{}
		for _, g := range jsonObjects(m["grants"]) {
			row := map[string]any{}
			for _, k := range kiffRowsGateKeys {
				if x, ok := g[k]; ok {
					row[k] = x
				}
			}
			grants = append(grants, row)
		}
		rows = append(rows, map[string]any{"grants": grants})
		lines = append(lines, map[string]any{"lines": m["lines"]})
	}
	return kiffDigests{
		Rows:  kiffDigest(map[string]any{"v": kiffDigestVersion, "body": kiffDigest(body), "cards": rows}),
		Lines: kiffDigest(map[string]any{"v": kiffDigestVersion, "lang": lang, "cards": lines, "category_lines": categoryLines}),
		Lang:  lang,
	}
}

// kiffDigest is "sha256:" and the hex of the canonical JSON of v: keys sorted, no whitespace, no HTML escaping,
// strings as UTF-8 exactly as served (no normalisation), no trailing newline. A device rebuilds it from the served
// fields the same way (tafs vectors/kiff-rows-digest.json).
func kiffDigest(v any) string {
	// Through JSON once, so the encoding sees what a device decodes: numbers as served, maps whose keys sort.
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var round any
	if err := json.Unmarshal(b, &round); err != nil {
		return ""
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(round); err != nil {
		return ""
	}
	sum := sha256.Sum256(bytes.TrimSuffix(out.Bytes(), []byte("\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

type kiffDigestsKey struct{}

// withKiffDigests carries the digests a submit was checked against to the draft it stores.
func withKiffDigests(r *http.Request, d kiffDigests) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), kiffDigestsKey{}, d))
}

func kiffDigestsFrom(r *http.Request) kiffDigests {
	d, _ := r.Context().Value(kiffDigestsKey{}).(kiffDigests)
	return d
}

// kiffDigestsRefusal is why an approval's digests don't bind the draft it confirms, or "": a draft that holds digests
// is confirmed only by an approval carrying the same, and an approval that carries digests confirms only a draft that
// holds the same, so neither side can drop them. Both empty is an approval from before them.
func kiffDigestsRefusal(held, signed kiffDigests) string {
	if held.empty() && signed.empty() {
		return ""
	}
	if held != signed {
		return "rows_changed: the rows this approval signs aren't the ones KIFF holds for this draft; read it again"
	}
	return ""
}

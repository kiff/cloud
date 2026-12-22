package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/kiff/cloud/api/internal/agentdrafts"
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

// kiffDigest is "sha256:" and the hex of the canonical JSON of v (kiffCanonical). A device rebuilds it from the
// served fields the same way (tafs vectors/kiff-rows-digest.json).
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
	if err := kiffCanonical(&out, round); err != nil {
		return ""
	}
	sum := sha256.Sum256(out.Bytes())
	return "sha256:" + hex.EncodeToString(sum[:])
}

// kiffCanonical writes v, as decoded from JSON, canonically: objects with their keys sorted by their UTF-8 bytes, no
// whitespace, numbers as Go writes a decoded number (an integer with no fraction or exponent), and strings with only
// what JSON requires escaped: '"', '\\', and U+0000 to U+001F (\b, \f, \n, \r, \t, else \u00xx in lowercase hex).
// Every other character goes as its UTF-8 bytes, U+2028 and U+2029 and the direction marks included, so a device that
// follows the vector writes the same bytes as KIFF (encoding/json escapes U+2028 and U+2029, so it isn't used here).
func kiffCanonical(out *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		if x {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case float64:
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		out.Write(b)
	case string:
		kiffQuote(out, x)
	case []any:
		out.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := kiffCanonical(out, e); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			kiffQuote(out, k)
			out.WriteByte(':')
			if err := kiffCanonical(out, x[k]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	default:
		return fmt.Errorf("kiff digest: %T isn't JSON", v)
	}
	return nil
}

func kiffQuote(out *bytes.Buffer, s string) {
	out.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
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

// kiffDigestsHeldTo is why the approval r carries doesn't bind d, the draft it confirms as read in the confirm's own
// read, or "". It's checked there, never in a read of its own, so no failed read can skip it. With the person's picks,
// the rows they read are the draft's with those picks, in the language the approval names (pickedLines).
func (h *MandatesHandler) kiffDigestsHeldTo(r *http.Request, tenantID string, d agentdrafts.D, picks *kindPicks) string {
	signed := kiffDigestsFrom(r)
	held := kiffDigests{Rows: d.KiffRowsDigest, Lines: d.KiffLinesDigest, Lang: d.KiffLinesLang}
	if picks != nil && !held.empty() && signed.whole() {
		again := r.Clone(r.Context())
		again.Header = r.Header.Clone()
		again.Header.Set("Accept-Language", signed.Lang)
		v, _ := h.draftViewPicked(again, tenantID, d, nil, h.toolTitles(r, tenantID), picks)
		held = kiffDigests{Rows: jsonStr(v["kiff_rows_digest"]), Lines: jsonStr(v["kiff_lines_digest"]), Lang: jsonStr(v["kiff_lines_lang"])}
	}
	return kiffDigestsRefusal(held, signed)
}

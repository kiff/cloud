package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// refusedAs finds a refusal's own code in its answer (card_not_a_rule), or beside its sentence (reason), as KIFF writes one: never a sentence, which may hold what
// was sent. A quotation mark inside a sentence is escaped, so none reads as this field.
var refusedAs = regexp.MustCompile(`"(?:error|reason)":"([a-z][a-z0-9_]{2,59})"`)

// refusedSaying is the sentence of a refusal that has no code.
var refusedSaying = regexp.MustCompile(`"error":("(?:[^"\\]|\\.)*")`)

// sayingWhy answers as next does, and writes the code of a draft it refuses in KIFF's log. A refusal that has none is "unnamed"
// there, with the rule as KIFF words it and nothing of what was sent (ruleSaid).
func (h *MandatesHandler) sayingWhy(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(io.LimitReader(r.Body, maxDraftKept+1))
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(sent), r.Body), r.Body}
		rec := &answerRecorder{ResponseWriter: w}
		next(rec, r)
		if rec.status < http.StatusBadRequest {
			return
		}
		said := []any{slog.String("route", r.Pattern), slog.Int("status", rec.status)}
		if m := refusedAs.FindSubmatch(rec.head); m != nil {
			said = append(said, slog.String("reason", string(m[1])))
		} else {
			said = append(said, slog.String("reason", "unnamed"))
			if m := refusedSaying.FindSubmatch(rec.head); m != nil {
				var sentence string
				if _ = json.Unmarshal(m[1], &sentence); sentence != "" {
					if rule := ruleSaid(sentence, sent); rule != "" {
						said = append(said, slog.String("rule", rule))
					}
				}
			}
		}
		h.logger.InfoContext(r.Context(), "agent draft: refused", said...)
	}
}

const (
	// maxDraftKept is the largest draft whose refusal is told by its rule: as large as a preview may be.
	maxDraftKept = 512 << 10
	// aName is the most characters of what a draft calls something by: each word of it is left out of a rule. Longer is a text of
	// somebody's, which no refusal takes a word of alone, and it's left out whole.
	aName = 60
	// blanked stands where a rule named something of the draft's.
	blanked = "…"
)

// ruleSaid is a refusal's sentence as the rule it states, for a log: with "…" for each word and name that the draft sent and for
// what stands in quotation marks, and "#" for each number. "" where what was sent can't be read whole, since then nobody can say
// which words are the draft's: a body with neither cards nor rules, a restore's or a change's, and one that's too large.
func ruleSaid(sentence string, sent []byte) string {
	var draft any
	if len(sent) > maxDraftKept || json.Unmarshal(sent, &draft) != nil {
		return ""
	}
	if d, ok := draft.(map[string]any); !ok || d["cards"] == nil && d["rules"] == nil {
		return "" // a restore names a draft that KIFF keeps, and a change the Cards in force: its refusal may say what's in those, and this body doesn't hold that
	}
	names, texts := map[string]bool{}, []string{}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, e := range v {
				if !draftFields()[k] { // a name of theirs, as a kind's tool is
					walk(k)
				}
				walk(e)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case string:
			if len([]rune(v)) > aName {
				texts = append(texts, v)
				return
			}
			for _, word := range strings.FieldsFunc(v, func(c rune) bool { return !inAWord(c) }) {
				if len(word) > 1 { // the "s" of "Anna's" names nobody
					names[strings.ToLower(word)] = true
				}
			}
		}
	}
	walk(draft)
	for _, text := range texts {
		sentence = strings.ReplaceAll(sentence, text, blanked)
	}
	sentence = inQuotes.ReplaceAllString(sentence, blanked)
	var out strings.Builder
	for rest := sentence; rest != ""; {
		n := strings.IndexFunc(rest, func(c rune) bool { return !inAWord(c) })
		if n < 0 {
			n = len(rest)
		}
		if n == 0 {
			_, size := utf8.DecodeRuneInString(rest)
			out.WriteString(rest[:size])
			rest = rest[size:]
			continue
		}
		word := rest[:n]
		rest = rest[n:]
		switch {
		case names[strings.ToLower(word)] || strings.ContainsFunc(word, func(c rune) bool { return c > unicode.MaxASCII }):
			out.WriteString(blanked)
		case strings.ContainsFunc(word, unicode.IsDigit):
			out.WriteString("#")
		default:
			out.WriteString(word)
		}
	}
	return cut(strings.Join(strings.Fields(out.String()), " "), 240)
}

// inQuotes is what a sentence quotes, in either kind of quotation marks: whole, with a quotation mark of its own escaped as Go
// writes one.
var inQuotes = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|“[^”]*”|'[^' ]'`)

func inAWord(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsMark(c) }

// draftFields are the names of a draft's own fields, from the types it's read into: no list to keep, and a name that's in none of
// them is somebody's.
var draftFields = sync.OnceValue(func() map[string]bool {
	fields, seen := map[string]bool{}, map[reflect.Type]bool{}
	var read func(reflect.Type)
	read = func(t reflect.Type) {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			read(t.Elem())
		case reflect.Struct:
			if seen[t] {
				return
			}
			seen[t] = true
			for i := range t.NumField() {
				if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
					fields[name] = true
				}
				read(t.Field(i).Type)
			}
		}
	}
	read(reflect.TypeFor[agentDraftBody]())
	read(reflect.TypeFor[mandateBody]())
	return fields
})

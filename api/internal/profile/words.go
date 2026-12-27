package profile

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/bidi"

	"github.com/kiff/cloud/api/internal/permit"
)

// WordsVersion names the renderer. A change to any line's text is a new
// version: the words an owner signed must render the same forever.
const WordsVersion = "kiff.words.v1"

// WordsVersion2 is the owner's words without KIFF's own bookkeeping: no
// line that KIFF checks a vendor daily, and the lost-answer line only on
// operations that move or record money, where the owner is the one asked.
// v1 renders as it always has; an app reads v2 only when it asks for it.
const WordsVersion2 = "kiff.words.v2"

// WordsVersions are the renderers KIFF answers, oldest first.
var WordsVersions = []string{WordsVersion, WordsVersion2}

// Words is what the owner reads and approves for a profile. The apps
// show each line's text as it is, in order; KIFF renders it, never Coach.
type Words struct {
	V string `json:"v"`
	// Lang is the language the lines are in, when it isn't English: inside
	// the words, so their digest covers it and words signed in one language
	// never check as another's. English has none, so English words (and
	// their digests) are byte for byte what they were before languages.
	Lang  string `json:"lang,omitempty"`
	Lines []Line `json:"lines"`
}

// Line is one sentence. Op is the operation it is about, empty for the
// connection. Kind lets an app group or style lines; the text stands on
// its own.
type Line struct {
	Op   string `json:"op,omitempty"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Line kinds.
const (
	KindDoes      = "does"      // what the operation does
	KindOutside   = "outside"   // it can reach people outside the company
	KindScope     = "scope"     // what a Card's "Only for" can name
	KindCounts    = "counts"    // how its amount is counted
	KindChecks    = "checks"    // what KIFF checks after a call
	KindMissing   = "missing"   // what KIFF can't tell, and what it does instead
	KindNoEffect  = "no_effect" // refusals that give the Card its room back
	KindProbation = "probation" // outcomes the owner confirms first
	KindUnpinned  = "unpinned"  // the vendor's version isn't pinned
)

// ProbationCalls is how many outcomes of each money write the owner
// confirms on a profile no test call proved.
const ProbationCalls = 3

// Render returns the words for a valid profile, in kiff.words.v1, in English.
func Render(p Profile) Words { return render(p, WordsVersion) }

// English is the language words are in when none is named.
const English = "en"

// WordsLang is lang as the words name it: "" for English (named "" or "en"),
// else lang itself when KIFF renders words in it; ok is false for a language
// it doesn't, which is refused, never rendered in English instead.
func WordsLang(lang string) (string, bool) {
	if lang == "" || lang == English {
		return "", true
	}
	if _, ok := phrases[lang]; ok {
		return lang, true
	}
	return "", false
}

// RenderVersion returns the words for a valid profile in version v, one of
// WordsVersions, and in lang ("" or "en" for English, else a language
// WordsLang knows); ok is false for any other version or language.
func RenderVersion(p Profile, v, lang string) (w Words, ok bool) {
	l, ok := WordsLang(lang)
	if !ok {
		return Words{}, false
	}
	for _, known := range WordsVersions {
		if v == known {
			return renderLang(p, v, l), true
		}
	}
	return Words{}, false
}

func render(p Profile, version string) Words { return renderLang(p, version, "") }

// renderLang is the words in version and lang, as WordsLang names it ("" is
// English). Every line is one of lang's Phrases, formatted with the profile's
// own values: titles, vendor, nouns and currency codes as the profile writes them.
func renderLang(p Profile, version, lang string) Words {
	ph := phrases[English]
	if lang != "" {
		ph = phrases[lang]
	}
	v2 := version == WordsVersion2
	w := Words{V: version, Lang: lang}
	add := func(op, kind, format string, args ...any) {
		w.Lines = append(w.Lines, Line{Op: op, Kind: kind, Text: fmt.Sprintf(format, args...)})
	}
	browser := strings.HasPrefix(p.CatalogEntry, BrowserEntry+"@")
	v := isolated(lang, p.Vendor)
	for _, o := range p.Operations {
		t := o.Title
		if browser {
			if own := ph.browserTitle(o.Tool); own != "" {
				t = own
			}
		}
		t = isolated(lang, t)
		switch {
		case o.Kind == "read":
			add(o.Tool, KindDoes, ph.Reads, t, v)
		case o.Effect == EffectDraft:
			add(o.Tool, KindDoes, ph.Drafts, t, v)
		case o.Effect == EffectSends:
			add(o.Tool, KindDoes, ph.Sends, t, v)
		case o.Effect == EffectWrites:
			add(o.Tool, KindDoes, ph.Writes, t, v)
		case o.Effect == EffectRecordsMoney:
			add(o.Tool, KindDoes, ph.RecordsMoney, t, v)
		case o.Effect == EffectMovesMoney:
			add(o.Tool, KindDoes, ph.MovesMoney, t, v)
		case o.Effect == EffectOpensPages:
			add(o.Tool, KindDoes, ph.OpensPages, t, v)
		}
		if o.Shape == "batch" {
			add(o.Tool, KindDoes, ph.Batch, t)
		}
		switch {
		case o.Kind != "write" || !o.AskEachCall:
		case o.CardMayBuy:
			add(o.Tool, KindDoes, ph.AskUnlessCardBuys, t)
		default:
			add(o.Tool, KindDoes, ph.AskEachCall, t)
		}
		if o.Kind == "write" && o.Completes != nil {
			add(o.Tool, KindDoes, ph.CompletesLater, t, v)
		}
		if r := o.Resource; r != nil {
			switch {
			case len(r.Only) > 0 && o.Effect == EffectDraft:
				add(o.Tool, KindOutside, ph.DraftsOnly, t, only(lang, r.Only))
			case len(r.Only) > 0:
				add(o.Tool, KindOutside, ph.Only, t, only(lang, r.Only))
			case r.ReachesOutside() && o.Effect == EffectDraft:
				add(o.Tool, KindOutside, ph.DraftsOutside, t)
			case r.ReachesOutside():
				add(o.Tool, KindOutside, ph.Outside, t)
			}
		}
		if o.Kind != "write" {
			continue
		}
		if r := o.Resource; r != nil {
			noun := r.Noun
			if browser && noun == "page" {
				noun = ph.NounPage
			}
			add(o.Tool, KindScope, ph.Scope, t, isolated(lang, noun))
		}
		if a := o.Amount; a != nil {
			unit := *a
			unit.Unit = isolated(lang, a.Unit)
			if a.From == "checkout_block" {
				add(o.Tool, KindCounts, ph.CountsFromCheckout, t, unit.Unit)
			} else {
				add(o.Tool, KindCounts, ph.Counts, t, counted(ph, unit, v))
			}
		}
		if vr := o.VerifyRead; vr != nil {
			if vr.AmountPath != "" {
				add(o.Tool, KindChecks, ph.ChecksAmount, t, v)
			} else {
				add(o.Tool, KindChecks, ph.ChecksEffect, t, v)
			}
		} else if o.Money() && (o.Amount == nil || o.Amount.From != "checkout_block") {
			add(o.Tool, KindMissing, ph.NotSaidBack, t, v)
		}
		if s := o.StatusRead; v2 && (s == nil || s.None != "") {
			// The owner's part, said as the owner's: only where money is.
			if o.Money() {
				add(o.Tool, KindMissing, ph.LostYouConfirm, t, v)
			}
		} else if s == nil || s.None != "" {
			if o.Money() {
				add(o.Tool, KindMissing, ph.LostUntilYouSay, t)
			} else {
				add(o.Tool, KindMissing, ph.Lost, t)
			}
		}
		if n := o.NoEffect; n != nil {
			add(o.Tool, KindNoEffect, ph.NoEffect, t, v, statuses(ph, n.Statuses))
		}
		if o.Money() && !p.TestProven {
			add(o.Tool, KindProbation, ph.Probation, t, ProbationCalls)
		}
	}
	if p.Pin.Kind == "none" && !v2 {
		if p.Transport == "mcp" {
			add("", KindUnpinned, ph.UnpinnedServer, v)
		} else {
			add("", KindUnpinned, ph.UnpinnedAPI, v)
		}
	}
	return w
}

// counted is how an amount (other than a checkout's) is counted, in ph's
// words: its currency, where the amount is read from, and how.
func counted(ph Phrases, a Amount, vendor string) string {
	s := fmt.Sprintf(ph.CountedIn, a.Unit)
	if a.UnitRead != nil {
		s = fmt.Sprintf(ph.CountedInVendorCurrency, vendor)
	}
	if a.From == "read" {
		s += fmt.Sprintf(ph.FromRead, vendor)
	}
	if a.Format == "decimal_string" {
		s += fmt.Sprintf(ph.Decimal, a.Scale)
	}
	return s + ph.CountedEnd
}

// statuses writes 402 or 404, or 400, 402 or 404, with ph's word for "or".
func statuses(ph Phrases, ss []int) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = strconv.Itoa(s)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ph.Or + parts[len(parts)-1]
}

// WordsDigest is the hex SHA-256 of the words' RFC 8785 (JCS) form: the
// words_sha256 the owner's approval carries.
func WordsDigest(w Words) (string, error) {
	b, err := json.Marshal(w)
	if err != nil {
		return "", err
	}
	return permit.ArgsSHA256(b)
}

// BrowserEntry is the reviewed catalog entry of the browser planque runs
// (catalog_entry "browser@<revision>"): its tools' titles and its scope
// noun are KIFF's own words, so they're said in the owner's language.
const BrowserEntry = "browser"

// browserTitle is the browser tool's title in ph's language, or "" for a
// tool it has no title for (the profile's own title stays). tool is the
// name the grant gave it in KIFF: planque's tool with a key after it, such
// as browse_open_4vxj (browserStem).
func (ph Phrases) browserTitle(tool string) string {
	switch browserStem(tool) {
	case "browse_open":
		return ph.TitleOpen
	case "browse_read":
		return ph.TitleRead
	case "browse_checkout":
		return ph.TitleCheckout
	case "browse_act":
		return ph.TitleAct
	case "browse_pay":
		return ph.TitlePay
	case "browse_hand":
		return ph.TitleHand
	case "browse_hand_result":
		return ph.TitleHandResult
	case "browse_find":
		return ph.TitleFind
	case "browse_view":
		return ph.TitleView
	case "browse_look":
		return ph.TitleLook
	case "browse_product", "browse_product_data":
		// The same facts by two ways (planque's browse_product_data reads the page
		// without a browser): the person approves the same thing.
		return ph.TitleProduct
	}
	return ""
}

// grantKey is the key planque puts after a tool's name in a grant: "_",
// four lowercase letters or digits of the grant's id, and a number when the
// name was taken. A name renamed twice carries two.
var grantKey = regexp.MustCompile(`^(_[a-z0-9]{4}[0-9]*)+$`)

// BrowserStem is the browser tool a grant's tool name stands for (browserStem).
func BrowserStem(tool string) string { return browserStem(tool) }

// browserStem is the browser tool a grant's tool name stands for: the name
// itself when it is one of the browser's own, else the longest of them
// followed only by grant keys, else the name unchanged.
func browserStem(tool string) string {
	stem := ""
	for _, own := range []string{"browse_open", "browse_read", "browse_checkout", "browse_act", "browse_pay", "browse_hand", "browse_hand_result", "browse_find", "browse_view", "browse_look", "browse_product", "browse_product_data"} {
		if tool == own {
			return own
		}
		if rest, ok := strings.CutPrefix(tool, own); ok && grantKey.MatchString(rest) && len(own) > len(stem) {
			stem = own
		}
	}
	if stem == "" {
		return tool
	}
	return stem
}

// rightToLeft reports a language whose own words are written right to left:
// the first strong character of its phrase set, by its Unicode bidi class, so a
// new set in a right-to-left script is isolated with no list to keep.
func rightToLeft(lang string) bool {
	ph, ok := phrases[lang]
	if !ok {
		return false
	}
	for _, r := range ph.TitleOpen {
		p, _ := bidi.LookupRune(r)
		switch p.Class() {
		case bidi.L:
			return false
		case bidi.R, bidi.AL:
			return true
		}
	}
	return false
}

// isolated is a profile value as lang's line carries it: in a language
// written right to left, between U+2068 and U+2069 (first strong isolate,
// pop directional isolate), so a Latin title, vendor or noun keeps its own
// direction and can't turn the line left to right or move the words and
// full stop around it. Every other language, English included, gets the
// value as it is.
func isolated(lang, s string) string {
	if !rightToLeft(lang) || s == "" {
		return s
	}
	return "\u2068" + s + "\u2069"
}

// only is the addresses a message reaches, as a line names them: each set apart, so a page read right to left keeps it whole.
func only(lang string, to []string) string {
	each := make([]string, len(to))
	for i, a := range to {
		each[i] = isolated(lang, a)
	}
	switch lang {
	case "ar", "ur", "dv":
		return strings.Join(each, "، ")
	case "ja", "zh":
		return strings.Join(each, "、")
	}
	return strings.Join(each, ", ")
}

package words

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Two more groups of the table, for the lines the apps show besides the emails: "cardlines" is the rest of a Card's
// lines (a grant's cap and openings, its scope, a purchase rule, a limit's pending use, a draft's title), which needs
// "cards" (the amounts and counts in them are written with its lines); "activity" is an Activity call's lines (who
// answered it, what came of it), which needs only the core. Their names are every field of Cards not already in
// "cards", and every field of Activity, so a field added to either is a line of its group without a list to keep.
const (
	groupCardLines = "cardlines"
	groupActivity  = "activity"
	// groupWindow is the approval window's four lines, as the API answers it (what the next tap asks for), which needs
	// only the core. WindowNoneMinutes takes a count, so it may be forms.
	groupWindow = "window"
	// groupHold is a held purchase's sheet (PurchaseHold: the order screen the person approves, and the delivery
	// address's lines), which needs only the core. Its names are every field of PurchaseHold, so a line added to the
	// sheet is a line of its group without a list to keep, and a language has it whole or reads it all in English.
	groupHold = "hold"
)

var windowLineNames = []string{"WindowNextApproval", "WindowAgainUnderMinute", "WindowNoneNextMinute", "WindowNoneMinutes"}

var cardMoreLineNames, activityLineNames = fieldNames(Cards{}, cardLineNames), append(fieldNames(Activity{}, nil), "Reasons")

// Activity's group holds Reasons too (Words.Reasons, "Reasons.<code>"): a row says "Not sent · <reason>", so a
// language's Activity is all its own words or all English, never half of each.

var holdLineNames = fieldNames(PurchaseHold{}, nil)

// fieldNames are the exported fields of a struct, in order, less the names in skip.
func fieldNames(v any, skip []string) []string {
	var out []string
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.IsExported() && !hasName(skip, f.Name) {
			out = append(out, f.Name)
		}
	}
	return out
}

func hasName(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// formsGroups are the groups whose lines may be written as forms: a line that takes a count, or ends with a part that
// may be empty (why a tool refused, when it said), has one form per case, "one={0} purchase a day|other={0} purchases
// a day" or "empty=Not sent|other=Not sent: {0}". The count's form is the language's plural category for it (CLDR,
// as CallCount's), "empty" is read when the last part is "", and "other" is every other case. English's lines are
// forms exactly where English's own function writes one of those cases differently (englishForms), and a language's
// line is then forms too, with "empty" where English has it.
var formsGroups = map[string]bool{groupCardLines: true, groupActivity: true, groupWindow: true, groupHold: true}

// formOrder is the order a line's forms are written in.
var formOrder = []string{"empty", "zero", "one", "two", "few", "many", "other"}

// parseForms reads a line of forms; false when a part has no case, an unknown one, or "other" is missing.
func parseForms(line string) (map[string]string, bool) {
	out := map[string]string{}
	for _, part := range strings.Split(line, "|") {
		c, text, ok := strings.Cut(part, "=")
		if !ok || !hasName(formOrder, c) || strings.TrimSpace(text) == "" {
			return nil, false
		}
		out[c] = text
	}
	_, other := out["other"]
	return out, other
}

func joinForms(forms map[string]string) string {
	var parts []string
	for _, c := range formOrder {
		if text, ok := forms[c]; ok {
			parts = append(parts, c+"="+text)
		}
	}
	return strings.Join(parts, "|")
}

func isCount(t reflect.Type) bool { return t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64 }

// countPart is the index of a func's first count part, -1 when it has none.
func countPart(t reflect.Type) int {
	for i := 0; i < t.NumIn(); i++ {
		if isCount(t.In(i)) {
			return i
		}
	}
	return -1
}

// lastMayBeEmpty says whether a func's last part is text (it may be "").
func lastMayBeEmpty(t reflect.Type) bool {
	return t.NumIn() > 0 && t.In(t.NumIn()-1).Kind() == reflect.String
}

var lone1 = regexp.MustCompile(`(^|[^0-9])1([^0-9]|$)`)

// englishForms is the English line of f, whose template (every part written {i}) is template: the template alone,
// or forms when English writes a count of one, or an empty last part, other than the template filled would.
func englishForms(f reflect.Value, template string) string {
	t := f.Type()
	// call is f with part at set to value and every other part written {i}: a count by a marker number, read back.
	call := func(at int, value reflect.Value) (got, want string) {
		in := make([]reflect.Value, t.NumIn())
		fills := make([]string, t.NumIn())
		marks := map[int]int64{}
		for i := range in {
			switch {
			case i == at:
				in[i] = value
				fills[i] = value.String()
				if isCount(t.In(i)) {
					fills[i] = strconv.FormatInt(value.Int(), 10)
				}
			case isCount(t.In(i)):
				marks[i] = int64(7000001 + i)
				in[i] = reflect.ValueOf(marks[i]).Convert(t.In(i))
				fills[i] = "{" + strconv.Itoa(i) + "}"
			default:
				fills[i] = "{" + strconv.Itoa(i) + "}"
				in[i] = reflect.ValueOf(fills[i])
			}
		}
		got = f.Call(in)[0].String()
		for i, m := range marks {
			got = strings.ReplaceAll(got, en.Count(m), fills[i])
			got = strings.ReplaceAll(got, strconv.FormatInt(m, 10), fills[i])
		}
		return got, fill(template, fills)
	}
	forms := map[string]string{}
	if c := countPart(t); c >= 0 {
		if one, want := call(c, reflect.ValueOf(int64(1)).Convert(t.In(c))); one != want {
			forms["one"] = lone1.ReplaceAllString(one, "${1}{"+strconv.Itoa(c)+"}${2}")
		}
	}
	if lastMayBeEmpty(t) {
		if empty, want := call(t.NumIn()-1, reflect.ValueOf("")); empty != want {
			forms["empty"] = empty
		}
	}
	if len(forms) == 0 {
		return template
	}
	forms["other"] = template
	return joinForms(forms)
}

// formsFunc is a func of type t that writes line's form for its parts, each part as setEmailLines writes it.
func formsFunc(lang string, t reflect.Type, forms map[string]string, count func(int64) string) reflect.Value {
	c := countPart(t)
	return reflect.MakeFunc(t, func(in []reflect.Value) []reflect.Value {
		args := make([]string, len(in))
		for i, a := range in {
			if isCount(a.Type()) {
				args[i] = count(a.Int())
			} else {
				args[i] = a.String()
			}
		}
		form := ""
		if len(in) > 0 && lastMayBeEmpty(t) && args[len(args)-1] == "" {
			if _, ok := forms["empty"]; ok {
				form = "empty"
			}
		}
		if form == "" && c >= 0 {
			if _, ok := forms[pluralCategory(lang, in[c].Int(), false)]; ok {
				form = pluralCategory(lang, in[c].Int(), false)
			}
		}
		if form == "" {
			form = "other"
		}
		return []reflect.Value{reflect.ValueOf(fill(forms[form], args))}
	})
}

// formsProblem is what is wrong with a forms group's line against English's: forms where English has forms, and
// "empty" where English has it. "" when nothing.
func formsProblem(name, got, english string) string {
	enForms, ok := parseForms(english)
	if !ok {
		return ""
	}
	forms, ok := parseForms(got)
	if !ok {
		return name + " is not forms like English's (" + english + ")"
	}
	if _, has := enForms["empty"]; has {
		if _, ok := forms["empty"]; !ok {
			return name + " has no empty= form, for when its last part is empty"
		}
	}
	return ""
}

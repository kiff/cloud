package words

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// "Did this happen?" in KIFF's languages beyond the eight (emailHappenedMore, happened_more_lines.go): the card a person
// reads when KIFF can't tell what became of a call, with its three answers. A language has every line or reads the card in
// English, never half of each.
//
// Its lines are Words' fields from HappenedYes to StatusProbation, in their order, with HappenedAgain's and HappenedWaits'
// own fields ("HappenedAgain.Why"): happenedTemplates reads them from the structs, so a line added there is asked of every
// language. A line with parts is a template, {0} its first part, as in EmailLines. Two of its parts are told apart:
//   - read, a yes or no, makes two lines, ".read" and ".unread";
//   - a vendor's name that may be missing makes a second line, ".empty", the whole sentence without it: a word for "the
//     app" put where the name stands would need another case in many of them.
//
// A taf with no name is the language's YourTaf: it stands where a taf's name is always the sentence's subject.

// happenedFirst and happenedLast are the first and last of Words' fields that the card reads.
const happenedFirst, happenedLast = "HappenedYes", "StatusProbation"

// happenedTafParts are the lines whose part is a taf's name, by key and part: every other string part is a vendor's. A test
// holds it against English, whose missing taf reads "Your taf" and whose missing vendor never does.
var happenedTafParts = map[string]int{"HappenedAgain.Why": 0, "HappenedAgain.YesDetail": 0, "HappenedWaits.Again": 0}

// yourTafEN is English's YourTaf: what a taf with no name reads as.
const yourTafEN = "Your taf"

// happenedEnglish are the struct fields whose English stands where a language's Words leaves them unset.
var happenedEnglish = map[reflect.Type]reflect.Value{
	reflect.TypeOf(HappenedAgain{}): reflect.ValueOf(happenedAgainEN),
	reflect.TypeOf(HappenedWaits{}): reflect.ValueOf(happenedWaitsEN),
}

// happenedFields are the card's fields of Words, in order.
func happenedFields() []reflect.StructField {
	t := reflect.TypeOf(Words{})
	var out []reflect.StructField
	in := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Name == happenedFirst {
			in = true
		}
		if in {
			out = append(out, f)
		}
		if f.Name == happenedLast {
			break
		}
	}
	return out
}

// happenedTemplates are w's card lines as templates, by key: the source a language is written from, for English.
func happenedTemplates(w Words) EmailLines {
	out := EmailLines{"YourTaf": yourTafEN}
	ev := reflect.ValueOf(w)
	for _, f := range happenedFields() {
		v := ev.FieldByIndex(f.Index)
		if v.Kind() == reflect.Struct {
			if v.Field(0).IsNil() {
				v = happenedEnglish[v.Type()]
			}
			for i := 0; i < v.NumField(); i++ {
				addTemplates(out, f.Name+"."+v.Type().Field(i).Name, v.Field(i))
			}
			continue
		}
		addTemplates(out, f.Name, v)
	}
	return out
}

// addTemplates writes one field's lines into out: a string as it is; a function called with its parts as {i}, once for
// each read and once more with its vendor missing.
func addTemplates(out EmailLines, key string, v reflect.Value) {
	if v.Kind() == reflect.String {
		out[key] = v.String()
		return
	}
	t := v.Type()
	reads := []string{""}
	for i := 0; i < t.NumIn(); i++ {
		if t.In(i).Kind() == reflect.Bool {
			reads = []string{".read", ".unread"}
		}
	}
	for _, read := range reads {
		for _, missing := range []bool{false, true} {
			args, vendors := make([]reflect.Value, t.NumIn()), 0
			for i := range args {
				if t.In(i).Kind() == reflect.Bool {
					args[i] = reflect.ValueOf(read == ".read")
					continue
				}
				part := fmt.Sprintf("{%d}", i)
				if tafPart(key, i) {
					args[i] = reflect.ValueOf(part)
					continue
				}
				vendors++
				if missing {
					part = ""
				}
				args[i] = reflect.ValueOf(part)
			}
			if missing && vendors == 0 {
				continue
			}
			k := key + read
			if missing {
				k += ".empty"
			}
			out[k] = v.Call(args)[0].String()
		}
	}
}

func tafPart(key string, i int) bool {
	p, ok := happenedTafParts[key]
	return ok && p == i
}

// happenedProblems says what a language's card lines lack: a line English has, a line English doesn't, a blank one, or
// one whose parts differ from English's. None means whole.
func happenedProblems(lines EmailLines) []string {
	var out []string
	english := happenedTemplates(en)
	for k, e := range english {
		got, ok := lines[k]
		switch {
		case !ok:
			out = append(out, k+" is missing")
		case strings.TrimSpace(got) == "":
			out = append(out, k+" is blank")
		case strings.Join(placeholders(got), " ") != strings.Join(placeholders(e), " "):
			out = append(out, k+" has parts "+strings.Join(placeholders(got), " ")+", English "+strings.Join(placeholders(e), " "))
		}
	}
	for k := range lines {
		if _, ok := english[k]; !ok {
			out = append(out, k+" is not a line of the card")
		}
	}
	sort.Strings(out)
	return out
}

// setHappened lays lang's card over w when it is whole.
func setHappened(w *Words, lang string) {
	lines, ok := emailHappenedMore[lang]
	if !ok || len(happenedProblems(lines)) > 0 {
		return
	}
	ev := reflect.ValueOf(w).Elem()
	for _, f := range happenedFields() {
		v := ev.FieldByIndex(f.Index)
		if v.Kind() == reflect.Struct {
			s := reflect.New(v.Type()).Elem()
			for i := 0; i < s.NumField(); i++ {
				s.Field(i).Set(happenedLine(lines, f.Name+"."+v.Type().Field(i).Name, s.Field(i)))
			}
			v.Set(s)
			continue
		}
		v.Set(happenedLine(lines, f.Name, v))
	}
}

// happenedLine is the line key of lines as a value of v's type: the text, or a function that fills its template.
func happenedLine(lines EmailLines, key string, v reflect.Value) reflect.Value {
	if v.Kind() == reflect.String {
		return reflect.ValueOf(lines[key])
	}
	return reflect.MakeFunc(v.Type(), func(in []reflect.Value) []reflect.Value {
		k, missing := key, false
		args := make([]string, len(in))
		for i, a := range in {
			if a.Kind() == reflect.Bool {
				if a.Bool() {
					k += ".read"
				} else {
					k += ".unread"
				}
				continue
			}
			args[i] = a.String()
			if args[i] == "" {
				if tafPart(key, i) {
					args[i] = lines["YourTaf"]
				} else {
					missing = true
				}
			}
		}
		if missing {
			k += ".empty"
		}
		return []reflect.Value{reflect.ValueOf(fill(lines[k], args))}
	})
}

package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every field of Cards is a line of "cards" or "cardlines", and every field of Activity a line of "activity": each
// name reaches its own field on Words, of a kind a line can write, and no name is in two groups.
func TestEveryCardAndActivityFieldIsALine(t *testing.T) {
	seen := map[string]int{}
	for _, n := range emailLineNames {
		seen[n]++
	}
	for n, c := range seen {
		if c > 1 {
			t.Errorf("%s is a line %d times", n, c)
		}
	}
	check := func(v any, group string, also map[string]bool) {
		st := reflect.TypeOf(v)
		for i := 0; i < st.NumField(); i++ {
			sf := st.Field(i)
			if g := lineGroup(sf.Name); g != group && !(also[sf.Name] && g == groupCards) {
				t.Errorf("%s.%s is in group %q, want %q", st.Name(), sf.Name, g, group)
			}
			wf, ok := reflect.TypeOf(Words{}).FieldByName(sf.Name)
			if !ok || wf.Type != sf.Type {
				t.Errorf("Words.%s is not %s's own field (another struct of Words has the name)", sf.Name, st.Name())
				continue
			}
			switch k := sf.Type.Kind(); k {
			case reflect.String, reflect.Bool:
			case reflect.Map:
				if sf.Type.Key().Kind() != reflect.String || sf.Type.Elem().Kind() != reflect.String {
					t.Errorf("%s is a map a line can't write", sf.Name)
				}
			case reflect.Func:
				ft := sf.Type
				if ft.NumOut() != 1 || ft.Out(0).Kind() != reflect.String {
					t.Errorf("%s doesn't return text", sf.Name)
				}
				for j := 0; j < ft.NumIn(); j++ {
					if ft.In(j).Kind() != reflect.String && !isCount(ft.In(j)) {
						t.Errorf("%s takes a part that is neither text nor a count", sf.Name)
					}
				}
			case reflect.Struct:
				if sf.Name != "Money" {
					t.Errorf("%s is a struct a line can't write", sf.Name)
				}
			default:
				t.Errorf("%s is a %s, which a line can't write", sf.Name, k)
			}
		}
	}
	inCards := map[string]bool{}
	for _, n := range cardLineNames {
		inCards[n] = true
	}
	check(Cards{}, groupCardLines, inCards)
	check(Activity{}, groupActivity, nil)
}

// English's own lines laid back over English write what English writes, for counts of one and more and for an empty
// last part (the forms English's lines have where its functions write those cases otherwise).
func TestEnglishCardAndActivityLinesRoundTrip(t *testing.T) {
	w := en
	setEmailLines(&w, "en", EmailLinesEnglish())
	wv, ev := reflect.ValueOf(w), reflect.ValueOf(en)
	for _, n := range append(append([]string{}, cardMoreLineNames...), activityLineNames...) {
		got, want := wv.FieldByName(n), ev.FieldByName(n)
		switch want.Kind() {
		case reflect.String:
			if got.String() != want.String() {
				t.Errorf("%s: %q, English %q", n, got.String(), want.String())
			}
		case reflect.Map:
			if !reflect.DeepEqual(got.Interface(), want.Interface()) {
				t.Errorf("%s: %v, English %v", n, got.Interface(), want.Interface())
			}
		case reflect.Func:
			// CardOf writes English's possessive by the label's last letter ("Refunds' Card"): English's own rule,
			// which no language's line copies; a label without a final s reads the same.
			for _, text := range []string{"", "a refund", "the shop's order"} {
				for _, count := range []int64{0, 1, 2, 21, 1000} {
					in := make([]reflect.Value, want.Type().NumIn())
					for i := range in {
						if isCount(want.Type().In(i)) {
							in[i] = reflect.ValueOf(count).Convert(want.Type().In(i))
						} else if i == len(in)-1 {
							in[i] = reflect.ValueOf(text)
						} else {
							in[i] = reflect.ValueOf("$45")
						}
					}
					if g, e := got.Call(in)[0].String(), want.Call(in)[0].String(); g != e {
						t.Errorf("%s(%v): %q, English writes %q", n, in, g, e)
					}
				}
			}
		}
	}
	lines := EmailLinesEnglish()
	for n, want := range map[string]string{
		"PurchasesADay":    "one={0} purchase a day|other={0} purchases a day",
		"AppRefusedCounts": "empty=The app refused it, and it still counts toward today's limits|other=The app refused it, and it still counts toward today's limits: {0}",
		"OpensMoney":       "May move money",
		"ByRole.admin":     en.ByRole["admin"],
	} {
		if lines[n] != want {
			t.Errorf("English's %s line is %q, want %q", n, lines[n], want)
		}
	}
}

// "cardlines" and "activity" are groups like "notices": each is used whole or not at all, "activity" with the core,
// "cardlines" only with "cards" too (its amounts and counts are written with the cards' lines). A line of forms takes
// the form of its case: the count's plural category, "empty" for an empty last part.
func TestCardLinesAndActivityAreGroups(t *testing.T) {
	const tag = "nn"
	full := EmailLines{}
	for k, v := range EmailLinesEnglish() {
		full[k] = shout(tag, k, v)
	}
	without := func(group string) EmailLines {
		out := EmailLines{}
		for k, v := range full {
			if lineGroup(k) != group {
				out[k] = v
			}
		}
		return out
	}
	defer func() { delete(EmailMore, tag); forgetEmailWords(tag) }()
	use := func(lines EmailLines) *Words {
		EmailMore[tag] = lines
		forgetEmailWords(tag)
		return Of(tag)
	}

	w := use(full)
	if len(EmailLinesProblems(full)) != 0 {
		t.Fatalf("a full entry has problems: %v", EmailLinesProblems(full))
	}
	for name, got := range map[string]string{
		"OpensMoney":         w.OpensMoney,
		"CardOf":             w.CardOf("Refunds"),
		"PurchasesADay(1)":   w.PurchasesADay(1),
		"PurchasesADay(30)":  w.PurchasesADay(30),
		"NotSentToTool(A,)":  w.NotSentToTool("Allowed", ""),
		"NotSentToTool(A,w)": w.NotSentToTool("Allowed", "card declined"),
		"ByRole.admin":       w.ByRole["admin"],
		"WaitingForYou":      w.WaitingForYou,
	} {
		if !strings.HasPrefix(got, "[nn] ") {
			t.Errorf("%s with every group: %q, not the language's", name, got)
		}
	}
	if got := w.PurchasesADay(1); got != "[nn] 1 PURCHASE A DAY" {
		t.Errorf("a count of one: %q", got)
	}
	if got := w.PurchasesADay(30); got != "[nn] 30 PURCHASES A DAY" {
		t.Errorf("a count of 30: %q", got)
	}
	if got := w.NotSentToTool("Allowed", ""); got != "[nn] Allowed, BUT IT COULDN'T BE SENT: NOTHING REACHED THE TOOL" {
		t.Errorf("an empty why: %q", got)
	}
	if got := w.NotSentToTool("Allowed", "card declined"); !strings.HasSuffix(got, ": card declined") {
		t.Errorf("a why: %q", got)
	}

	// Activity needs only the core; without the cards, the cardlines are not used, even whole.
	w = use(without(groupCards))
	if !strings.HasPrefix(w.WaitingForYou, "[nn] ") || w.OpensMoney != en.OpensMoney || EmailGroupComplete(tag, groupCardLines) {
		t.Errorf("without the cards: activity %q, cardlines %q (whole %v)", w.WaitingForYou, w.OpensMoney, EmailGroupComplete(tag, groupCardLines))
	}

	// Half a group is a problem and reads as none.
	half := without("")
	delete(half, "RefusedBy")
	w = use(half)
	if len(EmailLinesProblems(half)) == 0 || w.WaitingForYou != en.WaitingForYou || EmailGroupComplete(tag, groupActivity) {
		t.Errorf("half the activity: problems %v, %q", EmailLinesProblems(half), w.WaitingForYou)
	}

	// A line English writes as forms is forms in the language too: a template alone would read "…: ." with no why.
	plain := without("")
	plain["NotSentToTool"] = "[nn] {0}, NOT SENT: {1}"
	if p := EmailLinesProblems(plain); len(p) != 1 || !strings.Contains(p[0], "NotSentToTool is not forms") {
		t.Errorf("a plain line for a line of forms: %v", p)
	}
	noEmpty := without("")
	noEmpty["NotSentToTool"] = "other=[nn] {0}, NOT SENT: {1}"
	if p := EmailLinesProblems(noEmpty); len(p) != 1 || !strings.Contains(p[0], "no empty= form") {
		t.Errorf("forms without empty=: %v", p)
	}
}

// A count line in forms takes the language's own plural category, and the plural check names the forms it lacks.
func TestACountLineTakesTheLanguagesForm(t *testing.T) {
	w := en
	setEmailLines(&w, "ar", EmailLines{"PendingCalls": "zero=z{0}|one=o{0}|two=t{0}|few=f{0}|many=m{0}|other=x{0}"})
	for n, want := range map[int]string{0: "z0", 1: "o1", 2: "t2", 3: "f3", 11: "m11", 100: "x100"} {
		if got := w.PendingCalls(n); got != want {
			t.Errorf("Arabic PendingCalls(%d) = %q, want %q", n, got, want)
		}
	}
	p := EmailPluralProblems("ar", EmailLines{"PendingCalls": "one={0} call|other={0} calls"})
	if strings.Join(p, ";") != "PendingCalls has no form for few in ar;PendingCalls has no form for many in ar;PendingCalls has no form for two in ar;PendingCalls has no form for zero in ar" {
		t.Errorf("Arabic's missing forms: %v", p)
	}
}

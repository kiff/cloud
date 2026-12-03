package profile

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"testing"
)

// Every language has every field, and nothing but the counted phrase's
// closing mark may be empty (Thai ends it with nothing).
func TestEveryLanguageHasEveryPhrase(t *testing.T) {
	for lang, p := range phrases {
		v := reflect.ValueOf(p)
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if v.Field(i).String() == "" && name != "CountedEnd" {
				t.Errorf("%s: %s is empty", lang, name)
			}
		}
	}
}

var verb = regexp.MustCompile(`%\[\d\][sd]`)

// Each language uses exactly the arguments English does, so a translation
// can't drop the vendor, the sites or the amount, or add one that isn't
// there.
func TestEveryPhraseTakesEnglishsArguments(t *testing.T) {
	en := reflect.ValueOf(phrases["en"])
	for lang, p := range phrases {
		v := reflect.ValueOf(p)
		for i := 0; i < v.NumField(); i++ {
			want := verbs(en.Field(i).String())
			if got := verbs(v.Field(i).String()); !slices.Equal(got, want) {
				t.Errorf("%s: %s takes %v, English takes %v", lang, v.Type().Field(i).Name, got, want)
			}
		}
	}
}

func verbs(s string) []string {
	vs := verb.FindAllString(s, -1)
	slices.Sort(vs)
	return slices.Compact(vs)
}

// English is byte for byte what render writes today, so a card already
// signed in English renders the same once render reads this table.
func TestEnglishIsWhatRenderWrites(t *testing.T) {
	en := phrases["en"]
	for _, c := range []struct{ got, want string }{
		{fmt.Sprintf(en.Reads, "T", "V"), "T: reads from V, changes nothing."},
		{fmt.Sprintf(en.Drafts, "T", "V"), "T: makes a draft in V. Nothing leaves until it's approved."},
		{fmt.Sprintf(en.Sends, "T", "V"), "T: sends a message through V."},
		{fmt.Sprintf(en.Writes, "T", "V"), "T: writes in V."},
		{fmt.Sprintf(en.RecordsMoney, "T", "V"), "T: records money in V. It doesn't pay out or charge."},
		{fmt.Sprintf(en.MovesMoney, "T", "V"), "T: moves money through V. It pays out or charges."},
		{fmt.Sprintf(en.OpensPages, "T", "V"), "T: opens pages on V."},
		{fmt.Sprintf(en.Batch, "T"), "T: can act on several at once."},
		{fmt.Sprintf(en.AskEachCall, "T"), "T: every call waits for your approval, whatever a Card allows."},
		{fmt.Sprintf(en.DraftsOutside, "T"), "T: its drafts can reach people outside your company once sent."},
		{fmt.Sprintf(en.Outside, "T"), "T: can reach people outside your company."},
		{fmt.Sprintf(en.Scope, "T", "page"), `T: a Card's "Only for" can name which page it acts on.`},
		{fmt.Sprintf(en.Counts, "T", fmt.Sprintf(en.CountedIn, "EUR")+fmt.Sprintf(en.FromRead, "V")+fmt.Sprintf(en.Decimal, 2)+en.CountedEnd),
			"T: counted in EUR, from what V says the amount is, read as a decimal with up to 2 places."},
		{fmt.Sprintf(en.CountedInVendorCurrency, "V"), "counted in the currency V reports"},
		{fmt.Sprintf(en.CountsFromCheckout, "T", "EUR"), "T: counted in EUR, from the connection server's signed read of its checkout."},
		{fmt.Sprintf(en.ChecksAmount, "T", "V"), "T: after each call, KIFF reads it back from V to check the amount."},
		{fmt.Sprintf(en.ChecksEffect, "T", "V"), "T: after each call, KIFF reads it back from V to check it took effect."},
		{fmt.Sprintf(en.NotSaidBack, "T", "V"), "T: V doesn't say back what it used, so KIFF counts what the taf asked for."},
		{fmt.Sprintf(en.LostYouConfirm, "T", "V"), "T: if V's answer is lost, you confirm whether it went through; until then it stays counted."},
		{fmt.Sprintf(en.LostUntilYouSay, "T"), "T: if an answer is lost, KIFF can't check whether it happened, so it stays counted until you say."},
		{fmt.Sprintf(en.Lost, "T"), "T: if an answer is lost, KIFF can't check whether it happened, so it stays counted."},
		{fmt.Sprintf(en.NoEffect, "T", "V", "404"+en.Or+"409"), "T: when V refuses it with 404 or 409, the Card gets that room back. V's docs say nothing happened then."},
		{fmt.Sprintf(en.Probation, "T", ProbationCalls), "T: not tried with a test account, so you confirm its first 3 outcomes."},
		{fmt.Sprintf(en.UnpinnedAPI, "V"), "V's API isn't pinned to a version, so KIFF checks it daily."},
		{fmt.Sprintf(en.UnpinnedServer, "V"), "V's server isn't pinned to a version, so KIFF checks it daily."},
	} {
		if c.got != c.want {
			t.Errorf("got  %q\nwant %q", c.got, c.want)
		}
	}
}

// The probation line is written for its count in every language (plural
// forms differ: 3 is "few" in some). A new count needs each language read
// again.
func TestProbationIsWrittenForThree(t *testing.T) {
	if ProbationCalls != 3 {
		t.Fatalf("ProbationCalls is %d; the Probation phrases are written for 3", ProbationCalls)
	}
}

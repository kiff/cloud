package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// unprovedTools: a Card that opens a tool whose write no review proves.
// "subscribe" is irreversible because nothing says what it does; "finalise"
// because its reviewed table says it can't be undone.
var unprovedTools = classedTools{
	"subscribe": {Class: mandate.ClassIrreversible, Unproved: true},
	"finalise":  {Class: mandate.ClassIrreversible},
	"refund":    {Class: mandate.ClassMoney},
}

func openingCard() map[string]any {
	grant := func(action string) map[string]any {
		return map[string]any{"action": action, "title": action, "opens": []any{map[string]any{"class": mandate.ClassIrreversible}}}
	}
	return map[string]any{"grants": []any{grant("subscribe"), grant("finalise")}}
}

// An irreversible opening on a tool whose write no review proves reads that
// its app doesn't say what it does, in each of KIFF's Card languages, and
// one whose review says it can't be undone keeps saying so. Swapping the
// two lines fails here.
func TestAnUnprovedToolsOpeningSaysItsAppDoesntSay(t *testing.T) {
	h := &MandatesHandler{titles: unprovedTools}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	unproved := h.unprovedTools(r, "t1")
	if !unproved["subscribe"] || unproved["finalise"] || unproved["refund"] || len(unproved) != 1 {
		t.Fatalf("unproved tools: %v", unproved)
	}
	for _, l := range words.All {
		w := words.Of(l)
		if w.OpensUnproved == "" || w.OpensUnproved == w.OpensIrreversible {
			t.Fatalf("%s: OpensUnproved %q", l, w.OpensUnproved)
		}
		shown := openingCard()
		withOwnLines(shown, cardTools{unproved: unproved}, w)
		lines, _ := shown["lines"].([]string)
		at := func(s string) int { return slices.Index(lines, s) }
		u, i := at(w.OpensUnproved), at(w.OpensIrreversible)
		if u < 0 || i < 0 || u > i || slices.Contains(lines[u+1:], w.OpensUnproved) {
			t.Errorf("%s: the unproved tool's opening, then the reviewed one's, each once: %q", l, lines)
		}
		// Shown with no unproved tools recorded, each reads as any
		// irreversible opening, never the other way round.
		plain := openingCard()
		withOwnLines(plain, cardTools{}, w)
		if got, _ := plain["lines"].([]string); slices.Contains(got, w.OpensUnproved) {
			t.Errorf("%s: an opening read as unproved with no tools known: %q", l, got)
		}
	}
}

// unreadableClasses is an account whose tools' classes can't be read.
type unreadableClasses struct{ classedTools }

func (unreadableClasses) ToolClasses(context.Context, string) (map[string]tooloutcome.ToolClass, error) {
	return nil, errors.New("gateway.tools unreadable")
}

// When the tools' classes can't be read, KIFF can't tell what any tool's
// write does: every irreversible opening reads that its app doesn't say,
// on the Card's lines and in the widening before the fingerprint, never
// only that it can't be undone. Wording them as any irreversible opening,
// as before, fails here.
func TestUnreadableClassesWordEveryOpeningAsUnproved(t *testing.T) {
	h := &MandatesHandler{titles: unreadableClasses{}, logger: testLogger()}
	if _, read := h.toolClassesRead(httptest.NewRequest(http.MethodGet, "/", nil), "t1"); read {
		t.Fatal("classes that failed to read were taken as read")
	}
	for _, l := range words.All {
		w := words.Of(l)
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", string(l))
		shown := openingCard()
		withOwnLines(shown, cardTools{unproved: h.unprovedTools(r, "t1")}, w)
		lines, _ := shown["lines"].([]string)
		if n := len(slices.DeleteFunc(slices.Clone(lines), func(s string) bool { return s != w.OpensUnproved })); n != 2 || slices.Contains(lines, w.OpensIrreversible) {
			t.Errorf("%s: both openings read as unproved, none as merely irreversible: %q", l, lines)
		}
		ws := []cardWidening{{Card: "c1", Widening: mandate.OpensOnNew(mandate.Mandate{ID: "c1",
			Grants: []mandate.Grant{{Action: "finalise", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}})[0]}}
		if got := widenWords(string(l), h.categoryWords(r, "t1", ws)); got[0].Format != mandate.UnprovedFormat {
			t.Errorf("%s: the widening reads %q with the classes unread", l, got[0].Format)
		}
	}
	// A money opening is never reworded: it says what it does already.
	money := mandate.Opening{Class: mandate.ClassMoney}
	ws := []cardWidening{{Card: "c1", Widening: mandate.Widening{Kind: "opens", Words: "Lets refund move money", Action: "refund", Opening: &money}}}
	if got := h.categoryWords(httptest.NewRequest(http.MethodGet, "/", nil), "t1", ws); got[0].Words != "Lets refund move money" {
		t.Errorf("a money opening changed: %q", got[0].Words)
	}
}

// The line is a sentence about what KIFF doesn't know, the same for every
// tool: it takes no argument, so no tool's or app's name can be put in it,
// and it names none of the Card's own.
func TestTheUnprovedLineNamesNoToolOrApp(t *testing.T) {
	for _, l := range words.All {
		w := words.Of(l)
		for _, s := range []string{w.OpensUnproved, mandate.UnprovedFormat} {
			if strings.ContainsAny(strings.ReplaceAll(s, "%s", ""), "%{}") {
				t.Errorf("%s: a placeholder in %q", l, s)
			}
		}
		if strings.Count(mandate.UnprovedFormat, "%") != 1 {
			t.Errorf("the widening takes the action only: %q", mandate.UnprovedFormat)
		}
		shown := openingCard()
		withOwnLines(shown, cardTools{unproved: map[string]bool{"subscribe": true}}, w)
		for _, line := range shown["lines"].([]string) {
			if strings.HasPrefix(line, w.OpensUnproved) && line != w.OpensUnproved {
				t.Errorf("%s: the opening line carries more than its sentence: %q", l, line)
			}
		}
		for _, name := range []string{"subscribe", "finalise", "stripe", "Stripe"} {
			if strings.Contains(w.OpensUnproved, name) {
				t.Errorf("%s: %q names %s", l, w.OpensUnproved, name)
			}
		}
	}
}

// The widening the owner reads before the fingerprint says the same: an
// unproved tool's opening reads UnprovedFormat, in the reader's language;
// a reviewed irreversible one and a money one keep their own.
func TestAnUnprovedToolsWideningSaysItsAppDoesntSay(t *testing.T) {
	h := &MandatesHandler{titles: unprovedTools}
	opening := func(action, class string) cardWidening {
		o := mandate.Opening{Class: class}
		return cardWidening{Card: "c1", Widening: mandate.OpensOnNew(mandate.Mandate{ID: "c1",
			Grants: []mandate.Grant{{Action: action, Opens: []mandate.Opening{o}}}})[0]}
	}
	for _, l := range words.All {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", string(l))
		ws := []cardWidening{opening("subscribe", mandate.ClassIrreversible), opening("finalise", mandate.ClassIrreversible), opening("refund", mandate.ClassMoney)}
		got := widenWords(string(l), h.categoryWords(r, "t1", ws))
		if got[0].Format != mandate.UnprovedFormat || got[1].Format != "Lets %s do what can't be undone" || got[2].Format != "Lets %s move money" {
			t.Fatalf("%s: formats %q, %q, %q", l, got[0].Format, got[1].Format, got[2].Format)
		}
		english := mandate.English(mandate.UnprovedFormat, []any{"subscribe"})
		want, ok := words.WideningIn(l, mandate.UnprovedFormat, []any{"subscribe"})
		if l == words.EN && !ok {
			want = english
		} else if !ok || (l != words.EN && want == english) {
			t.Errorf("%s: no words for the unproved widening: %q", l, want)
		}
		if got[0].Words != want || !strings.Contains(got[0].Words, "subscribe") {
			t.Errorf("%s: the unproved widening reads %q, want %q", l, got[0].Words, want)
		}
	}
	// A scoped opening keeps its scope on the unproved line.
	o := mandate.Opening{Class: mandate.ClassIrreversible, Argument: "plan", Value: "pro"}
	w := mandate.Widening{Kind: "opens", Action: "subscribe", Opening: &o}.Unproved()
	if w.Words != "Lets subscribe do what its app doesn't say: it could charge you, send, delete or share, maybe for good (only plan pro)" {
		t.Errorf("scoped: %q", w.Words)
	}
	money := mandate.Opening{Class: mandate.ClassMoney}
	if m := (mandate.Widening{Kind: "opens", Words: "Lets refund move money", Action: "refund", Opening: &money}).Unproved(); m.Words != "Lets refund move money" {
		t.Errorf("a money opening changed: %q", m.Words)
	}
}

// The class KIFF reads for a tool carries Unproved only from the gateway's
// record (class_unproved); the batch preview's classes never set it.
var _ = tooloutcome.ToolClass{Unproved: true}

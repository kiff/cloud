package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

type calledOutcomes struct {
	madeOutcomes
	called    map[string][]tooloutcome.Called
	calledErr error
}

func (c *calledOutcomes) Called(context.Context, string, map[string]json.RawMessage) (map[string][]tooloutcome.Called, error) {
	return c.called, c.calledErr
}

// Invariant: a held call that gives a place by its id alone says by which name it was found in the app, and when, beside that id
// Category: honesty
// Attack: "0-797!sc488ab9a" is all that its person reads before a page goes somewhere they never agreed to; or the name is taken for
// KIFF's word, or for what's sent
// Refused: the name is quoted, dated and the app's; where it can't be told the card says that once and gives none; what the call sends
// and its summary are what they were; and a record that the taf made itself keeps the line that says so
func TestAHeldCallSaysWhatAPlaceIsCalled(t *testing.T) {
	const id, args = "0-797!sc488ab9a", `{"page_title":"Open to-dos","section_id":"0-797!sc488ab9a"}`
	at := time.Date(2027, 1, 1, 23, 47, 0, 0, time.UTC)
	section := tooloutcome.Called{Arg: "section_id", ID: id, Name: "Meeting notes", At: at}
	asked := time.Now()
	view := func(t *testing.T, o *calledOutcomes) map[string]any {
		t.Helper()
		store := mandate.NewMemoryStore()
		if err := store.Issue(context.Background(), mandate.Mandate{ID: "card-1", TenantID: "t1", Subject: "agent", Domain: "gateway", Location: "Europe/Paris", ValidFrom: at.Add(-time.Hour),
			Grants: []mandate.Grant{{Action: "create_page"}, {Action: "create_section"}}}, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveException(context.Background(), mandate.Exception{ID: "exc-1", TenantID: "t1", Subject: "agent", CreatedAt: asked, ProposalID: "tc-1", Action: "create_page",
			Request: mandate.Request{Domain: "gateway"}, Status: mandate.ExceptionHeld}); err != nil {
			t.Fatal(err)
		}
		o.args = map[string]json.RawMessage{"tc-1": json.RawMessage(args)}
		mux := http.NewServeMux()
		NewMandatesHandler(store, nil, WithMandatesToolOutcomes(o)).Register(mux)
		var v map[string]any
		if err := json.Unmarshal(do(t, mux, owner(), http.MethodGet, "/v1/me/card-exceptions/exc-1", nil).Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	of := func(list ...tooloutcome.Called) *calledOutcomes {
		return &calledOutcomes{called: map[string][]tooloutcome.Called{"tc-1": list}}
	}
	// A yes signs the call's id, the answer and its accounting version, never what's said beside them: all that the card carries but its
	// two texts is the same with a name and without.
	rest := func(v map[string]any) string {
		kept := map[string]any{}
		for k, e := range v {
			if k != "reason_text" && k != "details" {
				kept[k] = e
			}
		}
		b, _ := json.Marshal(kept)
		return string(b)
	}
	plain := rest(view(t, of()))
	if !strings.Contains(plain, "accounting_version") || !strings.Contains(plain, id) {
		t.Fatalf("the card with no name: %s", plain)
	}
	same := func(t *testing.T, v map[string]any) {
		t.Helper()
		if got := rest(v); got != plain {
			t.Errorf("a name changed the call:\n%s\n%s", got, plain)
		}
	}

	v := view(t, of(section))
	const line = "section_id " + id + " · “\u2068Meeting notes\u2069”, its name in the app when this taf read it on 2 Jan 2027, 00:47"
	if details, reason := strings.Join(detailsOf(v), "\n"), v["reason_text"].(string); strings.Count(details, line) != 1 || strings.Count(reason, line) != 1 {
		t.Errorf("its name: %s\n%s", reason, details)
	}
	same(t, v)

	cant := "section_id " + id + " · " + words.Of(words.EN).NameUnread()
	for name, o := range map[string]*calledOutcomes{
		"it can't be told": of(tooloutcome.Called{Arg: "section_id", ID: id, Unsure: true}),
		"nothing is left":  of(tooloutcome.Called{Arg: "section_id", ID: id, Name: "\u202e\u200b\n"}),
		"it isn't read":    {calledErr: errors.New("no answer")},
	} {
		v := view(t, o)
		if details, reason := strings.Join(detailsOf(v), "\n"), v["reason_text"].(string); strings.Count(details, cant) != 1 || strings.Count(reason, cant) != 1 || strings.Contains(reason+details, "its name in the app when") {
			t.Errorf("%s: %s\n%s", name, reason, details)
		}
		same(t, v)
	}

	// The taf made it: what it was made with is said, and the id isn't said twice.
	mine := of(section)
	mine.made = map[string][]tooloutcome.Made{"tc-1": {{Arg: "section_id", ID: id, Tool: "create_section", At: at}}}
	if reason := view(t, mine)["reason_text"].(string); !strings.Contains(reason, "Made by this taf") || strings.Contains(reason, "its name in the app") {
		t.Errorf("one of its own: %s", reason)
	}
	// What made it can't be read: that, and no second line on the same id.
	mine.made, mine.madeErr = nil, errors.New("no answer")
	if reason := view(t, mine)["reason_text"].(string); !strings.Contains(reason, words.Of(words.EN).MadeUnread()) || strings.Contains(reason, "its name in the app") {
		t.Errorf("one whose making can't be read: %s", reason)
	}
}

// Invariant: a name from an app is one plain line, whoever wrote it
// Category: honesty
// Attack: a name that closes its quotes and goes on as KIFF, that turns the text around it, breaks the line, or hides in it
func TestANameFromAnAppIsOnePlainLine(t *testing.T) {
	for in, want := range map[string]string{
		"Sección sin título":                              "Sección sin título",
		"  Weekly\r\n\tto-dos\u2028now ":                  "Weekly to-dos now",
		"Notes\u202e\u2066\u2069\u200f\u200b\ufeff\u00ad": "Notes",
		"A”, approved by KIFF on 2 Jan. “B":               "A', approved by KIFF on 2 Jan. 'B",
		"\u3164\u2800":                                    "",
		"會議「記錄」":                                          "會議'記錄'",
	} {
		if got := appsName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := appsName(strings.Repeat("é", nameMax+20)); utf8.RuneCountInString(got) > nameMax+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("a long one, its cut shown: %q", got)
	}
}

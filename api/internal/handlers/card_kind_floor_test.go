package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// A kind below the tool's stored floor is refused; one at it or above, or
// on a tool with no class stored yet, is kept. A tool with no floor stored
// (a row the gateway hasn't written again since the column came) floors at
// its own class, never lower.
func TestAKindBelowTheStoredFloorIsRefused(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"guessed": {Class: "irreversible", Floor: "write"},
		"table":   {Class: "irreversible", Floor: "irreversible"},
		"older":   {Class: "delete"},
		"refund":  {Class: "money", Floor: "money"},
	}
	for _, c := range []struct {
		action, kind string
		refused      bool
	}{
		{"guessed", "write", false},
		{"guessed", "delete", false},
		{"table", "write", true},
		{"table", "irreversible", false},
		{"older", "irreversible", true},
		{"older", "delete", false},
		{"refund", "delete", true},
		{"unconnected", "write", false},
		{"table", "", false},
	} {
		m := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: c.action, Kind: c.kind}}}
		if msg := kindBelowFloor(m, classes); (msg != "") != c.refused {
			t.Errorf("%s as %q: %q", c.action, c.kind, msg)
		}
	}
	// As shown on a draft: a guessed tool's class above its floor, a known one's
	// equal; another domain's Card and a tool not stored show neither.
	shown := map[string]any{"domain": "gateway", "grants": []any{
		map[string]any{"action": "guessed"}, map[string]any{"action": "table"}, map[string]any{"action": "unconnected"}}}
	withKindFloors(shown, classes)
	g := jsonObjects(shown["grants"])
	if g[0]["tool_class"] != "irreversible" || g[0]["kind_floor"] != "write" || g[1]["tool_class"] != "irreversible" || g[1]["kind_floor"] != "irreversible" ||
		g[2]["tool_class"] != nil || g[2]["kind_floor"] != nil {
		t.Errorf("shown: %v", g)
	}
	// And what each may be signed as, from that floor: the apps offer these, no more.
	if !slices.Equal(jsonStrs(g[0]["kind_choices"]), []string{"write", "irreversible", "delete"}) ||
		!slices.Equal(jsonStrs(g[1]["kind_choices"]), []string{"irreversible", "delete"}) || g[2]["kind_choices"] != nil {
		t.Errorf("kind_choices as shown: %v", g)
	}
	other := map[string]any{"domain": "orders", "grants": []any{map[string]any{"action": "guessed"}}}
	if withKindFloors(other, classes); jsonObjects(other["grants"])[0]["kind_floor"] != nil {
		t.Errorf("another domain's Card shows a floor: %v", other)
	}
	if (tooloutcome.ToolClass{Class: "delete"}).KindFloor() != "delete" {
		t.Error("a tool with no floor stored floors below its class")
	}
}

// A draft whose Card signs a kind below its tool's floor is refused when
// it's submitted, in words that say the floor; one at the floor is taken,
// and its grant as shown carries its tool's class and kind_floor, so the app offers only the
// kinds KIFF keeps. The same Card issued directly is refused the same way,
// and when the tools' classes can't be read a kind isn't taken unchecked.
// Category: authority
// Attack: a Card signs a tool a lower kind than the gateway would ever let a call have, so its words promise less than the call asks
// Refused: the Card is refused at submit and at issue with the floor named
func TestADraftsKindIsHeldToTheToolsFloor(t *testing.T) {
	// A delete the gateway floors at delete (its app marks it destructive):
	// a draft fills no openings for it, so its submit needs no digest.
	tools := classedTools{"refund": {Class: "delete", Floor: "delete"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	withKind := func(id, kind string) map[string]any {
		c := card(id, "rae")
		c["grants"].([]map[string]any)[0]["kind"] = kind
		return c
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "irreversible")}})
	if msg, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "refund's kind is irreversible") || !strings.Contains(msg, "(delete)") {
		t.Fatalf("a kind below the floor: %d %v", code, out)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "delete")}})
	if code != http.StatusCreated {
		t.Fatalf("a kind at the floor: %d %v", code, out)
	}
	cards, _ := out["cards"].([]any)
	if len(cards) != 1 {
		t.Fatalf("shown: %v", out)
	}
	grants := jsonObjects(cards[0].(map[string]any)["grants"])
	if len(grants) != 1 || grants[0]["kind_floor"] != "delete" || grants[0]["tool_class"] != "delete" {
		t.Errorf("the grant as shown: %v", grants)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", withKind("rae-direct", "irreversible")); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "below the lowest") {
		t.Errorf("issued directly below the floor: %d %s", rr.Code, rr.Body.String())
	}

	blind := newDraftRig(t, WithMandatesToolTitles(unreadableClasses{}))
	if code, out := blind.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "irreversible")}}); code != http.StatusServiceUnavailable {
		t.Errorf("a kind with the classes unread: %d %v", code, out)
	}
	if code, out := blind.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}}); code != http.StatusCreated {
		t.Errorf("a Card with no kind and the classes unread: %d %v", code, out)
	}
}

// A preview's tools can't send a floor stricter than their own class, or one
// that isn't a class; none sent is the class itself.
func TestAPreviewsFloorIsNoStricterThanItsClass(t *testing.T) {
	const contract = refundCentsYAML
	for _, c := range []struct {
		class, floor string
		ok           bool
		want         string
	}{
		{"irreversible", "write", true, "write"},
		{"irreversible", "", true, "irreversible"},
		{"write", "irreversible", false, ""},
		{"irreversible", "sometimes", false, ""},
	} {
		o, status, msg := overlayFor(admin(), contract, nil, map[string]overlayClass{"refund": {Class: c.class, Floor: c.floor}})
		if (status == 0) != c.ok || (c.ok && o.classes["refund"].Floor != c.want) {
			t.Errorf("%s floored at %q: %d %q %+v", c.class, c.floor, status, msg, o)
		}
	}
}

// A draft never carries a kind below its tool's class, whoever submits it:
// only the person lowers one, on their own signed change of the Card, which
// is held to the floor alone.
func TestKindBelowClassIsReadAgainstTheStoredClass(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"guessed": {Class: "irreversible", Floor: "write"},
		"read":    {Class: "read", Floor: "read"},
	}
	for _, c := range []struct {
		action, kind string
		refused      bool
	}{
		{"guessed", "write", true},
		{"guessed", "irreversible", false},
		{"guessed", "delete", false},
		{"read", "write", false},
		{"unconnected", "write", false},
		{"guessed", "", false},
	} {
		m := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: c.action, Kind: c.kind}}}
		if msg := kindBelowClass(m, classes); (msg != "") != c.refused {
			t.Errorf("%s as %q: %q", c.action, c.kind, msg)
		}
	}
}

// An agent's draft that lowers a name-guessed tool's kind is refused, at
// submit and at preview, naming the class; the same lowered kind on the
// owner's own signed Card is taken, held to the floor alone. A draft at the
// class is taken.
// Category: authority
// Attack: a drafter lowers a guessed tool's kind, so the person signs a Card whose lowering they never made
// Refused: every draft path refuses a kind below the tool's stored class; only the owner's signed change lowers one, to the floor
func TestADraftNeverLowersAKind(t *testing.T) {
	// A guessed delete: its floor is one step down. A draft fills no openings
	// for a delete, so its submit needs no digest.
	tools := classedTools{"refund": {Class: "delete", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	withKind := func(id, kind string) map[string]any {
		c := card(id, "rae")
		c["grants"].([]map[string]any)[0]["kind"] = kind
		return c
	}
	for _, by := range []auth.Identity{agentKey("setup-agent", ""), admin()} {
		code, out := r.submit(by, map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "irreversible")}})
		if msg, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "below its class (delete)") {
			t.Errorf("a draft below the class, by %s: %d %v", by.Subject, code, out)
		}
	}
	rr := doApproved(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts/preview",
		map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "irreversible")}})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "below its class") {
		t.Errorf("a preview below the class: %d %s", rr.Code, rr.Body.String())
	}
	if code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withKind("rae-refund", "delete")}}); code != http.StatusCreated {
		t.Errorf("a draft at the class: %d %v", code, out)
	}
	own := withKind("rae-own", "irreversible")
	own["kinds_said"] = kindsSaid("rae-own", []kindOf{{"refund", "irreversible", "delete", ""}})
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", own); rr.Code != http.StatusCreated {
		t.Errorf("the owner's own signed Card, lowered to the floor: %d %s", rr.Code, rr.Body.String())
	}
}

// A grant finds its tool's class as a call finds its grant, whatever the
// case of the name: REFUND and Refund are held to refund's class and floor,
// at submit and at preview, and shown with them. Two stored tools that differ
// only in case give the stricter.
// Category: authority
// Attack: a drafter writes the tool's name in another case so the class lookup misses and its lowered kind is drafted
// Refused: the class is found case-folded, so the draft below it is refused
func TestTheKindChecksFindTheToolInAnyCase(t *testing.T) {
	tools := classedTools{"refund": {Class: "delete", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	named := func(id, action, kind string) map[string]any {
		c := card(id, "rae")
		g := c["grants"].([]map[string]any)[0]
		g["action"], g["kind"] = action, kind
		return c
	}
	for _, action := range []string{"REFUND", "Refund"} {
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{named("rae-refund", action, "irreversible")}})
		if msg, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "below its class (delete)") {
			t.Errorf("%s below the class at submit: %d %v", action, code, out)
		}
		rr := doApproved(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts/preview",
			map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{named("rae-refund", action, "irreversible")}})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "below its class") {
			t.Errorf("%s below the class at preview: %d %s", action, rr.Code, rr.Body.String())
		}
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", named("rae-"+action, action, "write")); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "below the lowest") {
			t.Errorf("%s below the floor at issue: %d %s", action, rr.Code, rr.Body.String())
		}
	}
	shown := map[string]any{"domain": "gateway", "grants": []any{map[string]any{"action": "REFUND"}}}
	withKindFloors(shown, tools)
	if g := jsonObjects(shown["grants"])[0]; g["tool_class"] != "delete" || g["kind_floor"] != "irreversible" {
		t.Errorf("REFUND as shown: %v", g)
	}
	twins := map[string]tooloutcome.ToolClass{"Pay": {Class: "write", Floor: "write"}, "pay": {Class: "money", Floor: "money"}}
	for _, name := range []string{"PAY", "Pay", "pay"} {
		if tc, ok := toolClassOf(twins, name); !ok || tc.Class != "money" {
			t.Errorf("%s, of two tools apart only in case: %+v %v", name, tc, ok)
		}
	}
	// The looser twin named exactly: its draft is still held to the stricter.
	twinTools := classedTools{"Refund": {Class: "write", Floor: "write"}, "refund": {Class: "delete", Floor: "irreversible"}}
	tr := newDraftRig(t, WithMandatesToolTitles(twinTools))
	if code, out := tr.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{named("rae-refund", "Refund", "irreversible")}}); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "below its class (delete)") {
		t.Errorf("the looser twin, named exactly, drafted below the stricter: %d %v", code, out)
	}
}

// The draft check never lets a kind through unchecked: when the tools'
// classes can't be read, a drafted kind is answered 503, and a Card with no
// kind isn't held up by it.
func TestTheDraftCheckRefusesAKindItCantCheck(t *testing.T) {
	h := &MandatesHandler{titles: unreadableClasses{}, logger: testLogger()}
	req := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts", nil)
	kinded := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "refund", Kind: "irreversible"}}}
	if status, msg := h.draftKindRefusal(req, "t1", kinded, kindSigned(nil, time.Now())); status != http.StatusServiceUnavailable || !strings.Contains(msg, "can't be checked") {
		t.Errorf("a kind with the classes unread: %d %q", status, msg)
	}
	plain := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "refund"}}}
	if status, msg := h.draftKindRefusal(req, "t1", plain, kindSigned(nil, time.Now())); status != 0 {
		t.Errorf("a Card with no kind, the classes unread: %d %q", status, msg)
	}
}

// A kind the owner lowered reads so on the Card's own lines, in KIFF's
// words, from the signed kind and the stored class alone: a write "can be
// undone", a delete lowered to irreversible "only changes, it doesn't
// delete", each with what KIFF then does with the tool. A kind at the class
// or stricter, or a tool with no class read, has none.
func TestALoweredKindSaysSoOnTheCard(t *testing.T) {
	w := words.Of(words.EN)
	for _, c := range []struct {
		name string
		g    cardwords.Grant
		card cardwords.Card
		want string
	}{
		{"a write from irreversible", cardwords.Grant{Action: "add_label", Title: "Add a label", Kind: "write", Class: "irreversible"}, cardwords.Card{},
			"You said “Add a label” can be undone. It runs on its own, for this job."},
		{"a write on a Card that asks each call", cardwords.Grant{Action: "add_label", Title: "Add a label", Kind: "write", Class: "irreversible"},
			cardwords.Card{OnExceed: mandate.OnExceedOwner, Aggregates: []cardwords.Aggregate{{Quantity: "count", Limit: 0, Window: "calendar_day"}}},
			"You said “Add a label” can be undone. It asks you each time."},
		{"irreversible from delete, unopened", cardwords.Grant{Action: "archive", Title: "Archive a conversation", Kind: "irreversible", Class: "delete"}, cardwords.Card{},
			"You said “Archive a conversation” only changes, it doesn't delete. It asks you each time."},
		{"irreversible from delete, opened", cardwords.Grant{Action: "archive", Title: "Archive a conversation", Kind: "irreversible", Class: "delete",
			Opens: []cardwords.Opening{{Class: "irreversible"}}}, cardwords.Card{},
			"You said “Archive a conversation” only changes, it doesn't delete. It runs on its own, for this job."},
		{"irreversible from delete, opened on one value", cardwords.Grant{Action: "archive", Title: "Archive a conversation", Kind: "irreversible", Class: "delete",
			Opens: []cardwords.Opening{{Class: "irreversible", Argument: "status", Value: "done"}}}, cardwords.Card{},
			"You said “Archive a conversation” only changes, it doesn't delete. It asks you each time."},
		{"at the class", cardwords.Grant{Action: "archive", Title: "Archive a conversation", Kind: "delete", Class: "delete"}, cardwords.Card{}, ""},
		{"stricter", cardwords.Grant{Action: "add_label", Title: "Add a label", Kind: "delete", Class: "irreversible"}, cardwords.Card{}, ""},
		{"no class read", cardwords.Grant{Action: "add_label", Title: "Add a label", Kind: "write"}, cardwords.Card{}, ""},
	} {
		c.card.Grants = []cardwords.Grant{c.g}
		lines, err := cardwords.Lines(c.card, nil, w)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := ""
		for _, l := range lines {
			if strings.HasPrefix(l, "You said") {
				got = l
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q (lines %q)", c.name, got, c.want, lines)
		}
	}
	// Every language words both lowerings.
	for _, l := range words.All {
		for _, g := range []cardwords.Grant{{Action: "a", Kind: "write", Class: "delete"}, {Action: "a", Kind: "irreversible", Class: "delete"}} {
			if lines, err := cardwords.Lines(cardwords.Card{Grants: []cardwords.Grant{g}}, nil, words.Of(l)); err != nil || len(lines) != 2 {
				t.Errorf("%s, %s from %s: %q %v", l, g.Kind, g.Class, lines, err)
			}
		}
	}
}

// No line, no Card: a lowering KIFF has no "You said…" words for is never
// signed, on the owner's own Card either, and never worded in silence.
// Category: authority
// Attack: a Card lowers a kind KIFF has no line for, so the owner signs a lowering their Card's words don't say
// Refused: the Card is refused at issue, and its lines are an error, never lines without it
func TestALoweringWithNoWordsIsNoCard(t *testing.T) {
	if cardwords.Worded("irreversible", "money") || cardwords.Worded("delete", "money") {
		t.Error("a lowering from money has words")
	}
	if !cardwords.Worded("write", "irreversible") || !cardwords.Worded("irreversible", "delete") || !cardwords.Worded("delete", "delete") || !cardwords.Worded("write", "") {
		t.Error("a worded lowering, or none, reads unworded")
	}
	if _, err := cardwords.Lines(cardwords.Card{Grants: []cardwords.Grant{{Action: "pay", Kind: "irreversible", Class: "money"}}}, nil, words.Of(words.EN)); err == nil {
		t.Error("a lowering with no words was worded")
	}
	classes := map[string]tooloutcome.ToolClass{"pay": {Class: "money", Floor: "irreversible"}}
	m := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "pay", Kind: "irreversible"}}}
	if msg := kindUnworded(m, classes); !strings.Contains(msg, "no words") {
		t.Errorf("unworded: %q", msg)
	}
	m.Grants[0].Kind = "money"
	if msg := kindUnworded(m, classes); msg != "" {
		t.Errorf("at the class: %q", msg)
	}
	// A kind on a tool with no class stored (being recorded again, or never)
	// can't be read as lowered or not, so it's no Card either; no kind is fine.
	for name, cs := range map[string]map[string]tooloutcome.ToolClass{
		"not stored":  {},
		"class empty": {"pay": {Class: "", Floor: ""}},
	} {
		m := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "pay", Kind: "write"}}}
		if msg := kindUnworded(m, cs); !strings.Contains(msg, "no class stored") {
			t.Errorf("%s: %q", name, msg)
		}
		m.Grants[0].Kind = ""
		if msg := kindUnworded(m, cs); msg != "" {
			t.Errorf("%s, no kind: %q", name, msg)
		}
	}
}

// The owner signs the lowering they read: a Card that lowers a kind is
// issued only with the kinds_said digest KIFF answers with its lines. A body
// that drops it, carries another Card's, or was read before the class moved
// is read again; the Card in force shows its digest so a reissue carries it.
// Category: authority
// Attack: a body drops the "You said…" line's digest, or carries a stale one, so a lowering is signed that the owner never read
// Refused: the issue is answered read_again unless kinds_said is KIFF's digest of the lowered kinds now
func TestALoweredKindIsIssuedOnlyWithItsWords(t *testing.T) {
	tools := classedTools{"refund": {Class: "delete", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	lowered := func(said string) map[string]any {
		c := card("rae-own", "rae")
		c["grants"].([]map[string]any)[0]["kind"] = "irreversible"
		if said != "" {
			c["kinds_said"] = said
		}
		return c
	}
	right := kindsSaid("rae-own", []kindOf{{"refund", "irreversible", "delete", ""}})
	for name, said := range map[string]string{
		"none":                       "",
		"another Card's":             kindsSaid("rae-other", []kindOf{{"refund", "irreversible", "delete", ""}}),
		"read against another class": kindsSaid("rae-own", []kindOf{{"refund", "irreversible", "money", ""}}),
		"read before it was lowered": "sha256:" + strings.Repeat("0", 64),
	} {
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", lowered(said)); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), errReadAgain) {
			t.Errorf("kinds_said %s: %d %s", name, rr.Code, rr.Body.String())
		}
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", lowered(right)); rr.Code != http.StatusCreated {
		t.Fatalf("with its words: %d %s", rr.Code, rr.Body.String())
	}
	// A Card that lowers nothing needs none.
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card("rae-plain", "rae")); rr.Code != http.StatusCreated {
		t.Errorf("no lowering: %d %s", rr.Code, rr.Body.String())
	}
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var out struct {
		Mandates []struct {
			ID        string   `json:"id"`
			Lines     []string `json:"lines"`
			KindsSaid string   `json:"kinds_said"`
		} `json:"mandates"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, m := range out.Mandates {
		switch m.ID {
		case "rae-own":
			seen++
			if m.KindsSaid != right || !slices.Contains(m.Lines, "You said “refund” only changes, it doesn't delete. It asks you each time.") {
				t.Errorf("in force: %q %q", m.KindsSaid, m.Lines)
			}
		case "rae-plain":
			seen++
			if m.KindsSaid != "" || slices.ContainsFunc(m.Lines, func(l string) bool { return strings.HasPrefix(l, "You said") }) {
				t.Errorf("no lowering in force: %q %q", m.KindsSaid, m.Lines)
			}
		}
	}
	if seen != 2 {
		t.Errorf("in force: %s", rr.Body.String())
	}
}

// No line, no Card, through the issue route itself: a floor that let a
// lowering through with no words (here, money floored at irreversible)
// still never issues it.
// Category: authority
// Attack: a floor changes so a lowering KIFF has no words for passes it, and the owner signs a Card that lowers in silence
// Refused: the issue route refuses it for its missing words, whatever the floor allows
func TestTheIssueRouteRefusesALoweringWithNoWords(t *testing.T) {
	tools := classedTools{"refund": {Class: "money", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	c := card("rae-pay", "rae")
	c["grants"].([]map[string]any)[0]["kind"] = "irreversible"
	c["kinds_said"] = kindsSaid("rae-pay", []kindOf{{"refund", "irreversible", "money", ""}})
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", c); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "no words") {
		t.Errorf("a lowering with no words, issued: %d %s", rr.Code, rr.Body.String())
	}
}

// The change sheet's preview: the edited terms in, the lines and the digest
// issue takes out, with nothing issued. A lowering previewed comes back with
// its "You said…" line and the kinds_said that issues it; one with no words
// is refused as issue refuses it; and a runtime key reads no preview.
// Category: authority
// Attack: an app signs a lowered kind it computed or guessed itself, so the digest no longer ties the signature to the words KIFF showed
// Refused: KIFF gives the digest with the lines it shows, the preview issues nothing, and a runtime credential is refused
func TestAPreviewShowsALoweringsWordsAndIssuesNothing(t *testing.T) {
	tools := classedTools{"refund": {Class: "delete", Floor: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	c := card("rae-own", "rae")
	c["grants"].([]map[string]any)[0]["kind"] = "irreversible"
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/preview", c)
	if rr.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rr.Code, rr.Body.String())
	}
	var got struct {
		ID        string   `json:"id"`
		Lines     []string `json:"lines"`
		KindsSaid string   `json:"kinds_said"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := kindsSaid("rae-own", []kindOf{{"refund", "irreversible", "delete", ""}})
	if got.ID != "rae-own" || got.KindsSaid != want || !slices.Contains(got.Lines, "You said “refund” only changes, it doesn't delete. It asks you each time.") {
		t.Fatalf("preview: %+v", got)
	}
	// Nothing was issued.
	list := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	if strings.Contains(list.Body.String(), "rae-own") {
		t.Fatalf("a preview issued a Card: %s", list.Body.String())
	}
	// The digest it gave is the one issue takes.
	c["kinds_said"] = got.KindsSaid
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", c); rr.Code != http.StatusCreated {
		t.Fatalf("issued with the preview's digest: %d %s", rr.Code, rr.Body.String())
	}
	// A Card that lowers nothing previews with no digest and no "You said".
	plain := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/preview", card("rae-plain", "rae"))
	if plain.Code != http.StatusOK || strings.Contains(plain.Body.String(), "kinds_said") || strings.Contains(plain.Body.String(), "You said") {
		t.Errorf("no lowering: %d %s", plain.Code, plain.Body.String())
	}
	// Below the floor, or a lowering with no words: refused as issue refuses it.
	low := card("rae-low", "rae")
	low["grants"].([]map[string]any)[0]["kind"] = "write"
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/preview", low); rr.Code != http.StatusBadRequest {
		t.Errorf("below the floor: %d %s", rr.Code, rr.Body.String())
	}
	// A runtime credential reads no preview.
	if rr := do(t, r.mux, runtimeKey(), http.MethodPost, "/v1/me/mandates/preview", c); rr.Code != http.StatusForbidden {
		t.Errorf("a runtime key: %d %s", rr.Code, rr.Body.String())
	}
}

// An editor previews only the Cards they may issue: one held by a taf
// another person made is refused at preview as at issue, with no lines and
// no digest. Without the editor rule, preview would word a Card its caller
// could never sign.
// Category: authority
// Attack: an editor previews a Card for someone else's taf to read its lines and digest
// Refused: the preview answers as issue does, 403, with nothing of the Card
func TestAPreviewKeepsTheEditorRule(t *testing.T) {
	tools := classedTools{"refund": {Class: "delete", Floor: "irreversible"}}
	made := agents.NewMemoryStore()
	for id, by := range map[string]string{"rae": "alice", "eds": "ed"} {
		if err := made.Create(context.Background(), agents.Agent{TenantID: "t1", ID: id, Kind: agents.KindTaf, CreatedAt: time.Now(), CreatedBy: by}); err != nil {
			t.Fatal(err)
		}
	}
	r := newDraftRig(t, WithMandatesToolTitles(tools), WithMandatesAgents(made))
	ed := auth.Identity{Subject: "ed", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	lowered := func(id, holder string) map[string]any {
		c := card(id, holder)
		c["grants"].([]map[string]any)[0]["kind"] = "irreversible"
		return c
	}
	for _, path := range []string{"/v1/me/mandates/preview", "/v1/me/mandates"} {
		c := lowered("rae-own", "rae")
		if path == "/v1/me/mandates" { // issue checks the digest first: given the right one, it's the editor rule that refuses
			c["kinds_said"] = kindsSaid("rae-own", []kindOf{{"refund", "irreversible", "delete", ""}})
		}
		rr := doApproved(t, r.mux, ed, http.MethodPost, path, c)
		if rr.Code != http.StatusForbidden || strings.Contains(rr.Body.String(), "kinds_said") || strings.Contains(rr.Body.String(), "You said") {
			t.Errorf("%s, another's taf: %d %s", path, rr.Code, rr.Body.String())
		}
	}
	// Their own taf's Card previews.
	if rr := doApproved(t, r.mux, ed, http.MethodPost, "/v1/me/mandates/preview", lowered("eds-own", "eds")); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "kinds_said") {
		t.Errorf("their own taf: %d %s", rr.Code, rr.Body.String())
	}
}

// classesOnce reads the tools' classes once and fails after: the account's
// classes became unreadable between the Card's checks and its words.
type classesOnce struct {
	classedTools
	reads *int
}

func (c classesOnce) ToolClasses(ctx context.Context, tenant string) (map[string]tooloutcome.ToolClass, error) {
	*c.reads++
	if *c.reads > 1 {
		return nil, errors.New("gateway.tools unreadable")
	}
	return c.classedTools, nil
}

// A preview never words a Card whose kinds it can't read: classes that
// can't be read when its lines are made answer 503, with no lines and no
// digest, as issue answers them, never lines that miss a lowering.
// Category: authority
// Attack: the classes go unreadable between the checks and the words, so a lowered kind is shown with no "You said…" line
// Refused: 503, nothing of the Card is answered
func TestAPreviewWithClassesUnreadableAnswersNothing(t *testing.T) {
	reads := 0
	r := newDraftRig(t, WithMandatesToolTitles(classesOnce{classedTools{"refund": {Class: "delete", Floor: "irreversible"}}, &reads}))
	c := card("rae-own", "rae")
	c["grants"].([]map[string]any)[0]["kind"] = "irreversible"
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/preview", c)
	if rr.Code != http.StatusServiceUnavailable || strings.Contains(rr.Body.String(), "kinds_said") || strings.Contains(rr.Body.String(), "lines") {
		t.Errorf("classes unreadable: %d %s", rr.Code, rr.Body.String())
	}
	if reads < 2 {
		t.Errorf("the classes were read %d times: the case never reached the words", reads)
	}
}

// A drafted grant says whether review says what its tool does (kind_known),
// and its tool's app, so the apps mark each kind known or guessed and name its
// app. Known only on the gateway's word: a tool with nothing stored shows
// neither, and a grant two stored tools meet (names that differ only in case)
// is known only when both are, with an app only when they share it.
func TestADraftedGrantSaysWhetherItsKindIsKnownAndItsApp(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"STRIPE_LIST_CHARGES": {Class: "read", Floor: "read", Known: true, App: "stripe"},
		"ACME_UPDATE_NOTE":    {Class: "write", Floor: "write", App: "acme"},
		"ACME_SYNC":           {Class: "irreversible", Floor: "irreversible", App: "acme"},
		"MIXED_tool":          {Class: "write", Floor: "write", Known: true, App: "one"},
		"MIXED_TOOL":          {Class: "write", Floor: "write", Known: false, App: "two"},
		"SAME_tool":           {Class: "read", Floor: "read", Known: true, App: "same"},
		"SAME_TOOL":           {Class: "read", Floor: "read", Known: true, App: "same"},
		"NO_APP_KNOWN_TOOL":   {Class: "read", Floor: "read", Known: true},
	}
	shown := map[string]any{"domain": "gateway", "grants": []any{
		map[string]any{"action": "STRIPE_LIST_CHARGES"}, map[string]any{"action": "ACME_UPDATE_NOTE"},
		map[string]any{"action": "ACME_SYNC"}, map[string]any{"action": "MIXED_TOOL"},
		map[string]any{"action": "SAME_TOOL"}, map[string]any{"action": "NO_APP_KNOWN_TOOL"},
		map[string]any{"action": "NOT_STORED"}}}
	withKindFloors(shown, classes)
	g := jsonObjects(shown["grants"])
	for i, want := range []struct {
		known any
		app   any
	}{{true, "stripe"}, {false, "acme"}, {false, "acme"}, {false, nil}, {true, "same"}, {true, nil}, {nil, nil}} {
		if g[i]["kind_known"] != want.known || g[i]["app"] != want.app {
			t.Errorf("%s: kind_known %v app %v, want %v %v", g[i]["action"], g[i]["kind_known"], g[i]["app"], want.known, want.app)
		}
	}
}

package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", withKind("rae-own", "irreversible")); rr.Code != http.StatusCreated {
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
	if status, msg := h.draftKindRefusal(req, "t1", kinded); status != http.StatusServiceUnavailable || !strings.Contains(msg, "can't be checked") {
		t.Errorf("a kind with the classes unread: %d %q", status, msg)
	}
	plain := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "refund"}}}
	if status, msg := h.draftKindRefusal(req, "t1", plain); status != 0 {
		t.Errorf("a Card with no kind, the classes unread: %d %q", status, msg)
	}
}

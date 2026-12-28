package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a limit for a day is counted where its person is, the line they sign says where, and it stays there
// Category: authority, truth
// Attack: the assistant says the place; a place said later moves a signed Card's day, so that a second day's limit starts
// Refused: from an agent's key it's dropped; a Card in force keeps its own, and a new one beside it takes that; a name that is no
// time zone is a 400
func TestACardsDayIsWhereItsPersonIs(t *testing.T) {
	tenants := &oneAccount{account: tenant.Tenant{ID: "t1"}}
	opts := []MandatesOption{WithMandatesTenants(tenants), WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	})}
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, opts...)
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	send := func(id auth.Identity, path string, body any) (int, map[string]any, string) {
		t.Helper()
		post := doApproved
		if id.Subject == coach.Subject {
			post = do // the assistant signs nothing, so KIFF's own stop is put beside what it sends
		}
		rr := post(t, r.mux, id, http.MethodPost, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out, rr.Body.String()
	}
	total := func(most int) map[string]any {
		return map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{
			map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": "calendar_day", "past": "refused"}}}
	}
	posts := map[string]any{"tool": "post_message", "each_call": "runs", "limits": []any{
		map[string]any{"of": "count", "most": 3, "window": "calendar_day", "past": "refused"},
		map[string]any{"of": "count", "most": 2, "window": "rolling_1h", "past": "refused"}}}
	draft := func(agent, zone string, rules ...any) map[string]any {
		b := map[string]any{"agent_id": agent, "label": "Rae", "rules": rules}
		actions := []any{}
		for _, x := range rules {
			tool := x.(map[string]any)["tool"]
			actions = append(actions, map[string]any{"tool": tool, "action": tool})
		}
		b["actions"] = actions
		if zone != "" {
			b["time_zone"] = zone
		}
		return b
	}
	// signed takes a draft of the assistant's through its person's own session, which says zone, and answers the lines signed.
	signed := func(zone string, body map[string]any) []string {
		t.Helper()
		code, d, raw := send(coach, "/v1/me/agent-drafts", body)
		if code != http.StatusCreated {
			t.Fatalf("submitted: %d %s", code, raw)
		}
		path := "/v1/me/agent-drafts/" + fmtAny(d["id"])
		said := map[string]any{"version": d["version"], "suggested": []any{}}
		said["time_zone"] = "Paris"
		if code, out, raw := send(admin(), path+"/complete", said); code != http.StatusBadRequest || out["error"] != "time_zone_unread" {
			t.Errorf("no time zone: %d %s", code, raw)
		}
		if delete(said, "time_zone"); zone != "" {
			said["time_zone"] = zone
		}
		code, done, raw := send(admin(), path+"/complete", said)
		if code != http.StatusOK {
			t.Fatalf("completed: %d %s", code, raw)
		}
		if code, _, raw := send(admin(), path+"/confirm", map[string]any{"version": done["version"]}); code != http.StatusOK {
			t.Fatalf("confirmed: %d %s", code, raw)
		}
		return linesOf(done)
	}
	places := func(agent string) []string {
		t.Helper()
		ms, err := r.store.List(t.Context(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			if m.Active(r.now) && m.Subject == agent {
				out = append(out, m.Location)
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	says := func(lines []string, want string) {
		t.Helper()
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, want) }) {
			t.Errorf("%q isn't on the lines they sign: %q", want, lines)
		}
	}

	// The assistant's own word for the place is nobody's: with none of the person's, it's the account's, UTC where it has none.
	lines := signed("", draft("unsaid", "Asia/Tokyo", total(20000)))
	says(lines, "€200 in total a day, UTC, then calls are refused")
	if got := places("unsaid"); !slices.Equal(got, []string{"UTC"}) {
		t.Errorf("counted in %v", got)
	}
	tenants.account.Metadata = livingIn("America/Bogota")
	says(signed("", draft("account", "Asia/Tokyo", total(20000))), "€200 in total a day, Bogota time")

	// The person's own.
	lines = signed("Europe/Paris", draft("rae", "", total(20000), posts))
	says(lines, "€200 in total a day, Paris time, then calls are refused")
	says(lines, "3 calls a day, Paris time")
	for _, l := range lines {
		if strings.Contains(l, "hour") && strings.Contains(l, "Paris") {
			t.Errorf("an hour is counted the same everywhere: %q", l)
		}
	}
	if got := places("rae"); !slices.Equal(got, []string{"Europe/Paris"}) {
		t.Errorf("counted in %v", got)
	}

	// From Tokyo, a day later: the figure changes, and the day stays where it was signed, on a new tool's Card too.
	lines = signed("Asia/Tokyo", draft("rae", "", total(30000), posts, map[string]any{"tool": "read_charge", "each_call": "runs", "limits": []any{
		map[string]any{"of": "count", "most": 9, "window": "calendar_day", "past": "refused"}}}))
	says(lines, "€300 in total a day, Paris time")
	says(lines, "9 calls a day, Paris time")
	if got := places("rae"); !slices.Equal(got, []string{"Europe/Paris"}) {
		t.Errorf("a signed day moved: %v", got)
	}
	// From New York, where that day would start again six hours later.
	says(signed("America/New_York", draft("rae", "", total(40000), posts)), "€400 in total a day, Paris time")
	if got := places("rae"); !slices.Equal(got, []string{"Europe/Paris"}) {
		t.Errorf("a signed day moved: %v", got)
	}

	// Beside the rules, on their own session.
	body := draft("own", "Europe/Paris", total(20000))
	body["suggested"] = []any{}
	code, shown, raw := send(admin(), "/v1/me/agent-drafts/preview", body)
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, raw)
	}
	says(linesOf(shown), "€200 in total a day, Paris time")
	body["time_zone"] = "Mars/Olympus"
	if code, out, raw := send(admin(), "/v1/me/agent-drafts/preview", body); code != http.StatusBadRequest || out["error"] != "time_zone_unread" {
		t.Errorf("no time zone: %d %s", code, raw)
	}

	// Where the account can't be read, nothing is guessed: the draft waits as it was.
	tenants.err = errors.New("down")
	delete(body, "time_zone")
	if code, out, raw := send(admin(), "/v1/me/agent-drafts/preview", body); code != http.StatusServiceUnavailable || out["error"] != "time_zone_unread" {
		t.Errorf("an account that can't be read: %d %s", code, raw)
	}
	tenants.err = nil

	// A Card from before a place was kept counts in UTC, and goes on so, with a new one beside it.
	ms, _ := r.store.List(t.Context(), "t1")
	r = newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, opts...)
	for _, m := range ms {
		if m.Active(r.now) && m.Subject == "unsaid" {
			m.Location = ""
			if err := r.store.Issue(t.Context(), m, "alice"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := places("unsaid"); !slices.Equal(got, []string{""}) {
		t.Fatalf("the old Card says %q", got)
	}
	lines = signed("Asia/Tokyo", draft("unsaid", "", total(30000), posts))
	says(lines, "€300 in total a day, UTC")
	says(lines, "3 calls a day, UTC")
	if got := places("unsaid"); !slices.Equal(got, []string{"UTC"}) {
		t.Errorf("a day counted in UTC moved: %v", got)
	}

	// Two Cards of one taf that were signed in two places: each keeps its own, never the other's.
	two := map[string]string{"refund_charge": "Asia/Tokyo", "post_message": "America/Bogota"}
	for _, m := range ms {
		if zone, ok := two[m.Grants[0].Action]; ok && m.Active(r.now) && m.Subject == "rae" {
			m.Location = zone
			if err := r.store.Issue(t.Context(), m, "alice"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := places("rae"); !slices.Equal(got, []string{"America/Bogota", "Asia/Tokyo"}) {
		t.Fatalf("signed in %v", got)
	}
	posts["limits"].([]any)[0].(map[string]any)["most"] = 4
	lines = signed("Europe/Paris", draft("rae", "", total(50000), posts))
	says(lines, "€500 in total a day, Tokyo time")
	says(lines, "4 calls a day, Bogota time")
	if got := places("rae"); !slices.Equal(got, []string{"America/Bogota", "Asia/Tokyo"}) {
		t.Errorf("one Card's day moved to the other's: %v", got)
	}
}

// oneAccount is the draft rig's own account.
type oneAccount struct {
	tenant.Store
	account tenant.Tenant
	err     error
}

func (o *oneAccount) Get(context.Context, string) (tenant.Tenant, error) { return o.account, o.err }

// linesOf is what a draft's owner reads.
func linesOf(d map[string]any) []string {
	var out []string
	for _, l := range jsonObjects(d["category_lines"]) {
		out = append(out, jsonStr(l["words"]))
	}
	return out
}

// livingIn is what an account that has said its place keeps.
func livingIn(zone string) map[string]any {
	return map[string]any{tenant.MetadataKeyTimeZone: zone}
}

// A draft that leaves a Card's place out keeps the one in force, so its line says that one, never the account's; and the
// place kept for its lines is served by no draft.
func TestADraftThatLeavesThePlaceOutSaysTheCardsOwn(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesTenants(&oneAccount{account: tenant.Tenant{ID: "t1", Metadata: livingIn("America/Bogota")}}))
	daily := func(most int) map[string]any {
		return map[string]any{"id": "rae-posts", "subject": "rae", "domain": gatewayDomain, "grants": []any{map[string]any{"action": "post_message"}},
			"aggregates": []any{map[string]any{"quantity": "count", "limit": most, "window": "calendar_day"}}}
	}
	c := daily(3)
	c["location"] = "Europe/Paris"
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{c}}); code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("start rae: %d %v", code, d)
	}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{daily(5)}})
	if code != http.StatusCreated || d["revision"] != true {
		t.Fatalf("revision: %d %v", code, d)
	}
	shown := d["cards"].([]any)[0].(map[string]any)
	if lines := fmt.Sprint(shown["lines"]); !strings.Contains(lines, "a day, Paris time") || strings.Contains(lines, "Bogota") {
		t.Errorf("its lines: %s", lines)
	}
	if _, ok := shown[zoneKeptKey]; ok {
		t.Errorf("the draft serves %s: %v", zoneKeptKey, shown)
	}
	_, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "bo", "cards": []any{func() map[string]any { n := daily(3); n["id"], n["subject"] = "bo-posts", "bo"; return n }()}})
	if lines := fmt.Sprint(d["cards"].([]any)[0].(map[string]any)["lines"]); !strings.Contains(lines, "a day, Bogota time") {
		t.Errorf("a new Card's lines: %s", lines)
	}
}

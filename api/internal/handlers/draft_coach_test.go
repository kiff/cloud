package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: a job's yes gives Coach the tools its person was shown, and only by a digest inside the body their key signed
// Category: authority
// Attack: a confirm says nothing of Coach, or names another list, or is signed by no approval key, or is a trial's; an agent's
// key or an app that never asked is offered the line; an account that has one of the tools is offered them again
// Refused: with no digest nothing is given; each of the others is refused whole, and the job stays unconfirmed
func TestAJobsYesGivesCoachItsTools(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: refundCentsYAML}, WithMandatesCoachTools(true))
	path := "/v1/me/agent-drafts/"
	draft := func(agent string) (string, string) {
		t.Helper()
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{card(agent+"-refund", agent)}})
		if code != http.StatusCreated {
			t.Fatalf("submit: %d %v", code, d)
		}
		return d["id"].(string), d["version"].(string)
	}
	type offer struct {
		Digest string           `json:"digest"`
		Line   string           `json:"line"`
		Each   string           `json:"each"`
		Ahead  []map[string]any `json:"goes_ahead"`
		Asks   []map[string]any `json:"asks_first"`
	}
	offered := func(id auth.Identity, draft, query string) *offer {
		t.Helper()
		var v struct {
			Coach *offer `json:"coach"`
		}
		rr := do(t, r.mux, id, http.MethodGet, path+draft+query, nil)
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		return v.Coach
	}
	id, version := draft("rae")
	c := offered(admin(), id, "?coach=1")
	if c == nil || c.Digest != contract.CoachDigest(contract.CoachWithJob()) || !strings.HasPrefix(c.Line, "Coach can see your tafs") || c.Each != "Each tool and its limits" || len(c.Ahead) != 7 || len(c.Asks) != 6 {
		t.Fatalf("offered %+v", c)
	}
	if c.Ahead[0]["name"] != "See your tafs" || c.Ahead[0]["a_day"] != 500.0 || c.Asks[0]["a_day"] != nil {
		t.Errorf("drawn as %v and %v", c.Ahead[0], c.Asks[0])
	}
	// How often a day and what's past it, in words, as a Card's own line says them: an app words neither.
	for _, row := range c.Ahead {
		past := map[any]string{"asks": ", then it asks you", "refused": ", then calls are refused"}[row["past"]]
		if want := fmt.Sprintf("%v calls a day%s", row["a_day"], past); past == "" || row["limit"] != want {
			t.Errorf("%v says %q, want %q", row["tool"], row["limit"], want)
		}
	}
	if c.Asks[0]["limit"] != nil {
		t.Errorf("one that asks each time has a limit: %v", c.Asks[0])
	}
	if offered(admin(), id, "") != nil {
		t.Error("offered to an app that didn't ask")
	}
	confirm := func(draft string, body map[string]any, signed bool) (int, string) {
		t.Helper()
		send := do
		if signed {
			send = doApproved
		}
		rr := send(t, r.mux, admin(), http.MethodPost, path+draft+"/confirm", body)
		return rr.Code, rr.Body.String()
	}
	for name, x := range map[string]struct {
		body   map[string]any
		signed bool
		code   int
		says   string
	}{
		"another list":         {map[string]any{"version": version, "coach": strings.Repeat("a", 64)}, true, http.StatusConflict, "coach_changed"},
		"with no approval key": {map[string]any{"version": version, "coach": c.Digest}, false, http.StatusForbidden, "critical_key_required"},
		"in a trial":           {map[string]any{"version": version, "coach": c.Digest, "as": "trial"}, true, http.StatusBadRequest, "trial"},
		"over another version": {map[string]any{"version": strings.Repeat("b", 64), "coach": c.Digest}, true, http.StatusConflict, ""},
	} {
		if code, body := confirm(id, x.body, x.signed); code != x.code || !strings.Contains(body, x.says) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if d, err := r.drafts.Get(t.Context(), "t1", id); err != nil || d.Status != "draft" || d.CoachGiven != nil {
		t.Fatalf("after the refusals: %s %s %v", d.Status, d.CoachGiven, err)
	}
	if code, body := confirm(id, map[string]any{"version": version, "coach": c.Digest}, true); code != http.StatusOK {
		t.Fatalf("the yes: %d %s", code, body)
	}
	var kept []contract.CoachGiven
	if d, err := r.drafts.Get(t.Context(), "t1", id); err != nil || json.Unmarshal(d.CoachGiven, &kept) != nil || contract.CoachDigest(kept) != c.Digest {
		t.Errorf("kept %s, %v", d.CoachGiven, err)
	}
	// Sent again, its answer lost: it hears that the draft is answered, and not that Coach's tools changed.
	if code, body := confirm(id, map[string]any{"version": version, "coach": c.Digest}, true); code != http.StatusConflict || strings.Contains(body, "coach_changed") {
		t.Errorf("sent again: %d %s", code, body)
	}
	// While that yes waits, no other card offers them, and none is taken.
	second, its := draft("tom")
	if offered(admin(), second, "?coach=1") != nil {
		t.Error("offered while a yes waits")
	}
	if code, body := confirm(second, map[string]any{"version": its, "coach": c.Digest}, true); code != http.StatusConflict || !strings.Contains(body, "coach_changed") {
		t.Errorf("a second yes: %d %s", code, body)
	}
	// Nor once it was carried out, on a card made before that: its person may have taken one away since. A later card does.
	r.now = r.now.Add(time.Minute)
	if err := r.drafts.CoachDone(t.Context(), "t1", id, r.now); err != nil {
		t.Fatal(err)
	}
	if offered(admin(), second, "?coach=1") != nil {
		t.Error("offered on a card made before they were given")
	}
	r.now = r.now.Add(time.Minute)
	later, _ := draft("uma")
	if offered(admin(), later, "?coach=1") == nil {
		t.Error("not offered on a later card")
	}
	r.now = r.now.Add(agentdrafts.DefaultTTL)
	if code, body := confirm(later, map[string]any{"version": "x", "coach": c.Digest}, true); code != http.StatusGone {
		t.Errorf("run out: %d %s", code, body)
	}
	// A yes to the job alone gives Coach nothing.
	other, version := draft("sam")
	if code, body := confirm(other, map[string]any{"version": version}, true); code != http.StatusOK {
		t.Fatalf("the job alone: %d %s", code, body)
	}
	if d, _ := r.drafts.Get(t.Context(), "t1", other); d.CoachGiven != nil {
		t.Errorf("the job alone gave %s", d.CoachGiven)
	}
}

// Only a new job on an account that has none of the tools is offered them, by a person who may give them, where KIFF knows
// where they are.
func TestCoachsToolsAreOfferedOnlyWhereTheyCanBeGiven(t *testing.T) {
	has := strings.Replace(refundCentsYAML, "actions:\n", "actions:\n  - name: taf_run\n    allowed_states: [requested]\n    executor: cloud.proxy\n    risk: low\n", 1)
	if has == refundCentsYAML {
		t.Fatal("the fixture has no actions")
	}
	for name, c := range map[string]struct {
		yaml string
		on   bool
		id   auth.Identity
		want bool
	}{
		"a new account":             {refundCentsYAML, true, admin(), true},
		"KIFF knows no address":     {refundCentsYAML, false, admin(), false},
		"it has one of them":        {has, true, admin(), false},
		"it has another of Coach's": {strings.Replace(has, "taf_run", "taf_offering", 1), true, admin(), false},
		"an account's key":          {refundCentsYAML, true, func() auth.Identity { i := admin(); i.APIKey = true; return i }(), false},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: c.yaml}, WithMandatesCoachTools(c.on))
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
		if code != http.StatusCreated {
			t.Fatalf("%s: submit: %d %v", name, code, d)
		}
		rr := do(t, r.mux, c.id, http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string)+"?coach=1", nil)
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"coach":{`) != c.want {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}
}

// newSource is an account with nothing connected: it has no contract.
type newSource struct{ stubDomainSource }

func (newSource) LoadByDomain(context.Context, string, string) (domain.TenantDomain, error) {
	return domain.TenantDomain{}, domain.ErrDomainNotFound
}

// Somebody new, whose first job needs no app, is offered them on its card too, and one yes gives both.
func TestCoachsToolsComeWithAFirstJobThatNeedsNoApp(t *testing.T) {
	r := newDraftRigOn(t, newSource{}, WithMandatesCoachTools(true))
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "no_tools": true})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	if rr := do(t, r.mux, admin(), http.MethodGet, path+"?coach=1", nil); !strings.Contains(rr.Body.String(), `"coach":{`) {
		t.Fatalf("not offered: %d %s", rr.Code, rr.Body)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"], "coach": contract.CoachDigest(contract.CoachWithJob())}); rr.Code != http.StatusOK {
		t.Fatalf("the one yes: %d %s", rr.Code, rr.Body)
	}
	if names, err := CoachSigned(r.drafts)(t.Context(), "t1"); err != nil || len(names) != len(contract.CoachWithJob()) {
		t.Errorf("given: %v %v", names, err)
	}
}

// A tool that left KIFF's list since the yes is connected by nobody, and the others don't wait for it.
func TestAToolThatLeftTheListKeepsNoOtherWaiting(t *testing.T) {
	s, at := agentdrafts.NewMemoryStore(), time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if err := s.Create(t.Context(), agentdrafts.D{ID: "drf_1", TenantID: "t1", Version: "v", Status: agentdrafts.Draft, CreatedAt: at, ExpiresAt: at.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirm(t.Context(), "t1", "drf_1", "v", "alice", "admin", nil, []byte(`[{"tool":"taf_gone"},{"tool":"tafs_state"}]`), at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(t.Context(), "t1", "drf_1"); err != nil {
		t.Fatal(err)
	}
	if names, err := CoachSigned(s)(t.Context(), "t1"); err != nil || !slices.Equal(names, []string{"tafs_state"}) {
		t.Errorf("%v %v", names, err)
	}
}

// growingSource is an account's contract that gains tools as the test connects them.
type growingSource struct{ stubDomainSource }

func (s *growingSource) LoadByDomain(ctx context.Context, tenantID, id string) (domain.TenantDomain, error) {
	return s.stubDomainSource.LoadByDomain(ctx, tenantID, id)
}

func (s *growingSource) connect(names ...string) {
	for _, n := range names {
		s.yaml = strings.Replace(s.yaml, "actions:\n", "actions:\n  - name: "+n+"\n    allowed_states: [requested]\n    executor: cloud.proxy\n    risk: low\n", 1)
	}
}

// Invariant: Coach's Cards from a job's yes are the ones its person was shown, once
// Category: authority
// Attack: an agent's or an account's key asks for them; they're asked for before the tools are connected, or again after the
// person took one away; the request names a term or a tool of its own; or a Card is there already on other terms
// Refused: each; the request's words are never read, and the Card that's there stays as it is
func TestAJobsYesIssuesCoachsCardsOnce(t *testing.T) {
	src := &growingSource{stubDomainSource{yaml: refundCentsYAML}}
	// Putting a version live is closed on a Card that doesn't open it. A look said to be closed too is opened by nobody's yes.
	closed := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true}
	r := newDraftRigOn(t, src, WithMandatesCoachTools(true), WithMandatesToolTitles(classedTools{"version_install": closed, "taf_check": closed}))
	cards := func(id auth.Identity) (int, string) {
		t.Helper()
		rr := do(t, r.mux, id, http.MethodPost, "/v1/me/coach-given/cards", map[string]any{"tools": []string{"taf_secret"}, "a_day": 9999})
		return rr.Code, rr.Body.String()
	}
	pending := func() []string {
		t.Helper()
		var v struct{ Tools []string }
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/coach-given", nil)
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		return v.Tools
	}
	if code, body := cards(admin()); code != http.StatusOK || !strings.Contains(body, `"issued":[]`) || len(pending()) != 0 {
		t.Fatalf("with no yes: %d %s", code, body)
	}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	id := d["id"].(string)
	list := contract.CoachWithJob()
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": d["version"], "coach": contract.CoachDigest(list)}); rr.Code != http.StatusOK {
		t.Fatalf("the yes: %d %s", rr.Code, rr.Body)
	}
	var names []string
	for _, g := range list {
		names = append(names, g.Tool)
	}
	if got := pending(); !slices.Equal(got, names) {
		t.Fatalf("to connect: %v", got)
	}
	key, view := admin(), admin()
	key.APIKey, view.ApprovalMode = true, auth.ApprovalModeView
	for name, who := range map[string]auth.Identity{"an agent": agentKey("rae", ""), "an account's key": key, "a session that approves nothing": view} {
		if code, body := cards(who); code != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	src.connect(names[1:]...)
	if code, body := cards(admin()); code != http.StatusConflict || !strings.Contains(body, "coach_not_connected") || r.cardActive("coach-reads") {
		t.Fatalf("before they're all connected: %d %s", code, body)
	}
	src.connect(names[0])
	// One of those Cards is there already, on a figure of the person's own.
	if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "coach-taf-dial", TenantID: "t1", Subject: auth.SetupAgentID, Domain: "gateway",
		Grants:     []mandate.Grant{{Action: "taf_dial"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowCalendarDay}}}, "alice"); err != nil {
		t.Fatal(err)
	}
	if code, body := cards(admin()); code != http.StatusOK || strings.Contains(body, "coach-taf-dial") {
		t.Fatalf("connected: %d %s", code, body)
	}
	has, err := r.store.List(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range list {
		i := slices.IndexFunc(has, func(m mandate.Mandate) bool { return m.ID == g.Card })
		if i < 0 {
			t.Errorf("%s has no Card", g.Tool)
			continue
		}
		m, a := has[i], has[i].Aggregates
		at := slices.IndexFunc(a, func(a mandate.Aggregate) bool {
			return a.Quantity.Kind == mandate.KindCount && a.Window == mandate.WindowCalendarDay && a.Origin == ""
		})
		day, past := int64(g.ADay), map[string]string{"asks": mandate.OnExceedOwner, "refused": mandate.OnExceedRefuse}[g.Past]
		if g.Card == "coach-taf-dial" {
			day = 3
		} else if m.OnExceed != past || m.DraftID != id {
			t.Errorf("%s: past it %q, from %q", g.Card, m.OnExceed, m.DraftID)
		}
		if m.Subject != auth.SetupAgentID || at < 0 || a[at].Limit != day || !slices.ContainsFunc(m.Grants, func(x mandate.Grant) bool { return x.Action == g.Tool }) {
			t.Errorf("%s for %s: %+v %+v", g.Card, m.Subject, m.Grants, a)
		}
	}
	for card, opened := range map[string]bool{"coach-version-install": true, "coach-taf-results": false, "coach-checks": false} {
		i := slices.IndexFunc(has, func(m mandate.Mandate) bool { return m.ID == card })
		if i < 0 || has[i].Grants[0].OpensClass(mandate.ClassIrreversible) != opened {
			t.Errorf("%s opens what's closed: %+v", card, has)
		}
	}
	if got := pending(); len(got) != 0 {
		t.Errorf("still to connect: %v", got)
	}
	// What the person takes away later never comes back by that yes.
	if err := r.store.Revoke(t.Context(), "t1", "coach-checks", r.now); err != nil {
		t.Fatal(err)
	}
	if code, body := cards(admin()); code != http.StatusOK || !strings.Contains(body, `"issued":[]`) || r.cardActive("coach-checks") {
		t.Errorf("again: %d %s", code, body)
	}
}

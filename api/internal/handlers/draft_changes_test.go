package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// unlisted is a store whose Cards can't be listed while away is on, nor at the one read that fails counts down to.
type unlisted struct {
	mandate.Store
	away  *bool
	fails *int
}

func (s unlisted) List(ctx context.Context, tenantID string) ([]mandate.Mandate, error) {
	if *s.fails--; *s.away || *s.fails == 0 {
		return nil, errors.New("away")
	}
	return s.Store.List(ctx, tenantID)
}

// Invariant: a change is served to be approved only where it says, of each Card it changes or ends, how that reads now
// Category: truth, and the yes
// Attack: the Cards in force can't be read for a moment, and a Card that changes is shown as a new one, or one that ends with no
// words; a change that only takes Cards away is shown with none of what goes, though they can be read
// Refused: the draft, the list it's in and its preview, to be tried again; and once it's answered it's read as it was
func TestAChangeIsShownWholeOrNotAtAll(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
	}))
	away, fails := false, 0
	r.h.store = unlisted{r.h.store, &away, &fails}
	body := func(day int, tools ...string) map[string]any {
		rules, actions := []any{}, []any{}
		for _, tool := range tools {
			rule := map[string]any{"tool": tool, "each_call": "runs"}
			if tool == "refund_charge" {
				rule["limits"] = []any{map[string]any{"of": "sum(amount)", "most": day, "currency": "EUR", "window": "calendar_day", "past": "refused"}}
			}
			rules, actions = append(rules, rule), append(actions, map[string]any{"tool": tool, "action": tool})
		}
		return map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
	}
	const drafts = "/v1/me/agent-drafts"
	call := func(method, path string, body any) (int, string) {
		rr := do(t, r.mux, admin(), method, path, body)
		return rr.Code, rr.Body.String()
	}
	draft := func(body map[string]any) map[string]any {
		t.Helper()
		rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, drafts, body)
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
			t.Fatalf("drafted: %d %s", rr.Code, rr.Body)
		}
		return d
	}
	first := body(20000, "refund_charge", "read_charge")
	_, shown := call(http.MethodPost, drafts+"/preview", first)
	var seen map[string]any
	_ = json.Unmarshal([]byte(shown), &seen)
	first["openings_digest"], first["suggested"] = seen["openings_digest"], []any{}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, drafts, first); rr.Code != http.StatusCreated || !strings.Contains(rr.Body.String(), `"confirmed"`) {
		t.Fatalf("the first: %d %s", rr.Code, rr.Body)
	}

	for name, c := range map[string]struct {
		change map[string]any
		says   []string
	}{
		"a lower figure":        {body(4000, "refund_charge", "read_charge"), []string{`"revises"`, "€200 in total a day", "€40 in total a day"}},
		"only taken away":       {body(20000, "refund_charge"), []string{`"retires"`, `"current"`, `"read_charge"`}},
		"changed and taken too": {body(4000, "refund_charge"), []string{`"revises"`, `"retires"`, "€200 in total a day", `"read_charge"`}},
	} {
		d := draft(c.change)
		path := drafts + "/" + d["id"].(string)
		reads := map[string][3]any{"read": {http.MethodGet, path, nil}, "in the list": {http.MethodGet, drafts, nil}, "before it's made": {http.MethodPost, drafts + "/preview", c.change}}
		for where, q := range reads {
			away = false
			code, got := call(q[0].(string), q[1].(string), q[2])
			for _, want := range c.says {
				if code != http.StatusOK || !strings.Contains(got, want) {
					t.Errorf("%s, %s: %d, without %s: %s", name, where, code, want, got)
				}
			}
			away = true
			if code, got := call(q[0].(string), q[1].(string), q[2]); code != http.StatusServiceUnavailable || strings.Contains(got, `"cards":`) {
				t.Errorf("%s, %s, with the Cards in force unread: %d %s", name, where, code, got)
			}
		}
		away = false
		for where, q := range reads { // any one of its reads fails, and not the others: all of it is said, or none
			for nth := 1; ; nth++ {
				fails = nth
				code, got := call(q[0].(string), q[1].(string), q[2])
				for _, want := range c.says {
					if code == http.StatusOK && !strings.Contains(got, want) {
						t.Errorf("%s, %s, its read %d of the Cards failing: said without %s", name, where, nth, want)
					}
				}
				if fails > 0 { // it reads them fewer times than that
					break
				}
			}
		}
		fails, away = 0, true
		// Nor is it made ready for a yes: it stays at the version read.
		if code, got := call(http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": []any{}}); code != http.StatusServiceUnavailable {
			t.Errorf("%s, completed with the Cards unread: %d %s", name, code, got)
		}
		away = false
		if code, got := call(http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": []any{}}); code != http.StatusOK {
			t.Errorf("%s, completed after: %d %s", name, code, got)
		}
		if code, got := call(http.MethodDelete, path, nil); code/100 != 2 {
			t.Fatalf("discard: %d %s", code, got)
		}
		away = true
		if code, got := call(http.MethodGet, path, nil); code != http.StatusOK || !strings.Contains(got, `"discarded"`) {
			t.Errorf("%s, answered, with the Cards unread: %d %s", name, code, got)
		}
		away = false
	}
}

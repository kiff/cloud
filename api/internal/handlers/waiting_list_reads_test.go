package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The account's own reads, counted: its Cards, its domains, its tools' classes and their titles.
type countedCards struct {
	mandate.Store
	n *atomic.Int64
}

func (c countedCards) List(ctx context.Context, tenant string) ([]mandate.Mandate, error) {
	c.n.Add(1)
	return c.Store.List(ctx, tenant)
}

type countedDomains struct {
	domain.Source
	n *atomic.Int64
}

func (c countedDomains) LoadByDomain(ctx context.Context, tenant, selector string) (domain.TenantDomain, error) {
	c.n.Add(1)
	return c.Source.LoadByDomain(ctx, tenant, selector)
}

type toolsCounted struct {
	classedTools
	classes, titles *atomic.Int64
}

func (c toolsCounted) ToolClasses(ctx context.Context, tenant string) (map[string]tooloutcome.ToolClass, error) {
	c.classes.Add(1)
	return c.classedTools.ToolClasses(ctx, tenant)
}

func (c toolsCounted) ToolTitles(ctx context.Context, tenant string) (map[string]string, error) {
	c.titles.Add(1)
	return map[string]string{"refund_charge": "Refund a charge", "post_message": "Post a message"}, nil
}

// Invariant: what's the whole account's is read once for the list of what waits, however many drafts wait
// Category: load
// Attack: each draft reads every Card and every tool the account has, several times over, so twenty that wait take eight seconds
// to come, and the person with the most to answer waits the longest
// Refused: twenty read as much as one does; each reads as it does alone; and the next request reads anew
func TestTheListOfWhatWaitsReadsTheAccountOnce(t *testing.T) {
	var cards, domains, classes, titles atomic.Int64
	tools := toolsCounted{classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}, &classes, &titles}
	r := newDraftRigOn(t, countedDomains{stubDomainSource{yaml: rulesYAML}, &domains}, WithMandatesToolTitles(tools))
	r.h.store = countedCards{r.h.store, &cards}
	limit := func(most int, window, past string) any {
		return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": window, "past": past}
	}
	asked := func(agent string, day int) map[string]any {
		t.Helper()
		body := map[string]any{"agent_id": agent, "label": agent,
			"actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}, map[string]any{"tool": "read_charge", "action": "read_charge"},
				map[string]any{"tool": "post_message", "action": "post_message"}},
			"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(day, "calendar_day", "refused"), limit(1000, "each", "asks")}},
				map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "asks"}}}
		var shown map[string]any
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
		if err := json.Unmarshal(rr.Body.Bytes(), &shown); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body)
		}
		body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
		return body
	}
	draft := func(agent string, day int) {
		t.Helper()
		body := asked(agent, day)
		if code, out := r.submit(agentKey(auth.SetupAgentID, ""), body); code != http.StatusCreated || out["status"] != "draft" {
			t.Fatalf("submit: %d %v", code, out)
		}
	}
	get := func(path string) map[string]any {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodGet, path, nil)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		return out
	}
	reads := func(path string) (string, map[string]any) {
		t.Helper()
		for _, n := range []*atomic.Int64{&cards, &domains, &classes, &titles} {
			n.Store(0)
		}
		out := get(path)
		return fmt.Sprintf("%d of its Cards, %d of its domains, %d of its tools' classes, %d of their titles", cards.Load(), domains.Load(), classes.Load(), titles.Load()), out
	}
	const once = "1 of its Cards, 1 of its domains, 1 of its tools' classes, 1 of their titles"

	draft("one", 2000)
	if got, out := reads("/v1/me/agent-drafts"); got != once || count(out["drafts"]) != 1 {
		t.Errorf("one waits, %d listed: %s", count(out["drafts"]), got)
	}
	for i := range 19 {
		draft(fmt.Sprintf("more%d", i), 2100+100*i)
	}
	got, out := reads("/v1/me/agent-drafts")
	if got != once || count(out["drafts"]) != 20 {
		t.Errorf("twenty wait, %d listed: %s", count(out["drafts"]), got)
	}
	for _, d := range jsonObjects(out["drafts"]) {
		if alone := get("/v1/me/agent-drafts/" + d["id"].(string)); mustJSON(t, alone) != mustJSON(t, d) {
			t.Fatalf("in the list it reads\n%s\nand alone\n%s", mustJSON(t, d), mustJSON(t, alone))
		}
	}
	if got, _ := reads("/v1/me/agent-drafts"); got != once {
		t.Errorf("the next request: %s, where nothing is kept from the one before", got)
	}

	// A change is drawn against the Cards in force, each time from the same ones: they're read once too, and as they are.
	for _, agent := range []string{"at work", "at work too"} {
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", asked(agent, 3000)); rr.Code != http.StatusCreated {
			t.Fatalf("signed: %d %s", rr.Code, rr.Body)
		}
		draft(agent, 9900)
	}
	got, out = reads("/v1/me/agent-drafts")
	changes := 0
	for _, d := range jsonObjects(out["drafts"]) {
		if d["revision"] != true {
			continue
		}
		changes++
		if alone := get("/v1/me/agent-drafts/" + d["id"].(string)); mustJSON(t, alone) != mustJSON(t, d) {
			t.Fatalf("a change in the list reads\n%s\nand alone\n%s", mustJSON(t, d), mustJSON(t, alone))
		}
	}
	if got != once || changes != 2 {
		t.Errorf("%d changes wait: %s", changes, got)
	}
}

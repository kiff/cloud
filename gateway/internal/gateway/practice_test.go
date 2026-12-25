package gateway_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a practice run reads for real only what KIFF is sure only reads, inside the Cards its person signed, and asks nobody
// Category: authority
// Attack: in a practice run, or in a taf's that waits, the agent calls a read only the app says is one, a write, a read its Card
// in force refuses or holds, a new version's wider read before its signature, or a read that would ask its person after all
// Refused: each is decided and none reaches the app; the taf is told it wasn't looked at. The read KIFF is sure of reaches it
// once, saying how KIFF knows it reads, with or without a header while the taf waits; the taf gets its answer, and KIFF keeps none
func TestAPracticeRunReadsForReal(t *testing.T) {
	const planque = "https://planque.example"
	gateway.SetPlanqueURLs([]string{planque})
	t.Cleanup(func() { gateway.SetPlanqueURLs(nil) })
	relayed := func(name, app, vendor string, readOnly bool) gateway.Tool {
		x := refundTool
		x.Name, x.App, x.VendorTool, x.UpstreamTool, x.ReadOnly = name, app, vendor, vendor, readOnly
		x.AmountArg, x.AmountUnit, x.AmountScale, x.IdempotencyArg, x.ResourceArg = "", "", 0, "", ""
		x.Mode, x.UpstreamURL, x.Audience = gateway.ModeRelay, planque+"/mcp/t1/grt_1", planque+"/mcp/t1/grt_1"
		x.InputSchema = json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
		return x
	}
	tools := catalog{relayed("fetch_emails", "gmail", "GMAIL_FETCH_EMAILS", true),
		relayed("app_says_read", "acme", "ACME_LIST_CONTACTS", true),
		relayed("send_email", "gmail", "GMAIL_SEND_EMAIL", false)}
	for name, c := range map[string]struct {
		key, header, tool string
		set               func(*fakeAPI)
		sent              int
		state             string
	}{
		"a read KIFF is sure of":                     {"agent-key", "live", "fetch_emails", nil, 1, ""},
		"a taf that waits, with no header":           {"waiting-key", "", "fetch_emails", nil, 1, ""},
		"a version being tried, inside both":         {"agent-key", "drf_new", "fetch_emails", nil, 1, ""},
		"only the app says it reads":                 {"agent-key", "live", "app_says_read", nil, 0, "trial"},
		"a write":                                    {"agent-key", "live", "send_email", nil, 0, "trial"},
		"a taf that waits, a write with no header":   {"waiting-key", "", "send_email", nil, 0, "trial"},
		"its Card refuses it":                        {"agent-key", "live", "fetch_emails", func(f *fakeAPI) { f.onLive = "refused" }, 0, "trial"},
		"its Card would ask":                         {"agent-key", "live", "fetch_emails", func(f *fakeAPI) { f.onLive = "held" }, 0, "trial"},
		"a version's wider read, not signed":         {"agent-key", "drf_new", "fetch_emails", func(f *fakeAPI) { f.onLive, f.onDraft = "refused", "allowed" }, 0, "trial"},
		"a version that takes the read away":         {"agent-key", "drf_new", "fetch_emails", func(f *fakeAPI) { f.onLive, f.onDraft = "allowed", "refused" }, 0, "trial"},
		"KIFF can't be asked":                        {"agent-key", "live", "fetch_emails", func(f *fakeAPI) { f.trialFails = true }, 0, "trial"},
		"allowed as a trial, but it'd ask after all": {"agent-key", "live", "fetch_emails", func(f *fakeAPI) { f.practiceAsks = true }, 0, "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gw.Catalog, r.trialRun = tools, "run-1"
			r.tool.answer = json.RawMessage(`{"content":[{"type":"text","text":"secret-of-marie"}]}`)
			if c.set != nil {
				c.set(r.api)
			}
			got := r.trialCall(t, c.key, c.header, c.tool, map[string]any{"query": "1"})
			if r.tool.count() != c.sent {
				t.Fatalf("sent %d, want %d: %+v", r.tool.count(), c.sent, got)
			}
			if c.sent == 1 {
				if got.isError {
					t.Fatalf("read: %+v", got)
				}
				for id, practice := range r.api.practices {
					if practice != "matched" {
						t.Errorf("%s was decided as practice %q, want how its row is known", id, practice)
					}
				}
				var kept string
				if err := r.pool.QueryRow(t.Context(), `SELECT result::text FROM gateway.invocations`).Scan(&kept); err != nil || strings.Contains(kept, "secret-of-marie") {
					t.Errorf("what it looked at was kept: %s %v", kept, err)
				}
				if !strings.Contains(got.text, "secret-of-marie") {
					t.Errorf("the taf wasn't given what it looked at: %+v", got)
				}
				return
			}
			if got.call["state"] != c.state {
				t.Errorf("state %v, want %s: %+v", got.call["state"], c.state, got)
			}
			if c.tool != "send_email" && c.state == "trial" && !strings.Contains(got.text, "never make up what it holds") {
				t.Errorf("the taf isn't told it has no data: %q", got.text)
			}
		})
	}
	// At work, the same read is no practice.
	r := newRig(t)
	r.gw.Catalog = tools
	if got := r.trialCall(t, "agent-key", "", "fetch_emails", map[string]any{"query": "1"}); got.isError || r.tool.count() != 1 {
		t.Fatalf("at work: %+v", got)
	}
	for id, practice := range r.api.practices {
		if practice != "" {
			t.Errorf("%s, made at work, was decided as practice", id)
		}
	}
}

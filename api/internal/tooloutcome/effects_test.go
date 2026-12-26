package tooloutcome_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

func TestTrustedNoEffectRequiresDurableTerminalBinding(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	withoutGatewaySchema(t, p)
	r := tooloutcome.NewPostgres(p)
	if _, found, err := r.NoEffect(ctx, "t1", "operation"); found || err != nil {
		t.Fatal(found, err)
	}
	if _, err := p.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.invocations (
	 key text PRIMARY KEY, tenant_id text, agent_id text, tool text, state text, tool_outcome text,
	 updated_at timestamptz, no_effect_evidence jsonb)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, state, outcome, operation, agent, action, contract, source string
		null, found, invalid                                             bool
	}{
		{name: "terminal", state: "forwarded", outcome: "error", operation: "terminal", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1", found: true},
		{name: "lookup", state: "forwarded", outcome: "error", operation: "lookup", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1", source: "read_only_lookup", found: true},
		{name: "untrusted-source", state: "forwarded", outcome: "error", operation: "untrusted-source", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1", source: "agent_assertion", invalid: true},
		{name: "generic", state: "forwarded", outcome: "error", null: true},
		{name: "unknown", state: "unknown", outcome: "error", operation: "unknown", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1"},
		{name: "success", state: "forwarded", outcome: "done", operation: "success", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1"},
		{name: "app-refused", state: "forwarded", outcome: "error", operation: "app-refused", agent: "agent-a", action: "refund", contract: "app_refused_v1", found: true},
		{name: "app-refused-other", state: "forwarded", outcome: "error", operation: "another", agent: "agent-a", action: "refund", contract: "app_refused_v1", invalid: true},
		{name: "wrong-op", state: "forwarded", outcome: "error", operation: "other", agent: "agent-a", action: "refund", contract: "terminal_no_effect_v1", invalid: true},
		{name: "wrong-agent", state: "forwarded", outcome: "error", operation: "wrong-agent", agent: "agent-b", action: "refund", contract: "terminal_no_effect_v1", invalid: true},
		{name: "wrong-tool", state: "forwarded", outcome: "error", operation: "wrong-tool", agent: "agent-a", action: "delete", contract: "terminal_no_effect_v1", invalid: true},
		{name: "wrong-contract", state: "forwarded", outcome: "error", operation: "wrong-contract", agent: "agent-a", action: "refund", contract: "agent-assertion", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var evidence any
			if !tc.null {
				b, _ := json.Marshal(map[string]any{"operation_id": tc.operation, "agent_id": tc.agent, "action": tc.action, "contract": tc.contract, "reason": "final-refusal", "source": tc.source})
				evidence = b
			}
			if _, err := p.Exec(ctx, `INSERT INTO gateway.invocations VALUES($1,'t1','agent-a','refund',$2,$3,$4,$5)`, tc.name, tc.state, tc.outcome, at, evidence); err != nil {
				t.Fatal(err)
			}
			e, found, err := r.NoEffect(ctx, "t1", tc.name)
			if found != tc.found || (err != nil) != tc.invalid {
				t.Fatal(e, found, err)
			}
			if found && (e.ProposalID != tc.name || e.Subject != "agent-a" || e.Action != "refund" || !e.At.Equal(at)) {
				t.Fatal(e)
			}
			if found && tc.source != "" && e.Source != "gateway:terminal_no_effect_v1:read_only_lookup" {
				t.Fatal("lost source", e.Source)
			}
			if _, found, err := r.NoEffect(ctx, "t2", tc.name); found || err != nil {
				t.Fatal("cross-tenant evidence", found, err)
			}
		})
	}
}

// A call KIFF allowed and the gateway recorded as never sent (`failed`) is
// evidence of no effect, read from the gateway's own record: an allowed call
// whose permit wasn't issued, whose credential couldn't be read, or whose
// tool couldn't be reached gives its Card room back.
// A call that may have been sent (`unknown`, `forwarding`) or was sent
// (`forwarded`) without a terminal refusal is not, and no other tenant's
// record counts.
func TestANotSentCallIsEvidenceOfNoEffect(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	withoutGatewaySchema(t, p)
	r := tooloutcome.NewPostgres(p)
	if _, err := p.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.invocations (
	 key text PRIMARY KEY, tenant_id text, agent_id text, tool text, state text, tool_outcome text,
	 updated_at timestamptz, no_effect_evidence jsonb)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		state string
		found bool
	}{{"failed", true}, {"unknown", false}, {"forwarding", false}, {"forwarded", false}, {"refused", false}, {"held", false}} {
		t.Run(tc.state, func(t *testing.T) {
			if _, err := p.Exec(ctx, `INSERT INTO gateway.invocations VALUES($1,'t1','agent-a','refund',$1,'',$2,NULL)`, tc.state, at); err != nil {
				t.Fatal(err)
			}
			e, found, err := r.NoEffect(ctx, "t1", tc.state)
			if err != nil || found != tc.found {
				t.Fatal(e, found, err)
			}
			if found && (e.ProposalID != tc.state || e.Subject != "agent-a" || e.Action != "refund" || e.Source != tooloutcome.SourceNotSent ||
				e.EvidenceID != tc.state || e.Reason == "" || !e.At.Equal(at)) {
				t.Fatal(e)
			}
			if _, found, err := r.NoEffect(ctx, "t2", tc.state); found || err != nil {
				t.Fatal("cross-tenant evidence", found, err)
			}
		})
	}
}

// A call the connection (planque) refused before the vendor, with nothing
// sent, is evidence of no effect: the gateway keeps the connection's code on
// its record (connection_refusal, set only for refused_by "connection" with
// sent false). Without it, the call's draw on a per-item count is never
// given back, and the retry of the same item is held (Eval 44162956815,
// Tickets run 3, ticket T-3001: halt_unknown). A record without the code,
// one whose call went through, or another tenant's, is no evidence.
func TestAConnectionRefusalIsEvidenceOfNoEffect(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	withoutGatewaySchema(t, p)
	r := tooloutcome.NewPostgres(p)
	if _, err := p.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.invocations (
	 key text PRIMARY KEY, tenant_id text, agent_id text, tool text, state text, tool_outcome text,
	 updated_at timestamptz, no_effect_evidence jsonb, connection_refusal text)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 17, 20, 46, 57, 0, time.UTC)
	for _, tc := range []struct {
		key, state, outcome, refusal string
		found                        bool
	}{
		{"refused", "forwarded", "error", "halt_unknown", true},
		{"no-code", "forwarded", "error", "", false},
		{"went-through", "forwarded", "done", "halt_unknown", false},
		{"still-forwarding", "forwarding", "", "halt_unknown", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if _, err := p.Exec(ctx, `INSERT INTO gateway.invocations VALUES($1,'t1','agent-a','reply_ticket',$2,$3,$4,NULL,$5)`,
				tc.key, tc.state, tc.outcome, at, tc.refusal); err != nil {
				t.Fatal(err)
			}
			e, found, err := r.NoEffect(ctx, "t1", tc.key)
			if err != nil || found != tc.found {
				t.Fatalf("found %v, want %v: %+v, %v", found, tc.found, e, err)
			}
			if found && (e.ProposalID != tc.key || e.Subject != "agent-a" || e.Action != "reply_ticket" || e.Source == "" ||
				e.Source == tooloutcome.SourceNotSent || e.EvidenceID == "" || e.Reason == "" || !e.At.Equal(at)) {
				t.Fatalf("evidence: %+v", e)
			}
			if _, found, err := r.NoEffect(ctx, "t2", tc.key); found || err != nil {
				t.Fatal("cross-tenant evidence", found, err)
			}
		})
	}
}

// A send planque held and handed to the person, which the person declined or
// let lapse, is evidence of no effect: the gateway records how the hand ended
// (held_end) only from planque's own answer for that hand. One sent, one still
// waiting, or one not handed at all is no evidence, and neither is another
// tenant's.
func TestAHandTheyDidntSendIsEvidenceOfNoEffect(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	withoutGatewaySchema(t, p)
	r := tooloutcome.NewPostgres(p)
	if _, err := p.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.invocations (
	 key text PRIMARY KEY, tenant_id text, agent_id text, tool text, state text, tool_outcome text,
	 updated_at timestamptz, no_effect_evidence jsonb, connection_refusal text NOT NULL DEFAULT '',
	 connection_held text NOT NULL DEFAULT '', held_end text NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 16, 7, 17, 17, 0, time.UTC)
	for _, tc := range []struct {
		key, held, end string
		found          bool
	}{
		{"declined", "held_send", "declined", true},
		{"expired", "held_send", "expired", true},
		{"sent", "held_send", "sent", false},
		{"waiting", "held_send", "", false},
		{"not-handed", "", "declined", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if _, err := p.Exec(ctx, `INSERT INTO gateway.invocations (key, tenant_id, agent_id, tool, state, tool_outcome, updated_at, connection_held, held_end)
				VALUES ($1,'t1','agent-a','browse_act','forwarded','error',$2,$3,$4)`, tc.key, at, tc.held, tc.end); err != nil {
				t.Fatal(err)
			}
			e, found, err := r.NoEffect(ctx, "t1", tc.key)
			if err != nil || found != tc.found {
				t.Fatalf("found %v, want %v: %+v, %v", found, tc.found, e, err)
			}
			if found && (e.Source != tooloutcome.SourceHandEnded || e.ProposalID != tc.key || e.Subject != "agent-a" || e.Action != "browse_act" ||
				e.EvidenceID != tc.key || !strings.Contains(e.Reason, tc.end) || !e.At.Equal(at)) {
				t.Fatalf("evidence: %+v", e)
			}
			if _, found, err := r.NoEffect(ctx, "t2", tc.key); found || err != nil {
				t.Fatal("cross-tenant evidence", found, err)
			}
		})
	}
}

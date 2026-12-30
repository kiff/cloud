package purchase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

type fakeTools map[string]tooloutcome.Outcome

func (f fakeTools) Outcomes(_ context.Context, _ string, ids []string) (map[string]tooloutcome.Outcome, error) {
	out := map[string]tooloutcome.Outcome{}
	for _, id := range ids {
		if o, ok := f[id]; ok {
			out[id] = o
		}
	}
	return out, nil
}

type fakeArgs struct {
	args map[string]json.RawMessage
	err  error
}

func (f fakeArgs) Arguments(context.Context, string, []string) (map[string]json.RawMessage, error) {
	return f.args, f.err
}

func (f fakeArgs) Fixed(context.Context, string, []string) (map[string]tooloutcome.Fixed, error) {
	return nil, f.err
}

type fakeStates struct {
	states map[string]string
	pays   map[string]bool
	err    error
	asked  [][]string
}

func (f *fakeStates) PayCalls(_ context.Context, _ string, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if f.pays[id] {
			out[id] = true
		}
	}
	return out, nil
}

func (f *fakeStates) States(_ context.Context, _ string, ids []string) (map[string]string, error) {
	f.asked = append(f.asked, ids)
	out := map[string]string{}
	for _, id := range ids {
		if s, ok := f.states[id]; ok {
			out[id] = s
		}
	}
	return out, f.err
}

// Invariant: a pay that executed a purchase case never reads "done" before its case says it was bought
// Category: money
// Attack: the gateway records a handed-over pay done once planque takes it; the owner's line said "approved by you,
// done" and the taf "bought", for a pay whose order was never placed (1 Dec)
// Refused: PayOutcomes reads the call as its case says: sending until it ends, done once bought, not bought otherwise
func TestAPayReadsAsItsCaseSays(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 53, 51, 0, time.UTC)
	done := tooloutcome.Outcome{Status: tooloutcome.Done, At: at}
	const tenant = "t_acme"
	for _, c := range []struct {
		state string
		want  tooloutcome.Outcome
	}{
		{StateApproved, tooloutcome.Outcome{Status: tooloutcome.Sending, Code: CodePurchase, At: at}},
		{StateExecuting, tooloutcome.Outcome{Status: tooloutcome.Sending, Code: CodePurchase, At: at}},
		// The pay task couldn't tell: the card may have been charged, so never "sending" or "not bought".
		{StateUnknown, tooloutcome.Outcome{Status: tooloutcome.Unknown, Code: CodePurchase, At: at}},
		{StateNotBought, tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: RefusedByPurchase, Code: OutcomeNotOrdered, At: at}},
		{StateDone, done},
	} {
		// The case opened by the call (the held pay), and the case a handed-over pay's lease names.
		cases := &fakeStates{states: map[string]string{CaseIDFor(tenant, "tc-held"): c.state, "pc_leased": c.state}, pays: map[string]bool{"tc-handover": true}}
		r := PayOutcomes{
			Tools: fakeTools{"tc-held": done, "tc-handover": done, "tc-other": done},
			Args:  fakeArgs{args: map[string]json.RawMessage{"tc-handover": json.RawMessage(`{"url":"https://shop.example.test/pay","purchase":{"lease":{"case":"pc_leased","version":1}}}`), "tc-other": json.RawMessage(`{}`)}},
			Cases: cases,
		}
		got, err := r.Outcomes(context.Background(), tenant, []string{"tc-held", "tc-handover", "tc-other"})
		if err != nil {
			t.Fatal(err)
		}
		if got["tc-held"] != c.want || got["tc-handover"] != c.want {
			t.Errorf("%s: held %+v, handed over %+v, want %+v", c.state, got["tc-held"], got["tc-handover"], c.want)
		}
		// A call with no case is the gateway's, as recorded.
		if got["tc-other"] != done {
			t.Errorf("%s: a call with no case reads %+v", c.state, got["tc-other"])
		}
	}
}

// Only a done call is read again: a refusal, a call never sent, or one with no outcome is the gateway's. A done call
// found at the vendor is read again too: a pay's status evidence never stands in for its case. And when the cases or
// the arguments can't be read, the read fails rather than say "done".
func TestOnlyADonePayIsReadAgainAndAFailedReadSaysNothing(t *testing.T) {
	const tenant = "t_acme"
	refused := tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "declined"}
	found := tooloutcome.Outcome{Status: tooloutcome.Done, Found: true}
	cases := &fakeStates{states: map[string]string{CaseIDFor(tenant, "tc-refused"): StateExecuting, CaseIDFor(tenant, "tc-found"): StateExecuting}}
	r := PayOutcomes{Tools: fakeTools{"tc-refused": refused, "tc-found": found, "tc-found-other": found}, Cases: cases}
	got, err := r.Outcomes(context.Background(), tenant, []string{"tc-refused", "tc-found", "tc-found-other", "tc-none"})
	if err != nil {
		t.Fatal(err)
	}
	// The found pay's case is still executing: it reads sending, never done (the 1 Dec shape). A found call with no
	// case is the gateway's, as recorded.
	if got["tc-refused"] != refused || got["tc-found"].Status != tooloutcome.Sending || got["tc-found-other"] != found || len(got) != 3 {
		t.Fatalf("got %+v, asked %v", got, cases.asked)
	}
	done := fakeTools{"tc-held": {Status: tooloutcome.Done}}
	if _, err := (PayOutcomes{Tools: done, Cases: &fakeStates{err: errors.New("down")}}).Outcomes(context.Background(), tenant, []string{"tc-held"}); err == nil {
		t.Fatal("the cases unread, the read said nothing wrong")
	}
	if _, err := (PayOutcomes{Tools: done, Args: fakeArgs{err: errors.New("down")}, Cases: &fakeStates{pays: map[string]bool{"tc-held": true}}}).Outcomes(context.Background(), tenant, []string{"tc-held"}); err == nil {
		t.Fatal("the arguments unread, the read said nothing wrong")
	}
	// Without a case store, it's the gateway's read.
	if got, _ := (PayOutcomes{Tools: done}).Outcomes(context.Background(), tenant, []string{"tc-held"}); got["tc-held"].Status != tooloutcome.Done {
		t.Fatalf("got %+v", got)
	}
}

// States reads each case's latest version's state, in the tenant asked only.
func TestStatesReadsEachCasesLatestVersion(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := newCase(t, "pc_states")
	open(t, s, c)
	c2 := c
	c2.Version = 2
	open(t, s, c2)
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET state = 'not_bought' WHERE case_id = 'pc_states' AND version = 2`); err != nil {
		t.Fatal(err)
	}
	got, err := s.States(ctx, c.Tenant, []string{"pc_states", "pc_none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["pc_states"] != StateNotBought {
		t.Fatalf("got %v", got)
	}
	if other, err := s.States(ctx, "t_other", []string{"pc_states"}); err != nil || len(other) != 0 {
		t.Fatalf("another tenant read %v %v", other, err)
	}
}

// Invariant: only a pay KIFF bound to a case reads as that case, and a call reads as one case only
// Category: money
// Attack: a done call of another tool (a refund) carries purchase.lease.case of a not_bought case in its own arguments,
// so its owner would read "Not bought" for a refund that happened; or a call names two cases and its line flips
// Refused: a lease counts only on a call KIFF bound as a case's pay (PayCalls), and then it is the call's one case
func TestOnlyABoundPayTakesItsLeasesCaseAndACallHasOneCase(t *testing.T) {
	const tenant = "t_acme"
	done := tooloutcome.Outcome{Status: tooloutcome.Done}
	lease := json.RawMessage(`{"purchase":{"lease":{"case":"pc_leased","version":1}}}`)
	// A refund carrying a lease it wrote itself: not a bound pay, so it stays done.
	cases := &fakeStates{states: map[string]string{"pc_leased": StateNotBought}}
	r := PayOutcomes{Tools: fakeTools{"tc-refund": done}, Args: fakeArgs{args: map[string]json.RawMessage{"tc-refund": lease}}, Cases: cases}
	got, err := r.Outcomes(context.Background(), tenant, []string{"tc-refund"})
	if err != nil || got["tc-refund"] != done {
		t.Fatalf("a refund carrying a lease: %+v %v", got, err)
	}
	// A bound pay whose own id also opened a case: the lease's case is its one case, every read alike.
	for i := 0; i < 20; i++ {
		cases := &fakeStates{states: map[string]string{"pc_leased": StateDone, CaseIDFor(tenant, "tc-pay"): StateNotBought}, pays: map[string]bool{"tc-pay": true}}
		r := PayOutcomes{Tools: fakeTools{"tc-pay": done}, Args: fakeArgs{args: map[string]json.RawMessage{"tc-pay": lease}}, Cases: cases}
		got, err := r.Outcomes(context.Background(), tenant, []string{"tc-pay"})
		if err != nil || got["tc-pay"] != done {
			t.Fatalf("read %d: %+v %v", i, got, err)
		}
		if len(cases.asked) != 1 || len(cases.asked[0]) != 1 || cases.asked[0][0] != "pc_leased" {
			t.Fatalf("asked %v", cases.asked)
		}
	}
}

// PayCalls reads only the browser's pay bindings, by its served name (a grant's mark included), in the tenant asked.
func TestPayCallsAreBrowsePayBindingsOnly(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	if _, err := s.Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS cloud_meta.permit_bindings (tenant_id TEXT NOT NULL, op TEXT NOT NULL, tool TEXT NOT NULL,
		args_sha256 TEXT NOT NULL, audience TEXT NOT NULL, permit_jti TEXT, minted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id, op))`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `DELETE FROM cloud_meta.permit_bindings WHERE op LIKE 'tc-pc-%'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO cloud_meta.permit_bindings (tenant_id, op, tool, args_sha256, audience, created_at) VALUES
		('t_acme', 'tc-pc-pay', 'browse_pay', 'x', 'a', now()), ('t_acme', 'tc-pc-refund', 'refund', 'x', 'a', now()), ('t_other', 'tc-pc-other', 'browse_pay', 'x', 'a', now()),
		('t_acme', 'tc-pc-marked', 'browse_pay_k3x9', 'x', 'a', now()), ('t_acme', 'tc-pc-odd', 'browse_pay_K3X9', 'x', 'a', now()), ('t_acme', 'tc-pc-payments', 'browse_payments', 'x', 'a', now())`); err != nil {
		t.Fatal(err)
	}
	got, err := s.PayCalls(ctx, "t_acme", []string{"tc-pc-pay", "tc-pc-refund", "tc-pc-other", "tc-pc-marked", "tc-pc-odd", "tc-pc-payments"})
	if err != nil || len(got) != 2 || !got["tc-pc-pay"] || !got["tc-pc-marked"] {
		t.Fatalf("got %v %v", got, err)
	}
}

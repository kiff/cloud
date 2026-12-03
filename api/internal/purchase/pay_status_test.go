package purchase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// moneyStates is fakeStates with each case's money, as Store.MoneyOf reads it.
type moneyStates struct {
	*fakeStates
	money map[string]string
	err   error
	read  []string
}

func (m *moneyStates) MoneyOf(_ context.Context, _ string, caseID string) (string, error) {
	m.read = append(m.read, caseID)
	return m.money[caseID], m.err
}

// Invariant: a taf's runtime reads its pay's outcome as Activity does, and "done" with captured money only when KIFF's
// case says it was bought and the card's events say the money was captured
// Category: money
// Attack: planque's pay task reports success before the shop's order or any money; or the money is only authorized
// and could still be released; a taf told "the payment went through" for either
// Refused: Pay reads the case: sending until it ends, done only once bought, captured only from the card's events
func TestPayReadsTheCaseAndItsMoney(t *testing.T) {
	at := time.Date(2026, 12, 3, 13, 18, 44, 0, time.UTC)
	const tenant = "t_acme"
	caseOf := CaseIDFor(tenant, "p1")
	for _, c := range []struct {
		name  string
		tool  *tooloutcome.Outcome
		state string
		money string
		want  PayStatus
	}{
		// The tool's success with no case settled yet, so no money yet: still sending.
		{"tool done, case executing", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateExecuting, MoneyNone, PayStatus{Status: tooloutcome.Sending}},
		{"tool done, case approved", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateApproved, "", PayStatus{Status: tooloutcome.Sending}},
		{"bought, captured", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyCaptured, PayStatus{Status: tooloutcome.Done, Money: PayCaptured}},
		{"bought, captured in parts", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneySplit, PayStatus{Status: tooloutcome.Done, Money: PayCaptured}},
		{"bought, captured less", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyCapturedLess, PayStatus{Status: tooloutcome.Done, Money: PayCaptured}},
		{"bought, authorized only", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyAuthorized, PayStatus{Status: tooloutcome.Done, Money: PayAuthorized}},
		// Captured past what was authorized, or with none: not the payment approved, never "captured".
		{"bought, captured more", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyOverCapture, PayStatus{Status: tooloutcome.Done, Money: PayDiffers}},
		{"bought, force-captured", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyForceCapture, PayStatus{Status: tooloutcome.Done, Money: PayDiffers}},
		// A pay with no case (purchase opening off, or no purchase on it): the gateway's done is never "bought".
		{"tool done, no case", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, "", MoneyCaptured, PayStatus{Status: tooloutcome.Sending}},
		{"found, no case", &tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, "", MoneyCaptured, PayStatus{Status: tooloutcome.Sending}},
		// Neither captured nor standing as authorized: says neither, never "captured".
		{"bought, reversed", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyReversed, PayStatus{Status: tooloutcome.Done}},
		{"bought, refunded", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateDone, MoneyRefunded, PayStatus{Status: tooloutcome.Done}},
		// KIFF couldn't tell, and asks the owner "Did this happen?".
		{"unknown", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateUnknown, MoneyAuthorized, PayStatus{Status: tooloutcome.Unknown, Asked: true}},
		{"not bought", &tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, StateNotBought, MoneyNone, PayStatus{Status: tooloutcome.RefusedByTool}},
		// Found at the vendor (status evidence): still the case's word, never done before it says bought.
		{"found, case executing", &tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, StateExecuting, MoneyNone, PayStatus{Status: tooloutcome.Sending}},
		{"found, bought, captured", &tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, StateDone, MoneyCaptured, PayStatus{Status: tooloutcome.Done, Money: PayCaptured}},
		{"found, bought, authorized only", &tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, StateDone, MoneyAuthorized, PayStatus{Status: tooloutcome.Done, Money: PayAuthorized}},
		{"found, not bought", &tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, StateNotBought, MoneyNone, PayStatus{Status: tooloutcome.RefusedByTool}},
		// Allowed, and no outcome recorded yet.
		{"no outcome yet", nil, "", "", PayStatus{Status: tooloutcome.Sending}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tools := fakeTools{}
			if c.tool != nil {
				tools["p1"] = *c.tool
			}
			states := map[string]string{}
			if c.state != "" {
				states[caseOf] = c.state
			}
			m := &moneyStates{fakeStates: &fakeStates{states: states}, money: map[string]string{caseOf: c.money}}
			got, err := PayOutcomes{Tools: tools, Cases: m}.Pay(context.Background(), tenant, "p1")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("Pay = %+v, want %+v", got, c.want)
			}
			// The money is read only for a pay its case says was bought.
			if (len(m.read) > 0) != (c.want.Status == tooloutcome.Done) {
				t.Fatalf("money read %v for %s", m.read, c.want.Status)
			}
		})
	}
}

// Invariant: a pay whose money can't be read is an error, never "done" with no money and never "captured"
// Category: money
// Attack: the card's events unreadable during an outage; a guess at the money told to the taf
// Refused: Pay answers the error, and the caller reads again later
func TestPayWithUnreadableMoneyIsAnError(t *testing.T) {
	const tenant = "t_acme"
	m := &moneyStates{fakeStates: &fakeStates{states: map[string]string{CaseIDFor(tenant, "p1"): StateDone}}, err: errors.New("down")}
	if _, err := (PayOutcomes{Tools: fakeTools{"p1": {Status: tooloutcome.Done}}, Cases: m}).Pay(context.Background(), tenant, "p1"); err == nil {
		t.Fatal("unreadable money: no error")
	}
	// The case's state unreadable too.
	s := &moneyStates{fakeStates: &fakeStates{err: errors.New("down")}}
	if _, err := (PayOutcomes{Tools: fakeTools{"p1": {Status: tooloutcome.Done}}, Cases: s}).Pay(context.Background(), tenant, "p1"); err == nil {
		t.Fatal("unreadable case: no error")
	}
}

// A handed-over pay's money is its leased case's, as its outcome is.
func TestPayReadsTheLeasedCasesMoney(t *testing.T) {
	const tenant = "t_acme"
	lease, _ := json.Marshal(map[string]any{"purchase": map[string]any{"lease": map[string]any{"case": "pc_leased"}}})
	m := &moneyStates{fakeStates: &fakeStates{states: map[string]string{"pc_leased": StateDone}, pays: map[string]bool{"p2": true}},
		money: map[string]string{"pc_leased": MoneyCaptured}}
	got, err := PayOutcomes{Tools: fakeTools{"p2": {Status: tooloutcome.Done}}, Args: fakeArgs{args: map[string]json.RawMessage{"p2": lease}}, Cases: m}.
		Pay(context.Background(), tenant, "p2")
	if err != nil || got != (PayStatus{Status: tooloutcome.Done, Money: PayCaptured}) || len(m.read) != 1 || m.read[0] != "pc_leased" {
		t.Fatalf("Pay = %+v, %v; money read %v", got, err, m.read)
	}
}

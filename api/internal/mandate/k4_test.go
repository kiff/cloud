package mandate_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

func k4Req(class string, args map[string]string) mandate.Request {
	r := req("agent://refund-agent", "REFUND_INVOICE", "PAID", map[string]int64{"amount_cents": 100})
	r.K4, r.Class, r.ClassArgs = true, class, args
	return r
}

// K4: on an account K4 is on for, an irreversible, delete or money call is
// refused until the Card opens its category for the action; a read or a
// write is decided as before; an opening may name one argument's value.
// Category: authority
// Attack: a taf calls a money, delete or send tool its Card grants by name, though the owner never opened that category
// Refused: category_closed, before anything is counted, unless every covering Card opens that class for the action (for the call's value, when the opening names one)
func TestK4RefusesAGatedClassUntilTheCardOpensIt(t *testing.T) {
	m := spendMandate(500000)
	for _, class := range []string{"irreversible", "delete", "money"} {
		d, err := mandate.Evaluate([]mandate.Mandate{m}, k4Req(class, nil), used(0), base)
		if err != nil || d.Outcome != mandate.OutcomeCategoryClosed || d.MandateID != m.ID || !strings.Contains(d.Reason, class) {
			t.Errorf("%s, not opened: %+v %v", class, d, err)
		}
	}
	for _, class := range []string{"read", "write"} {
		if d, _ := mandate.Evaluate([]mandate.Mandate{m}, k4Req(class, nil), used(0), base); !d.Allowed() {
			t.Errorf("%s: %+v", class, d)
		}
	}
	// Off K4, a money call is decided as before.
	off := k4Req("money", nil)
	off.K4 = false
	if d, _ := mandate.Evaluate([]mandate.Mandate{m}, off, used(0), base); !d.Allowed() {
		t.Errorf("off K4: %+v", d)
	}
	// Opened for money: allowed, and still counted against the Card's limits.
	open := spendMandate(500000)
	open.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
	if d, _ := mandate.Evaluate([]mandate.Mandate{open}, k4Req("money", nil), used(0), base); !d.Allowed() {
		t.Errorf("money opened: %+v", d)
	}
	if d, _ := mandate.Evaluate([]mandate.Mandate{open}, k4Req("money", nil), used(499950), base); d.Allowed() {
		t.Errorf("money opened, over the limit: %+v", d)
	}
	// Opening money doesn't open delete or irreversible.
	if d, _ := mandate.Evaluate([]mandate.Mandate{open}, k4Req("delete", nil), used(0), base); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("delete with money opened: %+v", d)
	}
	// An opening for one value of one argument: that value only.
	fin := spendMandate(500000)
	fin.Grants[0].Opens = []mandate.Opening{{Class: "irreversible", Argument: "status", Value: "finalize"}}
	if d, _ := mandate.Evaluate([]mandate.Mandate{fin}, k4Req("irreversible", map[string]string{"status": "finalize"}), used(0), base); !d.Allowed() {
		t.Errorf("finalize opened: %+v", d)
	}
	for _, args := range []map[string]string{nil, {"status": "cancel"}, {"other": "finalize"}} {
		if d, _ := mandate.Evaluate([]mandate.Mandate{fin}, k4Req("irreversible", args), used(0), base); d.Outcome != mandate.OutcomeCategoryClosed {
			t.Errorf("finalize opened, call %v: %+v", args, d)
		}
	}
	// Two covering Cards: both must open it.
	other := spendMandate(500000)
	other.ID = "mdt-2"
	if d, _ := mandate.Evaluate([]mandate.Mandate{open, other}, k4Req("money", nil), used(0), base); d.Outcome != mandate.OutcomeCategoryClosed || d.MandateID != "mdt-2" {
		t.Errorf("one of two Cards opens money: %+v", d)
	}
}

// Opening a category is a widening, so a window tap can't do it; keeping or
// narrowing one isn't.
func TestOpeningACategoryWidensTheCard(t *testing.T) {
	cur := spendMandate(500000)
	next := spendMandate(500000)
	next.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
	ws := mandate.Widens(&cur, next)
	if len(ws) != 1 || ws[0].Kind != "opens" || !strings.Contains(ws[0].Words, "move money") {
		t.Fatalf("opening money: %+v", ws)
	}
	if ws := mandate.Widens(&next, next); len(ws) != 0 {
		t.Errorf("kept: %+v", ws)
	}
	if ws := mandate.Widens(&next, cur); len(ws) != 0 {
		t.Errorf("closed again: %+v", ws)
	}
	narrow := spendMandate(500000)
	narrow.Grants[0].Opens = []mandate.Opening{{Class: "money", Argument: "kind", Value: "refund"}}
	if ws := mandate.Widens(&next, narrow); len(ws) != 0 {
		t.Errorf("narrowed to one value: %+v", ws)
	}
	if ws := mandate.Widens(&narrow, next); len(ws) != 1 {
		t.Errorf("widened from one value to all: %+v", ws)
	}
	// The owner reads what the agent may now do, never a class name.
	finalize := spendMandate(500000)
	finalize.Grants[0].Opens = []mandate.Opening{{Class: "irreversible", Argument: "operation", Value: "finalize"}}
	if ws := mandate.Widens(&cur, finalize); len(ws) != 1 || !strings.HasSuffix(ws[0].Words, "do what can't be undone (only operation finalize)") {
		t.Errorf("opening finalize: %+v", ws)
	}
	del := spendMandate(500000)
	del.Grants[0].Opens = []mandate.Opening{{Class: "delete"}}
	if ws := mandate.Widens(&cur, del); len(ws) != 1 || !strings.HasSuffix(ws[0].Words, " delete") || strings.Contains(ws[0].Words, "calls") {
		t.Errorf("opening delete: %+v", ws)
	}
}

// A Card opens only irreversible, delete or money, each once, with an
// argument and its value together.
func TestACardOpensOnlyAGatedClass(t *testing.T) {
	for name, os := range map[string][]mandate.Opening{
		"read":           {{Class: "read"}},
		"write":          {{Class: "write"}},
		"unknown":        {{Class: "spend"}},
		"argument alone": {{Class: "money", Argument: "kind"}},
		"value alone":    {{Class: "money", Value: "x"}},
		"twice":          {{Class: "money"}, {Class: "money"}},
		"control":        {{Class: "money", Argument: "k\n", Value: "v"}},
	} {
		if err := mandate.ValidateOpensForTest("REFUND_INVOICE", os); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := mandate.ValidateOpensForTest("REFUND_INVOICE", []mandate.Opening{{Class: "money"}, {Class: "irreversible", Argument: "status", Value: "finalize"}}); err != nil {
		t.Errorf("good openings: %v", err)
	}
}

// A browser's fill and click (browse_act) is irreversible on the universal
// classes because no rule knows its verb, and it is never opened by a draft
// on its own (draftOpenings skips a class "unknown is closed" alone made).
// So a Card that grants it and counts its calls refuses the first one until
// its grant opens irreversible; opened, it reaches the Card's own limits,
// and opening it opens no money and no delete.
// Category: authority
// Attack: a Card grants a browser's fill and click by name with a day's count, and the taf fills a form though the grant never opened irreversible calls
// Refused: category_closed, before anything is counted, until the grant opens irreversible; opened, the Card's count decides, and money and delete stay closed
func TestK4BrowseActRefusedUntilItsGrantOpensIrreversible(t *testing.T) {
	card := func(limit int64, onExceed string, opens []mandate.Opening) mandate.Mandate {
		return mandate.Mandate{
			ID: "mdt-act", TenantID: "t1", Subject: "agent://browser", Domain: "billing", Environment: "prod",
			Grants:     []mandate.Grant{{Action: "browse_act_4vxj", Opens: opens}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: limit, Window: mandate.WindowCalendarDay}},
			OnExceed:   onExceed,
			ValidFrom:  base.Add(-24 * time.Hour), ValidUntil: base.Add(24 * time.Hour),
		}
	}
	fill := func(class string) mandate.Request {
		return mandate.Request{Subject: "agent://browser", Domain: "billing", Environment: "prod", Action: "browse_act_4vxj",
			K4: true, Class: class, ClassBy: mandate.ClassByUnknown}
	}
	irreversible := []mandate.Opening{{Class: "irreversible"}}
	// The Card as first drafted: 60 fills a day, nothing opened.
	if d, _ := mandate.Evaluate([]mandate.Mandate{card(60, mandate.OnExceedRefuse, nil)}, fill("irreversible"), used(0), base); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("60 a day, not opened: %+v", d)
	}
	// Opened: the Card's count decides.
	if d, _ := mandate.Evaluate([]mandate.Mandate{card(60, mandate.OnExceedRefuse, irreversible)}, fill("irreversible"), used(0), base); !d.Allowed() {
		t.Errorf("60 a day, opened: %+v", d)
	}
	// Opened on a Card that asks for every call: past its count of 0, not closed.
	if d, _ := mandate.Evaluate([]mandate.Mandate{card(0, mandate.OnExceedOwner, irreversible)}, fill("irreversible"), used(0), base); d.Outcome == mandate.OutcomeCategoryClosed || d.Allowed() {
		t.Errorf("every call asks, opened: %+v", d)
	}
	// Opening irreversible opens neither money nor delete on it.
	for _, class := range []string{"money", "delete"} {
		if d, _ := mandate.Evaluate([]mandate.Mandate{card(60, mandate.OnExceedRefuse, irreversible)}, fill(class), used(0), base); d.Outcome != mandate.OutcomeCategoryClosed {
			t.Errorf("%s with irreversible opened: %+v", class, d)
		}
	}
}

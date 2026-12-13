package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// cardsKinds answers KindClass from the Cards given, as KIFF's store would.
type cardsKinds struct{ ms []mandate.Mandate }

func (c cardsKinds) Authorize(context.Context, string, string, mandate.Request) (mandate.Decision, error) {
	return mandate.Decision{}, nil
}
func (c cardsKinds) Covers(context.Context, string, mandate.Request) (bool, error) { return true, nil }
func (c cardsKinds) KindClass(_ context.Context, _ string, req mandate.Request) (string, error) {
	return mandate.KindClass(c.ms, req, time.Now()), nil
}

const personReadTool = "STRIPE_API_DETAILS"

// personReadCard is a Card on which the person signed that the tool only
// reads (kind read, from the person), opened for its class, with a count of
// n calls a day (0: none).
func personReadCard(id, kind, from string, n int64) mandate.Mandate {
	m := mandate.Mandate{ID: id, TenantID: "t_k4", Subject: "agent://taf", Domain: gatewayDomain,
		Grants:    []mandate.Grant{{Action: personReadTool, Kind: kind, KindFrom: from, Opens: []mandate.Opening{{Class: "irreversible"}}}},
		ValidFrom: time.Unix(0, 0), ValidUntil: time.Now().Add(time.Hour)}
	if n > 0 {
		m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: n, Window: mandate.WindowCalendarDay}}
	}
	return m
}

// decided is the call as KIFF decides it under ms: classInto, then whether
// the Cards answer its ask (mandate.CardsAnswer). c is what the gateway sent.
func decided(ms []mandate.Mandate, c callClass) mandate.Request {
	h := &ProposalsHandler{mandates: cardsKinds{ms}}
	r := mandate.Request{Subject: "agent://taf", Domain: gatewayDomain, Action: personReadTool}
	h.classInto(withClass(context.Background(), c), "t_k4", &r)
	return mandate.CardsAnswer(ms, r, time.Now())
}

// The gateway's call for a vendor-read-only tool no rule knows: irreversible
// by "unknown is closed", with a floor of read (gateway.Tool.PersonMaySayRead).
var unknownReadOnly = callClass{class: "irreversible", by: mandate.ClassByUnknown, floor: "read"}

// The person's read on such a tool runs without asking, inside the count of
// a Card that opened it, and is never decided as a read or a write: past the
// count, with no count, on another Card, or unsigned, it asks each call.
// Category: authority
// Attack: a tool no rule knows, signed "only reads" by the person, runs free and unlimited, or a second Card's silence lets it through
// Refused: decided as irreversible, answered only by every covering Card that opened it and holds a count; otherwise asked each call
func TestAPersonsReadRunsOnlyInsideACount(t *testing.T) {
	counted := personReadCard("c1", "read", "person", 20)
	r := decided([]mandate.Mandate{counted}, unknownReadOnly)
	if r.Class != mandate.ClassIrreversible || !r.OwnerAskUnlessCounted || r.OwnerAsk != "" {
		t.Errorf("the person's read, opened and counted: class %s, unless counted %v, ask %q", r.Class, r.OwnerAskUnlessCounted, r.OwnerAsk)
	}

	// The ninth plant: a grant whose Card holds no count still asks each call.
	noCount := decided([]mandate.Mandate{personReadCard("c2", "read", "person", 0)}, unknownReadOnly)
	if noCount.Class != mandate.ClassIrreversible || noCount.OwnerAsk != words.OwnerAskEachCall {
		t.Errorf("the person's read, no count: class %s, ask %q", noCount.Class, noCount.OwnerAsk)
	}

	// Any kind below irreversible on such a call is the same: a write the
	// person signed is never a write that runs ungated.
	write := decided([]mandate.Mandate{personReadCard("c3", "write", "person", 20)}, unknownReadOnly)
	if write.Class != mandate.ClassIrreversible || !write.OwnerAskUnlessCounted {
		t.Errorf("a signed write on an unknown tool: class %s, unless counted %v", write.Class, write.OwnerAskUnlessCounted)
	}
	writeNoCount := decided([]mandate.Mandate{personReadCard("c3b", "write", "person", 0)}, unknownReadOnly)
	if writeNoCount.OwnerAsk == "" {
		t.Errorf("a signed write on an unknown tool, no count: ran without asking")
	}

	// The same tool on another Card that signs no kind: the strictest decides,
	// so the call asks each call, as an unknown one does.
	other := personReadCard("c4", "", "", 20)
	both := decided([]mandate.Mandate{counted, other}, unknownReadOnly)
	if both.Class != mandate.ClassIrreversible || both.OwnerAsk != words.OwnerAskUnknownMoney || both.OwnerAskUnlessCounted {
		t.Errorf("the same tool on another Card: class %s, ask %q, unless counted %v", both.Class, both.OwnerAsk, both.OwnerAskUnlessCounted)
	}

	// Unsigned: as before, asked each call with the unknown words.
	unsigned := decided([]mandate.Mandate{other}, unknownReadOnly)
	if unsigned.OwnerAsk != words.OwnerAskUnknownMoney || unsigned.OwnerAskUnlessCounted {
		t.Errorf("unsigned: ask %q, unless counted %v", unsigned.OwnerAsk, unsigned.OwnerAskUnlessCounted)
	}
}

// A tool its vendor marks as a write gets no read floor from the gateway, so
// the person's read lowers nothing: KIFF floors it at its class, and it asks
// each call. A floor of read beside money or a reviewed call is never read.
// Category: authority
// Attack: a person signs read on a tool the vendor marks as a write, or a read floor arrives beside a money or reviewed call
// Refused: the floor is the class; the call asks each call
func TestAPersonsReadLowersNothingWithoutAReadFloor(t *testing.T) {
	card := personReadCard("c1", "read", "person", 20)
	vendorWrite := decided([]mandate.Mandate{card}, callClass{class: "irreversible", by: mandate.ClassByUnknown, floor: "irreversible"})
	if vendorWrite.Class != mandate.ClassIrreversible || vendorWrite.OwnerAsk != words.OwnerAskUnknownMoney || vendorWrite.OwnerAskUnlessCounted {
		t.Errorf("a vendor write: class %s, ask %q, unless counted %v", vendorWrite.Class, vendorWrite.OwnerAsk, vendorWrite.OwnerAskUnlessCounted)
	}
	for _, c := range []callClass{{class: "money", floor: "read"}, {class: "irreversible", reviewed: true, floor: "read"}} {
		kr := &kindAuthorizer{kind: "irreversible"}
		h := &ProposalsHandler{mandates: kr}
		r := mandate.Request{Action: personReadTool}
		h.classInto(withClass(context.Background(), c), "t_k4", &r)
		if kr.seen.ClassFloor != c.class {
			t.Errorf("%+v: floor %q read", c, kr.seen.ClassFloor)
		}
	}
	// The gateway's money call (an amount named on such a tool) asks each call.
	money := decided([]mandate.Mandate{card}, callClass{class: "money", floor: "money"})
	if money.Class != mandate.ClassMoney || money.OwnerAsk != words.OwnerAskEachCall {
		t.Errorf("an amount named: class %s, ask %q", money.Class, money.OwnerAsk)
	}
}

// Only the person signs a read: a draft that brings one is refused (a draft
// never lowers a kind), a Card that says its read came from anyone else is
// invalid, and the person's own signed change passes the floor check only on
// a tool whose stored floor is a read.
// Category: authority
// Attack: Coach drafts read for an unknown tool, or a Card claims its read came from review or a guess
// Refused: the draft is refused below its class; a read from anyone but the person is an invalid Card; a read on a tool whose floor isn't read is below its floor
func TestOnlyThePersonSignsARead(t *testing.T) {
	readFloor := map[string]tooloutcome.ToolClass{personReadTool: {Class: "irreversible", Unknown: true, Floor: "read"}}
	card := personReadCard("c1", "read", "person", 20)
	if msg := kindBelowClass(card, readFloor); msg == "" {
		t.Error("a draft with the person's read passed")
	}
	if msg := kindBelowFloor(card, readFloor); msg != "" {
		t.Errorf("the person's signed read, read floor: %s", msg)
	}
	held := map[string]tooloutcome.ToolClass{personReadTool: {Class: "irreversible", Unknown: true, Floor: "irreversible"}}
	if msg := kindBelowFloor(card, held); msg == "" {
		t.Error("the person's read on a tool whose floor is its class passed")
	}
	for _, from := range []string{"", "reviewed", "app", "guess"} {
		if mandate.KindValid("read", from) {
			t.Errorf("a read from %q is valid", from)
		}
	}
}

// On a tool whose floor is a read, the person says it only reads or leaves
// it: a write there has no words and is refused, and so is a read that says
// it came from anyone but the person.
// Category: authority
// Attack: a Card signs write on a tool no rule knows, or a read whose kind_from isn't the person
// Refused: below the floor's words, named on every route
func TestAReadFloorTakesOnlyThePersonsRead(t *testing.T) {
	readFloor := map[string]tooloutcome.ToolClass{personReadTool: {Class: "irreversible", Unknown: true, Floor: "read"}}
	if msg := kindBelowFloor(personReadCard("c1", "write", "person", 20), readFloor); msg == "" {
		t.Error("a write on a read floor passed")
	}
	for _, from := range []string{"", "guess", "app", "reviewed"} {
		if msg := kindBelowFloor(personReadCard("c1", "read", from, 20), readFloor); msg == "" {
			t.Errorf("a read from %q passed", from)
		}
	}
	if msg := kindUnworded(personReadCard("c1", "read", "person", 20), readFloor); msg != "" {
		t.Errorf("the person's read has no words: %s", msg)
	}
}

// A drafted Card shows a read floor only where the person's read would let
// the tool run within a count: the grant opens it for every call and the Card
// counts its calls. Elsewhere it shows the class, so the apps offer nothing
// below it, and "It only reads" is never offered where it changes nothing.
// Category: authority
// Attack: the approval offers "it only reads" on a Card with no count, where the person expects it to run on its own
// Refused: kind_floor is the tool's class unless the grant opens it and the Card counts its calls
func TestAReadFloorIsShownOnlyWhereItChangesSomething(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{personReadTool: {Class: "irreversible", Unknown: true, Floor: "read"}}
	shown := func(opens []any, aggregates []any) any {
		card := map[string]any{"domain": "gateway", "grants": []any{map[string]any{"action": personReadTool, "opens": opens}}, "aggregates": aggregates}
		withKindFloors(card, classes)
		return jsonObjects(card["grants"])[0]["kind_floor"]
	}
	every := []any{map[string]any{"class": "irreversible"}}
	count := []any{map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day"}}
	if f := shown(every, count); f != "read" {
		t.Errorf("opened and counted: %v", f)
	}
	for name, f := range map[string]any{
		"no count":          shown(every, nil),
		"not opened":        shown(nil, count),
		"opened on a value": shown([]any{map[string]any{"class": "irreversible", "argument": "path", "value": "/v1/customers"}}, count),
		"a count per item":  shown(every, []any{map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day", "per": "customer"}}),
		"a count of 0":      shown(every, []any{map[string]any{"quantity": "count", "limit": float64(0), "window": "calendar_day"}}),
		"an amount total":   shown(every, []any{map[string]any{"quantity": "sum(amount)", "limit": float64(5000), "window": "calendar_day"}}),
	} {
		if f != "irreversible" {
			t.Errorf("%s: kind_floor %v", name, f)
		}
	}
}

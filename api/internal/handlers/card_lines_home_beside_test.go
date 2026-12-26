package handlers

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// homeBesideWorld is a money tool, a Card that refuses past its limits (r) and
// one that comes home (h), both in force for the same agent: the
// refused-and-held pair a money rule is written as (cardsFromRules).
func homeBesideWorld(now time.Time) (map[string]tooloutcome.ToolClass, func(id, onExceed string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate) {
	classes := map[string]tooloutcome.ToolClass{"refund": {Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}}
	card := func(id, onExceed string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	return classes, card
}

func refundGrant(states ...string) mandate.Grant {
	return mandate.Grant{Action: "refund", EntityStates: states, Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}
}

func inForceLines(t *testing.T, m mandate.Mandate, classes map[string]tooloutcome.ToolClass, beside []mandate.Mandate, now time.Time) []string {
	t.Helper()
	v := mandateView(m, now)
	withInForceLines(v, &m, cardTools{}, classes, wordsIn("en"), beside, now)
	b, _ := json.Marshal(v)
	var shown map[string]any
	if err := json.Unmarshal(b, &shown); err != nil {
		t.Fatal(err)
	}
	for _, g := range jsonObjects(shown["grants"]) {
		if _, ok := g[homeBesideKey]; ok {
			t.Errorf("%s: a grant in force is served with %q", m.ID, homeBesideKey)
		}
	}
	return jsonStrings(shown["lines"])
}

// Invariant: a Card that refuses past its limits says a call is refused only where KIFF refuses it: where a Card in force
// beside it, or another of the same draft, comes home for the call, withOwnerAsk holds KIFF's ask for the owner, and the
// refusing Card's opening says the call asks
// Category: authority
// Attack: the refused-and-held pair a money rule is written as reads "May move money · Each call is refused" on its
// refusing Card, while KIFF holds every such call for the owner through the Card beside it
// Refused: "asks" beside a Card in force for the same agent, in force, that comes home and covers each call; "refused"
// alone, beside a Card held by another agent, one no longer in force, one that refuses too, or one that covers only some
// of the calls; the same pair in one draft reads "asks", and two drafted Cards that both refuse each read "refused"; the marker is never served
func TestARefusingCardBesideOneThatComesHomeSaysTheCallAsks(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	en := wordsIn("en")
	classes, card := homeBesideWorld(now)
	daily := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}
	r := card("r", mandate.OnExceedRefuse, refundGrant(), daily)
	h := card("h", mandate.OnExceedOwner, refundGrant())
	asks, refused := en.OpensMoney+" · "+en.EachCallAsks, en.OpensMoney+" · "+en.EachCallRefused

	if got := inForceLines(t, r, classes, []mandate.Mandate{r}, now); !slices.Contains(got, refused) {
		t.Errorf("a refusing Card alone: %q, want %q", got, refused)
	}
	if got := inForceLines(t, r, classes, []mandate.Mandate{r, h}, now); !slices.Contains(got, asks) || slices.Contains(got, refused) {
		t.Errorf("beside a Card that comes home: %q, want %q", got, asks)
	}
	other := h
	other.Subject = "agent://b"
	expired := h
	expired.ValidUntil = now.Add(-time.Minute)
	refusing := h
	refusing.OnExceed = mandate.OnExceedRefuse
	some := card("h", mandate.OnExceedOwner, refundGrant("pending"))
	for name, b := range map[string]mandate.Mandate{"another agent's": other, "no longer in force": expired, "refusing too": refusing, "covering some calls": some} {
		if got := inForceLines(t, r, classes, []mandate.Mandate{r, b}, now); !slices.Contains(got, refused) {
			t.Errorf("beside a Card %s: %q, want %q", name, got, refused)
		}
	}
	// Both scoped to the same state: the Card beside covers each of its calls.
	rp, hp := card("r", mandate.OnExceedRefuse, refundGrant("pending"), daily), card("h", mandate.OnExceedOwner, refundGrant("pending"))
	if got := inForceLines(t, rp, classes, []mandate.Mandate{rp, hp}, now); !slices.Contains(got, asks) || slices.Contains(got, refused) {
		t.Errorf("both scoped to pending: %q, want %q", got, asks)
	}
	// The Card that comes home reads as it did: its own ask.
	if got := inForceLines(t, h, classes, []mandate.Mandate{r, h}, now); !slices.Contains(got, asks) {
		t.Errorf("the Card that comes home: %q, want %q", got, asks)
	}

	// The same pair, drafted together, read before it's signed.
	drafted := func(ms ...mandate.Mandate) []map[string]any {
		var out []map[string]any
		for _, m := range ms {
			b, _ := json.Marshal(mandateView(m, now))
			var shown map[string]any
			_ = json.Unmarshal(b, &shown)
			withKindFloors(shown, classes)
			out = append(out, shown)
		}
		withLines(out, cardTools{}, false, en)
		for _, c := range out {
			for _, g := range jsonObjects(c["grants"]) {
				if _, ok := g[homeBesideKey]; ok {
					t.Errorf("a drafted grant is shown with %q", homeBesideKey)
				}
			}
		}
		return out
	}
	if got := jsonStrings(drafted(r)[0]["lines"]); !slices.Contains(got, refused) {
		t.Errorf("a refusing Card drafted alone: %q, want %q", got, refused)
	}
	if got := jsonStrings(drafted(r, h)[0]["lines"]); !slices.Contains(got, asks) || slices.Contains(got, refused) {
		t.Errorf("drafted beside a Card that comes home: %q, want %q", got, asks)
	}
	// Two drafted Cards that both refuse: neither takes the ask, so each reads refused.
	r2 := card("r2", mandate.OnExceedRefuse, refundGrant())
	for i, c := range drafted(r, r2) {
		if got := jsonStrings(c["lines"]); !slices.Contains(got, refused) || slices.Contains(got, asks) {
			t.Errorf("drafted beside another refusing Card (%d): %q, want %q", i, got, refused)
		}
	}
	// A Card that comes home, drafted for another reader: another agent, another domain or another environment.
	for name, edit := range map[string]func(*mandate.Mandate){
		"another agent's":     func(m *mandate.Mandate) { m.Subject = "agent://b" },
		"another domain's":    func(m *mandate.Mandate) { m.Domain = "billing" },
		"another environment": func(m *mandate.Mandate) { m.Environment = "test" },
	} {
		o := h
		edit(&o)
		if got := jsonStrings(drafted(r, o)[0]["lines"]); !slices.Contains(got, refused) || slices.Contains(got, asks) {
			t.Errorf("drafted beside a Card that comes home, %s: %q, want %q", name, got, refused)
		}
	}
	if got := jsonStrings(drafted(r, some)[0]["lines"]); !slices.Contains(got, refused) {
		t.Errorf("drafted beside a Card covering some calls: %q, want %q", got, refused)
	}
}

// Invariant: a Card in force is read beside the account's other Cards on the served path with its own identity, as a
// call is decided: a cap on one Card and the owner's total on another bound its money calls
// Category: authority
// Attack: the shown terms carry no tenant or holder, so no Card beside is ever read for them (sameReader), and a live
// Card's gate reads "asks" for calls KIFF runs within the two Cards' figures
// Refused: the served gate of a cap beside a total is limits, as gateOfBeside reads it; read alone, it asks
func TestACardInForceIsReadBesideTheOthersWithItsOwnIdentity(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	classes, card := homeBesideWorld(now)
	within := mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}}
	capped := within
	capped.PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	c := card("c", mandate.OnExceedOwner, capped)
	d := card("d", mandate.OnExceedOwner, within, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay})
	gate := func(beside ...mandate.Mandate) any {
		v := mandateView(c, now)
		withInForceLines(v, &c, cardTools{}, classes, wordsIn("en"), beside, now)
		return v["grants"].([]map[string]any)[0]["gate"]
	}
	if direct := gateOfBeside(c, c.Grants[0], classes["refund"], []mandate.Mandate{c, d}, now).gate; direct != gateLimits {
		t.Fatalf("gateOfBeside: %v", direct)
	}
	if got := gate(c, d); got != gateLimits {
		t.Errorf("served beside the total's Card: gate %v, want %v", got, gateLimits)
	}
	if got := gate(c); got != gateAsks {
		t.Errorf("served alone: gate %v, want %v", got, gateAsks)
	}
}

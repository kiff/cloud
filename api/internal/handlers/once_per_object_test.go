package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: the served gate reads a refund capped per call and counted once per charge, for ever, on a refusing Card
// beside it as running within its Cards exactly where the decision does: on the accounts named alone, for a money tool
// whose declared resource is its lookup's argument and which its contract declares
// Category: authority
// Attack: serve limits on an account not named, or for a tool whose object isn't KIFF's tool data, so the Card's lines
// say a refund runs on its own where KIFF holds it, or the other way
// Refused: Object is set only on a named account, from the tool's own resource; elsewhere the gate asks as before
func TestARefundOncePerChargeIsServedAsRunningWithinOnTheAccountsNamed(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tool := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", Resource: "charge", LookupArg: "charge",
		Declares: map[string]bool{"charge": true}}
	card := func(id, onExceed string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	opens := []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	capped := card("card-cap", mandate.OnExceedOwner, mandate.Grant{Action: "create_refund", Opens: opens,
		PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 500}}})
	once := card("card-once", mandate.OnExceedRefuse, mandate.Grant{Action: "create_refund", Opens: opens},
		mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"}, Limit: 1, Window: mandate.WindowLifetime})
	cards := []mandate.Mandate{capped, once}

	named := tool
	named.Object = objectOf(tool)
	if named.Object != "charge" {
		t.Fatalf("objectOf: %q, want charge", named.Object)
	}
	if v := gateOfBeside(capped, capped.Grants[0], named, cards, now); v.gate != gateLimits {
		t.Errorf("named, capped and once per charge beside: gate %s, want limits", v.gate)
	}
	if v := gateOfBeside(capped, capped.Grants[0], tool, cards, now); v.gate != gateAsks {
		t.Errorf("no object served: gate %s, want asks", v.gate)
	}
	for name, edit := range map[string]func(*tooloutcome.ToolClass){
		"a read":                    func(c *tooloutcome.ToolClass) { c.Class = mandate.ClassRead },
		"no resource":               func(c *tooloutcome.ToolClass) { c.Resource = "" },
		"a lookup on another field": func(c *tooloutcome.ToolClass) { c.LookupArg = "payment_intent" },
	} {
		c := tool
		edit(&c)
		if o := objectOf(c); o != "" {
			t.Errorf("%s: objectOf %q, want none", name, o)
		}
	}

	// The switch: an account named, and a tool whose contract declares the object.
	h := &MandatesHandler{oncePerObjectTenants: tenantSet([]string{"t-named"})}
	for tenant, want := range map[string]string{"t-named": "charge", "t-other": ""} {
		if got := h.servedObjects(tenant, map[string]tooloutcome.ToolClass{"create_refund": tool})["create_refund"].Object; got != want {
			t.Errorf("%s: Object %q, want %q", tenant, got, want)
		}
	}
	undeclared := tool
	undeclared.Declares = map[string]bool{}
	if got := h.servedObjects("t-named", map[string]tooloutcome.ToolClass{"create_refund": undeclared})["create_refund"].Object; got != "" {
		t.Errorf("a contract not declaring the charge: Object %q, want none", got)
	}
}

type fixedClasses map[string]tooloutcome.ToolClass

func (f fixedClasses) ToolClasses(context.Context, string) (map[string]tooloutcome.ToolClass, error) {
	return f, nil
}

// Invariant: a call's object comes from KIFF's record of the gateway's tool, on an account named, for a gateway call alone
// Category: authority
// Attack: a call on an account not named, or outside the gateway's domain, decided as bounded once per object
// Refused: ObjectArg is "" there, so the call needs an owner's total as before
func TestACallsObjectIsReadFromKIFFsToolRecordOnTheAccountsNamed(t *testing.T) {
	refund := tooloutcome.ToolClass{Class: mandate.ClassMoney, Resource: "charge", LookupArg: "charge"}
	h := &ProposalsHandler{}
	WithProposalsOncePerObject(fixedClasses{"create_refund": refund}, []string{" t-named ", ""})(h)
	for name, c := range map[string]struct{ tenant, domain, action, want string }{
		"named, gateway":     {"t-named", gatewayDomain, "create_refund", "charge"},
		"another account":    {"t-other", gatewayDomain, "create_refund", ""},
		"another domain":     {"t-named", "billing", "create_refund", ""},
		"a tool not on file": {"t-named", gatewayDomain, "read_charge", ""},
	} {
		if got := h.objectArg(context.Background(), c.tenant, c.domain, c.action); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

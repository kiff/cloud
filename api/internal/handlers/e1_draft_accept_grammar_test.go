package handlers

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// E1, the link "KIFF accepting a draft", table A: the grammar. Each row is a
// draft's body in, the exact status and refusal out, and why. A Card is the
// authority itself, so a field KIFF doesn't know is refused, never dropped:
// a Card stored without a term its author meant to set would bind less than
// they read. No model and no network: the rig is KIFF's own handler over
// memory stores. Rows that come from an end-to-end run cite what that run sent.

// e1Card is the rig's refund Card (card), with change applied to a copy.
func e1Card(change func(c map[string]any)) map[string]any {
	c := card("e1-refund", "rae")
	if change != nil {
		change(c)
	}
	return c
}

func e1Grant(c map[string]any) map[string]any { return c["grants"].([]map[string]any)[0] }
func e1Total(c map[string]any) map[string]any { return c["aggregates"].([]map[string]any)[0] }
func e1PerAction(c map[string]any) map[string]any {
	return e1Grant(c)["per_action_max"].([]map[string]any)[0]
}

type e1Row struct {
	id     string
	why    string
	change func(c map[string]any)
	code   int
	error  string // the refusal's exact words; "" for an accepted draft
}

func runE1(t *testing.T, rows []e1Row) {
	t.Helper()
	for _, row := range rows {
		t.Run(row.id, func(t *testing.T) {
			r := newDraftRig(t)
			code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{e1Card(row.change)}})
			got, _ := out["error"].(string)
			if code != row.code || got != row.error {
				t.Fatalf("%s (%s)\n got %d %q\nwant %d %q", row.id, row.why, code, got, row.code, row.error)
			}
		})
	}
}

const e1Accepted = http.StatusCreated

func TestE1DraftAcceptGrammar(t *testing.T) {
	runE1(t, []e1Row{
		// A1: a Card in the grammar is taken as it is.
		{"A1 the rig's Card", "every term known, every bound met", nil, e1Accepted, ""},
		// A2: what a Card does past a total is the Card's, never a grant's.
		{"A2 on_exceed on a grant", "run 21: Coach sent on_exceed in a grant four times",
			func(c map[string]any) { e1Grant(c)["on_exceed"] = "owner" }, http.StatusBadRequest, "card 0: json: unknown field \"on_exceed\""},
		{"A2 on_exceed on a total", "run 21: nested on_exceed has no place on a total",
			func(c map[string]any) { e1Total(c)["on_exceed"] = "owner" }, http.StatusBadRequest, "card 0: json: unknown field \"on_exceed\""},
		{"A2 on_exceed on a per-action limit", "run 21: nor on a per-action limit",
			func(c map[string]any) { e1PerAction(c)["on_exceed"] = "owner" }, http.StatusBadRequest, "card 0: json: unknown field \"on_exceed\""},
		{"A2 on_exceed owner on the Card", "the grammar's on_exceed ids",
			func(c map[string]any) { c["on_exceed"] = "owner" }, e1Accepted, ""},
		{"A2 on_exceed refuse on the Card", "the grammar's on_exceed ids",
			func(c map[string]any) { c["on_exceed"] = "refuse" }, e1Accepted, ""},
		{"A2 on_exceed ask on the Card", "not one of the grammar's on_exceed ids",
			func(c map[string]any) { c["on_exceed"] = "ask" }, http.StatusBadRequest, "card 0: on_exceed must be \"owner\" or \"refuse\""},
		// A3: an unknown field at every depth.
		{"A3 currency on the Card", "run 11: a currency off its rule",
			func(c map[string]any) { c["currency"] = "EUR" }, http.StatusBadRequest, "card 0: json: unknown field \"currency\""},
		{"A3 a served field on a grant", "tool_class is served, never sent back as a term",
			func(c map[string]any) { e1Grant(c)["tool_class"] = "money" }, http.StatusBadRequest, "card 0: json: unknown field \"tool_class\""},
		{"A3 an unknown field on a total", "a total takes only the grammar's fields",
			func(c map[string]any) { e1Total(c)["currency"] = "EUR" }, http.StatusBadRequest, "card 0: json: unknown field \"currency\""},
		{"A3 an unknown field on a per-action limit", "per_action_max takes quantity and max only",
			func(c map[string]any) { e1PerAction(c)["unit"] = "EUR" }, http.StatusBadRequest, "card 0: json: unknown field \"unit\""},
		{"A3 an unknown field on an opening", "an opening takes class, argument, value and within",
			func(c map[string]any) { e1Grant(c)["opens"] = []map[string]any{{"class": "money", "gate": "none"}} }, http.StatusBadRequest, "card 0: json: unknown field \"gate\""},
		{"A3 an unknown field on a purchase", "a purchase rule takes only its known terms",
			func(c map[string]any) {
				e1Grant(c)["purchase"] = map[string]any{"mode": "card", "currency": "EUR", "max_total": 1}
			}, http.StatusBadRequest, "card 0: json: unknown field \"max_total\""},
		// A4: each enum outside the grammar.
		{"A4 a window outside the grammar", "windows: calendar_day, rolling_1h, rolling_24h, rolling_7d, lifetime",
			func(c map[string]any) { e1Total(c)["window"] = "daily" }, http.StatusBadRequest, "card 0: mandate: invalid: mandate: unknown window: \"daily\""},
		{"A4 a quantity outside the grammar", "quantities: count, sum(<a declared parameter>)",
			func(c map[string]any) { e1Total(c)["quantity"] = "avg(amount_cents)" }, http.StatusBadRequest, "card 0: mandate: quantity must be `count` or `sum(<parameter>)`: got \"avg(amount_cents)\""},
		{"A4 a measure outside the grammar", "measures: attempts, effects",
			func(c map[string]any) { e1Total(c)["measure"] = "calls" }, http.StatusBadRequest, "card 0: mandate: invalid: measure must be attempts or effects"},
		{"A4 a sum over a parameter the action doesn't declare", "run 3: sum(amount) can't count a read",
			func(c map[string]any) { e1Total(c)["quantity"] = "sum(amount)" }, http.StatusBadRequest, "card 0: mandate: invalid: sum(amount) sums \"amount\", which action refund does not declare"},
		{"A4 what only the owner says of a tool", "said_of: signed with their own kind, on their own yes",
			func(c map[string]any) {
				g := c["grants"].([]map[string]any)[0]
				g["kind"], g["kind_from"], g["said_of"] = "write", "person", "sha256:"+strings.Repeat("a", 64)
				c["aggregates"] = append(c["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
			}, http.StatusBadRequest, "card 0: refund's kind is write, but KIFF has no class stored for it yet, so it can't say whether that lowers it; try again once the tool is recorded, or sign it with no kind"},
		// A5: each bound at its edge.
		{"A5 grants below grants_min", "bounds.grants_min 1",
			func(c map[string]any) { c["grants"] = []map[string]any{} }, http.StatusBadRequest, "card 0: mandate: invalid: at least one grant is required"},
		{"A5 a per-action max below per_action_max_min", "bounds.per_action_max_min 1",
			func(c map[string]any) { e1PerAction(c)["max"] = 0 }, http.StatusBadRequest, "card 0: mandate: invalid: the per-action limit for sum(amount_cents) on refund must be above zero"},
		{"A5 a title at title_max_characters", "bounds.title_max_characters 60, counted in characters",
			func(c map[string]any) { c["title"] = strings.Repeat("é", 60) }, e1Accepted, ""},
		{"A5 a title past title_max_characters", "bounds.title_max_characters 60",
			func(c map[string]any) { c["title"] = strings.Repeat("é", 61) }, http.StatusBadRequest, "card 0: mandate: invalid: title is 61 characters; at most 60"},
		{"A5 hold_expiry below its minimum", "bounds.hold_expiry_min_seconds 60",
			func(c map[string]any) { c["on_exceed"] = "owner"; c["hold_expiry"] = "59s" }, http.StatusBadRequest, "card 0: hold_expiry must be a duration between 1m0s and 168h0m0s, such as \"10m\" or \"24h\""},
		{"A5 hold_expiry at its minimum", "bounds.hold_expiry_min_seconds 60",
			func(c map[string]any) { c["on_exceed"] = "owner"; c["hold_expiry"] = "60s" }, e1Accepted, ""},
		{"A5 hold_expiry at its maximum", "bounds.hold_expiry_max_seconds 604800",
			func(c map[string]any) { c["on_exceed"] = "owner"; c["hold_expiry"] = "168h" }, e1Accepted, ""},
		{"A5 hold_expiry past its maximum", "bounds.hold_expiry_max_seconds 604800",
			func(c map[string]any) { c["on_exceed"] = "owner"; c["hold_expiry"] = "168h1s" }, http.StatusBadRequest, "card 0: hold_expiry must be a duration between 1m0s and 168h0m0s, such as \"10m\" or \"24h\""},
		// A6: a per-action cap only on a number the action declares.
		{"A6 a per-action max on an undeclared number", "grammar.go: per_action_max names a declared numeric parameter",
			func(c map[string]any) { e1PerAction(c)["quantity"] = "sum(fee_cents)" }, http.StatusBadRequest, "card 0: mandate: invalid: per-action limit sum(fee_cents) names \"fee_cents\", which action refund does not declare"},
		{"A6 a per-action count", "quantities: count has per_action false",
			func(c map[string]any) { e1PerAction(c)["quantity"] = "count" }, http.StatusBadRequest, "card 0: mandate: invalid: a per-action limit on refund must be sum(<parameter>); a count per action is always one"},
	})
}

// A1's other half: each field contract.Card and its grant carry has a row
// here. A field added to the Card without a case turns this red, so KIFF
// never accepts a term no table has pinned.
func TestE1DraftAcceptEveryFieldHasACase(t *testing.T) {
	tags := func(v any) []string {
		var out []string
		ty := reflect.TypeOf(v)
		for i := 0; i < ty.NumField(); i++ {
			name, _, _ := strings.Cut(ty.Field(i).Tag.Get("json"), ",")
			out = append(out, name)
		}
		slices.Sort(out)
		return out
	}
	cardFields := []string{"aggregates", "domain", "environment", "grants", "hold_expiry", "id", "kinds_said", "location", "on_exceed", "revoked_at", "subject", "subjects", "title", "valid_from", "valid_until"}
	grantFields := []string{"action", "entity_states", "kind", "kind_from", "next_steps", "opens", "per_action_max", "purchase", "resources", "said_of"}
	if got := tags(contract.Card{}); !slices.Equal(got, cardFields) {
		t.Fatalf("contract.Card's fields changed: %v; give each new one a row in table A", got)
	}
	if got := tags(contract.CardGrant{}); !slices.Equal(got, grantFields) {
		t.Fatalf("contract.CardGrant's fields changed: %v; give each new one a row in table A", got)
	}
}

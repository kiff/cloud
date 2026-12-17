package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: with the switch on, KIFF's ceiling is in a drafted Card's bytes exactly where KIFF's rules put it, a draft's own guard never stays, and a signed guard is never taken away
// Category: authority
// Attack: a model-written draft puts KIFF's ceiling beside the owner's totals, or leaves it off a lookups Card; a revision drops a guard the owner signed
// Refused: each case below; a Card that needs none and carries none keeps its bytes
func TestKIFFsCeilingIsInTheDraftWhereItsRulesPutIt(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classOf := func(a string) string { return map[string]string{"get_balance": "money", "list_orders": "read"}[a] }
	guard := `{"quantity":"count","limit":10000,"window":"calendar_day","origin":"guard"}`
	owner := `{"quantity":"count","limit":5,"window":"calendar_day"}`
	card := func(id, onExceed, grants, aggs string) (json.RawMessage, mandate.Mandate) {
		raw := `{"id":"` + id + `","subject":"agent://a","domain":"gateway","on_exceed":"` + onExceed + `","grants":` + grants
		if aggs != "" {
			raw += `,"aggregates":[` + aggs + `]`
		}
		raw += `}`
		m := mandate.Mandate{ID: id, Subject: "agent://a", Domain: "gateway", OnExceed: onExceed, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
		var g []mandate.Grant
		var parsed struct {
			Grants []struct {
				Action string `json:"action"`
				Opens  []struct {
					Class string `json:"class"`
				} `json:"opens"`
			} `json:"grants"`
		}
		_ = json.Unmarshal([]byte(raw), &parsed)
		for _, x := range parsed.Grants {
			gr := mandate.Grant{Action: x.Action}
			for _, o := range x.Opens {
				gr.Opens = append(gr.Opens, mandate.Opening{Class: o.Class})
			}
			g = append(g, gr)
		}
		m.Grants = g
		switch aggs {
		case guard:
			m.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()}
		case owner:
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}
		case owner + "," + guard:
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}, mandate.KIFFGuard()}
		}
		return json.RawMessage(raw), m
	}
	lookups := `[{"action":"get_balance","opens":[{"class":"money"}]}]`
	reads := `[{"action":"list_orders"}]`
	for name, c := range map[string]struct {
		grants, onExceed, aggs string
		inForce                []mandate.Mandate
		wantGuard, same        bool
	}{
		"lookups get it":                    {lookups, "owner", "", nil, true, false},
		"lookups keep a guard they drafted": {lookups, "owner", guard, nil, true, true},
		"reads get it":                      {reads, "refuse", "", nil, true, false},
		"a guard beside the owner's goes":   {reads, "refuse", owner + "," + guard, nil, false, false},
		"the owner's count alone is kept":   {reads, "refuse", owner, nil, false, true},
		"a revision keeps a signed guard": {`[{"action":"update_order"}]`, "owner", "",
			[]mandate.Mandate{{ID: "c1", Subject: "agent://a", Domain: "gateway", Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}}, true, false},
		"nothing needed, nothing drafted": {`[{"action":"update_order"}]`, "owner", "", nil, false, true},
	} {
		raw, m := card("c1", c.onExceed, c.grants, c.aggs)
		out, changed := guardsOnAccept([]json.RawMessage{raw}, []mandate.Mandate{m}, c.inForce, classOf, now)
		got := string(out[0])
		if has := strings.Contains(got, `"origin":"guard"`); has != c.wantGuard {
			t.Errorf("%s: guard %v in %s", name, has, got)
		}
		if strings.Count(got, `"origin":"guard"`) > 1 {
			t.Errorf("%s: two guards: %s", name, got)
		}
		if c.same && changed {
			t.Errorf("%s: changed bytes that needed no change: %s", name, got)
		}
	}
}

// Invariant: a Card issued directly is stored as signed; with the switch on, one that lacks KIFF's ceiling where KIFF's rules put it, or carries it where they don't, is refused, never rewritten
// Category: authority
// Attack: KIFF writes its ceiling into a Card after the person signed it, so the stored Card differs from the signed one; or a signed body keeps a ceiling beside the owner's own totals
// Refused: guardMismatch names the mismatch for each case, and is empty where the body agrees with KIFF's rules
func TestADirectlyIssuedCardMustAgreeWithKIFFsCeiling(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classOf := func(a string) string { return map[string]string{"get_balance": "money", "list_orders": "read"}[a] }
	lookups := mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}}}
	owner := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	withGuard := func(m mandate.Mandate, aggs ...mandate.Aggregate) mandate.Mandate {
		m.Aggregates = aggs
		return m
	}
	for name, c := range map[string]struct {
		m       mandate.Mandate
		refused bool
	}{
		"lookups without KIFF's ceiling":   {lookups, true},
		"lookups with it":                  {withGuard(lookups, mandate.KIFFGuard()), false},
		"the owner's count beside a guard": {withGuard(lookups, owner, mandate.KIFFGuard()), true},
		"the owner's count alone":          {withGuard(lookups, owner), false},
		"a write Card with a guard":        {mandate.Mandate{ID: "w", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "update_order"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}, true},
	} {
		if got := guardMismatch(c.m, nil, classOf, now) != ""; got != c.refused {
			t.Errorf("%s: refused %v, want %v", name, got, c.refused)
		}
	}
	// A revision of a Card in force that holds a signed guard may keep it.
	signed := mandate.Mandate{ID: "w", Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	rev := mandate.Mandate{ID: "w", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "update_order"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	if why := guardMismatch(rev, []mandate.Mandate{signed}, classOf, now); why != "" {
		t.Errorf("a revision keeping its signed guard was refused: %s", why)
	}
}

// Invariant: KIFF's ceiling is never taken as the owner's own count: a new Card or draft holding its shape with no origin is refused, and a revision keeps it only where the Card in force was signed with it
// Category: authority
// Attack: a draft writer puts the ceiling in with no origin, so KIFF reads 10,000 calls a day as the owner's count: an opened irreversible tool runs on its own (CountedOpening), and the person reads "10,000 calls a day" as a limit they set
// Refused: unmarkedCeilingWhy answers for that shape on a new Card and on a revision that adds it; KIFF's own ceiling, a count of another figure or window, a per-item one, and a revision keeping a signed one pass
func TestKIFFsCeilingIsNeverTheOwnersCount(t *testing.T) {
	count := func(limit int64, window mandate.Window, per string) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: per}, Limit: limit, Window: window}
	}
	card := func(aggs ...mandate.Aggregate) mandate.Mandate { return mandate.Mandate{ID: "c", Aggregates: aggs} }
	unmarked := count(mandate.GuardLimit, mandate.WindowCalendarDay, "")
	for name, c := range map[string]struct {
		m       mandate.Mandate
		refused bool
	}{
		"the ceiling with no origin":   {card(unmarked), true},
		"KIFF's own ceiling":           {card(mandate.KIFFGuard()), false},
		"the owner's 20 a day":         {card(count(20, mandate.WindowCalendarDay, "")), false},
		"10000 in a rolling hour":      {card(count(mandate.GuardLimit, mandate.WindowRollingHour, "")), false},
		"10000 a day for each invoice": {card(count(mandate.GuardLimit, mandate.WindowCalendarDay, "invoice")), false},
	} {
		if got := unmarkedCeilingWhy([]mandate.Mandate{c.m}, nil) != ""; got != c.refused {
			t.Errorf("%s: refused %v, want %v", name, got, c.refused)
		}
	}
	signed := card(unmarked)
	if why := unmarkedCeilingWhy([]mandate.Mandate{card(unmarked)}, []mandate.Mandate{signed}); why != "" {
		t.Errorf("a revision keeping its signed total was refused: %s", why)
	}
	other := signed
	other.ID = "d"
	if unmarkedCeilingWhy([]mandate.Mandate{card(unmarked)}, []mandate.Mandate{other, card(count(20, mandate.WindowCalendarDay, ""))}) == "" {
		t.Error("a Card took the shape from another Card's signed terms, or added it on revision")
	}
}

// listFails is a Card store whose list can't be read.
type listFails struct{ mandate.Store }

func (listFails) List(context.Context, string) ([]mandate.Mandate, error) {
	return nil, errors.New("connection reset")
}

// Invariant: every way a Card is made refuses KIFF's ceiling's shape with no origin: issued directly, drafted new, and drafted as a revision that adds it; a revision keeps it only where the Card in force was signed with it; an unreadable list of Cards in force takes nothing
// Category: authority
// Attack: the unmarked ceiling sent straight to issue or through an agent's draft, where the helper alone was checked; or a store read that fails and lets it through
// Refused: 422 with the reason on issue and on a draft; 503 when the Cards in force can't be read; origin guard, and a revision keeping a signed one, are taken
func TestEveryWayACardIsMadeRefusesAnUnmarkedCeiling(t *testing.T) {
	// With KIFF's ceiling off, the shape unmarked is issued as before.
	off := newDraftRig(t)
	offCard := card("before", "refund-agent")
	offCard["aggregates"] = []map[string]any{{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day"}}
	if rr := doApproved(t, off.mux, admin(), http.MethodPost, "/v1/me/mandates", offCard); rr.Code != http.StatusCreated {
		t.Errorf("with the switch off: %d %s", rr.Code, rr.Body.String())
	}
	r := newDraftRig(t, WithGuardOnAccept(true))
	const why = "a count of 10000 calls a calendar_day is KIFF's own safety ceiling: send it with origin guard, or set a count of your own"
	withCount := func(id, origin string) map[string]any {
		c := card(id, "refund-agent")
		agg := map[string]any{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day"}
		if origin != "" {
			agg["origin"] = origin
		}
		c["aggregates"] = []map[string]any{agg}
		return c
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", withCount("direct", "")); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), why) {
		t.Errorf("issued directly: %d %s", rr.Code, rr.Body.String())
	}
	// KIFF's own ceiling, marked, is never this refusal (whether KIFF puts one there is guardRefusal's).
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", withCount("marked-direct", "guard")); strings.Contains(rr.Body.String(), why) {
		t.Errorf("KIFF's own ceiling, issued directly: %d %s", rr.Code, rr.Body.String())
	}
	// A Card in force with KIFF's marked ceiling: a revision that drops the mark adds the unmarked shape.
	marked := mandate.Mandate{ID: "marked", TenantID: "t1", Subject: "refund-agent", Domain: "gateway", Grants: []mandate.Grant{{Action: "refund"}},
		Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	if err := r.store.Issue(context.Background(), marked, "alice"); err != nil {
		t.Fatal(err)
	}
	draft := func(c map[string]any) (int, string) {
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "refund-agent", "label": "Refunds", "cards": []any{c}})
		msg, _ := out["error"].(string)
		return code, msg
	}
	if code, msg := draft(withCount("drafted", "")); code != http.StatusUnprocessableEntity || msg != why {
		t.Errorf("drafted new: %d %s", code, msg)
	}
	if code, msg := draft(withCount("marked", "")); code != http.StatusUnprocessableEntity || msg != why {
		t.Errorf("a revision that adds it: %d %s", code, msg)
	}
	// A Card in force signed with it, from before the rule: a revision keeps it.
	signed := mandate.Mandate{ID: "kept", TenantID: "t1", Subject: "refund-agent", Domain: "gateway", Grants: []mandate.Grant{{Action: "refund"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay}}}
	if err := r.store.Issue(context.Background(), signed, "alice"); err != nil {
		t.Fatal(err)
	}
	if code, msg := draft(withCount("kept", "")); code != http.StatusCreated {
		t.Errorf("a revision keeping its signed total: %d %s", code, msg)
	}
	r.h.store = listFails{r.store}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", withCount("unread", "")); rr.Code != http.StatusServiceUnavailable {
		t.Errorf("the Cards in force unread: %d %s", rr.Code, rr.Body.String())
	}
}

// Invariant: a draft made from a Card (an allow from a hold, an agent's redraft) keeps each total whole: its item parameter and KIFF's ceiling as KIFF's
// Category: authority
// Attack: the allow or redraft drops origin, so KIFF's ceiling comes back as the owner's count of 10,000 calls a day (and the draft is then refused as an unmarked ceiling), or drops per, so a per-invoice total comes back as the Card's
// Refused: cardBodyOf and revisionBody keep per and origin guard, and leave an owner's total's origin out
func TestADraftMadeFromACardKeepsEachTotalWhole(t *testing.T) {
	m := mandate.Mandate{ID: "c", Subject: "a", Domain: "gateway", Grants: []mandate.Grant{{Action: "refund"}}, Aggregates: []mandate.Aggregate{
		mandate.KIFFGuard(),
		{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 1, Window: mandate.WindowCalendarDay},
		{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 500, Window: mandate.WindowCalendarDay},
	}}
	for name, got := range map[string][]mandateAggregateBody{
		"an allow":  cardBodyOf(m).Aggregates,
		"a redraft": revisionBody(mandate.Revision{Grants: m.Grants, Aggregates: m.Aggregates}, m).Aggregates,
	} {
		if len(got) != 3 || got[0].Origin != string(mandate.OriginGuard) || got[1].Per != "invoice" || got[1].Origin != "" || got[2].Quantity != "sum(amount_cents)" || got[2].Per != "" {
			t.Errorf("%s drafted the totals as %+v", name, got)
		}
	}
}

// Invariant: with KIFF's ceiling on, a signed draft's Cards are the bytes signed: KIFF never rewrites them after the
// signature, its preview refuses what a signed submit would refuse, and a draft it does rewrite (unsigned) waits for its owner
// Category: authority
// Attack: an app signs a draft whose ceiling KIFF's rules would strip or add, and KIFF stores the Cards changed after the
// signature (wider when it strips one), with the preview the app checked showing neither
// Refused: 409 for the signed submit and for the preview, nothing stored; an unsigned submit is rewritten and not confirmed
func TestASignedDraftIsNeverRewrittenAfterItsSignature(t *testing.T) {
	r := newDraftRig(t, WithGuardOnAccept(true))
	withGuard := func(id string) map[string]any {
		c := card(id, "rae")
		c["aggregates"] = append(c["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
		return c
	}
	stored := func(id string) bool {
		ds, _ := r.drafts.Waiting(context.Background(), "t1", r.now)
		for _, d := range ds {
			if strings.Contains(string(d.Cards), id) {
				return true
			}
		}
		return r.cardActive(id)
	}
	preview := func(c map[string]any) int {
		return do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}}).Code
	}

	// A guard where KIFF's rules put none (the Card has the owner's own total): signed, it's refused, and so is its preview.
	if code := preview(withGuard("rae-g")); code != http.StatusConflict {
		t.Fatalf("preview of a ceiling KIFF would strip: %d", code)
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withGuard("rae-g")}})
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), "safety ceiling") || stored("rae-g") {
		t.Fatalf("signed submit KIFF would rewrite: %d %v, stored %v", code, out, stored("rae-g"))
	}

	// The same draft unsigned: rewritten, and waiting for its owner, never confirmed at once.
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{withGuard("rae-u")}})
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if rr.Code != http.StatusCreated || d["status"] != "draft" || strings.Contains(rr.Body.String(), `"origin":"guard"`) || r.cardActive("rae-u") {
		t.Fatalf("unsigned rewrite: %d %s", rr.Code, rr.Body.String())
	}

	// The ceiling's shape with no origin: the preview refuses it as a submit does.
	unmarked := card("rae-n", "rae")
	unmarked["aggregates"] = append(unmarked["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day"})
	if code := preview(unmarked); code != http.StatusUnprocessableEntity {
		t.Fatalf("preview of an unmarked ceiling: %d", code)
	}

	// A draft KIFF wouldn't change: previewed, signed and stored byte for byte.
	plain := card("rae-p", "rae")
	if code := preview(plain); code != http.StatusOK {
		t.Fatalf("preview of a draft KIFF keeps: %d", code)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{plain}})
	if code != http.StatusCreated || out["status"] != "confirmed" || !r.cardActive("rae-p") {
		t.Fatalf("signed submit of a draft KIFF keeps: %d %v", code, out)
	}
	got, _ := r.drafts.Get(context.Background(), "t1", out["id"].(string))
	want, _ := json.Marshal([]any{plain})
	var a, b any
	_ = json.Unmarshal(got.Cards, &a)
	_ = json.Unmarshal(want, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("stored %s, signed %s", got.Cards, want)
	}
}

// Invariant: a browser pay's Card, its pay and the checkout's describe, held or refused, gets KIFF's ceiling as every other Card KIFF's rules cover does: a draft of it is given the ceiling, and a signed or issued one carrying it agrees with KIFF's rules
// Category: authority
// Attack: with KIFF's rules on, a pay's Card loses its only total, so every new browser-pay Card is refused, or is stored bounding nothing but its purchase rule
// Refused: none of these: the pay's Card gets the ceiling (rule 4), and one carrying it is neither changed nor refused
func TestAPaysCardGetsKIFFsCeiling(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classOf := func(a string) string {
		return map[string]string{"browse_checkout_describe": "read", "browse_pay": "money"}[a]
	}
	rule := &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 500, PerDay: 1500, PerDayCount: 3, Categories: []string{"stationery"}}
	for _, onExceed := range []string{mandate.OnExceedOwner, mandate.OnExceedRefuse} {
		m := mandate.Mandate{ID: "pay", Subject: "agent://a", Domain: "gateway", OnExceed: onExceed, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
			Grants: []mandate.Grant{{Action: "browse_checkout_describe"}, {Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: rule}}}
		raw := json.RawMessage(`{"id":"pay","subject":"agent://a","domain":"gateway","on_exceed":"` + onExceed + `","grants":[{"action":"browse_checkout_describe"},{"action":"browse_pay","opens":[{"class":"money"}],"purchase":{"mode":"within_limits","currency":"EUR","per_purchase":500,"per_day":1500,"per_day_count":3,"categories":["stationery"]}}]}`)
		if !kiffWantsGuard(m, nil, nil, classOf, now) {
			t.Errorf("%s: KIFF's rules give a pay's Card no ceiling", onExceed)
		}
		out, changed := guardsOnAccept([]json.RawMessage{raw}, []mandate.Mandate{m}, nil, classOf, now)
		if !changed || strings.Count(string(out[0]), `"origin":"guard"`) != 1 {
			t.Errorf("%s: an unsigned pay draft: changed %v, %s", onExceed, changed, out[0])
		}
		guarded := m
		guarded.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()}
		if why := guardMismatch(guarded, nil, classOf, now); why != "" {
			t.Errorf("%s: a pay's Card carrying KIFF's ceiling was refused: %s", onExceed, why)
		}
		// A Card that buys refuses past its limits: one set to owner isn't signed.
		err := mandate.Validate(guarded, []domain.ActionSpec{{Name: "browse_checkout_describe"}, {Name: "browse_pay"}})
		if onExceed == mandate.OnExceedRefuse && err != nil {
			t.Errorf("%s: a pay's Card with KIFF's ceiling doesn't validate: %v", onExceed, err)
		}
		if onExceed == mandate.OnExceedOwner && !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: a pay's Card that holds past its limits validated: %v", onExceed, err)
		}
		if why := guardMismatch(m, nil, classOf, now); why == "" {
			t.Errorf("%s: a pay's Card without KIFF's ceiling agreed with its rules", onExceed)
		}
	}
}

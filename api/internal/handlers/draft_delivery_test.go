package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// gatewayDomainSource is the account's one domain, the gateway's, listed by its id and its name.
type gatewayDomainSource struct{ stubDomainSource }

func (s gatewayDomainSource) Load(ctx context.Context, tenantID string) (domain.TenantDomain, error) {
	td, err := s.stubDomainSource.Load(ctx, tenantID)
	td.DomainID, td.Slug = "gateway", "gateway"
	return td, err
}

func (s gatewayDomainSource) List(ctx context.Context, tenantID string) ([]domain.TenantDomain, error) {
	td, err := s.Load(ctx, tenantID)
	return []domain.TenantDomain{td}, err
}

// Invariant: a rule for buying becomes the one Card that buys, delivered where its owner said on their own session
// Category: authority, and a person's address
// Attack: the assistant says where a purchase goes, or reads it; a draft that buys is signed with no address, or with another
// than was read; a figure past which they wanted to be asked is signed as a refusal; a change to the rule makes a second Card
// that buys, or forgets the address they signed
// Refused: from its key deliver_to is dropped and the address is never answered; confirming waits for it, at a version that names
// it; a figure that asks makes every purchase ask; the Card keeps its id and its address
func TestARuleForBuyingIsOneCardDeliveredWhereTheySaid(t *testing.T) {
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: browserPayYAML}}, WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	}), WithMandatesToolTitles(classedTools{
		"browse_pay_vqdf":      tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true},
		"browse_checkout_vqdf": tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
	}))
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	send := func(id auth.Identity, method, path string, body any) (int, map[string]any, string) {
		t.Helper()
		rr := do(t, r.mux, id, method, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out, rr.Body.String()
	}
	const street = "14 Rue des Lilas"
	home := map[string]any{"name": "Ana Roy", "line1": street, "postal_code": "69003", "city": "Lyon", "country": "FR"}
	limit := func(of string, most int, window, past string) map[string]any {
		l := map[string]any{"of": of, "most": most, "window": window, "past": past}
		if of != "count" {
			l["currency"] = "EUR"
		}
		return l
	}
	draft := func(each string, limits ...any) map[string]any {
		return map[string]any{"agent_id": "shop", "label": "Shop", "suggested": []any{}, "deliver_to": home,
			"actions": []any{map[string]any{"tool": "buy", "action": "browse_pay_vqdf"}, map[string]any{"tool": "look", "action": "browse_checkout_vqdf"}},
			"rules": []any{map[string]any{"tool": "look", "each_call": "runs"}, map[string]any{"tool": "buy", "each_call": each, "limits": limits,
				"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}}}}
	}
	alone := []any{limit("sum(total)", 3000, "each", "refused"), limit("sum(total)", 9000, "calendar_day", "refused"), limit("count", 3, "calendar_day", "refused")}
	buying := func(v map[string]any) map[string]any {
		t.Helper()
		for _, h := range jsonObjects(v["holds"]) {
			if h["action"] == "browse_pay_vqdf" {
				return h
			}
		}
		t.Fatalf("nothing held for the tool that pays: %v", v["holds"])
		return nil
	}

	code, d, raw := send(coach, http.MethodPost, "/v1/me/agent-drafts", draft("runs", alone...))
	if code != http.StatusCreated || mustJSON(t, d["missing"]) != `["suggested","deliver_to"]` || strings.Contains(raw, street) {
		t.Fatalf("the assistant's own address was taken: %d %s", code, raw)
	}
	path := "/v1/me/agent-drafts/" + fmtAny(d["id"])
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusConflict {
		t.Errorf("confirmed with no address: %d", rr.Code)
	}
	marks := []any{map[string]any{"tool": "buy", "limit": 2}}
	complete := func(to any) map[string]any {
		b := map[string]any{"version": d["version"], "suggested": marks}
		if to != nil {
			b["deliver_to"] = to
		}
		return b
	}
	if code, _, _ := send(coach, http.MethodPost, path+"/complete", complete(home)); code != http.StatusForbidden {
		t.Errorf("the assistant completes it: %d", code)
	}
	for name, bad := range map[string]any{"none": nil, "no city": map[string]any{"line1": street, "postal_code": "69003", "country": "FR"},
		"a hidden mark": map[string]any{"line1": street + "\u202e", "postal_code": "69003", "city": "Lyon", "country": "FR"}} {
		if code, _, raw := send(admin(), http.MethodPost, path+"/complete", complete(bad)); code != http.StatusBadRequest {
			t.Errorf("an address with %s: %d %s", name, code, raw)
		}
	}
	code, done, raw := send(admin(), http.MethodPost, path+"/complete", complete(home))
	if code != http.StatusOK || done["version"] == d["version"] || done["missing"] != nil {
		t.Fatalf("completed: %d %s", code, raw)
	}
	drawn := mustJSON(t, done["category_lines"])
	for _, want := range []string{"Money: asks you first", "Buys: asks you each time", "Ana Roy, " + street, "Coach's suggestion: 3 purchases a day", "up to €30 a purchase"} {
		if !strings.Contains(drawn, want) {
			t.Errorf("%q isn't on the lines they sign: %s", want, drawn)
		}
	}
	if strings.Contains(drawn, "without asking") {
		t.Errorf("a purchase is paid only once it's approved, and a line says it buys without asking: %s", drawn)
	}
	h := buying(done)
	if h["each_call"] != "asks" || mustJSON(t, h["deliver_to"]) != mustJSON(t, home) || count(h["limits"]) != 3 || h["purchase"] == nil {
		t.Errorf("what the Card that buys holds: %s", mustJSON(t, h))
	}
	// The draft's own agent may read it, and so may a voice call with it; neither reads the address there.
	call := admin()
	call.SessionPurpose, call.SessionAgent = auth.SessionPurposeVoice, "shop"
	for who, id := range map[string]auth.Identity{"the agent's own key": agentKey("shop", ""), "a voice call with it": call} {
		if code, _, raw := send(id, http.MethodGet, path, nil); code != http.StatusOK || !strings.Contains(raw, "delivers only to: "+savedAddress) || strings.Contains(raw, street) || strings.Contains(raw, "69003") {
			t.Errorf("%s reads the draft: %d %s", who, code, raw)
		}
	}
	for _, at := range []string{path, "/v1/me/agent-drafts"} {
		if code, _, raw := send(admin(), http.MethodGet, at, nil); code != http.StatusOK || !strings.Contains(raw, street) {
			t.Errorf("its owner reads %s: %d %s", at, code, raw)
		}
	}
	if code, _, raw := send(call, http.MethodGet, "/v1/me/agent-drafts", nil); code != http.StatusOK || !strings.Contains(raw, savedAddress) || strings.Contains(raw, street) {
		t.Errorf("a voice call lists the drafts that wait: %d %s", code, raw)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusConflict {
		t.Errorf("the version with no address: %d", rr.Code)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": done["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", rr.Code, rr.Body.String())
	}
	bought := func() mandate.Mandate {
		t.Helper()
		var out []mandate.Mandate
		ms, _ := r.store.List(context.Background(), "t1")
		for _, m := range ms {
			if m.Active(r.now) && slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil }) {
				out = append(out, m)
			}
		}
		if len(out) != 1 {
			t.Fatalf("%d Cards buy, want one", len(out))
		}
		return out[0]
	}
	first := bought()
	if p := first.Grants[0].Purchase; p.Mode != mandate.PurchaseAskEachTime || p.PerPurchase != 3000 || p.PerDay != 9000 || p.PerDayCount != 3 || p.DeliverTo == nil || p.DeliverTo.Line1 != street {
		t.Errorf("the Card in force: %+v", p)
	}
	if code, _, raw := send(call, http.MethodGet, "/v1/me/mandates", nil); code != http.StatusOK || strings.Contains(raw, street) || !strings.Contains(raw, savedAddress) {
		t.Errorf("a voice call reads the Card in force: %d %s", code, raw)
	}
	code, _, raw = send(coach, http.MethodGet, "/v1/me/card?agent=shop", nil)
	if code != http.StatusOK || strings.Contains(raw, street) || !strings.Contains(raw, savedAddress) || !strings.Contains(raw, "up to €30 a purchase") {
		t.Errorf("the assistant reads another agent's Card: %d %s", code, raw)
	}
	if _, _, raw := send(agentKey("shop", ""), http.MethodGet, "/v1/me/card", nil); !strings.Contains(raw, street) {
		t.Errorf("the agent that fills in the shop's form can't read where to: %s", raw)
	}

	// "Up to €30 by yourself, and above that ask me": every purchase asks, none is refused at €30, and the address stays signed.
	code, asks, raw := send(coach, http.MethodPost, "/v1/me/agent-drafts/preview", draft("runs", limit("sum(total)", 3000, "each", "asks")))
	if code != http.StatusOK || strings.Contains(raw, street) || mustJSON(t, asks["missing"]) != `["suggested"]` {
		t.Fatalf("a figure that asks: %d %s", code, raw)
	}
	if h := buying(asks); h["each_call"] != "asks" || count(h["limits"]) != 0 {
		t.Errorf("a figure that asks is held as %s", mustJSON(t, h))
	}
	// The three that refused go with it, and the card says so of each; no line says that they hold still.
	still := slices.DeleteFunc(jsonObjects(asks["category_lines"]), func(l map[string]any) bool { return l["category"] == goneCategory })
	if n := count(asks["category_lines"]) - len(still); n != 3 {
		t.Errorf("%d limits are said to go, want 3: %s", n, mustJSON(t, asks["category_lines"]))
	}
	if l := mustJSON(t, still); strings.Contains(l, "€30") || strings.Contains(l, "over a limit") {
		t.Errorf("a figure that asks reads as a refusal: %s", mustJSON(t, asks["category_lines"]))
	}
	code, d, raw = send(coach, http.MethodPost, "/v1/me/agent-drafts", draft("runs", limit("sum(total)", 3000, "each", "asks")))
	if code != http.StatusCreated {
		t.Fatalf("a figure that asks, submitted: %d %s", code, raw)
	}
	path = "/v1/me/agent-drafts/" + fmtAny(d["id"])
	marks = []any{map[string]any{"tool": "buy", "limit": 0}}
	if code, out, _ := send(admin(), http.MethodPost, path+"/complete", complete(nil)); code != http.StatusUnprocessableEntity || out["error"] != "suggested_not_held" {
		t.Errorf("a figure on no Card, marked: %d %v", code, out)
	}
	marks = []any{}
	code, done, raw = send(admin(), http.MethodPost, path+"/complete", complete(nil))
	if code != http.StatusOK || !strings.Contains(raw, street) {
		t.Fatalf("completed with the address in force: %d %s", code, raw)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": done["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", rr.Code, rr.Body.String())
	}
	if now := bought(); now.ID != first.ID || now.Grants[0].Purchase.Mode != mandate.PurchaseAskEachTime || now.Grants[0].Purchase.PerPurchase != 0 || now.Grants[0].Purchase.DeliverTo.Line1 != street {
		t.Errorf("changed: %s %+v, was %s", now.ID, now.Grants[0].Purchase, first.ID)
	}

	// They move: the assistant says that they said where, and never where. The address in force stands until their yes.
	same := []any{limit("sum(total)", 3000, "each", "asks")}
	if code, out, _ := send(coach, http.MethodPost, "/v1/me/agent-drafts/preview", draft("runs", same...)); code != http.StatusConflict || out["error"] != "nothing_to_sign" {
		t.Errorf("the address alone, from the assistant's key: %d %v", code, out)
	}
	moved := draft("runs", same...)
	moved["delivers"] = true
	moved["deliver_to"] = map[string]any{"name": "Ana Roy", "line1": "9 Elsewhere", "postal_code": "75001", "city": "Paris", "country": "FR"}
	code, d, raw = send(coach, http.MethodPost, "/v1/me/agent-drafts", moved)
	if code != http.StatusCreated || mustJSON(t, d["missing"]) != `["suggested","deliver_to"]` || strings.Contains(raw, "Elsewhere") || strings.Contains(raw, street) {
		t.Fatalf("they said another address: %d %s", code, raw)
	}
	path = "/v1/me/agent-drafts/" + fmtAny(d["id"])
	if code, _, raw := send(admin(), http.MethodPost, path+"/complete", complete(nil)); code != http.StatusBadRequest {
		t.Errorf("completed with no address: %d %s", code, raw)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusConflict {
		t.Errorf("confirmed with no address: %d", rr.Code)
	}
	if code, out, _ := send(admin(), http.MethodPost, path+"/complete", complete(home)); code != http.StatusConflict || out["error"] != "nothing_to_sign" {
		t.Errorf("the address signed already, said again: %d %v", code, out)
	}
	there := map[string]any{"name": "Ana Roy", "line1": "1 Rue de Test", "postal_code": "75001", "city": "Paris", "country": "FR"}
	code, done, raw = send(admin(), http.MethodPost, path+"/complete", complete(there))
	if code != http.StatusOK || !strings.Contains(raw, "1 Rue de Test") {
		t.Fatalf("their new address: %d %s", code, raw)
	}
	if now := bought(); now.Grants[0].Purchase.DeliverTo.Line1 != street {
		t.Errorf("moved before the yes: %+v", now.Grants[0].Purchase.DeliverTo)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": done["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", rr.Code, rr.Body.String())
	}
	if now := bought(); now.ID != first.ID || now.Grants[0].Purchase.DeliverTo.Line1 != "1 Rue de Test" || now.Grants[0].Purchase.Mode != mandate.PurchaseAskEachTime {
		t.Errorf("moved: %s %+v", now.ID, now.Grants[0].Purchase)
	}
	// So is a tool they no longer give it, whose Card ends with this one yes: that isn't nothing.
	fewer := draft("runs", same...)
	fewer["delivers"] = true
	fewer["actions"], fewer["rules"] = fewer["actions"].([]any)[:1], fewer["rules"].([]any)[1:]
	if code, d, raw = send(coach, http.MethodPost, "/v1/me/agent-drafts", fewer); code != http.StatusCreated || count(d["retires"]) != 1 {
		t.Fatalf("a tool taken away, and the address: %d %s", code, raw)
	}
	if code, _, raw := send(admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", complete(there)); code != http.StatusOK {
		t.Errorf("a tool taken away, delivered where it was: %d %s", code, raw)
	}
	// Another change beside the address signed already is still signed.
	both := draft("asks", limit("sum(total)", 2000, "each", "refused"))
	both["delivers"] = true
	if code, d, raw = send(coach, http.MethodPost, "/v1/me/agent-drafts", both); code != http.StatusCreated {
		t.Fatalf("a figure and the address: %d %s", code, raw)
	}
	if code, _, raw := send(admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", complete(there)); code != http.StatusOK || !strings.Contains(raw, "€20") {
		t.Errorf("a new figure, delivered where it was: %d %s", code, raw)
	}

	// On their own session, with suggested, the address goes too, and it isn't sent where nothing buys.
	body := draft("asks")
	body["agent_id"] = "other"
	delete(body, "deliver_to")
	if code, out, _ := send(admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body); code != http.StatusBadRequest || out["error"] != "deliver_to_missing" {
		t.Errorf("suggested with no address: %d %v", code, out)
	}
	body["rules"], body["actions"], body["deliver_to"] = body["rules"].([]any)[:1], body["actions"].([]any)[1:], home
	if code, out, _ := send(admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body); code != http.StatusBadRequest || out["error"] != "deliver_to_unread" {
		t.Errorf("an address where nothing buys: %d %v", code, out)
	}
	body["delivers"] = true
	if code, out, _ := send(coach, http.MethodPost, "/v1/me/agent-drafts/preview", body); code != http.StatusBadRequest || out["error"] != "deliver_to_unread" {
		t.Errorf("said where, where nothing buys: %d %v", code, out)
	}
	delete(body, "delivers")
	code, d, raw = send(coach, http.MethodPost, "/v1/me/agent-drafts", body)
	if code != http.StatusCreated || mustJSON(t, d["missing"]) != `["suggested"]` {
		t.Fatalf("a draft that buys nothing: %d %s", code, raw)
	}
	if code, out, _ := send(admin(), http.MethodPost, "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", complete(home)); code != http.StatusBadRequest || out["error"] != errNothingDelivered {
		t.Errorf("an address said of a draft that buys nothing: %d %v", code, out)
	}
}

// Invariant: who a person's orders are in the name of, and what their invoices say, are read by them and by the agent that fills in the shop's form
// Category: a person's data
// Attack: the assistant that set the Card up, or a model on a voice call, reads a name, an email, a phone or a company's address
// from the Card in force; or from a draft, when the Cards beside it can't be read
// Refused: each reads "the details you saved", on the lines and in the data; and a draft is answered with no line then
func TestABuyersDetailsAreReadByTheirAgentAlone(t *testing.T) {
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: browserPayYAML}}, WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	}))
	var card map[string]any
	if err := json.Unmarshal([]byte(`{"id":"shop-buys","subject":"shop","domain":"gateway","grants":[{"action":"browse_pay_vqdf","opens":[{"class":"money"}],
		"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"categories":["stationery_stores_office_and_school_supply_stores"],
		"deliver_to":{"name":"Ana Roy","line1":"14 Rue des Lilas","postal_code":"69003","city":"Lyon","country":"FR"},
		"deliver_also":[{"line1":"9 Quai Nord","postal_code":"75001","city":"Paris","country":"FR"}],
		"buyer":{"name":"Ana Roy","email":"ana@example.test","phone":"+33612345678"},
		"invoice":{"name":"Roy SARL","address":{"line1":"3 Place Carnot","postal_code":"69002","city":"Lyon","country":"FR"},"vat_number":"FR12345678901"}}}],
		"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`), &card); err != nil {
		t.Fatal(err)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card); rr.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", rr.Code, rr.Body.String())
	}
	theirs := []string{"Ana Roy", "14 Rue des Lilas", "9 Quai Nord", "ana@example.test", "33612345678", "Roy SARL", "3 Place Carnot", "FR12345678901"}
	coach, call := agentKey(auth.SetupAgentID, ""), admin()
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	call.SessionPurpose, call.SessionAgent = auth.SessionPurposeVoice, "shop"
	for who, c := range map[string]struct {
		id    auth.Identity
		path  string
		whole bool
	}{
		"the assistant":       {coach, "/v1/me/card?agent=shop", false},
		"a voice call":        {call, "/v1/me/mandates", false},
		"its owner":           {admin(), "/v1/me/mandates", true},
		"the agent that buys": {agentKey("shop", ""), "/v1/me/card", true},
	} {
		rr := do(t, r.mux, c.id, http.MethodGet, c.path, nil)
		raw := rr.Body.String()
		if rr.Code != http.StatusOK || !strings.Contains(raw, "up to €5 a purchase") {
			t.Fatalf("%s reads the Card: %d %s", who, rr.Code, raw)
		}
		for _, x := range theirs {
			if strings.Contains(raw, x) != c.whole {
				t.Errorf("%s: %q read is %v, want %v: %s", who, x, !c.whole, c.whole, raw)
			}
		}
		if !c.whole && (strings.Count(raw, savedDetails) < 2 || !strings.Contains(raw, savedAddress)) {
			t.Errorf("%s isn't told that they're saved: %s", who, raw)
		}
	}
}

// unreadStore answers no Card: its database is away.
type unreadStore struct{ mandate.Store }

func (unreadStore) List(context.Context, string) ([]mandate.Mandate, error) {
	return nil, errors.New("away")
}

func TestADraftIsAnsweredWithNoLineWhenTheCardsBesideItArentRead(t *testing.T) {
	h := &MandatesHandler{store: unreadStore{}}
	v := map[string]any{"id": "drf_1", "status": "draft", "version": "v", "category_lines": []any{map[string]any{"words": "delivers only to: 14 Rue des Lilas"}}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	as := func(id auth.Identity) string {
		return mustJSON(t, h.asReadBy(r.WithContext(auth.WithIdentity(r.Context(), id)), "t1", v))
	}
	if got := as(agentKey("shop", "")); strings.Contains(got, "Lilas") || !strings.Contains(got, "drf_1") {
		t.Errorf("an agent's key, with the Cards unread: %s", got)
	}
	if got := as(admin()); !strings.Contains(got, "Lilas") {
		t.Errorf("its owner: %s", got)
	}
}

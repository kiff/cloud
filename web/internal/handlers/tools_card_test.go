package handlers_test

import (
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/gatewayclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// cardAPI stubs the API calls a tool Card makes.
type cardAPI struct {
	mu     sync.Mutex
	issued []map[string]any
	cards  []map[string]any
	reject string
	// rejectStatus is the refusal's status, 400 when unset.
	rejectStatus int
	// rejectCode is the refusal's code, none when unset.
	rejectCode string
	// domain serves one domain, refunds, so the Card form renders.
	domain bool
	// enforce answers a change as KIFF does: 412 card_revised unless its
	// expected_revision is the Card's revision now (0 for a new Card).
	enforce bool
	// unserved names Cards served as a KIFF from before changeable serves
	// them: without changeable (or revision).
	unserved map[string]bool
}

func (a *cardAPI) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/me/agents":
		writeJSONForTest(w, http.StatusOK, map[string]any{"agents": []any{
			map[string]any{"id": "refund-agent", "recorded": true},
			map[string]any{"id": "old-agent", "recorded": true, "archived_at": time.Now().Add(-time.Hour)},
		}})
	case r.URL.Path == "/v1/me/mandates" && r.Method == http.MethodGet:
		served := kiffServesJSON(time.Now(), a.cards...)
		for _, m := range served {
			if id, _ := m["id"].(string); a.unserved[id] {
				delete(m, "changeable")
				delete(m, "revision")
			}
		}
		writeJSONForTest(w, http.StatusOK, map[string]any{"mandates": served})
	case r.URL.Path == "/v1/me/mandates" && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if a.reject != "" {
			status := a.rejectStatus
			if status == 0 {
				status = http.StatusBadRequest
			}
			refused := map[string]any{"error": a.reject}
			if a.rejectCode != "" {
				refused["code"] = a.rejectCode
			}
			writeJSONForTest(w, status, refused)
			return
		}
		if a.enforce {
			var now float64
			for _, m := range a.cards {
				if m["id"] == body["id"] {
					now = toFloat(m["revision"])
				}
			}
			if got, _ := body["expected_revision"].(float64); got != now {
				writeJSONForTest(w, http.StatusPreconditionFailed, map[string]any{"error": "mandate: the card moved on", "code": "card_revised"})
				return
			}
		}
		a.issued = append(a.issued, body)
		writeJSONForTest(w, http.StatusCreated, map[string]any{"id": body["id"], "subject": body["subject"], "domain": body["domain"]})
	case a.domain && r.URL.Path == "/v1/me/domains":
		writeJSONForTest(w, http.StatusOK, map[string]any{"domains": []any{map[string]any{"name": "refunds", "status": "active"}}})
	case a.domain && r.URL.Path == "/v1/me/domains/refunds":
		writeJSONForTest(w, http.StatusOK, map[string]any{"name": "refunds", "status": "active",
			"actions": []any{map[string]any{"name": "ISSUE_REFUND"}}})
	default:
		writeJSONForTest(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func toolCardRig(t *testing.T, api *cardAPI) (http.Handler, *http.Cookie) {
	t.Helper()
	apiSrv := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(apiSrv.Close)
	gwSrv := httptest.NewServer(http.HandlerFunc((&toolsGateway{}).serve))
	t.Cleanup(gwSrv.Close)
	client, err := apiclient.NewSessionAwareWithTransport(apiSrv.URL, 0, apiSrv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	gw, err := gatewayclient.New(gwSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	dash := handlers.NewDashboardHandler(client, mgr, handlers.StaticBearerSource(), nil)
	dash.SetGateway(gw)
	mux := http.NewServeMux()
	dash.Register(mux)
	issue := httptest.NewRecorder()
	if err := mgr.Issue(issue, session.Session{Subject: "alice", Bearer: "b", Email: "a@example.com", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return handlers.RequireSession(mgr)(mux), issue.Result().Cookies()[0]
}

// the cards-for-any-agent design: the form speaks in the tool's
// terms and shows no domain or contract.
func TestToolCard_FormInTheToolsTerms(t *testing.T) {
	t.Parallel()
	h, c := toolCardRig(t, &cardAPI{})
	body := send(h, c, http.MethodGet, "/tools/issue_refund/card?agent=refund-agent").Body.String()
	for _, want := range []string{`Which agent may use <span class="wk-mono">issue_refund</span>?`, `Total <span class="wk-unit">amount_eur</span>`,
		`name="agent_choice" value="refund-agent" checked`, `value="10m" checked`, "Hold it for an approver"} {
		if !strings.Contains(body, want) {
			t.Errorf("form missing %q", want)
		}
	}
	for _, hidden := range []string{"old-agent", "gateway", "domain", "contract"} {
		if strings.Contains(strings.ToLower(pageMain(body)), hidden) {
			t.Errorf("form shows %q", hidden)
		}
	}
	if rec := send(h, c, http.MethodGet, "/tools/nope/card"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown tool = %d", rec.Code)
	}
}

// pageMain is the page's own content, without the shared chrome.
func pageMain(body string) string {
	if i := strings.Index(body, `<main class="wk-main">`); i >= 0 {
		if j := strings.Index(body[i:], "</main>"); j >= 0 {
			return body[i : i+j]
		}
	}
	if i := strings.Index(body, `<section class="dash`); i >= 0 {
		return body[i:]
	}
	return body
}

// The Card is issued on the gateway domain behind the scenes, with the
// tool as its action and its amount argument as the quantity.
func TestToolCard_IssuesOnTheGatewayDomain(t *testing.T) {
	t.Parallel()
	api := &cardAPI{}
	h, c := toolCardRig(t, api)
	form := url.Values{"agent": {"refund-agent"}, "per_call": {"500"}, "total": {"2,000"}, "calls": {"20"},
		"window": {"calendar_day"}, "on_exceed": {"owner"}, "hold": {"24h"}}
	rec := postForm(h, c, "/tools/issue_refund/card", form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/cards/refund-agent-issue-refund" {
		t.Fatalf("issue = %d → %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	got, _ := json.Marshal(api.issued[0])
	want := `{"aggregates":[{"limit":2000,"quantity":"sum(amount_eur)","window":"calendar_day"},{"limit":20,"quantity":"count","window":"calendar_day"}],` +
		`"domain":"gateway","expected_revision":0,"grants":[{"action":"issue_refund","entity_states":null,"per_action_max":[{"max":500,"quantity":"sum(amount_eur)"}]}],` +
		`"hold_expiry":"24h","id":"refund-agent-issue-refund","on_exceed":"owner","subject":"refund-agent"}`
	if string(got) != want {
		t.Fatalf("issued\n%s\nwant\n%s", got, want)
	}

	// Refuse: no hold expiry is sent.
	form.Set("on_exceed", "refuse")
	postForm(h, c, "/tools/issue_refund/card", form)
	if _, ok := api.issued[1]["hold_expiry"]; ok || api.issued[1]["on_exceed"] != "refuse" {
		t.Errorf("refuse card = %v", api.issued[1])
	}
}

func TestToolCard_ExplicitMeasuresRoundTrip(t *testing.T) {
	t.Parallel()
	api := &cardAPI{}
	h, c := toolCardRig(t, api)
	form := url.Values{"agent": {"refund-agent"}, "total": {"2000"}, "calls": {"20"}, "window": {"calendar_day"}, "on_exceed": {"owner"}, "hold": {"10m"}, "amount_measure": {"attempts"}, "count_measure": {"effects"}}
	response := postForm(h, c, "/tools/issue_refund/card", form)
	if response.Code != http.StatusSeeOther || len(api.issued) != 1 {
		t.Fatalf("override: %d %s", response.Code, response.Body.String())
	}
	aggregates := api.issued[0]["aggregates"].([]any)
	if aggregates[0].(map[string]any)["measure"] != "attempts" || aggregates[1].(map[string]any)["measure"] != "effects" {
		t.Fatal("measures changed", aggregates)
	}
	api.mu.Lock()
	api.cards = []map[string]any{api.issued[0]}
	api.mu.Unlock()
	body := send(h, c, http.MethodGet, "/tools/issue_refund/card?agent=refund-agent").Body.String()
	if !strings.Contains(body, `value="attempts" selected`) || !strings.Contains(body, `value="effects" selected`) {
		t.Fatal("edit lost overrides", body)
	}
}

func TestToolCard_RefusesWhatBindsNothing(t *testing.T) {
	t.Parallel()
	api := &cardAPI{}
	h, c := toolCardRig(t, api)
	base := url.Values{"agent": {"refund-agent"}, "window": {"calendar_day"}, "on_exceed": {"owner"}, "hold": {"10m"}}
	for name, c2 := range map[string]struct {
		set  map[string]string
		want string
	}{
		"no total":      {map[string]string{"per_call": "500"}, "A Card with no total limits nothing over time."},
		"no agent":      {map[string]string{"agent": "", "calls": "5"}, "Choose the agent"},
		"bad number":    {map[string]string{"calls": "-3"}, "has to be a whole number above zero"},
		"bad window":    {map[string]string{"calls": "5", "window": "forever"}, "Choose the period"},
		"bad hold":      {map[string]string{"calls": "5", "hold": "3s"}, "how long a held call waits"},
		"hold too long": {map[string]string{"calls": "5", "hold": "200h"}, "how long a held call waits"},
		"bad on_exceed": {map[string]string{"calls": "5", "on_exceed": "maybe"}, "outside the Card"},
	} {
		form := url.Values{}
		for k, v := range base {
			form[k] = v
		}
		for k, v := range c2.set {
			form.Set(k, v)
		}
		rec := postForm(h, c, "/tools/issue_refund/card", form)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c2.want) {
			t.Errorf("%s: %d, want %q", name, rec.Code, c2.want)
		}
	}
	if len(api.issued) != 0 {
		t.Fatalf("issued %v", api.issued)
	}
	api.reject = "action \"issue_refund\" is not declared in this domain"
	rec := postForm(h, c, "/tools/issue_refund/card", url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "The Card was not issued: action") {
		t.Fatalf("api refusal: %d", rec.Code)
	}
}

// One Card per agent and tool: issuing again changes it while in force;
// a revoked one, or a Card of that name on another domain, is never
// reissued as a tool Card.
func TestToolCard_IDs(t *testing.T) {
	t.Parallel()
	revoked := time.Now().Add(-time.Hour)
	refund := []any{map[string]any{"action": "issue_refund"}}
	api := &cardAPI{cards: []map[string]any{
		{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund, "revoked_at": revoked},
		{"id": "refund-agent-issue-refund-2", "subject": "refund-agent", "domain": "card-refund", "grants": refund},
		{"id": "refund-agent-issue-refund-3", "subject": "refund-agent", "domain": "gateway", "grants": refund},
	}}
	h, c := toolCardRig(t, api)
	form := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}
	rec := followFlashTo(t, h, c, postForm(h, c, "/tools/issue_refund/card", form), "/cards/refund-agent-issue-refund-3")
	if !strings.Contains(rec, "refund-agent has new terms for issue_refund: 5 calls per day.") {
		t.Errorf("flash: %s", rec)
	}
}

// Card names are slugs, so different agents and tools can share one. A
// Card under the name that is another agent's, held by this agent only
// as a second holder, or granting more than this tool is never reissued:
// that would move it, drop its other holders, or drop its other grants.
func TestToolCard_NameCollisionNeverReissuesAnotherCard(t *testing.T) {
	t.Parallel()
	refund := []any{map[string]any{"action": "issue_refund"}}
	api := &cardAPI{cards: []map[string]any{
		{"id": "refund-agent-issue-refund", "subject": "refund_agent", "domain": "gateway", "grants": refund,
			"aggregates": []any{map[string]any{"quantity": "count", "limit": 7, "window": "rolling_1h"}}},
		{"id": "refund-agent-issue-refund-2", "subject": "refund-agent", "domain": "gateway",
			"grants": []any{map[string]any{"action": "issue_refund"}, map[string]any{"action": "quote"}}},
		{"id": "refund-agent-issue-refund-3", "subject": "billing-agent", "subjects": []string{"billing-agent", "refund-agent"},
			"domain": "gateway", "grants": refund},
	}}
	h, c := toolCardRig(t, api)
	form := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}
	rec := followFlashTo(t, h, c, postForm(h, c, "/tools/issue_refund/card", form), "/cards/refund-agent-issue-refund-4")
	if !strings.Contains(rec, "refund-agent can now use issue_refund") {
		t.Errorf("flash: %s", rec)
	}
	if len(api.issued) != 1 || api.issued[0]["id"] != "refund-agent-issue-refund-4" || api.issued[0]["subject"] != "refund-agent" {
		t.Fatalf("issued %v", api.issued)
	}

	// Change limits must not start from another agent's terms either.
	page := send(h, c, http.MethodGet, "/tools/issue_refund/card?agent=refund-agent").Body.String()
	if !strings.Contains(page, `name="calls"`) || strings.Contains(page, `value="7"`) {
		t.Errorf("the form was prefilled from refund_agent's Card")
	}
}

// followFlashTo checks the redirect and returns its flash message.
func followFlashTo(t *testing.T, h http.Handler, c *http.Cookie, rec *httptest.ResponseRecorder, want string) string {
	t.Helper()
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
		t.Fatalf("redirect = %d → %q, want %q", rec.Code, rec.Header().Get("Location"), want)
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == session.FlashCookieName {
			payload, _, _ := strings.Cut(ck.Value, ".")
			b, _ := base64.RawURLEncoding.DecodeString(payload)
			return string(b)
		}
	}
	return ""
}

// A Card issued from the card form without a name is named after its
// agent. Another agent's Card under that name ("refund_agent" and
// "refund-agent" share "limit-refund-agent") is never changed: the new
// Card takes the next free name.
func TestCardForm_UnnamedCardNeverTakesAnotherAgentsCard(t *testing.T) {
	t.Parallel()
	api := &cardAPI{cards: []map[string]any{
		{"id": "limit-refund-agent", "subject": "refund_agent", "domain": "refunds",
			"grants": []any{map[string]any{"action": "ISSUE_REFUND"}}},
	}}
	h, c := toolCardRig(t, api)
	form := url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"},
		"quantity_kind": {"count"}, "limit": {"3"}, "window": {"calendar_day"}}
	rec := postForm(h, c, "/cards", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(api.issued) != 1 || api.issued[0]["id"] != "limit-refund-agent-2" || api.issued[0]["subject"] != "refund-agent" {
		t.Fatalf("issued %v; want a new limit-refund-agent-2 for refund-agent", api.issued)
	}

	// The same agent's own unnamed Card is still changed in place.
	api.cards = append(api.cards, map[string]any{"id": "limit-refund-agent-2", "subject": "refund-agent", "domain": "refunds"})
	api.issued = nil
	postForm(h, c, "/cards", form)
	if len(api.issued) != 1 || api.issued[0]["id"] != "limit-refund-agent-2" {
		t.Fatalf("issued %v; want refund-agent's own limit-refund-agent-2 changed", api.issued)
	}
}

// A tool Card's total can be counted over the Card's whole life. The form
// offers it, the Card is issued with window "lifetime", and the terms read
// "in total", never "per day".
func TestToolCard_LifetimeTotal(t *testing.T) {
	t.Parallel()
	api := &cardAPI{}
	h, c := toolCardRig(t, api)
	page := send(h, c, http.MethodGet, "/tools/issue_refund/card?agent=refund-agent").Body.String()
	if !strings.Contains(page, `value="lifetime"`) || !strings.Contains(page, "Whole life") {
		t.Fatalf("the form does not offer a whole-life total")
	}
	form := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"lifetime"}, "on_exceed": {"refuse"}}
	rec := followFlashTo(t, h, c, postForm(h, c, "/tools/issue_refund/card", form), "/cards/refund-agent-issue-refund")
	if !strings.Contains(rec, "5 calls in total") {
		t.Errorf("flash: %s", rec)
	}
	if len(api.issued) != 1 {
		t.Fatalf("issued %v", api.issued)
	}
	aggs, _ := api.issued[0]["aggregates"].([]any)
	if len(aggs) != 1 || aggs[0].(map[string]any)["window"] != "lifetime" {
		t.Fatalf("aggregates %v", api.issued[0]["aggregates"])
	}
}

// Against a KIFF that doesn't serve changeable, every form that chooses a
// Card's name refuses and issues nothing (else it would read a Card in
// force as not changeable and issue <id>-2 beside it). A list where only
// one Card lacks it refuses too, whichever place that Card has.
func TestCardForms_RefuseWithoutChangeable(t *testing.T) {
	t.Parallel()
	refund := []any{map[string]any{"action": "issue_refund"}}
	toolCard := map[string]any{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund,
		"aggregates": []any{map[string]any{"quantity": "count", "limit": 7, "window": "rolling_1h"}}}
	other := map[string]any{"id": "other-card", "subject": "billing-agent", "domain": "gateway", "grants": refund}
	limitCard := map[string]any{"id": "limit-refund-agent", "subject": "refund-agent", "domain": "refunds",
		"grants": []any{map[string]any{"action": "ISSUE_REFUND"}}}
	toolForm := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}
	cardForm := url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"},
		"quantity_kind": {"count"}, "limit": {"3"}, "window": {"calendar_day"}}
	for _, tc := range []struct {
		name     string
		cards    []map[string]any
		unserved string
		path     string
		form     url.Values
	}{
		{"tool form", []map[string]any{toolCard}, "refund-agent-issue-refund", "/tools/issue_refund/card", toolForm},
		{"tool form, the second Card unserved", []map[string]any{toolCard, other}, "other-card", "/tools/issue_refund/card", toolForm},
		{"tool form, the first Card unserved", []map[string]any{other, toolCard}, "other-card", "/tools/issue_refund/card", toolForm},
		{"unnamed Card form", []map[string]any{limitCard}, "limit-refund-agent", "/cards", cardForm},
		{"unnamed Card form, another Card unserved", []map[string]any{limitCard, other}, "other-card", "/cards", cardForm},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &cardAPI{cards: tc.cards, unserved: map[string]bool{tc.unserved: true}}
			h, c := toolCardRig(t, api)
			rec := postForm(h, c, tc.path, tc.form)
			if len(api.issued) != 0 {
				t.Fatalf("issued %v against a KIFF that doesn't serve changeable", api.issued)
			}
			if rec.Code == http.StatusSeeOther {
				t.Fatalf("the form went through: %d → %s", rec.Code, rec.Header().Get("Location"))
			}
			if !strings.Contains(rec.Body.String(), "could not be chosen safely") {
				t.Fatalf("no refusal line; status %d", rec.Code)
			}
		})
	}
	// The same lists with changeable served issue as before.
	api := &cardAPI{cards: []map[string]any{toolCard, other}}
	h, c := toolCardRig(t, api)
	postForm(h, c, "/tools/issue_refund/card", toolForm)
	if len(api.issued) != 1 || api.issued[0]["id"] != "refund-agent-issue-refund" {
		t.Fatalf("with changeable served: issued %v", api.issued)
	}
}

// Each Card form sends the revision its page read as expected_revision
// (its posted "seen"): the Card's revision when it changes that Card, 0
// for a Card the page never saw.
func TestCardForms_SendTheRevisionRead(t *testing.T) {
	t.Parallel()
	refund := []any{map[string]any{"action": "issue_refund"}}
	toolCard := map[string]any{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund, "revision": 4}
	taken := map[string]any{"id": "refund-agent-issue-refund", "subject": "billing-agent", "domain": "gateway", "grants": refund, "revision": 9}
	limitCard := map[string]any{"id": "limit-refund-agent", "subject": "refund-agent", "domain": "refunds",
		"grants": []any{map[string]any{"action": "ISSUE_REFUND"}}, "revision": 2}
	toolForm := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}
	cardForm := url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"},
		"quantity_kind": {"count"}, "limit": {"3"}, "window": {"calendar_day"}}
	for _, tc := range []struct {
		name   string
		cards  []map[string]any
		path   string
		form   url.Values
		id     string
		wantRv float64
	}{
		{"tool form, its own Card", []map[string]any{toolCard}, "/tools/issue_refund/card", toolForm, "refund-agent-issue-refund", 4},
		{"tool form, the name taken", []map[string]any{taken}, "/tools/issue_refund/card", toolForm, "refund-agent-issue-refund-2", 0},
		{"unnamed Card form, its own Card", []map[string]any{limitCard}, "/cards", cardForm, "limit-refund-agent", 2},
		{"unnamed Card form, a new Card", nil, "/cards", cardForm, "limit-refund-agent", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &cardAPI{cards: tc.cards}
			h, c := toolCardRig(t, api)
			form := url.Values{"seen": {seenOf(tc.cards)}}
			for k, v := range tc.form {
				form[k] = v
			}
			postForm(h, c, tc.path, form)
			if len(api.issued) != 1 || api.issued[0]["id"] != tc.id {
				t.Fatalf("issued %v, want %s", api.issued, tc.id)
			}
			if rv, ok := api.issued[0]["expected_revision"].(float64); !ok || rv != tc.wantRv {
				t.Fatalf("expected_revision = %v, want %v", api.issued[0]["expected_revision"], tc.wantRv)
			}
		})
	}
}

// KIFF's 412 for a Card that moved on reaches the form as its plain
// sentence, and nothing is issued.
func TestCardForms_ShowTheRevisionRefusal(t *testing.T) {
	t.Parallel()
	toolForm := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}
	for code, says := range map[string]string{
		"card_revised":        "changed since this page opened",
		"card_not_changeable": "can no longer be changed",
	} {
		api := &cardAPI{reject: "mandate: precondition", rejectStatus: http.StatusPreconditionFailed, rejectCode: code}
		h, c := toolCardRig(t, api)
		rec := postForm(h, c, "/tools/issue_refund/card", toolForm)
		if len(api.issued) != 0 || rec.Code == http.StatusSeeOther {
			t.Fatalf("%s: issued %v, status %d", code, api.issued, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), says) {
			t.Errorf("%s: the page doesn't say %q", code, says)
		}
	}
}

// A Card KIFF serves as not changeable (here ended, and archived) is
// offered no change by its sheets: the "Only for" and holder sheets refuse
// it when they open, and the "Only for" post before any call, rather than send a change KIFF answers
// with 412.
func TestCardSheets_RefuseACardKIFFWontChange(t *testing.T) {
	t.Parallel()
	past := time.Now().Add(-time.Hour)
	refund := []any{map[string]any{"action": "issue_refund"}}
	for _, card := range []map[string]any{
		{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund, "valid_until": past},
		{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund, "archived_at": past},
	} {
		api := &cardAPI{cards: []map[string]any{card}}
		h, c := toolCardRig(t, api)
		rec := postForm(h, c, "/cards/refund-agent-issue-refund/only-for", url.Values{"scope": {"any"}})
		if len(api.issued) != 0 {
			t.Fatalf("only-for issued %v on a Card KIFF won't change", api.issued)
		}
		if said := flashSet(rec) + rec.Body.String(); !strings.Contains(said, "can no longer be changed") {
			t.Fatalf("only-for: %d → %s, says %q", rec.Code, rec.Header().Get("Location"), said)
		}
		// The sheets themselves: each opens on the Card with its refusal.
		for _, sheet := range []string{"only-for", "holder"} {
			rec := send(h, c, http.MethodGet, "/cards/refund-agent-issue-refund/"+sheet)
			if rec.Code != http.StatusSeeOther || !strings.Contains(flashSet(rec), "can no longer be changed") {
				t.Fatalf("the %s sheet on %v: %d, flash %q", sheet, card, rec.Code, flashSet(rec))
			}
		}
	}
}

// flashSet is the flash a redirect sets, or "".
func flashSet(rec *httptest.ResponseRecorder) string {
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == session.FlashCookieName {
			payload, _, _ := strings.Cut(ck.Value, ".")
			b, _ := base64.RawURLEncoding.DecodeString(payload)
			return string(b)
		}
	}
	return ""
}

// toFloat is a fixture's number as JSON decodes it.
func toFloat(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	}
	return 0
}

// seenOf is the "seen" a form's page posts for these Cards, as
// pages.CardsSeen writes it.
func seenOf(cards []map[string]any) string {
	v := url.Values{}
	for _, m := range cards {
		v.Set(m["id"].(string), strconv.FormatInt(int64(toFloat(m["revision"])), 10))
	}
	return v.Encode()
}

// hiddenValue is a page's hidden input's value by name, unescaped.
func hiddenValue(t *testing.T, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("the page posts no %s", name)
	}
	return html.UnescapeString(m[1])
}

// A form changes a Card from the terms its page showed. Opened, then the
// Card changed elsewhere, its submit gets KIFF's 412 as a sentence and
// nothing is issued; opened again, it goes through. KIFF here checks
// expected_revision as it does.
func TestCardForms_ChangeFromThePageTheyShowed(t *testing.T) {
	t.Parallel()
	refund := []any{map[string]any{"action": "issue_refund"}}
	toolForm := url.Values{"agent": {"refund-agent"}, "calls": {"5"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}

	t.Run("tool form", func(t *testing.T) {
		api := &cardAPI{enforce: true, cards: []map[string]any{
			{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "grants": refund, "revision": 4}}}
		h, c := toolCardRig(t, api)
		open := func() url.Values {
			f := url.Values{"seen": {hiddenValue(t, send(h, c, http.MethodGet, "/tools/issue_refund/card?agent=refund-agent").Body.String(), "seen")}}
			for k, v := range toolForm {
				f[k] = v
			}
			return f
		}
		stale := open()
		api.cards[0]["revision"] = 5 // changed elsewhere after the page opened
		rec := postForm(h, c, "/tools/issue_refund/card", stale)
		if len(api.issued) != 0 || !strings.Contains(rec.Body.String(), "changed since this page opened") {
			t.Fatalf("a stale form: issued %v, status %d", api.issued, rec.Code)
		}
		postForm(h, c, "/tools/issue_refund/card", open())
		if len(api.issued) != 1 || toFloat(api.issued[0]["expected_revision"]) != 5 {
			t.Fatalf("reopened: issued %v", api.issued)
		}
	})

	t.Run("unnamed Card form", func(t *testing.T) {
		card := map[string]any{"id": "limit-refund-agent", "subject": "refund-agent", "domain": "refunds",
			"grants": []any{map[string]any{"action": "ISSUE_REFUND"}}, "revision": 2}
		api := &cardAPI{enforce: true, cards: []map[string]any{card}}
		h, c := toolCardRig(t, api)
		form := url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"},
			"quantity_kind": {"count"}, "limit": {"3"}, "window": {"calendar_day"}, "seen": {seenOf(api.cards)}}
		card["revision"] = 3
		rec := postForm(h, c, "/cards", form)
		if len(api.issued) != 0 || !strings.Contains(rec.Body.String(), "changed since this page opened") {
			t.Fatalf("a stale form: issued %v, status %d", api.issued, rec.Code)
		}
		form.Set("seen", seenOf(api.cards))
		postForm(h, c, "/cards", form)
		if len(api.issued) != 1 || toFloat(api.issued[0]["expected_revision"]) != 3 {
			t.Fatalf("reopened: issued %v", api.issued)
		}
	})

	t.Run("Only for sheet", func(t *testing.T) {
		card := map[string]any{"id": "refund-agent-issue-refund", "subject": "refund-agent", "domain": "gateway", "revision": 6,
			"grants":     []any{map[string]any{"action": "issue_refund", "resources": map[string]any{"parameter": "order", "values": []string{"1043"}}}},
			"aggregates": []any{map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}}}
		api := &cardAPI{enforce: true, cards: []map[string]any{card}}
		h, c := toolCardRig(t, api)
		sheet := send(h, c, http.MethodGet, "/cards/refund-agent-issue-refund/only-for").Body.String()
		rev := hiddenValue(t, sheet, "revision")
		if rev != "6" {
			t.Fatalf("the sheet posts revision %q, want 6", rev)
		}
		card["revision"] = 7
		rec := postForm(h, c, "/cards/refund-agent-issue-refund/only-for", url.Values{"scope": {"any"}, "revision": {rev}})
		if len(api.issued) != 0 || !strings.Contains(flashSet(rec)+rec.Body.String(), "changed since this page opened") {
			t.Fatalf("a stale sheet: issued %v, status %d, flash %q", api.issued, rec.Code, flashSet(rec))
		}
		postForm(h, c, "/cards/refund-agent-issue-refund/only-for", url.Values{"scope": {"any"}, "revision": {"7"}})
		if len(api.issued) != 1 || toFloat(api.issued[0]["expected_revision"]) != 7 {
			t.Fatalf("reopened: issued %v", api.issued)
		}
	})
}

// A form shown again after a refusal keeps the Cards as its page first
// read them, so its resubmit is still checked against those terms.
func TestCardForms_KeepWhatTheyReadWhenShownAgain(t *testing.T) {
	t.Parallel()
	const seen = "refund-agent-issue-refund=4&limit-refund-agent=2"
	for _, tc := range []struct {
		name, path string
		form       url.Values
	}{
		{"tool form", "/tools/issue_refund/card", url.Values{"agent": {"refund-agent"}, "calls": {"not a number"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}},
		{"unnamed Card form", "/cards", url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"}, "quantity_kind": {"count"}, "limit": {"not a number"}, "window": {"calendar_day"}}},
		{"quick form", "/cards/quick", url.Values{"task": {"no-such-job"}, "subject": {"refund-agent"}, "limit": {"20"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &cardAPI{domain: true}
			h, c := toolCardRig(t, api)
			tc.form.Set("seen", seen)
			rec := postForm(h, c, tc.path, tc.form)
			if len(api.issued) != 0 || rec.Code == http.StatusSeeOther {
				t.Fatalf("the form went through: %d", rec.Code)
			}
			if got := hiddenValue(t, rec.Body.String(), "seen"); got != seen {
				t.Fatalf("shown again with seen %q, want %q", got, seen)
			}
		})
	}
}

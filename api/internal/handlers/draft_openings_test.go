package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// classedTools is the gateway's tools' titles and recorded classes.
type classedTools map[string]tooloutcome.ToolClass

func (classedTools) ToolTitles(context.Context, string) (map[string]string, error) { return nil, nil }
func (c classedTools) ToolClasses(context.Context, string) (map[string]tooloutcome.ToolClass, error) {
	return c, nil
}

// A draft opens the narrowest category its granted tool's table gives, the
// whole class only when there is none, nothing for a read, a write or a
// conditioned tool (create_client_invoice: a draft-pinned call is a write,
// and its whole class would open finalising), and leaves a grant that names
// its own openings as it is. It fills irreversible only: a delete or a
// money tool opens only when its grant names it (28 Nov ruling), one case
// for each class. Nor does a tool irreversible by "unknown is closed" alone
// on no reviewed route: its calls ask each time whatever a Card counts.
func TestADraftOpensTheNarrowestCategoryFirst(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"status":  {Class: "irreversible", Opens: []tooloutcome.ToolOpening{{Argument: "operation", Value: "finalize"}}},
		"send":    {Class: "irreversible"},
		"notes":   {Class: "write"},
		"list":    {Class: "read"},
		"refund":  {Class: "money"},
		"pay":     {Class: "money"},
		"payout":  {Class: "money", Opens: []tooloutcome.ToolOpening{{Argument: "currency", Value: "EUR"}}},
		"remove":  {Class: "delete"},
		"purge":   {Class: "delete", Opens: []tooloutcome.ToolOpening{{Argument: "scope", Value: "draft"}}},
		"wipe":    {Class: "delete"},
		"invoice": {Class: "irreversible", Conditioned: true},
		// Irreversible by "unknown is closed" alone, on no reviewed route:
		// each call asks whatever a Card counts, so no Card says it opens it.
		"execute": {Class: "irreversible", Unknown: true},
	}
	body := mandateBody{Domain: gatewayDomain, Grants: []mandateGrantBody{
		{Action: "status"}, {Action: "send"}, {Action: "notes"}, {Action: "list"}, {Action: "unknown"}, {Action: "invoice"},
		{Action: "refund", Opens: []mandateOpeningBody{{Class: "money", Argument: "currency", Value: "EUR"}}},
		{Action: "pay"}, {Action: "payout"},
		{Action: "remove"}, {Action: "purge"},
		{Action: "wipe", Opens: []mandateOpeningBody{{Class: "delete"}}},
		{Action: "execute"},
	}}
	if !draftOpenings(&body, classes) {
		t.Fatal("nothing opened")
	}
	want := [][]mandateOpeningBody{
		{{Class: "irreversible", Argument: "operation", Value: "finalize"}},
		{{Class: "irreversible"}},
		nil, nil, nil, nil,
		{{Class: "money", Argument: "currency", Value: "EUR"}},
		nil, nil,
		nil, nil,
		{{Class: "delete"}},
		nil,
	}
	for i, g := range body.Grants {
		got, _ := json.Marshal(g.Opens)
		w, _ := json.Marshal(want[i])
		if string(got) != string(w) {
			t.Errorf("%s opens %s, want %s", g.Action, got, w)
		}
	}
	onlyGated := mandateBody{Domain: gatewayDomain, Grants: []mandateGrantBody{{Action: "pay"}, {Action: "remove"}}}
	if draftOpenings(&onlyGated, classes) || onlyGated.Grants[0].Opens != nil || onlyGated.Grants[1].Opens != nil {
		t.Errorf("a money or delete tool was opened by the draft: %+v", onlyGated.Grants)
	}
	other := mandateBody{Domain: "orders", Grants: []mandateGrantBody{{Action: "send"}}}
	if draftOpenings(&other, classes) || other.Grants[0].Opens != nil {
		t.Errorf("a Card outside the gateway was opened: %+v", other.Grants)
	}
}

// K4, step 6b: KIFF fills a taf's first Card's openings, and each is its own
// line the owner reads before the fingerprint. A tap, even inside the taf's
// own approval window, is refused with critical_key_required; the approval
// key confirms it, and the Card in force opens what the draft said. The
// confirm never fills again: a class that changes after the draft opens
// nothing the owner didn't read.
// Category: authority
// Attack: an opening KIFF filled in is signed with a tap, or reaches the Card without being shown
func TestAFilledOpeningIsReadAndSignedBehindTheFingerprint(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	windows := auth.NewMemoryWindowStore()
	policed := auth.DefaultRoutePolicy().WithWindows(windows).WithClock(func() time.Time { return r.now }).Wrap(r.mux)
	key := func() (*ecdsa.PrivateKey, []byte) {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
		return k, der
	}
	deviceKey, deviceDER := key()
	approvalKey, approvalDER := key()
	phone := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER}
	win := auth.ApprovalWindow{ID: auth.NewWindowID(), Tenant: "t1", Subject: "alice", DeviceID: "dev_phone", SessionID: "sess-phone",
		OpenedAt: r.now, ExpiresAt: r.now.Add(auth.WindowIdle), OpenedBy: auth.DeviceKeyFingerprint(approvalDER), Agent: "sam"}
	if err := windows.Open(t.Context(), win); err != nil {
		t.Fatal(err)
	}
	confirm := func(draft, version string, k *ecdsa.PrivateKey, window string) (int, map[string]any) {
		path := "/v1/me/agent-drafts/" + draft + "/confirm"
		body, _ := json.Marshal(map[string]string{"version": version})
		ts := r.now.Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessageWindow("t1", http.MethodPost, path, body, ts, window))
		sig, _ := ecdsa.SignASN1(rand.Reader, k, digest[:])
		header := "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig)
		if window != "" {
			header = "t=" + ts + ",v2=" + base64.StdEncoding.EncodeToString(sig) + ",w=" + window
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set(auth.DeviceSignatureHeader, header)
		rec := httptest.NewRecorder()
		policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), phone)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}})
	if code != http.StatusCreated || d["status"] != "draft" {
		t.Fatalf("drafting sam's first Card: %d %v", code, d)
	}
	id, version := d["id"].(string), d["version"].(string)
	grant := d["cards"].([]any)[0].(map[string]any)["grants"].([]any)[0].(map[string]any)
	if opens, _ := json.Marshal(grant["opens"]); string(opens) != `[{"class":"irreversible"}]` {
		t.Fatalf("the draft's grant opens %s", opens)
	}
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id, nil)
	var view struct {
		ConfirmKey string `json:"confirm_key"`
		Widens     []struct{ Card, Kind, Words string }
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &view)
	if view.ConfirmKey != "critical" || len(view.Widens) != 1 || view.Widens[0].Kind != "opens" || view.Widens[0].Words != "Lets refund do what can't be undone" {
		t.Fatalf("the draft's view: %s", rr.Body.String())
	}

	// The class changes before the confirm: what is confirmed is what was read.
	tools["refund"] = tooloutcome.ToolClass{Class: "money"}
	if code, out := confirm(id, version, deviceKey, win.ID); code != http.StatusForbidden || out["error"] != "critical_key_required" || out["reason"] == "window_scope" {
		t.Fatalf("a tap confirming a filled opening: %d %v", code, out)
	}
	if ms, _ := r.store.List(t.Context(), "t1"); len(ms) != 0 {
		t.Fatalf("the refused tap issued a Card: %+v", ms)
	}
	if code, out := confirm(id, version, approvalKey, ""); code != http.StatusOK {
		t.Fatalf("the approval key confirming it: %d %v", code, out)
	}
	ms, _ := r.store.List(t.Context(), "t1")
	if len(ms) != 1 || len(ms[0].Grants[0].Opens) != 1 || ms[0].Grants[0].Opens[0] != (mandate.Opening{Class: "irreversible"}) {
		t.Fatalf("the Card in force: %+v", ms)
	}
}

// A draft is filled on every account; an Allow from a held call never is,
// since the app compares it key by key with the held call's terms.
// Category: authority
// Attack: an Allow from a held call is widened past the terms the owner reads
func TestADraftIsFilledOnEveryAccountAndNeverFromAHold(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}})
	if code != http.StatusCreated {
		t.Fatalf("drafting: %d %v", code, d)
	}
	if opens, _ := json.Marshal(d["cards"].([]any)[0].(map[string]any)["grants"].([]any)[0].(map[string]any)["opens"]); string(opens) != `[{"class":"irreversible"}]` {
		t.Fatalf("with no switch, the draft opens %s", opens)
	}
	h := &MandatesHandler{titles: tools}
	raw, _ := json.Marshal(cardMax("sam-refund", "sam", 10000))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	out, status, _ := h.fillOpenings(req, "t1", []json.RawMessage{raw}, "hold_1")
	if status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("an Allow from a hold was filled: %d %s", status, out[0])
	}
	if out, _, _ := h.fillOpenings(req, "t_any", []json.RawMessage{raw}, ""); string(out[0]) == string(raw) {
		t.Fatal("an account with no switch: the draft wasn't filled")
	}
}

// ticketsYAML is the gateway domain with two reads and a write.
const ticketsYAML = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: list_tickets
    allowed_states: [requested]
    required_permissions: [tools.list_tickets]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: fetch_ticket
    allowed_states: [requested]
    required_permissions: [tools.fetch_ticket]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: refund
    allowed_states: [requested]
    required_permissions: [tools.refund]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: no_such_tool
    allowed_states: [requested]
    required_permissions: [tools.no_such_tool]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: fetch_ticket_unclassed
    allowed_states: [requested]
    required_permissions: [tools.fetch_ticket_unclassed]
    risk: low
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.list_tickets, tools.fetch_ticket, tools.refund, tools.no_such_tool, tools.fetch_ticket_unclassed]
`

// KIFF's draft fills what happens past a new Card's limits when the draft names none, from its tools' classes and
// the decided defaults: a Card of plain reads refuses past its count, as a reads Card under KIFF's count does; a Card
// with a write, a tool whose class KIFF can't read, or a policy of its own is left as drafted (a new Card's default
// holds for the owner). The filled policy is in the digest the owner signs, as a filled opening is.
func TestADraftsReadsOnlyCardRefusesPastItsCount(t *testing.T) {
	t.Parallel()
	tools := classedTools{"list_tickets": {Class: "read"}, "fetch_ticket": {Class: "read"}, "refund": {Class: "irreversible"}, "no_such_tool": {Class: "write"}}
	r := newDraftRigOn(t, stubDomainSource{yaml: ticketsYAML}, WithMandatesToolTitles(tools), WithGuardOnAcceptFor([]string{"t1"}))
	reads := func(id string, policy string) map[string]any {
		c := map[string]any{"id": id, "subject": "sam", "domain": "gateway",
			"grants":     []map[string]any{{"action": "list_tickets"}, {"action": "fetch_ticket"}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}
		if policy != "" {
			c["on_exceed"] = policy
		}
		return c
	}
	withWrite := reads("sam-mixed", "")
	withWrite["grants"] = []map[string]any{{"action": "list_tickets"}, {"action": "refund"}}
	// A plain write: ungated as a read is, yet not a read.
	withPlainWrite := reads("sam-write", "")
	withPlainWrite["grants"] = []map[string]any{{"action": "list_tickets"}, {"action": "no_such_tool"}}
	// The person's "ask me each time": a count of 0 holds every call for them.
	zero := reads("sam-zero", "")
	zero["aggregates"] = []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}
	unclassed := reads("sam-unclassed", "")
	unclassed["grants"] = []map[string]any{{"action": "list_tickets"}, {"action": "fetch_ticket_unclassed"}}
	// Submitted as Coach submits a draft, unsigned: the person signs it at approval.
	body := map[string]any{"agent_id": "sam",
		"cards": []any{reads("sam-reads", ""), reads("sam-reads-owner", "owner"), withWrite, withPlainWrite, unclassed, zero}}
	rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", body)
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	code := rr.Code
	if code != http.StatusCreated {
		t.Fatalf("drafting: %d %v", code, d)
	}
	got := map[string]any{}
	for _, c := range d["cards"].([]any) {
		got[c.(map[string]any)["id"].(string)] = c.(map[string]any)["on_exceed"]
	}
	want := map[string]any{"sam-reads": "refuse", "sam-reads-owner": "owner", "sam-mixed": "owner", "sam-write": "owner", "sam-unclassed": "owner", "sam-zero": "owner"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: on_exceed %v, want %v", id, got[id], w)
		}
	}
	// The owner reads what KIFF filled: the digest names the policy.
	before, _ := json.Marshal(reads("sam-reads", ""))
	after, _ := json.Marshal(func() map[string]any { c := reads("sam-reads", ""); c["on_exceed"] = "refuse"; return c }())
	if openingsDigest([]json.RawMessage{before}, []json.RawMessage{after}, nil) == openingsDigest([]json.RawMessage{before}, []json.RawMessage{before}, nil) {
		t.Fatal("a filled policy isn't in the digest the owner signs")
	}
}

// A revision that names no policy keeps its Card's own (OnExceedKeep): KIFF fills only a new Card's.
func TestARevisionKeepsItsCardsOwnPolicy(t *testing.T) {
	t.Parallel()
	tools := classedTools{"list_tickets": {Class: "read"}}
	h := &MandatesHandler{titles: tools, store: mandate.NewMemoryStore(), guardOnAcceptTenants: map[string]bool{"t1": true}}
	m := mandate.Mandate{TenantID: "t1", ID: "sam-reads", Subject: "sam", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "list_tickets"}}}
	if err := h.store.Issue(context.Background(), m, "test"); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"id": "sam-reads", "subject": "sam", "domain": "gateway", "grants": []map[string]any{{"action": "list_tickets"}}})
	out, status, _ := h.fillOpenings(httptest.NewRequest(http.MethodPost, "/", nil), "t1", []json.RawMessage{raw}, "")
	if status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("a revision's policy was filled: %d %s", status, out[0])
	}
}

// A signed draft is stored as it was signed: KIFF never fills its policy.
func TestASignedDraftsPolicyIsNeverFilled(t *testing.T) {
	t.Parallel()
	tools := classedTools{"list_tickets": {Class: "read"}}
	h := &MandatesHandler{titles: tools, store: mandate.NewMemoryStore(), guardOnAcceptTenants: map[string]bool{"t1": true}}
	raw, _ := json.Marshal(map[string]any{"id": "sam-reads", "subject": "sam", "domain": "gateway", "grants": []map[string]any{{"action": "list_tickets"}}})
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(auth.WithSignedWith(req.Context(), auth.SignedWith{Key: auth.KeyCritical}))
	out, status, _ := h.fillOpenings(req, "t1", []json.RawMessage{raw}, "")
	if status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("a signed draft's policy was filled: %d %s", status, out[0])
	}
}

// The fill is on only where KIFF's own fills are (guardsOn): another account's reads Card is left as drafted.
func TestAReadsCardIsLeftAsDraftedWhereKIFFsFillsAreOff(t *testing.T) {
	t.Parallel()
	h := &MandatesHandler{titles: classedTools{"list_tickets": {Class: "read"}}, store: mandate.NewMemoryStore(), guardOnAcceptTenants: map[string]bool{"t_test": true}}
	raw, _ := json.Marshal(map[string]any{"id": "sam-reads", "subject": "sam", "domain": "gateway", "grants": []map[string]any{{"action": "list_tickets"}}})
	out, status, _ := h.fillOpenings(httptest.NewRequest(http.MethodPost, "/", nil), "t1", []json.RawMessage{raw}, "")
	if status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("filled where KIFF's fills are off: %d %s", status, out[0])
	}
}

// unlistedStore is a store whose Cards can't be read.
type unlistedStore struct{ mandate.Store }

func (unlistedStore) List(context.Context, string) ([]mandate.Mandate, error) {
	return nil, errors.New("the Cards couldn't be read")
}

// The guards of the reads Card's fill, each on its own: an account's Cards that can't be read fill nothing (a Card
// in force would be taken as new); a count of 0 per item is the person's "ask me each time" too; a blank account id
// turns nothing on, and an id is read without its spaces.
func TestTheReadsFillsGuardsHoldEachOnItsOwn(t *testing.T) {
	t.Parallel()
	tools := classedTools{"list_tickets": {Class: "read"}}
	raw, _ := json.Marshal(map[string]any{"id": "sam-reads", "subject": "sam", "domain": "gateway", "grants": []map[string]any{{"action": "list_tickets"}}})
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	h := &MandatesHandler{titles: tools, store: unlistedStore{mandate.NewMemoryStore()}, guardOnAcceptTenants: map[string]bool{"t1": true}}
	if out, status, _ := h.fillOpenings(req, "t1", []json.RawMessage{raw}, ""); status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("the Cards unread, a policy was filled: %d %s", status, out[0])
	}
	perItem := mandateBody{ID: "sam-reads", Domain: gatewayDomain, Grants: []mandateGrantBody{{Action: "list_tickets"}}}
	if err := json.Unmarshal([]byte(`[{"quantity":"count","limit":0,"window":"lifetime","per":"ticket"}]`), &perItem.Aggregates); err != nil {
		t.Fatal(err)
	}
	if draftPolicy(&perItem, "t1", tools) || perItem.OnExceed != "" {
		t.Fatalf("a count of 0 per item filled: %q", perItem.OnExceed)
	}
	g := &MandatesHandler{}
	WithGuardOnAcceptFor([]string{"", "  ", " t_test "})(g)
	if g.guardsOn("") || !g.guardsOn("t_test") || g.guardsOn("t1") {
		t.Fatalf("the accounts on: %v", g.guardOnAcceptTenants)
	}
}

// The every-account switch (KIFF_GUARD_ON_ACCEPT) turns KIFF's ceiling on everywhere, never this fill: a reads Card
// is filled only on an account named.
func TestTheEveryAccountSwitchDoesntFillAReadsCard(t *testing.T) {
	t.Parallel()
	h := &MandatesHandler{titles: classedTools{"list_tickets": {Class: "read"}}, store: mandate.NewMemoryStore(), guardOnAccept: true}
	raw, _ := json.Marshal(map[string]any{"id": "sam-reads", "subject": "sam", "domain": "gateway", "grants": []map[string]any{{"action": "list_tickets"}}})
	out, status, _ := h.fillOpenings(httptest.NewRequest(http.MethodPost, "/", nil), "t1", []json.RawMessage{raw}, "")
	if status != 0 || string(out[0]) != string(raw) {
		t.Fatalf("filled by the every-account switch: %d %s", status, out[0])
	}
}

// refundsYAML is the gateway domain with a refund of a charge, a refund of something else, and a read.
const refundsYAML = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: create_refund
    allowed_states: [requested]
    parameters:
      - name: charge
        type: string
    required_permissions: [tools.create_refund]
    risk: medium
    approval: never
    executor: cloud.proxy
  - name: payout
    allowed_states: [requested]
    parameters:
      - name: account
        type: string
    required_permissions: [tools.payout]
    risk: medium
    approval: never
    executor: cloud.proxy
  - name: refund_invoice
    allowed_states: [requested]
    parameters:
      - name: invoice
        type: string
    required_permissions: [tools.refund_invoice]
    risk: medium
    approval: never
    executor: cloud.proxy
  - name: get_charge
    allowed_states: [requested]
    parameters:
      - name: charge
        type: string
    required_permissions: [tools.get_charge]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: list_charges
    allowed_states: [requested]
    required_permissions: [tools.list_charges]
    risk: low
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.create_refund, tools.payout, tools.get_charge, tools.list_charges, tools.refund_invoice]
`

// One refund per charge comes from the tool's own data, never from Coach remembering it: on an account named, a new
// Card whose grants are a money tool that acts on one object its lookup reads (a refund of a charge) gets one call
// per charge, for ever. A Card with a read beside it (a total counts every call on its Card), a money tool naming no
// object or looking up another, or a Card that already counts per charge is left as drafted; another account too.
func TestARefundCardCountsOnePerChargeFromTheToolsData(t *testing.T) {
	t.Parallel()
	tools := classedTools{
		"create_refund": {Class: "money", Resource: "charge", LookupArg: "charge"},
		"payout":        {Class: "money", Resource: "account", LookupArg: "payment"},
		"list_charges":  {Class: "read"},
		// A read that names the charge and looks it up: a read, so never counted.
		"get_charge": {Class: "read", Resource: "charge", LookupArg: "charge"},
		// A refund of another kind of object: one Card can't count one per both.
		"refund_invoice": {Class: "money", Resource: "invoice", LookupArg: "invoice"},
	}
	card := func(id string, actions ...string) map[string]any {
		var grants []map[string]any
		for _, a := range actions {
			grants = append(grants, map[string]any{"action": a})
		}
		return map[string]any{"id": id, "subject": "sam", "domain": "gateway", "on_exceed": "refuse", "grants": grants,
			"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	}
	already := card("sam-already", "create_refund")
	already["aggregates"] = []map[string]any{{"quantity": "count", "limit": 1, "window": "lifetime", "per": "charge"}}
	perCharge := func(rig *draftRig) map[string]int {
		cards := []any{card("sam-refund", "create_refund"), card("sam-beside", "create_refund", "list_charges"),
			card("sam-read-beside", "create_refund", "get_charge"), card("sam-two", "create_refund", "refund_invoice"), card("sam-payout", "payout"), already}
		rr := do(t, rig.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "sam", "cards": cards})
		if rr.Code != http.StatusCreated {
			t.Fatalf("drafting: %d %s", rr.Code, rr.Body.String())
		}
		var d struct {
			Cards []struct {
				ID         string           `json:"id"`
				Aggregates []map[string]any `json:"aggregates"`
			} `json:"cards"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &d)
		got := map[string]int{}
		for _, c := range d.Cards {
			for _, a := range c.Aggregates {
				// KIFF's own: marked as its fill from the tool's data, never the owner's.
				if a["origin"] == "data" && a["per"] != nil && a["per"] != "" && a["window"] == "lifetime" && a["limit"] == float64(1) {
					got[c.ID]++
				}
			}
		}
		return got
	}
	got := perCharge(newDraftRigOn(t, stubDomainSource{yaml: refundsYAML}, WithMandatesToolTitles(tools), WithGuardOnAcceptFor([]string{"t1"})))
	// sam-already keeps the owner's own count, unmarked, and gets no second.
	if want := map[string]int{"sam-refund": 1}; !maps.Equal(got, want) {
		t.Fatalf("one per charge on the named account: %v, want %v", got, want)
	}
	got = perCharge(newDraftRigOn(t, stubDomainSource{yaml: refundsYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true)))
	if want := map[string]int{}; !maps.Equal(got, want) {
		t.Fatalf("on an account not named: %v, want %v", got, want)
	}
	// The owner reads what KIFF added: the digest names the total.
	before, _ := json.Marshal(card("sam-refund", "create_refund"))
	after := mandateBody{}
	_ = json.Unmarshal(before, &after)
	if !draftOnePerObject(&after, tools) {
		t.Fatal("nothing added")
	}
	filled, _ := json.Marshal(after)
	if openingsDigest([]json.RawMessage{before}, []json.RawMessage{filled}, nil) == openingsDigest([]json.RawMessage{before}, []json.RawMessage{before}, nil) {
		t.Fatal("an added total isn't in the digest the owner signs")
	}
}

// One per object compares the vendor's own names: a narrowed read that renames its argument (planque's "id" for the
// vendor's "charge", said in its schema's x-vendor-param) still reads the refund's charge, so the Card is counted; a
// payout whose lookup reads another object isn't, and nor is a Card with a second object or a read beside it. A tool
// registered before the vendor's name was said behaves as it did.
func TestOnePerObjectComparesTheVendorsNames(t *testing.T) {
	t.Parallel()
	classes := map[string]tooloutcome.ToolClass{
		"refund_renamed": {Class: "money", Resource: "charge", LookupArg: "id", LookupVendor: "charge"},
		"refund_unsaid":  {Class: "money", Resource: "charge", LookupArg: "id"},
		"refund_same":    {Class: "money", Resource: "charge", LookupArg: "charge"},
		"payout":         {Class: "money", Resource: "account", LookupArg: "payment"},
		"payout_renamed": {Class: "money", Resource: "account", LookupArg: "id", LookupVendor: "payment"},
		"refund_invoice": {Class: "money", Resource: "invoice", LookupArg: "invoice"},
		"list_charges":   {Class: "read"},
		// The tool renames its own resource: its vendor's name is what's compared, its own is what's counted.
		"refund_rv":     {Class: "money", Resource: "charge_id", ResourceVendor: "charge", LookupArg: "charge"},
		"refund_rv_off": {Class: "money", Resource: "charge", ResourceVendor: "account", LookupArg: "charge"},
	}
	card := func(actions ...string) *mandateBody {
		b := &mandateBody{Domain: gatewayDomain}
		for _, a := range actions {
			b.Grants = append(b.Grants, mandateGrantBody{Action: a})
		}
		return b
	}
	for _, c := range []struct {
		actions []string
		filled  bool
		why     string
	}{
		{[]string{"refund_renamed"}, true, ""},
		{[]string{"refund_same"}, true, ""},
		{[]string{"refund_unsaid"}, false, "lookup_reads_another"},
		{[]string{"payout"}, false, "lookup_reads_another"},
		{[]string{"payout_renamed"}, false, "lookup_reads_another"},
		{[]string{"refund_renamed", "refund_invoice"}, false, "two_objects"},
		{[]string{"refund_renamed", "list_charges"}, false, "another_grant_beside"},
		{[]string{"refund_rv"}, true, ""},
		{[]string{"refund_rv_off"}, false, "lookup_reads_another"},
	} {
		b := card(c.actions...)
		why := onePerObjectSkip(b, classes, true, false, false)
		if got := draftOnePerObject(b, classes); got != c.filled || why != c.why {
			t.Errorf("%v: filled %v (want %v), skipped for %q (want %q)", c.actions, got, c.filled, why, c.why)
		}
		if c.filled && (len(b.Aggregates) != 1 || b.Aggregates[0].Per != classes[c.actions[0]].Resource) {
			t.Errorf("%v: counted per %+v, want the refund's own argument", c.actions, b.Aggregates)
		}
	}
	if got := objectOf(classes["refund_renamed"]); got != "charge" {
		t.Errorf("the served gate's object: %q, want charge", got)
	}
	// The Card's own state names the skip first.
	for want, args := range map[string][3]bool{"cards_unread": {false, false, false}, "signed": {true, true, false}, "in_force": {true, false, true}} {
		if why := onePerObjectSkip(card("refund_renamed"), classes, args[0], args[1], args[2]); why != want {
			t.Errorf("skip: %q, want %q", why, want)
		}
	}
	if why := onePerObjectSkip(card("list_charges"), classes, true, false, false); why != "" {
		t.Errorf("a Card with no money grant has nothing to fill: %q", why)
	}
}

// A fill KIFF tried and left out is served in the draft's answer (fills_skipped), each Card by id with its condition,
// so a run's report counts it instead of reading KIFF's log: on the accounts named, where KIFF tries the fill.
func TestADraftsAnswerSaysWhichFillsItSkipped(t *testing.T) {
	t.Parallel()
	tools := classedTools{
		"create_refund": {Class: "money", Resource: "charge", LookupArg: "charge"},
		"payout":        {Class: "money", Resource: "account", LookupArg: "payment"},
		"list_charges":  {Class: "read"},
	}
	card := func(id string, actions ...string) map[string]any {
		var grants []map[string]any
		for _, a := range actions {
			grants = append(grants, map[string]any{"action": a})
		}
		return map[string]any{"id": id, "subject": "sam", "domain": "gateway", "on_exceed": "refuse", "grants": grants,
			"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	}
	skipped := func(rig *draftRig) map[string]string {
		cards := []any{card("sam-refund", "create_refund"), card("sam-beside", "create_refund", "list_charges"), card("sam-payout", "payout")}
		rr := do(t, rig.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "sam", "cards": cards})
		if rr.Code != http.StatusCreated {
			t.Fatalf("drafting: %d %s", rr.Code, rr.Body.String())
		}
		var d struct {
			Skipped []fillSkip `json:"fills_skipped"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &d)
		got := map[string]string{}
		for _, s := range d.Skipped {
			if s.Fill != "one_per_object" {
				t.Errorf("fill %q, want one_per_object", s.Fill)
			}
			got[s.Card] = s.Condition
		}
		return got
	}
	got := skipped(newDraftRigOn(t, stubDomainSource{yaml: refundsYAML}, WithMandatesToolTitles(tools), WithGuardOnAcceptFor([]string{"t1"})))
	want := map[string]string{"sam-beside": "another_grant_beside", "sam-payout": "lookup_reads_another"}
	if !maps.Equal(got, want) {
		t.Fatalf("named account: %v, want %v (sam-refund is filled, so never skipped)", got, want)
	}
	if got := skipped(newDraftRigOn(t, stubDomainSource{yaml: refundsYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))); len(got) != 0 {
		t.Fatalf("an account not named, where KIFF tries no fill: %v", got)
	}
}

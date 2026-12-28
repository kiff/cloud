package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// connectRig is a phone, planque's connector key and a draft that connects two apps.
type connectRig struct {
	*draftRig
	t                      *testing.T
	policed                http.Handler
	deviceKey, approvalKey *ecdsa.PrivateKey
	phone, planque         auth.Identity
	window                 string
}

func newConnectRig(t *testing.T) *connectRig { t.Helper(); return newConnectRigOn(t, newDraftRig(t)) }

// newConnectRigOn is newConnectRig over drafts, the tools its rules or Cards are for.
func newConnectRigOn(t *testing.T, drafts *draftRig) *connectRig {
	t.Helper()
	r := &connectRig{draftRig: drafts, t: t}
	windows := auth.NewMemoryWindowStore()
	r.policed = auth.DefaultRoutePolicy().WithWindows(windows).WithClock(func() time.Time { return r.now }).Wrap(r.mux)
	var deviceDER, approvalDER []byte
	r.deviceKey, deviceDER = phoneKey(t)
	r.approvalKey, approvalDER = phoneKey(t)
	r.phone = auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER}
	r.planque = auth.Identity{Tenant: "t1", Subject: "alice", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}}
	win := auth.ApprovalWindow{ID: auth.NewWindowID(), Tenant: "t1", Subject: "alice", DeviceID: "dev_phone", SessionID: "sess-phone",
		OpenedAt: r.now, ExpiresAt: r.now.Add(auth.WindowIdle), OpenedBy: auth.DeviceKeyFingerprint(approvalDER), Agent: "rae"}
	if err := windows.Open(t.Context(), win); err != nil {
		t.Fatal(err)
	}
	r.window = win.ID
	return r
}

func theApps() []agentdrafts.Connect {
	return []agentdrafts.Connect{{Grant: "grt_shop", Digest: strings.Repeat("a", 64), App: "Shop", Account: "ana@example.com", Tools: []string{"refund"}}}
}

func (r *connectRig) draft(more map[string]any) (int, map[string]any) {
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}, "connections": theApps()}
	for k, v := range more {
		body[k] = v
	}
	return r.submit(agentKey(auth.SetupAgentID, ""), body)
}

func (r *connectRig) call(id auth.Identity, method, path, body, header string) (int, map[string]any) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if header != "" {
		req.Header.Set(auth.DeviceSignatureHeader, header)
	}
	rec := httptest.NewRecorder()
	r.policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), id)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func signature(t *testing.T, key *ecdsa.PrivateKey, msg []byte) string {
	t.Helper()
	digest := sha256.Sum256(msg)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

// signed is a KIFF-Device-Signature over r's confirm, by key, in a window if one is named.
func (r *connectRig) signed(key *ecdsa.PrivateKey, path, body, window string) string {
	at := r.now.UTC().Format(time.RFC3339)
	sig := signature(r.t, key, auth.RequestMessageWindow("t1", http.MethodPost, path, []byte(body), at, window))
	if window != "" {
		return "t=" + at + ",v2=" + sig + ",w=" + window
	}
	return "t=" + at + ",v1=" + sig
}

// Invariant: the one signature that issues a taf's Cards is over the connections it makes, and planque can check it itself
// Category: authority
// Attack: planque is told a person approved a connection they never signed, or KIFF hands on an approval of something else
// Refused: planque reads the request as signed; its message, its version and each connection are rebuilt from what was signed
func TestOneYesIsOverTheConnectionsAndIsReadAsSigned(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	code, d := r.draft(nil)
	if code != http.StatusCreated || d["status"] != "draft" || d["confirm_key"] != "critical" || d["connections"] == nil {
		t.Fatalf("%d %v", code, d)
	}
	id, version := d["id"].(string), d["version"].(string)
	approval, path := "/v1/me/agent-drafts/"+id+"/approval", "/v1/me/agent-drafts/"+id+"/confirm"
	if code, _ := r.call(r.planque, http.MethodGet, approval, "", ""); code != http.StatusNotFound {
		t.Fatalf("read before anybody approved: %d", code)
	}
	body := `{"version":"` + version + `"}`
	if code, out := r.call(r.phone, http.MethodPost, path, body, r.signed(r.approvalKey, path, body, "")); code != http.StatusOK || !r.cardActive("rae-refund") {
		t.Fatalf("%d %v", code, out)
	}
	req := httptest.NewRequest(http.MethodGet, approval, nil)
	rec := httptest.NewRecorder()
	r.policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), r.planque)))
	var got struct {
		Agent       string                `json:"agent_id"`
		Version     string                `json:"version"`
		Inner       string                `json:"inner_version"`
		Connections []agentdrafts.Connect `json:"connections"`
		Approval    agentdrafts.Approval  `json:"approval"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a := got.Approval
	msg := sha256.Sum256(auth.RequestMessage("t1", a.Method, a.URI, []byte(a.Body), a.SignedAt))
	sig, _ := base64.StdEncoding.DecodeString(a.Signature)
	if a.URI != path || a.Body != body || a.DeviceID != "dev_phone" || !ecdsa.VerifyASN1(&r.approvalKey.PublicKey, msg[:], sig) {
		t.Fatalf("the approval isn't as signed: %+v", a)
	}
	if got.Agent != "rae" || got.Version != version || agentdrafts.VersionConnecting(got.Inner, got.Connections) != version || !reflect.DeepEqual(got.Connections, theApps()) {
		t.Fatalf("what was signed isn't what's named: %+v", got)
	}
	for name, who := range map[string]auth.Identity{"the phone": r.phone, "a person on the web": admin(), "the taf's key": agentKey("rae", ""), "Setup's key": agentKey(auth.SetupAgentID, ""),
		"another account's connector": {Tenant: "t2", Subject: "bob", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}}} {
		if code, out := r.call(who, http.MethodGet, approval, "", ""); code == http.StatusOK || out["approval"] != nil {
			t.Errorf("%s read the approval: %d", name, code)
		}
	}
}

// Invariant: an app is connected only on the person's fingerprint over that one draft
// Category: authority
// Attack: a tap in an open window, a session with no device, a signature shared with another request, or a trial, confirms a draft that connects an app
// Refused: nothing is issued, and no approval is kept
func TestOnlyTheFingerprintConnects(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	_, d := r.draft(nil)
	id, version := d["id"].(string), d["version"].(string)
	path, body := "/v1/me/agent-drafts/"+id+"/confirm", `{"version":"`+d["version"].(string)+`"}`
	trial := `{"version":"` + version + `","as":"trial"}`
	other := strings.Repeat("0", 64)
	at := r.now.Format(time.RFC3339)
	own := sha256.Sum256(auth.RequestMessage("t1", http.MethodPost, path, []byte(body), at))
	together := "t=" + at + ",v3=" + signature(t, r.approvalKey, auth.RequestsMessage("t1", at, hex.EncodeToString(own[:]), other)) + ",with=sha256:" + other
	for name, c := range map[string]struct {
		who          auth.Identity
		body, header string
	}{
		"a tap in a window":                 {r.phone, body, r.signed(r.deviceKey, path, body, r.window)},
		"the device key alone":              {r.phone, body, r.signed(r.deviceKey, path, body, "")},
		"signed together with another":      {r.phone, body, together},
		"a session with no device":          {admin(), body, ""},
		"a trial":                           {r.phone, trial, r.signed(r.approvalKey, path, trial, "")},
		"the version before its connection": {r.phone, `{"version":"x"}`, r.signed(r.approvalKey, path, `{"version":"x"}`, "")},
	} {
		if code, out := r.call(c.who, http.MethodPost, path, c.body, c.header); code/100 == 2 {
			t.Errorf("%s: %d %v", name, code, out)
		}
		got, err := r.drafts.Get(t.Context(), "t1", id)
		if err != nil || got.Approval != nil || got.Status != agentdrafts.Draft || r.cardActive("rae-refund") {
			t.Fatalf("%s left something: %+v %v", name, got.Approval, err)
		}
	}
	// Signed as sent, at an address planque's check wouldn't take: refused before the Cards, never after.
	asked := path + "?from=home"
	code, out := r.call(r.phone, http.MethodPost, asked, body, r.signed(r.approvalKey, asked, body, ""))
	if got, err := r.drafts.Get(t.Context(), "t1", id); code != http.StatusBadRequest || err != nil || got.Approval != nil || got.Status != agentdrafts.Draft || r.cardActive("rae-refund") {
		t.Fatalf("a confirm with a query: %d %v, %+v %v", code, out, got.Approval, err)
	}
}

// A submit names what it connects or is refused, and never confirms it by itself, whoever sends it.
func TestADraftSubmittedWithConnectionsWaits(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{card("rae-refund", "rae")}, "connections": theApps()})
	if code != http.StatusCreated || d["status"] != "draft" || r.cardActive("rae-refund") {
		t.Fatalf("submitted by one who may confirm: %d %v", code, d)
	}
	wrong := theApps()
	wrong[0].Tools = []string{"refund", "read_mail"}
	if code, out := r.draft(map[string]any{"agent_id": "sam", "cards": []any{card("sam-refund", "sam")}, "connections": wrong}); code != http.StatusBadRequest {
		t.Fatalf("a tool no Card names: %d %v", code, out)
	}
}

// Invariant: planque may have KIFF check one kiff.* message besides a pair: a draft's confirm, on its own account
// Category: authority
// Attack: planque's key asks KIFF to vouch for another request a person signed for KIFF
// Refused: it isn't a draft's confirm, so KIFF verifies nothing
func TestOnlyADraftsConfirmIsVerifiedForPlanque(t *testing.T) {
	good := string(auth.RequestMessage("t1", http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", nil, "2026-12-23T00:00:00Z"))
	if !draftConfirmMessage(good, "t1") {
		t.Fatal("a draft's confirm is refused")
	}
	for name, m := range map[string]string{
		"another account": string(auth.RequestMessage("t2", http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", nil, "x")),
		"another request": string(auth.RequestMessage("t1", http.MethodPost, "/v1/me/mandates", nil, "x")),
		"a deeper path":   string(auth.RequestMessage("t1", http.MethodPost, "/v1/me/agent-drafts/a/b/confirm", nil, "x")),
		"with a query":    string(auth.RequestMessage("t1", http.MethodPost, "/v1/me/agent-drafts/a?x=/confirm", nil, "x")),
		"another method":  string(auth.RequestMessage("t1", http.MethodDelete, "/v1/me/agent-drafts/drf_1/confirm", nil, "x")),
		"a window's":      string(auth.RequestMessageWindow("t1", http.MethodPost, "/v1/me/agent-drafts/drf_1/confirm", nil, "x", "win_a")),
		"no draft":        string(auth.RequestMessage("t1", http.MethodPost, "/v1/me/agent-drafts//confirm", nil, "x")),
	} {
		if draftConfirmMessage(m, "t1") {
			t.Errorf("%s is taken", name)
		}
	}
}

// roleNow is the account's members, with a role in place of the one they have.
type roleNow struct {
	auth.Memberships
	role membership.Role
}

func (m *roleNow) Latest(ctx context.Context, tenantID, subject string) (membership.Member, error) {
	got, err := m.Memberships.Latest(ctx, tenantID, subject)
	if m.role != "" {
		got.Role = m.role
	}
	return got, err
}

// Invariant: a job's one approval is the approval of the profiles its connections name, and of no other
// Category: authority
// Attack: planque brings a draft's approval for a profile the person's draft doesn't name, a changed request or signature, one not confirmed, or one given days ago
// Refused: KIFF compares it whole with the confirm it took itself, and answers valid: false
func TestAJobsYesApprovesTheProfilesItNames(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	prof, err := os.ReadFile("../profile/testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	named, err := render(prof)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.ReadFile("../profile/testdata/valid/stripe-refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	other = []byte(strings.Replace(string(other), `"Stripe"`, `"Other shop"`, 1))
	mux := http.NewServeMux()
	// The phone as KIFF keeps it: its device, and the session that holds its approval key.
	devices, sessions := auth.NewMemoryDeviceStore(), auth.NewMemoryDeveloperSessionStore()
	if err := devices.Insert(t.Context(), auth.ApprovalDevice{ID: "dev_phone", Tenant: "t1", Subject: "alice", Name: "phone", Platform: "ios", PublicKey: r.phone.DeviceKey, CreatedAt: r.now}); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Insert(t.Context(), auth.DeveloperSession{ID: "sess-phone", Subject: "alice", Tenant: "t1", TokenHash: sha256.Sum256([]byte("tok")), CreatedAt: r.now,
		ExpiresAt: r.now.Add(72 * time.Hour), DevicePublicKey: r.phone.DeviceKey, DeviceID: "dev_phone", ApprovalPublicKey: r.phone.ApprovalKey}); err != nil {
		t.Fatal(err)
	}
	members := &roleNow{Memberships: membership.NewService(r.members)}
	h := NewProfilesHandler(devices, members).WithWindows(sessions, auth.NewMemoryWindowStore()).WithDrafts(r.drafts)
	now := r.now
	h.clock = func() time.Time { return now }
	h.Register(mux)
	cs := theApps()
	cs[0].Profile = named.ProfileSHA256
	_, d := r.draft(map[string]any{"connections": cs})
	path, body := "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", `{"version":"`+d["version"].(string)+`"}`
	header := r.signed(r.approvalKey, path, body, "")
	at, sig, _ := auth.SignatureAlone(header)
	grant := "grt_shop"
	check := func(profile []byte, device, uri, body, sig string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]any{"profile": json.RawMessage(profile), "approval": map[string]string{"grant": grant,
			"message": base64.StdEncoding.EncodeToString(auth.RequestMessage("t1", http.MethodPost, uri, []byte(body), at)),
			"body":    base64.StdEncoding.EncodeToString([]byte(body)), "signature": sig, "device_id": device}})
		req := httptest.NewRequest(http.MethodPost, "/v1/me/profile-approvals", strings.NewReader(string(b)))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), r.planque)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != false {
		t.Fatalf("before anybody approved: %v", out)
	}
	if code, out := r.call(r.phone, http.MethodPost, path, body, header); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := check(prof, "dev_phone", path, body, sig); code != http.StatusOK || out["valid"] != true || out["profile_sha256"] != named.ProfileSHA256 || out["words_sha256"] != nil {
		t.Fatalf("the job's yes: %d %v", code, out)
	}
	for name, c := range map[string]struct {
		profile                []byte
		device, uri, body, sig string
	}{
		"a profile it doesn't name": {other, "dev_phone", path, body, sig},
		"another device":            {prof, "dev_other", path, body, sig},
		"another body":              {prof, "dev_phone", path, body + " ", sig},
		"another signature":         {prof, "dev_phone", path, body, "AAAA"},
		"another draft":             {prof, "dev_phone", "/v1/me/agent-drafts/drf_x/confirm", body, sig},
	} {
		if code, out := check(c.profile, c.device, c.uri, c.body, c.sig); code == http.StatusOK && out["valid"] != false {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	for _, g := range []string{"grt_bank", ""} {
		grant = g
		if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != false {
			t.Errorf("another connection with the same profile, %q: %v", g, out)
		}
	}
	grant = "grt_shop"
	// The person can't connect tools any more, then their phone is removed.
	members.role = membership.RoleViewer
	if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != false {
		t.Errorf("a person who may not connect tools: %v", out)
	}
	members.role = ""
	if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != true {
		t.Fatalf("their role back: %v", out)
	}
	if err := devices.Revoke(t.Context(), "dev_phone", now); err != nil {
		t.Fatal(err)
	}
	if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != false {
		t.Errorf("a phone that was removed: %v", out)
	}
	now = now.Add(agentdrafts.ApprovalLasts)
	if _, out := check(prof, "dev_phone", path, body, sig); out["valid"] != false {
		t.Errorf("a yes given a day ago: %v", out)
	}
}

// A computer's own passkey approves many things, and not this: planque has no way to check its assertion.
func TestAPasskeyDoesntConfirmADraftThatConnects(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	_, d := r.draft(nil)
	path, body := "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", `{"version":"`+d["version"].(string)+`"}`
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(auth.DeviceSignatureHeader, r.signed(r.deviceKey, path, body, "")) // beside it, one nobody checked
	ctx := auth.WithSignedWith(auth.WithIdentity(req.Context(), r.phone), auth.SignedWith{Key: auth.KeyCritical, Passkey: []byte("key"), Assertion: "a"})
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req.WithContext(ctx))
	if got, _ := r.drafts.Get(t.Context(), "t1", d["id"].(string)); rec.Code != http.StatusForbidden || got.Approval != nil || r.cardActive("rae-refund") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A change to a taf at work can be tried before its person confirms it, so its new app isn't on its draft.
func TestAChangeToATafAtWorkNamesNoConnection(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	r.startRae()
	code, out := r.draft(nil)
	if code != http.StatusConflict || out["error"] != errConnectsNewTaf {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := r.draft(map[string]any{"connections": nil}); code != http.StatusCreated || out["revision"] != true {
		t.Fatalf("without them: %d %v", code, out)
	}
}

// jobTools is an account whose tools KIFF knows, each by its app's title.
type jobTools struct {
	classedTools
	titles fakeTitles
}

func (j jobTools) ToolTitles(context.Context, string) (map[string]string, error) {
	return j.titles, nil
}

// connectionWords are the lines on what a yes connects, and the names of the tools it gives.
func connectionWords(v map[string]any) (out []string) {
	lines, _ := v["category_lines"].([]any)
	for _, l := range lines {
		if m := l.(map[string]any); m["category"] == "connection" || m["category"] == toolsCategory && m["folded"] == true {
			out = append(out, m["group"].(string)+": "+m["words"].(string))
		}
	}
	return out
}

// Invariant: a line says that an account is missing only of an app that has one
// Category: truth
// Attack: a connection that isn't all the browser's, one KIFF holds an app's name for, and one that names its account each pass for a site
// Refused: each keeps its account, or says that it isn't told; only a browser's connection, with no account given, says none
func TestASiteIsConnectedWithNoAccountSaid(t *testing.T) {
	t.Parallel()
	titles := map[string]string{"browse_open_k3x9": "Open a page", "browse_pay_k3x9": "Pay a checkout", "browse_coupons": "List coupons"}
	site := []string{"browse_open_k3x9", "browse_pay_k3x9"}
	for name, c := range map[string]struct {
		app, account string
		tools        []string
		want         string
	}{
		"a browser's":              {"", "", site, `Connects "shop.example", to use: Open a page, Pay a checkout`},
		"one tool isn't its own":   {"", "", append(slices.Clone(site), "browse_coupons"), `Connects "shop.example" (this app doesn't say which account), to use: Open a page, Pay a checkout, List coupons`},
		"KIFF holds an app for it": {"Shop", "", site, `Connects Shop (this app doesn't say which account), to use: Open a page, Pay a checkout`},
		"its account is given":     {"", "ana@example.com", site, `Connects "shop.example" (ana@example.com), to use: Open a page, Pay a checkout`},
	} {
		classes := map[string]tooloutcome.ToolClass{}
		for _, tool := range c.tools {
			classes[tool] = tooloutcome.ToolClass{Class: "write", AppName: c.app}
		}
		lines := connectionLines([]agentdrafts.Connect{{Grant: "grt_1", App: "shop.example", Account: c.account, Tools: c.tools}}, nil, titles, classes, words.Of(words.EN))
		if len(lines) != 1 || lines[0]["words"] != c.want {
			t.Errorf("%s: %v, want %q", name, lines, c.want)
		}
	}
}

// Invariant: what one approval connects is read before it's given: each app, its account and what the taf gets there
// Category: authority
// Attack: a draft connects an app its person is never shown, a name in it rewrites the line, or a draft nobody could read is stored to be signed
// Refused: an app KIFF holds no name for stands between marks; each connection the version holds has its line, in the reader's language, on the preview and the draft; a draft KIFF has no lines for isn't stored
func TestEachConnectionIsReadBeforeItsSigned(t *testing.T) {
	t.Parallel()
	tools := jobTools{classedTools{"refund": {Class: "irreversible", AppName: "Shop"}, "refund_mail": {Class: "send", HandsOutRead: true}, "refund_note": {Class: "send", HandsOutRead: true}},
		fakeTitles{"refund": "Refund a payment", "refund_mail": "Send", "refund_note": "Send"}}
	mail := ""
	for _, name := range []string{"refund_mail", "refund_note"} {
		mail += "  - name: " + name + "\n    allowed_states: [requested]\n    required_permissions: [tools.refund]\n    risk: medium\n    approval: never\n    executor: cloud.proxy\n"
	}
	yaml := strings.Replace(refundCentsYAML, "\npermissions:", "\n"+mail+"permissions:", 1)
	r := &connectRig{draftRig: newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(tools)), t: t}
	cards := []any{card("rae-refund", "rae"), map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway",
		"grants":     []map[string]any{{"action": "refund_mail"}, {"action": "refund_note"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}}
	cs := append(theApps(), agentdrafts.Connect{Grant: "grt_mail", Digest: strings.Repeat("b", 64), App: "Mail {tools}", Tools: []string{"refund_mail", "refund_note"}})
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": cards, "connections": cs}
	agent := agentKey(auth.SetupAgentID, "")
	want := []string{"goes_ahead: Connects Shop (ana@example.com)", "goes_ahead: Connects \"Mail tools\" (this app doesn't say which account)",
		"asks_first: Refund a payment (Change something)", "goes_ahead: Send · refund mail (Send or publish), Send · refund note (Send or publish)"}
	same := func(where string, v map[string]any, want []string) {
		t.Helper()
		if got := connectionWords(v); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("%s: %q, want %q", where, got, want)
		}
		if all := v["category_lines"].([]any); len(all) <= len(want) {
			t.Fatalf("%s: the Card's own lines are gone: %v", where, all)
		}
	}
	read := doIn(t, r.mux, agent, "en", http.MethodPost, "/v1/me/agent-drafts/preview", body)
	same("the preview", read, want)
	code, d := r.submit(agent, body)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	same("the draft", doIn(t, r.mux, admin(), "en", http.MethodGet, path, nil), want)
	same("in German", doIn(t, r.mux, admin(), "de", http.MethodGet, path, nil), []string{"goes_ahead: Verbindet Shop (ana@example.com)", "goes_ahead: Verbindet „Mail tools“ (diese App sagt nicht, welches Konto)",
		"asks_first: Refund a payment (Etwas ändern)", "goes_ahead: Send · refund mail (Senden oder veröffentlichen), Send · refund note (Senden oder veröffentlichen)"})

	if view := doIn(t, r.mux, agent, "en", http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "cards": cards}); strings.Join(connectionWords(view), "\n") != strings.Join(want[2:], "\n") { // its tools' names alone
		t.Fatalf("a draft that connects nothing: %v", connectionWords(view))
	}
}

// Invariant: a tool a connection gives is read by its title, however its vendor writes its name, and by what it does where it has none
// Category: authority
// Attack: an app's tools are named in capitals, or come with no title, so their person signs a line they can't read; or a tool that deletes is titled as one that looks
// Refused: the title is found by the tool's name in any case; a tool with none is said by its kind, as the Card's own lines have it, and two of one kind once; a title that isn't a look's has that kind beside it
func TestAConnectedToolIsReadByItsTitleOrItsKind(t *testing.T) {
	t.Parallel()
	const query, folders, folder, drop, tidy = "OUTLOOK_QUERY_EMAILS_ab12", "OUTLOOK_LIST_FOLDERS_ab12", "OUTLOOK_GET_FOLDER_ab12", "OUTLOOK_DELETE_EMAIL_ab12", "OUTLOOK_TIDY_FOLDER_ab12"
	read := tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true, AppName: "Outlook"}
	gone := tooloutcome.ToolClass{Class: "delete", Known: true, HandsOutRead: true, AppName: "Outlook"}
	titles := fakeTitles{query: "Find today's emails in the inbox", tidy: "Look through a folder"}
	tools := jobTools{classedTools{query: read, folders: read, folder: read, drop: gone, tidy: gone}, titles}
	yaml, grants, every := "", []map[string]any{}, []string{query, folders, folder, drop, tidy}
	for _, name := range every {
		yaml += "  - name: " + name + "\n    allowed_states: [requested]\n    required_permissions: [tools.refund]\n    risk: medium\n    approval: never\n    executor: cloud.proxy\n"
		grants = append(grants, map[string]any{"action": name})
	}
	r := &connectRig{draftRig: newDraftRigOn(t, stubDomainSource{yaml: strings.Replace(refundCentsYAML, "\npermissions:", "\n"+yaml+"permissions:", 1)}, WithMandatesToolTitles(tools)), t: t}
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway", "grants": grants,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}},
		"connections": []agentdrafts.Connect{{Grant: "grt_mail", Digest: strings.Repeat("b", 64), App: "Outlook", Account: "ana@example.com", Tools: every}}}
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), body)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	titles[query] = "Something else" // its app's title changes: the draft is still read by the names it's signed with
	for lang, want := range map[string]string{
		"en": "goes_ahead: Connects Outlook (ana@example.com)\ngoes_ahead: Find today's emails in the inbox, Read in Outlook\ncant: Delete something in Outlook, Look through a folder (Delete something)",
		"fr": "goes_ahead: Connecte Outlook (ana@example.com)\ngoes_ahead: Find today's emails in the inbox, Lire dans Outlook\ncant: Supprimer quelque chose dans Outlook, Look through a folder (Supprimer quelque chose)"} {
		for _, at := range []string{path, path + "?kind=" + drop + ":delete"} { // and with a kind picked on it
			if got := strings.Join(connectionWords(doIn(t, r.mux, admin(), lang, http.MethodGet, at, nil)), "\n"); got != want {
				t.Errorf("%s, %s: %q, want %q", lang, at, got, want)
			}
		}
	}
}

// Invariant: beside a tool's title stands what the tool does, and not what a few of its calls could
// Category: words
// Attack: an inbox's messages can carry a link that lets somebody in, so "Read this week's emails (Data leaving)" goes ahead on the card that says it changes nothing
// Refused: a look is its title alone, and no line on what leaves names it; a tool whose every call lets somebody in says so beside its title
func TestALookIsntTitledByWhatAFewOfItsCallsCouldDo(t *testing.T) {
	t.Parallel()
	const mails, link = "OUTLOOK_LIST_MESSAGES_ab12", "OUTLOOK_MAKE_LINK_ab12"
	tools := jobTools{classedTools{mails: {Class: "read", Known: true, HandsOut: true, HandsOutRead: true, AppName: "Outlook"},
		link: {Class: "irreversible", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true, AppName: "Outlook"}},
		fakeTitles{mails: "Read this week's emails", link: "Make a link"}}
	yaml, grants := "", []map[string]any{{"action": mails}, {"action": link, "opens": []map[string]any{{"class": "irreversible"}}}}
	for _, name := range []string{mails, link} {
		yaml += "  - name: " + name + "\n    allowed_states: [requested]\n    required_permissions: [tools.refund]\n    risk: medium\n    approval: never\n    executor: cloud.proxy\n"
	}
	r := &connectRig{draftRig: newDraftRigOn(t, stubDomainSource{yaml: strings.Replace(refundCentsYAML, "\npermissions:", "\n"+yaml+"permissions:", 1)}, WithMandatesToolTitles(tools)), t: t}
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": grants,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}},
		"connections": []agentdrafts.Connect{{Grant: "grt_mail", Digest: strings.Repeat("b", 64), App: "Outlook", Account: "ana@example.com", Tools: []string{mails, link}}}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	view := doIn(t, r.mux, admin(), "en", http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
	var said []string
	for _, l := range jsonObjects(view["category_lines"]) {
		said = append(said, fmtAny(l["words"]))
	}
	const leaves = "Share something, or invite someone or let them in, with Outlook"
	for _, want := range []string{"Connects Outlook (ana@example.com)", "Read this week's emails", "Read in Outlook: goes ahead",
		leaves + " · Make a link: asks you first", "It can't send, change or share anything else."} {
		if !slices.Contains(said, want) {
			t.Errorf("they read %q, without %q", said, want)
		}
	}
	if slices.ContainsFunc(said, func(l string) bool { return strings.HasPrefix(l, leaves) && strings.Contains(l, "emails") }) {
		t.Errorf("the look reads as one that lets something out: %q", said)
	}
}

// A draft KIFF can't word is never stored with a connection on it: nobody could read what they'd approve.
func TestAConnectionNobodyCouldReadIsNotDrafted(t *testing.T) {
	t.Parallel()
	r := &connectRig{draftRig: newDraftRig(t, WithMandatesToolTitles(unreadableClasses{})), t: t}
	if code, out := r.draft(nil); code != http.StatusConflict || out["error"] != errConnectsUnworded {
		t.Fatalf("%d %v", code, out)
	}
	if ds, _ := r.drafts.Waiting(t.Context(), "t1", r.now); len(ds) != 0 {
		t.Fatalf("stored: %v", ds)
	}
	if code, out := r.draft(map[string]any{"connections": nil}); code != http.StatusCreated {
		t.Fatalf("with none, as before: %d %v", code, out)
	}
}

// Invariant: a draft that connects an app is served to be approved, and confirmed, only with a line for each connection
// Category: authority
// Attack: a draft worded when it was made has no words when it's read, so its Cards and an Approve are drawn, and the yes connects an app nobody named
// Refused: its read, its place in the list, its completion and its confirm, by its own signature too; nothing is issued or kept as signed; read again with words it's confirmed, and once answered it's read as a record
func TestAConnectionWithNoWordsIsNeitherServedNorConfirmed(t *testing.T) {
	t.Parallel()
	r := newConnectRig(t)
	code, made := r.draft(nil)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, made)
	}
	worded, err := r.drafts.Get(t.Context(), "t1", made["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string, change func(*agentdrafts.D)) (string, string) {
		d := worded
		d.ID = id
		change(&d)
		if err := r.drafts.Create(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		return "/v1/me/agent-drafts/" + id, `{"version":"` + d.Version + `"}`
	}
	refused := func(what string, code int, out map[string]any) {
		t.Helper()
		if code != http.StatusConflict || out["error"] != errConnectsUnworded || out["cards"] != nil {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	path, body := put("adr_unworded", func(d *agentdrafts.D) { d.Lines = nil })
	code, out := r.call(r.phone, http.MethodGet, path, "", "")
	refused("read", code, out)
	unmarked, _ := put("adr_unmarked", func(d *agentdrafts.D) { d.Lines, d.RulesDigest = nil, "r1" })
	marks := `{"version":"` + worded.Version + `","suggested":[]}`
	code, out = r.call(r.phone, http.MethodPost, unmarked+"/complete", marks, r.signed(r.deviceKey, unmarked+"/complete", marks, ""))
	refused("completed", code, out)
	code, out = r.call(r.phone, http.MethodPost, path+"/confirm", body, r.signed(r.approvalKey, path+"/confirm", body, ""))
	refused("confirmed", code, out)
	if d, _ := r.drafts.Get(t.Context(), "t1", "adr_unworded"); d.Status != agentdrafts.Draft || d.Approval != nil {
		t.Errorf("kept as signed: %+v", d)
	}
	if ms, _ := r.store.List(t.Context(), "t1"); len(ms) != 0 {
		t.Errorf("issued: %v", ms)
	}
	code, out = r.call(r.phone, http.MethodGet, "/v1/me/agent-drafts", "", "")
	if ds, _ := out["drafts"].([]any); code != http.StatusOK || len(ds) != 1 || ds[0].(map[string]any)["id"] != worded.ID {
		t.Errorf("the list: %d %v", code, out)
	}

	// One that has run out, and one with no connection and no words, are read as before.
	old, _ := put("adr_old", func(d *agentdrafts.D) { d.Lines, d.ExpiresAt = nil, r.now })
	if code, out := r.call(r.phone, http.MethodGet, old, "", ""); code != http.StatusOK {
		t.Errorf("run out: %d %v", code, out)
	}
	plain, _ := put("adr_plain", func(d *agentdrafts.D) { d.Lines, d.Connects = nil, nil })
	if code, out := r.call(r.phone, http.MethodGet, plain, "", ""); code != http.StatusOK {
		t.Errorf("connects nothing: %d %v", code, out)
	}

	good := "/v1/me/agent-drafts/" + worded.ID
	if code, out := r.call(r.phone, http.MethodPost, good+"/confirm", body, r.signed(r.approvalKey, good+"/confirm", body, "")); code != http.StatusOK {
		t.Fatalf("with words: %d %v", code, out)
	}
	done, _ := put("adr_done", func(d *agentdrafts.D) { d.Lines, d.Status = nil, agentdrafts.Confirmed })
	if code, out := r.call(r.phone, http.MethodGet, done, "", ""); code != http.StatusOK || out["status"] != string(agentdrafts.Confirmed) {
		t.Errorf("answered: %d %v", code, out)
	}
}

// Fewer lines than connections is no reading of them either, and a line of another kind is none.
func TestEachConnectionCountsItsOwnLine(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t)
	d := agentdrafts.D{Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour), Connects: append(theApps(), theApps()...)}
	of := func(categories ...string) map[string]any {
		lines := []map[string]any{}
		for _, c := range categories {
			lines = append(lines, map[string]any{"category": c})
		}
		return map[string]any{"category_lines": lines}
	}
	for want, v := range map[bool]map[string]any{true: of("connection", "limit"), false: of("connection", "connection", "limit")} {
		if got := r.h.connectsUnread(d, v); got != want {
			t.Errorf("%v: %v", v, got)
		}
	}
}

// Invariant: a tool that nobody titled, of an app KIFF doesn't know, is told by what it does where its app is connected
// Category: words
// Attack: a mail tool with no title stands on that line as "Read or navigate, results pages included", a browser's words
// Refused: it reads "Read" there; the browser's own tool keeps the browser's words, and one of a known app names it
func TestAConnectionsLookThatOpensNoPageIsARead(t *testing.T) {
	en := words.Of(words.EN)
	card := []cardlines.Line{{Group: cardlines.GoesAhead, Category: "read", Actions: []string{"get_mail_message", "browse_open"}}}
	for _, c := range []struct{ tool, app, want string }{
		{"get_mail_message", "", "Read"}, {"browse_open", "", en.CatRead}, {"get_mail_message", "Outlook", "Read in Outlook"}, {"not_on_it", "", ""},
	} {
		if got := kindSaid(c.tool, c.app, card, en); got != c.want {
			t.Errorf("%s of %q reads %q, want %q", c.tool, c.app, got, c.want)
		}
	}
}

package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// The person's "It only reads" on Setup's read Card ((D) at the
// connection's approval): only on a re-ask's approve, only from its signed
// body, only by the phone's approval key, only for a stored tool KIFF doesn't
// know whose app marks it read-only, held to the lines the person read, and
// once.
// Category: authority
// Attack: a read is written on Setup's Card that the person never signed with their approval key: kinds beside the signed body, a tap in a window, the device key alone, a first request's approve before the tools are registered, a tool KIFF knows, a foreign or missing digest, another re-ask's approve, or the same approve again
// Refused: each is refused and Setup's Card isn't issued or changed; the person's own approval-key re-ask issues it with read from the person
func TestSetupReadsTakeThePersonsReadOnlyOnAReasksSignedApprove(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)
	members := membership.NewMemoryStore()
	svc := membership.NewService(members)
	if _, err := svc.EnsureFounder(ctx, "t1", "alice"); err != nil {
		t.Fatal(err)
	}
	devices := auth.NewMemoryDeviceStore()
	sessions := auth.NewMemoryDeveloperSessionStore()
	windows := auth.NewMemoryWindowStore()
	checks := auth.NewMemoryApprovalCheckStore()
	dk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	dder, _ := x509.MarshalPKIXPublicKey(&dk.PublicKey)
	ak, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ader, _ := x509.MarshalPKIXPublicKey(&ak.PublicKey)
	dev := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: "t1", Subject: "alice", Name: "phone", Platform: "android", PublicKey: dder, CreatedAt: now}
	if err := devices.Insert(ctx, dev); err != nil {
		t.Fatal(err)
	}
	sess := auth.DeveloperSession{ID: "sess-1", Subject: "alice", Tenant: "t1", TokenHash: sha256.Sum256([]byte("s1")), CreatedAt: now,
		ExpiresAt: now.Add(24 * time.Hour), DevicePublicKey: dder, DeviceID: dev.ID, ApprovalPublicKey: ader}
	if err := sessions.Insert(ctx, sess); err != nil {
		t.Fatal(err)
	}
	keys := auth.NewMemoryAPIKeyStore()
	if err := keys.Insert(ctx, auth.APIKeyRecord{ID: "key-setup", Tenant: "t1", Subject: "alice", AgentID: "setup",
		Roles: []string{auth.RoleSetupReader}, KeyHash: sha256.Sum256([]byte("s")), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// other_list: a tool no rule knows, its app's read-only mark, so its floor
	// is a read below its irreversible class. list_accounts: a read KIFF
	// knows. create_refund: connected read-only here, not registered at KIFF.
	// known_floor: a tool KIFF knows, irreversible, with a read floor stored all the same.
	// no_floor: unknown with no read floor stored. unknown_read: unknown, its class read already.
	tools := setupReadTools{
		owners: map[string]string{"list_accounts": "key_conn", "other_list": "key_conn", "create_refund": "key_conn", "known_floor": "key_conn",
			"no_floor": "key_conn", "unknown_read": "key_conn"},
		readOnly: map[string]bool{"list_accounts": true, "other_list": true, "create_refund": true, "known_floor": true,
			"no_floor": true, "unknown_read": true},
	}
	classes := classedTools{
		"other_list":    {Class: "irreversible", Unknown: true, Floor: "read"},
		"list_accounts": {Class: "read", Known: true},
		"known_floor":   {Class: "irreversible", Known: true, Floor: "read"},
		"no_floor":      {Class: "irreversible", Unknown: true},
		"unknown_read":  {Class: "read", Unknown: true, Floor: "read"},
	}
	decl := ""
	for _, a := range []string{"known_floor", "no_floor", "unknown_read"} {
		decl += "\n  - name: " + a + "\n    allowed_states: [requested]\n    required_permissions: [tools.read]\n    risk: low\n    approval: never\n    executor: cloud.proxy"
	}
	yaml := strings.Replace(setupReadsYAML, "\npermissions:", decl+"\npermissions:", 1)
	store := mandate.NewMemoryStore()
	mux := http.NewServeMux()
	NewMandatesHandler(store, stubDomainSource{yaml: yaml},
		WithMandatesClock(func() time.Time { return now }), WithMandatesMemberships(members),
		WithMandatesSetupReads(devices, svc, tools, keys), WithMandatesApprovalWindows(sessions, windows),
		WithMandatesApprovalChecks(checks), WithMandatesToolTitles(classes)).Register(mux)
	connector := auth.Identity{Tenant: "t1", Subject: "alice", Method: auth.MethodAPIKey, APIKey: true,
		Roles: []string{auth.RoleConnector}, Metadata: map[string]string{"api_key_id": "key_conn"}}
	person := auth.Identity{Tenant: "t1", Subject: "alice", Method: auth.MethodSession, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin)}

	// The preview: other_list offers read, list_accounts doesn't, and the picked lines' digest.
	preview := func(query string) (int, map[string]any) {
		t.Helper()
		rec := do(t, mux, person, http.MethodGet, "/v1/me/setup-reads/preview?grant=grt_1&tool=other_list&tool=list_accounts&tool=no_floor&tool=unknown_read"+query, nil)
		var v map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return rec.Code, v
	}
	code, plain := preview("")
	if code != http.StatusOK {
		t.Fatalf("preview: %d %v", code, plain)
	}
	floors := map[string]any{}
	for _, g := range jsonObjects(plain["grants"]) {
		floors[jsonStr(g["action"])] = g["kind_floor"]
		// What it may be signed as is served beside its floor: "it only reads" first
		// where the floor is a read under the class, and never a kind between.
		if choices := jsonStrs(g["kind_choices"]); g["kind_floor"] == "read" && jsonStr(g["tool_class"]) != "read" &&
			(len(choices) < 2 || choices[0] != "read" || choices[1] != jsonStr(g["tool_class"])) {
			t.Errorf("%s: kind_choices %v under class %v", g["action"], choices, g["tool_class"])
		}
	}
	if floors["other_list"] != "read" || floors["list_accounts"] != "read" && floors["list_accounts"] != nil {
		t.Fatalf("preview floors: %v", floors)
	}
	code, picked := preview("&kind=other_list:read")
	said, _ := picked["kinds_said"].(string)
	if code != http.StatusOK || !strings.HasPrefix(said, "sha256:") {
		t.Fatalf("preview with the pick: %d %v", code, picked)
	}
	// The pick's opening reads why it's there, right after the read's own
	// line and before the Card's count: never the generic "May do what
	// can't be undone", which reads as if saying "it only reads" widened
	// the Card.
	en := words.Of(words.EN)
	var lines []string
	for _, l := range picked["lines"].([]any) {
		lines = append(lines, l.(string))
	}
	at := slices.Index(lines, en.OpensSaidRead("50 calls a day"))
	if at < 1 || !strings.HasPrefix(lines[at-1], "You said") || at == len(lines)-1 || slices.Contains(lines, en.OpensIrreversible) {
		t.Errorf("preview lines with the pick: %q", lines)
	}
	previewOpens := map[string]any{}
	for _, g := range jsonObjects(picked["grants"]) {
		previewOpens[jsonStr(g["action"])] = g["opens"]
	}
	for name, q := range map[string]string{
		"a read on a tool KIFF knows":    "&kind=list_accounts:read",
		"a write said":                   "&kind=other_list:write",
		"a tool not asked":               "&kind=create_refund:read",
		"a tool KIFF hasn't registered":  "&tool=create_refund&kind=create_refund:read",
		"a read on a known irreversible": "&tool=known_floor&kind=known_floor:read",
	} {
		if code, _ := preview(q); code == http.StatusOK {
			t.Errorf("preview, %s: 200", name)
		}
	}
	// A tool KIFF knows is never offered a read, whatever floor is stored.
	if _, v := preview("&tool=known_floor"); v != nil {
		for _, g := range jsonObjects(v["grants"]) {
			if jsonStr(g["action"]) == "known_floor" && g["kind_floor"] == "read" {
				t.Error("a read offered on a tool KIFF knows")
			}
		}
	}
	if rec := do(t, mux, connector, http.MethodGet, "/v1/me/setup-reads/preview?grant=grt_1&tool=other_list", nil); rec.Code != http.StatusForbidden {
		t.Errorf("preview by the connector key: %d, want 403", rec.Code)
	}
	if ms, _ := store.List(ctx, "t1"); len(ms) != 0 {
		t.Fatalf("the preview issued %d Card(s)", len(ms))
	}

	asked := []string{"other_list", "list_accounts", "no_floor", "unknown_read"}
	body := func(reask string, kinds, said map[string]string) string {
		b := map[string]any{"digest": setupReadsAskDigest("t1", "grt_1", asked, reask)}
		if kinds != nil {
			b["kinds"] = kinds
		}
		if said != nil {
			b["kinds_said"] = said
		}
		out, _ := json.Marshal(b)
		return string(out)
	}
	messageAt := func(approveBody, window string, at time.Time) string {
		sum := sha256.Sum256([]byte(approveBody))
		lines := []string{"planque.request.v1", "https://planque.kiff.dev", "t1", "POST",
			"/v1/accounts/t1/grants/grt_1/approve", hex.EncodeToString(sum[:]), at.Format(time.RFC3339)}
		if window != "" {
			lines[0] = "planque.request.v2"
			lines = append(lines, window)
		}
		return strings.Join(lines, "\n")
	}
	message := func(approveBody, window string) string { return messageAt(approveBody, window, now.Add(-time.Minute)) }
	sign := func(k *ecdsa.PrivateKey, msg string) string {
		digest := sha256.Sum256([]byte(msg))
		sig, _ := ecdsa.SignASN1(rand.Reader, k, digest[:])
		return base64.StdEncoding.EncodeToString(sig)
	}
	ask := func(reask, approveBody, msg, sig string, extra map[string]any) int {
		t.Helper()
		req := map[string]any{"agent": "setup", "grant": "grt_1", "tools": asked,
			"approval": map[string]string{"device_id": dev.ID, "message": msg, "body": approveBody, "signature": sig}}
		if reask != "" {
			req["reask"] = reask
		}
		for k, v := range extra {
			req[k] = v
		}
		return do(t, mux, connector, http.MethodPost, "/v1/me/setup-reads", req).Code
	}
	read := map[string]string{"other_list": "read"}
	saidFor := map[string]string{SetupReadsCardID("grt_1"): said}
	good := body("ra_1", read, saidFor)
	win := auth.ApprovalWindow{ID: auth.NewWindowID(), Tenant: "t1", Subject: "alice", DeviceID: dev.ID, SessionID: sess.ID,
		OpenedAt: now, ExpiresAt: now.Add(auth.WindowIdle), OpenedBy: auth.DeviceKeyFingerprint(ader)}
	if err := windows.Open(ctx, win); err != nil {
		t.Fatal(err)
	}
	signedWith := func(kinds map[string]string) (string, string, string) {
		b := body("ra_1", kinds, saidFor)
		return b, message(b, ""), sign(ak, message(b, ""))
	}
	notAskedB, notAskedM, notAskedS := signedWith(map[string]string{"create_refund": "read"})
	noFloorB, noFloorM, noFloorS := signedWith(map[string]string{"no_floor": "read"})
	readB, readM, readS := signedWith(map[string]string{"unknown_read": "read"})
	oldM := messageAt(good, "", now.Add(-31*time.Minute))
	aheadM := messageAt(good, "", now.Add(6*time.Minute))
	firstBody := `{"digest":"dg_first","kinds":{"other_list":"read"},"kinds_said":{"` + SetupReadsCardID("grt_1") + `":"` + said + `"}}`
	for name, c := range map[string]struct {
		reask, body, msg, sig string
		extra                 map[string]any
	}{
		"kinds on a first request's approve":     {"", firstBody, message(firstBody, ""), sign(ak, message(firstBody, "")), nil},
		"kinds beside the signed body":           {"ra_1", body("ra_1", nil, nil), message(body("ra_1", nil, nil), ""), sign(ak, message(body("ra_1", nil, nil), "")), map[string]any{"kinds": read}},
		"the device key alone":                   {"ra_1", good, message(good, ""), sign(dk, message(good, "")), nil},
		"a tap inside an open window":            {"ra_1", good, message(good, win.ID), sign(dk, message(good, win.ID)), nil},
		"the approval key inside an open window": {"ra_1", good, message(good, win.ID), sign(ak, message(good, win.ID)), nil},
		"a foreign kinds_said":                   {"ra_1", body("ra_1", read, map[string]string{SetupReadsCardID("grt_1"): "sha256:00"}), message(body("ra_1", read, map[string]string{SetupReadsCardID("grt_1"): "sha256:00"}), ""), sign(ak, message(body("ra_1", read, map[string]string{SetupReadsCardID("grt_1"): "sha256:00"}), "")), nil},
		"kinds with no kinds_said":               {"ra_1", body("ra_1", read, nil), message(body("ra_1", read, nil), ""), sign(ak, message(body("ra_1", read, nil), "")), nil},
		"a read on a tool KIFF knows":            {"ra_1", body("ra_1", map[string]string{"list_accounts": "read"}, saidFor), message(body("ra_1", map[string]string{"list_accounts": "read"}, saidFor), ""), sign(ak, message(body("ra_1", map[string]string{"list_accounts": "read"}, saidFor), "")), nil},
		"re-ask 1's approve sent as re-ask 2":    {"ra_2", good, message(good, ""), sign(ak, message(good, "")), nil},
		"a kind for a tool not asked":            {"ra_1", notAskedB, notAskedM, notAskedS, nil},
		"a read where no floor is stored":        {"ra_1", noFloorB, noFloorM, noFloorS, nil},
		"a read on a tool whose class is read":   {"ra_1", readB, readM, readS, nil},
		"the re-ask's approve 31 minutes old":    {"ra_1", good, oldM, sign(ak, oldM), nil},
		"the re-ask's approve 6 minutes ahead":   {"ra_1", good, aheadM, sign(ak, aheadM), nil},
		"a write said":                           {"ra_1", body("ra_1", map[string]string{"other_list": "write"}, saidFor), message(body("ra_1", map[string]string{"other_list": "write"}, saidFor), ""), sign(ak, message(body("ra_1", map[string]string{"other_list": "write"}, saidFor), "")), nil},
	} {
		if code := ask(c.reask, c.body, c.msg, c.sig, c.extra); code < 400 {
			t.Errorf("%s: %d, want a refusal", name, code)
		}
	}
	// A re-ask's tap in a window that has closed since, which KIFF recorded
	// checking at the approve: a re-ask never takes the connection's record.
	closed := auth.ApprovalWindow{ID: auth.NewWindowID(), Tenant: "t1", Subject: "alice", DeviceID: dev.ID, SessionID: sess.ID,
		OpenedAt: now.Add(-20 * time.Minute), ExpiresAt: now.Add(-15 * time.Minute), OpenedBy: auth.DeviceKeyFingerprint(ader)}
	if err := windows.Open(ctx, closed); err != nil {
		t.Fatal(err)
	}
	tapBody := body("ra_4", nil, nil)
	tapMsg := messageAt(tapBody, closed.ID, now.Add(-16*time.Minute))
	tapSig := sign(dk, tapMsg)
	if err := checks.Record(ctx, auth.ApprovalCheck{ID: auth.ApprovalCheckID([]byte(tapMsg), tapSig), Tenant: "t1", DeviceID: dev.ID,
		Grant: "grt_1", Window: closed.ID, CheckedAt: now.Add(-16 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if code := ask("ra_4", tapBody, tapMsg, tapSig, nil); code < 400 {
		t.Errorf("a re-ask's tap in a closed window, on the approve's record: %d, want a refusal", code)
	}
	if ms, _ := store.List(ctx, "t1"); len(ms) != 0 {
		t.Fatalf("a refused approve issued %d Card(s)", len(ms))
	}

	// The person's own approval key, on re-ask 1: issued, other_list read from the person.
	goodMsg := message(good, "")
	goodSig := sign(ak, goodMsg)
	if code := ask("ra_1", good, goodMsg, goodSig, nil); code != http.StatusCreated {
		t.Fatalf("the person's read on re-ask 1: %d, want 201", code)
	}
	ms, _ := store.List(ctx, "t1")
	if len(ms) != 1 || ms[0].ID != SetupReadsCardID("grt_1") {
		t.Fatalf("Cards: %+v", ms)
	}
	for _, g := range ms[0].Grants {
		want := ""
		if g.Action == "other_list" {
			want = "read"
		}
		if g.Kind != want || (want != "" && g.KindFrom != "person") {
			t.Errorf("%s: kind %q from %q, want %q from the person", g.Action, g.Kind, g.KindFrom, want)
		}
	}
	// The picked tool is opened for every call, so the Card's count answers
	// it (mandate.CountedOpening); the tool with no pick is left unopened.
	for _, g := range ms[0].Grants {
		opened := len(g.Opens) == 1 && g.Opens[0].Class == mandate.ClassIrreversible && g.Opens[0].Argument == ""
		if opened != (g.Action == "other_list") {
			t.Errorf("%s: opens %+v", g.Action, g.Opens)
		}
	}
	call := mandate.Request{Subject: "setup", Domain: "gateway", DomainID: ms[0].DomainID, EntityState: "requested", Action: "other_list", Class: mandate.ClassIrreversible, K4: true}
	// The preview showed the Card the approve issued: the same openings.
	for _, g := range ms[0].Grants {
		var shown []mandate.Opening
		if b, err := json.Marshal(previewOpens[g.Action]); err == nil {
			_ = json.Unmarshal(b, &shown)
		}
		if len(shown) != len(g.Opens) || len(shown) > 0 && shown[0].Class != g.Opens[0].Class {
			t.Errorf("%s: the preview opened %v, the approve %+v", g.Action, previewOpens[g.Action], g.Opens)
		}
	}
	if !mandate.CountedOpening(ms, call, now) {
		t.Error("the person's read doesn't let Setup's Card answer other_list by its count")
	}
	if mandate.CountedOpening(ms, mandate.Request{Subject: "setup", Domain: "gateway", DomainID: ms[0].DomainID, EntityState: "requested", Action: "list_accounts", Class: mandate.ClassIrreversible, K4: true}, now) {
		t.Error("a tool with no pick is answered by the count")
	}
	// The same approve again: refused, the Card as it was.
	if code := ask("ra_1", good, goodMsg, goodSig, nil); code != http.StatusForbidden {
		t.Errorf("the same approve again: %d, want 403", code)
	}
	// A re-ask with no kinds takes the approval key too: the device's signing
	// key alone, or a tap inside an open window, approves no re-ask.
	plainBody := body("ra_3", nil, nil)
	for name, c := range map[string]struct{ msg, sig string }{
		"the device key alone":                   {message(plainBody, ""), sign(dk, message(plainBody, ""))},
		"a tap inside an open window":            {message(plainBody, win.ID), sign(dk, message(plainBody, win.ID))},
		"the approval key inside an open window": {message(plainBody, win.ID), sign(ak, message(plainBody, win.ID))},
	} {
		rec := do(t, mux, connector, http.MethodPost, "/v1/me/setup-reads", map[string]any{"agent": "setup", "grant": "grt_1", "tools": asked,
			"reask": "ra_3", "approval": map[string]string{"device_id": dev.ID, "message": c.msg, "body": plainBody, "signature": c.sig}})
		// The phones answer critical_key_required by asking for the fingerprint or
		// face, and its own reason, since nothing was lowered: never the picks' "a kind you lower".
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errReaskCriticalKey) {
			t.Errorf("a re-ask with no kinds, %s: %d %s, want 403 %q", name, rec.Code, rec.Body.String(), errReaskCriticalKey)
		}
	}
	// With the approval key, it re-issues the Card as before.
	if code := ask("ra_3", plainBody, message(plainBody, ""), sign(ak, message(plainBody, "")), nil); code != http.StatusCreated {
		t.Errorf("a re-ask with no kinds, by the approval key: %d, want 201", code)
	}
	if ms, _ := store.List(ctx, "t1"); len(ms) != 1 || ms[0].Grants[0].Kind != "" && ms[0].Grants[1].Kind != "" {
		t.Errorf("re-issued with no kinds: %+v", ms)
	}
	// Each re-ask's revision says which re-ask it answered, by the digest the
	// approval key signed, and the statement shows it: re-ask 1, then re-ask 3.
	rec := do(t, mux, person, http.MethodGet, "/v1/me/mandates/"+SetupReadsCardID("grt_1")+"/statement", nil)
	var st struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("statement: %d %s", rec.Code, rec.Body.String())
	}
	var reasks []string
	for _, rv := range st.Revisions {
		s, _ := rv["reask"].(string)
		reasks = append(reasks, s)
	}
	slices.Sort(reasks)
	want := []string{setupReadsAskDigest("t1", "grt_1", asked, "ra_1"), setupReadsAskDigest("t1", "grt_1", asked, "ra_3")}
	slices.Sort(want)
	if !slices.Equal(reasks, want) {
		t.Errorf("the statement's re-asks: %q, want %q", reasks, want)
	}
}

// The re-ask's digest binds the account, the connection, the tools asked
// (in any order) and the re-ask's id: change any one and it's another.
func TestASetupReadsReasksDigestBindsWhatItAsks(t *testing.T) {
	base := setupReadsAskDigest("t1", "grt_1", []string{"a", "b"}, "ra_1")
	if setupReadsAskDigest("t1", "grt_1", []string{"b", "a"}, "ra_1") != base {
		t.Error("the tools' order changes the digest")
	}
	for name, d := range map[string]string{
		"account":    setupReadsAskDigest("t2", "grt_1", []string{"a", "b"}, "ra_1"),
		"connection": setupReadsAskDigest("t1", "grt_2", []string{"a", "b"}, "ra_1"),
		"tools":      setupReadsAskDigest("t1", "grt_1", []string{"a"}, "ra_1"),
		"re-ask":     setupReadsAskDigest("t1", "grt_1", []string{"a", "b"}, "ra_2"),
	} {
		if d == base {
			t.Errorf("another %s, the same digest", name)
		}
	}
	_ = tooloutcome.ToolClass{}
}

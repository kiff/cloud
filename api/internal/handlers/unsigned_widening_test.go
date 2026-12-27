package handlers

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// The widening rule holds for every session, not only a tap inside an
// approval window: a session or key with no device (a browser's, an account
// key, a test session) issues or reissues a Card only if it widens nothing.
// An opening (money, irreversible, delete), a higher limit, a new grant or a
// Card beside one in force answers critical_key_required and changes
// nothing. The phone's approval key, behind its fingerprint, issues each of
// them. With the real handler behind the real route policy.
func TestAWideningWithoutTheApprovalKeyIsRefused(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	approvalKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	deviceKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der := func(k *ecdsa.PrivateKey) []byte { b, _ := x509.MarshalPKIXPublicKey(&k.PublicKey); return b }
	keyless := map[string]auth.Identity{
		"the owner, no device": {Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, Roles: []string{"tenant_owner"}},
		"an admin's session":   {Subject: "user-adm", Tenant: "tenant-1", Method: auth.MethodSession, MemberRole: "admin", Roles: []string{"tenant_admin"}},
	}
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, Roles: []string{"tenant_owner"},
		DeviceKey: der(deviceKey), DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: der(approvalKey)}

	type grant struct {
		action string
		opens  []string
		kind   string
	}
	cardOf := func(id string, limit int, grants ...grant) []byte {
		var gs []map[string]any
		for _, g := range grants {
			m := map[string]any{"action": g.action}
			if g.kind != "" {
				m["kind"] = g.kind
			}
			var opens []map[string]any
			for _, class := range g.opens {
				opens = append(opens, map[string]any{"class": class})
			}
			if opens != nil {
				m["opens"] = opens
			}
			gs = append(gs, m)
		}
		b, _ := json.Marshal(map[string]any{"id": id, "subject": "agent-a", "domain": "refund-control", "grants": gs,
			"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": limit, "window": "calendar_day"}}})
		return b
	}
	opening := func(class string) grant { return grant{"AUTO_REFUND", []string{class}, ""} }
	kinded := func(kind string) grant { return grant{action: "AUTO_REFUND", kind: kind} }
	refund := grant{action: "AUTO_REFUND"}

	for _, tc := range []struct {
		label string
		first []byte // the Card in force before, if any
		next  []byte
	}{
		{"a reissue that opens irreversible", cardOf("card-w", 500000, refund), cardOf("card-w", 500000, opening("irreversible"))},
		{"a reissue that opens money", cardOf("card-w", 500000, refund), cardOf("card-w", 500000, opening("money"))},
		{"a reissue that opens delete", cardOf("card-w", 500000, refund), cardOf("card-w", 500000, opening("delete"))},
		{"a reissue that raises a limit", cardOf("card-w", 500000, refund), cardOf("card-w", 900000, refund)},
		{"a reissue that only lowers a kind", cardOf("card-w", 500000, kinded("irreversible")), cardOf("card-w", 500000, kinded("write"))},
		{"a reissue that signs a kind where none was", cardOf("card-w", 500000, refund), cardOf("card-w", 500000, kinded("write"))},
		{"a reissue that drops a kind", cardOf("card-w", 500000, kinded("delete")), cardOf("card-w", 500000, refund)},
		{"a Card beside one in force that ends on a day", cardOf("card-w", 500000, refund), bytes.Replace(cardOf("card-x", 100, refund), []byte(`{`), []byte(`{"valid_until":"2026-12-31T00:00:00Z",`), 1)},
		{"a first Card that opens irreversible", nil, cardOf("card-w", 500000, opening("irreversible"))},
		{"a first Card that opens money", nil, cardOf("card-w", 500000, opening("money"))},
	} {
		for who, id := range keyless {
			t.Run(who+"/"+tc.label, func(t *testing.T) {
				t.Parallel()
				store := mandate.NewMemoryStore()
				store.SetClock(func() time.Time { return now })
				inner := http.NewServeMux()
				NewMandatesHandler(store, stubDomainSource{yaml: mandateDomainYAML}, WithMandatesClock(func() time.Time { return now })).Register(inner)
				policed := auth.DefaultRoutePolicy().WithWindows(auth.NewMemoryWindowStore()).WithClock(func() time.Time { return now }).Wrap(inner)
				post := func(as auth.Identity, body []byte, header string) (int, string) {
					req := httptest.NewRequest(http.MethodPost, "/v1/me/mandates", bytes.NewReader(body))
					if header != "" {
						req.Header.Set(auth.DeviceSignatureHeader, header)
					}
					rec := httptest.NewRecorder()
					policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), as)))
					return rec.Code, rec.Body.String()
				}
				if tc.first != nil {
					if code, body := post(id, tc.first, ""); code != http.StatusCreated {
						t.Fatalf("a first Card that opens nothing, from the same session: %d %s", code, body)
					}
				}
				before, _ := store.List(t.Context(), "tenant-1")
				code, body := post(id, tc.next, "")
				after, _ := store.List(t.Context(), "tenant-1")
				if code != http.StatusForbidden || !bytes.Contains([]byte(body), []byte(`"error":"critical_key_required"`)) || !bytes.Contains([]byte(body), []byte(`"widens"`)) {
					t.Fatalf("with no device: %d %s, want 403 critical_key_required with what widens", code, body)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("a refused widening changed the Cards:\nbefore %+v\nafter  %+v", before, after)
				}
				// The phone's approval key, behind its fingerprint, issues it.
				ts := now.Format(time.RFC3339)
				digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, "/v1/me/mandates", tc.next, ts))
				sig, _ := ecdsa.SignASN1(rand.Reader, approvalKey, digest[:])
				if code, body := post(phone, tc.next, "t="+ts+",v1="+base64.StdEncoding.EncodeToString(sig)); code != http.StatusCreated {
					t.Fatalf("signed with the approval key: %d %s", code, body)
				}
			})
		}
	}
}

// What widens nothing a session with no device still does: a first Card that
// opens nothing, a reissue that lowers a limit or keeps the Card as it is.
func TestASessionWithNoDeviceStillNarrowsACard(t *testing.T) {
	t.Parallel()
	mux, store := titleServer(t)
	cardAt := func(limit int) map[string]any {
		return map[string]any{"id": "card-n", "subject": "agent-a", "domain": "refund-control", "grants": []map[string]any{{"action": "AUTO_REFUND"}},
			"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": limit, "window": "calendar_day"}}}
	}
	for _, step := range []struct {
		label string
		limit int
	}{{"a first Card that opens nothing", 500000}, {"the same Card again", 500000}, {"a lower limit", 100000}} {
		if rr := do(t, mux, owner(), http.MethodPost, "/v1/me/mandates", cardAt(step.limit)); rr.Code != http.StatusCreated {
			t.Fatalf("%s, with no device: %d %s", step.label, rr.Code, rr.Body.String())
		}
	}
	ms, _ := store.List(t.Context(), "t1")
	if len(ms) != 1 || ms[0].Aggregates[0].Limit != 100000 {
		t.Fatalf("the Card after narrowing it: %+v", ms)
	}
}

// A draft follows the same rule. Submitted by a session with no device, one
// that widens a Card in force isn't confirmed: it waits, as a draft does, for
// the owner's fingerprint. Its confirm from such a session answers
// critical_key_required and changes nothing; the approval key confirms it. A
// draft that only narrows is confirmed at once, as before.
func TestADraftThatWidensWaitsForTheApprovalKey(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t)
	r.startRae() // rae-refund, up to €150 a refund, signed with the approval key
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}})
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if rr.Code != http.StatusCreated || d["status"] != "draft" || r.perActionMax("rae-refund") != 15000 {
		t.Fatalf("a widening draft submitted with no device: %d %v, limit %d", rr.Code, d, r.perActionMax("rae-refund"))
	}
	confirm := map[string]string{"version": d["version"].(string)}
	path := "/v1/me/agent-drafts/" + d["id"].(string) + "/confirm"
	if rr := do(t, r.mux, admin(), http.MethodPost, path, confirm); rr.Code != http.StatusForbidden || !bytes.Contains(rr.Body.Bytes(), []byte(`"error":"critical_key_required"`)) ||
		r.perActionMax("rae-refund") != 15000 {
		t.Fatalf("its confirm with no device: %d %s, limit %d", rr.Code, rr.Body.String(), r.perActionMax("rae-refund"))
	}
	if rr := do(t, r.mux, admin(), http.MethodPost, path, map[string]any{"version": d["version"], "as": "trial"}); rr.Code != http.StatusForbidden {
		t.Fatalf("trying it with no device: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path, confirm); rr.Code != http.StatusOK || r.perActionMax("rae-refund") != 30000 {
		t.Fatalf("its confirm with the approval key: %d %s, limit %d", rr.Code, rr.Body.String(), r.perActionMax("rae-refund"))
	}
	rr = do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 10000)}})
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if rr.Code != http.StatusCreated || d["status"] != "confirmed" || r.perActionMax("rae-refund") != 10000 {
		t.Fatalf("a narrowing draft with no device: %d %v, limit %d", rr.Code, d, r.perActionMax("rae-refund"))
	}
}

// A phone's session from before approval modes holds no approval key and
// approves with its device key, as it always has (auth.HeldToApprovalKey):
// its device key's signature, outside any window, widens a Card. Nothing
// else reaches that allowance: a session that has an approval key (or a
// passkey, or a key in software), a tap inside a window, and a session or
// key with no device.
func TestOnlyAnOldPhoneSessionWidensWithItsDeviceKey(t *testing.T) {
	t.Parallel()
	device := []byte("device-key")
	old := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, DeviceKey: device}
	withApproval := old
	withApproval.ApprovalKey = []byte("approval-key")
	withPasskey := old
	withPasskey.ApprovalMode = auth.ApprovalModePasskey
	inSoftware := old
	inSoftware.KeyStore = auth.KeyStoreSoftware
	keyless := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper}
	byDevice := &auth.SignedWith{Key: auth.KeyDevice}
	for _, tc := range []struct {
		label string
		id    auth.Identity
		with  *auth.SignedWith
		want  bool
	}{
		{"an old phone session, signed with its device key", old, byDevice, true},
		{"an old phone session, unsigned", old, nil, false},
		{"an old phone session, a tap inside a window", old, &auth.SignedWith{Key: auth.KeyDevice, Window: "win-1"}, false},
		{"a session with an approval key, signed with its device key", withApproval, byDevice, false},
		{"a session that approves with a passkey, signed with its device key", withPasskey, byDevice, false},
		{"a session whose key is in software, signed with its device key", inSoftware, byDevice, false},
		{"a session with no device, said to be signed with a device key", keyless, byDevice, false},
		{"a session with an approval key, signed with it", withApproval, &auth.SignedWith{Key: auth.KeyCritical}, true},
	} {
		r := httptest.NewRequest(http.MethodPost, "/v1/me/mandates", nil)
		ctx := auth.WithIdentity(r.Context(), tc.id)
		if tc.with != nil {
			ctx = auth.WithSignedWith(ctx, *tc.with)
		}
		if got := criticallySigned(r.WithContext(ctx)); got != tc.want {
			t.Errorf("%s: criticallySigned %v, want %v", tc.label, got, tc.want)
		}
	}
}

// The same, through the real route policy: an old phone session's device key
// issues a Card that opens money; a session with an approval key can't do it
// with its device key alone.
func TestAnOldPhoneSessionStillWidensThroughThePolicy(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	deviceKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approvalKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der := func(k *ecdsa.PrivateKey) []byte { b, _ := x509.MarshalPKIXPublicKey(&k.PublicKey); return b }
	old := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, Roles: []string{"tenant_owner"},
		DeviceKey: der(deviceKey), DeviceSessionID: "sess-old", DeviceID: "dev_old"}
	current := old
	current.DeviceSessionID, current.DeviceID, current.ApprovalKey = "sess-new", "dev_new", der(approvalKey)
	card, _ := json.Marshal(map[string]any{"id": "card-m", "subject": "agent-a", "domain": "refund-control",
		"grants":     []map[string]any{{"action": "AUTO_REFUND", "opens": []map[string]any{{"class": "money"}}}},
		"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": 500000, "window": "calendar_day"}}})
	for _, tc := range []struct {
		label string
		id    auth.Identity
		want  int
	}{
		{"an old phone session", old, http.StatusCreated},
		{"a session with an approval key", current, http.StatusForbidden},
	} {
		store := mandate.NewMemoryStore()
		store.SetClock(func() time.Time { return now })
		inner := http.NewServeMux()
		NewMandatesHandler(store, stubDomainSource{yaml: mandateDomainYAML}, WithMandatesClock(func() time.Time { return now })).Register(inner)
		policed := auth.DefaultRoutePolicy().WithWindows(auth.NewMemoryWindowStore()).WithClock(func() time.Time { return now }).Wrap(inner)
		ts := now.Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, "/v1/me/mandates", card, ts))
		sig, _ := ecdsa.SignASN1(rand.Reader, deviceKey, digest[:])
		req := httptest.NewRequest(http.MethodPost, "/v1/me/mandates", bytes.NewReader(card))
		req.Header.Set(auth.DeviceSignatureHeader, "t="+ts+",v1="+base64.StdEncoding.EncodeToString(sig))
		rec := httptest.NewRecorder()
		policed.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), tc.id)))
		if rec.Code != tc.want {
			t.Errorf("%s, a money Card signed with the device key: %d %s, want %d", tc.label, rec.Code, rec.Body.String(), tc.want)
		}
		if ms, _ := store.List(t.Context(), "tenant-1"); (len(ms) == 1) != (tc.want == http.StatusCreated) {
			t.Errorf("%s: the Cards after: %+v", tc.label, ms)
		}
	}
}

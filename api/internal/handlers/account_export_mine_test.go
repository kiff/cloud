package handlers_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/tenant"
)

// mineRig serves GET /v1/me/export/mine over memory stores holding two
// people's answers and devices on one account, and a third person's on
// another.
type mineRig struct {
	aliceKey []byte
	answers  *membership.MemoryStore
	devices  *auth.MemoryDeviceStore
	tenant   string
	other    string
}

const (
	mineSignature = "SIGNATURE-OF-ALICES-ANSWER"
	mineMessage   = "kiff.answer.v1\nexc-alice-1\napprove"
)

// mineKey is a fresh P-256 public key (SPKI DER), as a device holds.
func mineKey(t *testing.T) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func newMineRig(t *testing.T) *mineRig {
	t.Helper()
	ctx := context.Background()
	r := &mineRig{aliceKey: mineKey(t), answers: membership.NewMemoryStore(), devices: auth.NewMemoryDeviceStore(), tenant: "ten-mine", other: "ten-else"}
	at := func(min int) time.Time { return time.Date(2026, 12, 9, 10, min, 0, 0, time.UTC) }
	for _, a := range []membership.HoldAnswer{
		{TenantID: r.tenant, HoldID: "exc-alice-1", Answer: "approve_once", Answerer: "alice", Role: membership.RoleApprover, At: at(1),
			Device: &membership.DeviceProof{Name: "Alice's Pixel", KeyID: "dev_alice_1", PublicKey: r.aliceKey, Message: mineMessage, Signature: mineSignature}},
		{TenantID: r.tenant, HoldID: "exc-alice-2", Answer: "reject", Answerer: "alice", Role: membership.RoleAdmin, SeparationOfDuties: true, At: at(5)},
		{TenantID: r.tenant, HoldID: "exc-bob-1", Answer: "approve_once", Answerer: "bob", Role: membership.RoleApprover, At: at(3)},
		{TenantID: r.other, HoldID: "exc-alice-else", Answer: "approve_once", Answerer: "alice", Role: membership.RoleAdmin, At: at(4)},
	} {
		if err := r.answers.RecordHoldAnswer(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	removed := at(30)
	for _, d := range []auth.ApprovalDevice{
		{ID: "dev_alice_1", Tenant: r.tenant, Subject: "alice", Name: "Alice's Pixel", Platform: "android", PublicKey: r.aliceKey, HasApprovalKey: true, CreatedAt: at(0)},
		{ID: "dev_alice_old", Tenant: r.tenant, Subject: "alice", Name: "Alice's old iPhone", Platform: "ios", PublicKey: mineKey(t), CreatedAt: at(-50)},
		{ID: "dev_bob", Tenant: r.tenant, Subject: "bob", Name: "Bob's Mac", Platform: "macos", PublicKey: mineKey(t), CreatedAt: at(2)},
		{ID: "dev_alice_else", Tenant: r.other, Subject: "alice", Name: "Alice elsewhere", Platform: "windows", PublicKey: mineKey(t), CreatedAt: at(3)},
	} {
		if err := r.devices.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.devices.Revoke(ctx, "dev_alice_old", removed); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *mineRig) get(t *testing.T, id auth.Identity) (int, string) {
	t.Helper()
	h := handlers.NewAccountHandler(tenant.NewMemoryStore(), auth.NewMemoryAPIKeyStore(), receipt.NewMemoryStore()).
		WithExportMine(r.answers, r.devices)
	inner := http.NewServeMux()
	h.Register(inner)
	rec := httptest.NewRecorder()
	withFakeIdentity(inner, id).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/export/mine", nil))
	return rec.Code, rec.Body.String()
}

type mineBody struct {
	SchemaVersion string `json:"schema_version"`
	Subject       string `json:"subject"`
	Answers       []struct {
		HoldID             string    `json:"hold_id"`
		Answer             string    `json:"answer"`
		Role               string    `json:"role"`
		SeparationOfDuties bool      `json:"separation_of_duties"`
		Signed             bool      `json:"signed"`
		Device             string    `json:"device"`
		DeviceID           string    `json:"device_id"`
		At                 time.Time `json:"at"`
	} `json:"answers"`
	Devices []struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		Platform  string     `json:"platform"`
		RemovedAt *time.Time `json:"removed_at"`
	} `json:"devices"`
	Truncated *struct {
		Answers bool `json:"answers"`
		Limit   int  `json:"limit"`
	} `json:"truncated"`
}

// A viewer's own part: only the holds they answered and their own devices on
// this account, removed ones too, newest first; nobody else's, nothing from
// another account, and no key or signature.
func TestExportMine_OnlyThePersonsOwn(t *testing.T) {
	r := newMineRig(t)
	code, raw := r.get(t, auth.Identity{Tenant: r.tenant, Subject: "alice", Method: auth.MethodSession, MemberRole: membership.RoleViewer})
	if code != http.StatusOK {
		t.Fatalf("status %d, body %s", code, raw)
	}
	var got mineBody
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != handlers.ExportMineSchemaVersion || got.Subject != "alice" {
		t.Fatalf("schema %q subject %q", got.SchemaVersion, got.Subject)
	}
	var holds []string
	for _, a := range got.Answers {
		holds = append(holds, a.HoldID)
	}
	if strings.Join(holds, ",") != "exc-alice-2,exc-alice-1" {
		t.Fatalf("answers %v, want alice's two on this account, newest first", holds)
	}
	signed, unsigned := got.Answers[1], got.Answers[0]
	if !signed.Signed || signed.Device != "Alice's Pixel" || signed.DeviceID != "dev_alice_1" || signed.Answer != "approve_once" || signed.Role != "approver" {
		t.Errorf("signed answer %+v", signed)
	}
	if unsigned.Signed || unsigned.Device != "" || !unsigned.SeparationOfDuties || unsigned.Role != "admin" || unsigned.Answer != "reject" {
		t.Errorf("unsigned answer %+v", unsigned)
	}
	var devs []string
	for _, d := range got.Devices {
		devs = append(devs, d.ID)
	}
	if strings.Join(devs, ",") != "dev_alice_1,dev_alice_old" {
		t.Fatalf("devices %v, want alice's two on this account, newest first", devs)
	}
	if got.Devices[0].RemovedAt != nil || got.Devices[1].RemovedAt == nil || got.Devices[1].Platform != "ios" {
		t.Errorf("devices %+v: the removed one says when", got.Devices)
	}
	if got.Truncated != nil {
		t.Errorf("truncated %+v on a short list", got.Truncated)
	}
	for _, secret := range []string{base64.StdEncoding.EncodeToString(r.aliceKey), mineSignature, "kiff.answer.v1",
		"bob", "exc-alice-else", "dev_alice_else", "Alice elsewhere", "public_key", "signature"} {
		if strings.Contains(raw, secret) {
			t.Errorf("the export carries %q:\n%s", secret, raw)
		}
	}
}

// Bob, on the same account, gets his and none of Alice's.
func TestExportMine_EachPersonTheirOwn(t *testing.T) {
	r := newMineRig(t)
	code, raw := r.get(t, auth.Identity{Tenant: r.tenant, Subject: "bob", Method: auth.MethodDeveloper, MemberRole: membership.RoleApprover})
	if code != http.StatusOK {
		t.Fatalf("status %d, body %s", code, raw)
	}
	var got mineBody
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Answers) != 1 || got.Answers[0].HoldID != "exc-bob-1" || len(got.Devices) != 1 || got.Devices[0].ID != "dev_bob" {
		t.Fatalf("bob's part %+v", got)
	}
	if strings.Contains(raw, "alice") {
		t.Errorf("bob's part names alice:\n%s", raw)
	}
}

// A key isn't a person: refused, even an admin one.
func TestExportMine_KeyRefused(t *testing.T) {
	r := newMineRig(t)
	code, raw := r.get(t, auth.Identity{Tenant: r.tenant, Subject: "alice", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"admin"},
		Metadata: map[string]string{"api_key_id": "alice"}})
	if code != http.StatusForbidden || strings.Contains(raw, "exc-alice") {
		t.Fatalf("a key: %d %s, want 403 with nothing of hers", code, raw)
	}
	if code, _ := r.get(t, auth.Identity{Subject: "alice", Method: auth.MethodSession}); code != http.StatusUnauthorized {
		t.Fatalf("no account: %d, want 401", code)
	}
}

// Past the cap it says so, and keeps the newest.
func TestExportMine_SaysWhenCutShort(t *testing.T) {
	defer handlers.SetExportCapForTest(3)()
	r := newMineRig(t)
	for i := 0; i < 4; i++ {
		if err := r.answers.RecordHoldAnswer(context.Background(), membership.HoldAnswer{TenantID: r.tenant, HoldID: fmt.Sprintf("exc-more-%d", i),
			Answer: "approve_once", Answerer: "alice", At: time.Date(2026, 12, 9, 11, i, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	_, raw := r.get(t, auth.Identity{Tenant: r.tenant, Subject: "alice", Method: auth.MethodSession, MemberRole: membership.RoleViewer})
	var got mineBody
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Answers) != 3 || got.Answers[0].HoldID != "exc-more-3" || got.Truncated == nil || !got.Truncated.Answers || got.Truncated.Limit != 3 {
		t.Fatalf("cut short: %+v", got)
	}
}

// Exactly at the cap nothing was left out, so it doesn't say cut short:
// the rig's two answers of alice's and one more.
func TestExportMine_AtTheCapIsWhole(t *testing.T) {
	defer handlers.SetExportCapForTest(3)()
	r := newMineRig(t)
	for i := 0; i < 1; i++ {
		if err := r.answers.RecordHoldAnswer(context.Background(), membership.HoldAnswer{TenantID: r.tenant, HoldID: fmt.Sprintf("exc-at-%d", i),
			Answer: "approve_once", Answerer: "alice", At: time.Date(2026, 12, 9, 11, i, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	_, raw := r.get(t, auth.Identity{Tenant: r.tenant, Subject: "alice", Method: auth.MethodSession, MemberRole: membership.RoleViewer})
	var got mineBody
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Answers) != 3 || got.Truncated != nil || strings.Contains(raw, "truncated") {
		t.Fatalf("at the cap: %+v", got)
	}
}

// With no stores wired, both lists are empty, never null.
func TestExportMine_NoStoresEmptyLists(t *testing.T) {
	h := handlers.NewAccountHandler(tenant.NewMemoryStore(), nil, nil)
	inner := http.NewServeMux()
	h.Register(inner)
	rec := httptest.NewRecorder()
	withFakeIdentity(inner, auth.Identity{Tenant: "t", Subject: "s", Method: auth.MethodSession}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/export/mine", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"answers": []`) || !strings.Contains(rec.Body.String(), `"devices": []`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// leakyMine is a store that returns rows that aren't the asker's: the
// handler sends only theirs, whatever a store returns.
type leakyMine struct{}

func (leakyMine) HoldAnswersBy(_ context.Context, tenantID, answerer string, _ int) ([]membership.HoldAnswer, error) {
	return []membership.HoldAnswer{
		{TenantID: tenantID, HoldID: "exc-own", Answer: "reject", Answerer: answerer},
		{TenantID: tenantID, HoldID: "exc-someone-else", Answer: "reject", Answerer: "mallory"},
		{TenantID: "ten-other", HoldID: "exc-other-account", Answer: "reject", Answerer: answerer},
	}, nil
}

func (leakyMine) ListBySubject(_ context.Context, tenantID, subject string) ([]auth.ApprovalDevice, error) {
	return []auth.ApprovalDevice{
		{ID: "dev_own", Tenant: tenantID, Subject: subject},
		{ID: "dev_someone_else", Tenant: tenantID, Subject: "mallory"},
		{ID: "dev_other_account", Tenant: "ten-other", Subject: subject},
	}, nil
}

func TestExportMine_OnlyOwnRowsWhateverTheStore(t *testing.T) {
	h := handlers.NewAccountHandler(tenant.NewMemoryStore(), nil, nil).WithExportMine(leakyMine{}, leakyMine{})
	inner := http.NewServeMux()
	h.Register(inner)
	rec := httptest.NewRecorder()
	withFakeIdentity(inner, auth.Identity{Tenant: "ten-mine", Subject: "alice", Method: auth.MethodSession}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/export/mine", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "exc-own") || !strings.Contains(body, "dev_own") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	for _, leak := range []string{"exc-someone-else", "exc-other-account", "dev_someone_else", "dev_other_account", "mallory"} {
		if strings.Contains(body, leak) {
			t.Errorf("the export carries %q:\n%s", leak, body)
		}
	}
}

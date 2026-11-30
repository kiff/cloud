package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/purchase"
)

type fakeMerchants struct {
	asks    []purchase.MerchantAsk
	allowed map[string]string
}

func (f *fakeMerchants) MerchantAsks(context.Context, string) ([]purchase.MerchantAsk, error) {
	var out []purchase.MerchantAsk
	for _, a := range f.asks {
		if _, done := f.allowed[a.ID]; !done {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeMerchants) MerchantAsk(_ context.Context, _, id string) (purchase.MerchantAsk, error) {
	for _, a := range f.asks {
		if _, done := f.allowed[a.ID]; a.ID == id && !done {
			return a, nil
		}
	}
	return purchase.MerchantAsk{}, purchase.ErrNoAsk
}

func (f *fakeMerchants) AllowMerchant(_ context.Context, _, id, by string) error {
	if _, err := f.MerchantAsk(context.Background(), "", id); err != nil {
		return err
	}
	f.allowed[id] = by
	return nil
}

// Invariant: a shop's new merchant account is allowed only by a person who manages the Cards, signing the ask's own line with this device's approval key
// Category: authority
// Attack: an agent's key, a viewer, a device without an approval key, a signature over another ask or another shop, an old signature, or a second allow adds a merchant account the owner never approved
// Refused: the list shows each pending ask with KIFF's words and the line to sign; only an admin's (or cards.manage) fresh approval-key signature over that line, with its time, allows it, once; everything else is refused and nothing is added
func TestAShopsNewMerchantAccountIsAllowedOnlyByTheOwnersSignedYes(t *testing.T) {
	const tenant = "t_acme"
	ask := purchase.MerchantAsk{ID: "pma_1", Key: purchase.MerchantKey{Site: "papeterie-lumiere.example", Seller: "papeterie lumiere"},
		Merchant: purchase.MerchantID{NetworkID: "NET-999", Acquirer: "ACQ-9"}, Descriptor: "PAPETERIE LUMIERE MARKETPLACE", CaseID: "pc_1", Version: 1, State: purchase.AskPending}
	other := ask
	other.ID, other.Merchant.NetworkID = "pma_2", "NET-777"
	store := &fakeMerchants{asks: []purchase.MerchantAsk{ask, other}, allowed: map[string]string{}}
	mux := http.NewServeMux()
	(&PurchaseMerchants{Store: store, Tenants: purchase.ParseTenants(purchase.AllTenants)}).Register(mux)

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	person := func(role membership.Role, approval []byte) auth.Identity {
		return auth.Identity{Subject: "ada", Tenant: tenant, Method: auth.MethodDeveloper, MemberRole: role,
			Roles: membership.IdentityRoles(role), DeviceID: "dev_1", DeviceKey: []byte{1}, ApprovalKey: approval}
	}
	sign := func(k *ecdsa.PrivateKey, line string, at time.Time) map[string]any {
		signedAt := at.UTC().Format(time.RFC3339)
		d := sha256.Sum256([]byte(line + "\n" + signedAt))
		sig, _ := ecdsa.SignASN1(rand.Reader, k, d[:])
		return map[string]any{"signature": map[string]string{"signed_at": signedAt, "value": base64.StdEncoding.EncodeToString(sig)}}
	}
	admin := person(membership.RoleAdmin, der)

	// The list: each pending ask, its words and its line.
	rr := do(t, mux, admin, http.MethodGet, "/v1/me/purchase-merchants", nil)
	var listed struct {
		Asks []struct {
			ID    string            `json:"id"`
			Line  string            `json:"line"`
			Words map[string]string `json:"words"`
		} `json:"asks"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &listed)
	line := purchase.AllowLine(tenant, ask)
	if rr.Code != http.StatusOK || len(listed.Asks) != 2 || listed.Asks[0].Line != line || line != "merchant:t_acme:pma_1:papeterie-lumiere.example:papeterie lumiere:NET-999:ACQ-9" ||
		!strings.Contains(listed.Asks[0].Words["statement"], "PAPETERIE LUMIERE MARKETPLACE") || listed.Asks[0].Words["allow"] == "" {
		t.Fatalf("the list: %d %s", rr.Code, rr.Body.String())
	}

	now := time.Now()
	for name, c := range map[string]struct {
		id   auth.Identity
		body map[string]any
		want int
	}{
		"an agent's key":         {auth.Identity{Subject: "agt", Tenant: tenant, AgentID: "agt_1", APIKey: true, Method: auth.MethodAPIKey}, sign(key, line, now), http.StatusForbidden},
		"a viewer":               {person(membership.RoleViewer, der), sign(key, line, now), http.StatusForbidden},
		"no approval key":        {person(membership.RoleAdmin, nil), sign(key, line, now), http.StatusForbidden},
		"another key":            {admin, sign(stranger, line, now), http.StatusForbidden},
		"another ask's line":     {admin, sign(key, purchase.AllowLine(tenant, other), now), http.StatusForbidden},
		"another account's line": {admin, sign(key, purchase.AllowLine("t_other", ask), now), http.StatusForbidden},
		"an old signature":       {admin, sign(key, line, now.Add(-11*time.Minute)), http.StatusBadRequest},
		"no signature":           {admin, map[string]any{}, http.StatusBadRequest},
	} {
		if rr := do(t, mux, c.id, http.MethodPost, "/v1/me/purchase-merchants/pma_1/allow", c.body); rr.Code != c.want {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body.String())
		}
	}
	if len(store.allowed) != 0 {
		t.Fatalf("allowed by a refused request: %v", store.allowed)
	}
	// The owner's yes: allowed once, by them; again, nothing is pending.
	if rr := do(t, mux, admin, http.MethodPost, "/v1/me/purchase-merchants/pma_1/allow", sign(key, line, now)); rr.Code != http.StatusOK || store.allowed["pma_1"] != "ada" {
		t.Fatalf("the owner's yes: %d %s %v", rr.Code, rr.Body.String(), store.allowed)
	}
	if rr := do(t, mux, admin, http.MethodPost, "/v1/me/purchase-merchants/pma_1/allow", sign(key, line, now)); rr.Code != http.StatusNotFound {
		t.Fatalf("allowed twice: %d", rr.Code)
	}
}

// The merchant ask as purchase.json declares it: KIFF's words and the line the approval key signs are exactly the
// contract's, so every app draws and signs the same bytes.
func TestTheMerchantAskIsTheContracts(t *testing.T) {
	raw, err := os.ReadFile("../purchase/testdata/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MerchantAsk struct {
			Value struct {
				purchase.MerchantAsk
				Line  string            `json:"line"`
				Words map[string]string `json:"words"`
			} `json:"value"`
			SignedBytes string `json:"signed_bytes"`
		} `json:"merchant_ask"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	v := doc.MerchantAsk.Value
	if line := purchase.AllowLine("t_acme", v.MerchantAsk); line != v.Line || doc.MerchantAsk.SignedBytes != line+"\n2026-11-28T09:20:00Z" {
		t.Fatalf("the line: %q, the contract's %q", line, v.Line)
	}
	if w := merchantWords(v.MerchantAsk); !reflect.DeepEqual(w, v.Words) {
		t.Fatalf("the words: %v, the contract's %v", w, v.Words)
	}
}

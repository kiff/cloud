package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: a Play purchase token never reaches the logs, even when Play can't be reached
// Category: security
// Attack: a timeout, a reset or a refused connection on Play's side made the client's error carry the request path
// and URL, both holding the purchase token, and the purchase and notification handlers logged that error whole
// Refused: the client names a failed request by its path up to /tokens/ and drops the URL from a transport error;
// the handlers' "purchase failed" and "notification failed" lines hold no token, for a pack, Solo and a voided pack
func TestAPlayTokenStaysOutOfTheLogsWhenPlayCantBeReached(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	tenants := tenant.NewMemoryStore()
	id := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "a-" + id[len(id)-10:], Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	catalog, _ := packs.LoadCatalog()
	accounts := appstore.NewMemoryAccounts()
	play, google := playstoretest.NewPlay(t, "bot.tafs.app"), playstoretest.NewGoogle(t)
	// Play's API at a port nothing listens on; its sign-in still answers, so the failure is the purchase's read.
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	client := play.Client(t).WithEndpoints(closed.URL+"/androidpublisher/v3", play.Server.URL+"/token")
	b := playstore.NewBilling(client, appstore.NewProcessor(tenants, accounts, packs.NewMemory(), catalog, billing.NewMemoryStore(), logger),
		accounts, tenants, playstore.NewMemoryPurchases(), catalog, logger)
	h := NewGoogleHandler(b, playstore.NewPushVerifier(googleAud, googleEmail).WithJWKS(google.JWKSURL()), logger)
	public, authed := http.NewServeMux(), http.NewServeMux()
	h.RegisterPublic(public)
	h.Register(authed)
	admin := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}

	packToken := "kcfmgaphmnjabdcfnbgoeegp.AO-J1OxPackTokenThatMustNeverBeLogged0123456789"
	soloToken := "hjpbbcleiiapnfkdmnhhoknf.AO-J1OzSoloTokenThatMustNeverBeLogged9876543210"
	for _, c := range []struct{ product, token string }{{"bot.tafs.pack.rayo", packToken}, {catalog.Solo.GoogleProduct, soloToken}} {
		body, _ := json.Marshal(map[string]string{"product": c.product, "purchase_token": c.token})
		if rr := serve(authed, admin, http.MethodPost, "/v1/me/billing/google/purchases", string(body), nil); rr.Code != http.StatusInternalServerError {
			t.Fatalf("%s with Play unreachable: %d %s", c.product, rr.Code, rr.Body.String())
		}
	}
	for i, push := range [][]byte{
		playstoretest.Push("m-1", map[string]any{"packageName": "bot.tafs.app",
			"voidedPurchaseNotification": map[string]any{"purchaseToken": packToken, "orderId": "GPA.1", "productType": 2, "refundType": 1}}),
		playstoretest.Push("m-2", map[string]any{"packageName": "bot.tafs.app",
			"subscriptionNotification": map[string]any{"notificationType": playstore.SubRenewed, "purchaseToken": soloToken, "subscriptionId": catalog.Solo.GoogleProduct}}),
		playstoretest.Push("m-3", map[string]any{"packageName": "bot.tafs.app",
			"oneTimeProductNotification": map[string]any{"notificationType": 1, "purchaseToken": packToken, "sku": "bot.tafs.pack.rayo"}}),
	} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/webhooks/google", bytes.NewReader(push))
		req.Header.Set("Authorization", "Bearer "+google.PushToken(googleAud, googleEmail, now))
		public.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("notification %d with Play unreachable: %d", i, rr.Code)
		}
	}

	out := logs.String()
	if strings.Count(out, "playstore: purchase failed") != 2 || strings.Count(out, "playstore: notification failed") != 3 {
		t.Fatalf("the failures weren't logged as expected:\n%s", out)
	}
	for _, token := range []string{packToken, soloToken} {
		if strings.Contains(out, token) || strings.Contains(out, token[25:]) {
			t.Fatalf("a purchase token reached the logs:\n%s", out)
		}
	}
	// The failure still says what failed: the request, without its token, and that the connection was refused.
	if !strings.Contains(out, "/purchases/products/") || !strings.Contains(out, "connection refused") {
		t.Fatalf("the failure says too little:\n%s", out)
	}
}

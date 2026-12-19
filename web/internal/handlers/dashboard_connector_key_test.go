package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// connectorRig is the keys rig with KIFF's /v1/me too, answering the signed-in person's role on the account: minted
// counts the keys the API was asked for, and roles holds the last one's roles.
func connectorRig(t *testing.T, memberRole string, meFails bool) (http.Handler, *http.Cookie, *int, *[]string) {
	t.Helper()
	minted, roles := new(int), new([]string)
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, r *http.Request) {
		if meFails {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeJSONForTest(w, http.StatusOK, map[string]any{"subject": "alice", "tenant_id": "ten-test", "member_role": memberRole})
	})
	apiMux.HandleFunc("POST /v1/keys", func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Roles []string `json:"roles"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		*minted++
		*roles = payload.Roles
		writeJSONForTest(w, http.StatusOK, map[string]any{"id": "key-1", "label": "planque", "plaintext": "kiff_live_connectorsecret"})
	})
	apiSrv := httptest.NewServer(apiMux)
	t.Cleanup(apiSrv.Close)
	apiClient, err := apiclient.NewSessionAwareWithTransport(apiSrv.URL, 0, apiSrv.Client().Transport)
	if err != nil {
		t.Fatalf("NewSessionAware: %v", err)
	}
	mgr := newTestSessionManager(t)
	dashMux := http.NewServeMux()
	handlers.NewDashboardHandler(apiClient, mgr, nil, nil).Register(dashMux)
	issue := httptest.NewRecorder()
	if err := mgr.Issue(issue, session.Session{Subject: "alice", Bearer: "session-bearer", Email: "alice@example.com",
		ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return handlers.RequireSession(mgr)(dashMux), issue.Result().Cookies()[0], minted, roles
}

// An admin's connector key asks the API for the connector role alone, and the key comes back once, never in the
// address it lands on.
func TestDashboard_AdminCreatesAConnectorKey(t *testing.T) {
	t.Parallel()
	h, c, minted, roles := connectorRig(t, "admin", false)
	rec := postKeyForm(h, c, url.Values{"label": {"planque"}, "kind": {"connector"}})
	flash := followFlashTo(t, h, c, rec, "/dashboard/keys")
	if *minted != 1 || strings.Join(*roles, ",") != "connector" {
		t.Fatalf("minted %d with roles %q, want one with connector alone", *minted, *roles)
	}
	if !strings.Contains(flash, string(session.FlashKeyRevealed)) {
		t.Errorf("the key isn't shown once: flash %s", flash)
	}
	if strings.Contains(rec.Header().Get("Location"), "connectorsecret") {
		t.Error("the key is in the address")
	}
}

// Anyone but an admin, or a role KIFF doesn't answer, mints nothing: the dashboard checks it before asking the API,
// not only by leaving the choice out of the form.
func TestDashboard_ConnectorKeyIsAnAdminsAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		role    string
		meFails bool
	}{{"member", false}, {"viewer", false}, {"", false}, {"admin", true}} {
		h, ck, minted, _ := connectorRig(t, c.role, c.meFails)
		flash := followFlashTo(t, h, ck, postKeyForm(h, ck, url.Values{"label": {"planque"}, "kind": {"connector"}}), "/dashboard/keys")
		if *minted != 0 || !strings.Contains(flash, "Only an admin can create a connector key.") {
			t.Errorf("role %q (me fails %v): minted %d, flash %s", c.role, c.meFails, *minted, flash)
		}
	}
}

// The Create form offers the connector key to an admin alone, saying it must reach planque within 15 minutes.
func TestDashboard_KeysPageOffersTheConnectorKindToAnAdmin(t *testing.T) {
	t.Parallel()
	v := freshDashboardView()
	v.Me.MemberRole = "admin"
	if body := renderKeys(t, v); !strings.Contains(body, `name="kind" value="connector"`) || !strings.Contains(body, "within 15 minutes") || !strings.Contains(body, "run its hosted browser, holding that browser") {
		t.Error("an admin isn't offered the connector key")
	}
	v.Me.MemberRole = "member"
	if body := renderKeys(t, v); strings.Contains(body, `value="connector"`) {
		t.Error("a member is offered the connector key")
	}
}

// The keys page, where a new key is shown once, is never kept by the browser's cache.
func TestDashboard_KeysPageIsNeverCached(t *testing.T) {
	t.Parallel()
	h, c, _, _ := connectorRig(t, "admin", false)
	req := httptest.NewRequest(http.MethodGet, "/dashboard/keys", nil)
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// The console is an operator's web session's, and nothing else's: every
// other way of signing in, with an operator's own subject, gets 404 on a read
// and on a write, and the write changes nothing.
func TestOpsOnlyAWebSessionReachesTheConsole(t *testing.T) {
	t.Parallel()
	refused := map[string]auth.Identity{
		"an account API key":          {Subject: opsSubject, Method: auth.MethodAPIKey, APIKey: true},
		"an agent's key":              {Subject: opsSubject, Method: auth.MethodAPIKey, APIKey: true, AgentID: "agt_1"},
		"a developer session":         {Subject: opsSubject, Method: auth.MethodDeveloper},
		"a phone's developer session": {Subject: opsSubject, Method: auth.MethodDeveloper, DeviceKey: []byte("spki"), DeviceSessionID: "ds_1", DeviceID: "dev_1"},
		"a session with a device key": {Subject: opsSubject, Method: auth.MethodSession, DeviceKey: []byte("spki")},
		"a session of a device":       {Subject: opsSubject, Method: auth.MethodSession, DeviceSessionID: "ds_1"},
		"a session naming a device":   {Subject: opsSubject, Method: auth.MethodSession, DeviceID: "dev_1"},
		"a session flagged as a key":  {Subject: opsSubject, Method: auth.MethodSession, APIKey: true},
		"a session bound to an agent": {Subject: opsSubject, Method: auth.MethodSession, AgentID: "agt_1"},
		"no method":                   {Subject: opsSubject},
		"a non-operator's session":    {Subject: tenantSubject, Method: auth.MethodSession},
	}
	for name, id := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mux, tenants, audit, _, tid := opsControlFixture(t)
			for _, path := range []string{"/v1/ops/overview", "/v1/ops/tenants", "/v1/ops/tenants/" + tid, "/v1/ops/audit"} {
				if rec := opsAs(mux, http.MethodGet, path, "", id); rec.Code != http.StatusNotFound {
					t.Errorf("GET %s: %d, want 404", path, rec.Code)
				}
			}
			if rec := opsAs(mux, http.MethodPost, "/v1/ops/tenants/"+tid+"/suspend", `{"reason":"x"}`, id); rec.Code != http.StatusNotFound {
				t.Errorf("suspend: %d, want 404", rec.Code)
			}
			if got, _ := tenants.Get(context.Background(), tid); got.Status != tenant.StatusActive {
				t.Errorf("the refused write suspended the account: %s", got.Status)
			}
			if entries, _ := audit.List(context.Background(), "", 10); len(entries) != 0 {
				t.Errorf("the refused write was audited: %d entries", len(entries))
			}
		})
	}

	// The operator's web session, as the console forwards it, reads and writes.
	mux, tenants, _, _, tid := opsControlFixture(t)
	web := auth.Identity{Subject: opsSubject, Method: auth.MethodSession}
	for _, path := range []string{"/v1/ops/overview", "/v1/ops/tenants", "/v1/ops/tenants/" + tid, "/v1/ops/audit"} {
		if rec := opsAs(mux, http.MethodGet, path, "", web); rec.Code != http.StatusOK {
			t.Errorf("web session GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := opsAs(mux, http.MethodPost, "/v1/ops/tenants/"+tid+"/suspend", `{"reason":"abuse: runaway spend"}`, web); rec.Code != http.StatusOK {
		t.Fatalf("web session suspend: %d %s", rec.Code, rec.Body)
	}
	if got, _ := tenants.Get(context.Background(), tid); got.Status != tenant.StatusSuspended {
		t.Fatalf("the web session's suspend didn't take: %s", got.Status)
	}
}

func opsAs(mux *http.ServeMux, method, path, body string, id auth.Identity) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

package thumb

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/testdb"
)

var connector = &auth.Identity{Subject: "key_planque", Tenant: "t_acme", APIKey: true, Method: auth.MethodAPIKey, Roles: []string{auth.RoleConnector}}

func register(h http.Handler, id *auth.Identity, body string) int {
	r := httptest.NewRequest(http.MethodPost, "/v1/commerce/picture-hosts", strings.NewReader(body))
	if id != nil {
		r = r.WithContext(auth.WithIdentity(r.Context(), *id))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

// Invariant: KIFF fetches a product's picture only from a host planque saw the account's own page load (row 24)
// Category: security
// Attack: a caller names any public host (or an address) for KIFF to fetch, or uses another account's page, or a page
// long gone
// Refused: only an exact host in a live registration of the calling key's own account is fetched; the answer is the
// same 422 whatever the reason
func TestAPictureComesOnlyFromAHostTheAccountsPageLoaded(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(pngOf(t, 300, 300)) })
	now := time.Unix(1_800_000_000, 0)
	hosts := &MemoryPictureHosts{}
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	h := Handler{Fetcher: f, Hosts: hosts, Now: func() time.Time { return now }}
	reg := HostsHandler{Hosts: hosts, Now: func() time.Time { return now }}
	ok := func(u string) bool { return post(h, key, `{"image_url":"`+u+`"}`).Code == http.StatusOK }

	// Two unrelated shops, each from its own page.
	if c := register(reg, connector, `{"page_host":"shop-one.test","image_hosts":["shop-one.test","img.shop-one.test"]}`); c != http.StatusNoContent {
		t.Fatalf("register: %d", c)
	}
	if c := register(reg, connector, `{"page_host":"another-shop.test","image_hosts":["cdn.another-shop.test"]}`); c != http.StatusNoContent {
		t.Fatalf("register: %d", c)
	}
	for _, u := range []string{"http://img.shop-one.test/p.png", "http://cdn.another-shop.test/p.png", "http://IMG.shop-one.test./p.png"} {
		if !ok(u) {
			t.Errorf("%s: not fetched", u)
		}
	}
	// Not registered, a subdomain or parent of one, another account's, or an address: refused.
	for _, u := range []string{"http://elsewhere.test/p.png", "http://x.img.shop-one.test/p.png", "http://another-shop.test/p.png", "http://127.0.0.1/p.png", "http://[::1]/p.png"} {
		if ok(u) {
			t.Errorf("%s: fetched", u)
		}
	}
	theirs := &auth.Identity{Subject: "key_2", Tenant: "t_other", APIKey: true, Method: auth.MethodAPIKey}
	if post(h, theirs, `{"image_url":"http://img.shop-one.test/p.png"}`).Code != http.StatusUnprocessableEntity {
		t.Error("another account's registration counted")
	}
	// A registration lives 30 minutes.
	now = now.Add(PictureHostsLife)
	if ok("http://img.shop-one.test/p.png") {
		t.Error("an expired registration counted")
	}
}

// Only planque's connector key registers, for its own account, with plain host names: an address literal, a port, a
// wildcard or more than 10 hosts is refused, and the tenant is the key's, never the body's.
func TestOnlyAConnectorKeyRegistersPlainHosts(t *testing.T) {
	hosts := &MemoryPictureHosts{}
	reg := HostsHandler{Hosts: hosts}
	person := &auth.Identity{Subject: "user_1", Tenant: "t_acme", Method: "session"}
	body := `{"page_host":"shop.test","image_hosts":["shop.test"]}`
	for name, id := range map[string]*auth.Identity{"no identity": nil, "a person": person, "tafs cloud's key": key} {
		if c := register(reg, id, body); c != http.StatusForbidden {
			t.Errorf("%s: %d", name, c)
		}
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf(`"h%d.shop.test"`, i)
	}
	for _, bad := range []string{
		`{"page_host":"shop.test","image_hosts":["127.0.0.1"]}`,
		`{"page_host":"shop.test","image_hosts":["[::1]"]}`,
		`{"page_host":"shop.test","image_hosts":["shop.test:8443"]}`,
		`{"page_host":"shop.test","image_hosts":["*.shop.test"]}`,
		`{"page_host":"shop.test","image_hosts":["Shop.test"]}`,
		`{"page_host":"shop.test","image_hosts":[]}`,
		`{"page_host":"127.0.0.1","image_hosts":["shop.test"]}`,
		`{"page_host":"shop.test","image_hosts":[` + strings.Join(many, ",") + `]}`,
		`{"page_host":"shop.test","image_hosts":["shop.test"],"tenant":"t_other"}`,
	} {
		if c := register(reg, connector, bad); c != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if ok, _ := hosts.Has(context.Background(), "t_acme", "127.0.0.1", time.Now()); ok {
		t.Fatal("an address was registered")
	}
	if c := register(reg, connector, body); c != http.StatusNoContent {
		t.Fatalf("a plain registration: %d", c)
	}
	if ok, _ := hosts.Has(context.Background(), "t_acme", "shop.test", time.Now()); !ok {
		t.Fatal("not kept for the key's account")
	}
}

// An account keeps at most 50 live registrations: the oldest goes first. In memory and in Postgres alike.
func TestAnAccountKeepsAtMostFiftyRegistrations(t *testing.T) {
	stores := map[string]PictureHosts{"memory": &MemoryPictureHosts{}}
	if url := testdb.URL(t); url != "" {
		pool, err := pgxpool.New(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err := ApplyPictureHostsSchema(context.Background(), pool); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(context.Background(), `DELETE FROM cloud_meta.picture_hosts WHERE tenant_id LIKE 't_fifty%'`); err != nil {
			t.Fatal(err)
		}
		stores["postgres"] = PostgresPictureHosts{Pool: pool}
	}
	for name, s := range stores {
		ctx := context.Background()
		tenant := "t_fifty_" + name
		other := "t_fifty_other_" + name
		start := time.Unix(1_800_000_000, 0)
		// Another account's registration first: the cap on this account's never touches it.
		if err := s.Register(ctx, other, "shop.test", []string{"theirs.shop.test"}, start); err != nil {
			t.Fatal(err)
		}
		for i := range MaxPictureRegistrations + 1 {
			if err := s.Register(ctx, tenant, "shop.test", []string{fmt.Sprintf("h%d.shop.test", i)}, start.Add(time.Duration(i)*time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		at := start.Add(time.Minute)
		if ok, _ := s.Has(ctx, tenant, "h0.shop.test", at); ok {
			t.Errorf("%s: the oldest of 51 kept", name)
		}
		for _, h := range []string{"h1.shop.test", fmt.Sprintf("h%d.shop.test", MaxPictureRegistrations)} {
			if ok, err := s.Has(ctx, tenant, h, at); !ok || err != nil {
				t.Errorf("%s: %s dropped: %v", name, h, err)
			}
		}
		if ok, _ := s.Has(ctx, "t_fifty_someone_else", "h1.shop.test", at); ok {
			t.Errorf("%s: another account's", name)
		}
		if ok, err := s.Has(ctx, other, "theirs.shop.test", at); !ok || err != nil {
			t.Errorf("%s: this account's cap removed another account's registration: %v", name, err)
		}
		if ok, _ := s.Has(ctx, tenant, "h1.shop.test", start.Add(PictureHostsLife+2*time.Second)); ok {
			t.Errorf("%s: expired", name)
		}
	}
}

var _ = io.Discard

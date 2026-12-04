package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/access"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
)

// countedTenants counts the account reads, and fails them while failing is
// set.
type countedTenants struct {
	tenant.Store
	mu      sync.Mutex
	gets    int
	failing bool
}

func (s *countedTenants) Get(ctx context.Context, id string) (tenant.Tenant, error) {
	s.mu.Lock()
	s.gets++
	failing := s.failing
	s.mu.Unlock()
	if failing {
		return tenant.Tenant{}, errors.New("database is down")
	}
	return s.Store.Get(ctx, id)
}

func (s *countedTenants) reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gets
}

// coachOfferingRig is GET /v1/offering and POST /v1/coach/offering on one
// offering handler, as newOfferingRig sets it up, for two accounts: "a"
// with the plan meta says, "b" on Solo that kiff.dev bills. On each, alice
// is an admin and Setup is Coach; on "a", ana is an approver whose app
// last showed German, and sue is suspended. Both accounts registered a
// target for Coach's offering and estimate tools.
type coachOfferingRig struct {
	t       *testing.T
	mux     *http.ServeMux
	tenants *countedTenants
	key     permit.Key
	now     time.Time
	ids     map[string]string
	logs    *bytes.Buffer
}

const coachAud = "https://tafs.example/v1/mcp"

func newCoachOfferingRig(t *testing.T, meta map[string]any, off ...string) *coachOfferingRig {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	r := &coachOfferingRig{t: t, mux: http.NewServeMux(), key: permit.Key{ID: "k1", Priv: priv}, now: now,
		ids: map[string]string{"a": tenant.NewID(), "b": tenant.NewID()}, logs: &bytes.Buffer{}}
	store := tenant.NewMemoryStore()
	r.tenants = &countedTenants{Store: store}
	members := membership.NewMemoryStore()
	agentStore := agents.NewMemoryStore()
	keys := auth.NewMemoryAPIKeyStore()
	targets := permit.NewMemoryTargets()
	for i, name := range []string{"a", "b"} {
		id := r.ids[name]
		m := maps.Clone(meta)
		if name == "b" {
			m = maps.Clone(soloStripe)
		}
		if m == nil {
			m = map[string]any{}
		}
		people := map[string]any{"alice": "en"}
		if name == "a" {
			people["ana"] = "de"
		}
		m[personlang.MetadataKey] = map[string]any{"people": people}
		if err := store.Create(ctx, tenant.Tenant{ID: id, Slug: "acme-" + name, Status: tenant.StatusActive, Metadata: m}); err != nil {
			t.Fatal(err)
		}
		if err := members.Mutate(ctx, id, func(tx membership.Tx) error {
			for _, mem := range []membership.Member{
				{TenantID: id, Subject: "alice", Role: membership.RoleAdmin, Status: membership.StatusActive},
				{TenantID: id, Subject: "ana", Role: membership.RoleApprover, Status: membership.StatusActive},
				{TenantID: id, Subject: "sue", Role: membership.RoleAdmin, Status: membership.StatusSuspended},
			} {
				if name == "b" && mem.Subject != "alice" {
					continue
				}
				if err := tx.InsertMember(mem); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := agentStore.Create(ctx, agents.Agent{TenantID: id, ID: "setup", Kind: agents.KindTaf, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := keys.Insert(ctx, auth.APIKeyRecord{ID: "k-coach-" + name, Tenant: id, Subject: "alice", Roles: []string{auth.RoleSetupReader},
			AgentID: "setup", KeyHash: [32]byte{byte(i + 1)}, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := targets.Replace(ctx, id, []permit.Target{
			{Domain: "gateway", Action: "taf_offering", Tool: CoachOfferingTool, Audience: coachAud},
			{Domain: "gateway", Action: "taf_estimate", Tool: CoachEstimateTool, Audience: coachAud},
		}, "alice", now); err != nil {
			t.Fatal(err)
		}
	}
	sw := &switches.Reader{Store: offSwitches(t, off...)}
	offer := NewOfferingHandler(r.tenants, seededCatalog(t), slog.Default()).WithSwitches(sw.On).
		WithTiers(func(context.Context) bool { return true }).
		WithTierChanges(func(_ context.Context, where string) bool { return where != "web" }). // tier_changes_web starts off
		WithWebPrices(pinnedAmounts).WithBought(boughtSet{}).
		WithClock(func() time.Time { return now })
	offer.Register(r.mux)
	ah := NewAccessHandler(access.NewMemoryStore(), members, agentStore, nil).WithKeys(keys)
	g := &RunGrants{Key: r.key, Published: []permit.PublicKey{r.key.Public()}, Iss: "https://api.kiff.dev", Access: ah,
		Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(r.logs, nil))}
	(&CoachOffering{Grants: g, Targets: targets, Offering: offer}).Register(r.mux)
	(&CoachCredits{Grants: g, Targets: targets, Runs: &emptyRuns{}}).Register(r.mux)
	return r
}

// emptyRuns keeps no runs.
type emptyRuns struct{}

func (emptyRuns) Runs(context.Context, string, string, *meter.TaskScope, time.Time, time.Time, *meter.RunPage, int) ([]meter.RunEntry, *meter.RunPage, error) {
	return nil, nil, nil
}

// permitFor is a permit KIFF issued to account's Setup for tool, for
// person's call, live for a minute from exp's offset.
func (r *coachOfferingRig) permitFor(tool, account, person string, exp time.Duration) string {
	r.t.Helper()
	var act *permit.Actor
	if person != "" {
		act = &permit.Actor{Sub: person}
	}
	tok, err := r.key.Sign(permit.Claims{Iss: "https://api.kiff.dev", Aud: coachAud, Sub: "setup", Iat: r.now.Add(-time.Minute).Unix(), Exp: r.now.Add(exp).Unix(),
		Jti: permit.NewJTI(), Details: []permit.Detail{{Type: permit.DetailType, Tenant: r.ids[account], Tool: tool}}, Act: act})
	if err != nil {
		r.t.Fatal(err)
	}
	return tok
}

// post sends body to path as Coach's backend does: no session, any header.
func (r *coachOfferingRig) post(path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

// coach is Coach's read of channel with permit p.
func (r *coachOfferingRig) coach(p, channel string) *httptest.ResponseRecorder {
	r.t.Helper()
	b, _ := json.Marshal(map[string]string{"permit": p, "channel": channel})
	return r.post("/v1/coach/offering", string(b), nil)
}

// get is GET /v1/offering on account as person's session reads it.
func (r *coachOfferingRig) get(account, person string, role membership.Role, query string) []byte {
	r.t.Helper()
	id := auth.Identity{Subject: person, Tenant: r.ids[account], MemberRole: role, Roles: membership.IdentityRoles(role)}
	rr := serve(r.mux, id, http.MethodGet, "/v1/offering?"+query, "", nil)
	if rr.Code != http.StatusOK {
		r.t.Fatalf("GET /v1/offering?%s: %d %s", query, rr.Code, rr.Body.String())
	}
	return rr.Body.Bytes()
}

// Coach's read is GET /v1/offering's answer byte for byte, for the same
// account, person, channel and language, with no country: on each account
// the offering contracts are written for, in every channel. Where the
// contract's country doesn't change the words (the web, where the price
// always includes VAT; Google Play in the United States, where it never
// does; no country at all), it is the contract's answer too, without the
// country.
func TestCoachOfferingIsGETOfferingByteForByte(t *testing.T) {
	for _, c := range offeringContracts {
		t.Run(c.name, func(t *testing.T) {
			r := newCoachOfferingRig(t, c.meta, c.off...)
			for _, ch := range []string{"apple", "google", "web"} {
				rec := r.coach(r.permitFor(CoachOfferingTool, "a", "alice", time.Minute), ch)
				want := r.get("a", "alice", membership.RoleAdmin, "channel="+ch)
				if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
					t.Fatalf("%s: %d\n got: %s\nwant: %s", ch, rec.Code, rec.Body.String(), want)
				}
			}
			ch := strings.TrimPrefix(c.path, "/v1/offering?channel=")
			ch, country, _ := strings.Cut(ch, "&country=")
			if ch == "apple" && country != "" {
				// The App Store's price includes VAT in France, so words.per_month
				// says so there, and not with no country.
				return
			}
			file, err := os.ReadFile(filepath.Join("testdata", "offering-"+c.name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var contract struct {
				Answer json.RawMessage `json:"answer"`
			}
			if err := json.Unmarshal(file, &contract); err != nil {
				t.Fatal(err)
			}
			var want bytes.Buffer
			if err := json.Compact(&want, contract.Answer); err != nil {
				t.Fatal(err)
			}
			wantBytes := bytes.Replace(want.Bytes(), []byte(`"country":"`+country+`",`), nil, 1)
			rec := r.coach(r.permitFor(CoachOfferingTool, "a", "alice", time.Minute), ch)
			if got := bytes.TrimSuffix(rec.Body.Bytes(), []byte("\n")); !bytes.Equal(got, wantBytes) {
				t.Fatalf("not the contract's answer:\n got: %s\nwant: %s", got, wantBytes)
			}
		})
	}
}

// The words are the person's own language, the one their app last showed
// them, never one Coach's request says: Ana, an approver whose app shows
// German, reads what her session reads in German (and, as an approver,
// nothing to buy), whatever Accept-Language Coach's backend sends.
func TestCoachOfferingSpeaksThePersonsLanguage(t *testing.T) {
	r := newCoachOfferingRig(t, soloStripe)
	b, _ := json.Marshal(map[string]string{"permit": r.permitFor(CoachOfferingTool, "a", "ana", time.Minute), "channel": "web"})
	rec := r.post("/v1/coach/offering", string(b), map[string]string{"Accept-Language": "lv"})
	want := r.get("a", "ana", membership.RoleApprover, "channel=web&lang=de")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("%d\n got: %s\nwant: %s", rec.Code, rec.Body.String(), want)
	}
	if en := r.get("a", "ana", membership.RoleApprover, "channel=web"); bytes.Equal(en, want) {
		t.Fatal("German and English are the same answer: the test proves nothing")
	}
	if strings.Contains(rec.Body.String(), `"buy":true`) {
		t.Fatalf("an approver may buy nothing: %s", rec.Body.String())
	}
}

// The account and the person are the permit's: the body carries the permit
// and the channel, exactly, and nothing else. A body that names an
// account, a tenant, a person, a language or a country is refused, never
// read as a fallback, as is a channel KIFF doesn't spell exactly so.
func TestCoachOfferingTakesOnlyThePermitAndTheChannel(t *testing.T) {
	r := newCoachOfferingRig(t, noPlan)
	p := r.permitFor(CoachOfferingTool, "a", "alice", time.Minute)
	quoted, _ := json.Marshal(p)
	ps := string(quoted)
	for name, body := range map[string]string{
		"a tenant":           `{"permit":` + ps + `,"channel":"web","tenant":"` + r.ids["b"] + `"}`,
		"a tenant id":        `{"permit":` + ps + `,"channel":"web","tenant_id":"` + r.ids["b"] + `"}`,
		"an account":         `{"permit":` + ps + `,"channel":"web","account":"` + r.ids["b"] + `"}`,
		"a person":           `{"permit":` + ps + `,"channel":"web","person":"ana"}`,
		"a subject":          `{"permit":` + ps + `,"channel":"web","subject":"ana"}`,
		"an agent":           `{"permit":` + ps + `,"channel":"web","agent":"setup"}`,
		"a language":         `{"permit":` + ps + `,"channel":"web","lang":"de"}`,
		"a country":          `{"permit":` + ps + `,"channel":"web","country":"US"}`,
		"a key in capitals":  `{"permit":` + ps + `,"Channel":"web"}`,
		"a second object":    `{"permit":` + ps + `,"channel":"web"}{"tenant":"` + r.ids["b"] + `"}`,
		"a channel in caps":  `{"permit":` + ps + `,"channel":"Web"}`,
		"a channel spaced":   `{"permit":` + ps + `,"channel":" web"}`,
		"a channel trailing": `{"permit":` + ps + `,"channel":"web "}`,
		"an empty channel":   `{"permit":` + ps + `,"channel":""}`,
		"no channel":         `{"permit":` + ps + `}`,
		"another channel":    `{"permit":` + ps + `,"channel":"stripe"}`,
		"a channel not text": `{"permit":` + ps + `,"channel":["web"]}`,
		"a null channel":     `{"permit":` + ps + `,"channel":null}`,
		"no permit":          `{"channel":"web"}`,
		"an empty permit":    `{"permit":"","channel":"web"}`,
		"not an object":      `["web"]`,
		"null":               `null`,
		"nothing":            ``,
		"not JSON":           `permit=x&channel=web`,
	} {
		t.Run(name, func(t *testing.T) {
			if rec := r.post("/v1/coach/offering", body, nil); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "items") {
				t.Errorf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
	if n := r.tenants.reads(); n != 0 {
		t.Errorf("a refused body read the account %d times", n)
	}

	t.Run("each account reads its own, by its permit", func(t *testing.T) {
		for account, billed := range map[string]string{"a": "", "b": "stripe"} {
			rec := r.coach(r.permitFor(CoachOfferingTool, account, "alice", time.Minute), "web")
			var v offeringView
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != http.StatusOK || v.BilledBy != billed {
				t.Errorf("%s: %d %s", account, rec.Code, rec.Body.String())
			}
			if want := r.get(account, "alice", membership.RoleAdmin, "channel=web"); !bytes.Equal(rec.Body.Bytes(), want) {
				t.Errorf("%s: not its GET /v1/offering", account)
			}
		}
	})
}

// Only a permit for Coach's offering tool reads here, and it reads nothing
// else: a permit for Coach's estimate is refused here, and one for the
// offering is refused by the credits read, though the account registered
// both. A permit coachPermit refuses (expired, naming no one, not KIFF's,
// for no target) is refused the same way. Each is refused before the
// account is read.
func TestCoachOfferingTakesOnlyItsOwnPermit(t *testing.T) {
	r := newCoachOfferingRig(t, soloStripe)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	notKIFFs := *r
	notKIFFs.key = permit.Key{ID: "k1", Priv: otherPriv}
	for name, p := range map[string]string{
		"for Coach's estimate": r.permitFor(CoachEstimateTool, "a", "alice", time.Minute),
		"for another tool":     r.permitFor("taf_task", "a", "alice", time.Minute),
		"expired":              r.permitFor(CoachOfferingTool, "a", "alice", -time.Second),
		"naming no one":        r.permitFor(CoachOfferingTool, "a", "", time.Minute),
		"not KIFF's":           notKIFFs.permitFor(CoachOfferingTool, "a", "alice", time.Minute),
	} {
		t.Run(name, func(t *testing.T) {
			if rec := r.coach(p, "web"); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "items") {
				t.Errorf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
	if n := r.tenants.reads(); n != 0 {
		t.Errorf("a refused permit read the account %d times", n)
	}

	t.Run("the credits read refuses the offering's permit", func(t *testing.T) {
		b, _ := json.Marshal(map[string]string{"permit": r.permitFor(CoachOfferingTool, "a", "alice", time.Minute), "agent": "setup"})
		if rec := r.post("/v1/coach/credits", string(b), nil); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid_permit") {
			t.Errorf("%d %s", rec.Code, rec.Body.String())
		}
		b, _ = json.Marshal(map[string]string{"permit": r.permitFor(CoachEstimateTool, "a", "alice", time.Minute), "agent": "setup"})
		if rec := r.post("/v1/coach/credits", string(b), nil); rec.Code != http.StatusOK {
			t.Errorf("the estimate's own permit: %d %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("a person who isn't an active member reads nothing", func(t *testing.T) {
		for _, person := range []string{"sue", "zed"} {
			if rec := r.coach(r.permitFor(CoachOfferingTool, "a", person, time.Minute), "web"); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "items") {
				t.Errorf("%s: %d %s", person, rec.Code, rec.Body.String())
			}
		}
	})
}

// When the account can't be read, Coach is told the offering is
// unavailable, never a made-up or partial one.
func TestCoachOfferingFailsWithoutAnAnswer(t *testing.T) {
	r := newCoachOfferingRig(t, soloStripe)
	r.tenants.failing = true
	rec := r.coach(r.permitFor(CoachOfferingTool, "a", "alice", time.Minute), "web")
	if rec.Code != http.StatusInternalServerError || strings.TrimSpace(rec.Body.String()) != `{"error":"offering unavailable"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// Each answer is logged once, with the account and the channel only:
// nothing of the person, nor the permit.
func TestCoachOfferingLogsTheAccountAndChannelOnly(t *testing.T) {
	r := newCoachOfferingRig(t, soloStripe)
	p := r.permitFor(CoachOfferingTool, "a", "ana", time.Minute)
	for _, ch := range []string{"apple", "web"} {
		if rec := r.coach(p, ch); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	lines := strings.Split(strings.TrimSpace(r.logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("one line per answer: %q", lines)
	}
	for i, ch := range []string{"apple", "web"} {
		// The whole line past its time: no other field.
		_, rest, _ := strings.Cut(lines[i], " ")
		if want := `level=INFO msg="coach offering: answered" tenant=` + r.ids["a"] + " channel=" + ch; rest != want {
			t.Errorf("line %d: %q, want %q", i, rest, want)
		}
	}
}

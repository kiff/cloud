package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

type browserRig struct {
	t        *testing.T
	ctx      context.Context
	now      time.Time
	pool     *pgxpool.Pool
	meter    *meter.Postgres
	tenantID string
	from, to time.Time
	authed   http.Handler // the check and the make, as the identity in who
	public   http.Handler // the settle
	who      auth.Identity
}

// failing is a store whose credit lock never answers: KIFF can't read the
// account's credits.
type failing struct{ *meter.Postgres }

func (failing) WithCreditLock(context.Context, string, func(context.Context, pgx.Tx) error) error {
	return errors.New("the database is away")
}

func newBrowserRig(t *testing.T, meta map[string]any) *browserRig {
	t.Helper()
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping the browser hold tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	r := &browserRig{t: t, ctx: ctx, now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), pool: pool, meter: meter.NewPostgres(pool),
		tenantID: tenant.NewID()}
	if err := meter.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenants := tenant.NewMemoryStore()
	tn := tenant.Tenant{ID: r.tenantID, Slug: "acme", Status: tenant.StatusActive, Metadata: meta}
	if err := tenants.Create(ctx, tn); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug) VALUES ($1, $2)`, r.tenantID, "browser-"+r.tenantID); err != nil {
		t.Fatal(err)
	}
	r.from, r.to = tenant.Period(tn, r.now)
	r.who = auth.Identity{Tenant: r.tenantID, Subject: "planque", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}}
	clock := func() time.Time { return r.now }
	credits := handlers.NewCreditsHandler(tenants, r.meter, slog.Default()).WithClock(clock)
	h := handlers.NewBrowserHoldsHandler(credits, r.meter, slog.Default()).WithClock(clock)
	mux := http.NewServeMux()
	h.Register(mux)
	r.authed = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mux.ServeHTTP(w, req.WithContext(auth.WithIdentity(req.Context(), r.who)))
	})
	public := http.NewServeMux()
	h.RegisterPublic(public)
	r.public = public
	return r
}

func (r *browserRig) send(h http.Handler, path, key, body string) (int, map[string]any) {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if strings.Contains(rec.Body.String(), "kbh_") && path != "/v1/browser/holds" {
		r.t.Errorf("%s answered a hold key: %s", path, rec.Body)
	}
	return rec.Code, out
}

func (r *browserRig) make(session string, bound int) (int, map[string]any) {
	return r.send(r.authed, "/v1/browser/holds", "", fmt.Sprintf(`{"session":%q,"bound_seconds":%d}`, session, bound))
}

func (r *browserRig) check(bounds ...int) (int, map[string]any) {
	b, _ := json.Marshal(map[string]any{"bounds": bounds})
	return r.send(r.authed, "/v1/browser/holds/check", "", string(b))
}

// left makes the period's runs leave n of Solo's included credits.
func (r *browserRig) left(n int64) {
	r.t.Helper()
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, started_at, ended_at, cost_micro_usd, counted, credits)
		VALUES ($1, $2, 'agt_x', $3, $3, 0, TRUE, $4)`, r.tenantID, fmt.Sprintf("run-%d", time.Now().UnixNano()), r.now.Add(-time.Hour),
		meter.SoloIncludedCredits-n); err != nil {
		r.t.Fatal(err)
	}
}

func (r *browserRig) totals() meter.RunTotals {
	r.t.Helper()
	tot, err := r.meter.RunTotals(r.ctx, r.tenantID, r.from, r.to)
	if err != nil {
		r.t.Fatal(err)
	}
	return tot
}

var solo = map[string]any{tenant.MetadataKeyPlan: "solo"}

// Invariant: a session starts only on a hold of its whole bound against its own account's credits, made with planque's connector key; its close settles it once, with the hold's own key.
// Category: accounting
// Attack: start a 10-minute session on credits for 3; settle another session's hold, or one with no key, to charge it nothing; make a hold with a person's session
// Refused: 402 in the balance's own code, nothing held; 404 or 401 on the settle, nothing settled; 403 for any key but a connector's
func TestABrowserSessionHoldsItsWholeBoundAndSettlesOnce(t *testing.T) {
	r := newBrowserRig(t, solo)
	r.left(8)
	code, out := r.make("sess-1", 300)
	if code != http.StatusCreated || out["held_credits"] != float64(5) || out["bound_seconds"] != float64(300) {
		t.Fatalf("a 5-minute hold on 8 credits: %d %v", code, out)
	}
	id, key := out["id"].(string), out["key"].(string)
	if !strings.HasPrefix(key, "kbh_") || r.totals().Held != 5 {
		t.Fatalf("the hold: key %q, held %d", key, r.totals().Held)
	}
	// 3 credits are left: a 10-minute session isn't started on them.
	if code, out := r.make("sess-2", 600); code != http.StatusPaymentRequired || out["why"] != meter.WhyUsedUp {
		t.Fatalf("10 minutes on 3 credits: %d %v", code, out)
	}
	if code, out := r.make("sess-1", 60); code != http.StatusConflict {
		t.Fatalf("a second hold for one session: %d %v", code, out)
	}
	if code, _ := r.make("sess-3", 601); code != http.StatusBadRequest {
		t.Fatalf("a bound past the longest lease: %d", code)
	}
	// Only the hold's own key settles it.
	for name, k := range map[string]string{"no key": "", "a voice key": "kvh_" + strings.Repeat("A", 43), "junk": "kbh_x"} {
		if code, _ := r.send(r.public, "/v1/browser/holds/"+id+"/settle", k, `{"seconds":90}`); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
	}
	other, _, _ := meter.NewBrowserKey()
	if code, _ := r.send(r.public, "/v1/browser/holds/"+id+"/settle", other, `{"seconds":90}`); code != http.StatusNotFound {
		t.Fatalf("another key: %d", code)
	}
	r.now = r.now.Add(95 * time.Second)
	// A negative count is refused, and the hold stays open: the meter's
	// own clamp to zero is never what settles it.
	if code, out := r.send(r.public, "/v1/browser/holds/"+id+"/settle", key, `{"seconds":-30}`); code != http.StatusBadRequest || r.totals().Held != 5 {
		t.Fatalf("a close of -30 seconds: %d %v, held %d", code, out, r.totals().Held)
	}
	code, out = r.send(r.public, "/v1/browser/holds/"+id+"/settle", key, `{"seconds":90}`)
	if code != http.StatusOK || out["seconds"] != float64(90) || out["credits"] != float64(2) {
		t.Fatalf("settle: %d %v", code, out)
	}
	if code, out := r.send(r.public, "/v1/browser/holds/"+id+"/settle", key, `{"seconds":300}`); code != http.StatusOK || out["credits"] != float64(2) {
		t.Fatalf("settled twice: %d %v", code, out)
	}
	if tot := r.totals(); tot.Held != 0 {
		t.Fatalf("still held after the settle: %d", tot.Held)
	}
	// A person's session, or any key but a connector's, asks for nothing.
	r.who = auth.Identity{Tenant: r.tenantID, Subject: "user-1", Method: auth.MethodSession}
	if code, _ := r.make("sess-4", 60); code != http.StatusForbidden {
		t.Fatalf("a person's session made a hold: %d", code)
	}
	if code, _ := r.check(60); code != http.StatusForbidden {
		t.Fatalf("a person's session checked: %d", code)
	}
}

// Invariant: a session joins the line only when the credits left, open holds taken off, pay for it and every session of the account already waiting.
// Category: accounting
// Attack: an account with credits for one session asks for many at once, each checked against the same credits; or a running session's hold is counted again
// Refused: the check fails once the waiting sessions and this one need more than is left; a running hold is counted once
func TestABrowserCheckCountsWhatIsHeldAndWaiting(t *testing.T) {
	r := newBrowserRig(t, solo)
	r.left(10)
	if code, out := r.check(300, 300); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("two 5-minute sessions on 10 credits: %d %v", code, out)
	}
	if code, out := r.check(300, 300, 60); code != http.StatusPaymentRequired || out["why"] != meter.WhyUsedUp {
		t.Fatalf("a third past the credits: %d %v", code, out)
	}
	if code, _ := r.make("sess-run", 300); code != http.StatusCreated {
		t.Fatal("the running session's hold")
	}
	// 5 are held: one more 5-minute session fits, two don't.
	if code, _ := r.check(300); code != http.StatusOK {
		t.Fatalf("one more beside the running one: %d", code)
	}
	if code, _ := r.check(300, 300); code != http.StatusPaymentRequired {
		t.Fatalf("two more beside the running one: %d", code)
	}
	if code, _ := r.check(); code != http.StatusBadRequest {
		t.Fatalf("no bounds: %d", code)
	}
	none := newBrowserRig(t, map[string]any{})
	if code, out := none.check(60); code != http.StatusPaymentRequired || out["why"] != meter.WhyNoPlan {
		t.Fatalf("no plan: %d %v", code, out)
	}
	if code, out := none.make("sess-x", 60); code != http.StatusPaymentRequired || out["why"] != meter.WhyNoPlan {
		t.Fatalf("no plan, make: %d %v", code, out)
	}
}

// Invariant: sessions asking at the same moment hold no more than the account's credits pay for, together.
// Category: accounting
// Attack: N sessions take their leases at once, each hold worked out against the same credits
// Refused: exactly as many holds as the credits pay for; the rest are refused in the credit code
func TestBrowserHoldsAskedAtOnceNeverHoldMoreThanTheCredits(t *testing.T) {
	r := newBrowserRig(t, solo)
	r.left(12)
	var wg sync.WaitGroup
	// More holds than the pool has connections: each waits on the account's
	// lock, and the one holding it still reads the credits.
	codes := make([]int, 32)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _ = r.make(fmt.Sprintf("sess-%d", i), 300)
		}(i)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("holds asked at once never finished: they wait on each other")
	}
	made := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			made++
		case http.StatusPaymentRequired:
		default:
			t.Fatalf("codes %v", codes)
		}
	}
	if made != 2 || r.totals().Held != 10 {
		t.Fatalf("12 credits, 5 each: %d holds made, %d held (codes %v)", made, r.totals().Held, codes)
	}
}

// Invariant: when KIFF can't read the account's credits, nothing is held and the session doesn't start.
// Category: accounting
// Attack: KIFF's database is away, and a hold that isn't refused is taken as credit
// Refused: 503 with nothing held and no key answered
func TestABrowserHoldThatCantReadTheCreditsRefuses(t *testing.T) {
	r := newBrowserRig(t, solo)
	tenants := tenant.NewMemoryStore()
	_ = tenants.Create(r.ctx, tenant.Tenant{ID: r.tenantID, Slug: "acme", Status: tenant.StatusActive, Metadata: solo})
	credits := handlers.NewCreditsHandler(tenants, r.meter, slog.Default())
	h := handlers.NewBrowserHoldsHandler(credits, failing{r.meter}, slog.Default())
	mux := http.NewServeMux()
	h.Register(mux)
	r.authed = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mux.ServeHTTP(w, req.WithContext(auth.WithIdentity(req.Context(), r.who)))
	})
	if code, out := r.make("sess-1", 60); code != http.StatusServiceUnavailable || out["key"] != nil {
		t.Fatalf("the credits unread: %d %v", code, out)
	}
	if r.totals().Held != 0 {
		t.Fatal("held while the credits were unread")
	}
}

// Invariant: planque names a session's run on its hold, and the run's sessions are charged together, rounded once
// with the run's AI credits, only within the key's own account; a run that isn't a run's id is refused.
// Category: money
// Attack: five short calls in one run charged a credit each; a run id that smuggles another account's or a path
// Refused: 400 for a malformed run, nothing held; five 5-second calls in one run, reported with no AI, use 1 credit
func TestARunsBrowserSessionsAreChargedOnceThroughTheRoute(t *testing.T) {
	r := newBrowserRig(t, solo)
	for _, bad := range []string{"run 1", "../t2/run-1", strings.Repeat("r", 129)} {
		body := fmt.Sprintf(`{"session":"sess-bad","bound_seconds":300,"run":%q}`, bad)
		if code, _ := r.send(r.authed, "/v1/browser/holds", "", body); code != http.StatusBadRequest {
			t.Fatalf("run %q: %d", bad, code)
		}
	}
	for i := range 5 {
		code, out := r.send(r.authed, "/v1/browser/holds", "", fmt.Sprintf(`{"session":"sess-%d","bound_seconds":300,"run":"run-1"}`, i))
		if code != http.StatusCreated {
			t.Fatalf("hold %d: %d %v", i, code, out)
		}
		r.now = r.now.Add(5 * time.Second)
		code, out = r.send(r.public, "/v1/browser/holds/"+out["id"].(string)+"/settle", out["key"].(string), `{"seconds":5}`)
		if code != http.StatusOK || out["run"] != "run-1" || out["credits"] != float64(0) {
			t.Fatalf("settle %d: %d %v", i, code, out)
		}
	}
	if tot := r.totals(); tot.Credits != 0 || tot.Held != 1 {
		t.Fatalf("before the report: credits %d held %d, want 0 and 1", tot.Credits, tot.Held)
	}
	if _, _, err := r.meter.KeepRun(r.ctx, meter.RunReport{Tenant: r.tenantID, Run: "run-1", Agent: "agt_x", Status: "COMPLETED",
		Started: r.now.Add(-time.Minute), Ended: r.now}, r.from, r.to); err != nil {
		t.Fatal(err)
	}
	if tot := r.totals(); tot.Credits != 1 || tot.Held != 0 {
		t.Fatalf("after the report: credits %d held %d, want 1 and 0", tot.Credits, tot.Held)
	}
}

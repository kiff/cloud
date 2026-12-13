package handlers_test

import (
	"context"
	"encoding/json"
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

// txSessions runs a call's hold in a real transaction beside the memory
// session store, inserting the session only once the hold is made, as the
// Postgres store's one transaction does.
type txSessions struct {
	*auth.MemoryDeveloperSessionStore
	pool *pgxpool.Pool
}

func (s txSessions) InsertVoiceSessionWithin(ctx context.Context, sess auth.DeveloperSession, now time.Time, within func(context.Context, pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := within(ctx, tx); err != nil {
		return err
	}
	if err := s.InsertVoiceSession(ctx, sess, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type holdRig struct {
	t        *testing.T
	ctx      context.Context
	now      time.Time
	pool     *pgxpool.Pool
	meter    *meter.Postgres
	tenantID string
	from, to time.Time
	sessions *auth.MemoryDeveloperSessionStore
	authed   http.Handler
	public   http.Handler
	people   []string // each person's phone session token
}

// newHoldRig is an account on plan meta whose people, n of them, each have a
// signed-in phone, with the meter on the test database.
func newHoldRig(t *testing.T, meta map[string]any, people int) *holdRig {
	t.Helper()
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping the voice hold tests")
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
	if err := meter.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	r := &holdRig{t: t, ctx: ctx, now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC), pool: pool, meter: meter.NewPostgres(pool),
		tenantID: tenant.NewID(), sessions: auth.NewMemoryDeveloperSessionStore()}
	tenants := tenant.NewMemoryStore()
	tn := tenant.Tenant{ID: r.tenantID, Slug: "acme", Status: tenant.StatusActive, Metadata: meta}
	if err := tenants.Create(ctx, tn); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug) VALUES ($1, $2)`, r.tenantID, "voice-"+r.tenantID); err != nil {
		t.Fatal(err)
	}
	r.from, r.to = tenant.Period(tn, r.now)
	devices := auth.NewMemoryDeviceStore()
	for i := range people {
		_, der := p256(t)
		subject := fmt.Sprintf("user-%d", i)
		phone := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: r.tenantID, Subject: subject, Name: "tafs on Pixel", Platform: "android", PublicKey: der, CreatedAt: r.now}
		if err := devices.Insert(ctx, phone); err != nil {
			t.Fatal(err)
		}
		gen, _ := auth.NewDevSessionToken()
		if err := r.sessions.Insert(ctx, auth.DeveloperSession{ID: fmt.Sprintf("sess-%d", i), Subject: subject, Tenant: r.tenantID, TokenHash: gen.Hash,
			CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DevicePublicKey: der, DeviceID: phone.ID, ApprovalMode: auth.ApprovalModeKey}); err != nil {
			t.Fatal(err)
		}
		r.people = append(r.people, gen.Plaintext)
	}
	clock := func() time.Time { return r.now }
	resolver := auth.NewMapResolver()
	mw := auth.NewMiddleware(auth.NewStubProvider(resolver), auth.NewMemoryAPIKeyStore(), resolver, auth.WithClock(clock),
		auth.WithDeveloperSessions(r.sessions), auth.WithDevices(devices))
	credits := handlers.NewCreditsHandler(tenants, r.meter, slog.Default()).WithClock(clock)
	mux := http.NewServeMux()
	// Wired as production wires it (cmd/api main.go): the session store behind
	// the test-tenant guard, so a voice session is made through the guarded store.
	guarded := auth.GuardSessions(txSessions{r.sessions, pool}, testKeysGuard("tenant-test"))
	handlers.NewDeviceAuthHandler(guarded, handlers.WithDeviceStore(devices), handlers.WithDeviceClock(clock)).
		WithVoiceHolds(handlers.NewVoiceMeter(credits, r.meter)).RegisterAuthenticated(mux)
	r.authed = mw.Wrap(mux)
	public := http.NewServeMux()
	handlers.NewVoiceHoldsHandler(r.meter, slog.Default()).WithClock(clock).
		WithExtend(handlers.NewVoiceMeter(credits, r.meter), r.sessions).RegisterPublic(public)
	r.public = public
	return r
}

func (r *holdRig) send(h http.Handler, path, token, body string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if strings.Contains(rec.Body.String(), "kvh_") && !strings.HasSuffix(path, "/sessions/voice") {
		r.t.Errorf("%s answered a hold key: %s", path, rec.Body)
	}
	return rec.Code, out
}

// mint starts a call for person i, asking want seconds.
func (r *holdRig) mint(i int, want int) (int, map[string]any) {
	return r.send(r.authed, "/v1/me/sessions/voice", r.people[i], fmt.Sprintf(`{"taf":"taf_outlook","agent":"agt_outlook","max_seconds":%d}`, want))
}

// used makes the period's runs have used n credits.
func (r *holdRig) used(n int64) {
	r.t.Helper()
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, started_at, ended_at, cost_micro_usd, counted, credits)
		VALUES ($1, $2, 'agt_refunds', $3, $3, 0, TRUE, $4)`, r.tenantID, fmt.Sprintf("run-%d", time.Now().UnixNano()), r.now.Add(-time.Hour), n); err != nil {
		r.t.Fatal(err)
	}
}

func (r *holdRig) includedUsed(n int64) {
	r.t.Helper()
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, period_start) DO UPDATE SET used_seconds = EXCLUDED.used_seconds`, r.tenantID, r.from.UTC(), n); err != nil {
		r.t.Fatal(err)
	}
}

func holdOf(t *testing.T, out map[string]any) (id, key string, hold map[string]any) {
	t.Helper()
	hold, _ = out["hold"].(map[string]any)
	if hold == nil {
		t.Fatalf("no hold in %v", out)
	}
	id, _ = hold["id"].(string)
	key, _ = hold["key"].(string)
	return id, key, hold
}

// A call's voice session comes with its hold, made from the account's
// included minutes and credits: its key is answered once, to the mint's
// caller, and only that key opens, counts and settles it. Neither the
// person's session nor the call's own voice session can, nor another call's
// key, and no hold route answers a key.
func TestAVoiceSessionComesWithItsHold(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	code, out := r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("mint: %d %v", code, out)
	}
	id, key, hold := holdOf(t, out)
	if !strings.HasPrefix(id, "vh_") || !strings.HasPrefix(key, "kvh_") || hold["max_seconds"] != float64(600) ||
		hold["included_seconds"] != float64(600) || hold["held_credits"] != float64(0) || hold["included_seconds_left"] != float64(600) ||
		hold["credits_per_minute"] != float64(20) || hold["period_ends"] != r.to.UTC().Format(time.RFC3339) {
		t.Fatalf("the hold: %v", hold)
	}
	voice, _ := out["access_token"].(string)
	base := "/v1/voice/holds/" + id

	for _, c := range []struct{ name, token string }{
		{"no key", ""}, {"the person's session", r.people[0]}, {"the call's voice session", voice},
	} {
		for _, step := range []string{"/open", "/check", "/settle"} {
			if code, out := r.send(r.public, base+step, c.token, `{"seconds":0}`); code != http.StatusUnauthorized || out["error"] != "voice_hold_key_required" {
				t.Errorf("%s with %s: %d %v", step, c.name, code, out)
			}
		}
	}
	other, _, _ := meter.NewVoiceKey()
	if code, out := r.send(r.public, base+"/settle", other, `{"seconds":0}`); code != http.StatusNotFound || out["error"] != "voice_hold_not_found" {
		t.Errorf("settle with another key: %d %v", code, out)
	}
	if code, out := r.send(r.public, "/v1/voice/holds/vh_other/settle", key, `{"seconds":0}`); code != http.StatusNotFound {
		t.Errorf("settle another id with this key: %d %v", code, out)
	}
	if code, out := r.send(r.public, base+"/check", key, `{"seconds":5}`); code != http.StatusConflict || out["error"] != "voice_hold_not_open" {
		t.Errorf("a check before the call opened: %d %v", code, out)
	}
	if code, out := r.send(r.public, base+"/check", key, `{"seconds":-1}`); code != http.StatusBadRequest {
		t.Errorf("a negative count: %d %v", code, out)
	}

	if code, out := r.send(r.public, base+"/open", key, ``); code != http.StatusOK || out["settled"] != false {
		t.Fatalf("open: %d %v", code, out)
	}
	if code, out := r.send(r.public, base+"/settle", key, `{"seconds":0}`); code != http.StatusOK || out["settled"] != true || out["credits"] != float64(0) {
		t.Fatalf("settle: %d %v", code, out)
	}
	if code, out := r.send(r.public, base+"/check", key, `{"seconds":1}`); code != http.StatusConflict || out["error"] != "voice_hold_settled" {
		t.Errorf("a check after the settle: %d %v", code, out)
	}
}

// A call lasts as long as the included minutes and credits allow: with
// nothing included left, 20 credits make a minute's call and 19 none. A
// refused call makes neither a hold nor a session.
func TestAVoiceCallNeedsAMinute(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	r.includedUsed(600)
	r.used(meter.SoloIncludedCredits - 20)
	code, out := r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("20 credits: %d %v", code, out)
	}
	id, key, hold := holdOf(t, out)
	if hold["max_seconds"] != float64(60) || hold["included_seconds"] != float64(0) || hold["held_credits"] != float64(20) {
		t.Fatalf("20 credits' hold: %v", hold)
	}
	if code, out := r.send(r.public, "/v1/voice/holds/"+id+"/settle", key, `{"seconds":0}`); code != http.StatusOK {
		t.Fatalf("settle: %d %v", code, out)
	}
	r.used(1)
	var holds int
	_ = r.pool.QueryRow(r.ctx, `SELECT count(*) FROM cloud_meta.voice_holds WHERE tenant_id = $1`, r.tenantID).Scan(&holds)
	code, out = r.mint(0, 600)
	if code != http.StatusPaymentRequired || out["error"] != meter.WhyVoiceCredits || out["hold"] != nil || out["access_token"] != nil {
		t.Fatalf("19 credits: %d %v", code, out)
	}
	var after int
	_ = r.pool.QueryRow(r.ctx, `SELECT count(*) FROM cloud_meta.voice_holds WHERE tenant_id = $1`, r.tenantID).Scan(&after)
	if after != holds {
		t.Fatalf("a refused call left a hold: %d → %d", holds, after)
	}
	// With included minutes left and no credits, the call is those minutes;
	// with 19 credits too, those minutes and the 57 s the credits pay for.
	r.includedUsed(360)
	code, out = r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("four included minutes and 19 credits: %d %v", code, out)
	}
	hid, hkey, hold := holdOf(t, out)
	if hold["max_seconds"] != float64(297) || hold["included_seconds"] != float64(240) || hold["held_credits"] != float64(19) {
		t.Fatalf("four included minutes and 19 credits' hold: %v", hold)
	}
	if code, out := r.send(r.public, "/v1/voice/holds/"+hid+"/settle", hkey, `{"seconds":0}`); code != http.StatusOK {
		t.Fatalf("settle: %d %v", code, out)
	}
	r.used(19)
	code, out = r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("four included minutes: %d %v", code, out)
	}
	if _, _, hold := holdOf(t, out); hold["max_seconds"] != float64(240) || hold["held_credits"] != float64(0) {
		t.Fatalf("four included minutes' hold: %v", hold)
	}
}

// Two people starting calls at once on one account's last credits: the
// holds are made one at a time, each counting the other's, so together they
// never hold more credits than are left. Company has no included minutes.
func TestTwoVoiceCallsNeverHoldMoreThanIsLeft(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(1), tenant.MetadataKeyBillingSource: "stripe"}, 2)
	r.used(meter.CompanyCreditsPerSeat - 100)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	outs := make([]map[string]any, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], outs[i] = r.mint(i, 600)
		}()
	}
	wg.Wait()
	var held float64
	for i := range 2 {
		if codes[i] == http.StatusCreated {
			_, _, hold := holdOf(t, outs[i])
			if hold["included_seconds"] != float64(0) {
				t.Errorf("Company included %v seconds", hold["included_seconds"])
			}
			held += hold["held_credits"].(float64)
		} else if codes[i] != http.StatusPaymentRequired {
			t.Errorf("call %d: %d %v", i, codes[i], outs[i])
		}
	}
	if held > 100 || held == 0 {
		t.Fatalf("the two calls hold %v credits of the 100 left: %v / %v", held, outs[0], outs[1])
	}
}

// With voice into the spend limit on, two Company calls at once share what's
// left before the limit and never hold past it; off, the same account's
// calls stop where the pooled credits ended.
func TestTwoVoiceCallsIntoTheSpendLimitNeverHoldPastIt(t *testing.T) {
	team := map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(1), tenant.MetadataKeyBillingSource: "stripe"}
	off := newHoldRig(t, team, 1)
	off.used(meter.CompanyCreditsPerSeat)
	if code, out := off.mint(0, 600); code != http.StatusPaymentRequired || out["error"] != meter.WhyVoiceCredits {
		t.Fatalf("off, the pooled credits used: %d %v", code, out)
	}

	team[tenant.MetadataKeyVoiceIntoLimit] = tenant.VoiceIntoLimitValue(true, "alice", time.Now())
	r := newHoldRig(t, team, 2)
	// 300 credits before the default limit: €50 past the pooled 500.
	r.used(meter.CompanyCreditsPerSeat + meter.SpendLimitStepCents/meter.CentsPerCredit - 300)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	outs := make([]map[string]any, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], outs[i] = r.mint(i, 600)
		}()
	}
	wg.Wait()
	var held float64
	for i := range 2 {
		if codes[i] != http.StatusCreated {
			t.Fatalf("call %d: %d %v", i, codes[i], outs[i])
		}
		_, _, hold := holdOf(t, outs[i])
		held += hold["held_credits"].(float64)
	}
	if held != 300 {
		t.Fatalf("the two calls hold %v credits of the 300 before the limit: %v / %v", held, outs[0], outs[1])
	}

	// On, with runs already past the limit: refused with the limit's own
	// code, so the app says the limit, not the credits.
	past := newHoldRig(t, team, 1)
	past.used(meter.CompanyCreditsPerSeat + meter.SpendLimitStepCents/meter.CentsPerCredit + 40)
	if code, out := past.mint(0, 600); code != http.StatusPaymentRequired || out["error"] != meter.WhyCompanyLimit {
		t.Fatalf("on, past the limit: %d %v", code, out)
	}
}

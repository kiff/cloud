package handlers_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: what's read to hold somebody's credits is read on the connection that holds their lock
// Category: availability, money
// Attack: as many accounts as the pool has connections open a browser, a call or a phone line at once: each keeps the connection of its
// lock and asks for another to read its balance, so all of them, and every call after them, wait until somebody gives up
// Refused: each hold is made whole on a pool of one connection, with the stores that production has: the account, its runs, its
// packs, its calls. And its balance counts the hold that was made just before it
func TestCreditsAreHeldOnOneConnection(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, apply := range []func(context.Context, *pgxpool.Pool) error{tenant.ApplyCloudMeta, meter.ApplySchema, packs.ApplySchema, auth.ApplyDeveloperSessionsSchema} {
		if err := apply(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	tenants, credits := tenant.NewPostgresStore(pool), meter.NewPostgres(pool)
	account := tenant.Tenant{ID: tenant.NewID(), Slug: "one-connection", DisplayName: "One", Status: tenant.StatusActive, Metadata: solo}
	if err := tenants.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	h := handlers.NewCreditsHandler(tenants, credits, slog.Default()).WithClock(clock).WithCreditPacks(packs.NewPostgres(pool))
	each := func(what string, do func(context.Context) error) {
		t.Helper()
		short, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		if err := do(short); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}

	phone := &handlers.PhoneLines{Credits: h, Holds: credits, Now: clock}
	each("a phone line", func(ctx context.Context) error {
		_, why, _, err := phone.HoldPhone(ctx, account.ID, "approval", "op-1", 10)
		if why != "" {
			t.Errorf("a phone line is refused: %s", why)
		}
		return err
	})

	sessions := auth.NewPostgresDeveloperSessionStore(pool)
	parent, _ := auth.NewDevSessionToken()
	if err := sessions.Insert(ctx, auth.DeveloperSession{ID: "one-parent", Subject: "ana", Tenant: account.ID, TokenHash: parent.Hash, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	voice := handlers.NewVoiceMeter(h, credits)
	var grant handlers.VoiceHoldGrant
	each("a call", func(ctx context.Context) error {
		call, _ := auth.NewDevSessionToken()
		return sessions.InsertVoiceSessionWithin(ctx, auth.DeveloperSession{ID: "one-call", Subject: "ana", Tenant: account.ID, TokenHash: call.Hash, CreatedAt: now,
			ExpiresAt: now.Add(time.Hour), Purpose: auth.SessionPurposeVoice, TafID: "taf", AgentID: "agent", ParentID: "one-parent", ApprovalMode: auth.ApprovalModeView}, now,
			func(ctx context.Context, tx pgx.Tx) (err error) {
				grant, err = voice.Hold(ctx, tx, handlers.VoiceHoldAsk{Tenant: account.ID, Taf: "taf", Agent: "agent", Subject: "ana", Session: "one-call", Want: 60}, now)
				return err
			})
	})
	hash := meter.VoiceKeyHash(grant.Key)
	each("a call that goes on", func(ctx context.Context) error {
		if _, err := credits.OpenVoiceHold(ctx, grant.Hold.ID, hash, now); err != nil {
			return err
		}
		v, err := credits.ExtendVoiceHold(ctx, grant.Hold.ID, hash, "more", now, voice.More)
		if err == nil && v.MaxSeconds <= grant.Hold.MaxSeconds {
			t.Errorf("it goes on for no longer: %d, was %d", v.MaxSeconds, grant.Hold.MaxSeconds)
		}
		return err
	})

	before, err := credits.RunTotals(ctx, account.ID, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handlers.NewBrowserHoldsHandler(h, credits, slog.Default()).WithClock(clock).Register(mux)
	each("a browser", func(ctx context.Context) error {
		req := httptest.NewRequest(http.MethodPost, "/v1/browser/holds", strings.NewReader(`{"session":"session-1","bound_seconds":600}`))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(auth.WithIdentity(ctx, auth.Identity{Tenant: account.ID, Subject: "planque", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}})))
		if rec.Code != http.StatusCreated {
			return fmt.Errorf("%d %s", rec.Code, rec.Body)
		}
		return nil
	})
	after, err := credits.RunTotals(ctx, account.ID, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0))
	if err != nil || before.Held == 0 || after.Held <= before.Held {
		t.Errorf("held before the browser %d and after it %d, %v", before.Held, after.Held, err)
	}
}

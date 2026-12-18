package auth_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// checkBrowserPasskeys runs the browser add's half of the PasskeyStore contract: a held passkey is kept with its hold and
// approves nothing until it ends; a credential is found on any account, held or not; the day counts count every browser
// add, held and cancelled ones too; and a held passkey is removed only in its hold, by its id or its cancel token, once.
func checkBrowserPasskeys(t *testing.T, store auth.PasskeyStore, tenantID, otherTenant string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	hold := now.Add(auth.PasskeyEmailHold)
	cancel := auth.CancelTokenHash("token-" + tenantID)
	held := auth.StoredPasskey{Passkey: auth.Passkey{ID: []byte("cred-held-" + tenantID), Tenant: tenantID, PublicKey: p256(t)},
		Subject: "ana", KeyID: auth.NewPasskeyID(), Name: "Mac", CreatedAt: now, AddedBy: auth.PasskeyAddedByEmail, HoldUntil: &hold, CancelHash: cancel}
	if err := store.Insert(ctx, held); err != nil {
		t.Fatal(err)
	}
	other := auth.StoredPasskey{Passkey: auth.Passkey{ID: []byte("cred-other-" + tenantID), Tenant: tenantID, PublicKey: p256(t)},
		Subject: "ben", KeyID: auth.NewPasskeyID(), CreatedAt: now, AddedBy: auth.PasskeyAddedByPasskey}
	if err := store.Insert(ctx, other); err != nil {
		t.Fatal(err)
	}
	got, err := store.Find(ctx, tenantID, held.ID)
	if err != nil || got.AddedBy != auth.PasskeyAddedByEmail || got.HoldUntil == nil || !got.HoldUntil.Equal(hold) {
		t.Fatalf("found %+v, %v: want it kept with its hold", got, err)
	}
	if got.Approves(now) || !got.Held(now) || !got.Approves(hold) {
		t.Fatal("a held passkey approves before its hold ends, or not after")
	}
	// A credential is found on any account, held or not.
	if on, err := store.CredentialRegistered(ctx, held.ID); err != nil || !on {
		t.Fatalf("a held credential: %v, %v", on, err)
	}
	if on, _ := store.CredentialRegistered(ctx, []byte("nobody's")); on {
		t.Fatal("an unknown credential is on an account")
	}
	// The day counts.
	if p, a, err := store.BrowserAdds(ctx, tenantID, "ana", now.Add(-time.Hour)); err != nil || p != 1 || a != 2 {
		t.Fatalf("counts %d %d %v: want 1 for ana, 2 for the account", p, a, err)
	}
	if p, a, _ := store.BrowserAdds(ctx, otherTenant, "ana", now.Add(-time.Hour)); p != 0 || a != 0 {
		t.Fatal("another account's adds counted")
	}
	// Removed only in the hold: the not-held one isn't, by id; the held one is, once; the cancel token then finds nothing.
	if err := store.RevokeHeld(ctx, tenantID, other.KeyID, now); !errors.Is(err, auth.ErrPasskeyNotFound) {
		t.Fatalf("a passkey not held, removed as held: %v", err)
	}
	if err := store.RevokeHeld(ctx, otherTenant, held.KeyID, now); !errors.Is(err, auth.ErrPasskeyNotFound) {
		t.Fatalf("removed from another account: %v", err)
	}
	if _, err := store.CancelHeld(ctx, cancel, hold.Add(time.Second)); !errors.Is(err, auth.ErrPasskeyNotFound) {
		t.Fatalf("the link after the hold: %v", err)
	}
	gone, err := store.CancelHeld(ctx, cancel, now)
	if err != nil || gone.KeyID != held.KeyID {
		t.Fatalf("the link in the hold: %+v %v", gone, err)
	}
	if _, err := store.CancelHeld(ctx, cancel, now); !errors.Is(err, auth.ErrPasskeyNotFound) {
		t.Fatalf("the link twice: %v", err)
	}
	if got, _ := store.Find(ctx, tenantID, other.ID); got.IsRevoked() {
		t.Fatal("the link removed another passkey")
	}
	// Cancelled ones still count.
	if p, _, _ := store.BrowserAdds(ctx, tenantID, "ana", now.Add(-time.Hour)); p != 1 {
		t.Fatalf("ana's cancelled add counted %d, want 1", p)
	}
	if !bytes.Equal(gone.ID, held.ID) {
		t.Fatal("the link answered another passkey")
	}
}

func TestMemoryBrowserPasskeys(t *testing.T) {
	checkBrowserPasskeys(t, auth.NewMemoryPasskeyStore(), "t_one", "t_two")
}

func TestPostgresBrowserPasskeys(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyPasskeysSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenantID, otherTenant := tenant.NewID(), tenant.NewID()
	seedTenant(t, pool, tenantID)
	seedTenant(t, pool, otherTenant)
	checkBrowserPasskeys(t, auth.NewPostgresPasskeyStore(pool), tenantID, otherTenant)
}

// Invariant: a passkey's hold is written once, at the add, from the server's clock: no update sets, moves or clears it,
// nor how it was added. Category: account auth. Attack: a later write (a counter, a confirm, a stray UPDATE) shortens a
// held passkey's day, so it approves before the account's owners and admins could stop it.
func TestPostgresAHeldPasskeysHoldIsWrittenOnce(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyPasskeysSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresPasskeyStore(pool)
	now := time.Now().UTC().Truncate(time.Second)
	hold := now.Add(auth.PasskeyEmailHold)
	p := auth.StoredPasskey{Passkey: auth.Passkey{ID: []byte("cred-once"), Tenant: tenantID, PublicKey: p256(t)},
		Subject: "ana", KeyID: auth.NewPasskeyID(), CreatedAt: now, AddedBy: auth.PasskeyAddedByEmail, HoldUntil: &hold}
	if err := store.Insert(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.passkeys SET hold_until = NOW() - INTERVAL '1 hour', added_by = '' WHERE credential_id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSignCount(ctx, tenantID, p.ID, 3, true); err != nil {
		t.Fatal(err)
	}
	got, err := store.Find(ctx, tenantID, p.ID)
	if err != nil || got.HoldUntil == nil || !got.HoldUntil.Equal(hold) || got.AddedBy != auth.PasskeyAddedByEmail {
		t.Fatalf("after updates: %+v %v: want the hold and how it was added as written", got, err)
	}
}

// Invariant: a browser's add flow is taken once, by its own person and account, before it expires; an email code counts
// five wrong tries, then the flow is spent; a new start spends the old. Category: account auth. Attack: a code guessed
// past five tries, replayed, or carried into another person's flow.
func checkBrowserFlows(t *testing.T, flows auth.BrowserFlows, tenantID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	start := func(subject, code string) []byte {
		id, _ := auth.NewBrowserFlowID()
		h := auth.BrowserFlowHash(id)
		f := auth.BrowserFlow{FlowHash: h, Tenant: tenantID, Subject: subject, IssuedAt: now.Format(time.RFC3339), Path: auth.BrowserFlowPasskey, ExpiresAt: now.Add(auth.BrowserFlowTTL)}
		if code != "" {
			f.Path, f.CodeHash = auth.BrowserFlowEmail, auth.BrowserCodeHash(h, code)
		}
		if err := flows.Start(ctx, f); err != nil {
			t.Fatal(err)
		}
		return h
	}
	a := start("ana", "123456")
	if _, err := flows.Take(ctx, a, tenantID, "ben", "123456", now); !errors.Is(err, auth.ErrBrowserFlow) {
		t.Fatalf("another person: %v", err)
	}
	for i := 1; i <= auth.BrowserFlowTries; i++ {
		_, err := flows.Take(ctx, a, tenantID, "ana", "654321", now)
		want := auth.ErrBrowserFlowCode
		if i == auth.BrowserFlowTries {
			want = auth.ErrBrowserFlowSpent
		}
		if !errors.Is(err, want) {
			t.Fatalf("wrong code %d: %v, want %v", i, err, want)
		}
	}
	if _, err := flows.Take(ctx, a, tenantID, "ana", "123456", now); !errors.Is(err, auth.ErrBrowserFlow) {
		t.Fatalf("the right code after the last try: %v", err)
	}
	b := start("eve", "111111")
	if _, err := flows.Take(ctx, b, tenantID, "eve", "111111", now.Add(auth.BrowserFlowTTL)); !errors.Is(err, auth.ErrBrowserFlow) {
		t.Fatalf("expired: %v", err)
	}
	c := start("ana", "222222")
	d := start("ana", "333333")
	if _, err := flows.Take(ctx, c, tenantID, "ana", "222222", now); !errors.Is(err, auth.ErrBrowserFlow) {
		t.Fatalf("a start spends the old one: %v", err)
	}
	f, err := flows.Take(ctx, d, tenantID, "ana", "333333", now)
	if err != nil || f.Path != auth.BrowserFlowEmail || f.IssuedAt != now.Format(time.RFC3339) {
		t.Fatalf("the right code: %+v %v", f, err)
	}
	if _, err := flows.Take(ctx, d, tenantID, "ana", "333333", now); !errors.Is(err, auth.ErrBrowserFlow) {
		t.Fatalf("twice: %v", err)
	}
	// The codes sent: ana's email-path starts today, the passkey path not counted.
	if n, err := flows.CodesSent(ctx, tenantID, "ana", now.Add(-time.Hour)); err != nil || n != 3 {
		t.Fatalf("codes sent %d %v, want 3", n, err)
	}
	if n, _ := flows.CodesSent(ctx, tenantID, "ana", now.Add(time.Hour)); n != 0 {
		t.Fatalf("codes sent since later: %d", n)
	}
	// A fourth email start in 24 hours is refused where it would be kept.
	id, _ := auth.NewBrowserFlowID()
	h := auth.BrowserFlowHash(id)
	if err := flows.Start(ctx, auth.BrowserFlow{FlowHash: h, Tenant: tenantID, Subject: "ana", IssuedAt: now.Format(time.RFC3339), Path: auth.BrowserFlowEmail,
		CodeHash: auth.BrowserCodeHash(h, "999999"), ExpiresAt: now.Add(auth.BrowserFlowTTL)}); !errors.Is(err, auth.ErrBrowserCodeCap) {
		t.Fatalf("a %dth code: %v, want ErrBrowserCodeCap", auth.BrowserCodesADay+1, err)
	}
	p := start("ben", "")
	if f, err := flows.Take(ctx, p, tenantID, "ben", "", now); err != nil || f.Path != auth.BrowserFlowPasskey {
		t.Fatalf("the passkey path: %+v %v", f, err)
	}
}

func TestMemoryBrowserFlows(t *testing.T) {
	checkBrowserFlows(t, auth.NewMemoryBrowserFlows(), "t_one")
}

func TestPostgresBrowserFlows(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyPasskeysSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	checkBrowserFlows(t, auth.NewPostgresBrowserFlows(pool), tenantID)
}

var _ = (*pgxpool.Pool)(nil)

// Invariant: the code cap holds under starts at once: of many email starts sent together, exactly BrowserCodesADay are
// kept. Category: account auth. Attack: parallel starts each read the count before any is kept, and more codes go out.
func TestPostgresTheCodeCapHoldsForStartsAtOnce(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyPasskeysSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	flows := auth.NewPostgresBrowserFlows(pool)
	now := time.Now().UTC().Truncate(time.Second)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			id, _ := auth.NewBrowserFlowID()
			h := auth.BrowserFlowHash(id)
			errs <- flows.Start(ctx, auth.BrowserFlow{FlowHash: h, Tenant: tenantID, Subject: "ana", IssuedAt: now.Format(time.RFC3339),
				Path: auth.BrowserFlowEmail, CodeHash: auth.BrowserCodeHash(h, "123456"), ExpiresAt: now.Add(auth.BrowserFlowTTL)})
		}()
	}
	kept, capped := 0, 0
	for i := 0; i < 8; i++ {
		switch err := <-errs; {
		case err == nil:
			kept++
		case errors.Is(err, auth.ErrBrowserCodeCap):
			capped++
		default:
			t.Fatal(err)
		}
	}
	if kept != auth.BrowserCodesADay || capped != 8-auth.BrowserCodesADay {
		t.Fatalf("kept %d, capped %d: want %d kept", kept, capped, auth.BrowserCodesADay)
	}
}

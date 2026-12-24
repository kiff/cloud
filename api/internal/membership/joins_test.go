package membership_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/membership"
)

// joinStore is a store that writes memberships and tells who joined.
type joinStore interface {
	membership.Store
	membership.Joins
}

// tellJoins is everybody not told yet in one account, by subject.
func tellJoins(t *testing.T, st joinStore, tenantID string) []membership.Join {
	t.Helper()
	js, err := st.JoinsToTell(context.Background(), 0x7fff)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(js, func(j membership.Join) bool { return j.TenantID != tenantID })
}

// Every way into an account that had somebody is told once each time, the
// first person isn't, and nothing else that happens to a member is.
func joinsFlow(t *testing.T, st joinStore, tenantID string) {
	t.Helper()
	ctx, svc := context.Background(), membership.NewService(st)
	alice := membership.Actor{Subject: tenantID + "-alice"}
	bo := membership.Actor{Subject: tenantID + "-bo"}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	invite := func() membership.Member {
		t.Helper()
		_, tok, err := svc.CreateInvite(ctx, tenantID, alice, membership.InviteRequest{Email: "bo@example.com", Role: membership.RoleEditor})
		must(err)
		if n := len(tellJoins(t, st, tenantID)); n != 0 {
			t.Fatalf("an invitation nobody accepted yet: %d to tell", n)
		}
		m, err := svc.AcceptInvite(ctx, tok, bo)
		must(err)
		return m
	}
	// one is the one join not told yet, marked told.
	one := func(why, id string) membership.Join {
		t.Helper()
		js := tellJoins(t, st, tenantID)
		if len(js) != 1 || js[0].ID != id || js[0].Subject != bo.Subject || js[0].JoinedAt.IsZero() {
			t.Fatalf("%s: to tell %+v, want %s", why, js, bo.Subject)
		}
		must(st.MarkJoinsTold(ctx, js))
		if again := tellJoins(t, st, tenantID); len(again) != 0 {
			t.Fatalf("%s: told, and still to tell: %+v", why, again)
		}
		return js[0]
	}

	_, err := svc.EnsureFounder(ctx, tenantID, alice.Subject)
	must(err)
	if js := tellJoins(t, st, tenantID); len(js) != 0 {
		t.Fatalf("the account's first person is told: %+v", js)
	}
	m := invite()
	first := one("an invitation accepted", m.ID)

	_, _, err = svc.ChangeRole(ctx, tenantID, alice, bo.Subject, membership.RoleAdmin)
	must(err)
	_, err = svc.Suspend(ctx, tenantID, alice, bo.Subject)
	must(err)
	if js := tellJoins(t, st, tenantID); len(js) != 0 {
		t.Fatalf("a role changed or a suspension is told: %+v", js)
	}
	_, err = svc.Reactivate(ctx, tenantID, alice, bo.Subject)
	must(err)
	// A mark for the time before doesn't take this one with it.
	must(st.MarkJoinsTold(ctx, []membership.Join{first}))
	if back := one("let back in", m.ID); !back.JoinedAt.After(first.JoinedAt) {
		t.Fatalf("let back in at %v, first in at %v", back.JoinedAt, first.JoinedAt)
	}
	// The first person, let back in by the other, came in as anybody does.
	_, err = svc.Suspend(ctx, tenantID, bo, alice.Subject)
	must(err)
	_, err = svc.Reactivate(ctx, tenantID, bo, alice.Subject)
	must(err)
	if js := tellJoins(t, st, tenantID); len(js) != 1 || js[0].Subject != alice.Subject {
		t.Fatalf("the first person let back in: %+v", js)
	} else {
		must(st.MarkJoinsTold(ctx, js))
	}

	_, err = svc.Remove(ctx, tenantID, alice, bo.Subject)
	must(err)
	again := invite()
	one("invited again after being removed", again.ID)
	// Somebody removed before the pass came by was in the account all the same.
	_, err = svc.Remove(ctx, tenantID, alice, bo.Subject)
	must(err)
	last := invite()
	_, err = svc.Remove(ctx, tenantID, alice, bo.Subject)
	must(err)
	one("in, and removed before the pass", last.ID)
}

func TestMemoryJoinsToTell(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	st := membership.NewMemoryStore().WithClock(func() time.Time { now = now.Add(time.Second); return now })
	joinsFlow(t, st, "t1")
	// Another account's are its own, the earliest first, as many as asked for.
	for _, id := range []string{"t2", "t3"} {
		svc := membership.NewService(st)
		if _, err := svc.EnsureFounder(context.Background(), id, id+"-alice"); err != nil {
			t.Fatal(err)
		}
		_, tok, _ := svc.CreateInvite(context.Background(), id, membership.Actor{Subject: id + "-alice"}, membership.InviteRequest{Email: "b@example.com", Role: membership.RoleViewer})
		if _, err := svc.AcceptInvite(context.Background(), tok, membership.Actor{Subject: id + "-bo"}); err != nil {
			t.Fatal(err)
		}
	}
	if js, _ := st.JoinsToTell(context.Background(), 1); len(js) != 1 || js[0].TenantID != "t2" {
		t.Fatalf("one at most, the earliest: %+v", js)
	}
}

func TestPostgresJoinsToTell(t *testing.T) {
	pool, st := pgStore(t)
	seedTenant(t, pool, "pg-joins")
	joinsFlow(t, st, "pg-joins")
}

// Nobody who was here when the column came is told, and neither is somebody
// the backfill gives an account's first membership. A row written with no
// word of when they came in, as a KIFF from before the column does, is told.
func TestPostgresJoinsStartWithNobodyToTell(t *testing.T) {
	pool, st := pgStore(t)
	ctx := context.Background()
	for _, id := range []string{"pg-joins-here", "pg-joins-first"} {
		seedTenant(t, pool, id)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO cloud_meta.subject_tenants (subject, tenant_id) VALUES ('pg-joins-owner', 'pg-joins-first')
		ON CONFLICT (subject) DO UPDATE SET tenant_id = EXCLUDED.tenant_id`)
	if _, err := membership.Backfill(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if js := tellJoins(t, st, "pg-joins-first"); len(js) != 0 {
		t.Fatalf("the backfill's first person is told: %+v", js)
	}

	withoutColumns(t, pool, func(tx func(string, ...any)) {
		tx(`INSERT INTO cloud_meta.tenant_memberships (id, tenant_id, subject, role, status)
			VALUES ('mem-here-1', 'pg-joins-here', 'pg-here-alice', 'admin', 'active'), ('mem-here-2', 'pg-joins-here', 'pg-here-bo', 'viewer', 'active')`)
	})
	if js := tellJoins(t, st, "pg-joins-here"); len(js) != 0 {
		t.Fatalf("people who were here before the column are told: %+v", js)
	}
	exec(`INSERT INTO cloud_meta.tenant_memberships (id, tenant_id, subject, role, status) VALUES ('mem-here-3', 'pg-joins-here', 'pg-here-cy', 'viewer', 'active')`)
	if js := tellJoins(t, st, "pg-joins-here"); len(js) != 1 || js[0].Subject != "pg-here-cy" {
		t.Fatalf("a row from a KIFF before the column: %+v", js)
	}
}

// withoutColumns runs f on the table as it was before joined_at, then brings
// the schema up as a start of KIFF does.
func withoutColumns(t *testing.T, pool *pgxpool.Pool, f func(func(string, ...any))) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE cloud_meta.tenant_memberships DROP COLUMN joined_at, DROP COLUMN join_told_at`)
	f(exec)
	exec(membership.SchemaSQL())
}

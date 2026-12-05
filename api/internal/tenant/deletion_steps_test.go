package tenant_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

// receiver is a fake tafs cloud or planque: it records each step, in order,
// across receivers, and fails a step while fail names it.
type receiver struct {
	name string
	log  *[]string
	fail map[string]bool
}

func (r *receiver) Name() string { return r.name }
func (r *receiver) Step(_ context.Context, id, step string) error {
	*r.log = append(*r.log, r.name+" "+step+" "+id)
	if r.fail[step] {
		return errors.New("down")
	}
	return nil
}

type deprov struct{ log *[]string }

func (d deprov) Deprovision(_ context.Context, id string) error {
	*d.log = append(*d.log, "kiff deprovision "+id)
	return nil
}

func deleted(t *testing.T, s *tenant.MemoryStore, via string, ends time.Time) string {
	t.Helper()
	ctx := context.Background()
	tt := sampleTenant(fmt.Sprintf("t%d", time.Now().UnixNano()))
	if err := s.Create(ctx, tt); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, tt.ID, tenant.StatusDeletedPending, nil); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{tenant.MetadataKeyDeletedVia: via, tenant.MetadataKeyGraceWindowEnds: ends.UTC().Format(time.RFC3339)} {
		if err := s.SetMetadata(ctx, tt.ID, k, v); err != nil {
			t.Fatal(err)
		}
	}
	return tt.ID
}

// A dashboard deletion halts the account at each receiver once, a failed
// halt is sent again, a restore resumes each receiver that halted, and an app
// deletion is never touched (design: account deletion, tests 1, 2 and 8).
func TestReconcileDeletionSteps(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	s := tenant.NewMemoryStore()
	var log []string
	tafs := &receiver{name: "tafs", log: &log, fail: map[string]bool{}}
	planque := &receiver{name: "planque", log: &log, fail: map[string]bool{"halt": true}}
	rs := []tenant.DeletionReceiver{tafs, planque}
	web := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, 30))
	_ = deleted(t, s, tenant.DeletedViaApp, now.AddDate(0, 0, 30))

	sum, err := tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil)
	if err != nil || sum.Halted != 1 || sum.Failed != 1 || !slices.Equal(log, []string{"tafs halt " + web, "planque halt " + web}) {
		t.Fatalf("first: %+v %v %v (the app's deletion is never sent a step)", sum, err, log)
	}
	// planque's failed halt is owed: sent again, and tafs's isn't.
	planque.fail = map[string]bool{}
	log = nil
	if sum, _ := tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); sum.Halted != 1 || !slices.Equal(log, []string{"planque halt " + web}) {
		t.Fatalf("again: %+v %v", sum, log)
	}
	// Nothing owed: nothing sent.
	log = nil
	if _, _ = tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); len(log) != 0 {
		t.Fatalf("nothing owed, sent %v", log)
	}
	// Restored: each receiver that halted resumes, once, and the record goes.
	if err := s.SetStatus(ctx, web, tenant.StatusActive, nil); err != nil {
		t.Fatal(err)
	}
	log = nil
	if sum, _ := tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); sum.Resumed != 2 || len(log) != 2 {
		t.Fatalf("resume: %+v %v", sum, log)
	}
	got, _ := s.Get(ctx, web)
	if _, ok := got.Metadata[tenant.MetadataKeyDeletionHalts]; ok {
		t.Fatalf("halts kept after the resumes: %v", got.Metadata)
	}
	log = nil
	if _, _ = tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); len(log) != 0 {
		t.Fatalf("resumed twice: %v", log)
	}
	// No receivers: nothing at all.
	if sum, err := tenant.ReconcileDeletionSteps(ctx, s, nil, now, nil); err != nil || sum != (tenant.ReconcileSummary{}) {
		t.Fatalf("no receivers: %+v %v", sum, err)
	}
}

// The window ends: nothing is erased before it; after it, tafs cloud then
// planque erase, then KIFF scrubs, last. A receiver that fails leaves the
// account erasing, restorable no more, and the next sweep finishes it. An app
// deletion goes straight to KIFF's scrub (design: tests 3, 4 and 8).
func TestSweepErasesAtTheReceiversFirst(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	s := tenant.NewMemoryStore()
	var log []string
	tafs := &receiver{name: "tafs", log: &log, fail: map[string]bool{}}
	planque := &receiver{name: "planque", log: &log, fail: map[string]bool{"erase": true}}
	rs := []tenant.DeletionReceiver{tafs, planque}
	web := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, 30))

	// Day 30, still inside the window: nothing.
	if _, err := tenant.SweepExpiredAt(ctx, s, deprov{&log}, rs, now.AddDate(0, 0, 29), false, nil); err != nil || len(log) != 0 {
		t.Fatalf("inside the window: %v %v", log, err)
	}
	// Day 31: tafs erases, planque fails, KIFF isn't scrubbed, and the account is erasing.
	sum, _ := tenant.SweepExpiredAt(ctx, s, deprov{&log}, rs, now.AddDate(0, 0, 31), false, nil)
	if sum.Failed != 1 || !slices.Equal(log, []string{"tafs erase " + web, "planque erase " + web}) {
		t.Fatalf("a receiver failed: %+v %v", sum, log)
	}
	got, _ := s.Get(ctx, web)
	if got.Status != tenant.StatusDeletedPending || tenant.DeletionStateOf(got).State != tenant.DeletionErasing {
		t.Fatalf("after a failed erase: %s %+v", got.Status, tenant.DeletionStateOf(got))
	}
	// An erasing account takes no halt from the reconciler.
	log = nil
	if _, _ = tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); len(log) != 0 {
		t.Fatalf("halted while erasing: %v", log)
	}
	// The next sweep finishes it: both receivers again (each from where it was), then KIFF last.
	planque.fail = map[string]bool{}
	sum, _ = tenant.SweepExpiredAt(ctx, s, deprov{&log}, rs, now.AddDate(0, 0, 32), false, nil)
	if sum.Scrubbed != 1 || !slices.Equal(log, []string{"tafs erase " + web, "planque erase " + web, "kiff deprovision " + web}) {
		t.Fatalf("finished: %+v %v", sum, log)
	}

	// An app deletion: KIFF's scrub alone, as before.
	log = nil
	app := deleted(t, s, tenant.DeletedViaApp, now)
	if sum, _ := tenant.SweepExpiredAt(ctx, s, deprov{&log}, rs, now.AddDate(0, 0, 1), false, nil); sum.Scrubbed != 1 || !slices.Equal(log, []string{"kiff deprovision " + app}) {
		t.Fatalf("app deletion: %+v %v", sum, log)
	}
}

// What a receiver reads back: the state, where the deletion came from (an
// app intent reads as the app's), and the window's end.
func TestDeletionStateOf(t *testing.T) {
	ends := "2027-01-04T15:00:00Z"
	for _, tc := range []struct {
		name string
		t    tenant.Tenant
		want tenant.DeletionState
	}{
		{"active", tenant.Tenant{Status: tenant.StatusActive}, tenant.DeletionState{State: tenant.DeletionActive}},
		{"deleted on the web", tenant.Tenant{Status: tenant.StatusDeletedPending, Metadata: map[string]any{tenant.MetadataKeyDeletedVia: "web", tenant.MetadataKeyGraceWindowEnds: ends}},
			tenant.DeletionState{State: tenant.DeletionDeletedPending, DeletedVia: "web", WindowEnds: ends}},
		{"an app intent", tenant.Tenant{Status: tenant.StatusDeletedPending, Metadata: map[string]any{tenant.MetadataKeyDeleteIntent: "x", tenant.MetadataKeyGraceWindowEnds: ends}},
			tenant.DeletionState{State: tenant.DeletionDeletedPending, DeletedVia: "app", WindowEnds: ends}},
		{"erasing", tenant.Tenant{Status: tenant.StatusDeletedPending, Metadata: map[string]any{tenant.MetadataKeyDeletedVia: "web", tenant.MetadataKeyGraceWindowEnds: ends, tenant.MetadataKeyErasingAt: ends}},
			tenant.DeletionState{State: tenant.DeletionErasing, DeletedVia: "web", WindowEnds: ends}},
		{"suspended", tenant.Tenant{Status: tenant.StatusSuspended}, tenant.DeletionState{State: tenant.DeletionOther}},
	} {
		if got := tenant.DeletionStateOf(tc.t); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A halt that was sent but never answered may have landed: a restore resumes
// at that receiver too, and the records go once every resume is answered.
func TestARestoreResumesWhereAHaltWasSentUnanswered(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	s := tenant.NewMemoryStore()
	var log []string
	tafs := &receiver{name: "tafs", log: &log, fail: map[string]bool{}}
	planque := &receiver{name: "planque", log: &log, fail: map[string]bool{"halt": true}}
	rs := []tenant.DeletionReceiver{tafs, planque}
	web := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, 30))
	if _, err := tenant.ReconcileDeletionStepsFor(ctx, s, rs, web, now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, web, tenant.StatusActive, nil); err != nil {
		t.Fatal(err)
	}
	log = nil
	sum, err := tenant.ReconcileDeletionStepsFor(ctx, s, rs, web, now, nil)
	if err != nil || sum.Resumed != 2 || !slices.Equal(log, []string{"tafs resume " + web, "planque resume " + web}) {
		t.Fatalf("resume: %+v %v %v (planque's unanswered halt is resumed too)", sum, err, log)
	}
	got, _ := s.Get(ctx, web)
	for _, k := range []string{tenant.MetadataKeyDeletionHalts, tenant.MetadataKeyDeletionHaltsSent} {
		if _, ok := got.Metadata[k]; ok {
			t.Fatalf("%s kept after every resume was answered: %v", k, got.Metadata)
		}
	}
	// Restored, nothing owed: the reconcile lists it no more.
	log = nil
	if _, _ = tenant.ReconcileDeletionSteps(ctx, s, rs, now, nil); len(log) != 0 {
		t.Fatalf("resumed twice: %v", log)
	}
}

// The delete's and the restore's own kick sends that account's steps alone.
func TestReconcileDeletionStepsForOneAccount(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	s := tenant.NewMemoryStore()
	var log []string
	rs := []tenant.DeletionReceiver{&receiver{name: "tafs", log: &log, fail: map[string]bool{}}}
	one := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, 30))
	other := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, 30))
	if sum, err := tenant.ReconcileDeletionStepsFor(ctx, s, rs, one, now, nil); err != nil || sum.Halted != 1 || !slices.Equal(log, []string{"tafs halt " + one}) {
		t.Fatalf("kick: %+v %v %v (only %s, never %s)", sum, err, log, one, other)
	}
	// An account no one has: nothing.
	log = nil
	if sum, err := tenant.ReconcileDeletionStepsFor(ctx, s, rs, "t_none", now, nil); err != nil || sum != (tenant.ReconcileSummary{}) || len(log) != 0 {
		t.Fatalf("unknown: %+v %v %v", sum, err, log)
	}
}

// The sweep's erasing stamp holds only on an account still deleted_pending: a
// restore that landed first wins, and the stamp is refused.
func TestStampErasingOnlyWhileDeletedPending(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	s := tenant.NewMemoryStore()
	id := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, -1))
	if err := s.SetStatus(ctx, id, tenant.StatusActive, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.StampErasing(ctx, id, now); !errors.Is(err, tenant.ErrStatusChanged) {
		t.Fatalf("stamp after a restore: %v, want ErrStatusChanged", err)
	}
	got, _ := s.Get(ctx, id)
	if _, ok := got.Metadata[tenant.MetadataKeyErasingAt]; ok {
		t.Fatalf("stamped a restored account: %v", got.Metadata)
	}
	id2 := deleted(t, s, tenant.DeletedViaWeb, now.AddDate(0, 0, -1))
	if err := s.StampErasing(ctx, id2, now); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, id2)
	if v, _ := got.Metadata[tenant.MetadataKeyErasingAt].(string); v != now.Format(time.RFC3339) {
		t.Fatalf("erasing_at %q", v)
	}
}

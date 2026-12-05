package tenant

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// An account deleted from KIFF's dashboard (not the app) reaches tafs cloud
// and planque too: KIFF halts it there at once, resumes it there on a restore
// inside the grace window, and erases it there before KIFF's own scrub once
// the window has ended. The app's own deletion is signed on the phone and
// finishes on its own path; nothing here touches it.

const (
	// MetadataKeyDeletionHalts records, per receiver, when it took the
	// deletion's halt (receiver → RFC 3339): what a restore resumes.
	MetadataKeyDeletionHalts = "deletion_halts"
	// MetadataKeyDeletionHaltsSent records, per receiver, when a halt was
	// first sent, before its answer came: a halt that landed but whose 2xx
	// KIFF never got (a timeout) is resumed all the same on a restore.
	MetadataKeyDeletionHaltsSent = "deletion_halts_sent"
	// MetadataKeyErasingAt is when the sweep began erasing the account
	// at the receivers: from then on a restore is refused.
	MetadataKeyErasingAt = "erasing_at"
	// MetadataKeyDeleteIntent is the app's signed deletion intent: an
	// account carrying one is the app's to finish.
	MetadataKeyDeleteIntent = "delete_intent"
)

// The deletion state KIFF reports to a receiver (DeletionStateOf).
const (
	DeletionActive         = "active"
	DeletionDeletedPending = "deleted_pending"
	DeletionErasing        = "erasing"
	DeletionOther          = "other"
)

// DeletionReceiver is a service that takes KIFF's deletion steps for an
// account: tafs cloud or planque.
type DeletionReceiver interface {
	Name() string
	// Step asks the receiver to take step (permit.StepHalt, StepResume or
	// StepErase) on tenantID. Done, or already done, is nil.
	Step(ctx context.Context, tenantID, step string) error
}

// ErrErasing refuses a restore once the sweep began erasing the account.
var ErrErasing = errors.New("tenant: the account is being erased")

// AppDeletion says whether t was deleted from the app, which finishes on its
// own path (the phone's signed intent).
func AppDeletion(t Tenant) bool {
	via, _ := t.Metadata[MetadataKeyDeletedVia].(string)
	intent, _ := t.Metadata[MetadataKeyDeleteIntent].(string)
	return via == DeletedViaApp || intent != ""
}

// DeletionState is what KIFF tells a receiver about an account before it
// takes a step: its state, where its deletion came from, and when its grace
// window ends.
type DeletionState struct {
	State      string `json:"state"`
	DeletedVia string `json:"deleted_via,omitempty"`
	WindowEnds string `json:"window_ends,omitempty"`
}

// DeletionStateOf is t as a receiver reads it.
func DeletionStateOf(t Tenant) DeletionState {
	s := DeletionState{State: DeletionOther}
	switch t.Status {
	case StatusActive:
		s.State = DeletionActive
	case StatusDeletedPending:
		s.State = DeletionDeletedPending
		if erasing, _ := t.Metadata[MetadataKeyErasingAt].(string); erasing != "" {
			s.State = DeletionErasing
		}
	}
	if t.Status == StatusDeletedPending {
		s.DeletedVia, _ = t.Metadata[MetadataKeyDeletedVia].(string)
		if AppDeletion(t) {
			s.DeletedVia = DeletedViaApp
		}
		s.WindowEnds, _ = t.Metadata[MetadataKeyGraceWindowEnds].(string)
	}
	return s
}

// deletionHalts is t's record of the receivers that took its halt.
func deletionHalts(t Tenant) map[string]string {
	return stepRecord(t, MetadataKeyDeletionHalts)
}

// stepRecord is t's receiver → RFC 3339 record under key.
func stepRecord(t Tenant, key string) map[string]string {
	out := map[string]string{}
	switch m := t.Metadata[key].(type) {
	case map[string]any:
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
	case map[string]string:
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// ReconcileSummary is what one reconcile did.
type ReconcileSummary struct {
	Halted  int `json:"halted"`
	Resumed int `json:"resumed"`
	Failed  int `json:"failed"`
}

// ReconcileDeletionSteps sends the steps the accounts are owed: a halt to
// each receiver that hasn't taken one, for every account deleted from the
// dashboard and not yet being erased; and a resume to each receiver that took
// a halt, for every account restored since. A step that fails stays owed and
// is sent again next time: the account is stopped in KIFF meanwhile, its keys
// revoked. With no receivers it does nothing. note, when not nil, is told each
// step sent and whether it failed. It's the retry: the delete and the restore
// send their account's steps at once (ReconcileDeletionStepsFor).
func ReconcileDeletionSteps(ctx context.Context, store Store, receivers []DeletionReceiver, now time.Time,
	note func(tenantID, receiver, step string, err error)) (ReconcileSummary, error) {
	var sum ReconcileSummary
	if len(receivers) == 0 {
		return sum, nil
	}
	pending, err := store.List(ctx, ListFilter{Status: StatusDeletedPending})
	if err != nil {
		return sum, fmt.Errorf("list deleted_pending tenants: %w", err)
	}
	for _, t := range pending {
		if err := haltAtReceivers(ctx, store, t, receivers, now, note, &sum); err != nil {
			return sum, err
		}
	}
	// Only the accounts that still carry a halt: not every active account.
	halted, err := store.List(ctx, ListFilter{Status: StatusActive, HasMetadata: MetadataKeyDeletionHaltsSent})
	if err != nil {
		return sum, fmt.Errorf("list restored tenants: %w", err)
	}
	for _, t := range halted {
		if err := resumeAtReceivers(ctx, store, t, receivers, note, &sum); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

// ReconcileDeletionStepsFor sends tenantID's owed steps now: the delete's
// halt, or the restore's resume, right after either commits, so the account
// stops at tafs cloud and planque at once and not at the next reconcile. What
// fails here stays owed, and ReconcileDeletionSteps sends it again.
func ReconcileDeletionStepsFor(ctx context.Context, store Store, receivers []DeletionReceiver, tenantID string, now time.Time,
	note func(tenantID, receiver, step string, err error)) (ReconcileSummary, error) {
	var sum ReconcileSummary
	if len(receivers) == 0 {
		return sum, nil
	}
	ts, err := store.List(ctx, ListFilter{ID: tenantID})
	if err != nil {
		return sum, fmt.Errorf("read tenant: %w", err)
	}
	for _, t := range ts {
		switch t.Status {
		case StatusDeletedPending:
			err = haltAtReceivers(ctx, store, t, receivers, now, note, &sum)
		case StatusActive:
			err = resumeAtReceivers(ctx, store, t, receivers, note, &sum)
		}
		if err != nil {
			return sum, err
		}
	}
	return sum, nil
}

// haltAtReceivers sends a halt to each receiver that hasn't taken t's, when t
// was deleted from the dashboard and isn't being erased yet.
func haltAtReceivers(ctx context.Context, store Store, t Tenant, receivers []DeletionReceiver, now time.Time,
	note func(tenantID, receiver, step string, err error), sum *ReconcileSummary) error {
	if AppDeletion(t) {
		return nil
	}
	if erasing, _ := t.Metadata[MetadataKeyErasingAt].(string); erasing != "" {
		return nil
	}
	halts, changed := deletionHalts(t), false
	sent := stepRecord(t, MetadataKeyDeletionHaltsSent)
	for _, r := range receivers {
		if _, ok := halts[r.Name()]; ok {
			continue
		}
		// Recorded before it's sent, so a restore resumes it even if its answer never comes back.
		if _, ok := sent[r.Name()]; !ok {
			sent[r.Name()] = now.UTC().Format(time.RFC3339)
			if err := store.SetMetadata(ctx, t.ID, MetadataKeyDeletionHaltsSent, sent); err != nil {
				return fmt.Errorf("record halt sent: %w", err)
			}
		}
		err := r.Step(ctx, t.ID, "halt")
		if note != nil {
			note(t.ID, r.Name(), "halt", err)
		}
		if err != nil {
			sum.Failed++
			continue
		}
		halts[r.Name()], changed = now.UTC().Format(time.RFC3339), true
		sum.Halted++
	}
	if changed {
		if err := store.SetMetadata(ctx, t.ID, MetadataKeyDeletionHalts, halts); err != nil {
			return fmt.Errorf("record halts: %w", err)
		}
	}
	return nil
}

// resumeAtReceivers sends a resume to each receiver that took t's halt.
func resumeAtReceivers(ctx context.Context, store Store, t Tenant, receivers []DeletionReceiver,
	note func(tenantID, receiver, step string, err error), sum *ReconcileSummary) error {
	// Every receiver a halt was ever sent to, whether or not its answer came back: a resume of one that never
	// halted is answered 200 all the same.
	halts, sent := deletionHalts(t), stepRecord(t, MetadataKeyDeletionHaltsSent)
	for k, v := range halts {
		if _, ok := sent[k]; !ok {
			sent[k] = v
		}
	}
	if len(sent) == 0 {
		return nil
	}
	for _, r := range receivers {
		if _, ok := sent[r.Name()]; !ok {
			continue
		}
		err := r.Step(ctx, t.ID, "resume")
		if note != nil {
			note(t.ID, r.Name(), "resume", err)
		}
		if err != nil {
			sum.Failed++
			continue
		}
		delete(halts, r.Name())
		delete(sent, r.Name())
		sum.Resumed++
	}
	for key, m := range map[string]map[string]string{MetadataKeyDeletionHalts: halts, MetadataKeyDeletionHaltsSent: sent} {
		var value any = m
		if len(m) == 0 {
			value = nil
		}
		if err := store.SetMetadata(ctx, t.ID, key, value); err != nil {
			return fmt.Errorf("record resumes: %w", err)
		}
	}
	return nil
}

// eraseAtReceivers marks t erasing, then asks each receiver in order to erase
// it, stopping at the first that fails: the sweep tries again next day, and
// each receiver goes on from where it was.
func eraseAtReceivers(ctx context.Context, store Store, t Tenant, receivers []DeletionReceiver, now time.Time) error {
	if erasing, _ := t.Metadata[MetadataKeyErasingAt].(string); erasing == "" {
		// Only while it's still deleted_pending, in the same statement: a
		// restore that commits first wins, and nothing is erased.
		if err := stampErasing(ctx, store, t.ID, now); err != nil {
			return fmt.Errorf("stamp erasing_at: %w", err)
		}
	}
	for _, r := range receivers {
		if err := r.Step(ctx, t.ID, "erase"); err != nil {
			return fmt.Errorf("erase at %s: %w", r.Name(), err)
		}
	}
	return nil
}

// ErasingStamper stamps erasing_at on an account only while it is still
// deleted_pending, in one step, so a restore and the sweep can't both win.
// ErrStatusChanged when it has moved on.
type ErasingStamper interface {
	StampErasing(ctx context.Context, id string, at time.Time) error
}

func stampErasing(ctx context.Context, store Store, id string, now time.Time) error {
	if s, ok := store.(ErasingStamper); ok {
		return s.StampErasing(ctx, id, now)
	}
	return ErrNoErasingStamp
}

// ErrNoErasingStamp: the store can't stamp erasing_at conditionally, so the
// sweep erases nothing at the receivers.
var ErrNoErasingStamp = errors.New("tenant: the store can't stamp erasing_at on a deleted_pending account alone")

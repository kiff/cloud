// Package switches keeps KIFF's kill switches: a feature stopped at runtime,
// with no deploy, by an operator, each change audited (who, when, why). A
// kill switch is on until an operator turns it off; a feature switch
// (StartsOff) is off until an operator turns it on. Off is the safe side
// either way, and a reader that can't read the switches counts every one of
// them off at once, never "last known on".
//
// The switches live in a KIFF-owned table (cloud_meta.switches), not a
// separate configuration service: KIFF already authenticates every caller
// that needs them (planque, tafs cloud, the apps), its operator API already
// audits every change (operatoraudit), and a read is one indexed row set
// cached for ReadEvery. A new service would add a second place to secure and
// a second outage to reason about for a handful of booleans.
package switches

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/pgschema"
)

//go:embed sql/switches.sql
var schemaSQL string

// ApplySchema creates the switches table. Call after tenant.ApplyCloudMeta.
func ApplySchema(ctx context.Context, pool *pgxpool.Pool) error {
	return pgschema.Apply(ctx, pool, "switches/switches", schemaSQL)
}

// The switches, by name. Only these exist: an unknown name is refused, so a
// typo never "turns off" nothing.
const (
	// Purchases: no purchase starts (KIFF refuses at purchase start).
	Purchases = "purchases"
	// HostedBrowser: planque's hosted browser opens and acts on nothing.
	HostedBrowser = "hosted_browser"
	// DoorSends: no door sends a message (tafs cloud).
	DoorSends = "door_sends"
	// ModelFallback: the AI falls back to its other model (tafs cloud).
	ModelFallback = "model_fallback"
	// SoloTiers: Solo Plus and Solo Max are sold and granted. It starts off:
	// until an operator turns it on, the app lists Solo alone and a purchase
	// of either is refused, except the renewals of a tier an account already
	// has.
	SoloTiers = "solo_tiers"
	// TierChangesApple and TierChangesGoogle: an app on that store, as
	// released, can change a Solo tier (buy one, or switch between them). Each
	// starts off: until an operator turns it on, a plan that store bills is
	// told to be managed in the store's own subscriptions, never "change it in
	// the tafs app", and its rows carry no change note.
	TierChangesApple  = "tier_changes_apple"
	TierChangesGoogle = "tier_changes_google"
	// TierChangesWeb: a Solo plan Stripe bills changes its tier in place on
	// kiff.dev (POST /v1/me/billing/tier), an upgrade now and a downgrade at
	// period end. It starts off: until an operator turns it on, that route
	// answers 404 and asks Stripe nothing, and a web subscriber cancels and
	// chooses again, as before.
	TierChangesWeb = "tier_changes_web"
	// OpsDiscounts: a money operator sets and ends an account's rate in
	// /ops, and kiff.dev charges it. Off, /ops has no rates and no
	// checkout carries one; a rate already on a subscription stays until
	// it's ended or its months run out.
	OpsDiscounts = "ops_discounts"
)

// Known is every switch, in the order operators see them.
var Known = []string{Purchases, HostedBrowser, DoorSends, ModelFallback, SoloTiers, TierChangesApple, TierChangesGoogle, TierChangesWeb, OpsDiscounts}

// StartsOff are the feature switches: off until an operator turns them on,
// where a kill switch is on until one turns it off.
var StartsOff = map[string]bool{SoloTiers: true, TierChangesApple: true, TierChangesGoogle: true, TierChangesWeb: true, OpsDiscounts: true}

// Register adds a switch another package defines, such as what's on sale
// (offering's), from that package's init, so it's known before any read or
// change: on until turned off, or off until turned on when startsOff. It
// panics on a name already known, a mistake caught when the binary starts.
func Register(name string, startsOff bool) {
	if Valid(name) {
		panic("switches: registered twice: " + name)
	}
	Known = append(Known, name)
	if startsOff {
		StartsOff[name] = true
	}
}

// ErrUnknown: a switch KIFF doesn't have.
var ErrUnknown = errors.New("switches: no such switch")

// Switch is one switch's state and its last change; a switch never changed
// is on (off, for one that StartsOff), with no change.
type Switch struct {
	Name      string    `json:"name"`
	On        bool      `json:"on"`
	Reason    string    `json:"reason,omitempty"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt time.Time `json:"changed_at,omitzero"`
}

// Store keeps the switches.
type Store interface {
	All(ctx context.Context) ([]Switch, error)
	Set(ctx context.Context, s Switch) error
}

// Valid says name is a switch KIFF has.
func Valid(name string) bool { return slices.Contains(Known, name) }

// withKnown is every known switch as stored, else as it starts (on, or off
// for one that StartsOff), in Known's order.
func withKnown(stored []Switch) []Switch {
	by := map[string]Switch{}
	for _, s := range stored {
		by[s.Name] = s
	}
	out := make([]Switch, 0, len(Known))
	for _, n := range Known {
		s, ok := by[n]
		if !ok {
			s = Switch{Name: n, On: !StartsOff[n]}
		}
		out = append(out, s)
	}
	return out
}

// PostgresStore keeps the switches in cloud_meta.switches.
type PostgresStore struct{ Pool *pgxpool.Pool }

func (p PostgresStore) All(ctx context.Context) ([]Switch, error) {
	rows, err := p.Pool.Query(ctx, `SELECT name, is_on, reason, changed_by, changed_at FROM cloud_meta.switches`)
	if err != nil {
		return nil, fmt.Errorf("switches: read: %w", err)
	}
	defer rows.Close()
	var out []Switch
	for rows.Next() {
		var s Switch
		if err := rows.Scan(&s.Name, &s.On, &s.Reason, &s.ChangedBy, &s.ChangedAt); err != nil {
			return nil, fmt.Errorf("switches: read: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("switches: read: %w", err)
	}
	return withKnown(out), nil
}

func (p PostgresStore) Set(ctx context.Context, s Switch) error {
	if !Valid(s.Name) {
		return ErrUnknown
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO cloud_meta.switches (name, is_on, reason, changed_by, changed_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (name) DO UPDATE SET is_on = $2, reason = $3, changed_by = $4, changed_at = $5`,
		s.Name, s.On, s.Reason, s.ChangedBy, s.ChangedAt.UTC())
	if err != nil {
		return fmt.Errorf("switches: set: %w", err)
	}
	return nil
}

// MemoryStore keeps the switches in memory (tests, no database).
type MemoryStore struct {
	mu   sync.Mutex
	set  map[string]Switch
	Fail error
}

func (m *MemoryStore) All(context.Context) ([]Switch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []Switch
	for _, s := range m.set {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return withKnown(out), nil
}

func (m *MemoryStore) Set(_ context.Context, s Switch) error {
	if !Valid(s.Name) {
		return ErrUnknown
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set == nil {
		m.set = map[string]Switch{}
	}
	m.set[s.Name] = s
	return nil
}

// ReadEvery is how often a Reader reads the switches again: a change takes
// effect within it.
const ReadEvery = 10 * time.Second

// ReadWait bounds one read: a slow store answers "off" quickly, and never
// keeps the callers behind it (a live authorization has 1.5 s in all).
const ReadWait = 300 * time.Millisecond

// Failing is a store that can't be read or written, with why: the switches'
// table couldn't be set up. Every switch reads off through it, so a setup
// error pauses what the switches guard rather than leaving it unguarded.
type Failing struct{ Err error }

func (f Failing) All(context.Context) ([]Switch, error) { return nil, f.Err }
func (f Failing) Set(context.Context, Switch) error     { return f.Err }

// Reader answers whether a switch is on, from a read at most ReadEvery old.
type Reader struct {
	Store Store
	Now   func() time.Time

	mu      sync.Mutex
	state   map[string]bool // nil: the last read failed, so every switch is off
	triedAt time.Time
	tried   bool
}

// On says the switch is on now, from a read at most ReadEvery old. A read
// that fails turns every switch off until a read succeeds: never "last
// known on".
func (r *Reader) On(ctx context.Context, name string) bool {
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.tried || now.Sub(r.triedAt) >= ReadEvery {
		r.tried, r.triedAt = true, now
		r.state = nil
		read, cancel := context.WithTimeout(ctx, ReadWait)
		all, err := r.Store.All(read)
		cancel()
		if err == nil {
			r.state = map[string]bool{}
			for _, s := range all {
				r.state[s.Name] = s.On
			}
		}
	}
	on, ok := r.state[name]
	return ok && on
}

func (r *Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

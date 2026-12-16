package mandate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// ceilingStores opens each store with a tenant of its own.
func ceilingStores() map[string]func(t *testing.T) (ceilingStore, string) {
	return map[string]func(t *testing.T) (ceilingStore, string){
		"memory": func(t *testing.T) (ceilingStore, string) {
			s := mandate.NewMemoryStore()
			s.SetClock(func() time.Time { return base })
			return s, tenantID
		},
		"postgres": func(t *testing.T) (ceilingStore, string) {
			pool := requirePostgres(t)
			tenant := "t-ceiling-" + time.Now().Format("150405.000000000")
			seedTenant(t, pool, tenant)
			return mandate.NewPostgresStore(pool), tenant
		},
	}
}

func specsFor(names ...string) []domain.ActionSpec {
	out := make([]domain.ActionSpec, len(names))
	for i, n := range names {
		out[i] = domain.ActionSpec{Name: n}
	}
	return out
}

// ceilingStore is a store that grows a Card inside its signed ceiling.
type ceilingStore interface {
	mandate.Store
	ReissueInCeiling(ctx context.Context, tenantID, mandateID string, expect int64, add func(cur mandate.Mandate) mandate.Mandate, at time.Time) ([]string, error)
}

// coachCard is Coach's own tools as the owner signs them: a listed read,
// five calls a day, then it asks, with the ceiling "Coach's listed tools".
func coachCard(tenantID string) mandate.Mandate {
	return mandate.Mandate{
		ID: "coach-own", TenantID: tenantID, Subject: "agent://coach", Domain: "gateway", Environment: "prod",
		Grants:     []mandate.Grant{{Action: "tafs_state"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}},
		ValidFrom:  base.Add(-24 * time.Hour), ValidUntil: base.Add(24 * time.Hour),
		OnExceed: mandate.OnExceedOwner, Title: "Coach's own tools", Ceiling: mandate.CeilingCoachListed,
	}
}

func coachCall(action string) mandate.Request {
	return mandate.Request{Subject: "agent://coach", Domain: "gateway", Environment: "prod", Action: action}
}

func adding(tools ...string) func(mandate.Mandate) mandate.Mandate {
	return func(cur mandate.Mandate) mandate.Mandate { return mandate.WithCoachTools(cur, tools) }
}

func revisionsOf(t *testing.T, s mandate.Store, tenantID, id string) []mandate.Revision {
	t.Helper()
	rs, err := s.Revisions(context.Background(), tenantID, id)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// Invariant: a Card signed with the ceiling "Coach's listed tools" gains a
// listed tool with no new signature, and nothing else: the uses already
// spent stay spent (3 of 5 used, 2 left), and the history says KIFF added it.
// Category: authority
// Attack: let the list grow, and count on the re-issue to reset the Card's count
// Refused: the added tool draws on the same count, with the 3 calls already made
func TestACeilingCardGainsAListedToolWithItsCountsKept(t *testing.T) {
	for name, open := range ceilingStores() {
		t.Run(name, func(t *testing.T) {
			s, tenant := open(t)
			ctx := context.Background()
			if err := s.Issue(ctx, coachCard(tenant), "owner@x"); err != nil {
				t.Fatal(err)
			}
			a := mandate.NewAuthorizer(s, nil, at(base))
			for i := 0; i < 3; i++ {
				if d, err := a.Authorize(ctx, tenant, "p-read-"+string(rune('a'+i)), coachCall("tafs_state")); err != nil || !d.Allowed() {
					t.Fatalf("read %d: %+v %v", i, d, err)
				}
			}
			if d, err := a.Authorize(ctx, tenant, "p-web-0", coachCall("web_read")); err != nil || d.Outcome != mandate.OutcomeNotCovered {
				t.Fatalf("web_read before it's added: %+v %v", d, err)
			}
			added, err := s.ReissueInCeiling(ctx, tenant, "coach-own", 1, adding("web_read"), base)
			if err != nil || len(added) != 1 || added[0] != "web_read" {
				t.Fatalf("reissue: %v %v", added, err)
			}
			for i := 0; i < 2; i++ {
				if d, err := a.Authorize(ctx, tenant, "p-web-"+string(rune('a'+i)), coachCall("web_read")); err != nil || !d.Allowed() {
					t.Fatalf("web_read %d after it's added: %+v %v", i, d, err)
				}
			}
			if d, err := a.Authorize(ctx, tenant, "p-web-c", coachCall("web_read")); err != nil || d.Allowed() || d.Used != 5 {
				t.Fatalf("the sixth call must find the five spent: %+v %v", d, err)
			}
			// Read before the last revision: refused, nothing added.
			if _, err := s.ReissueInCeiling(ctx, tenant, "coach-own", 1, adding("taf_check"), base); !errors.Is(err, mandate.ErrCardRevised) {
				t.Fatalf("a re-issue on a stale read: %v", err)
			}
			rs := revisionsOf(t, s, tenant, "coach-own")
			last := rs[len(rs)-1]
			if len(rs) != 2 || last.By != mandate.CoachReissuedBy || last.Ceiling != mandate.CeilingCoachListed || len(last.Grants) != 2 || last.Grants[1].Action != "web_read" {
				t.Fatalf("history: %+v", rs)
			}
			ms, _ := s.List(ctx, tenant)
			if len(ms) != 1 || ms[0].Title != "Coach's own tools" || !ms[0].ValidUntil.Equal(base.Add(24*time.Hour)) || ms[0].Ceiling != mandate.CeilingCoachListed {
				t.Fatalf("the Card as written: %+v", ms)
			}
		})
	}
}

// Invariant: a re-issue adds only listed tools of the kinds the signed
// ceiling allows, bare, and changes no other term; a Card signed without
// the ceiling never gains anything this way.
// Category: authority
// Attack: ride the unsigned re-issue to add an unlisted tool, a person's yes, a stop on a Card that doesn't ask, or to raise a count, reset a window, extend the expiry, rename or open a category
// Refused: each is ErrOutsideCeiling, and the Card's history doesn't change
func TestACeilingReissueRefusesAnythingButListedTools(t *testing.T) {
	for name, change := range map[string]func(mandate.Mandate) mandate.Mandate{
		"unlisted":         adding("taf_secret"),
		"a person's yes":   adding("version_install"),
		"a resume":         adding("taf_resume"),
		"a stop that runs": adding("run_stop"), // reduce on a Card that doesn't ask every call
		"nothing":          adding(),
		"twice":            adding("web_read", "web_read"),
		"already there":    adding("tafs_state"),
		"with a limit of its own": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Grants[1].PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Max: 9}}
			return m
		},
		"an opening": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
			return m
		},
		"a count raised": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 50, Window: mandate.WindowCalendarDay}}
			return m
		},
		"a count reset": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowRollingHour}}
			return m
		},
		"the expiry": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.ValidUntil = m.ValidUntil.Add(30 * 24 * time.Hour)
			return m
		},
		"the title": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Title = "Everything"
			return m
		},
		"the policy": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.OnExceed = mandate.OnExceedRefuse
			return m
		},
		"the holders": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Subject, m.Holders = "agent://other", nil
			return m
		},
		"the ceiling": func(m mandate.Mandate) mandate.Mandate {
			m = mandate.WithCoachTools(m, []string{"web_read"})
			m.Ceiling = ""
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := mandate.NewMemoryStore()
			ctx := context.Background()
			if err := s.Issue(ctx, coachCard(tenantID), "owner@x"); err != nil {
				t.Fatal(err)
			}
			if added, err := s.ReissueInCeiling(ctx, tenantID, "coach-own", 1, change, base); !errors.Is(err, mandate.ErrOutsideCeiling) {
				t.Fatalf("added %v, err %v", added, err)
			}
			if rs := revisionsOf(t, s, tenantID, "coach-own"); len(rs) != 1 {
				t.Fatalf("the history changed: %+v", rs)
			}
		})
	}

	// A Card signed without the ceiling: the re-issue can't give it one.
	s := mandate.NewMemoryStore()
	plain := coachCard(tenantID)
	plain.Ceiling = ""
	if err := s.Issue(context.Background(), plain, "owner@x"); err != nil {
		t.Fatal(err)
	}
	withCeiling := func(m mandate.Mandate) mandate.Mandate {
		m = mandate.WithCoachTools(m, []string{"web_read"})
		m.Ceiling = mandate.CeilingCoachListed
		return m
	}
	if _, err := s.ReissueInCeiling(context.Background(), tenantID, "coach-own", 1, withCeiling, base); !errors.Is(err, mandate.ErrOutsideCeiling) {
		t.Fatalf("a Card without the ceiling gained a tool: %v", err)
	}

	// A stop or a pause joins only a Card that asks on every call.
	asks := coachCard(tenantID)
	asks.ID, asks.Grants = "coach-reduce", []mandate.Grant{{Action: "run_stop"}}
	asks.Aggregates[0].Limit = 0
	if err := s.Issue(context.Background(), asks, "owner@x"); err != nil {
		t.Fatal(err)
	}
	if added, err := s.ReissueInCeiling(context.Background(), tenantID, "coach-reduce", 1, adding("taf_pause"), base); err != nil || len(added) != 1 {
		t.Fatalf("a pause on a Card that asks every call: %v %v", added, err)
	}
}

// Invariant: the ceiling is checked where a Card is signed too: a Card
// with it names only listed tools, of the kinds the list allows, a stop or
// a pause only where every call asks.
// Category: authority
// Attack: sign a Card with the ceiling that already holds a tool the ceiling would never add
// Refused: the Card isn't issued (ErrInvalidMandate)
func TestACeilingCardIsCheckedWhenSigned(t *testing.T) {
	actions := []string{"tafs_state", "web_read", "version_install", "run_stop", "taf_secret"}
	specs := specsFor(actions...)
	if err := mandate.Validate(coachCard(tenantID), specs); err != nil {
		t.Fatalf("Coach's own tools: %v", err)
	}
	for name, grant := range map[string]string{"unlisted": "taf_secret", "a person's yes": "version_install", "a stop that runs": "run_stop"} {
		m := coachCard(tenantID)
		m.Grants = append(m.Grants, mandate.Grant{Action: grant})
		if err := mandate.Validate(m, specs); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	other := coachCard(tenantID)
	other.Ceiling = "anything"
	if err := mandate.Validate(other, specs); !errors.Is(err, mandate.ErrInvalidMandate) {
		t.Fatalf("an unknown ceiling: %v", err)
	}
	// Giving a Card the ceiling is a widening: the owner signs it.
	plain := coachCard(tenantID)
	plain.Ceiling = ""
	ws := mandate.Widens(&plain, coachCard(tenantID))
	if len(ws) != 1 || ws[0].Kind != "ceiling" {
		t.Fatalf("widenings: %+v", ws)
	}
}

// Invariant: a re-issue never revives a Card: a revoked or ended Card isn't
// re-issued, and a re-issue racing a revoke can't undo it.
// Category: authority
// Attack: revoke Coach's Card, and count on the next list change to bring it back, or race the two
// Refused: ErrNotInForce, with the history unchanged; at the end of a race the Card is revoked
func TestACeilingReissueNeverRevivesACard(t *testing.T) {
	for name, open := range ceilingStores() {
		t.Run(name, func(t *testing.T) {
			s, tenant := open(t)
			ctx := context.Background()
			if err := s.Issue(ctx, coachCard(tenant), "owner@x"); err != nil {
				t.Fatal(err)
			}
			// Ended: past its expiry.
			if _, err := s.ReissueInCeiling(ctx, tenant, "coach-own", 1, adding("web_read"), base.Add(25*time.Hour)); !errors.Is(err, mandate.ErrNotInForce) {
				t.Fatalf("an ended Card: %v", err)
			}
			// The two at once: the revoke taken while the re-issue holds
			// the Card's lock waits for it, and the Card ends revoked.
			var wg sync.WaitGroup
			var revokeErr error
			_, err := s.ReissueInCeiling(ctx, tenant, "coach-own", 1, func(cur mandate.Mandate) mandate.Mandate {
				wg.Add(1)
				go func() { defer wg.Done(); revokeErr = s.Revoke(ctx, tenant, "coach-own", base) }()
				time.Sleep(50 * time.Millisecond)
				return mandate.WithCoachTools(cur, []string{"web_read"})
			}, base)
			wg.Wait()
			if err != nil || revokeErr != nil {
				t.Fatalf("reissue %v, revoke %v", err, revokeErr)
			}
			ms, _ := s.List(ctx, tenant)
			if len(ms) != 1 || ms[0].RevokedAt == nil {
				t.Fatalf("the revoke was lost: %+v", ms)
			}
			// Revoked: nothing more is added.
			before := len(revisionsOf(t, s, tenant, "coach-own"))
			if _, err := s.ReissueInCeiling(ctx, tenant, "coach-own", int64(before), adding("taf_check"), base); !errors.Is(err, mandate.ErrNotInForce) {
				t.Fatalf("a revoked Card: %v", err)
			}
			if after := len(revisionsOf(t, s, tenant, "coach-own")); after != before {
				t.Fatalf("a revoked Card's history grew: %d to %d", before, after)
			}
		})
	}
}

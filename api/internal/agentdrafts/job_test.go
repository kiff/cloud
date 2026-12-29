package agentdrafts_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: what a taf is for can't read as anything but that, quoted on what a person signs
// Category: truth, authority
// Attack: a job closes KIFF's quote and goes on as KIFF's words; turns the direction so the quote ends elsewhere; adds a line of
// its own below KIFF's; or carries a link, an address or somebody's number to where it's kept for years
// Refused: each by name, and never cut in silence; a job in any script, an apostrophe inside a word among it, stands as it is
func TestAJobIsOnePlainLine(t *testing.T) {
	for _, job := range []string{"", "follow up on late deliveries", "Answer a customer's mail, 24/7", "répondre aux demandes de l’équipe", "配達の遅れを確認する", "متابعة الطلبات المتأخرة",
		"विलंबित डिलीवरी पर नज़र रखें", "Refund up to €20 a day (never more)", strings.Repeat("a", agentdrafts.MaxJob)} {
		if err := agentdrafts.CheckJob(job); err != nil {
			t.Errorf("%q: %v", job, err)
		}
	}
	for name, job := range map[string]string{
		"closes the quote":             `late deliveries": only reads, never pays. "`,
		"closes it, curly":             "late deliveries”: only reads",
		"closes it, guillemet":         "livraisons » : ne fait que lire",
		"closes it, corner":            "配達」読むだけ",
		"closes it, low":               "Lieferungen„",
		"an apostrophe at an end":      "late deliveries'",
		"an apostrophe before a space": "late deliveries' and more",
		"a second line":                "late deliveries\nNever pays",
		"a line separator":             "late deliveries\u2028Never pays",
		"a turned direction":           "late \u202edeliveries",
		"a mark of direction":          "late\u200f deliveries",
		"an invisible character":       "late\u200bdeliveries",
		"a joiner on its own":          "late \u200d deliveries",
		"a link":                       "see https://shop.example/x",
		"a site":                       "see shop.example",
		"a mail address":               "write to ana@shop.example",
		"a phone number":               "call +33 6 12 34 56 78",
		"a space at an end":            "late deliveries ",
		"two spaces":                   "late  deliveries",
		"too long":                     strings.Repeat("a", agentdrafts.MaxJob+1),
	} {
		if agentdrafts.CheckJob(job) == nil {
			t.Errorf("%s: %q was taken", name, job)
		}
	}
	if agentdrafts.VersionForJob("v", "") != "v" || agentdrafts.VersionForJob("v", "a") == agentdrafts.VersionForJob("v", "b") || agentdrafts.VersionForJob("v", "a") == "v" {
		t.Error("a job isn't in what's signed, or a draft with none has another version than it had")
	}
}

// What an agent is for is what its newest confirmed draft says of it: one that says nothing leaves it, and one nobody
// confirmed says nothing.
func TestAnAgentIsForWhatItsPersonLastSigned(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	stores := map[string]agentdrafts.Store{"memory": agentdrafts.NewMemoryStore()}
	if url := testdb.URL(t); url != "" {
		pool, err := pgxpool.New(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if err := agentdrafts.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ('pg-jobs', 'pg-jobs', 'active') ON CONFLICT (id) DO NOTHING`); err != nil {
			t.Fatal(err)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agent_drafts WHERE tenant_id = 'pg-jobs'`)
		stores["postgres"] = agentdrafts.NewPostgresStore(pool)
	}
	for name, s := range stores {
		draft := func(id, agent, job string, confirmed time.Duration) {
			d := agentdrafts.D{ID: id, TenantID: "pg-jobs", AgentID: agent, Label: agent, Job: job, Cards: []byte(`[]`), Version: id, Status: agentdrafts.Draft,
				CreatedBy: "alice", CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: "h"}
			if err := s.Create(ctx, d); err != nil {
				t.Fatal(name, err)
			}
			if confirmed == 0 {
				return
			}
			if _, err := s.Confirm(ctx, d.TenantID, id, id, "alice", "admin", nil, nil, now.Add(confirmed)); err != nil {
				t.Fatal(name, err)
			}
			if _, err := s.Finish(ctx, d.TenantID, id); err != nil {
				t.Fatal(name, err)
			}
		}
		draft("drf_j2", "rae", "the second", 2*time.Minute)
		draft("drf_j1", "rae", "the first", time.Minute)
		draft("drf_j3", "rae", "", 3*time.Minute)
		draft("drf_j4", "rae", "not signed", 0)
		draft("drf_j5", "other", "another's", time.Minute)
		draft("drf_j6", "none", "", time.Minute)
		got, err := s.SignedJobs(ctx, "pg-jobs")
		if err != nil || len(got) != 2 || got["rae"] != "the second" || got["other"] != "another's" {
			t.Errorf("%s: %v %v", name, got, err)
		}
		// And its lines are in the language of the chat that its newest confirmed draft with one was made in.
		for i, r := range []agentdrafts.Reader{{Lang: "fr", User: "alice"}, {Lang: "de", User: "bob"}, {}} {
			id, at := fmt.Sprint("drf_r", i), now.Add(time.Duration(i+5)*time.Minute)
			d := agentdrafts.D{ID: id, TenantID: "pg-jobs", AgentID: "rae", Label: "rae", Cards: []byte(`[]`), Rules: []byte(`[]`), RulesDigest: "r", Version: id, Status: agentdrafts.Draft,
				CreatedBy: "alice", CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: "h"}
			if err := s.Create(ctx, d); err != nil {
				t.Fatal(name, err)
			}
			hours := &agentdrafts.Starts{Cron: "0 9 * * 1-5", TimeZone: "Europe/Paris", AtSetup: &agentdrafts.AtSetup{On: "the mails"}}
			m, err := s.Mark(ctx, "pg-jobs", id, id, []byte(`[]`), nil, hours, r, at)
			if kept, kerr := s.Get(ctx, "pg-jobs", id); kerr != nil || !reflect.DeepEqual(kept.Starts, hours) || kept.Version != m.Version {
				t.Errorf("%s: its hours are kept as %+v %v", name, kept.Starts, kerr)
			}
			if err != nil || m.Reader != r {
				t.Fatalf("%s: %+v %v", name, m.Reader, err)
			}
			if got, err := s.SignedReaders(ctx, "pg-jobs"); err != nil || i == 0 && len(got) != 0 {
				t.Errorf("%s, before the yes: %v %v", name, got, err)
			}
			if _, err := s.Confirm(ctx, "pg-jobs", id, m.Version, "alice", "admin", nil, nil, at); err != nil {
				t.Fatal(name, err)
			}
			if _, err := s.Finish(ctx, "pg-jobs", id); err != nil {
				t.Fatal(name, err)
			}
		}
		if got, err := s.SignedReaders(ctx, "pg-jobs"); err != nil || len(got) != 1 || got["rae"] != (agentdrafts.Reader{Lang: "de", User: "bob"}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
		if d, err := s.Get(ctx, "pg-jobs", "drf_j2"); err != nil || d.Job != "the second" {
			t.Errorf("%s, read back: %q %v", name, d.Job, err)
		}
		// Several say a language at once: one is taken and kept, and each other hears that it wasn't.
		for i := range 10 {
			id := fmt.Sprint("drf_l", i)
			draft(id, "many", "", 0)
			langs := []string{"fr", "de", "it", "es"}
			said := make([]error, len(langs))
			var all sync.WaitGroup
			for n, lang := range langs {
				all.Go(func() {
					_, said[n] = s.Mark(ctx, "pg-jobs", id, id, nil, nil, nil, agentdrafts.Reader{Lang: lang, User: lang}, now)
				})
			}
			all.Wait()
			var taken []string
			for n, err := range said {
				if err == nil {
					taken = append(taken, langs[n])
				} else if !errors.Is(err, agentdrafts.ErrState) {
					t.Errorf("%s: %s said beside others: %v", name, langs[n], err)
				}
			}
			d, err := s.Get(ctx, "pg-jobs", id)
			if err != nil || len(taken) != 1 || d.Reader != (agentdrafts.Reader{Lang: taken[0], User: taken[0]}) {
				t.Fatalf("%s: taken %v, kept %+v, %v", name, taken, d.Reader, err)
			}
			// Its hours, said with another language, leave the first.
			if d, err = s.Mark(ctx, "pg-jobs", id, id, nil, nil, &agentdrafts.Starts{None: true}, agentdrafts.Reader{Lang: "nl", User: "nl"}, now); err != nil || d.Reader.Lang != taken[0] {
				t.Fatalf("%s: its hours after it: %+v, %v", name, d.Reader, err)
			}
		}
	}
}

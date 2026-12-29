package agentdrafts_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

func twoApps() []agentdrafts.Connect {
	return []agentdrafts.Connect{
		{Grant: "grt_mail", Digest: strings.Repeat("a", 64), App: "Outlook", Account: "ana@example.com", Profile: strings.Repeat("e", 64), Tools: []string{"read_mail"}},
		{Grant: "grt_sheet", Digest: strings.Repeat("b", 64), App: "Google Sheets", Account: "", Tools: []string{"add_rows", "read_rows"}},
	}
}

// The version a person signs over a draft's connections is the one planque computes: the file is both services'.
func TestTheVersionOverConnectionsIsBothServices(t *testing.T) {
	raw, err := os.ReadFile("testdata/connects-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Inner       string                `json:"inner_version"`
		Connections []agentdrafts.Connect `json:"connections"`
		Version     string                `json:"version"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if got := agentdrafts.VersionConnecting(v.Inner, v.Connections); got != v.Version {
		t.Fatalf("version %s, want %s", got, v.Version)
	}
	if got := agentdrafts.VersionConnecting(v.Inner, nil); got != v.Inner {
		t.Fatalf("a draft that connects nothing has another version: %s", got)
	}
	// Every word a person reads of a connection, and where one ends, is in it.
	for name, change := range map[string]func(c []agentdrafts.Connect) []agentdrafts.Connect{
		"the connection": func(c []agentdrafts.Connect) []agentdrafts.Connect { c[0].Grant = "grt_other"; return c },
		"its digest":     func(c []agentdrafts.Connect) []agentdrafts.Connect { c[0].Digest = strings.Repeat("c", 64); return c },
		"the app":        func(c []agentdrafts.Connect) []agentdrafts.Connect { c[0].App = "Gmail"; return c },
		"the account":    func(c []agentdrafts.Connect) []agentdrafts.Connect { c[0].Account = "bob@example.com"; return c },
		"its profile":    func(c []agentdrafts.Connect) []agentdrafts.Connect { c[0].Profile = ""; return c },
		"a tool more": func(c []agentdrafts.Connect) []agentdrafts.Connect {
			c[0].Tools = []string{"read_mail", "send_mail"}
			return c
		},
		"one less":    func(c []agentdrafts.Connect) []agentdrafts.Connect { return c[:1] },
		"their order": func(c []agentdrafts.Connect) []agentdrafts.Connect { return []agentdrafts.Connect{c[1], c[0]} },
		"a moved border": func(c []agentdrafts.Connect) []agentdrafts.Connect {
			c[0].App, c[0].Account = c[0].App+c[0].Account, ""
			return c
		},
	} {
		if got := agentdrafts.VersionConnecting(v.Inner, change(twoApps())); got == agentdrafts.VersionConnecting(v.Inner, twoApps()) {
			t.Errorf("%s isn't in the version", name)
		}
	}
}

func TestAConnectionADraftCantName(t *testing.T) {
	actions := []string{"read_mail", "add_rows", "read_rows"}
	if err := agentdrafts.CheckConnects(twoApps(), actions); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(c *agentdrafts.Connect){
		"a tool no Card names":   func(c *agentdrafts.Connect) { c.Tools = []string{"read_mail", "send_mail"} },
		"no tool":                func(c *agentdrafts.Connect) { c.Tools = nil },
		"a tool twice":           func(c *agentdrafts.Connect) { c.Tools = []string{"read_mail", "read_mail"} },
		"another's connection":   func(c *agentdrafts.Connect) { c.Grant = "../grants/x" },
		"no digest":              func(c *agentdrafts.Connect) { c.Digest = "" },
		"no such profile":        func(c *agentdrafts.Connect) { c.Profile = "none" },
		"no app":                 func(c *agentdrafts.Connect) { c.App = " " },
		"an account that hides":  func(c *agentdrafts.Connect) { c.Account = "ana@example.com\u202e" },
		"an app over two lines":  func(c *agentdrafts.Connect) { c.App = "Outlook\nnothing else" },
		"one connection, twice":  func(c *agentdrafts.Connect) { c.Grant = "grt_sheet" },
		"an account with no end": func(c *agentdrafts.Connect) { c.Account = strings.Repeat("a", 321) },
	} {
		cs := twoApps()
		change(&cs[0])
		if agentdrafts.CheckConnects(cs, actions) == nil {
			t.Errorf("%s was taken", name)
		}
	}
	many := make([]agentdrafts.Connect, agentdrafts.MaxConnects+1)
	if agentdrafts.CheckConnects(many, actions) == nil {
		t.Error("too many were taken")
	}
}

// The approval is kept at the version signed, while the draft waits, and read only once its Cards are issued.
func checkConnects(t *testing.T, s agentdrafts.Store, tenantID, otherTenant, prefix string) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	cards := json.RawMessage(`[{"id":"c","subject":"quotes"}]`)
	d := agentdrafts.D{ID: prefix + "two", TenantID: tenantID, AgentID: "quotes", Label: "Quotes", Cards: cards,
		Version: agentdrafts.VersionOf("quotes", "Quotes", cards), Status: agentdrafts.Draft, CreatedBy: "setup-agent",
		CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL)}
	inner := d.Version
	d.Connect(twoApps())
	// The rules its Cards were written from are kept with it.
	d.Rules, d.RulesDigest = json.RawMessage(`[{"tool":"refund","each_call":"asks"}]`), "digest"
	if err := s.Create(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, tenantID, d.ID); err != nil || got.RulesDigest != "digest" || !strings.Contains(string(got.Rules), "refund") {
		t.Fatalf("its rules: %s %q %v", got.Rules, got.RulesDigest, err)
	}
	// What was the assistant's idea is said once, at the version read, and moves it: its connections stay the outermost.
	for name, c := range map[string]struct {
		id, version string
		at          time.Time
		want        error
	}{
		"another version": {d.ID, inner, now, agentdrafts.ErrVersion}, "too late": {d.ID, d.Version, d.ExpiresAt, agentdrafts.ErrExpired}, "no such draft": {"gone", d.Version, now, agentdrafts.ErrNotFound},
	} {
		if _, err := s.Mark(ctx, tenantID, c.id, c.version, json.RawMessage(`[]`), nil, nil, agentdrafts.Reader{}, c.at); !errors.Is(err, c.want) {
			t.Errorf("mark, %s: %v, want %v", name, err, c.want)
		}
	}
	// Said with where a purchase goes, its Cards are the ones that say it, in the version too; and its connections stay the outermost.
	buys := d
	buys.ID, buys.AgentID = prefix+"buys", "buyer"
	to := json.RawMessage(`[{"id": "c", "subject": "quotes", "to": "here"}]`)
	if err := s.Create(ctx, buys); err != nil {
		t.Fatal(err)
	}
	said, err := s.Mark(ctx, tenantID, buys.ID, buys.Version, json.RawMessage(`[]`), to, nil, agentdrafts.Reader{Lang: "fr", User: "ana"}, now)
	want := agentdrafts.VersionMarked(agentdrafts.VersionDelivered(inner, to), json.RawMessage(`[]`))
	if err != nil || said.Inner != want || said.Version != agentdrafts.VersionConnecting(want, d.Connects) || !strings.Contains(string(said.Cards), "here") {
		t.Fatalf("marked with where it goes: %+v %v", said, err)
	}
	if got, err := s.Get(ctx, tenantID, buys.ID); err != nil || got.Version != said.Version || !strings.Contains(string(got.Cards), "here") {
		t.Errorf("kept: %+v %v", got, err)
	}
	marked, err := s.Mark(ctx, tenantID, d.ID, d.Version, json.RawMessage(`[]`), nil, nil, agentdrafts.Reader{}, now)
	if inner = agentdrafts.VersionMarked(inner, json.RawMessage(`[]`)); err != nil || marked.Unmarked() || marked.Inner != inner || marked.Version != agentdrafts.VersionConnecting(inner, d.Connects) {
		t.Fatalf("marked: %+v %v", marked, err)
	}
	if _, err := s.Mark(ctx, tenantID, d.ID, marked.Version, json.RawMessage(`[]`), nil, nil, agentdrafts.Reader{}, now); !errors.Is(err, agentdrafts.ErrState) {
		t.Errorf("marked twice: %v", err)
	}
	// Its chat's language is taken after its marks, once, at the version that was read, and its hour said later leaves it there.
	french := agentdrafts.Reader{Lang: "fr", User: "ana"}
	told, err := s.Mark(ctx, tenantID, d.ID, marked.Version, nil, nil, nil, french, now)
	if err != nil || told.Reader != french || told.Version != marked.Version {
		t.Fatalf("its language: %+v at %s, want %s: %v", told.Reader, told.Version, marked.Version, err)
	}
	if _, err := s.Mark(ctx, tenantID, d.ID, told.Version, nil, nil, nil, agentdrafts.Reader{Lang: "de", User: "bob"}, now); !errors.Is(err, agentdrafts.ErrState) {
		t.Errorf("a second language: %v", err)
	}
	if told, err = s.Mark(ctx, tenantID, d.ID, told.Version, nil, nil, &agentdrafts.Starts{None: true}, agentdrafts.Reader{}, now); err != nil || told.Reader != french || told.Version == marked.Version {
		t.Fatalf("its hour after it: %+v, %v", told.Reader, err)
	}
	marked, inner = told, told.Inner

	d.Version, d.Inner, d.Suggested = marked.Version, marked.Inner, marked.Suggested
	a := agentdrafts.Approval{DeviceID: "dev_phone", Method: "POST", URI: "/v1/me/agent-drafts/" + d.ID + "/confirm",
		Body: `{"version":"` + d.Version + `"}`, SignedAt: now.Format(time.RFC3339), Signature: "c2ln"}
	for name, c := range map[string]struct {
		tenant, version string
		at              time.Time
		want            error
	}{
		"another account": {otherTenant, d.Version, now, agentdrafts.ErrNotFound},
		"another version": {tenantID, inner, now, agentdrafts.ErrVersion},
		"too late":        {tenantID, d.Version, d.ExpiresAt, agentdrafts.ErrExpired},
	} {
		if err := s.Sign(ctx, c.tenant, d.ID, c.version, a, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	read := func() agentdrafts.D {
		t.Helper()
		got, err := s.Get(ctx, tenantID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got.Approval != nil || got.Connecting() || got.Inner != inner || !reflect.DeepEqual(got.Connects, d.Connects) {
		t.Fatalf("as made: %+v", got)
	}
	if err := s.Sign(ctx, tenantID, d.ID, d.Version, a, now); err != nil {
		t.Fatal(err)
	}
	if read().Connecting() {
		t.Fatal("signed and not confirmed, it connects")
	}
	if _, err := s.Confirm(ctx, tenantID, d.ID, d.Version, "alice", "admin", nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if read().Connecting() {
		t.Fatal("with its Cards not issued yet, it connects")
	}
	if err := s.Sign(ctx, tenantID, d.ID, d.Version, a, now); !errors.Is(err, agentdrafts.ErrState) {
		t.Fatalf("signed again after its confirm: %v", err)
	}
	if _, err := s.Finish(ctx, tenantID, d.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(); !got.Connecting() || !reflect.DeepEqual(*got.Approval, a) {
		t.Fatalf("confirmed: %+v", got.Approval)
	}
}

func TestMemoryConnects(t *testing.T) {
	checkConnects(t, agentdrafts.NewMemoryStore(), "t1", "t2", "drf_c_")
}

func TestPostgresConnects(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip(testdb.EnvVar + " not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := agentdrafts.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pg-connects", "pg-connects-2"} {
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, status) VALUES ($1, $1, 'active') ON CONFLICT (id) DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	checkConnects(t, agentdrafts.NewPostgresStore(pool), "pg-connects", "pg-connects-2", "drf_c_")
}

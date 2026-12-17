package connection

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// BackfillCatalog reads an account's tools as calls read them, and writes
// their class records (gateway.PostgresCatalog).
type BackfillCatalog interface {
	Tools(ctx context.Context, tenantID string) ([]gateway.Tool, error)
	RecordTenantClasses(ctx context.Context, tenantID string) (int, error)
}

// Backfill fills the output schema of each relay tool stored before its
// relay listed one (gateway.tools.output_schema NULL), from the relay's own
// tools/list, read with that tool's own stored key: the read a fixed
// argument's change already makes (seeRelayTool), for each such row, once.
// It writes output_schema and nothing else, and only where it is still
// NULL, so a reconnect since it read the row is never overwritten. A list
// that fails, a tool the list doesn't hold or a tool the list gives no
// schema leaves the row NULL, counted. Run once by hand (gateway
// backfill-output-schemas), first with DryRun.
type Backfill struct {
	Store *Store
	// Remote lists a relay's tools. Its transport sends only what a list
	// needs (mcp.OnlyMethods with mcp.ListOnly), so it can't call a tool.
	Remote Lister
	// RelayURLs are the relays (KIFF_PLANQUE_URLS): a key is sent only to
	// one of their hosts, over https on its default port, with no user info.
	RelayURLs []string
	Logger    *slog.Logger
	// Catalog reads each row's tool as a call reads it, to count what a
	// filled schema changes in its class record: output_schema is a
	// decision input (Tool.ClassBy, ClassFloor, PersonMaySayRead), and
	// filling it only ever raises.
	Catalog BackfillCatalog
	// DryRun lists and counts, and writes nothing.
	DryRun bool
	// Limit bounds each list; 0 is probeLimit.
	Limit time.Duration
}

// BackfillCounts is what a run did: the rows it selected, those skipped
// because their URL isn't a relay's to send a key to, those it listed, filled
// (or, on a dry run, would fill), found missing from the list or given no
// schema, and those whose list failed.
type BackfillCounts struct {
	Selected    int `json:"selected"`
	SkippedHost int `json:"skipped_host"`
	Listed      int `json:"listed"`
	Filled      int `json:"filled"`
	Missing     int `json:"missing"`
	Failed      int `json:"failed"`
	// RecordChanges are the rows whose class record (gateway.ClassRecord)
	// differs once filled; ClassRises those whose class rises,
	// FloorRises those whose floor rises, and ReadLoweringStops those a
	// person could say only reads before and can't after.
	RecordChanges     int `json:"record_changes"`
	ClassRises        int `json:"class_rises"`
	FloorRises        int `json:"floor_rises"`
	ReadLoweringStops int `json:"read_lowering_stops"`
	// Recorded are the class-record rows rewritten after the fill, for the
	// accounts filled (gateway.PostgresCatalog.RecordTenantClasses).
	Recorded int `json:"recorded"`
}

type backfillRow struct {
	tenant, name, url, upstream, keyID string
	sealed                             []byte
}

// backfillGroup is the list shared by rows of one tenant, URL and key: a
// list is never reused across tenants or keys.
type backfillGroup struct {
	tenant, url string
	key         [32]byte
}

// Run fills what it can, serially, one list per tenant, URL and key, with no
// retry. It logs ids and counts only: never a key, a URL or a schema.
func (b *Backfill) Run(ctx context.Context) (BackfillCounts, error) {
	var c BackfillCounts
	rows, err := b.rows(ctx)
	if err != nil {
		return c, err
	}
	c.Selected = len(rows)
	limit := b.Limit
	if limit <= 0 {
		limit = probeLimit
	}
	type listed struct {
		tools []mcp.RemoteTool
		err   error
	}
	lists := map[backfillGroup]listed{}
	tools := map[string]map[string]gateway.Tool{}
	filled := map[string]bool{}
	for _, r := range rows {
		if !b.relayKeyURL(r.url) {
			c.SkippedHost++
			continue
		}
		cred, err := b.Store.Keys.Open(r.tenant, r.name, r.keyID, r.sealed)
		if err != nil || cred == "" {
			c.Failed++
			b.log("backfill: key not opened", r)
			continue
		}
		g := backfillGroup{tenant: r.tenant, url: r.url, key: sha256.Sum256([]byte(cred))}
		l, ok := lists[g]
		if !ok {
			lctx, cancel := context.WithTimeout(ctx, limit)
			l.tools, l.err = b.Remote.ListTools(lctx, r.url, cred)
			cancel()
			lists[g] = l
			if l.err == nil {
				c.Listed++
			}
		}
		if l.err != nil {
			c.Failed++
			b.logFailure(r, l.err)
			continue
		}
		var schema json.RawMessage
		for _, t := range l.tools {
			if t.Name == r.upstream {
				schema = keptOutput(t.OutputSchema)
				break
			}
		}
		if schema == nil {
			c.Missing++
			continue
		}
		if err := b.countChange(ctx, &c, tools, r, schema); err != nil {
			return c, err
		}
		if b.DryRun {
			c.Filled++
			continue
		}
		tag, err := b.Store.Pool.Exec(ctx, `UPDATE gateway.tools SET output_schema = $3
			WHERE tenant_id = $1 AND name = $2 AND output_schema IS NULL`, r.tenant, r.name, schema)
		if err != nil {
			return c, err
		}
		if tag.RowsAffected() == 1 {
			c.Filled++
			filled[r.tenant] = true
			b.log("backfill: filled", r)
		}
	}
	// The class record the api serves (gate, floor) follows the filled
	// schema now, as it would at the next start.
	for tenant := range filled {
		n, err := b.Catalog.RecordTenantClasses(ctx, tenant)
		c.Recorded += n
		if err != nil {
			return c, err
		}
	}
	return c, nil
}

// countChange counts what filling r with schema changes in its tool's class
// record, read as a call reads the tool.
func (b *Backfill) countChange(ctx context.Context, c *BackfillCounts, tools map[string]map[string]gateway.Tool, r backfillRow, schema json.RawMessage) error {
	if b.Catalog == nil {
		return nil
	}
	byName, ok := tools[r.tenant]
	if !ok {
		ts, err := b.Catalog.Tools(ctx, r.tenant)
		if err != nil {
			return err
		}
		byName = map[string]gateway.Tool{}
		for _, t := range ts {
			byName[t.Name] = t
		}
		tools[r.tenant] = byName
	}
	t, ok := byName[r.name]
	if !ok {
		return nil
	}
	before := t.ClassRecord()
	cb, by := t.ClassBy()
	mayRead := t.PersonMaySayRead(cb, by)
	t.OutputSchema = schema
	after := t.ClassRecord()
	ca, bya := t.ClassBy()
	changed := false
	if before.Class != after.Class || before.Floor != after.Floor || before.Known != after.Known || before.HandsOut != after.HandsOut ||
		before.Unknown != after.Unknown || before.Unproved != after.Unproved {
		c.RecordChanges++
		changed = true
	}
	if contract.ClassRank(after.Class) > contract.ClassRank(before.Class) {
		c.ClassRises++
	}
	if contract.ClassRank(after.Floor) > contract.ClassRank(before.Floor) {
		c.FloorRises++
	}
	if mayRead && !t.PersonMaySayRead(ca, bya) {
		c.ReadLoweringStops++
	}
	if changed {
		b.log("backfill: class record changes once filled", r)
	}
	return nil
}

// rows are the live relay rows with no output schema: a stored key, not
// paused. A removed connection has no row.
func (b *Backfill) rows(ctx context.Context) ([]backfillRow, error) {
	rs, err := b.Store.Pool.Query(ctx, `SELECT tenant_id, name, upstream_url, upstream_tool, credential_key_id, credential
		FROM gateway.tools WHERE output_schema IS NULL AND credential IS NOT NULL AND paused_reason = ''
		ORDER BY tenant_id, name`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []backfillRow
	for rs.Next() {
		var r backfillRow
		if err := rs.Scan(&r.tenant, &r.name, &r.url, &r.upstream, &r.keyID, &r.sealed); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

// relayKeyURL says whether a stored key may be sent to raw: https, the
// default port, no user info, on a relay's host.
func (b *Backfill) relayKeyURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	for _, relay := range b.RelayURLs {
		ru, err := url.Parse(strings.TrimSpace(relay))
		if err == nil && ru.Hostname() != "" && strings.EqualFold(ru.Hostname(), u.Hostname()) {
			return true
		}
	}
	return false
}

func (b *Backfill) log(msg string, r backfillRow) {
	if b.Logger != nil {
		b.Logger.Info(msg, slog.String("tenant", r.tenant), slog.String("tool", r.name))
	}
}

// logFailure logs a relay list that failed for r: its relay's host and the
// failure's kind (failureKind), so a dry run's failures read as which relays
// and why. Never the URL's path or query, the key, or the error's own words,
// which can carry them.
func (b *Backfill) logFailure(r backfillRow, err error) {
	if b.Logger == nil {
		return
	}
	host := ""
	if u, perr := url.Parse(r.url); perr == nil {
		host = u.Hostname()
	}
	b.Logger.Info("backfill: list failed", slog.String("tenant", r.tenant), slog.String("tool", r.name),
		slog.String("host", host), slog.String("why", failureKind(err)))
}

// statusWords finds the relay's answer anywhere in a list's error: the
// client wraps it with the step that met it ("discover: status 401",
// "initialize: status 500"), and its RPC says "answer <code>". Only the code
// is kept from it.
var statusWords = regexp.MustCompile(`\b(?:status|answer) ([1-5][0-9][0-9])\b( unreadable)?`)

// failureKind is why a list failed, in words that carry nothing of the
// request: "timeout", "status <code>" (the relay's answer, at whichever step
// of the list it came), "status <code> unreadable" (an answer that wasn't
// JSON-RPC), "unreachable" (no answer: a refused or reset connection, a name
// that doesn't resolve), or "error".
func failureKind(err error) string {
	var ue *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case statusWords.MatchString(err.Error()):
		m := statusWords.FindStringSubmatch(err.Error())
		return "status " + m[1] + m[2]
	case errors.As(err, &ue):
		if ue.Timeout() {
			return "timeout"
		}
		return "unreachable"
	}
	return "error"
}

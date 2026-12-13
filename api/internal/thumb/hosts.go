package thumb

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/pgschema"
)

// A product's picture comes from a page the account's own run had open
// (row 24): planque, whose browser saw the page and the pictures it loaded,
// registers the hosts they came from with its connector key, and KIFF fetches
// a picture only from a host a live registration of the caller's account
// holds. Neither the caller nor a page's markup names a host KIFF fetches
// from: only what planque saw load does.
const (
	// PictureHostsLife is how long a registration lives.
	PictureHostsLife = 30 * time.Minute
	// MaxPictureRegistrations is how many live registrations an account
	// keeps: the oldest goes first.
	MaxPictureRegistrations = 50
)

// PictureHosts keeps each account's registered picture hosts.
type PictureHosts interface {
	// Register keeps hosts, loaded by a page on pageHost, for tenant until
	// now plus PictureHostsLife.
	Register(ctx context.Context, tenant, pageHost string, hosts []string, now time.Time) error
	// Has says a live registration of tenant holds host exactly.
	Has(ctx context.Context, tenant, host string, now time.Time) (bool, error)
}

// PictureHostList checks a registration: the page's host and 1 to 10 image
// hosts, each a plain lowercase DNS name (no IP address, port or wildcard),
// each once.
func PictureHostList(pageHost string, hosts []string) ([]string, error) {
	if !plainHost(pageHost) {
		return nil, refused(ReasonBadShopHosts)
	}
	checked, err := ShopHosts(hosts)
	if err != nil {
		return nil, err
	}
	slices.Sort(checked)
	return slices.Compact(checked), nil
}

//go:embed sql/picture_hosts.sql
var pictureHostsSQL string

// ApplyPictureHostsSchema creates the registrations' table.
func ApplyPictureHostsSchema(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pgschema.Apply(ctx, pool, "thumb/picture_hosts", pictureHostsSQL); err != nil {
		return fmt.Errorf("apply picture hosts schema: %w", err)
	}
	return nil
}

// PostgresPictureHosts keeps registrations in cloud_meta.picture_hosts.
type PostgresPictureHosts struct{ Pool *pgxpool.Pool }

// Register drops the account's expired registrations, keeps this one, and
// then only its newest MaxPictureRegistrations live ones, in one transaction.
func (p PostgresPictureHosts) Register(ctx context.Context, tenant, pageHost string, hosts []string, now time.Time) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	at := now.UTC()
	if _, err := tx.Exec(ctx, `DELETE FROM cloud_meta.picture_hosts WHERE tenant_id = $1 AND expires_at <= $2`, tenant, at); err != nil {
		return fmt.Errorf("thumb: picture hosts: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cloud_meta.picture_hosts (tenant_id, page_host, hosts, made_at, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		tenant, pageHost, hosts, at, at.Add(PictureHostsLife)); err != nil {
		return fmt.Errorf("thumb: picture hosts: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cloud_meta.picture_hosts WHERE tenant_id = $1 AND id NOT IN (
		SELECT id FROM cloud_meta.picture_hosts WHERE tenant_id = $1 ORDER BY made_at DESC, id DESC LIMIT $2)`, tenant, MaxPictureRegistrations); err != nil {
		return fmt.Errorf("thumb: picture hosts: %w", err)
	}
	return tx.Commit(ctx)
}

// Has says a live registration of tenant holds host exactly.
func (p PostgresPictureHosts) Has(ctx context.Context, tenant, host string, now time.Time) (bool, error) {
	var ok bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.picture_hosts WHERE tenant_id = $1 AND expires_at > $3 AND $2 = ANY(hosts))`,
		tenant, host, now.UTC()).Scan(&ok)
	return ok, err
}

// MemoryPictureHosts keeps registrations in memory (tests and local runs).
type MemoryPictureHosts struct {
	mu   sync.Mutex
	regs map[string][]pictureReg
}

type pictureReg struct {
	hosts   []string
	expires time.Time
}

// Register keeps hosts for tenant, as PostgresPictureHosts does.
func (m *MemoryPictureHosts) Register(_ context.Context, tenant, _ string, hosts []string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.regs == nil {
		m.regs = map[string][]pictureReg{}
	}
	live := slices.DeleteFunc(m.regs[tenant], func(r pictureReg) bool { return !r.expires.After(now) })
	live = append(live, pictureReg{hosts: slices.Clone(hosts), expires: now.Add(PictureHostsLife)})
	if len(live) > MaxPictureRegistrations {
		live = live[len(live)-MaxPictureRegistrations:]
	}
	m.regs[tenant] = live
	return nil
}

// Has says a live registration of tenant holds host exactly.
func (m *MemoryPictureHosts) Has(_ context.Context, tenant, host string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.regs[tenant] {
		if r.expires.After(now) && slices.Contains(r.hosts, host) {
			return true, nil
		}
	}
	return false, nil
}

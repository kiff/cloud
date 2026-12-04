package billing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A discount is a stated rate for one account, set in /ops: a
// whole multiple of 5%, from 5% to 50%, off the plan, the packs, or both,
// until an end date at most 12 months out. Never a code: Stripe holds one
// coupon per rate (MetaDiscount on it), never a promotion code, and KIFF
// puts it on the account's subscription and on its own checkouts only.
const (
	DiscountMinRate  = 5
	DiscountMaxRate  = 50
	DiscountRateStep = 5
	// DiscountMaxMonths is how far out a rate may end.
	DiscountMaxMonths = 12

	CoversPlan  = "plan"
	CoversPacks = "packs"
	CoversBoth  = "both"

	// MetaDiscount is the discount's id, on its Stripe coupon and on each
	// checkout that carries it.
	MetaDiscount = "kiff_discount"
)

// DiscountWhys are the reasons a rate may be set for; the line that goes
// with one is the audit log's, never the customer's.
var DiscountWhys = []string{"nonprofit", "education", "partner", "other"}

// Errors a discount is refused with.
var (
	ErrDiscountRate   = errors.New("billing: a rate is a whole multiple of 5%, from 5% to 50%")
	ErrDiscountEnd    = errors.New("billing: a rate ends in the future, at most 12 months out")
	ErrDiscountCovers = errors.New("billing: a rate covers the plan, the packs, or both")
	ErrDiscountWhy    = errors.New("billing: a rate's why is nonprofit, education, partner or other")
	// ErrDiscount99 is a rate that would make a price it covers end in 98
	// or 99.
	ErrDiscount99 = errors.New("billing: the rate makes a price end in 98 or 99")
	// ErrDiscountOpen is a second rate while the account has one.
	ErrDiscountOpen = errors.New("billing: the account already has a rate; end it first")
	// ErrDiscountNotFound is no such rate, or none open.
	ErrDiscountNotFound = errors.New("billing: no such rate")
	// ErrScheduleNotKIFFs is a rate set or ended while the subscription
	// follows a Stripe schedule KIFF didn't make: nothing is written, so
	// none of that schedule's own settings are reset.
	ErrScheduleNotKIFFs = errors.New("billing: the subscription follows a Stripe schedule made outside KIFF; nothing was written")
)

// Discount is one account's rate.
type Discount struct {
	ID       string
	TenantID string
	// Rate is the percentage off.
	Rate   int
	Covers string
	// StartsAt is when it was set; EndsAt when it ends by itself; EndedAt
	// when it was ended, early or by the sweep, nil while it's open.
	StartsAt, EndsAt time.Time
	EndedAt          *time.Time
	// CouponID is its Stripe coupon, once made.
	CouponID string
	Why      string
	SetBy    string
}

// NewDiscountID is a new rate's id.
func NewDiscountID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "disc_" + hex.EncodeToString(b[:])
}

// Open says the rate hasn't been ended.
func (d Discount) Open() bool { return d.EndedAt == nil }

// ActiveAt says the rate applies at t: open, and t within its dates.
func (d Discount) ActiveAt(t time.Time) bool {
	return d.Open() && !t.Before(d.StartsAt) && t.Before(d.EndsAt)
}

// CoversPlan and CoversPacks say what it's off.
func (d Discount) CoversPlan() bool  { return d.Covers == CoversPlan || d.Covers == CoversBoth }
func (d Discount) CoversPacks() bool { return d.Covers == CoversPacks || d.Covers == CoversBoth }

// Months is how many monthly invoices Stripe's coupon lasts for on a
// subscription: every month that starts before the end, at most 12. KIFF's
// sweep ends the rate on its date whatever Stripe counts.
func (d Discount) Months() int {
	n := 0
	for t := d.StartsAt; t.Before(d.EndsAt) && n < DiscountMaxMonths; t = t.AddDate(0, 1, 0) {
		n++
	}
	return max(n, 1)
}

// Discounted are what cents costs at rate, as Stripe may round the
// discount: half up, and half to even. Both are listed (once when they
// agree), so a check holds whichever Stripe uses.
func Discounted(cents int64, rate int) []int64 {
	num := cents * int64(rate)
	whole, rest := num/100, num%100
	up, even := whole, whole
	if rest >= 50 {
		up++
	}
	if rest > 50 || (rest == 50 && whole%2 == 1) {
		even++
	}
	out := []int64{cents - up}
	if even != up {
		out = append(out, cents-even)
	}
	return out
}

// CheckDiscount says why a rate can't be set, or nil: the rate's steps, what
// it covers, its why, its end (after now, at most 12 months out), and that no
// price it covers (prices, in the currency's minor unit) would end in 98 or
// 99 at it.
func CheckDiscount(d Discount, now time.Time, prices []int64) error {
	switch {
	case d.Rate < DiscountMinRate || d.Rate > DiscountMaxRate || d.Rate%DiscountRateStep != 0:
		return ErrDiscountRate
	case d.Covers != CoversPlan && d.Covers != CoversPacks && d.Covers != CoversBoth:
		return ErrDiscountCovers
	case !slices.Contains(DiscountWhys, d.Why):
		return ErrDiscountWhy
	case !d.EndsAt.After(now) || d.EndsAt.After(now.AddDate(0, DiscountMaxMonths, 0)):
		return ErrDiscountEnd
	}
	for _, p := range prices {
		for _, at := range Discounted(p, d.Rate) {
			if c := at % 100; c == 98 || c == 99 {
				return fmt.Errorf("%w: %d at %d%% is %d", ErrDiscount99, p, d.Rate, at)
			}
		}
	}
	return nil
}

// DiscountStore keeps the rates.
type DiscountStore interface {
	// Create records d, open. A second open rate on the account is
	// ErrDiscountOpen.
	Create(ctx context.Context, d Discount) error
	// Get is rate id; ErrDiscountNotFound when there's none.
	Get(ctx context.Context, id string) (Discount, error)
	// Open is the account's open rate; ok false when it has none.
	Open(ctx context.Context, tenantID string) (d Discount, ok bool, err error)
	// SetCoupon records the rate's Stripe coupon.
	SetCoupon(ctx context.Context, id, couponID string) error
	// End ends the rate at at; one already ended stays as it was.
	End(ctx context.Context, id string, at time.Time) error
	// Delete removes a rate that never took effect (its audit entry or its
	// Stripe coupon failed).
	Delete(ctx context.Context, id string) error
	// Due are the open rates whose end is at or before now.
	Due(ctx context.Context, now time.Time) ([]Discount, error)
}

// MemoryDiscounts is a DiscountStore in memory, for tests and a deployment
// without Postgres.
type MemoryDiscounts struct {
	mu   sync.Mutex
	rows map[string]Discount
}

// NewMemoryDiscounts is an empty MemoryDiscounts.
func NewMemoryDiscounts() *MemoryDiscounts { return &MemoryDiscounts{rows: map[string]Discount{}} }

func (m *MemoryDiscounts) Create(_ context.Context, d Discount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.TenantID == d.TenantID && r.Open() {
			return ErrDiscountOpen
		}
	}
	m.rows[d.ID] = d
	return nil
}

func (m *MemoryDiscounts) Get(_ context.Context, id string) (Discount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[id]
	if !ok {
		return Discount{}, ErrDiscountNotFound
	}
	return d, nil
}

func (m *MemoryDiscounts) Open(_ context.Context, tenantID string) (Discount, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.TenantID == tenantID && r.Open() {
			return r, true, nil
		}
	}
	return Discount{}, false, nil
}

func (m *MemoryDiscounts) SetCoupon(_ context.Context, id, couponID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[id]
	if !ok {
		return ErrDiscountNotFound
	}
	d.CouponID = couponID
	m.rows[id] = d
	return nil
}

func (m *MemoryDiscounts) End(_ context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[id]
	if !ok {
		return ErrDiscountNotFound
	}
	if d.EndedAt == nil {
		at := at.UTC()
		d.EndedAt = &at
		m.rows[id] = d
	}
	return nil
}

func (m *MemoryDiscounts) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}

func (m *MemoryDiscounts) Due(_ context.Context, now time.Time) ([]Discount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Discount
	for _, r := range m.rows {
		if r.Open() && !now.Before(r.EndsAt) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Discount) int { return a.EndsAt.Compare(b.EndsAt) })
	return out, nil
}

// PostgresDiscounts is the DiscountStore in cloud_meta.billing_discounts.
type PostgresDiscounts struct{ Pool *pgxpool.Pool }

const discountColumns = `id, tenant_id, rate, covers, starts_at, ends_at, ended_at, coupon_id, why, set_by`

func scanDiscount(row pgx.Row) (Discount, error) {
	var d Discount
	err := row.Scan(&d.ID, &d.TenantID, &d.Rate, &d.Covers, &d.StartsAt, &d.EndsAt, &d.EndedAt, &d.CouponID, &d.Why, &d.SetBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Discount{}, ErrDiscountNotFound
	}
	d.StartsAt, d.EndsAt = d.StartsAt.UTC(), d.EndsAt.UTC()
	if d.EndedAt != nil {
		t := d.EndedAt.UTC()
		d.EndedAt = &t
	}
	return d, err
}

func (p *PostgresDiscounts) Create(ctx context.Context, d Discount) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO cloud_meta.billing_discounts (`+discountColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		d.ID, d.TenantID, d.Rate, d.Covers, d.StartsAt, d.EndsAt, d.EndedAt, d.CouponID, d.Why, d.SetBy)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrDiscountOpen
	}
	return err
}

func (p *PostgresDiscounts) Get(ctx context.Context, id string) (Discount, error) {
	return scanDiscount(p.Pool.QueryRow(ctx, `SELECT `+discountColumns+` FROM cloud_meta.billing_discounts WHERE id = $1`, id))
}

func (p *PostgresDiscounts) Open(ctx context.Context, tenantID string) (Discount, bool, error) {
	d, err := scanDiscount(p.Pool.QueryRow(ctx, `SELECT `+discountColumns+` FROM cloud_meta.billing_discounts WHERE tenant_id = $1 AND ended_at IS NULL`, tenantID))
	if errors.Is(err, ErrDiscountNotFound) {
		return Discount{}, false, nil
	}
	return d, err == nil, err
}

func (p *PostgresDiscounts) SetCoupon(ctx context.Context, id, couponID string) error {
	tag, err := p.Pool.Exec(ctx, `UPDATE cloud_meta.billing_discounts SET coupon_id = $2 WHERE id = $1`, id, couponID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrDiscountNotFound
	}
	return err
}

func (p *PostgresDiscounts) End(ctx context.Context, id string, at time.Time) error {
	tag, err := p.Pool.Exec(ctx, `UPDATE cloud_meta.billing_discounts SET ended_at = COALESCE(ended_at, $2) WHERE id = $1`, id, at.UTC())
	if err == nil && tag.RowsAffected() == 0 {
		return ErrDiscountNotFound
	}
	return err
}

func (p *PostgresDiscounts) Delete(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM cloud_meta.billing_discounts WHERE id = $1`, id)
	return err
}

func (p *PostgresDiscounts) Due(ctx context.Context, now time.Time) ([]Discount, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+discountColumns+` FROM cloud_meta.billing_discounts WHERE ended_at IS NULL AND ends_at <= $1 ORDER BY ends_at`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Discount
	for rows.Next() {
		d, err := scanDiscount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

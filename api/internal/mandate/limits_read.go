package mandate

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// LimitsAsk is what a Card's limit lines read of it: its history from HistorySince, its draws from DrawsSince, and the balance of
// each of Totals.
type LimitsAsk struct {
	Card                     Mandate
	HistorySince, DrawsSince time.Time
	Totals                   []Aggregate
}

// LimitsRead is what they read, each with why it couldn't be, as reading it by itself would say.
type LimitsRead struct {
	History     WarningHistory
	HistoryErr  error
	Draws       []Draw
	Releases    []EffectRelease
	Balances    []LimitBalance
	BalanceErrs []error
}

// LimitsReader is a store that reads many Cards' limits at once. An error is of all of them: whoever asked reads each by itself.
type LimitsReader interface {
	ReadLimits(ctx context.Context, tenant string, asks []LimitsAsk, now time.Time) ([]LimitsRead, error)
}

// limitsAtOnce is how many Cards' reads go in one message.
const limitsAtOnce = 100

// ReadLimits makes for each Card the very reads that WarningHistory, Draws, EffectReleases and LimitBalance make, by their own code
// and their own words, sent together: a list of Cards waits for the database once for a hundred of them, and not eight times for
// each. All of it is read as of one moment.
func (s *PostgresStore) ReadLimits(ctx context.Context, tenant string, asks []LimitsAsk, now time.Time) ([]LimitsRead, error) {
	out := make([]LimitsRead, 0, len(asks))
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for len(asks) > 0 {
		n := min(len(asks), limitsAtOnce)
		got, err := readLimitsTogether(ctx, tx, tenant, asks[:n], now)
		if err != nil {
			return nil, err
		}
		out, asks = append(out, got...), asks[n:]
	}
	return out, tx.Commit(ctx)
}

func readLimitsTogether(ctx context.Context, tx pgx.Tx, tenant string, asks []LimitsAsk, now time.Time) ([]LimitsRead, error) {
	// First each read is made on no answer at all, to know what it asks. Then all of that is sent, and each is made again on its
	// own answers: so what's sent is what the reads ask, and nobody writes it down a second time.
	first := &asking{}
	for _, a := range asks {
		if _, err := readLimitsOf(ctx, first, tenant, a, now); err != nil {
			return nil, err
		}
	}
	sent := tx.SendBatch(ctx, &first.batch)
	defer func() { _ = sent.Close() }()
	answers := &answering{sent: sent, asked: first.batch.QueuedQueries, starts: first.starts}
	out := make([]LimitsRead, 0, len(asks))
	for _, a := range asks {
		got, err := readLimitsOf(ctx, answers, tenant, a, now)
		if err != nil {
			return nil, err
		}
		out = append(out, got)
	}
	return out, sent.Close()
}

// limitsQuerier is what a Card's reads are made on: begin says that the next of them starts.
type limitsQuerier interface {
	querier
	begin() error
}

// readLimitsOf makes one Card's reads on q. Only what a read says of the Card itself is its own answer: too long a history, or a
// ledger that can't be summed. Any other error is of all the Cards.
func readLimitsOf(ctx context.Context, q limitsQuerier, tenant string, a LimitsAsk, now time.Time) (LimitsRead, error) {
	var r LimitsRead
	var err error
	if err = q.begin(); err != nil {
		return r, err
	}
	if r.History, r.HistoryErr = readWarningHistory(ctx, q, tenant, a.Card.ID, a.HistorySince, now); r.HistoryErr != nil && !errors.Is(r.HistoryErr, ErrWarningHistory) {
		return r, r.HistoryErr
	}
	if err = q.begin(); err != nil {
		return r, err
	}
	if r.Draws, err = readDraws(ctx, q, tenant, a.Card.ID, a.DrawsSince); err != nil {
		return r, err
	}
	if err = q.begin(); err != nil {
		return r, err
	}
	if r.Releases, err = readEffectReleases(ctx, q, tenant, a.Card.ID); err != nil {
		return r, err
	}
	for _, total := range a.Totals {
		if err = q.begin(); err != nil {
			return r, err
		}
		b, err := readLimitBalance(ctx, q, tenant, a.Card, total, now, "")
		if err != nil && !errors.Is(err, ErrUsageUnavailable) {
			return r, err
		}
		r.Balances, r.BalanceErrs = append(r.Balances, b), append(r.BalanceErrs, err)
	}
	return r, nil
}

// asking takes down what the reads ask, and answers each with nothing.
type asking struct {
	batch  pgx.Batch
	starts []int
}

func (a *asking) begin() error { a.starts = append(a.starts, a.batch.Len()); return nil }

func (a *asking) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	a.batch.Queue(sql, args...)
	return nothing{}, nil
}

func (a *asking) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	a.batch.Queue(sql, args...)
	return nothing{}
}

func (a *asking) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errOnlyReads
}

var (
	errOnlyReads = errors.New("mandate: a Card's limits are only read")
	errNotAsked  = errors.New("mandate: a Card's limits were read in another order than asked")
)

// answering gives each read the answers to what it asked, in order.
type answering struct {
	sent   pgx.BatchResults
	asked  []*pgx.QueuedQuery
	starts []int
	at     int
}

// begin goes to where the next read's answers start, past any that the read before it left: one that found too much stops there.
func (a *answering) begin() error {
	if len(a.starts) == 0 {
		return errNotAsked
	}
	for ; a.at < a.starts[0]; a.at++ {
		rows, err := a.sent.Query()
		if err != nil {
			return err
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if a.at != a.starts[0] {
		return errNotAsked
	}
	a.starts = a.starts[1:]
	return nil
}

// is says the next answer is to sql with args, and takes it. A read whose arguments came from an earlier answer would have been
// sent with none of it: its own rows were never asked for.
func (a *answering) is(sql string, args []any) bool {
	if a.at >= len(a.asked) || a.asked[a.at].SQL != sql || !reflect.DeepEqual(a.asked[a.at].Arguments, args) {
		return false
	}
	a.at++
	return true
}

func (a *answering) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	if !a.is(sql, args) {
		return nil, errNotAsked
	}
	return a.sent.Query()
}

func (a *answering) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if !a.is(sql, args) {
		return refusedRow{}
	}
	return a.sent.QueryRow()
}

func (a *answering) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errOnlyReads
}

type refusedRow struct{}

func (refusedRow) Scan(...any) error { return errNotAsked }

// nothing is an answer with no rows, and one row that sets nothing.
type nothing struct{}

func (nothing) Close()                                       {}
func (nothing) Err() error                                   { return nil }
func (nothing) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (nothing) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (nothing) Next() bool                                   { return false }
func (nothing) Scan(...any) error                            { return nil }
func (nothing) Values() ([]any, error)                       { return nil, nil }
func (nothing) RawValues() [][]byte                          { return nil }
func (nothing) Conn() *pgx.Conn                              { return nil }

// ReadLimits is the same by the memory store's own reads.
func (s *MemoryStore) ReadLimits(ctx context.Context, tenant string, asks []LimitsAsk, now time.Time) ([]LimitsRead, error) {
	out := make([]LimitsRead, 0, len(asks))
	for _, a := range asks {
		var r LimitsRead
		var err error
		r.History, r.HistoryErr = s.WarningHistory(ctx, tenant, a.Card.ID, a.HistorySince, now)
		if r.Draws, err = s.Draws(ctx, tenant, a.Card.ID, a.DrawsSince); err != nil {
			return nil, err
		}
		if r.Releases, err = s.EffectReleases(ctx, tenant, a.Card.ID); err != nil {
			return nil, err
		}
		for _, total := range a.Totals {
			b, err := ReadLimitBalance(ctx, s, tenant, a.Card, total, now, "")
			r.Balances, r.BalanceErrs = append(r.Balances, b), append(r.BalanceErrs, err)
		}
		out = append(out, r)
	}
	return out, nil
}

package handlers

import (
	"context"
	"net/http"

	"github.com/kiff/cloud/api/internal/mandate"
)

// A draft is drawn against the whole account: every Card it has, its domains, its tools' classes and titles. Within one look at
// what waits, one preview, one completing of a draft, and one submit up to where the draft is stored, they're read once (withAccountRead), however often
// they're asked for, so all of it is drawn from the same account too. It lasts as long as the request at most and is never kept
// for the next. A yes begins its own (withoutAccountRead), as it has to, a submit that's its own yes too: one for what it's held
// against before anything is issued, and another for what's drawn of it after.
type accountRead struct{ kept map[string]any }

type accountReadKey struct{}

func withAccountRead(r *http.Request) *http.Request {
	if a, _ := r.Context().Value(accountReadKey{}).(*accountRead); a != nil {
		return r // begun already
	}
	return r.WithContext(context.WithValue(r.Context(), accountReadKey{}, &accountRead{kept: map[string]any{}}))
}

// withoutAccountRead is r with nothing kept: whatever's asked for from here on is read as it stands now.
func withoutAccountRead(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), accountReadKey{}, (*accountRead)(nil)))
}

// readOnce is what read answers, kept for the rest of a look under what it is; anywhere else it's read each time. An error is
// kept as well: a look that couldn't read the account's Cards for one draft doesn't draw the next as if it had. What it
// answers is shared, so nobody writes into it. A request is drawn by one goroutine, so it takes no lock.
func readOnce[T any](ctx context.Context, what string, read func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	a, _ := ctx.Value(accountReadKey{}).(*accountRead)
	if a == nil {
		return read()
	}
	if had, ok := a.kept[what].(answer); ok {
		return had.v, had.err
	}
	v, err := read()
	a.kept[what] = answer{v, err}
	return v, err
}

// accountCards are every Card the account has, newest first: shared within a look, so whoever leaves some out copies the list.
func (h *MandatesHandler) accountCards(ctx context.Context, tenantID string) ([]mandate.Mandate, error) {
	return readOnce(ctx, "cards of "+tenantID, func() ([]mandate.Mandate, error) { return h.store.List(ctx, tenantID) })
}

package handlers

import (
	"context"
	"net/http"

	"github.com/kiff/cloud/api/internal/mandate"
)

// A look at what waits draws each draft against the whole account: every Card it has, its domains, its tools' classes and
// titles. Within one look they're read once (withAccountRead), however many drafts it draws, so each is drawn from the same
// account too. It lasts as long as the request and is never kept for the next. Only what looks asks for it: a preview, a
// submit and a yes read anew at each step, as a yes has to.
type accountRead struct{ kept map[string]any }

type accountReadKey struct{}

func withAccountRead(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), accountReadKey{}, &accountRead{kept: map[string]any{}}))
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

// accountCards are every Card the account has, newest first.
func (h *MandatesHandler) accountCards(ctx context.Context, tenantID string) ([]mandate.Mandate, error) {
	return readOnce(ctx, "cards of "+tenantID, func() ([]mandate.Mandate, error) { return h.store.List(ctx, tenantID) })
}

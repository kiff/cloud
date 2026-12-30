package mandate

import (
	"context"
	"errors"
	"testing"
)

// An answer is only to the read that asked for it: another question, or the same one with other arguments, is refused, and never
// given the rows of what was sent.
func TestAnAnswerIsOnlyToWhatWasAsked(t *testing.T) {
	ctx := context.Background()
	first := &asking{}
	if _, err := first.Query(ctx, "SELECT 1 WHERE $1", "card-1"); err != nil {
		t.Fatal(err)
	}
	for name, ask := range map[string]struct{ sql, arg string }{"another question": {"SELECT 2 WHERE $1", "card-1"}, "another Card": {"SELECT 1 WHERE $1", "card-2"}} {
		a := &answering{asked: first.batch.QueuedQueries}
		if _, err := a.Query(ctx, ask.sql, ask.arg); !errors.Is(err, errNotAsked) {
			t.Errorf("%s: %v", name, err)
		}
		if err := a.QueryRow(ctx, ask.sql, ask.arg).Scan(); !errors.Is(err, errNotAsked) {
			t.Errorf("%s, one row: %v", name, err)
		}
	}
	if a := (&answering{asked: first.batch.QueuedQueries}); !a.is("SELECT 1 WHERE $1", []any{"card-1"}) || a.is("SELECT 1 WHERE $1", []any{"card-1"}) {
		t.Error("the question that was asked isn't answered, or is answered twice")
	}
}

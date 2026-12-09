package membership_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/membership"
)

// HoldAnswersBy is one person's answers on one account, newest first, at
// most the limit: what their own export lists.
func TestMemoryHoldAnswersBy(t *testing.T) {
	ctx := context.Background()
	st := membership.NewMemoryStore()
	at := func(m int) time.Time { return time.Date(2026, 12, 9, 10, m, 0, 0, time.UTC) }
	for _, a := range []membership.HoldAnswer{
		{TenantID: "t1", HoldID: "h1", Answer: "approve_once", Answerer: "alice", At: at(1)},
		{TenantID: "t1", HoldID: "h2", Answer: "reject", Answerer: "bob", At: at(2)},
		{TenantID: "t1", HoldID: "h3", Answer: "reject", Answerer: "alice", At: at(3)},
		{TenantID: "t2", HoldID: "h4", Answer: "approve_once", Answerer: "alice", At: at(4)},
	} {
		if err := st.RecordHoldAnswer(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(as []membership.HoldAnswer) string {
		var out []string
		for _, a := range as {
			out = append(out, a.HoldID)
		}
		return strings.Join(out, ",")
	}
	if got, err := st.HoldAnswersBy(ctx, "t1", "alice", 10); err != nil || ids(got) != "h3,h1" {
		t.Fatalf("alice on t1 = %s %v, want h3,h1", ids(got), err)
	}
	if got, _ := st.HoldAnswersBy(ctx, "t1", "alice", 1); ids(got) != "h3" {
		t.Fatalf("alice's newest = %s", ids(got))
	}
	if got, _ := st.HoldAnswersBy(ctx, "t1", "carol", 10); got == nil || len(got) != 0 {
		t.Fatalf("nobody's = %#v, want an empty list", got)
	}
}

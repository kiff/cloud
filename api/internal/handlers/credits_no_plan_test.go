package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

// What an account with no plan costs is counted and told to KIFF, and stops
// nobody: each run's first report says the day's spend, the account's and
// everyone's, in one line an alarm reads. A run sent again says nothing, a
// run on a plan says nothing, and a sum that can't be read is an error that
// says so, never a refused report.
func TestARunWithNoPlanSaysTheDaysSpend(t *testing.T) {
	report := func(r *creditsRig, run string) []map[string]any {
		t.Helper()
		var log bytes.Buffer
		mux := http.NewServeMux()
		NewCreditsHandler(r.tenants, r.ledger, slog.New(slog.NewJSONHandler(&log, nil))).WithClock(func() time.Time { return r.now }).Register(mux)
		if rr := serve(mux, r.setup(), http.MethodPut, "/v1/me/runs/"+run+"/usage", aRun, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("report %s: %d %s", run, rr.Code, rr.Body.String())
		}
		var said []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(log.String()), "\n") {
			var line map[string]any
			if json.Unmarshal([]byte(l), &line) == nil && strings.HasPrefix(line["msg"].(string), "credits: no-plan spend") {
				said = append(said, line)
			}
		}
		return said
	}
	r := newCreditsRigOn(t, map[string]any{})
	r.ledger.noPlanAccount, r.ledger.noPlanAll = 900_000, 4_000_000
	said := report(r, "c-1")
	ended := r.ledger.kept["c-1"].Ended
	if len(said) != 1 || said[0]["msg"] != "credits: no-plan spend" || said[0]["level"] != "INFO" || said[0]["tenant"] != r.id ||
		said[0]["account_micro_usd"] != float64(900_000) || said[0]["all_micro_usd"] != float64(4_000_000) || said[0]["day"] != ended.UTC().Format(time.DateOnly) {
		t.Fatalf("the line the alarm reads: %v", said)
	}
	if len(r.ledger.noPlanDays) != 1 || !r.ledger.noPlanDays[0].Equal(ended) {
		t.Fatalf("asked for %v, want the day the run ended, %v", r.ledger.noPlanDays, ended)
	}
	if said := report(r, "c-1"); len(said) != 0 {
		t.Fatalf("the same run sent again: %v", said)
	}
	r.ledger.noPlanErr = errors.New("down")
	if said := report(r, "c-2"); len(said) != 1 || said[0]["msg"] != "credits: no-plan spend unread" || said[0]["level"] != "ERROR" {
		t.Fatalf("a sum that can't be read: %v", said)
	}
	solo := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanSolo)})
	if said := report(solo, "c-3"); len(said) != 0 || len(solo.ledger.noPlanDays) != 0 {
		t.Fatalf("a run on a plan: %v", said)
	}
}

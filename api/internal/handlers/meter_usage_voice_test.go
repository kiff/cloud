package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

type fakeVoiceIncluded map[string]int64

func (f fakeVoiceIncluded) VoiceIncludedUsed(_ context.Context, tenantID string, _ time.Time) (int64, error) {
	return f[tenantID], nil
}

// The usage read says how many voice seconds the plan still includes this
// period, open calls' held ones taken off, and when they're renewed: the
// call screens read them. Company includes none. An earlier period's read
// leaves them out.
func TestUsageSaysTheIncludedVoiceSecondsLeft(t *testing.T) {
	for _, c := range []struct {
		meta map[string]any
		used int64
		want int
	}{
		{map[string]any{tenant.MetadataKeyPlan: "solo"}, 0, 600},
		{map[string]any{tenant.MetadataKeyPlan: "solo"}, 420, 180},
		{map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeySoloTier: "max"}, 600, 6600},
		{map[string]any{tenant.MetadataKeyPlan: "solo"}, 900, 0},
		{map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(2)}, 0, 0},
	} {
		r := newUsageRig(t, c.meta)
		r.mux = http.NewServeMux()
		NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithClock(func() time.Time { return r.now }).
			WithVoice(fakeVoiceIncluded{r.id: c.used}).Register(r.mux)
		out := r.get("/v1/me/usage")
		tn, _ := r.tenants.Get(context.Background(), r.id)
		_, to := tenant.Period(tn, r.now)
		if out["voice_included_left"] == nil || num(out["voice_included_left"]) != c.want || out["voice_period_ends"] != to.UTC().Format(time.RFC3339) {
			t.Errorf("%v with %d used: left %v, ends %v (want %d, %v)", c.meta, c.used, out["voice_included_left"], out["voice_period_ends"], c.want, to)
		}
	}
}

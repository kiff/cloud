package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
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

// A Company account's voice calls go past its pooled credits, up to the
// spend limit, only once its billing admin turns that on, signed from a
// phone; turning it off is one tap. The usage read shows it, with who
// changed it last and when.
func TestCompanyVoiceIntoTheSpendLimit(t *testing.T) {
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "team"})
	voice := func() map[string]any {
		v, _ := r.get("/v1/me/usage")["voice_into_limit"].(map[string]any)
		return v
	}
	if got := voice(); got == nil || got["on"] != false || got["by"] != nil || got["at"] != nil {
		t.Fatalf("never set: %v", got)
	}
	policed := auth.DefaultRoutePolicy().Wrap(r.mux)
	p := newPhoneRig(t)
	phone := p.on(r.admin())
	on := `{"into_limit": true}`
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, nil); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "signature_required") {
		t.Fatalf("on, unsigned: %d %s", rr.Code, rr.Body.String())
	}
	if got := voice(); got["on"] != false {
		t.Fatalf("an unsigned try turned it on: %v", got)
	}
	sig := map[string]string{auth.DeviceSignatureHeader: p.signedRequest(r.id, http.MethodPut, "/v1/me/usage/voice", on, time.Now())}
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, sig); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"on":true`) {
		t.Fatalf("on, signed: %d %s", rr.Code, rr.Body.String())
	}
	if got := voice(); got["on"] != true || got["by"] != "alice" || got["at"] != "2026-10-22T12:00:00Z" {
		t.Fatalf("after on: %v", got)
	}
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, sig); rr.Code != http.StatusConflict {
		t.Fatalf("a replay: %d %s", rr.Code, rr.Body.String())
	}
	// Off: one tap from the phone, no signature.
	r.now = r.now.Add(time.Hour)
	if rr := serve(policed, phone, http.MethodDelete, "/v1/me/usage/voice", "", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"on":false`) {
		t.Fatalf("off: %d %s", rr.Code, rr.Body.String())
	}
	if got := voice(); got["on"] != false || got["at"] != "2026-10-22T13:00:00Z" {
		t.Fatalf("after off: %v", got)
	}
	// Someone who reads the usage but doesn't manage billing sees whether
	// it's on and since when, not who changed it.
	editor := auth.Identity{Subject: "luis", Tenant: r.id, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	if rr := serve(r.mux, editor, http.MethodGet, "/v1/me/usage", "", nil); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"by"`) || !strings.Contains(rr.Body.String(), `"voice_into_limit":{"on":false,"at":`) {
		t.Fatalf("an editor's read: %d %s", rr.Code, rr.Body.String())
	}
}

// Only {"into_limit": true} turns it on; only billing changes it, never an
// agent's key; and only a Company plan has it: Solo and an agreement are
// refused, and nothing is stored for a later plan change to wake.
func TestCompanyVoiceIntoTheSpendLimitRefusals(t *testing.T) {
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "team"})
	for _, body := range []string{``, `{}`, `{"into_limit": false}`, `{"into_limit": "true"}`, `{"into_limit": true, "by": "mallory"}`} {
		if rr := serve(r.mux, r.admin(), http.MethodPut, "/v1/me/usage/voice", body, nil); rr.Code != http.StatusBadRequest {
			t.Errorf("body %q: %d %s", body, rr.Code, rr.Body.String())
		}
	}
	editor := auth.Identity{Subject: "luis", Tenant: r.id, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	agent := auth.Identity{Subject: "alice", Tenant: r.id, AgentID: "agt_1"}
	for name, id := range map[string]auth.Identity{"an editor": editor, "an agent's key": agent} {
		for _, m := range []string{http.MethodPut, http.MethodDelete} {
			if rr := serve(r.mux, id, m, "/v1/me/usage/voice", `{"into_limit": true}`, nil); rr.Code != http.StatusForbidden {
				t.Errorf("%s, %s: %d %s", name, m, rr.Code, rr.Body.String())
			}
		}
	}
	if s := r.setting(); s.On {
		t.Fatalf("refusals turned it on: %+v", s)
	}
	for _, plan := range []string{"solo", "company", ""} {
		o := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: plan})
		if rr := serve(o.mux, o.admin(), http.MethodPut, "/v1/me/usage/voice", `{"into_limit": true}`, nil); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "no_spend_limit") {
			t.Errorf("plan %q: %d %s", plan, rr.Code, rr.Body.String())
		}
		if _, set := o.tenant().Metadata[tenant.MetadataKeyVoiceIntoLimit]; set {
			t.Errorf("plan %q: stored a setting", plan)
		}
		if _, shown := o.get("/v1/me/usage")["voice_into_limit"]; shown {
			t.Errorf("plan %q: the usage shows the setting", plan)
		}
	}
}

func (r *usageRig) tenant() tenant.Tenant {
	r.t.Helper()
	t, err := r.tenants.Get(context.Background(), r.id)
	if err != nil {
		r.t.Fatal(err)
	}
	return t
}

func (r *usageRig) setting() tenant.VoiceIntoLimit { return tenant.VoiceIntoLimitOf(r.tenant()) }

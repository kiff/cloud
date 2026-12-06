package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

func (r *creditsRig) changes(who auth.Identity) (int, []map[string]any) {
	r.t.Helper()
	rr := serve(r.mux, who, http.MethodGet, "/v1/me/billing/changes", "", nil)
	var out struct {
		Changes []map[string]any `json:"changes"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out.Changes
}

// A raise of the spend limit is recorded with it: who (a subject, never an address), on which device, from the
// effective limit (a stored none reads as the first step) to the new one, in which period, and what that period had
// already spent past the included credits. A raise refused leaves no record. The account's billing admins read the
// record, newest first; a member can't.
func TestARaiseOfTheSpendLimitIsRecorded(t *testing.T) {
	r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(2)})
	r.ledger.totals = meter.RunTotals{Credits: 900_000}
	step := int64(meter.SpendLimitStepCents)
	before := r.balance(r.admin(), "/v1/me/usage/credits")
	if before.BeyondCents <= 0 {
		t.Fatalf("the rig spends nothing past the included credits: %+v", before)
	}
	if code, list := r.changes(r.admin()); code != http.StatusOK || len(list) != 0 {
		t.Fatalf("before any change: %d %v", code, list)
	}
	phone := r.admin()
	phone.DeviceName = "Alice's Pixel"
	body := func(from int64) string { return `{"raise": true, "from_cents": ` + strconv.FormatInt(from, 10) + `}` }
	if rr := serve(r.mux, phone, http.MethodPut, "/v1/me/usage/limit", body(step), nil); rr.Code != http.StatusOK {
		t.Fatalf("a raise: %d %s", rr.Code, rr.Body.String())
	}
	// A stale raise and a member's are refused, and leave no record.
	if rr := serve(r.mux, phone, http.MethodPut, "/v1/me/usage/limit", body(step), nil); rr.Code != http.StatusConflict {
		t.Fatalf("a stale raise: %d %s", rr.Code, rr.Body.String())
	}
	if rr := serve(r.mux, r.member(), http.MethodPut, "/v1/me/usage/limit", body(2*step), nil); rr.Code != http.StatusForbidden {
		t.Fatalf("a member's raise: %d %s", rr.Code, rr.Body.String())
	}
	r.now = r.now.Add(time.Hour)
	if rr := serve(r.mux, r.admin(), http.MethodPut, "/v1/me/usage/limit", body(2*step), nil); rr.Code != http.StatusOK {
		t.Fatalf("a raise from the web: %d %s", rr.Code, rr.Body.String())
	}
	code, list := r.changes(r.admin())
	if code != http.StatusOK || len(list) != 2 {
		t.Fatalf("the record: %d %v", code, list)
	}
	tn, _ := r.tenants.Get(context.Background(), r.id)
	start, _ := tenant.Period(tn, r.now)
	first, second := list[1], list[0]
	if first["kind"] != tenant.BillingChangeSpendLimit || num(first["from_cents"]) != int(step) || num(first["to_cents"]) != int(2*step) ||
		first["by"] != "alice" || first["via"] != "Alice's Pixel" || first["at"] != "2026-11-07T12:00:00Z" ||
		first["period_start"] != start.UTC().Format(time.RFC3339) || num(first["beyond_cents"]) != int(before.BeyondCents) ||
		!strings.HasPrefix(first["id"].(string), "bch_") || first["from_on"] != nil {
		t.Fatalf("the first raise's record: %v", first)
	}
	if num(second["from_cents"]) != int(2*step) || num(second["to_cents"]) != int(3*step) || second["via"] != nil || second["at"] != "2026-11-07T13:00:00Z" {
		t.Fatalf("the second, from the web, newest first: %v", second)
	}
	for _, c := range list {
		for k, v := range c {
			if s, ok := v.(string); ok && strings.Contains(s, "@") {
				t.Errorf("an address in the record's %s: %q", k, s)
			}
		}
	}
	// Billing's only: the handler refuses a member, and so does the route's rule.
	if code, _ := r.changes(r.member()); code != http.StatusForbidden {
		t.Fatalf("a member's read: %d", code)
	}
	if rr := serve(auth.DefaultRoutePolicy().Wrap(r.mux), r.member(), http.MethodGet, "/v1/me/billing/changes", "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("a member's read through the policy: %d %s", rr.Code, rr.Body.String())
	}
	if rr := serve(r.mux, r.taf("agt-refunds"), http.MethodGet, "/v1/me/billing/changes", "", nil); rr.Code != http.StatusForbidden {
		t.Fatalf("an agent's key: %d %s", rr.Code, rr.Body.String())
	}
}

// Turning Company's voice calls past the credits on, signed on a phone, is recorded with the phone's name and the
// period's spend past the included credits; turning it off is recorded too. A refusal records nothing, and so does
// turning it to what it already is.
func TestTheVoiceSettingIsRecorded(t *testing.T) {
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "team"})
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithClock(func() time.Time { return r.now }).
		WithBalance(func(context.Context, tenant.Tenant) (meter.Balance, time.Time, error) {
			return meter.Balance{BeyondCents: 4200}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), nil
		}).Register(r.mux)
	policed := auth.DefaultRoutePolicy().Wrap(r.mux)
	p := newPhoneRig(t)
	phone := p.on(r.admin())
	phone.DeviceName = "Alice's iPhone"
	on := `{"into_limit": true}`
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("on, unsigned: %d %s", rr.Code, rr.Body.String())
	}
	if cs, _ := r.tenants.BillingChanges(context.Background(), r.id, 0); len(cs) != 0 {
		t.Fatalf("a refusal recorded: %+v", cs)
	}
	sig := map[string]string{auth.DeviceSignatureHeader: p.signedRequest(r.id, http.MethodPut, "/v1/me/usage/voice", on, time.Now())}
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, sig); rr.Code != http.StatusOK {
		t.Fatalf("on, signed: %d %s", rr.Code, rr.Body.String())
	}
	// On again, signed afresh: it's on already, so nothing changes and nothing is recorded.
	r.now = r.now.Add(30 * time.Minute)
	again := map[string]string{auth.DeviceSignatureHeader: p.signedRequest(r.id, http.MethodPut, "/v1/me/usage/voice", on, time.Now().Add(time.Second))}
	if rr := serve(policed, phone, http.MethodPut, "/v1/me/usage/voice", on, again); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"on":true,"by":"alice","at":"2026-10-22T12:00:00Z"`) {
		t.Fatalf("on when on: %d %s", rr.Code, rr.Body.String())
	}
	if cs, _ := r.tenants.BillingChanges(context.Background(), r.id, 0); len(cs) != 1 {
		t.Fatalf("on when on recorded: %+v", cs)
	}
	r.now = r.now.Add(30 * time.Minute)
	if rr := serve(policed, phone, http.MethodDelete, "/v1/me/usage/voice", "", nil); rr.Code != http.StatusOK {
		t.Fatalf("off: %d %s", rr.Code, rr.Body.String())
	}
	if rr := serve(policed, phone, http.MethodDelete, "/v1/me/usage/voice", "", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"on":false`) {
		t.Fatalf("off when off: %d %s", rr.Code, rr.Body.String())
	}
	cs, err := r.tenants.BillingChanges(context.Background(), r.id, 0)
	if err != nil || len(cs) != 2 {
		t.Fatalf("the records: %+v %v", cs, err)
	}
	off, turnedOn := cs[0], cs[1]
	if turnedOn.Kind != tenant.BillingChangeVoiceIntoLimit || turnedOn.From != 0 || turnedOn.To != 1 || turnedOn.By != "alice" || turnedOn.Via != "Alice's iPhone" ||
		turnedOn.BeyondCents != 4200 || !turnedOn.PeriodStart.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("on's record: %+v", turnedOn)
	}
	if off.From != 1 || off.To != 0 || !off.At.Equal(r.now) {
		t.Fatalf("off's record: %+v", off)
	}
	v := viewOfBillingChange(off)
	if v.FromOn == nil || !*v.FromOn || v.ToOn == nil || *v.ToOn || v.FromCents != nil {
		t.Fatalf("off as read: %+v", v)
	}
}

// staleRead answers the account read a request starts with from before a
// turn committed, as a request racing that turn would see it.
type staleRead struct {
	tenant.Store
	then tenant.Tenant
}

func (s staleRead) Get(ctx context.Context, id string) (tenant.Tenant, error) {
	if id == s.then.ID {
		return s.then, nil
	}
	return s.Store.Get(ctx, id)
}

// An off whose account read was taken before an on committed still turns it
// off, and records it from on: whether it changes is decided under the
// write's own lock, not from the read the request started with.
func TestAnOffRacingAnOnStillTurnsItOff(t *testing.T) {
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "team"})
	ctx := context.Background()
	before, err := r.tenants.Get(ctx, r.id)
	if err != nil || tenant.VoiceIntoLimitOf(before).On {
		t.Fatalf("the account before: %+v %v", before, err)
	}
	on := tenant.BillingChange{At: r.now, By: "bob", PeriodStart: r.now}
	if changed, err := r.tenants.TurnVoiceIntoLimit(ctx, r.id, true, on); err != nil || !changed {
		t.Fatalf("the racing on: %v %v", changed, err)
	}
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(staleRead{Store: r.tenants, then: before}, r.meter, slog.Default()).WithClock(func() time.Time { return r.now }).
		WithBalance(func(context.Context, tenant.Tenant) (meter.Balance, time.Time, error) {
			return meter.Balance{}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), nil
		}).Register(r.mux)
	if rr := serve(r.mux, r.admin(), http.MethodDelete, "/v1/me/usage/voice", "", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"on":false`) {
		t.Fatalf("off: %d %s", rr.Code, rr.Body.String())
	}
	if got, _ := r.tenants.Get(ctx, r.id); tenant.VoiceIntoLimitOf(got).On {
		t.Fatal("off was answered but the voice setting is still on")
	}
	cs, err := r.tenants.BillingChanges(ctx, r.id, 0)
	if err != nil || len(cs) != 2 || cs[0].By != "alice" || cs[0].From != 1 || cs[0].To != 0 {
		t.Fatalf("the records: %+v %v", cs, err)
	}
}

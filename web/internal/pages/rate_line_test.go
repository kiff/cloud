package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// Plan & usage says the account's rate as /v1/me sends it, its date the
// last day it applies; nothing when there's none or it's not one KIFF knows.
func TestSettingsSaysTheAccountsRate(t *testing.T) {
	t.Parallel()
	view := func(r *apiclient.MeRate) DashboardView {
		return DashboardView{SettingsTab: "workspace", Me: &apiclient.Me{Subject: "alice", TenantID: "ten-test", TenantSlug: "alice", Plan: "solo", CanonicalPlan: "solo", Rate: r}}
	}
	for _, c := range []struct {
		rate *apiclient.MeRate
		want string
	}{
		{&apiclient.MeRate{Percent: 20, Covers: "both", Until: "2027-05-31"}, "20% off your plan and task packs, until 31 May 2027."},
		{&apiclient.MeRate{Percent: 5, Covers: "plan", Until: "2027-01-03"}, "5% off your plan, until 3 January 2027."},
		{&apiclient.MeRate{Percent: 50, Covers: "packs", Until: "2026-12-31"}, "50% off task packs, until 31 December 2026."},
		{nil, ""},
		{&apiclient.MeRate{Percent: 20, Covers: "seats", Until: "2027-05-31"}, ""},
		{&apiclient.MeRate{Percent: 20, Covers: "plan", Until: "soon"}, ""},
		{&apiclient.MeRate{Percent: 0, Covers: "plan", Until: "2027-05-31"}, ""},
	} {
		if got := rateLine(view(c.rate)); got != c.want {
			t.Errorf("%+v: %q, want %q", c.rate, got, c.want)
		}
	}
	var buf bytes.Buffer
	if err := DashboardSettings(view(&apiclient.MeRate{Percent: 20, Covers: "both", Until: "2027-05-31"})).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<p class="dash-note st-rate">20% off your plan and task packs, until 31 May 2027.</p>`) {
		t.Fatal("Settings doesn't say the rate")
	}
	buf.Reset()
	if err := DashboardSettings(view(nil)).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "st-rate") {
		t.Fatal("Settings says a rate the account doesn't have")
	}
}

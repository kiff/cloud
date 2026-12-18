package pages

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/kiff/cloud/web/internal/apiclient"
)

// The dashboard's own words for a Card's terms, gone since the terms are
// KIFF's lines (2.7): none of them may come back where KIFF served none.
var oldTermWords = []string{"Refused outside limits", "Held for an authorized approver", " a day", " a call", "Stop", "Ask ·"}

func rendered(t *testing.T, c templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A Card's route reads beside its name as its tag and KIFF's lines: what
// the owner signed, in KIFF's words, never worded again by the dashboard.
func TestCardRouteBadgeReadsKIFFsLines(t *testing.T) {
	lines := []string{"Refund a payment: up to €50 a call · then asks you", "5 calls a day · then asks you"}
	for _, c := range []struct {
		m   apiclient.Mandate
		tag string
	}{
		{apiclient.Mandate{OnExceed: "refuse", Lines: lines}, "STOP"},
		{apiclient.Mandate{OnExceed: "owner", HoldExpirySeconds: 3600, Lines: lines}, "ASK"},
	} {
		got := rendered(t, cardRouteBadge(c.m))
		if !strings.Contains(got, ">"+c.tag+"<") || !strings.Contains(got, "Refund a payment: up to €50 a call · then asks you · 5 calls a day · then asks you") {
			t.Errorf("%+v: badge %q, want %s and KIFF's lines", c.m, got, c.tag)
		}
	}
}

// A Card KIFF served no lines for (an old row, or a language KIFF lacks)
// draws nothing in place of its terms: never the dashboard's old English.
func TestACardWithNoServedLinesDrawsNoTermWords(t *testing.T) {
	for _, m := range []apiclient.Mandate{
		{ID: "m_1", OnExceed: "refuse", Grants: []apiclient.MandateGrant{{Action: "refund_payment", PerActionMax: []apiclient.MandatePerAction{{Quantity: "sum(amount_cents)", Max: 5000}}}},
			Aggregates: []apiclient.MandateAggregate{{Quantity: "count", Limit: 5, Window: "calendar_day"}}},
		{ID: "m_2", OnExceed: "owner", HoldExpirySeconds: 600, Grants: []apiclient.MandateGrant{{Action: "refund_payment"}}},
	} {
		b := CardBalance{Limits: []apiclient.MandateLimit{{Quantity: "count", Limit: 5, Window: "calendar_day", Status: "ok", Remaining: 5}}}
		face := rendered(t, kCard(m, ""))
		badge := rendered(t, cardRouteBadge(m))
		var rows []string
		for _, g := range cardSettingsGroups(CardDetailView{Card: &m, Balance: b}) {
			if g.Title != "Limits" {
				continue
			}
			for _, r := range g.Rows {
				rows = append(rows, r.Label+" "+r.Value)
			}
		}
		for _, w := range oldTermWords {
			for name, s := range map[string]string{"face": face, "badge": badge, "settings": strings.Join(rows, " | ")} {
				if strings.Contains(s, w) {
					t.Errorf("%s: %s draws %q with no lines served: %q", m.ID, name, w, s)
				}
			}
		}
	}
}

// The Settings tab's Limits are KIFF's lines, one row each, then the links
// that change them.
func TestTheSettingsTabsLimitsAreKIFFsLines(t *testing.T) {
	m := apiclient.Mandate{ID: "m_1", OnExceed: "owner", Lines: []string{"Refund a payment: up to €50 a call · then asks you", "5 calls a day · then asks you"}}
	var vals []string
	for _, g := range cardSettingsGroups(CardDetailView{Card: &m}) {
		if g.Title == "Limits" {
			for _, r := range g.Rows {
				vals = append(vals, r.Value)
			}
		}
	}
	if len(vals) < 2 || vals[0] != m.Lines[0] || vals[1] != m.Lines[1] {
		t.Fatalf("Limits = %q, want KIFF's lines first", vals)
	}
}

// How long a held call waits is KIFF's line now, off its default (cardwords):
// the Settings tab shows it among KIFF's lines and has no row of its own.
func TestTheSettingsTabSaysTheWaitOnlyInKIFFsLines(t *testing.T) {
	wait := "A call that asks you is refused if you don't answer within 1 hour"
	m := apiclient.Mandate{ID: "m", OnExceed: "owner", HoldExpirySeconds: 3600, Lines: []string{"5 calls a day, then asks you", wait}}
	var rows []string
	for _, g := range cardSettingsGroups(CardDetailView{Card: &m}) {
		for _, r := range g.Rows {
			rows = append(rows, r.Label+"|"+r.Value)
			if strings.Contains(r.Label, "wait") || strings.Contains(r.Value, "hour") && r.Value != wait {
				t.Errorf("a row of the dashboard's own says the wait: %q %q", r.Label, r.Value)
			}
		}
	}
	if !slices.Contains(rows, "|"+wait) {
		t.Errorf("KIFF's wait line isn't among the Settings rows: %q", rows)
	}
}

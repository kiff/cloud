package gateway

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// The gateway passes on a step from contract's list, on not_ordered only, and
// drops anything else whole: logged as ":x", never as it came.
func TestPulledEndedKeepsAStepOnTheListOnly(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	for _, p := range []kiffapi.PurchasePulled{{Outcome: "not_ordered", Ended: "checkout_changed"}, {Outcome: "not_ordered", Ended: "card_unread"}} {
		if got := pulledEnded(context.Background(), log, p); got != p.Ended {
			t.Errorf("%+v: got %q", p, got)
		}
	}
	page := "The card 4242 4242 4242 4242 was declined\nby the bank"
	for _, p := range []kiffapi.PurchasePulled{
		{Outcome: "not_ordered"},
		{Outcome: "not_ordered", Ended: page},
		{Outcome: "not_ordered", Ended: strings.Repeat("x", 10<<10)},
		{Outcome: "not_ordered", Ended: "checkout_changed\n"},
		{Outcome: "not_ordered", Ended: "<b>refused</b>"},
		// A step on any other outcome says nothing about it.
		{Outcome: "ordered", Ended: "checkout_changed"},
		{Outcome: "unknown", Ended: "fill"},
		{Outcome: "issuer_check", Ended: "fill"},
	} {
		if got := pulledEnded(context.Background(), log, p); got != "" {
			t.Errorf("%.40q on %s: got %q", p.Ended, p.Outcome, got)
		}
	}
	if s := out.String(); strings.Contains(s, "4242") || strings.Contains(s, "refused") || strings.Contains(s, "xxxx") || !strings.Contains(s, "ended=:x") {
		t.Errorf("a dropped value is logged as :x only: %s", s)
	}
}

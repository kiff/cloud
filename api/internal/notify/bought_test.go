package notify

import (
	"context"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// The email says what was bought, where, that nobody was asked, and how to be asked from now on; a value with a placeholder
// in it fills nothing; on test money it says that nobody was charged, and otherwise it doesn't.
func TestBoughtEmailSaysWhatAndHowToStop(t *testing.T) {
	n, got := restoreResend(t)
	b := Bought{Key: "t1/pc_1", Agent: "Paper {amount}", Amount: "€24.90", Shop: "shop.example", Test: true, StopURL: "https://app.example/cards/c/buying", Lang: words.EN}
	if err := n.BoughtByCard(context.Background(), "owner@example.com", b); err != nil {
		t.Fatal(err)
	}
	if got.Subject != "Bought without asking: €24.90 at shop.example" || len(got.To) != 1 || got.To[0] != "owner@example.com" {
		t.Errorf("%q to %v", got.Subject, got.To)
	}
	for part, s := range map[string]string{"text": got.Text, "html": got.HTML} {
		for _, want := range []string{"Paper {amount} paid €24.90 at shop.example without asking you", "test money", "ask you before every purchase", b.StopURL, "sign its Card again"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s lacks %q", part, want)
			}
		}
	}
	b.Test = false
	if err := n.BoughtByCard(context.Background(), "owner@example.com", b); err != nil || strings.Contains(got.Text, "test money") {
		t.Errorf("real money called a test: %v %s", err, got.Text)
	}
}

// The mail of a charge after a purchase's end says who took how much, that the taf asks since, and what its reader may do.
func TestALateChargesMailSaysWhatWasTaken(t *testing.T) {
	n, got := restoreResend(t)
	c := Charged{Key: "t1/ev_1", Amount: "€12.00", Shop: "Test Pens", Lang: words.EN}
	if err := n.ChargedLate(context.Background(), "owner@example.com", c); err != nil {
		t.Fatal(err)
	}
	if got.Subject != "Test Pens charged €12.00 after a purchase was over" {
		t.Errorf("subject %q", got.Subject)
	}
	for part, s := range map[string]string{"text": got.Text, "html": got.HTML} {
		for _, want := range []string{"Test Pens charged €12.00", "This taf asks you before every purchase", "ask Test Pens for the money back", "Open tafs"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s lacks %q", part, want)
			}
		}
		if strings.Contains(s, "test money") {
			t.Errorf("%s calls real money a test", part)
		}
	}
	c.NoPurchase, c.Shop, c.Test = true, "", true
	if err := n.ChargedLate(context.Background(), "owner@example.com", c); err != nil || !strings.HasPrefix(got.Subject, "A shop charged €12.00") ||
		!strings.Contains(got.Text, "Every taf asks you") || !strings.Contains(got.Text, "test money") {
		t.Errorf("one tied to no purchase: %v %q %s", err, got.Subject, got.Text)
	}
}

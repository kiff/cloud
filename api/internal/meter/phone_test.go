package meter_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/meter"
)


// Invariant: a phone line is claimed only once its month's credits ({L}) are held from the balance: none or too few, nothing is held, and the shortfall is said.
// Category: money
// Attack: claim a line on a balance that can't pay its month, with the Card signed and the person's yes
// Refused: zero credits and one credit short each refused with phone_credits and the shortfall; no plan refused with no_plan; an exact balance holds {L}
func TestAPhoneLineIsHeldOnlyOnCreditsThatPayItsMonth(t *testing.T) {
	const line = 2000
	for _, c := range []struct {
		name  string
		kind  meter.BalanceKind
		left  *int64
		why   string
		short int64
	}{
		{"zero credits", meter.BalanceSolo, ptr(0), meter.WhyPhoneCredits, 2000},
		{"one credit short", meter.BalanceSolo, ptr(1999), meter.WhyPhoneCredits, 1},
		{"no plan", meter.BalanceNone, nil, meter.WhyNoPlan, 0},
		{"exact", meter.BalanceSolo, ptr(2000), "", 0},
		{"unbounded", meter.BalanceCompany, nil, "", 0},
	} {
		got := meter.CapPhone(c.kind, line, c.left)
		if got.Why != c.why || got.Short != c.short {
			t.Errorf("%s: %+v, want why %q short %d", c.name, got, c.why, c.short)
		}
		if c.why == "" && got.HeldCredits != line {
			t.Errorf("%s: held %d, want %d", c.name, got.HeldCredits, line)
		}
	}
	if got := meter.CapPhone(meter.BalanceSolo, 0, ptr(5000)); got.Why == "" {
		t.Errorf("a line of no credits is held: %+v", got)
	}
}

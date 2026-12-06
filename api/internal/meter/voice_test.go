package meter_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

func credits(n int64) *int64 { return &n }

// A call's paid seconds use 20 credits a minute, rounded up once per call:
// 61 seconds are 21 credits, and a second is one.
func TestAVoiceCallsCreditsAreRoundedUpOnce(t *testing.T) {
	for _, c := range []struct{ s, want int64 }{{0, 0}, {-3, 0}, {1, 1}, {3, 1}, {4, 2}, {60, 20}, {61, 21}, {600, 200}} {
		if got := meter.VoiceCredits(c.s); got != c.want {
			t.Errorf("VoiceCredits(%d) = %d, want %d", c.s, got, c.want)
		}
	}
}

// Each Solo tier includes its minutes a period; nothing else includes any.
func TestTheIncludedVoiceMinutes(t *testing.T) {
	for _, c := range []struct {
		kind meter.BalanceKind
		tier tenant.SoloTier
		want int64
	}{
		{meter.BalanceSolo, "", 600}, {meter.BalanceSolo, tenant.TierPlus, 1800}, {meter.BalanceSolo, tenant.TierMax, 7200},
		{meter.BalanceCompany, "", 0}, {meter.BalanceUnbounded, "", 0}, {meter.BalanceNone, "", 0},
	} {
		if got := meter.VoiceIncludedSeconds(c.kind, c.tier); got != c.want {
			t.Errorf("%s %q: %d included seconds, want %d", c.kind, c.tier, got, c.want)
		}
	}
}

// A call's cap takes the included seconds left first, then what the credits
// pay for, up to ten minutes and what tafs asks; one that couldn't last a
// minute doesn't start. 20 credits with nothing included is a minute's call,
// 19 is a refusal.
func TestAVoiceCallsCap(t *testing.T) {
	for _, c := range []struct {
		name string
		in   meter.VoiceCapIn
		want meter.VoiceCap
	}{
		{"Solo, its minutes untouched", meter.VoiceCapIn{Kind: meter.BalanceSolo, CreditsLeft: credits(0)},
			meter.VoiceCap{MaxSeconds: 600, IncludedSeconds: 600, IncludedLeft: 600}},
		{"a minute included left, credits for the rest", meter.VoiceCapIn{Kind: meter.BalanceSolo, IncludedUsed: 540, CreditsLeft: credits(1000)},
			meter.VoiceCap{MaxSeconds: 600, IncludedSeconds: 60, HeldCredits: 180, IncludedLeft: 60}},
		{"four minutes included and no credits: a four-minute call", meter.VoiceCapIn{Kind: meter.BalanceSolo, IncludedUsed: 360, CreditsLeft: credits(0)},
			meter.VoiceCap{MaxSeconds: 240, IncludedSeconds: 240, IncludedLeft: 240}},
		{"20 credits and nothing included: a minute", meter.VoiceCapIn{Kind: meter.BalanceSolo, IncludedUsed: 600, CreditsLeft: credits(20)},
			meter.VoiceCap{MaxSeconds: 60, HeldCredits: 20}},
		{"19 credits and nothing included: refused", meter.VoiceCapIn{Kind: meter.BalanceSolo, IncludedUsed: 600, CreditsLeft: credits(19)},
			meter.VoiceCap{Why: meter.WhyVoiceCredits}},
		{"Company: credits from the first second", meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: credits(5000)},
			meter.VoiceCap{MaxSeconds: 600, HeldCredits: 200}},
		{"Company with 100 credits: five minutes", meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: credits(100)},
			meter.VoiceCap{MaxSeconds: 300, HeldCredits: 100}},
		{"tafs asks 30 s (the day's last): 30 s", meter.VoiceCapIn{Kind: meter.BalanceSolo, Want: 30, CreditsLeft: credits(0)},
			meter.VoiceCap{MaxSeconds: 30, IncludedSeconds: 30, IncludedLeft: 600}},
		{"asking past ten minutes: ten", meter.VoiceCapIn{Kind: meter.BalanceUnbounded, Want: 5000},
			meter.VoiceCap{MaxSeconds: 600, HeldCredits: 200}},
		{"no plan", meter.VoiceCapIn{Kind: meter.BalanceNone}, meter.VoiceCap{Why: meter.WhyVoiceNoPlan}},
	} {
		if got := meter.CapVoice(c.in); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// Whatever the credits, the paid part of a full call never costs more
	// than they are.
	for n := int64(0); n <= 250; n++ {
		c := meter.CapVoice(meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: credits(n)})
		if c.HeldCredits > n || meter.VoiceCredits(c.MaxSeconds) > n {
			t.Fatalf("%d credits: %+v", n, c)
		}
	}
}

// A count stands within the cap and the wall clock since the call opened;
// a hold the sweep settles counts its last check plus 15 s, 30 s with no
// check, 0 if its call never opened, and never past the clock or the cap.
func TestAVoiceHoldsCounts(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	opened := t0
	h := meter.VoiceHold{MaxSeconds: 600, Opened: &opened}
	if got := h.Counted(900, t0.Add(20*time.Minute)); got != 600 {
		t.Errorf("past the cap: %d", got)
	}
	if got := h.Counted(300, t0.Add(100*time.Second)); got != 105 {
		t.Errorf("past the clock: %d, want 105 (100 s and the grace)", got)
	}
	if got := h.Counted(-4, t0.Add(time.Minute)); got != 0 {
		t.Errorf("a negative count: %d", got)
	}
	if got := (meter.VoiceHold{MaxSeconds: 600}).Counted(120, t0.Add(time.Hour)); got != 0 {
		t.Errorf("a call never opened counts %d", got)
	}

	if got := (meter.VoiceHold{MaxSeconds: 600}).SweptSeconds(t0.Add(time.Hour)); got != 0 {
		t.Errorf("swept, never opened: %d", got)
	}
	if got := h.SweptSeconds(t0.Add(5 * time.Minute)); got != 30 {
		t.Errorf("swept, opened, no check: %d, want 30", got)
	}
	if got := h.SweptSeconds(t0.Add(12 * time.Second)); got != 12 {
		t.Errorf("swept 12 s after it opened, no check: %d", got)
	}
	last := t0.Add(200 * time.Second)
	checked := meter.VoiceHold{MaxSeconds: 600, Opened: &opened, LastSeconds: 200, LastCheck: &last}
	if got := checked.SweptSeconds(t0.Add(10 * time.Minute)); got != 215 {
		t.Errorf("swept after a check at 200: %d, want 215", got)
	}
	died := t0.Add(2 * time.Second)
	early := meter.VoiceHold{MaxSeconds: 600, Opened: &opened, LastSeconds: 2, LastCheck: &died}
	if got := early.SweptSeconds(t0.Add(3 * time.Second)); got != 3 {
		t.Errorf("a relay that died at 2 s, swept at 3 s: %d, want 3", got)
	}
	nearCap := meter.VoiceHold{MaxSeconds: 600, Opened: &opened, LastSeconds: 595, LastCheck: &last}
	if got := nearCap.SweptSeconds(t0.Add(time.Hour)); got != 600 {
		t.Errorf("swept near the cap: %d", got)
	}
}

// A settled call's seconds take the included ones first; the rest are paid,
// rounded up once, never past the credits held.
func TestAVoiceCallsUse(t *testing.T) {
	h := meter.VoiceHold{MaxSeconds: 600, IncludedSeconds: 60, HeldCredits: 180}
	for _, c := range []struct {
		s    int64
		want meter.VoiceUse
	}{
		{0, meter.VoiceUse{}},
		{45, meter.VoiceUse{Seconds: 45, Included: 45}},
		{121, meter.VoiceUse{Seconds: 121, Included: 60, Paid: 61, Credits: 21}},
		{600, meter.VoiceUse{Seconds: 600, Included: 60, Paid: 540, Credits: 180}},
	} {
		if got := h.UseOf(c.s); got != c.want {
			t.Errorf("%d s: %+v, want %+v", c.s, got, c.want)
		}
	}
}

// A hold's key is its prefix and 32 random bytes; anything else, a
// session's token included, hashes to nothing.
func TestAVoiceHoldsKey(t *testing.T) {
	key, hash, err := meter.NewVoiceKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != 32 || string(meter.VoiceKeyHash(key)) != string(hash) {
		t.Fatalf("key %q hashes to %x, kept %x", key, meter.VoiceKeyHash(key), hash)
	}
	other, _, _ := meter.NewVoiceKey()
	if other == key {
		t.Fatal("two keys are the same")
	}
	for _, bad := range []string{"", "kvh_", "kvh_short", key[4:], "kiff_dev_" + key[4:], key + "x"} {
		if meter.VoiceKeyHash(bad) != nil {
			t.Errorf("%q hashes to a key", bad)
		}
	}
}

// A Company call's credits: the pooled ones left while the setting is off;
// with it on, also those before the spend limit (the default where none is
// set), less what runs used and open calls hold. Nothing below 0, so runs
// past the limit, or a limit lowered under what's used, refuse the call.
// Solo never reads the setting.
func TestAVoiceCallsCreditsPastThePooledOnes(t *testing.T) {
	company := func(seats int, used, held, limitCents int64) meter.Balance {
		return meter.ComputeBalance(meter.BalanceIn{Kind: meter.BalanceCompany, Seats: seats, Used: used, Held: held, LimitCents: limitCents})
	}
	for _, c := range []struct {
		name       string
		b          meter.Balance
		into, want int64
	}{
		{"off, the pooled credits", company(2, 400, 0, 0), 0, 600},
		{"on, the pooled ones and the default limit's", company(2, 400, 0, 0), 1, 600 + 5000},
		{"on, a raised limit", company(1, 500, 0, 10000), 1, 10000},
		{"on, open calls hold some", company(1, 500, 200, 0), 1, 4800},
		{"off, the pooled credits used", company(1, 700, 0, 0), 0, 0},
		{"on, runs went past the limit", company(1, 6000, 0, 0), 1, 0},
		{"on, the limit lowered under what's used and held", company(1, 3000, 900, 2000), 1, 0},
	} {
		got := meter.VoiceCreditsLeft(c.b, c.into == 1)
		if got == nil || *got != c.want {
			t.Errorf("%s: %v, want %d", c.name, got, c.want)
		}
	}
	solo := meter.ComputeBalance(meter.BalanceIn{Kind: meter.BalanceSolo, Used: 100})
	if got := meter.VoiceCreditsLeft(solo, true); got != solo.Left {
		t.Errorf("Solo read the setting: %v, want %v", got, solo.Left)
	}
	if got := meter.VoiceCreditsLeft(meter.ComputeBalance(meter.BalanceIn{Kind: meter.BalanceUnbounded}), true); got != nil {
		t.Errorf("an agreement: %v", *got)
	}
	// What a call does with it: on, past the pooled credits, a full ten
	// minutes; off, refused; on with 19 credits before the limit, refused.
	if c := meter.CapVoice(meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: meter.VoiceCreditsLeft(company(1, 500, 0, 0), true)}); c.MaxSeconds != 600 || c.HeldCredits != 200 {
		t.Errorf("on, past the pooled credits: %+v", c)
	}
	if c := meter.CapVoice(meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: meter.VoiceCreditsLeft(company(1, 500, 0, 0), false)}); c.Why != meter.WhyVoiceCredits {
		t.Errorf("off, the pooled credits used: %+v", c)
	}
	if c := meter.CapVoice(meter.VoiceCapIn{Kind: meter.BalanceCompany, CreditsLeft: meter.VoiceCreditsLeft(company(1, 5481, 0, 0), true)}); c.Why != meter.WhyVoiceCredits {
		t.Errorf("on, 19 credits before the limit: %+v", c)
	}
}

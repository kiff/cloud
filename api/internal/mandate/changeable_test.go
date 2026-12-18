package mandate

import (
	"testing"
	"time"
)

// Changeable is about changes, Active about calls: they differ only on a
// Card that starts later (changeable, not active) and an archived one
// (neither).
func TestChangeableFollowsKIFFsRuleForAChange(t *testing.T) {
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	for _, c := range []struct {
		name string
		m    Mandate
		want bool
	}{
		{"in force", Mandate{}, true},
		{"starts later", Mandate{ValidFrom: future}, true},
		{"revoked", Mandate{RevokedAt: &past}, false},
		{"revoked for later", Mandate{RevokedAt: &future}, true},
		{"archived", Mandate{RevokedAt: &past, ArchivedAt: &past}, false},
		{"ended", Mandate{ValidUntil: past}, false},
		{"ends later", Mandate{ValidUntil: future}, true},
	} {
		if got := c.m.Changeable(now); got != c.want {
			t.Errorf("%s: Changeable = %v, want %v", c.name, got, c.want)
		}
	}
}

package handlers

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a computer asks only the phone that approved its pairing when
// that phone holds its approval key in hardware, is an iOS, iPadOS or Android
// phone, is still there, and is the same person's on the same account; any
// other approver leaves the computer view only (design/add-this-mac.md).
// Category: authority
// Attack: a pairing approved by a software-keyed, removed, another person's or another account's phone makes the computer ask it
// Refused: no approves_through, so the computer reads as view
func TestOnlyTheSamePersonsStandingHardwarePhoneIsAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
	gone := now.Add(-time.Minute)
	phone := auth.ApprovalDevice{Tenant: "acct_1", Subject: "user_1", Name: "Ana's iPhone", Platform: "ios", HasApprovalKey: true, CreatedAt: now}
	pairing := auth.Pairing{Tenant: "acct_1", Subject: "user_1"}
	for name, c := range map[string]struct {
		edit func(*auth.ApprovalDevice)
		want bool
	}{
		"the person's phone":               {func(*auth.ApprovalDevice) {}, true},
		"its key in software":              {func(d *auth.ApprovalDevice) { d.KeyStore = auth.KeyStoreSoftware }, false},
		"removed":                          {func(d *auth.ApprovalDevice) { d.RevokedAt = &gone }, false},
		"another person's":                 {func(d *auth.ApprovalDevice) { d.Subject = "user_2" }, false},
		"the person's, on another account": {func(d *auth.ApprovalDevice) { d.Tenant = "acct_2" }, false},
		"no approval key":                  {func(d *auth.ApprovalDevice) { d.HasApprovalKey = false }, false},
		"a computer":                       {func(d *auth.ApprovalDevice) { d.Platform = "windows" }, false},
	} {
		devices := auth.NewMemoryDeviceStore()
		d := phone
		d.ID = auth.NewDeviceID()
		d.PublicKey = askKey(t)
		c.edit(&d)
		if err := devices.Insert(ctx, d); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		h := NewDeviceAuthHandler(auth.NewMemoryDeveloperSessionStore(), WithDeviceStore(devices))
		p := pairing
		p.ApprovedBy = d.ID
		got, err := h.approvingPhone(httptest.NewRequest("GET", "/", nil), p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if (got == d.ID) != c.want || (!c.want && got != "") {
			t.Errorf("%s: asks through %q", name, got)
		}
	}
}

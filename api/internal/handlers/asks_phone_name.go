package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/words"
)

// askedPhoneName is what a computer says of the phone that an ask went to. A phone names itself, and two of one make give the same
// name: where its person has another by that name, the day it was added stands with it, in the reader's language ("tafs on Android
// phone (added 3 Dec)"), so they can tell whether it's the one in their hand. phones are the person's, as ListActive has them.
func askedPhoneName(r *http.Request, phone auth.ApprovalDevice, phones []auth.ApprovalDevice) string {
	name := strings.TrimSpace(phone.Name)
	if name == "" || phone.CreatedAt.IsZero() {
		return phone.Name
	}
	for _, d := range phones {
		if d.ID == phone.ID || !auth.AskedPlatforms[d.Platform] || !strings.EqualFold(strings.TrimSpace(d.Name), name) {
			continue
		}
		w := words.OfNotice(words.Lang(replyLanguage(r)))
		return w.OldPhoneAdded(name, strings.TrimSpace(w.DayMonth(phone.CreatedAt.Day(), phone.CreatedAt.Month(), "")))
	}
	return phone.Name
}

// phoneName is askedPhoneName of phone, its own name where its person's other phones can't be read.
func (h *AsksHandler) phoneName(r *http.Request, phone auth.ApprovalDevice) string {
	return askedPhoneName(r, phone, h.phonesOf(r.Context(), phone.Tenant, phone.Subject))
}

func (h *AsksHandler) phonesOf(ctx context.Context, tenant, subject string) []auth.ApprovalDevice {
	if tenant == "" || subject == "" {
		return nil
	}
	phones, err := h.devices.ListActive(ctx, tenant, subject)
	if err != nil {
		return nil
	}
	return phones
}

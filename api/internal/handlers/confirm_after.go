package handlers

import (
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/auth"
)

// One fingerprint can be over two requests: the one that puts a taf's new
// version at work, which tafs cloud takes, and the confirm of that version's
// Cards. The Cards are for that version alone, so they're never put in force
// without it: the confirm says after_with, and KIFF takes it only once it has
// checked the other request for tafs cloud (/v1/me/device-signature).
//
// A confirm that doesn't say it stands by itself: the phone sends Coach's
// first Cards before the request they were signed with.

// otherFirst refuses a confirm whose signature's other request wasn't taken,
// or 0. The session, the two requests and their time are the signature's own,
// verified by the route policy.
func (h *MandatesHandler) otherFirst(r *http.Request) (int, map[string]string) {
	with, _ := auth.SignedWithFrom(r.Context())
	if with.Pair == nil {
		return http.StatusForbidden, map[string]string{"error": "signed_together_required",
			"message": "this confirm says it comes after the request it was signed with, and it was signed alone: sign the two together"}
	}
	if h.signedRequests == nil {
		return http.StatusServiceUnavailable, map[string]string{"error": "signature_check_unavailable",
			"message": "KIFF couldn't check the request signed with this one; sign the two again and retry"}
	}
	taken, err := with.Pair.OtherTaken(r.Context(), h.signedRequests, h.now())
	if err != nil {
		h.logger.WarnContext(r.Context(), "agent draft: reading the other request failed", slog.String("err", err.Error()))
		return http.StatusServiceUnavailable, map[string]string{"error": "signature_check_unavailable",
			"message": "KIFF couldn't check the request signed with this one; sign the two again and retry"}
	}
	if !taken {
		return http.StatusConflict, map[string]string{"error": "other_request_first",
			"message": "the request this was signed with wasn't taken, so nothing is confirmed: sign the two again, and send that one first"}
	}
	return 0, nil
}

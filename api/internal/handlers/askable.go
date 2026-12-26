package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Why a held call can't be asked of a phone (askable_reason), as the card
// exceptions serve it. An app draws its Ask your phone button from askable
// alone and says why from these: it keeps no copy of the rule.
const (
	askableNotHeld   = "not_held"            // answered, or not this account's
	askableExpired   = "expired"             // past its time
	askableNotOnce   = "not_approvable_once" // only a change to the Card lets it through
	askableInstall   = "install"             // a held version, and no phone to ask that draws one: answered on the phone, in Needs you
	askablePhoneOnly = "phone_only"          // a purchase or a sealed fill: answered on the phone, over what it drew
	askableUnchecked = "unchecked"           // KIFF couldn't tell whether only the phone answers it
)

// heldAskable is the one rule a computer's approve-once ask is held to: the
// held call is tenant's, still held, not past its time, can be approved once,
// and isn't one only the phone itself answers. A held version of a taf is
// asked like any other, of a phone whose app draws it (drawsVersions): the ask
// names the hold alone, and the phone reads the version and its Card itself. A hold
// KIFF can't check, or has no way to check, isn't askable. The reason is ""
// when it is; err is why a check couldn't be made, for the log.
func heldAskable(ctx context.Context, tenant string, e mandate.Exception, now time.Time, phoneOnly PhoneOnlyHolds, drawsVersions func() bool) (bool, string, error) {
	switch {
	case e.TenantID != tenant || e.Status != mandate.ExceptionHeld:
		return false, askableNotHeld, nil
	case e.Expired(now):
		return false, askableExpired, nil
	case !e.CanApproveOnce():
		return false, askableNotOnce, nil
	case e.Action == installAction && !drawsVersions():
		return false, askableInstall, nil
	case phoneOnly == nil:
		return false, askableUnchecked, nil
	}
	only, err := phoneOnly.PhoneOnly(ctx, tenant, e)
	switch {
	case err != nil:
		return false, askableUnchecked, err
	case only:
		return false, askablePhoneOnly, nil
	}
	return true, "", nil
}

// withAskable adds askable, and askable_reason when it isn't, to a held
// call's view.
func (h *MandatesHandler) withAskable(ctx context.Context, tenant string, ident auth.Identity, v map[string]any, e mandate.Exception, now time.Time) map[string]any {
	ok, why, err := heldAskable(ctx, tenant, e, now, h, func() bool { return h.asksForVersions != nil && h.asksForVersions(ctx, ident) })
	if err != nil {
		h.logger.WarnContext(ctx, "card exceptions: checking a held call failed", slog.String("err", err.Error()))
	}
	v["askable"] = ok
	if !ok {
		v["askable_reason"] = why
	}
	return v
}

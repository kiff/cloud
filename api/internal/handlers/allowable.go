package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Why a held call offers no "Allow this from now on" (allowable_reason), as
// the card exceptions serve it. An app draws its Allow button from allowable
// alone and says why from these: it keeps no copy of the rule.
const (
	allowableNotHeld      = "not_held"       // answered, past its time, or not this account's
	allowableUnit         = "unit"           // a Card's unit count: Coach's to fix, not the owner's
	allowableInstall      = "install"        // Coach's install: answered once, never by a standing rule
	allowableNoBreach     = "no_breach"      // nothing on a Card held it, so no Card change lets it through
	allowableNotLiftable  = "not_liftable"   // a breach no change to a Card lifts
	allowableAsksEachTime = "asks_each_time" // the call asks its owner whatever its Cards count
	allowablePhoneOnly    = "phone_only"     // a purchase or a sealed fill: answered on the phone, never by a standing rule
	allowableUnchecked    = "unchecked"      // KIFF couldn't tell whether only the phone answers it
)

// liftable are the breaches a change to a Card can lift: a per-call limit
// passed, a total reached, a value outside a Card's scope. A "never" is
// refused, not held, so it never comes here.
var liftable = map[mandate.Outcome]bool{
	mandate.OutcomePerActionExceeded: true,
	mandate.OutcomeLimitReached:      true,
	mandate.OutcomeResourceOutside:   true,
}

// heldAllowable is the one rule "Allow this from now on" is offered by: the
// held call is tenant's and still held, isn't a Card's unit count or Coach's
// install, has breaches and each is one a change to a Card lifts, doesn't ask
// its owner whatever its Cards count (mandate.Allow gives such a call no
// change), and isn't one only the phone answers (a purchase is bought once,
// a sealed fill opens with the phone's release). A hold KIFF can't check
// isn't allowable. The reason is "" when it is; err is why a check couldn't
// be made, for the log.
func heldAllowable(ctx context.Context, tenant string, e mandate.Exception, now time.Time, phoneOnly PhoneOnlyHolds) (bool, string, error) {
	switch {
	case e.TenantID != tenant || e.StatusAt(now) != mandate.ExceptionHeld:
		return false, allowableNotHeld, nil
	case e.KindOf() == mandate.KindCardUnit:
		return false, allowableUnit, nil
	case e.Action == installAction:
		return false, allowableInstall, nil
	case len(e.Breaches) == 0:
		return false, allowableNoBreach, nil
	}
	for _, b := range e.Breaches {
		if !liftable[b.Outcome] {
			return false, allowableNotLiftable, nil
		}
	}
	if e.Request.OwnerAsk != "" && !e.Request.OwnerAskUnlessCounted {
		return false, allowableAsksEachTime, nil
	}
	if phoneOnly == nil {
		return false, allowableUnchecked, nil
	}
	only, err := phoneOnly.PhoneOnly(ctx, tenant, e)
	switch {
	case err != nil:
		return false, allowableUnchecked, err
	case only:
		return false, allowablePhoneOnly, nil
	}
	return true, "", nil
}

// withAllowable adds allowable, and allowable_reason when it isn't, to a held
// call's view.
func (h *MandatesHandler) withAllowable(ctx context.Context, tenant string, v map[string]any, e mandate.Exception, now time.Time) map[string]any {
	ok, why, err := heldAllowable(ctx, tenant, e, now, h)
	if err != nil {
		h.logger.WarnContext(ctx, "card exceptions: checking a held call for allow failed", slog.String("err", err.Error()))
	}
	v["allowable"] = ok
	if !ok {
		v["allowable_reason"] = why
	}
	return v
}

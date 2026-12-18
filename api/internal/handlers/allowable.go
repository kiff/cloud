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
	allowableNotLiftable  = "not_liftable"   // no change to its Cards lets it go on its own (mandate.Allow)
	allowableAsksEachTime = "asks_each_time" // the call asks its owner whatever its Cards count
	allowablePhoneOnly    = "phone_only"     // a purchase or a sealed fill: answered on the phone, never by a standing rule
	allowableUnchecked    = "unchecked"      // KIFF couldn't tell whether only the phone answers it
)

// heldAllowable is the one rule "Allow this from now on" is offered by, and
// allow-draft drafts by: the held call is tenant's and still held, isn't
// Coach's install or a trial's, isn't one only the phone answers (a purchase
// is bought once, a sealed fill opens with the phone's release), and
// mandate.Allow finds a change to its Cards that lets it go on its own. That
// is Allow's own answer over the Cards (cards, all the tenant's or the
// subject's: Allow reads only those its breaches name), so a per-call count,
// a per-item total, a scope with no value, a Card held by more than one or
// no longer active each offer nothing, as they draft nothing. A hold KIFF
// can't check (cardsOK false, or the phone-only read failed) isn't allowable.
// The reason is "" when it is; err is why a check couldn't be made, for the
// log.
func heldAllowable(ctx context.Context, tenant string, e mandate.Exception, now time.Time, phoneOnly PhoneOnlyHolds, cards []mandate.Mandate, cardsOK bool) (bool, string, error) {
	switch {
	case e.TenantID != tenant || e.StatusAt(now) != mandate.ExceptionHeld:
		return false, allowableNotHeld, nil
	case e.KindOf() == mandate.KindCardUnit:
		return false, allowableUnit, nil
	case e.Action == installAction:
		return false, allowableInstall, nil
	case len(e.Breaches) == 0:
		return false, allowableNoBreach, nil
	case e.Request.OwnerAsk != "" && !e.Request.OwnerAskUnlessCounted:
		return false, allowableAsksEachTime, nil
	}
	if _, trial := mandate.TrialAgent(e.Subject); trial {
		return false, allowableNotLiftable, nil
	}
	if !cardsOK {
		return false, allowableUnchecked, nil
	}
	if _, _, _, why := mandate.Allow(cards, e, false, now); why != "" {
		return false, allowableNotLiftable, nil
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
// units holds the tenant's Cards, read once per list; the breaches take
// their units as allow-draft's do.
func (h *MandatesHandler) withAllowable(ctx context.Context, tenant string, v map[string]any, e mandate.Exception, now time.Time, units *amountUnits) map[string]any {
	ok, why, err := heldAllowable(ctx, tenant, withBreachUnits(units, e), now, h, units.list, units.cardsOK)
	if err != nil {
		h.logger.WarnContext(ctx, "card exceptions: checking a held call for allow failed", slog.String("err", err.Error()))
	}
	v["allowable"] = ok
	if !ok {
		v["allowable_reason"] = why
	}
	return v
}

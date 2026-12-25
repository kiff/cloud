package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/contract"
)

// A day of a new Card's begins and ends where its person is, said on their own session and never by an agent's key. It's on
// the Card before they read it, so the place on its lines is the one they sign, whatever the account's becomes after.

// newCardsZone is the time zone a person's new Cards count by: the one said, else the account's, which is UTC where it has none.
func (h *MandatesHandler) newCardsZone(r *http.Request, tenantID, said string) (string, *rulesRefusal) {
	if said != "" {
		zone, ok := tenant.ParseTimeZone(said)
		if !ok {
			return "", refuseRules(http.StatusBadRequest, "time_zone_unread",
				"time_zone is the name of a time zone, as Europe/Paris; leave it out and the account's is used")
		}
		return zone, nil
	}
	if h.tenants == nil {
		return "", nil
	}
	account, err := h.tenants.Get(r.Context(), tenantID)
	if err != nil {
		return "", refuseRules(http.StatusServiceUnavailable, "time_zone_unread", "the account's time zone couldn't be read; try again")
	}
	return tenant.TimeZoneFor(account), nil
}

// countedIn is a draft's Cards, each that says no place of its own with its day counted in zone, nil where that changes none.
func countedIn(raw json.RawMessage, zone string) json.RawMessage {
	var cards []json.RawMessage
	if zone == "" || json.Unmarshal(raw, &cards) != nil {
		return nil
	}
	changed := false
	for i := range cards {
		var c contract.Card
		if json.Unmarshal(cards[i], &c) != nil || strings.TrimSpace(c.Location) != "" {
			continue
		}
		c.Location, changed = zone, true
		cards[i], _ = json.Marshal(c)
	}
	if !changed {
		return nil
	}
	out, _ := json.Marshal(cards)
	return out
}

// shownZoneOf is where the day of the shown Card called id begins and ends.
func shownZoneOf(shown []map[string]any, id string) *time.Location {
	if i := slices.IndexFunc(shown, func(c map[string]any) bool { return jsonStr(c["id"]) == id }); i >= 0 {
		return shownZone(shown[i])
	}
	return time.UTC
}

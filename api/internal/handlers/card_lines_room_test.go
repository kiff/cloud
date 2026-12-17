package handlers

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A refusing Card whose count of 0 has extra room granted lets calls
// through up to the room, so its lines never say each call is refused: as
// the view holds it, as JSON read back, and with active room alone.
func TestARefusedCardWithRoomKeepsItsLines(t *testing.T) {
	card := func(agg map[string]any) map[string]any {
		return map[string]any{"on_exceed": "refuse",
			"grants":     []any{map[string]any{"action": "create_refund", "title": "Refund a payment"}},
			"aggregates": []any{agg}}
	}
	en := words.Of(words.EN)
	lines := func(shown map[string]any) []string {
		c := shownCard(shown, nil)
		got, err := cardwords.Lines(c, cardwords.Alike(c.Grants), en)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	grant := []mandate.RoomGrant{{ID: "r1", Amount: 3, ExpiresAt: time.Now().Add(time.Hour)}}
	asJSON := func(v any) any {
		b, _ := json.Marshal(v)
		var out any
		_ = json.Unmarshal(b, &out)
		return out
	}
	base := map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range base {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	for name, agg := range map[string]map[string]any{
		"room grants":         with("room_grants", grant),
		"room grants as JSON": with("room_grants", asJSON(grant)),
		"active room":         with("extra_room", 3),
	} {
		if got := lines(card(agg)); slices.Contains(got, en.EachCallRefused) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// No room, or an empty list of grants: every call is refused.
	for name, agg := range map[string]map[string]any{
		"no room":    base,
		"empty list": with("room_grants", []mandate.RoomGrant{}),
		"null":       with("room_grants", nil),
	} {
		if got := lines(card(agg)); !slices.Equal(got, []string{"Refund a payment", en.EachCallRefused}) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

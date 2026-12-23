package handlers

import (
	"encoding/json"
	"net/http"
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
		c := shownCard(shown, cardTools{})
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

// A revision to refuse with a count of 0, over a Card with extra room on
// that count, is issued keeping the room (keepRoom), so up to the room's
// calls go through: the after lines the owner signs never say each call is
// refused, and the shown terms carry no field a body can't take back. With
// no room on the Card in force, the same revision says it.
func TestARevisionThatKeepsRoomKeepsItsLines(t *testing.T) {
	en := words.Of(words.EN)
	for _, room := range []bool{true, false} {
		r := newDraftRig(t)
		start := card("rae-refund", "rae")
		start["on_exceed"] = "owner"
		start["aggregates"] = []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}
		if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{start}}); code != http.StatusCreated || d["status"] != "confirmed" {
			t.Fatalf("start rae: %d %v", code, d)
		}
		if room {
			body := map[string]any{"revision_id": "owner-room", "quantity": "count", "window": "calendar_day", "measure": "attempts", "amount": 3}
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/rae-refund/extra-room", body); rr.Code != http.StatusOK {
				t.Fatalf("extra room: %d %s", rr.Code, rr.Body.String())
			}
		}
		next := card("rae-refund", "rae")
		next["on_exceed"] = "refuse"
		next["aggregates"] = []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}
		// The change sheet's preview of the same change, as issue would keep it.
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/preview", next)
		var pv map[string]any
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &pv) != nil {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body.String())
		}
		if slices.Contains(pv["lines"].([]any), any(en.EachCallRefused)) == room {
			t.Errorf("room %v: preview lines %v", room, pv["lines"])
		}
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{next}})
		if code != http.StatusCreated || d["revision"] != true {
			t.Fatalf("revision: %d %v", code, d)
		}
		shown := d["cards"].([]any)[0].(map[string]any)
		refused := slices.Contains(shown["lines"].([]any), any(en.EachCallRefused))
		if refused == room {
			t.Errorf("room %v: after lines %v", room, shown["lines"])
		}
		// Whoever takes the yes is told which of its lines are terms: with the
		// room, each figure left on it, drawn too; with none, it has none.
		terms, _ := d["terms"].(map[string]any)["rae-refund"].([]any)
		if (len(terms) > 0) != room {
			t.Errorf("room %v: terms %v of the lines %v", room, d["terms"], shown["lines"])
		}
		for _, l := range terms {
			if !slices.ContainsFunc(jsonObjects(d["category_lines"]), func(c map[string]any) bool { return c["category"] == "limit" && c["words"] == l }) {
				t.Errorf("room %v: the term %q isn't drawn: %v", room, l, d["category_lines"])
			}
		}
		for _, a := range jsonObjects(shown["aggregates"]) {
			if _, ok := a[roomKeptKey]; ok {
				t.Errorf("room %v: the shown terms carry %s: %v", room, roomKeptKey, a)
			}
		}
	}
}

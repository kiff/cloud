package gateway

import "testing"

// standingSendFloorsIrreversible says a call that sets up a standing send (one call, and the
// account's data keeps going to an address or URL the call names) is approved at the
// irreversible floor, at either ReadOnly value, and no "It only reads" lowers it.
func standingSendFloorsIrreversible(t *testing.T, app, name, does string) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(map[string]any{})
		if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || tool.PersonMaySayRead(class, by) {
			t.Errorf("%s (readOnly %v): class %v by %q, floor %v, may say read %v: a standing send is approved as a write", name, readOnly, class, by, floor, tool.PersonMaySayRead(class, by))
		}
	}
}

// Gmail's filter create, the same API (users.settings.filters.create) under googlesuper:
// a filter's action.forward sends every matching message that arrives from then on to a
// forwarding address. KIFF's gmail row approves its twin at the irreversible floor.
func TestAGoogleSuperFilterCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "googlesuper", "GOOGLESUPER_CREATE_FILTER", "creates a Gmail filter, which may forward matching mail")
}

// A Graph change-notification subscription on a Teams resource (a chat's or a channel's
// messages, or all chats) with include_resource_data sends each new message's content,
// encrypted to a certificate the caller gives, to the notification_url the call names,
// until it expires.
func TestATeamsSubscriptionCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "microsoft-teams", "MICROSOFT_TEAMS_CREATE_SUBSCRIPTION", "subscribes a URL to Teams messages")
}

// The update takes a replacement notification_url: it points a standing stream of a
// chat's or channel's messages at another URL.
func TestATeamsSubscriptionUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "microsoft-teams", "MICROSOFT_TEAMS_UPDATE_SUBSCRIPTION", "moves a Teams message subscription to another URL")
}

package mandate

import "testing"

// Once per object is a count of 1, for ever, per the object, counting attempts, with no extra room: a count the owner
// was given more room on isn't one call per object any more, and a day's count or KIFF's guard never is.
func TestOnceOnIsOneCallPerObjectWithNoExtraRoom(t *testing.T) {
	once := Aggregate{Quantity: Quantity{Kind: KindCount, Per: "charge"}, Limit: 1, Window: WindowLifetime}
	if !once.OnceOn("create_refund", "charge") {
		t.Fatal("a count of 1, for ever, per charge is once per charge")
	}
	room := once
	room.ExtraRoom = []RoomGrant{{ID: "r1", Amount: 1}}
	if room.OnceOn("create_refund", "charge") {
		t.Fatal("a count with extra room isn't once per object")
	}
	day := once
	day.Window = WindowCalendarDay
	if day.OnceOn("create_refund", "charge") {
		t.Fatal("a day's count isn't for ever")
	}
	if once.OnceOn("create_refund", "account") || once.OnceOn("create_refund", "") {
		t.Fatal("per another object, or none, isn't this one")
	}
}

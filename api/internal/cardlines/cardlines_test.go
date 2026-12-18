package cardlines

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseReadsTheLinesAndRefusesAnyItCantRead(t *testing.T) {
	lines, err := Parse([]byte(`[{"group":"goes_ahead","category":"money","words":"  Refunds a payment, up to €204 each "},` +
		`{"group":"goes_ahead","category":"send","door":"email","words":"Answers the person who wrote, through its door"}]`))
	if err != nil || len(lines) != 2 || lines[0].Words != "Refunds a payment, up to €204 each" || lines[1].Door != "email" {
		t.Fatalf("got %+v, %v", lines, err)
	}
	if lines, err := Parse(nil); err != nil || lines != nil {
		t.Fatalf("no lines: %+v, %v", lines, err)
	}
	for _, bad := range []string{
		`{"group":"goes_ahead"}`,
		`[{"group":"maybe","category":"read","words":"x"}]`,
		`[{"group":"cant","category":"teleport","words":"x"}]`,
		`[{"group":"cant","category":"send","words":"  "}]`,
		`[{"group":"cant","category":"send","words":"two\nlines"}]`,
		`[{"group":"cant","category":"send","words":"` + strings.Repeat("a", MaxWords+1) + `"}]`,
		`[{"group":"cant","category":"send","words":"x","tool":"stripe_refund"}]`,
		`[` + strings.TrimSuffix(strings.Repeat(`{"group":"cant","category":"send","words":"x"},`, MaxLines+1), ",") + `]`,
	} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrShape) {
			t.Errorf("%.60s: got %v, want ErrShape", bad, err)
		}
	}
}

func TestCategoryOfReadsStructureOnly(t *testing.T) {
	for _, c := range []struct {
		action, class     string
		unknown, readOnly bool
		want              string
	}{
		{"stripe_refund_rfnd", "money", false, false, "money"},
		{"stripe_get_charge_rfnd", "money", false, true, "read"},
		{"gmail_reply_x1y2", "irreversible", false, false, "change"},
		{"notion_delete_x1y2", "delete", false, false, "change"},
		{"browse_product_data_4vxj", "read", false, false, "read"},
		{"browse_act_4vxj", "irreversible", false, false, "search"},
		{"browse_pay_4vxj", "money", false, false, "money"},
		{"browse_hand_4vxj", "", false, false, "identity"},
		{"acme_thing", "write", true, false, "unclear"},
		{"acme_other", "", false, false, "unclear"},
	} {
		if got := CategoryOf(c.action, c.class, c.unknown, c.readOnly); got != c.want {
			t.Errorf("%s (%s): got %s, want %s", c.action, c.class, got, c.want)
		}
	}
}

func TestUnderstatesRefusesAnOpenedCategoryDrawnAsCantOrLeftOut(t *testing.T) {
	lines := []Line{
		{Group: GoesAhead, Category: "money", Words: "Refunds a payment"},
		{Group: GoesAhead, Category: "read", Words: "Looks up the payments"},
		{Group: Cant, Category: "unclear", Words: "Anything it can't read clearly, it doesn't do"},
	}
	if c, bad := Understates(lines, []string{"money", "read"}, nil); bad {
		t.Fatalf("understates %s", c)
	}
	can := append([]Line{{Group: Cant, Category: "money", Words: "Never refunds"}}, lines[1:]...)
	if c, bad := Understates(can, []string{"money", "read"}, nil); !bad || c != "money" {
		t.Fatalf("a Can't line for money the Cards open: got %q, %v", c, bad)
	}
	if c, bad := Understates(lines[1:], []string{"money", "read"}, nil); !bad || c != "money" {
		t.Fatalf("money left out: got %q, %v", c, bad)
	}
	// A replying door's line is the door's, never a Card's category.
	door := append([]Line{{Group: GoesAhead, Category: "money", Door: "email", Words: "x"}}, lines[1:]...)
	if c, bad := Understates(door, []string{"money", "read"}, nil); !bad || c != "money" {
		t.Fatalf("a door's line stood for money: got %q, %v", c, bad)
	}
	if _, bad := Understates(nil, []string{"money"}, nil); bad {
		t.Fatal("a draft with no lines is drawn from its Cards, never refused for them")
	}
	// Asks first (or hands to you) for a category a Card's gate decides draws it only where the Cards hold every call.
	asks := []Line{{Group: AsksFirst, Category: "change", Words: "Changes a note; asks you first"}, lines[2]}
	if c, bad := Understates(asks, []string{"change"}, map[string]bool{"change": false}); !bad || c != "change" {
		t.Fatalf("asks first for a change that runs: got %q, %v", c, bad)
	}
	if c, bad := Understates(asks, []string{"change"}, map[string]bool{"change": true}); bad {
		t.Fatalf("asks first for a change held every call: understates %s", c)
	}
	hands := []Line{{Group: HandsToYou, Category: "send", Words: "Hands the reply to you"}, lines[2]}
	if c, bad := Understates(hands, []string{"send"}, nil); !bad || c != "send" {
		t.Fatalf("hands to you for a send that runs: got %q, %v", c, bad)
	}
	// No category is exempt: asks first for search, data leaving or unclear needs Cards that hold every call too.
	for _, c := range []string{"search", "data_out", "unclear", "identity"} {
		if got, bad := Understates([]Line{{Group: AsksFirst, Category: c, Words: "x"}}, []string{c}, nil); !bad || got != c {
			t.Errorf("asks first for %s that runs: got %q, %v", c, got, bad)
		}
	}
	// A hand-over to the person is true of identity by the tool's nature.
	if got, bad := Understates([]Line{{Group: HandsToYou, Category: "identity", Words: "x"}}, []string{"identity"}, nil); bad {
		t.Errorf("hands to you for identity: understates %s", got)
	}
}

// Invariant: a line refused for its group or its category names every value KIFF reads, in a fixed order, so the drafter fixes that line and keeps the others
// Category: words
// Attack: the refusal names only the bad value, so the drafter guesses, or drops every line and the draft is refused as empty (the Setup Eval's loop)
// Refused: the draft, with the allowed values named
func TestALineRefusedForItsGroupOrCategoryNamesTheAllowedValues(t *testing.T) {
	_, err := Parse(json.RawMessage(`[{"group":"goes ahead","category":"read","words":"Reads your orders."}]`))
	if err == nil || !strings.Contains(err.Error(), `line 0's group "goes ahead": one of goes_ahead, asks_first, hands_to_you, cant`) {
		t.Errorf("a bad group: %v", err)
	}
	_, err = Parse(json.RawMessage(`[{"group":"goes_ahead","category":"reads","words":"Reads your orders."}]`))
	if err == nil || !strings.Contains(err.Error(), `line 0's category "reads": one of read, search, change, send, identity, data_out, money, closed, unclear`) {
		t.Errorf("a bad category: %v", err)
	}
	// Every value named is one Parse takes.
	for _, g := range Groups {
		for _, c := range Categories {
			raw := json.RawMessage(`[{"group":"` + g + `","category":"` + c + `","words":"A line."}]`)
			if _, err := Parse(raw); err != nil {
				t.Errorf("%s/%s, named as allowed, is refused: %v", g, c, err)
			}
		}
	}
}

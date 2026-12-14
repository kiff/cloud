package handlers_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/membership"
)

// A group's name is shown in the signed act's prompt on every device that
// approves and on every manager's People page, so it's held to the shown
// name's rule: what a reader can't see is refused, as typed, on both routes.
func TestAGroupsNameHasNothingHidden(t *testing.T) {
	refused := map[string]string{
		"a Hangul filler alone":      "\u3164",
		"a braille blank alone":      "\u2800",
		"a byte-order mark first":    "\ufeffSupport",
		"a right-to-left override":   "Finance \u202etroppus",
		"a zero-width space":         "Sup\u200bport",
		"a line separator":           "Support\u2028Team",
		"a bell (control)":           "Sup\u0007port",
		"a left-to-right mark":       "Support\u200e",
		"a tag character":            "Support\U000e0041",
		"a variation selector alone": "\ufe0f",
	}
	kept := map[string]string{
		"Latin":                      "Support",
		"Arabic":                     "الدعم",
		"Devanagari with a joiner":   "क्\u200dष सहायता",
		"Persian with a non-joiner":  "پشتیبانی\u200cها",
		"an emoji with its selector": "Support ❤\ufe0f",
		"Japanese":                   "サポート",
	}
	w := newAccessWorld(t)
	ada := person("ada", membership.RoleAdmin)
	code, g := w.do(ada, http.MethodPost, "/v1/groups", map[string]string{"name": "Help"})
	if code != http.StatusCreated {
		t.Fatalf("make Help: %d %v", code, g)
	}
	help := g["id"].(string)
	for what, name := range refused {
		if code, out := w.do(ada, http.MethodPost, "/v1/groups", map[string]string{"name": name}); code != http.StatusBadRequest || out["error"] != "invalid_name" {
			t.Errorf("made a group named with %s (%q): %d %v", what, name, code, out)
		}
		if code, out := w.do(ada, http.MethodPatch, "/v1/groups/"+help, map[string]string{"name": name}); code != http.StatusBadRequest || out["error"] != "invalid_name" {
			t.Errorf("renamed Help to a name with %s (%q): %d %v", what, name, code, out)
		}
	}
	i := 0
	for what, name := range kept {
		i++
		if code, out := w.do(ada, http.MethodPost, "/v1/groups", map[string]string{"name": name}); code != http.StatusCreated {
			t.Errorf("refused a group named in %s (%q): %d %v", what, name, code, out)
		}
		renamed := fmt.Sprintf("%s %d", name, i)
		if code, out := w.do(ada, http.MethodPatch, "/v1/groups/"+help, map[string]string{"name": renamed}); code != http.StatusOK && code != http.StatusNoContent {
			t.Errorf("refused renaming Help to %s (%q): %d %v", what, renamed, code, out)
		}
	}
}

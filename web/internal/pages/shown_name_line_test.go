package pages

import (
	"context"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// The shown name's line says what the tafs write: the name set here, except
// on a taf given its own company, which writes for that company, and the
// company's name or no name when it's left empty; and that a change reaches
// them the next time tafs is opened, when tafs reads the account's names.
func TestShownNameLineSaysATafsOwnCompanyComesFirst(t *testing.T) {
	var b strings.Builder
	if err := settingsShownName(&apiclient.Me{}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"on behalf of this name",
		"A taf you’ve given its own company uses that instead.",
		"Left empty, they use your company’s name, or no name.",
		"A change reaches your tafs the next time tafs is opened.",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the shown name's line should say %q", want)
		}
	}
}

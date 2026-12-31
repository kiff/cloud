package pages

import (
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
)

func TestAnUnreadPostureSaysSo(t *testing.T) {
	if got := postureStateLabel(apiclient.PostureUnread); got != "Can't be read now" {
		t.Errorf("unread: %q", got)
	}
	if got := postureStateLabel(""); got != "Workspace default" {
		t.Errorf("none of its own: %q", got)
	}
}

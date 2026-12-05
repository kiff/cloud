package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Privacy's breach clock is the DPA's (section 13) and /security's: 72 hours from becoming
// aware of a breach, not from confirming it.
func TestPrivacyBreachClockIsTheDPAs(t *testing.T) {
	var b bytes.Buffer
	if err := Privacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.Contains(s, "without undue delay and within 72 hours of becoming aware of it") {
		t.Error("/privacy lacks the DPA's breach clock")
	}
	if strings.Contains(s, "of confirmation") {
		t.Error("/privacy still counts the 72 hours from confirmation")
	}
}

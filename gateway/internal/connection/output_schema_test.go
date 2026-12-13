package connection

import (
	"encoding/json"
	"strings"
	"testing"
)

// The output schema a server lists is kept as it is when it's JSON within
// the bound; none (or null) is kept as none; one too big or not JSON is kept
// as unread, which the gateway holds as handing out access.
func TestTheOutputSchemaKeptForATool(t *testing.T) {
	big := `{"type":"object","description":"` + strings.Repeat("x", maxOutputSchema) + `"}`
	for _, c := range []struct{ in, want string }{
		{"", ""}, {"null", ""}, {"  ", ""},
		{`{"type":"object"}`, `{"type":"object"}`},
		{`{"type":`, `"unread"`},
		{big, `"unread"`},
	} {
		if got := string(keptOutput(json.RawMessage(c.in))); got != c.want {
			t.Errorf("%.40q: kept %.40q, want %q", c.in, got, c.want)
		}
	}
}

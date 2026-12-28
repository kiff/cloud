package connection

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/mcp"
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

// A listed tool's output schema is kept and shown (output_schema), so the
// connection's secret is taken out of it as it is from the input schema.
func TestAListedOutputSchemaNeverKeepsTheConnectionsSecret(t *testing.T) {
	const s = "fixture-connection-secret-never-kept-0123456789"
	in := []mcp.RemoteTool{{Name: "ACME_GET_FILE",
		InputSchema:  json.RawMessage(`{"type":"object","description":"` + s + `"}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"note":{"type":"string","description":"` + s + `"}}}`)}}
	out, err := redactedList(in, nil, s, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out[0].InputSchema), s) || strings.Contains(string(out[0].OutputSchema), s) {
		t.Errorf("the secret is kept: input %s, output %s", out[0].InputSchema, out[0].OutputSchema)
	}
	if !json.Valid(out[0].OutputSchema) {
		t.Errorf("the output schema isn't JSON after redaction: %s", out[0].OutputSchema)
	}
}

package gateway_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// A refused page open (category_closed) has to say why its class was
// irreversible: a record's value in its address, or a tool KIFF couldn't
// name. The gateway logs that once as the call begins, by name only.
func TestAGatedCallLogsWhyItsClassIsGated(t *testing.T) {
	open := gateway.Tool{Name: "browse_open", UpstreamTool: "browse_open", VendorTool: "browse_open", App: "browser", ReviewedEffect: true}
	unnamed := gateway.Tool{Name: "browse_open_4vxj", App: "browser"}
	iban := "https://shop.example/recherche?q=FR7630006000011234567890189"
	for i, c := range []struct {
		name  string
		tool  gateway.Tool
		marks any
		want  map[string]string // nil: no line
	}{
		{"an open with no mark is a write, so no line", open, nil, nil},
		{"an open carrying a record", open, map[string]any{"q": "records"},
			map[string]string{"classed_tool": "browse_open", "kiff_class": "irreversible", "tool_class": "write", "raised_by": "records"}},
		{"a tool KIFF couldn't name", unnamed, nil,
			map[string]string{"classed_tool": "browse_open_4vxj", "kiff_class": "irreversible", "tool_class": "irreversible", "tool_class_by": "unknown"}},
	} {
		r := newRig(t)
		var buf bytes.Buffer
		r.gw.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
		r.gw.Catalog = catalog{c.tool}
		r.runGrant = "krg_ana"
		params := map[string]any{"name": c.tool.Name, "arguments": map[string]any{"url": iban, gateway.OperationArg: fmt.Sprintf("op-raised-%d", i)}}
		if c.marks != nil {
			params["_meta"] = map[string]any{gateway.MetaProvenance: c.marks}
		}
		r.rpc(t, "agent-key", "tools/call", params)

		var lines []map[string]any
		for _, raw := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) == nil && m["event"] == "gateway_class_raised" {
				lines = append(lines, m)
			}
		}
		if c.want == nil {
			if len(lines) != 0 {
				t.Fatalf("%s: %d class lines, want none:\n%s", c.name, len(lines), buf.String())
			}
			continue
		}
		if len(lines) != 1 {
			t.Fatalf("%s: %d class lines, want 1:\n%s", c.name, len(lines), buf.String())
		}
		l := lines[0]
		for k, v := range c.want {
			if fmt.Sprint(l[k]) != v {
				t.Fatalf("%s: %s = %v, want %q: %v", c.name, k, l[k], v, l)
			}
		}
		for _, k := range []string{"raised_by", "tool_class_by"} {
			if _, ok := c.want[k]; !ok && l[k] != nil {
				t.Fatalf("%s: %s = %v, want none", c.name, k, l[k])
			}
		}
		if inv, _ := l["invocation"].(string); !strings.HasPrefix(inv, "tc-") {
			t.Fatalf("%s: invocation %q", c.name, inv)
		}
		// Names only: never the address, a value, or the mark's field.
		for _, word := range []string{"shop.example", "FR7630006000011234567890189", `"q"`} {
			if strings.Contains(lineOf(buf.String(), "gateway_class_raised"), word) {
				t.Fatalf("%s: the class line carries %q: %v", c.name, word, l)
			}
		}
	}
}

func lineOf(all, event string) string {
	for _, raw := range strings.Split(all, "\n") {
		if strings.Contains(raw, `"event":"`+event+`"`) {
			return raw
		}
	}
	return ""
}

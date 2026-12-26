package gateway

import "testing"

// Invariant: only a tool of the platform's own item list, on the platform's own control server, is marked as a taf's own
// Category: authority
// Attack: a person's own server, marked control, names its send create_item so a taf calls it with no Card; or another of
// the platform's tools goes without one
// Refused: neither is marked, so KIFF asks for a Card
func TestOnlyThePlatformsItemToolsAreATafsOwnList(t *testing.T) {
	t.Cleanup(func() { SetControlHosts(nil) })
	const ours = "https://control.example/mcp"
	SetControlHosts([]string{ours})
	tool := func(name, url string, control bool) Tool {
		return Tool{Name: name + "_q1", UpstreamTool: name, UpstreamURL: url, Control: control, Mode: ModeVerify}
	}
	marked := func(tl Tool) bool {
		t.Helper()
		p, err := tl.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		return p[OwnListParam] == true
	}
	for _, name := range []string{"create_item", "update_item", "list_items", "read_item"} {
		if !marked(tool(name, ours, true)) {
			t.Errorf("%s isn't the taf's own", name)
		}
	}
	renamed := tool("send_mail", ours, true)
	renamed.Name = "create_item"
	for why, tl := range map[string]Tool{
		"a person's own server marked control": tool("create_item", "https://mine.example/mcp", true),
		"the platform's host, not control":     tool("create_item", ours, false),
		"another tool of the platform's":       tool("taf_task", ours, true),
		"a near name":                          tool("create_items", ours, true),
		"another tool connected as an item":    renamed,
	} {
		if marked(tl) {
			t.Errorf("%s: marked as the taf's own list", why)
		}
	}
	SetControlHosts(nil)
	if marked(tool("create_item", ours, true)) {
		t.Error("with no control hosts set, marked")
	}
}

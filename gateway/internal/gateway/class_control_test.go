package gateway

import (
	"slices"
	"testing"
)

// The platform's own tools on the account's control server are named with
// their real class: the reads are reads with the read-only mark (writes
// without it), the rest are writes, and none is irreversible as unknown.
// Off the control server the same names are classed as any vendor's, and
// the door tools keep their class.
func TestThePlatformsOwnToolsAreNamedOnTheControlServer(t *testing.T) {
	for _, name := range controlReads {
		if c, by := ClassifyBy(ClassedTool{Name: name, ReadOnly: true, Universal: true, Control: true}); c != ClassRead || by != "" {
			t.Errorf("%s, read-only: %s %q", name, c, by)
		}
		if c, by := ClassifyBy(ClassedTool{Name: name, Universal: true, Control: true}); c != ClassWrite || by != "" {
			t.Errorf("%s, not marked read-only: %s %q", name, c, by)
		}
	}
	for _, name := range controlWrites {
		for _, ro := range []bool{false, true} {
			if c, by := ClassifyBy(ClassedTool{Name: name, ReadOnly: ro, Universal: true, Control: true}); c != ClassWrite || by != "" {
				t.Errorf("%s (read-only %v): %s %q", name, ro, c, by)
			}
		}
	}
	// The same names at a vendor: nothing named, so closed, as unknown or,
	// for a name with a write verb (create_item), as a write nothing proves.
	for _, name := range append(append([]string{}, controlReads...), controlWrites...) {
		ro := slices.Contains(controlReads, name)
		c, by := Tool{Name: name, UpstreamTool: name, UpstreamURL: "https://vendor.example/mcp", ReadOnly: ro, Universal: true}.ClassBy()
		if c != ClassIrreversible || (by != ClassByUnknown && by != ClassByUnproved) {
			t.Errorf("%s off the control server: %s %q", name, c, by)
		}
	}
	// Resuming is its own tool, as pausing is: a write on the control
	// server, so its Card's count of 0 asks for it, never a closed class.
	if c, by := ClassifyBy(ClassedTool{Name: "taf_resume", Universal: true, Control: true}); c != ClassWrite || by != "" {
		t.Errorf("taf_resume on the control server: %s %q", c, by)
	}
	// A longer name isn't a named tool, and the door tools keep their class.
	for _, name := range []string{"taf_task_all", "mission_delete", "door_send_t1", "door_answer_t1"} {
		if c, _ := ClassifyBy(ClassedTool{Name: name, Universal: true, Control: true}); !c.Gated() {
			t.Errorf("%s on the control server: %s", name, c)
		}
	}
	// A money or delete mark still raises a named tool.
	if c := Classify(ClassedTool{Name: "taf_task", Money: true, Universal: true, Control: true}); c != ClassMoney {
		t.Errorf("a named tool with the money mark: %s", c)
	}
	if c := Classify(ClassedTool{Name: "taf_task", Destructive: true, Universal: true, Control: true}); c != ClassIrreversible {
		t.Errorf("a named tool marked destructive: %s", c)
	}
	// Three of the platform's own tools are never named, so they stay
	// irreversible: a URL that can carry the run's context, where results
	// go, and what runs unattended later.
	for _, name := range []string{"web_read", "taf_results", "version_install"} {
		if c, by := ClassifyBy(ClassedTool{Name: name, ReadOnly: true, Universal: true, Control: true}); c != ClassIrreversible || by != ClassByUnknown {
			t.Errorf("%s on the control server: %s %q", name, c, by)
		}
	}
}

// The control mark alone names nothing: a person can mark any verify-mode
// server of theirs as control. The platform's own tools are named only on
// its own control hosts (KIFF_CONTROL_HOSTS), and with none set, nowhere.
func TestOnlyThePlatformsControlHostsNameItsTools(t *testing.T) {
	t.Cleanup(func() { SetControlHosts(nil) })
	run := func(url string, control bool) Tool {
		return Tool{Name: "taf_run_q1", UpstreamTool: "taf_run", UpstreamURL: url, ReadOnly: true, Universal: true, Control: control}
	}
	unnamed := func(name string, tool Tool) {
		t.Helper()
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
			t.Errorf("%s: %s %q", name, c, by)
		}
	}
	SetControlHosts(nil)
	unnamed("no control hosts set", run("https://control.example/mcp", true))
	SetControlHosts([]string{" https://control.example ", ""})
	if c, by := run("https://control.example/mcp", true).ClassBy(); c != ClassRead || by != "" {
		t.Errorf("on the platform's control host: %s %q", c, by)
	}
	if c, _ := run("https://CONTROL.example/other", true).ClassBy(); c != ClassRead {
		t.Errorf("the host's case: %s", c)
	}
	unnamed("a person's own server marked control", run("https://mine.example/mcp", true))
	unnamed("a look-alike host", run("https://control.example.evil.test/mcp", true))
	unnamed("another port on the host", run("https://control.example:8443/mcp", true))
	unnamed("the platform's host without the control mark", run("https://control.example/mcp", false))
	unnamed("an unparsable URL", run("://control.example", true))
}

// A taf's own items on the platform's control host: create_item and
// update_item are writes there, so an item Card is a plain write's, with no
// opening; list_items and read_item are reads by their verbs. Anywhere else,
// on a person's own control-marked server, under a near name or with no
// control hosts set, the two writes are closed as writes nothing proves, and
// a Card must open them.
// Category: authority
// Attack: a person's own server, marked control, names its send create_item so it runs as a plain write
func TestATafsItemWritesAreWritesOnlyOnTheControlHost(t *testing.T) {
	t.Cleanup(func() { SetControlHosts(nil) })
	item := func(name, url string, control, ro bool) Tool {
		return Tool{Name: name + "_q1", UpstreamTool: name, UpstreamURL: url, ReadOnly: ro, Universal: true, Control: control, Mode: ModeVerify}
	}
	closed := func(why string, tool Tool) {
		t.Helper()
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
			t.Errorf("%s: %s %q, want irreversible, unproved", why, c, by)
		}
	}
	for _, name := range []string{"create_item", "update_item"} {
		SetControlHosts(nil)
		closed(name+" with no control hosts set", item(name, "https://control.example/mcp", true, false))
		SetControlHosts([]string{"https://control.example"})
		if c, by := item(name, "https://control.example/mcp", true, false).ClassBy(); c != ClassWrite || by != "" {
			t.Errorf("%s on the control host: %s %q, want write", name, c, by)
		}
		closed(name+" on a person's own control-marked server", item(name, "https://mine.example/mcp", true, false))
		closed(name+" on a look-alike host", item(name, "https://control.example.evil.test/mcp", true, false))
		closed(name+" on the control host without the mark", item(name, "https://control.example/mcp", false, false))
		closed(name+" at a vendor", item(name, "https://vendor.example/mcp", false, false))
	}
	SetControlHosts([]string{"https://control.example"})
	closed("a near name", item("create_item_all", "https://control.example/mcp", true, false))
	if c, _ := item("delete_item", "https://control.example/mcp", true, false).ClassBy(); !c.Gated() || c == ClassWrite {
		t.Errorf("an item delete on the control host: %s", c)
	}
	for _, name := range []string{"list_items", "read_item"} {
		if c, _ := item(name, "https://control.example/mcp", true, true).ClassBy(); c != ClassRead {
			t.Errorf("%s, read-only, on the control host: %s", name, c)
		}
	}
}

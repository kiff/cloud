package gateway

import "testing"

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
	// The same names at a vendor: nothing named, so unknown is closed.
	for _, name := range append(append([]string{}, controlReads...), controlWrites...) {
		if c, by := ClassifyBy(ClassedTool{Name: name, ReadOnly: true, Universal: true}); c != ClassIrreversible || by != ClassByUnknown {
			t.Errorf("%s off the control server: %s %q", name, c, by)
		}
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

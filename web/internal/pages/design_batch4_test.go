package pages

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

func renderGovern(t *testing.T, ev *ControlEvidence, opts []WindowOption) string {
	t.Helper()
	var b bytes.Buffer
	if err := DashboardControls(DashboardControlsView{Email: "alex@example.org", Me: &apiclient.Me{}, Evidence: ev, WindowOptions: opts,
		Controls: []apiclient.Control{{ID: "ctl-1", Domain: "orders", Actions: []string{"refund.create"}}}}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func governEvidence(mode string, total int) *ControlEvidence {
	return &ControlEvidence{
		Control:   ControlEvidenceControl{ID: "ctl-1", Domain: "orders", Action: "refund.create", Mode: mode},
		Window:    ControlEvidenceWindow{From: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)},
		Decisions: ControlEvidenceDecisions{Total: total, Counts: map[string]int{"allowed": total}},
	}
}

// Design book page 08: how the control acts now is said beside the action, apart from the window's counts; the
// window's period is inside the panel its counts are in, with or without a selector. Receipts and decisions stay
// apart, and no Status tile is among the counts.
func TestGovernSaysTheModeBesideTheActionAndThePeriodInItsPanel(t *testing.T) {
	for _, mode := range []string{"enforce", "observe"} {
		body := renderGovern(t, governEvidence(mode, 3), nil)
		if !strings.Contains(body, `<p class="cr-mode-now"><span>Status</span><strong>`+mode+`</strong></p>`) {
			t.Errorf("%s: the mode isn't beside the action", mode)
		}
		if !before(body, `class="cr-mode-now"`, `>Export proof pack</a>`) {
			t.Errorf("%s: the mode isn't before the export action", mode)
		}
		if !before(body, `class="cr-metrics-head"`, `<p class="cr-metrics-period">Dec 12 to Dec 19</p>`) || !before(body, `cr-metrics-period`, `class="dash-metrics"`) {
			t.Errorf("%s: the period isn't in the counts' panel, above them", mode)
		}
		if strings.Contains(body, `<div class="dash-metric"><span>Status</span>`) {
			t.Errorf("%s: a Status tile is still among the window's counts", mode)
		}
		if !strings.Contains(body, `<span>Receipts</span>`) || !strings.Contains(body, `<span>Allowed</span>`) {
			t.Errorf("%s: the counts lost Receipts or Allowed", mode)
		}
	}
}

// An empty window keeps the mode and the period, and offers no export; no evidence at all shows neither.
func TestGovernKeepsTheModeOverAnEmptyWindowAndNoneWithoutEvidence(t *testing.T) {
	empty := renderGovern(t, governEvidence("enforce", 0), nil)
	if !strings.Contains(empty, `<strong>enforce</strong></p>`) || !strings.Contains(empty, "cr-metrics-period") || strings.Contains(empty, ">Export proof pack</a>") {
		t.Error("an empty window lost the mode or the period, or offers an export with nothing in it")
	}
	if !strings.Contains(empty, "No decisions in this window") {
		t.Error("an empty window lost its note")
	}
	none := renderGovern(t, nil, nil)
	if strings.Contains(none, `class="cr-mode-now"`) || strings.Contains(none, "cr-metrics-period") {
		t.Error("with no evidence, a mode or a period is shown")
	}
}

// Below 720 px Govern's posture switch puts its caption on a row of its own
// and the four postures in four equal columns, so all four show down to a
// 320 px screen with nothing to scroll (design book, small screens).
func TestGovernsPostureSwitchFitsASmallScreen(t *testing.T) {
	css, err := os.ReadFile("../assets/static/css/control-room.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	// The 720 px block that holds the switch.
	var small string
	for _, block := range strings.Split(s, "@media (max-width: 720px)")[1:] {
		block = block[:strings.Index(block, "\n}\n")+2]
		if strings.Contains(block, ".cr-state-switch") {
			small = block
		}
	}
	if small == "" {
		t.Fatal("no 720 px block for the posture switch in control-room.css")
	}
	for _, want := range []string{"display: grid;", "grid-template-columns: repeat(4, minmax(0, 1fr));", "grid-column: 1 / -1;", "min-width: 0;"} {
		if !strings.Contains(small, want) {
			t.Errorf("the 720 px block lacks %q", want)
		}
	}
	if strings.Contains(small, "overflow-x: auto") {
		t.Error("the posture switch scrolls below 720 px")
	}
}

package pages

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/components"
)

// renderHeld renders one Needs you item for a person with these
// capabilities (nil: unknown, everything shown).
func renderHeld(t *testing.T, raw string, caps []string, sharedBy map[string]int) string {
	t.Helper()
	var e apiclient.CardException
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := needsYouItem(e, false, sharedBy).Render(components.WithCapabilities(context.Background(), caps), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// before reports whether a appears in body, and before b.
func before(body, a, b string) bool {
	i, j := strings.Index(body, a), strings.Index(body, b)
	return i >= 0 && j >= 0 && i < j
}

// Design book page 03: what one approval changes is read before the
// answer, Approve once and Reject are this answer's, and a lasting Card
// change stands apart. Every gate is the one it was.
func TestNeedsYouSaysWhatApproveOnceChangesBeforeTheAnswer(t *testing.T) {
	const perCall = `{"id":"exc-1","proposal_id":"tc-1","subject":"orders-agent","action":"refund.create","status":"held",
		"breaches":[{"mandate_id":"card_retail_024","outcome":"per_action_exceeded","quantity":"sum(amount)","limit":15000,"draw":18000,"unit":"EUR","scale":2}]}`
	body := renderHeld(t, perCall, nil, nil)
	if !before(body, `class="ny-consequence"`, `>Approve once</button>`) {
		t.Error("the consequence isn't read before Approve once")
	}
	if !before(body, `class="ny-decide"`, `>Reject</button>`) || !before(body, `>Approve once</button>`, `>Reject</button>`) {
		t.Error("Approve once and Reject aren't this answer's group, in that order")
	}
	if !before(body, `>Reject</button>`, `class="ny-lasting"`) || !before(body, `class="ny-lasting"`, `>Revise the Card</button>`) {
		t.Error("Revise the Card isn't apart from this answer")
	}
	if strings.Count(body, "Approve once lets this one call past what you were shown") != 1 {
		t.Error("the consequence should be said once: above the answer, not again under How approving works")
	}
	if !strings.Contains(body, "KIFF approval links always go to app.kiff.dev") {
		t.Error("How approving works lost its link-origin line")
	}

	// A role that can't answer holds: no Approve once, no Reject, and the
	// consequence stays under How approving works.
	manager := renderHeld(t, perCall, []string{"cards.manage"}, nil)
	if strings.Contains(manager, `class="ny-consequence"`) || strings.Contains(manager, ">Approve once</button>") || strings.Contains(manager, ">Reject</button>") {
		t.Error("a role without holds.answer is offered an answer")
	}
	if !strings.Contains(manager, "Approve once lets this one call past what you were shown") || !strings.Contains(manager, ">Revise the Card</button>") {
		t.Error("a Card manager loses the consequence or the revision")
	}
	// A role that answers but doesn't manage Cards: no lasting change.
	answerer := renderHeld(t, perCall, []string{"holds.answer"}, nil)
	if strings.Contains(answerer, `class="ny-lasting"`) || !strings.Contains(answerer, ">Approve once</button>") {
		t.Error("an answerer is offered a Card change, or loses Approve once")
	}
	viewer := renderHeld(t, perCall, []string{"holds.read"}, nil)
	if !strings.Contains(viewer, "Your role can see held calls but not answer them.") {
		t.Error("a viewer lost the role line")
	}

	// Past a total: Approve once isn't offered (KIFF's gate), the lasting
	// change is extra room, and the consequence is under How approving works.
	const total = `{"id":"exc-2","proposal_id":"tc-2","subject":"orders-agent","action":"refund.create","status":"held",
		"breaches":[{"mandate_id":"card_retail_024","outcome":"limit_reached","quantity":"sum(amount)","limit":200000,"used":190000,"draw":18000,"unit":"EUR","scale":2}]}`
	past := renderHeld(t, total, nil, nil)
	if strings.Contains(past, `class="ny-consequence"`) || strings.Contains(past, ">Approve once</button>") {
		t.Error("Approve once offered past a total")
	}
	if !before(past, `class="ny-lasting"`, "Review extra room") || !strings.Contains(past, ">Reject</button>") {
		t.Error("past a total: extra room or Reject missing")
	}
	// KIFF's own answer wins over the breach rule: can_approve_once false.
	closed := renderHeld(t, strings.Replace(perCall, `"status":"held"`, `"status":"held","can_approve_once":false`, 1), nil, nil)
	if strings.Contains(closed, ">Approve once</button>") || strings.Contains(closed, `class="ny-consequence"`) {
		t.Error("Approve once offered where KIFF says it can't be")
	}

	// A next step is a refusal beside Reject, never a lasting change.
	steps := renderHeld(t, strings.Replace(perCall, `"status":"held"`, `"status":"held","next_steps":["return_first"]`, 1), nil, nil)
	if !before(steps, `class="ny-decide"`, `name="next_step" value="return_first"`) || !before(steps, `value="return_first"`, `class="ny-lasting"`) {
		t.Error("a next step isn't in this answer's group")
	}

	// Shared Cards: the note stays, after the answers.
	shared := renderHeld(t, perCall, nil, map[string]int{"card_retail_024": 3})
	if note := sharedCardsNote(mustException(t, perCall), map[string]int{"card_retail_024": 3}); note != "" && !before(shared, `class="ny-answers"`, note) {
		t.Errorf("the shared-Card note moved or went: %q", note)
	}

	// Approved with no room: its own warning and Reject, untouched.
	room := renderHeld(t, strings.Replace(total, `"status":"held"`, `"status":"approved_no_room"`, 1), nil, nil)
	if !strings.Contains(room, "Approved once, but the Card has no room left. Nothing was sent.") || strings.Contains(room, `class="ny-consequence"`) {
		t.Error("approved with no room changed")
	}

	// Missing units: the warning is still said before the answer.
	unread := renderHeld(t, strings.Replace(perCall, `,"unit":"EUR","scale":2`, `,"unit_unavailable":true`, 1), nil, nil)
	if !before(unread, "The currency and decimal places couldn't be read", `class="ny-consequence"`) {
		t.Error("the unread-units warning is missing, or comes after the answer")
	}
}

func mustException(t *testing.T, raw string) apiclient.CardException {
	t.Helper()
	var e apiclient.CardException
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// Design book page 04: the action is read with the agent that called it,
// and KIFF's answer, the tool's result and the receipt each keep a column.
// A missing tool result stays unknown.
func TestActivityReadsTheActionWithItsAgentAndKeepsTheToolApart(t *testing.T) {
	at := time.Date(2026, 12, 18, 14, 26, 0, 0, time.UTC)
	ok := apiclient.ActivityCall{ProposalDecision: apiclient.ProposalDecision{ProposalID: "p-ok", ActorID: "orders-agent", ActionName: "credit.issue", Outcome: "allowed", CreatedAt: at, ReceiptTraceID: "tr-1"}}
	ok.ToolOutcome = &apiclient.ToolOutcome{Status: "refused_by_tool", At: at}
	unknown := apiclient.ActivityCall{ProposalDecision: apiclient.ProposalDecision{ProposalID: "p-unk", ActorID: "stock-agent", ActionName: "stock.update", Outcome: "allowed", CreatedAt: at}}
	v := ActivityView{Rows: JoinActivity([]apiclient.ActivityCall{ok, unknown}, nil), Now: at}
	v.Counts.All, v.Shown = 2, 2
	var b bytes.Buffer
	if err := Activity(v).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	body := b.String()
	if !strings.Contains(body, "<span>Action / agent</span><span>Amount</span><span>KIFF and you</span><span>Tool result</span><span>Receipt</span>") {
		t.Error("the columns aren't action / agent, amount, KIFF's answer, the tool's result, the receipt")
	}
	if !before(body, `<span class="act-call">credit.issue</span>`, `<span class="act-agent">orders-agent</span>`) || !before(body, `class="act-what"`, `class="act-call"`) {
		t.Error("the action isn't stacked over its agent")
	}
	if !before(body, `<span class="act-agent">orders-agent</span>`, `class="act-tool is-warn"`) {
		t.Error("the failed tool result isn't its own warned column")
	}
	if !strings.Contains(body, "Allowed means the call passed its Card check. The tool can still fail.") {
		t.Error("the allowed note is missing")
	}
	if !strings.Contains(body, `<span class="act-tool">—</span>`) {
		t.Error("a missing tool result isn't left unknown")
	}
	// No calls: no note about calls.
	var e bytes.Buffer
	if err := Activity(ActivityView{Now: at}).Render(context.Background(), &e); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.String(), "Allowed means") {
		t.Error("the allowed note shows with no calls")
	}
}

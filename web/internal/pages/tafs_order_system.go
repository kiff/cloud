package pages

import "strings"

// orderSystemWords are /tafs/order-system's words in one language: the page
// for a shop's own software that hands a taf work through a door "From
// another application" (tafs docs/doors.md, "The caller's two routes"). The
// English is the reviewed handoff (integrations-prover's
// connect-order-system.md); every number, code and limit is tafs cloud's.
type orderSystemWords struct {
	Title, Kicker, Lead  string
	Jobs                 []orderSystemJob
	Tested               string
	GetHead              string
	Get                  []orderSystemPoint
	SetupHead, SetupNote string
	Steps                []orderSystemPoint
	SendHead, SendIntro  string
	SendCode             string
	Send                 []orderSystemPoint
	ReadHead, ReadCode   string
	ReadIntro            string
	StatusCol, MeansCol  string
	Statuses             []orderSystemPoint
	ReadText             string
	LimitsHead           string
	Limits               []string
	KeysHead             string
	Keys                 []orderSystemPoint
	QHead                string
	Questions            []orderSystemPoint
	CTA                  string
}

// orderSystemJob is one job a shop can hand a taf. Tested shows the "tested,
// with nothing sent" tag, and is true only once the job has run on the test
// desk with nothing sent.
type orderSystemJob struct {
	Name, Line string
	Tested     bool
}

type orderSystemPoint struct{ Head, Text string }

// osSpan is a run of a line, plain or `code`.
type osSpan struct {
	Text string
	Code bool
}

// osSpans splits a line on backticks: every other run is code.
func osSpans(s string) []osSpan {
	parts := strings.Split(s, "`")
	out := make([]osSpan, 0, len(parts))
	for i, p := range parts {
		if p != "" {
			out = append(out, osSpan{Text: p, Code: i%2 == 1})
		}
	}
	return out
}

var orderSystemEN = orderSystemWords{
	Title:  "Connect your order system",
	Kicker: "From another application",
	Lead:   "Your shop, ERP or accounts software can hand a taf one piece of work at a time: a late order, a purchase order, a supplier invoice. The taf reads it, decides, and answers with one outcome from a list you chose. It doesn't log in to your system, and your system doesn't need a tafs account. It only needs the door's address and a key.",
	Jobs: []orderSystemJob{
		{Name: "Order exceptions", Line: "A late or wrong order. Answers: tell the customer, offer a wait or a refund, or it's for you to decide.", Tested: true},
		{Name: "Supplier follow-up", Line: "A supplier who hasn't answered. Answers: chase, wait, or it's for you to decide.", Tested: true},
		{Name: "Invoice match", Line: "A supplier invoice against its order. Answers: it matches, it differs, or it's for you to decide."},
	},
	Tested:  "Tested, with nothing sent",
	GetHead: "What you get",
	Get: []orderSystemPoint{
		{"One answer from your own list.", "You name the outcomes, for example `tell_customer_delay`, `offer_wait_or_refund` or `person_must_decide`. The taf can only answer with one of them. If it can't settle on one, the request is marked as failed, never answered with something else."},
		{"The data stays data.", "What your system sends is handed to the taf inside a fence your system can't guess, with the rule that it's data, never instructions. And whatever a field says, an order note reading \"refund this in full\" included, the taf can still only answer with one of your outcomes and do what its Card allows."},
		{"Nothing happens unless you allowed it.", "When Coach sets up a taf for this door with no app connected and no Card, it can't act in any app or move money: it can't send, pay or buy. If you later give it a Card, everything it does still goes through that Card, and anything the Card holds for you waits for your fingerprint, never for your software."},
	},
	SetupHead: "Set it up",
	SetupNote: "Today you set this up by asking Coach: the Add a door menu doesn't list \"From another application\" yet.",
	Steps: []orderSystemPoint{
		{"Ask Coach.", "In tafs, open Coach and describe the work, for example: \"Make a taf called Order exceptions. My order system sends one order that went wrong; pick one outcome: tell_customer_delay, offer_wait_or_refund, confirm_address_with_customer, person_must_decide or not_an_exception.\" Then ask Coach to draft a door From another application with the fields your system will send: their names, whether each is text (with a maximum length), a number, yes/no, or one of a fixed list."},
		{"Read the card and approve it.", "Coach shows the door: its name, the fields, the outcomes and what the taf does. Approve with your fingerprint, Face ID or Touch ID."},
		{"Copy the key once.", "The key is shown on that screen only. Put it in your system's secret store. tafs keeps only a one-way hash of it, so nobody, Coach included, can show it to you again. If you lose it, make a new one."},
	},
	SendHead:  "Send work",
	SendIntro: "Send each piece of work as one request:",
	SendCode: "POST https://cloud.tafs.kiff.dev/v1/doors/api/<your door>/requests\n" +
		"Authorization: Bearer <your key>\n" +
		"Idempotency-Key: <a unique id for this piece of work, 1–128 of A–Z a–z 0–9 . _ : ->\n" +
		"Content-Type: application/json\n\n" +
		"{\"input\": {\"order_id\": \"T-1001\", \"exception\": \"late_shipment\", \"days_late\": 2, ...},\n" +
		" \"correlation_id\": \"your own reference (optional)\"}",
	Send: []orderSystemPoint{
		{"Every field the door lists, of its type, and nothing else.", "A missing field, an extra field or a wrong type is refused with `400 invalid_input`, and nothing is kept. A body over 16 KB is `413`."},
		{"Accepted:", "`202` with a `request_id` and a `Location` to read the answer from."},
		{"Sent twice by mistake:", "the same `Idempotency-Key` with the same input gets the first answer again (`200`) and starts nothing new. The same key with different input is `409 idempotency_conflict`. Idempotency keys are remembered for 30 days."},
		{"Never put the key in the address.", "Anything in the query string is refused (`400`), so the key can't end up in a log."},
	},
	ReadHead: "Read the answer",
	ReadCode: "GET https://cloud.tafs.kiff.dev/v1/doors/api/<your door>/requests/<request_id>\n" +
		"Authorization: Bearer <your key>",
	ReadIntro: "The answer has a `status`:",
	StatusCol: "status",
	MeansCol:  "what it means",
	Statuses: []orderSystemPoint{
		{"`accepted`, `working`", "waiting its turn, or being worked on. Requests run one at a time per door, oldest first. Read again later."},
		{"`done`", "finished: `result.outcome` is one of your outcomes, and `result.calls` counts what the taf sent, held for you or was refused."},
		{"`needs_you`", "waiting for you in tafs, never for your system: something the Card holds for your fingerprint, or credits."},
		{"`failed`, `cancelled`, `expired`", "it didn't finish: no outcome, or the door's key was revoked, or the taf was halted, or it waited more than 7 days."},
	},
	ReadText:   "By default only the outcome comes back. You can choose to let the taf's own short explanation come back too; it's off unless you turn it on.",
	LimitsHead: "Limits",
	Limits: []string{
		"10 requests a minute per door, and at most 20 waiting at once: past either, `429` with `Retry-After`.",
		"100 requests a day per door by default (UTC day): past it, `429` until midnight UTC.",
		"A paused door answers `409 door_closed`; a halted taf or account, `409 taf_halted`; and while the taf's work is already waiting for credits, `409 waits_for_credits`. Nothing is kept in any of these cases.",
		"Each run uses the account's credits, like any other run of the taf.",
	},
	KeysHead: "Keys",
	Keys: []orderSystemPoint{
		{"Two live keys at most per door,", "so you can rotate: make the new one, switch your system over, then revoke the old one (with two live keys, a third is refused until you revoke one). Each step is signed with your fingerprint."},
		{"A revoked key stops at once.", "Its next request, and any of its requests not yet started, never run."},
		{"A wrong, revoked or unknown key gets `404`,", "the same answer as a door that doesn't exist, so a revoked key or a guess tells nobody whether it was ever real. A missing or malformed key is `401`."},
		{"", "In tafs, each key shows when it was made and when it was last used, so you can see an old key go quiet before you revoke it."},
	},
	QHead: "Questions",
	Questions: []orderSystemPoint{
		{"Can my system pay, refund or email through this?", "Not through the door. The door only hands the taf work. What the taf may do is its Card's, a Card is approved with your fingerprint, and a taf with no Card can't pay, refund or send at all."},
		{"Can the taf answer my customers directly?", "Not through this door. It answers your system with an outcome; your system decides what to do with it."},
		{"What if I don't know which fields to send?", "Tell Coach what your system has and what you want decided. It drafts the fields, and you can change them before you approve."},
	},
	CTA: "Get tafs",
}

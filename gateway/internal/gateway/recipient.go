package gateway

import (
	"context"
	"encoding/json"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/gateway/internal/invocation"

	"github.com/kiff/cloud/contract"
)

// A person can open "send them yourself, up to 20 a day" for answers to people
// who wrote in. KIFF holds that to who a send reaches: a tool's RecipientLookup
// names one of the agent's own reads on the same connection that lists the
// mailbox's messages from an address. At the call the gateway makes that read,
// as KIFF and never the agent (a case read: its answer never reaches the agent),
// and tells the decision when the recipient last wrote in, as the mailbox
// received a message its own mail provider vouched for. A Card's opening then
// answers the send only when that's within the Card's own window (api's
// recipientBound); on a Card set to refuse, any other send is refused. A
// recipient that isn't one plain address, a read that fails or is slow, and
// an answer KIFF can't read are all "never wrote in".

// RecipientCheckedParam and RecipientWroteAtParam carry the read to KIFF.
const (
	RecipientCheckedParam = contract.ParamRecipientChecked
	RecipientWroteAtParam = contract.ParamRecipientWroteAt
)

// ReachesUnboundParam marks an irreversible call that can reach someone with
// nothing binding who (reachesUnbound): a count never answers it.
const ReachesUnboundParam = contract.ParamReachesUnbound

// ReachesByParam names the call's one address argument when it's the tool's
// resource argument (addressResource).
const ReachesByParam = contract.ParamReachesBy

// addressResource is t's resource argument when it's the call's one argument
// that may reach someone: a Card that scopes it to listed addresses binds who
// (a door's listed recipient). "" when the resource isn't an address, or the
// call sets another address beside it.
func (t Tool) addressResource(args map[string]any) string {
	if t.ResourceArg == "" || t.ResourcePath != "" {
		return ""
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	if !contract.AddressArg(t.ResourceArg, s.Properties[t.ResourceArg]) {
		return ""
	}
	if anotherAddress(args, RecipientLookup{RecipientArg: t.ResourceArg}, t) {
		return ""
	}
	return t.ResourceArg
}

// boundByRecord says whether a reply is bound by the record it answers: its
// name is a reply (replyVerb), its tool takes no argument that may carry an address, it names a
// resource (a ticket, a thread, a message), and the call sets no address
// anywhere. Who it reaches is that record's own, never something the agent
// writes, and the Card's scope on the resource still applies (a desk's reply
// to its ticket).
func (t Tool) boundByRecord(args map[string]any) bool {
	if !replyVerb(ruleName(t.classedName())) || t.ResourceArg == "" || t.ResourcePath != "" || t.addressArgs() {
		return false
	}
	if r, _ := args[t.ResourceArg].(string); strings.TrimSpace(r) == "" {
		return false
	}
	return !anotherAddress(args, RecipientLookup{RecipientArg: t.ResourceArg}, t)
}

// replyVerb says whether a tool's name (as the rules read it) is a reply:
// reply_ first, after an app's prefix, or last (send_reply). A send_ or a
// forward_ whose resource is where it goes (a channel, a chat) is no reply:
// its resource is the destination, not a record it answers.
func replyVerb(name string) bool {
	return strings.HasPrefix(name, "reply_") || strings.Contains(name, "_reply_") || strings.HasSuffix(name, "_reply")
}

// addressArgs says whether t's schema has an argument that may carry an
// address (contract.AddressArg).
func (t Tool) addressArgs() bool {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	for n, raw := range s.Properties {
		if contract.AddressArg(n, raw) {
			return true
		}
	}
	return false
}

// sendVerbs are the class rule's verbs for a tool that reaches someone.
var sendVerbs = []string{"send_", "reply_", "forward_"}

// reachesUnbound says whether t can reach someone and nothing binds who: it
// takes an argument that may carry an address (contract.AddressArg), or its
// name is a send verb, and it has no recipient lookup and no recipients on
// file (an invoice's send, invoice_ask.go). Such an irreversible call asks
// its owner even on a counted opening.
func (t Tool) reachesUnbound() bool {
	if t.RecipientLookup != nil {
		return false
	}
	if tt, ok := tableEntry(t.App, t.rowName()); ok && tt.invoiceAsk != nil {
		return false
	}
	if t.sendsByName() {
		return true
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	for n, raw := range s.Properties {
		if contract.AddressArg(n, raw) {
			return true
		}
	}
	return false
}

// Reaches is who a tool's calls can reach, as its record says it (gateway.tools.class_reaches) and a Card's lines read it.
type Reaches struct {
	// Sends: what the tool does is send somebody something, whatever its class: that says how hard it is to undo, and not what it does.
	Sends bool `json:"sends,omitempty"`
	// Anyone: nothing binds who, so each call that isn't a plain change asks its owner whatever a Card counts, but on a Card that
	// lists the addresses of By, the tool's one address argument.
	Anyone bool   `json:"anyone,omitempty"`
	By     string `json:"by,omitempty"`
	// Only are the addresses that every call goes to, and nobody else.
	Only []string `json:"only,omitempty"`
}

// reaches is t's Reaches, with nobody on it where no call of t is marked (ReachesUnboundParam).
func (t Tool) reaches(class Class, by string) Reaches {
	if class != ClassIrreversible || t.PersonMaySayRead(class, by) {
		return Reaches{}
	}
	mail, reviewed := contract.MailToolNamed(t.classedName())
	r := Reaches{Sends: reviewed && !mail.Draft || t.sendsByName()}
	if !t.reachesUnbound() || replyVerb(ruleName(t.classedName())) && t.ResourceArg != "" && t.ResourcePath == "" && !t.addressArgs() {
		return r
	}
	if only := t.onlyReaches(); only != nil {
		r.Only = only
		return r
	}
	r.Anyone, r.By = true, t.oneAddressArg()
	return r
}

// sendsByName says that the class rule reads t's name as one that reaches somebody: its words as the rules read them (ruleName:
// sendEmail is send_email), the verb first or after an app's prefix (GMAIL_SEND_EMAIL).
func (t Tool) sendsByName() bool {
	name := ruleName(t.classedName())
	return slices.ContainsFunc(sendVerbs, func(v string) bool { return strings.HasPrefix(name, v) || strings.Contains(name, "_"+v) })
}

// oneAddressArg is t's address resource where it takes no other argument that may carry an address, or "".
func (t Tool) oneAddressArg() string {
	by := t.addressResource(nil)
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	for n, raw := range s.Properties {
		if n != by && contract.AddressArg(n, raw) {
			return ""
		}
	}
	return by
}

// onlyReaches are the addresses that every call of t goes to, or nil: its relay says so, it's a send KIFF read field by field, and it
// takes nothing but the message's own words and files. Where its person has approved the connection, their approval names the same.
// A tool a person runs themselves says nothing of it.
func (t Tool) onlyReaches() []string {
	if t.Mode != ModeRelay || len(t.ReachesOnly) == 0 || contract.ReachesFault(t.ReachesOnly) != "" || len(t.FixedArgs) > 0 && string(t.FixedArgs) != "null" ||
		t.ProfileRevision != nil && !sameAddresses(t.ReachesOnly, t.SignedOnly) {
		return nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	var takes []string
	for name := range s.Properties {
		if name != OperationArg && name != t.IdempotencyArg {
			takes = append(takes, name)
		}
	}
	if len(takes) == 0 || !contract.MailSaysOnly(t.classedName(), takes) {
		return nil
	}
	return t.ReachesOnly
}

// goesToSigned says that this call reaches those addresses alone: its person's approval names them, and the call sends nothing but
// the message's own words and files, whatever t is said to take.
func (t Tool) goesToSigned(args map[string]any) bool {
	if t.ProfileRevision == nil || len(t.SignedOnly) == 0 || t.onlyReaches() == nil || anotherAddress(args, RecipientLookup{}, t) {
		return false
	}
	var sent []string
	for name := range args {
		if name != OperationArg && name != t.IdempotencyArg {
			sent = append(sent, name)
		}
	}
	return contract.MailSaysOnly(t.classedName(), sent)
}

// sameAddresses says that a and b name the same people, in whichever order.
func sameAddresses(a, b []string) bool {
	in := func(of []string) func(string) bool {
		return func(x string) bool { return !slices.ContainsFunc(of, func(y string) bool { return sameAddress(x, y) }) }
	}
	return len(a) > 0 && len(b) > 0 && !slices.ContainsFunc(a, in(b)) && !slices.ContainsFunc(b, in(a))
}

// recipientReadTimeout bounds the read: a slow one is unbound, never waited on.
const recipientReadTimeout = 15 * time.Second

// withRecipient puts what the recipient read says into params, for a send
// whose tool has a recipient lookup. Nothing for any other tool.
func (a *agent) withRecipient(ctx context.Context, t Tool, params map[string]any, callArgs json.RawMessage) {
	if t.RecipientLookup == nil || t.ReadOnly {
		return
	}
	params[RecipientCheckedParam] = true
	params[RecipientWroteAtParam] = ""
	if at := a.recipientWroteAt(ctx, t, callArgs); !at.IsZero() {
		params[RecipientWroteAtParam] = at.UTC().Format(time.RFC3339)
	}
}

// recipientWroteAt is when the call's one recipient last wrote in, or zero.
func (a *agent) recipientWroteAt(ctx context.Context, t Tool, callArgs json.RawMessage) time.Time {
	l := *t.RecipientLookup
	var args map[string]any
	if json.Unmarshal(callArgs, &args) != nil {
		return time.Time{}
	}
	to, ok := plainAddress(args[l.RecipientArg])
	if !ok || othersSet(args, l.Others) || anotherAddress(args, l, t) {
		return time.Time{}
	}
	read, err := a.tool(ctx, l.Tool)
	if err != nil || !read.ReadOnly || read.UpstreamURL != t.UpstreamURL || read.Mode != t.Mode || read.Audience != t.Audience {
		return time.Time{}
	}
	// A read with a lookup of its own could loop back here (readAmount).
	if read.AmountLookup != nil || read.UnitLookup != nil || read.RecipientLookup != nil {
		return time.Time{}
	}
	in := lookupArgs(read, t, UnitLookup{Argument: l.Argument}, to, callArgs)
	delete(in, l.RecipientArg)
	for k, v := range l.Fixed {
		in[k] = v
	}
	in[l.Argument] = to
	body, _ := json.Marshal(in)
	rctx, cancel := context.WithTimeout(withCaseRead(ctx), recipientReadTimeout)
	defer cancel()
	out, _, err := a.callTool(rctx, read.Name, body)
	if err != nil || rctx.Err() != nil {
		return time.Time{}
	}
	return wroteIn(out, l, to)
}

// othersSet says whether the call sets any of the send's other arguments that
// reach someone (cc, bcc…): then it's never bound, whoever is in its one
// recipient.
func othersSet(args map[string]any, others []string) bool {
	for _, o := range others {
		switch v := args[o].(type) {
		case nil:
		case string:
			if strings.TrimSpace(v) != "" {
				return true
			}
		case []any:
			if len(v) > 0 {
				return true
			}
		case map[string]any:
			if len(v) > 0 {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// anotherAddress says whether the call sets any argument besides its one
// recipient that may reach someone (contract.AddressArg), declared by the
// send's schema or not: a call can carry an argument its tool doesn't list.
func anotherAddress(args map[string]any, l RecipientLookup, t Tool) bool {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(t.InputSchema, &s)
	for name, v := range args {
		if name == l.RecipientArg || name == OperationArg || name == t.IdempotencyArg {
			continue
		}
		if contract.AddressArg(name, s.Properties[name]) && othersSet(map[string]any{name: v}, []string{name}) {
			return true
		}
		if nestedAddress(v, 0) {
			return true
		}
	}
	return false
}

// nestedAddress says whether v, an argument's value, holds an address-like
// field anywhere inside it (options.cc, message.bcc) that's set.
func nestedAddress(v any, depth int) bool {
	if depth > 8 {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if contract.AddressArg(k, nil) && othersSet(map[string]any{k: c}, []string{k}) {
				return true
			}
			if nestedAddress(c, depth+1) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if nestedAddress(c, depth+1) {
				return true
			}
		}
	}
	return false
}

// plainAddress is v as one plain address ("ana@example.com"): never a list, a
// display name, or anything net/mail reads otherwise.
func plainAddress(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || s == "" || strings.TrimSpace(s) != s || strings.ContainsAny(s, ",;<>\"()") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return "", false
	}
	return s, true
}

// sameAddress compares two addresses as mail does: the local part exactly,
// the domain in any case.
func sameAddress(a, b string) bool {
	ai, bi := strings.LastIndexByte(a, '@'), strings.LastIndexByte(b, '@')
	return ai > 0 && bi > 0 && a[:ai] == b[:bi] && strings.EqualFold(a[ai+1:], b[bi+1:])
}

// wroteIn is the latest time the mailbox received a message from to that its
// provider vouched for, in the read's answer, or zero. A message only to that
// address (one the taf sent) never counts: KIFF compares the From itself.
func wroteIn(raw json.RawMessage, l RecipientLookup, to string) time.Time {
	var res struct {
		IsError bool                       `json:"isError"`
		Meta    map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(raw, &res) != nil || res.IsError {
		return time.Time{}
	}
	if m, ok := res.Meta[MetaKey]; ok {
		var c Call
		if json.Unmarshal(m, &c) != nil || c.State != string(invocation.StateForwarded) {
			return time.Time{}
		}
	}
	var latest time.Time
	for _, d := range resultDocs(raw) {
		doc, ok := d.(map[string]any)
		if !ok {
			continue
		}
		items, ok := lookupPath(doc, l.Items)
		if !ok {
			continue
		}
		list, ok := items.([]any)
		if !ok {
			continue
		}
		for _, it := range list {
			msg, ok := it.(map[string]any)
			if !ok {
				continue
			}
			from, _ := lookupPath(msg, l.From)
			fs, _ := from.(string)
			if a, ok := plainAddress(fs); !ok || !sameAddress(a, to) {
				continue
			}
			if v, _ := lookupPath(msg, l.Authenticated); v != true {
				continue
			}
			r, _ := lookupPath(msg, l.Received)
			rs, _ := r.(string)
			at, err := time.Parse(time.RFC3339, rs)
			if err == nil && at.After(latest) {
				latest = at
			}
		}
	}
	return latest
}

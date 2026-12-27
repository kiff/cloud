package contract

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// MailTool is where a mail tool keeps each part of its message, as somebody read it in the vendor's reference. A field of the
// tool's that isn't here is one nobody read: whoever draws a message, or says who it reaches, stops there.
type MailTool struct {
	To, Cc, Bcc []string // each one address or a list of them
	From        string   // the address it sends as, when the call names one
	Subject     string
	Body        string
	Attachment  string
	HTML        string // a flag: the body is HTML, sent as written
	Signature   string // a flag: the mailbox's signature is added below
	Thread      string // the thread it answers, by id
	Draft       bool   // it saves a draft and sends nothing
	// Quiet are arguments that change nothing the owner reads, at the
	// values listed; at any other value, nothing is said of the message.
	Quiet map[string]string
}

// mailTools are the mail sends KIFF knows field by field, by the vendor's own tool name.
var mailTools = map[string]MailTool{
	"GMAIL_SEND_EMAIL": {To: []string{"recipient_email", "extra_recipients"}, Cc: []string{"cc"}, Bcc: []string{"bcc"},
		From: "from_email", Subject: "subject", Body: "body", Attachment: "attachment", HTML: "is_html", Signature: "include_signature",
		Quiet: map[string]string{"user_id": "me"}},
	"GMAIL_REPLY_TO_THREAD": {To: []string{"recipient_email", "extra_recipients"}, Cc: []string{"cc"}, Bcc: []string{"bcc"},
		Body: "message_body", Attachment: "attachment", HTML: "is_html", Signature: "include_signature", Thread: "thread_id",
		Quiet: map[string]string{"user_id": "me"}},
	"GMAIL_CREATE_EMAIL_DRAFT": {To: []string{"recipient_email", "extra_recipients"}, Cc: []string{"cc"}, Bcc: []string{"bcc"},
		Subject: "subject", Body: "body", Attachment: "attachment", HTML: "is_html", Signature: "include_signature", Thread: "thread_id",
		Draft: true, Quiet: map[string]string{"user_id": "me"}},
	"OUTLOOK_SEND_EMAIL": {To: []string{"to"}, Cc: []string{"cc_emails"}, Bcc: []string{"bcc_emails"},
		From: "from_address", Subject: "subject", Body: "body", Attachment: "attachment", HTML: "is_html",
		Quiet: map[string]string{"user_id": "me", "save_to_sent_items": "true"}},
	"OUTLOOK_CREATE_DRAFT": {To: []string{"to_recipients"}, Cc: []string{"cc_recipients"}, Bcc: []string{"bcc_recipients"},
		Subject: "subject", Body: "body", Attachment: "attachment", HTML: "is_html", Draft: true,
		Quiet: map[string]string{"user_id": "me"}},
}

// MailToolNamed is the mail tool of that name, in capitals or not.
func MailToolNamed(tool string) (MailTool, bool) {
	t, ok := mailTools[strings.ToUpper(strings.TrimSpace(tool))]
	return t, ok
}

// MostReached is how many addresses a line may name.
const MostReached = 10

// plainAddress is one address and nothing beside it, in letters nobody can take for others.
var plainAddress = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]{1,64}@[A-Za-z0-9-]{1,63}(\.[A-Za-z0-9-]{1,63})+$`)

// PlainAddress says whether s is one email address as a line can name it.
func PlainAddress(s string) bool { return len(s) <= 254 && plainAddress.MatchString(s) }

// MailReaches is everybody a message of tool's can reach, by address, where that's settled before any call: fixed is what the
// connection sends on every one, by the tool's own argument, and sets are the arguments left to the agent. Nil wherever it
// isn't settled, and then a line says what the tool can do: a tool nobody read, a draft (another tool may change who it goes
// to before it's sent), no recipient fixed, an argument left to the
// agent that isn't the message's own words or files (so a recipient, a copy, a reply-to, a sender, a thread), and any
// argument that isn't in the tool's reviewed list.
func MailReaches(tool string, fixed map[string]json.RawMessage, sets []string) []string {
	t, ok := MailToolNamed(tool)
	if !ok || t.Draft {
		return nil
	}
	own := []string{t.Subject, t.Body, t.Attachment, t.HTML, t.Signature}
	for _, a := range sets {
		if a == "" || !slices.Contains(own, a) {
			return nil
		}
	}
	who := slices.Concat(t.To, t.Cc, t.Bcc)
	for a, v := range fixed {
		if want, quiet := t.Quiet[a]; quiet {
			if strings.Trim(strings.TrimSpace(string(v)), `"`) != want {
				return nil
			}
			continue
		}
		if a == "" || !slices.Contains(who, a) && !slices.Contains(own, a) && a != t.From && a != t.Thread {
			return nil
		}
	}
	var out []string
	for i, a := range who {
		some, ok := addressesIn(fixed[a])
		if !ok {
			return nil
		}
		for _, one := range some {
			if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, one) }) {
				out = append(out, one)
			}
		}
		if i == len(t.To)-1 && len(out) == 0 {
			return nil // nobody it goes to, so the vendor or a thread says who
		}
	}
	if len(out) > MostReached {
		return nil
	}
	return out
}

// addressesIn are v's addresses, one or a list; false where something in it isn't one.
func addressesIn(v json.RawMessage) ([]string, bool) {
	var list []string
	switch strings.TrimSpace(string(v)) {
	case "", "null", `""`, "[]":
		return nil, true
	}
	if one := ""; json.Unmarshal(v, &one) == nil {
		list = []string{one}
	} else if json.Unmarshal(v, &list) != nil {
		return nil, false
	}
	return list, !slices.ContainsFunc(list, func(s string) bool { return !PlainAddress(s) })
}

package handlers

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/kiff/cloud/api/internal/cardwords"

	"github.com/kiff/cloud/contract"
)

// A held mail send in its parts, so the card shows the message as it will
// leave (To, Subject, the body) and the owner answers Send or Change on
// that, never on the taf's account of it. Every part is drawn from the held
// call's own arguments, the ones the gateway sends on approval.
//
// The view's mail is there only when the whole call can be drawn: a tool
// of contract.MailTool's list, a To (the call's own, or the one its owner
// approved with the connection), and no argument this file doesn't name. Anything else (a
// tool not listed, a forward whose message isn't in the call, a reply whose
// recipient is the thread's, an argument a vendor added, a mailbox other
// than the owner's own) leaves mail out, and the apps show details and
// reason_text as before. A part that is there is never guessed at.

// heldMail is a held call's message in parts, or nil when it can't all be
// drawn:
//
// only are the addresses it goes to where its connection fixes them and the call names nobody (mandate.Request.ReachesOnly).
//
//	{to: [...], cc: [...], bcc: [...], from, subject, body, format: "text"|"html",
//	 attachments: [{name, mimetype, s3key, size}], signature: true, reply: true, draft: true}
//
// Addresses read as the string the vendor gets (cardwords.Escaped), so a
// look-alike letter is shown escaped. The subject and the body keep their
// words, with direction marks taken out; the body keeps its line breaks.
// Lists, the subject and from are left out when the call has none.
func heldMail(tool string, args json.RawMessage, only []string) map[string]any {
	spec, ok := contract.MailToolNamed(tool)
	if !ok || len(args) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return nil
	}
	named := map[string]bool{}
	for _, k := range append(append(append([]string{}, spec.To...), spec.Cc...), spec.Bcc...) {
		named[k] = true
	}
	for _, k := range []string{spec.From, spec.Subject, spec.Body, spec.Attachment, spec.HTML, spec.Signature, spec.Thread} {
		if k != "" {
			named[k] = true
		}
	}
	// The gateway's own arguments are said elsewhere, as in details.
	for _, k := range []string{contract.OperationArg, "kiff_reason", "kiff_about"} {
		named[k] = true
	}
	// Every other argument is checked whatever it holds: a quiet one must
	// hold its listed value (save_to_sent_items: false is a mail that never
	// shows in Sent), and one this file doesn't name must be absent or null.
	for k, raw := range m {
		if named[k] {
			continue
		}
		want, isQuiet := spec.Quiet[k]
		switch {
		case isQuiet && argumentText(raw) == want:
		case !isQuiet && strings.TrimSpace(string(raw)) == "null":
		default:
			return nil
		}
	}
	out := map[string]any{}
	for part, keys := range map[string][]string{"to": spec.To, "cc": spec.Cc, "bcc": spec.Bcc} {
		list, ok := addresses(m, keys)
		if !ok {
			return nil
		}
		if len(list) > 0 {
			out[part] = list
		}
	}
	if len(only) > 0 {
		if len(out) > 0 {
			return nil // it names somebody beside them: who gets it isn't theirs alone
		}
		to := make([]string, len(only))
		for i, a := range only {
			to[i] = cardwords.Escaped(a)
		}
		out["to"] = to
	}
	if out["to"] == nil {
		return nil // a reply to the thread's sender: KIFF can't say who that is
	}
	if spec.From != "" && !empty(m[spec.From]) {
		from, ok := oneAddress(m[spec.From])
		if !ok {
			return nil
		}
		out["from"] = from
	}
	if spec.Subject != "" && !empty(m[spec.Subject]) {
		s, ok := text(m[spec.Subject])
		if !ok {
			return nil
		}
		out["subject"] = visible(s) // one line
	}
	body := ""
	if !empty(m[spec.Body]) {
		s, ok := text(m[spec.Body])
		if !ok {
			return nil
		}
		body = bodyText(s)
	}
	out["body"] = body
	out["format"] = "text"
	for flag, key := range map[string]string{"format": spec.HTML, "signature": spec.Signature} {
		if key == "" || empty(m[key]) {
			continue
		}
		var on bool
		if json.Unmarshal(m[key], &on) != nil {
			return nil
		}
		switch {
		case flag == "format" && on:
			out["format"] = "html" // shown as written, never rendered
		case flag == "signature" && on:
			out["signature"] = true
		}
	}
	if spec.Attachment != "" && !empty(m[spec.Attachment]) {
		files, ok := attachments(m[spec.Attachment])
		if !ok {
			return nil
		}
		out["attachments"] = files
	}
	if spec.Thread != "" && !empty(m[spec.Thread]) {
		out["reply"] = true
	}
	if spec.Draft {
		out["draft"] = true
	}
	return out
}

// empty is an argument that says nothing: absent, null, "", [], {} or false.
func empty(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", `""`, "[]", "{}", "false":
		return true
	}
	return false
}

// text is a string argument, false for any other kind.
func text(raw json.RawMessage) (string, bool) {
	var s string
	return s, json.Unmarshal(raw, &s) == nil
}

// oneAddress is one address, escaped as KIFF matches it.
func oneAddress(raw json.RawMessage) (string, bool) {
	s, ok := text(raw)
	s = strings.TrimSpace(s)
	if !ok || s == "" {
		return "", false
	}
	return cardwords.Escaped(s), true
}

// addresses is every address under keys, in their order: each argument one
// address or a list of them. Anything else can't be drawn.
func addresses(m map[string]json.RawMessage, keys []string) ([]string, bool) {
	out := []string{}
	for _, k := range keys {
		raw := m[k]
		if empty(raw) {
			continue
		}
		if a, ok := oneAddress(raw); ok {
			out = append(out, a)
			continue
		}
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return nil, false
		}
		for _, item := range list {
			a, ok := oneAddress(item)
			if !ok {
				return nil, false
			}
			out = append(out, a)
		}
	}
	return out, true
}

// attachmentFields are the fields of a file in a mail call, as the call
// writes them: name is the call's own label for the file, never read from
// it; s3key is the file the mail app actually attaches.
var attachmentFields = map[string]bool{"name": true, "mimetype": true, "s3key": true, "size": true}

// attachments is one file or a list of them, each drawn with every field the
// call gives, as written. A file without a name or a reference, or with a
// field not listed above, can't be drawn.
func attachments(raw json.RawMessage) ([]map[string]any, bool) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	out := []map[string]any{}
	for _, item := range list {
		var f map[string]json.RawMessage
		if json.Unmarshal(item, &f) != nil {
			return nil, false
		}
		file := map[string]any{}
		for k, v := range f {
			if !attachmentFields[k] {
				return nil, false
			}
			if empty(v) && k != "size" {
				continue
			}
			if k == "size" {
				if !empty(v) {
					file[k] = argumentText(v)
				}
				continue
			}
			s, ok := text(v)
			if !ok {
				return nil, false
			}
			file[k] = visible(s)
		}
		if file["name"] == nil || file["s3key"] == nil {
			return nil, false
		}
		out = append(out, file)
	}
	return out, len(out) > 0
}

// bodyText is a body as the card draws it: its own line breaks and tabs
// kept, a carriage return dropped, any direction mark taken out (so a name
// can't reorder what's beside it), and any other control character a space.
func bodyText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
		case (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C:
		case unicode.IsControl(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

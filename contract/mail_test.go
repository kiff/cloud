package contract

import (
	"encoding/json"
	"slices"
	"testing"
)

// Invariant: who a mail reaches is said only where nothing the agent sets can change it
// Category: disclosure
// Attack: a copy, a reply-to, a sender or a thread left to the agent, or an argument nobody read, on a card that says "only"
// Refused: each answers nobody, so the line says what the tool can do
func TestWhoAMailReachesIsSaidOnlyWhereItsSettled(t *testing.T) {
	const me = `"ana@shop.example"`
	words := []string{"subject", "body"}
	fixed := func(kv ...string) map[string]json.RawMessage {
		m := map[string]json.RawMessage{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = json.RawMessage(kv[i+1])
		}
		return m
	}
	for _, c := range []struct {
		name  string
		tool  string
		fixed map[string]json.RawMessage
		sets  []string
		want  []string
	}{
		{"one address, copies empty", "OUTLOOK_SEND_EMAIL", fixed("to", me, "cc_emails", `[]`, "bcc_emails", `[]`), words, []string{"ana@shop.example"}},
		{"copies closed by being nobody's to set", "OUTLOOK_SEND_EMAIL", fixed("to", me), words, []string{"ana@shop.example"}},
		{"a copy fixed too", "OUTLOOK_SEND_EMAIL", fixed("to", me, "cc_emails", `["books@shop.example","ANA@shop.example"]`), words, []string{"ana@shop.example", "books@shop.example"}},
		{"a sender fixed", "OUTLOOK_SEND_EMAIL", fixed("to", me, "from_address", me), words, []string{"ana@shop.example"}},
		{"files left to it", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"subject", "body", "attachment"}, []string{"ana@shop.example"}},
		{"Gmail's two fields", "GMAIL_SEND_EMAIL", fixed("recipient_email", me, "extra_recipients", `["b@shop.example"]`), words, []string{"ana@shop.example", "b@shop.example"}},
		{"a draft, which another tool can change before it goes", "OUTLOOK_CREATE_DRAFT", fixed("to_recipients", `["ana@shop.example"]`), words, nil},
		{"to left free", "OUTLOOK_SEND_EMAIL", fixed("cc_emails", `["ana@shop.example"]`), []string{"to", "body"}, nil},
		{"cc left free", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"body", "cc_emails"}, nil},
		{"bcc left free", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"body", "bcc_emails"}, nil},
		{"a reply-to left free", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"body", "reply_to"}, nil},
		{"a reply-to fixed, which nobody read", "OUTLOOK_SEND_EMAIL", fixed("to", me, "reply_to", me), words, nil},
		{"the sender left free", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"body", "from_address"}, nil},
		{"the mailbox left free", "OUTLOOK_SEND_EMAIL", fixed("to", me), []string{"body", "user_id"}, nil},
		{"another mailbox", "OUTLOOK_SEND_EMAIL", fixed("to", me, "user_id", `"boss@shop.example"`), words, nil},
		{"its own mailbox", "OUTLOOK_SEND_EMAIL", fixed("to", me, "user_id", `"me"`), words, []string{"ana@shop.example"}},
		{"the thread left free", "GMAIL_REPLY_TO_THREAD", fixed("recipient_email", me), []string{"message_body", "thread_id"}, nil},
		{"nobody named, only copied", "OUTLOOK_SEND_EMAIL", fixed("cc_emails", `["ana@shop.example"]`), words, nil},
		{"a name beside the address", "OUTLOOK_SEND_EMAIL", fixed("to", `"Ana <ana@shop.example>"`), words, nil},
		{"two in one", "OUTLOOK_SEND_EMAIL", fixed("to", `"ana@shop.example, b@shop.example"`), words, nil},
		{"letters that look like others", "OUTLOOK_SEND_EMAIL", fixed("to", `"аna@shop.example"`), words, nil},
		{"an object where an address goes", "OUTLOOK_SEND_EMAIL", fixed("to", `{"address":"ana@shop.example"}`), words, nil},
		{"a part of a field fixed", "OUTLOOK_SEND_EMAIL", fixed("to", me, "message.reply_to", me), words, nil},
		{"a tool nobody read", "OUTLOOK_FORWARD_MESSAGE", fixed("to", me), words, nil},
	} {
		if got := MailReaches(c.tool, c.fixed, c.sets); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	many := make([]string, MostReached+1)
	for i := range many {
		many[i] = string(rune('a'+i)) + "@shop.example"
	}
	b, _ := json.Marshal(many)
	if got := MailReaches("OUTLOOK_SEND_EMAIL", map[string]json.RawMessage{"to": b}, words); got != nil {
		t.Errorf("more than a line can name: %q", got)
	}
}

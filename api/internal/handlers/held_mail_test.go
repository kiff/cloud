package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

func mailOf(t *testing.T, tool string, args map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return heldMail(tool, raw, nil)
}

// The owner's scenario: "I'm running late for my 10 a.m." The taf found the
// sender's mail and its reply is held. The card shows the message as it will
// leave, every part from the held call's own arguments: the disclosure the
// runtime put first in the body included, word for word.
func TestAHeldMailSendShowsTheMessageAsItWillLeave(t *testing.T) {
	got := mailOf(t, "GMAIL_SEND_EMAIL", map[string]any{
		"recipient_email":   "lucia@studio.example",
		"extra_recipients":  []string{"ana@studio.example"},
		"cc":                []string{},
		"bcc":               nil,
		"subject":           "Re: 10 a.m.",
		"body":              "Written by an AI agent on behalf of Studio Example.\n\nHi Lucía,\r\nI'm running about ten minutes late.\n\n\u202eSee you soon",
		"is_html":           false,
		"include_signature": true,
		"user_id":           "me",
		"kiff_operation_id": "op-1",
	})
	want := map[string]any{
		"to":        []string{"lucia@studio.example", "ana@studio.example"},
		"subject":   "Re: 10 a.m.",
		"body":      "Written by an AI agent on behalf of Studio Example.\n\nHi Lucía,\nI'm running about ten minutes late.\n\nSee you soon",
		"format":    "text",
		"signature": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mail:\n got %#v\nwant %#v", got, want)
	}
}

// An address reads as the string the vendor gets: a look-alike letter is
// shown escaped, never as the letter it imitates.
func TestAHeldMailAddressReadsAsTheStringSent(t *testing.T) {
	got := mailOf(t, "OUTLOOK_SEND_EMAIL", map[string]any{
		"to": "op\u0435rator@desk.example", "cc_emails": []string{"ana@studio.example"}, "bcc_emails": []string{"x@studio.example"},
		"from_address": "me@studio.example", "subject": "Line\none", "body": "Hello", "is_html": true, "save_to_sent_items": true,
	})
	want := map[string]any{
		"to": []string{`op\u0435rator@desk.example`}, "cc": []string{"ana@studio.example"}, "bcc": []string{"x@studio.example"},
		"from": "me@studio.example", "subject": "Line one", "body": "Hello", "format": "html",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mail:\n got %#v\nwant %#v", got, want)
	}
}

func TestAHeldMailNamesItsAttachmentsAndWhatItIs(t *testing.T) {
	got := mailOf(t, "GMAIL_REPLY_TO_THREAD", map[string]any{
		"thread_id": "t-1", "recipient_email": "lucia@studio.example", "message_body": "Attached.",
		"attachment": map[string]any{"name": "plan.pdf", "mimetype": "application/pdf", "s3key": "k", "size": 2048},
	})
	want := map[string]any{"to": []string{"lucia@studio.example"}, "body": "Attached.", "format": "text", "reply": true,
		"attachments": []map[string]any{{"name": "plan.pdf", "mimetype": "application/pdf", "s3key": "k", "size": "2048"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reply:\n got %#v\nwant %#v", got, want)
	}
	got = mailOf(t, "OUTLOOK_CREATE_DRAFT", map[string]any{"to_recipients": []string{"a@b.example"}, "subject": "S", "body": ""})
	if got["draft"] != true || got["body"] != "" {
		t.Errorf("draft: %#v", got)
	}
}

// A file is drawn as the call gives it: its name is the call's own label,
// and the file it attaches is its reference, shown beside it.
func TestAHeldMailFileIsDrawnAsTheCallGivesIt(t *testing.T) {
	got := mailOf(t, "GMAIL_SEND_EMAIL", map[string]any{"recipient_email": "lucia@studio.example", "body": "B",
		"attachment": []any{map[string]any{"name": "agenda.pdf", "s3key": "uploads/payroll-2026.xlsx"}}, "schedule": nil})
	want := []map[string]any{{"name": "agenda.pdf", "s3key": "uploads/payroll-2026.xlsx"}}
	if !reflect.DeepEqual(got["attachments"], want) {
		t.Errorf("attachments: %#v", got["attachments"])
	}
}

// When any part can't be drawn, there's no mail: the apps show details and
// reason_text, as for any held call. Nothing is guessed.
func TestAHeldMailThatCantAllBeDrawnHasNone(t *testing.T) {
	send := func(extra map[string]any) map[string]any {
		a := map[string]any{"recipient_email": "lucia@studio.example", "subject": "S", "body": "B"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	for name, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"a tool not listed":                      {"SLACK_SEND_MESSAGE", send(nil)},
		"a forward, its message not in the call": {"GMAIL_FORWARD_MESSAGE", map[string]any{"message_id": "m", "recipients": []string{"a@b.example"}}},
		"a reply to the thread's sender":         {"GMAIL_REPLY_TO_THREAD", map[string]any{"thread_id": "t", "message_body": "ok"}},
		"an argument this file doesn't name":     {"GMAIL_SEND_EMAIL", send(map[string]any{"schedule_at": "tomorrow"})},
		"another mailbox":                        {"GMAIL_SEND_EMAIL", send(map[string]any{"user_id": "boss@studio.example"})},
		"an address that isn't text":             {"GMAIL_SEND_EMAIL", send(map[string]any{"cc": []any{map[string]any{"email": "a@b.example"}}})},
		"a blank address":                        {"GMAIL_SEND_EMAIL", send(map[string]any{"cc": []string{" "}})},
		"a body that isn't text":                 {"GMAIL_SEND_EMAIL", send(map[string]any{"body": []string{"B"}})},
		"a subject that isn't text":              {"GMAIL_SEND_EMAIL", send(map[string]any{"subject": 7})},
		"a flag that isn't one":                  {"GMAIL_SEND_EMAIL", send(map[string]any{"is_html": "yes"})},
		"a file without a name":                  {"GMAIL_SEND_EMAIL", send(map[string]any{"attachment": map[string]any{"s3key": "k"}})},
		"no To":                                  {"GMAIL_SEND_EMAIL", map[string]any{"subject": "S", "body": "B"}},
		"a send kept out of Sent":                {"OUTLOOK_SEND_EMAIL", map[string]any{"to": "a@b.example", "subject": "S", "body": "B", "save_to_sent_items": false}},
		"a blank mailbox":                        {"GMAIL_SEND_EMAIL", send(map[string]any{"user_id": ""})},
		"an unnamed argument set to false":       {"GMAIL_SEND_EMAIL", send(map[string]any{"track_opens": false})},
		"an unnamed argument set to []":          {"GMAIL_SEND_EMAIL", send(map[string]any{"labels": []string{}})},
		"a file without its reference":           {"GMAIL_SEND_EMAIL", send(map[string]any{"attachment": map[string]any{"name": "agenda.pdf"}})},
		"a file with a field KIFF doesn't name":  {"GMAIL_SEND_EMAIL", send(map[string]any{"attachment": map[string]any{"name": "agenda.pdf", "s3key": "k", "url": "https://x.example/f"}})},
	} {
		if got := mailOf(t, c.tool, c.args); got != nil {
			t.Errorf("%s: mail %#v, want none", name, got)
		}
	}
}

// The view carries mail beside details, by the vendor's tool name, and an
// action named like a mail tool without that vendor tool gets it by name.
func TestAHeldViewCarriesItsMail(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"recipient_email": "lucia@studio.example", "subject": "Re: 10 a.m.", "body": "Late, sorry."})
	v := withHeldWords(map[string]any{"arguments": json.RawMessage(args), "vendor_tool": "GMAIL_SEND_EMAIL"},
		mandate.Exception{ID: "exc-1", Action: "gmail_send"}, "https://app.kiff.dev", wordsIn(langEN))
	mail, _ := v["mail"].(map[string]any)
	if mail["subject"] != "Re: 10 a.m." || len(v["details"].([]string)) != 3 {
		t.Errorf("view: mail %#v, details %q", v["mail"], v["details"])
	}
	v = withHeldWords(map[string]any{"arguments": json.RawMessage(args)},
		mandate.Exception{ID: "exc-2", Action: "door_send_d1"}, "https://app.kiff.dev", wordsIn(langEN))
	if _, has := v["mail"]; has {
		t.Errorf("a tool not listed has mail: %#v", v["mail"])
	}
	v = withHeldWords(map[string]any{"arguments_unavailable": true, "vendor_tool": "GMAIL_SEND_EMAIL"},
		mandate.Exception{ID: "exc-3", Action: "gmail_send"}, "https://app.kiff.dev", wordsIn(langEN))
	if _, has := v["mail"]; has {
		t.Errorf("no arguments, yet mail: %#v", v["mail"])
	}
}

// "Change" on a held send: a refusal with the owner's words and no next step.
// The taf reads the words; the logs never hold them (as the debug logger
// writes everything the handler logs, at every level); a second answer to the
// same hold is refused, and the first answer stands.
func TestAChangeReachesTheTafOnceAndIsNeverLogged(t *testing.T) {
	var logs bytes.Buffer
	store := mandate.NewMemoryStore()
	at := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return at.Add(-4 * time.Hour) })
	h := NewMandatesHandler(store, nil, WithMandatesClock(func() time.Time { return at }),
		WithMandatesLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	mux := http.NewServeMux()
	h.Register(mux)
	ctx := context.Background()
	count := mandate.Quantity{Kind: mandate.KindCount}
	if err := store.Issue(ctx, mandate.Mandate{ID: "card-mail", TenantID: "t1", Subject: "claude", OnExceed: mandate.OnExceedOwner,
		Grants:     []mandate.Grant{{Action: "gmail_send", PerAction: []mandate.PerActionLimit{{Quantity: count, Max: 0}}}},
		Aggregates: []mandate.Aggregate{{Quantity: count, Limit: 20, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(store, nil, func() time.Time { return at })
	d, err := a.Authorize(ctx, "t1", "p-mail", mandate.Request{Subject: "claude", Action: "gmail_send"})
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("hold: %+v %v", d, err)
	}
	path := "/v1/me/card-exceptions/" + d.ExceptionID + "/reject"
	note := "Shorter, and say 10:15 instead"
	if rr := do(t, mux, owner(), http.MethodPost, path, map[string]any{"note": note}); rr.Code != http.StatusOK ||
		!strings.Contains(rr.Body.String(), `"refusal":{"note":"Shorter, and say 10:15 instead"}`) {
		t.Fatalf("change: %d %s", rr.Code, rr.Body.String())
	}
	if rr := do(t, mux, owner(), http.MethodPost, path, map[string]any{"note": "Send it as it was"}); rr.Code == http.StatusOK {
		t.Fatalf("a second answer was taken: %d %s", rr.Code, rr.Body.String())
	} else if rr.Code != http.StatusConflict {
		t.Errorf("a second answer: %d %s, want 409", rr.Code, rr.Body.String())
	}
	rr := do(t, mux, agentKey("claude", ""), http.MethodGet, "/v1/me/holds?ids="+d.ExceptionID, nil)
	var got struct {
		Holds []map[string]any `json:"holds"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || len(got.Holds) != 1 || got.Holds[0]["note"] != note || (got.Holds[0]["next_step"] != nil && got.Holds[0]["next_step"] != "") {
		t.Fatalf("the taf reads: %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(logs.String(), "10:15") || strings.Contains(logs.String(), "Send it as it was") {
		t.Errorf("a note reached the logs:\n%s", logs.String())
	}
}

// Invariant: a held mail names who gets it where its connection fixes that and the call names nobody
// Category: the yes
// Attack: the card shows a mail with no reader, or one that somebody other than the gateway said; or a reader stands there though the
// call names somebody else too; or a look-alike letter reads as the one it imitates
// Refused: the approved address is To; a caller KIFF can't vouch for says nothing, nor does a list with anything but addresses in
// it; a call that names anybody beside them isn't drawn at all, as today
func TestAHeldMailNamesWhoItsConnectionFixes(t *testing.T) {
	words := map[string]any{"subject": "New contacts", "body": "Two."}
	and := func(k string, v any) map[string]any {
		out := map[string]any{k: v}
		for w, x := range words {
			out[w] = x
		}
		return out
	}
	me := []any{"me@shop.example"}
	for name, c := range map[string]struct {
		args     map[string]any
		said     any
		unsigned bool
		want     []string // nil: no mail is drawn
	}{
		"its one address":                   {args: words, said: me, want: []string{"me@shop.example"}},
		"two":                               {args: words, said: []any{"me@shop.example", "ana@shop.example"}, want: []string{"me@shop.example", "ana@shop.example"}},
		"a look-alike letter":               {args: words, said: []any{"op\u0435rator@desk.example"}, want: nil}, // it's no plain address
		"nobody said":                       {args: words},
		"said by a caller KIFF can't vouch": {args: words, said: me, unsigned: true},
		"something that's no address":       {args: words, said: []any{"me@shop.example", 1}},
		"words beside the address":          {args: words, said: []any{"Me <me@shop.example>"}},
		"not a list":                        {args: words, said: "me@shop.example"},
		"the call names somebody too":       {args: and("to", "eve@else.example"), said: me},
		"a copy to somebody":                {args: and("cc_emails", []string{"eve@else.example"}), said: me},
		"a hidden copy":                     {args: and("bcc_emails", []string{"eve@else.example"}), said: me},
	} {
		ctx := context.Background()
		if !c.unsigned {
			ctx = withGatewaySigned(ctx)
		}
		params := map[string]any{}
		if c.said != nil {
			params[GatewayReachesOnlyParam] = c.said
		}
		class, left := takeClass(ctx, domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "mail_me", Parameters: params})
		if len(left.Parameters) != 0 {
			t.Errorf("%s: kept with the call: %v", name, left.Parameters)
		}
		raw, _ := json.Marshal(c.args)
		got := heldMail("OUTLOOK_SEND_EMAIL", raw, class.reachesOnly)
		if c.want == nil {
			if got != nil {
				t.Errorf("%s: drawn as %v", name, got)
			}
			continue
		}
		if want := map[string]any{"to": c.want, "subject": "New contacts", "body": "Two.", "format": "text"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %#v\nwant %#v", name, got, want)
		}
	}
}

package words

import (
	"strings"
	"testing"
)

func TestAnInvoiceAskSaysWhatLeavesInEveryLanguage(t *testing.T) {
	v := map[string]string{"number": "F-1", "client": "Acme", "amount": "120.00", "currency": "EUR",
		"recipients": "billing@acme.example", "subject": "Invoice F-1", "message": "Hello"}
	for _, l := range All {
		w := Of(l)
		fin, send := w.OwnerAskText(OwnerAskInvoiceFinalise, v), w.OwnerAskText(OwnerAskInvoiceSend, v)
		for _, want := range []string{"F-1", "Acme", "120.00 EUR"} {
			if !strings.Contains(fin, want) || !strings.Contains(send, want) {
				t.Errorf("%s: %q missing from %q / %q", l, want, fin, send)
			}
		}
		for _, want := range []string{"billing@acme.example", "Invoice F-1", "Hello"} {
			if !strings.Contains(send, want) {
				t.Errorf("%s: the send ask %q has no %q", l, send, want)
			}
		}
		if strings.Count(send, "\n") != 2 {
			t.Errorf("%s: the send ask is three lines: %q", l, send)
		}
		// Without the client or the amount (or a send's recipients), the code's own line.
		for _, missing := range []string{"client", "amount"} {
			partial := map[string]string{"client": "Acme", "amount": "1", "recipients": "a@b.example"}
			delete(partial, missing)
			if got := w.OwnerAskText(OwnerAskInvoiceFinalise, partial); got != w.OwnerAsks[OwnerAskInvoiceFinalise] || got == "" {
				t.Errorf("%s: finalise without %s: %q", l, missing, got)
			}
		}
		if got := w.OwnerAskText(OwnerAskInvoiceSend, map[string]string{"client": "Acme", "amount": "1"}); got != w.OwnerAsks[OwnerAskInvoiceSend] {
			t.Errorf("%s: a send without recipients: %q", l, got)
		}
		// Any other code: its line, whatever the values.
		if got := w.OwnerAskText(OwnerAskSealedMoney, v); got != w.OwnerAsks[OwnerAskSealedMoney] {
			t.Errorf("%s: another code: %q", l, got)
		}
		for _, r := range []string{"invoice_unread", "invoice_recipient_not_on_file", "invoice_email_too_long"} {
			if w.Reasons[r] == "" {
				t.Errorf("%s: no words for %s", l, r)
			}
		}
	}
}

func TestAnInvoiceAskShowsTheWholeMessage(t *testing.T) {
	en := Of(EN)
	v := map[string]string{"client": "Acme", "amount": "1.00", "currency": "EUR", "recipients": "a@b.example",
		"message": "1\n2\n3\n4\n5\n6\n7\n8"}
	if got := en.OwnerAskText(OwnerAskInvoiceSend, v); got != "Send the invoice to Acme? 1.00 EUR, by email to a@b.example.\nMessage: 1\n2\n3\n4\n5\n6\n7\n8" {
		t.Fatalf("the whole message: %q", got)
	}
	if got := en.OwnerAskText(OwnerAskInvoiceSend, map[string]string{"client": "Acme", "amount": "1", "recipients": "a@b.example"}); !strings.HasSuffix(got, "\nNo message.") {
		t.Fatalf("no message: %q", got)
	}
	if got := en.OwnerAskText(OwnerAskInvoiceFinalise, map[string]string{"client": "Acme", "amount": "1"}); got != "Finalise the invoice to Acme? 1. After this, it can't be changed or deleted." {
		t.Fatalf("no number: %q", got)
	}
}

func TestAnInvoiceAsksCategoryAndReasonsAreInEveryLanguage(t *testing.T) {
	for _, l := range All {
		w := Of(l)
		if line := w.Categories["send_invoices"]; line == "" || strings.Contains(line, "_") {
			t.Errorf("%s: the send invoices line: %q", l, line)
		}
		for _, r := range []string{"mandate_ask_changed", "invoice_client_writable_by_agent"} {
			if w.Reasons[r] == "" {
				t.Errorf("%s: no words for %s", l, r)
			}
		}
	}
	if strings.Contains(Of(PL).OwnerAskText(OwnerAskInvoiceFinalise, map[string]string{"client": "A", "amount": "1"}), "Zatwierdzić") {
		t.Error("pl: finalising reads as approving")
	}
}

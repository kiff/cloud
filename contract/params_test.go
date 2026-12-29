package contract

import "testing"

// Invariant: every parameter the gateway adds to a call is KIFF's own name, and no two share one; every owner-ask code is distinct
// Category: authority
// Attack: a decide parameter a connection could name as its own argument, so the agent's value stands in for KIFF's; or two codes, or two parameters, read as one
// Refused: each name is reserved (kiff_) and unique, and each owner-ask code is unique
func TestTheContractsNamesAreReservedAndDistinct(t *testing.T) {
	// Each value is the byte-for-byte string both sides wrote before the
	// list: a moved name that changed would be a different parameter.
	for got, want := range map[string]string{ParamClass: "kiff_class", ParamClassArgs: "kiff_class_args", ParamClassBy: "kiff_class_by",
		ParamClassReviewed: "kiff_class_reviewed", ParamClassFloor: "kiff_class_floor", ParamCaseRead: "kiff_case_read",
		ParamClassWas: "kiff_class_was", ParamPlainSince: "kiff_plain_since", ParamClassWords: "kiff_class_words", ParamEachCallWhy: "kiff_each_call_why", ParamOwnerAsk: "kiff_owner_ask",
		ParamOwnerAskTool: "kiff_owner_ask_tool", ParamOwnerAskValues: "kiff_owner_ask_values", ParamInvoiceRefused: "kiff_invoice_refused",
		ParamAmountUnit: "kiff_amount_unit", ParamAmountUnverified: "kiff_amount_unverified", ParamAmountArg: "kiff_amount_arg",
		ParamRecipientChecked: "kiff_recipient_checked", ParamRecipientWroteAt: "kiff_recipient_wrote_at", ParamReachesUnbound: "kiff_reaches_unbound", ParamReachesBy: "kiff_reaches_by", ParamReachesOnly: "kiff_reaches_only",
		ParamToBuy: "kiff_to_buy", ParamToBuySays: "kiff_to_buy_says", ParamToBuyAt: "kiff_to_buy_at", ParamFormTo: "kiff_form_to", ParamFormFrom: "kiff_form_from", ParamFigureArg: "kiff_figure_arg", ParamFigureCurrency: "kiff_figure_currency", ParamFigurePlaces: "kiff_figure_places",
		OwnerAskSealedMoney: "sealed_money", OwnerAskPurchase: "purchase", OwnerAskSecondRefund: "second_refund", OwnerAskNoRequestID: "no_request_id",
		OwnerAskEachCall: "each_call", OwnerAskUnknownMoney: "unknown_money", OwnerAskRunRecord: "run_record", OwnerAskSealedFill: "sealed_fill",
		OwnerAskInvoiceFinalise: "invoice_finalise", OwnerAskInvoiceSend: "invoice_send", OwnerAskOther: "other"} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	params := []string{ParamClass, ParamClassArgs, ParamClassBy, ParamClassReviewed, ParamClassFloor, ParamCaseRead, ParamClassWords,
		ParamEachCallWhy, ParamOwnerAsk, ParamOwnerAskTool, ParamOwnerAskValues, ParamInvoiceRefused, ParamAmountUnit, ParamAmountUnverified, ParamAmountArg,
		ParamRecipientChecked, ParamRecipientWroteAt, ParamReachesUnbound, ParamReachesBy, ParamReachesOnly, ParamToBuy, ParamToBuySays, ParamToBuyAt, ParamFormTo, ParamFormFrom, ParamFigureArg, ParamFigureCurrency, ParamFigurePlaces}
	seen := map[string]bool{}
	for _, p := range params {
		if !ReservedArg(p) || seen[p] {
			t.Errorf("%q: reserved %v, seen %v", p, ReservedArg(p), seen[p])
		}
		seen[p] = true
	}
	asks := []string{OwnerAskSealedMoney, OwnerAskPurchase, OwnerAskSecondRefund, OwnerAskNoRequestID, OwnerAskEachCall, OwnerAskUnknownMoney,
		OwnerAskRunRecord, OwnerAskSealedFill, OwnerAskInvoiceFinalise, OwnerAskInvoiceSend, OwnerAskOther}
	codes := map[string]bool{}
	for _, a := range asks {
		if a == "" || codes[a] {
			t.Errorf("owner ask %q repeated or empty", a)
		}
		codes[a] = true
	}
}

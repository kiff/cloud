package contract

// The reason codes a call asks its owner with: the gateway sends one in
// ParamOwnerAsk, or KIFF sets one itself, and the api words each in the
// owner's language (words.OwnerAsks). One list for the gateway, the api and
// the engine.
const (
	// OwnerAskSealedMoney: a tool that moves money on a connection where
	// KIFF holds the key, so no permit binds the call at the tool.
	OwnerAskSealedMoney = "sealed_money"
	// OwnerAskPurchase: a purchase its Card asks the owner about each time,
	// or one outside its limits (Thune): the owner's answer signs its case.
	OwnerAskPurchase = "purchase"
	// OwnerAskSecondRefund: a refund on a charge that already has one, from
	// anyone (thune step one).
	OwnerAskSecondRefund = "second_refund"
	// OwnerAskNoRequestID: a refund whose agent named no request from a
	// connected app, so KIFF can't hand it to one taf (thune step one).
	OwnerAskNoRequestID = "no_request_id"
	// OwnerAskEachCall: an operation whose reviewed profile holds every call
	// for its owner (ask_each_call), such as a website's checkout.
	OwnerAskEachCall = "each_call"
	// OwnerAskUnknownMoney: an irreversible call no review classed, which
	// may move or give up money under a verb no rule knows.
	OwnerAskUnknownMoney = "unknown_money"
	// OwnerAskRunRecord: a call its run asked KIFF to hold (the gateway's
	// KIFF-Hold): another call in the same task didn't go through, or its
	// outcome isn't known, so this one waits for the owner.
	OwnerAskRunRecord = "run_record"
	// OwnerAskSealedFill: a browser step that fills a sign-in saved on the
	// owner's phone. It waits for the owner every time and is allowed once,
	// with the phone's release.
	OwnerAskSealedFill = "sealed_fill"
	// OwnerAskInvoiceFinalise and OwnerAskInvoiceSend: finalising or sending
	// a client invoice, with what KIFF read of it.
	OwnerAskInvoiceFinalise = "invoice_finalise"
	OwnerAskInvoiceSend     = "invoice_send"
	// OwnerAskOther: any code KIFF doesn't know, or a value that isn't one.
	OwnerAskOther = "other"
)

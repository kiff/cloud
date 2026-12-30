package contract

// The parameters the gateway adds to a call it sends KIFF to decide, beside
// the tool's own amount and resource. Each starts with kiff_ (ReservedArg),
// so no argument a connection names can stand in for one. The api reads them
// only from a call whose body KIFF verified as the gateway's own. One list for
// both sides.
const (
	// ParamClass is the call's class (K4), KIFF's own from the tool's tables.
	ParamClass = "kiff_class"
	// ParamClassArgs are the argument values the class was read from.
	ParamClassArgs = "kiff_class_args"
	// ParamClassBy says which route classed the call (unknown is closed, a
	// write no review proves…).
	ParamClassBy = "kiff_class_by"
	// ParamClassReviewed is true when review says what the tool does.
	ParamClassReviewed = "kiff_class_reviewed"
	// ParamClassFloor is the lowest class a Card's signed kind may give the
	// call, read from the tables now.
	ParamClassFloor = "kiff_class_floor"
	// ParamSaidOf is there for a call whose tool nobody reviewed, where nothing in the call or the tool says more than its person
	// can: the digest of the tool as it is now. A Card that signed that same digest (CardGrant.SaidOf) lets the call go as a change,
	// or as a look where that's what it signed.
	ParamSaidOf = "kiff_said_of"
	// ParamClassWas are the classes that the call's tool had before the one it has now, each with when it had it (ClassSpan), so a
	// Card is read by what KIFF knew of the tool when it was signed.
	ParamClassWas = "kiff_class_was"
	// ParamPlainSince is there for a call that KIFF can tell is a plain change by what it sends, where it couldn't always: since when,
	// as RFC 3339. On a Card signed before, that said each call of the tool asks, it asks.
	ParamPlainSince = "kiff_plain_since"
	// ParamCaseRead is true on a refund case's own read.
	ParamCaseRead = "kiff_case_read"
	// ParamClassWords is true when the person's own typed words alone
	// lowered the call's class.
	ParamClassWords = "kiff_class_words"
	// ParamEachCallWhy says why a call that asks every call asks.
	ParamEachCallWhy = "kiff_each_call_why"
	// ParamOwnerAsk is the reason code the call asks its owner with
	// (OwnerAsk*).
	ParamOwnerAsk = "kiff_owner_ask"
	// ParamOwnerAskTool names the tool whose own code asked.
	ParamOwnerAskTool = "kiff_owner_ask_tool"
	// ParamOwnerAskValues are the values an invoice ask words.
	ParamOwnerAskValues = "kiff_owner_ask_values"
	// ParamInvoiceRefused says why the gateway refused an invoice call.
	ParamInvoiceRefused = "kiff_invoice_refused"
	// ParamAmountUnit is the unit the gateway read the call's amount in.
	ParamAmountUnit = "kiff_amount_unit"
	// ParamAmountUnverified is true when the gateway couldn't verify the
	// amount it read.
	ParamAmountUnverified = "kiff_amount_unverified"
	// ParamAmountArg names the argument the call carries its money amount
	// under: a money call's sums bound it only on that argument.
	ParamAmountArg = "kiff_amount_arg"
	// ParamAmountCurrency is the currency this call's amount is known to be in:
	// read by a lookup, fixed by the connection, or named by the call. Absent
	// otherwise, and a total in money alone doesn't let the call run then.
	ParamAmountCurrency = "kiff_amount_currency"
	// ParamRecipientChecked is true when the gateway read, at the call, who a
	// send reaches (a recipient lookup).
	ParamRecipientChecked = "kiff_recipient_checked"
	// ParamRecipientWroteAt is when that recipient last wrote in, as the
	// mailbox received a message its provider vouched for (RFC 3339), or
	// empty when it never did or the read failed.
	ParamRecipientWroteAt = "kiff_recipient_wrote_at"
	// ArgMark begins the key of the mark of where one top-level argument's value came from ("arg:question"), in a call's marks
	// (dev.kiff/provenance), on a tool that asks no sign-in (Connection.NoSignIn): "request", "records" or "unknown".
	ArgMark = "arg:"
	// ParamReachesUnbound is true for an irreversible call on a tool that can
	// reach someone (an address argument, or a send verb) with nothing that
	// binds who: no recipient lookup and no recipients on file. It asks its
	// owner whatever kind a Card signs for the tool, and no count answers it.
	ParamReachesUnbound = "kiff_reaches_unbound"
	// ParamReachesBy names, beside ParamReachesUnbound, the call's one
	// address argument when it's also the tool's resource argument: a Card
	// whose grant scopes that argument to the addresses it lists binds who
	// (a door's listed recipient), so its count may answer the call.
	ParamReachesBy = "kiff_reaches_by"
	// ParamReachesOnly is there for a mail whose connection fixes who gets it: the addresses its person's approval names, which this
	// call reaches alone. It says who a held mail goes to, since the call itself names nobody, and a yes to it holds for them only.
	ParamReachesOnly = "kiff_reaches_only"
	// ParamOwnList is true for a call on the platform's own control server
	// that keeps or reads the calling agent's own list of items. Nothing leaves
	// the platform by it, it reaches and charges no one, and it deletes
	// nothing, so a taf makes it with no Card.
	ParamOwnList = "kiff_own_list"
	// ParamToBuy is there for a browser's call whose steps do no more than a purchase needs: they choose, click, search, set a
	// quantity, or send a form with no field a person writes in. Its value is each text they type beside those, which only the
	// Card that buys can say is its person's own delivery address. Without it, or on any other Card, the call asks.
	ParamToBuy = "kiff_to_buy"
	// ParamToBuySays is in ParamToBuy's place for such a call that also sends numbers which no field of the page shows and no step
	// types, and its form's mark says. Only a Card whose owner signed a total for its purchases lets one go. An api that doesn't
	// know this name sets it aside, and the call asks.
	ParamToBuySays = "kiff_to_buy_says"
	// ParamToBuyAt is beside either of them where the call types something that only the Card can say is its person's own, or sends a
	// form that holds their name or address: the site it all happens on, the page's own and the form's. Only a Card that names that
	// shop lets one go. Without it such a call asks.
	ParamToBuyAt = "kiff_to_buy_at"
	// ParamFormTo and ParamFormFrom are there together, for a step on a page that sends a form to another site than the page's
	// own: the site the form goes to, and the page's. They word the hold and take no part in the decision.
	ParamFormTo   = "kiff_form_to"
	ParamFormFrom = "kiff_form_from"
	// ParamFigureArg and ParamFigureCurrency are there together, for a call no Card counts by its amount: the argument that a
	// reviewed row says is money, and the currency it's in, "" where nobody says. ParamFigurePlaces is beside them where that vendor
	// counts the currency in other minor units than ISO 4217 has: how many decimal places, "0" to "4". They word the hold and take no
	// part in the decision.
	ParamFigureArg      = "kiff_figure_arg"
	ParamFigureCurrency = "kiff_figure_currency"
	ParamFigurePlaces   = "kiff_figure_places"
)

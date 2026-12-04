package words

// Buying is the lines of app.kiff.dev's Settings › Buying page: what a
// taf's orders need besides the payment (who they're for, where they go,
// what invoices say, where the shop's documents go). Only who manages the
// account's billing sees or changes it; tafs cloud keeps it and checks every
// change whole (tafs' docs/buying.md), and each buying taf's Card is drafted
// from it for the person to sign.
//
// The lines are the tafs apps' own Settings › Buying words, key for key,
// plus the four the web form alone needs (DocumentsConnection,
// DocumentsFolder, DocumentsWhichTaf, Unavailable). The apps have one more,
// invoice_same_address, which the web form doesn't use.
type Buying struct {
	Title, Intro, Who, NeverAsked string

	BuyerTitle, BuyerName, BuyerEmail, BuyerEmailHelp, BuyerPhone, BuyerPhoneHelp string

	DeliverTitle, DeliverHelp, AddAddress, RemoveAddress string
	AddressName, AddressLine1, AddressLine2              string
	AddressPostalCode, AddressCity, AddressRegion        string
	AddressCountry                                       string

	InvoiceTitle, InvoiceName, InvoiceAddress, InvoiceVAT string
	InvoiceHelpCompany, InvoiceHelpPerson                 string

	DocumentsTitle, DocumentsHelp                           string
	DocumentsFiles, DocumentsDrive                          string
	DocumentsAccounting, DocumentsTaf                       string
	DocumentsConnection, DocumentsFolder, DocumentsWhichTaf string

	Save, Saved, Unavailable string

	// Errors words each refusal by tafs cloud's code (buying.ts'
	// BuyingCode), plus stale (409), forbidden (403) and hidden: a field
	// holding a character that doesn't show, refused before it's sent.
	Errors map[string]string
}

// BuyingCodes are every code Errors words: tafs cloud's refusals, then the
// page's own three.
var BuyingCodes = []string{
	"not_a_profile", "buyer_name", "buyer_email", "buyer_phone", "deliver_to", "invoice", "invoice_needed",
	"vat_number", "documents_to", "documents_files_only", "documents_taf", "stale", "forbidden", "hidden",
}

// Refusal is the line for code, or not_a_profile's for a code the page has
// no words for: a code is never shown raw.
func (b Buying) Refusal(code string) string {
	if s, ok := b.Errors[code]; ok {
		return s
	}
	return b.Errors["not_a_profile"]
}

// BuyingIn is the page's lines in lang (a tag UpgradeTag gave), English's
// for any other.
func BuyingIn(lang string) Buying {
	if b, ok := buying[lang]; ok {
		return b
	}
	return buying["en"]
}

// BuyingHidden is the page's own code for a field holding a character that
// doesn't show.
const BuyingHidden = "hidden"

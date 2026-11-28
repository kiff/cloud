package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// The flagship's send step (Qonto's send_invoices): finalising and sending a
// client invoice are irreversible, so each call asks the owner. What the owner
// approves is read by KIFF from the vendor at the call, never taken from the
// agent: the invoice's number, client and total, and, for a send, the
// client's address on file, which every recipient must be. The values go to
// KIFF as gateway-owned parameters, which KIFF words as the owner's ask.

// Owner ask codes for an invoice (apps/api words.OwnerAskInvoice*), and the
// parameter their values go in (apps/api GatewayOwnerAskValuesParam).
const (
	OwnerAskInvoiceFinalise = "invoice_finalise"
	OwnerAskInvoiceSend     = "invoice_send"
	OwnerAskValuesParam     = "kiff_owner_ask_values"
	// InvoiceRefusedParam carries why the gateway refused an invoice call, for
	// KIFF's record (apps/api GatewayInvoiceRefusedParam).
	InvoiceRefusedParam = "kiff_invoice_refused"
)

// Reasons an invoice call is refused for, before KIFF decides.
const (
	ReasonInvoiceUnread       = "invoice_unread"
	ReasonRecipientNotOnFile  = "invoice_recipient_not_on_file"
	ReasonInvoiceEmailTooLong = "invoice_email_too_long"
	maxInvoiceSubject         = 200
	maxInvoiceMessage         = 2000
	invoiceAskFinalise        = "finalise"
	invoiceAskSend            = "send"
)

// invoiceAsk is a reviewed table's read for an invoice call (classes/<app>.json):
// which read gives the invoice, and where in it each value is; for a send, the
// client read and the call's own recipient, subject and message arguments.
type invoiceAsk struct {
	Kind           string `json:"kind"`
	Read           string `json:"read"`
	Argument       string `json:"argument"`
	ClientRead     string `json:"client_read"`
	ClientArgument string `json:"client_argument"`
	Paths          struct {
		Number      string `json:"number"`
		Amount      string `json:"amount"`
		Currency    string `json:"currency"`
		ClientID    string `json:"client_id"`
		ClientName  string `json:"client_name"`
		ClientEmail string `json:"client_email"`
	} `json:"paths"`
	Recipients string `json:"recipients"`
	Subject    string `json:"subject"`
	Message    string `json:"message"`
}

// readTool is the read on t's own connection the vendor calls vendorName,
// or false: a tool on another connection, or one that isn't a read, is never
// used, and neither is one with a lookup of its own.
func (a *agent) readTool(ctx context.Context, t Tool, vendorName string) (Tool, bool) {
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return Tool{}, false
	}
	for _, r := range tools {
		if r.classedName() == vendorName && r.ReadOnly && r.UpstreamURL == t.UpstreamURL && r.Mode == t.Mode && r.Audience == t.Audience &&
			r.AmountLookup == nil && r.UnitLookup == nil {
			return r, true
		}
	}
	return Tool{}, false
}

// readDoc calls the read with one argument, through the agent's normal path,
// and gives its result's documents.
func (a *agent) readDoc(ctx context.Context, read Tool, arg string, value any) ([]any, bool) {
	args, _ := json.Marshal(map[string]any{arg: value})
	out, _, err := a.callTool(ctx, read.Name, args)
	if err != nil {
		return nil, false
	}
	var res struct {
		IsError bool `json:"isError"`
	}
	if json.Unmarshal(out, &res) == nil && res.IsError {
		return nil, false
	}
	docs := resultDocs(out)
	return docs, len(docs) > 0
}

// textAt is the text at path in docs, numbers as written; "" when none.
func textAt(docs []any, path string) string {
	if path == "" {
		return ""
	}
	v, ok := firstIn(docs, path)
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64, int, int64, bool:
		return fmt.Sprint(x)
	}
	return ""
}

// invoiceAskOf reads what an invoice call's owner ask says, and checks a
// send's recipients and words. It answers the ask's code and values, or a
// refusal's reason and the agent's message. No ask for a tool the table gives
// none, or for a finalise call of another operation (closed anyway).
func (a *agent) invoiceAskOf(ctx context.Context, t Tool, args map[string]any) (code string, values map[string]string, reason, msg string) {
	tt, ok := tableEntry(t.App, t.classedName())
	if !ok || tt.invoiceAsk == nil {
		return "", nil, "", ""
	}
	ia := tt.invoiceAsk
	if ia.Kind == invoiceAskFinalise && tt.operation != nil && tt.operation.of(args) != "finalize" {
		return "", nil, "", ""
	}
	refuse := func(r, m string) (string, map[string]string, string, string) {
		return "", nil, r, m + " Do not retry it; tell the account owner."
	}
	id, _ := args[ia.Argument].(string)
	read, found := a.readTool(ctx, t, ia.Read)
	if id == "" || !found {
		return refuse(ReasonInvoiceUnread, "KIFF couldn't read the invoice to show the owner what they approve, so it didn't send this call.")
	}
	docs, read2 := a.readDoc(ctx, read, ia.Argument, id)
	if !read2 {
		return refuse(ReasonInvoiceUnread, "KIFF couldn't read the invoice to show the owner what they approve, so it didn't send this call.")
	}
	values = map[string]string{"number": textAt(docs, ia.Paths.Number), "client": textAt(docs, ia.Paths.ClientName),
		"amount": textAt(docs, ia.Paths.Amount), "currency": textAt(docs, ia.Paths.Currency)}
	if values["client"] == "" || values["amount"] == "" {
		return refuse(ReasonInvoiceUnread, "KIFF couldn't read the invoice's client or total, so it didn't send this call.")
	}
	if ia.Kind != invoiceAskSend {
		return OwnerAskInvoiceFinalise, values, "", ""
	}
	// A send: every recipient is the client's address on file, read now.
	clientID := textAt(docs, ia.Paths.ClientID)
	clientRead, found := a.readTool(ctx, t, ia.ClientRead)
	if clientID == "" || !found {
		return refuse(ReasonInvoiceUnread, "KIFF couldn't read the invoice's client, so it didn't send this call.")
	}
	cdocs, ok := a.readDoc(ctx, clientRead, ia.ClientArgument, clientID)
	onFile := strings.ToLower(textAt(cdocs, ia.Paths.ClientEmail))
	// One address: Qonto documents a single email, so anything else is no address.
	if !ok || !oneAddress(onFile) {
		return refuse(ReasonInvoiceUnread, "KIFF couldn't read the client's address on file, so it didn't send this call.")
	}
	// Exactly that address, once: an extra one, another one, or none is refused.
	list, _ := args[ia.Recipients].([]any)
	if len(list) != 1 {
		return refuse(ReasonRecipientNotOnFile, "The invoice can go only to the client's address on file, and only there, so KIFF didn't send it.")
	}
	to, isText := list[0].(string)
	if !isText || strings.ToLower(strings.TrimSpace(to)) != onFile {
		return refuse(ReasonRecipientNotOnFile, "The invoice can go only to the client's address on file, so KIFF didn't send it to another address.")
	}
	recipients := []string{strings.TrimSpace(to)}
	subject, _ := args[ia.Subject].(string)
	message, _ := args[ia.Message].(string)
	if utf8.RuneCountInString(subject) > maxInvoiceSubject || utf8.RuneCountInString(message) > maxInvoiceMessage {
		return refuse(ReasonInvoiceEmailTooLong, fmt.Sprintf("The email's subject is at most %d characters and its message at most %d, so KIFF didn't send it.", maxInvoiceSubject, maxInvoiceMessage))
	}
	values["recipients"] = strings.Join(recipients, ", ")
	values["subject"], values["message"] = strings.TrimSpace(subject), strings.TrimSpace(message)
	return OwnerAskInvoiceSend, values, "", ""
}

// withInvoiceAsk puts an invoice call's ask on params, or refuses it: KIFF
// records the refusal, for the owner's record, and nothing is sent.
func (a *agent) withInvoiceAsk(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any, from []invocation.State) (json.RawMessage, bool, error) {
	var args map[string]any
	dec := json.NewDecoder(strings.NewReader(string(in.Arguments)))
	dec.UseNumber()
	_ = dec.Decode(&args)
	code, values, reason, msg := a.invoiceAskOf(ctx, t, args)
	if reason != "" {
		blocked := maps.Clone(params)
		blocked[InvoiceRefusedParam] = reason
		_, _ = a.g.API.Decide(ctx, a.key, a.proposal(ctx, t, in, blocked, forwardArgs(t, in)))
		out, err := a.finish(ctx, in.Key, from, invocation.StateRefused, invocation.Update{Message: msg, Reasons: []string{reason}}, nil)
		return out, true, err
	}
	if code != "" {
		params[OwnerAskParam] = code
		params[OwnerAskValuesParam] = values
	}
	return nil, false, nil
}

// oneAddress says whether s is one email address: something@something, with
// no space, comma or semicolon (a list of several is none).
func oneAddress(s string) bool {
	at := strings.IndexByte(s, '@')
	return at > 0 && at < len(s)-1 && !strings.ContainsAny(s, " ,;\t\n") && strings.Count(s, "@") == 1
}

package words

import (
	"fmt"
	"strings"
)

// invoiceAmount is the amount with its currency, as the vendor wrote them.
func invoiceAmount(v map[string]string) string {
	return strings.TrimSpace(v["amount"] + " " + v["currency"])
}

func invoiceFinalise(v map[string]string, withNumber, withoutNumber string) string {
	if v["number"] != "" {
		return fmt.Sprintf(withNumber, v["number"], v["client"], invoiceAmount(v))
	}
	return fmt.Sprintf(withoutNumber, v["client"], invoiceAmount(v))
}

func invoiceSend(v map[string]string, withNumber, withoutNumber, subject, message, noMessage string) string {
	var head string
	if v["number"] != "" {
		head = fmt.Sprintf(withNumber, v["number"], v["client"], invoiceAmount(v), v["recipients"])
	} else {
		head = fmt.Sprintf(withoutNumber, v["client"], invoiceAmount(v), v["recipients"])
	}
	lines := []string{head}
	if v["subject"] != "" {
		lines = append(lines, fmt.Sprintf(subject, v["subject"]))
	}
	// The whole message: the gateway refuses one longer than an ask shows.
	if msg := strings.TrimSpace(v["message"]); msg != "" {
		lines = append(lines, fmt.Sprintf(message, msg))
	} else {
		lines = append(lines, noMessage)
	}
	return strings.Join(lines, "\n")
}

// OwnerAskText is an owner ask's line in these words: for an invoice's
// finalise or send, the ask with what KIFF read of the invoice (v), and the
// code's own line when v lacks the client or the amount (or, for a send, the
// recipients); for any other code, the code's line.
func (w *Words) OwnerAskText(code string, v map[string]string) string {
	code = OwnerAskCode(code)
	known := v["client"] != "" && v["amount"] != ""
	switch {
	case code == OwnerAskInvoiceFinalise && known && w.InvoiceFinaliseAsk != nil:
		return w.InvoiceFinaliseAsk(v)
	case code == OwnerAskInvoiceSend && known && v["recipients"] != "" && w.InvoiceSendAsk != nil:
		return w.InvoiceSendAsk(v)
	}
	return w.OwnerAsks[code]
}

// InvoiceAskKeys are the values an invoice's ask is written from, as the
// gateway sends them; any other key is dropped.
var InvoiceAskKeys = []string{"number", "client", "amount", "currency", "recipients", "subject", "message"}

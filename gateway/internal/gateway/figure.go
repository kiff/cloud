package gateway

import (
	"encoding/json"
	"strings"

	"github.com/kiff/cloud/contract"
)

// figureRow says which argument of a call is money, on a call no Card counts by its amount: an invoice's line is a figure its
// person reads before they say yes, and nothing else of the call tells KIFF that the number is one. It's read from the vendor's
// reference, by the operation a broad tool is fixed to or by where the call goes, and never by what an argument is called.
type figureRow struct {
	VendorCall
	// Amount is the argument with the sum, a whole number of the currency's minor units. Currency is the one that says the currency.
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	// Places are the currencies that the vendor counts in other minor units than ISO 4217 has, each with its decimal places.
	Places map[string]string `json:"places"`
	Why    string            `json:"why"`
}

// figures are the rows of every app together, by where the call goes, or by the operation and the server's own tool.
var figures map[string]figureRow

// fault is what's wrong with r, or "".
func (r figureRow) fault() string {
	switch {
	case r.Fault() != "":
		return r.Fault()
	case r.Amount == "" || r.Amount != argName(r.Amount) || r.Currency == "" || r.Currency != argName(r.Currency) || r.Amount == r.Currency:
		return "names no amount or no currency"
	case strings.TrimSpace(r.Why) == "":
		return "says no why"
	}
	for code, places := range r.Places {
		if len(code) != 3 || code != strings.ToUpper(code) || len(places) != 1 || places < "0" || places > "4" {
			return "counts a currency in places that aren't any"
		}
	}
	return ""
}

// takeFigures reads a table's figures, or says what's wrong with one.
func takeFigures(rows []figureRow) string {
	for _, r := range rows {
		key := callKey(r.VendorCall)
		if why := r.fault(); why != "" {
			return strings.TrimSpace(key[len(byCall):]) + ", a figure, " + why
		}
		if _, twice := figures[key]; twice {
			return key[len(byCall):] + " has two figures"
		}
		figures[key] = r
	}
	return ""
}

// figureOf is the argument of this call that a reviewed row says is money, the currency it's in, and that currency's places where the
// vendor has its own: what the connection fixes,
// which is what's sent, or else what the call says of the currency. "" for a currency nobody says. It words the hold and decides nothing, and a
// tool that declares its amount says it itself.
func (t Tool) figureOf(args map[string]any) (arg, currency, places string) {
	if t.Calls == nil || t.AmountArg != "" {
		return "", "", ""
	}
	tablesOnce.Do(loadTables)
	row, ok := figures[callKey(*t.Calls)]
	fixed, err := t.fixedArgs()
	if tablesErr != nil || err != nil || !ok {
		return "", "", ""
	}
	if op, _ := fixed[operationArgs[0]].(string); row.Tool != "" && (row.Tool != t.VendorTool || op != row.Operation) {
		return "", "", ""
	}
	if n, isNum := args[row.Amount].(json.Number); !isNum || strings.Trim(n.String(), "-0123456789") != "" {
		return "", "", ""
	}
	said, isFixed := fixed[row.Currency]
	if !isFixed {
		said = args[row.Currency]
	}
	currency, _ = said.(string)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	return row.Amount, currency, row.Places[currency]
}

// sayFigure puts figureOf's answer among params.
func (t Tool) sayFigure(args, params map[string]any) {
	arg, currency, places := t.figureOf(args)
	if arg == "" {
		return
	}
	params[contract.ParamFigureArg], params[contract.ParamFigureCurrency] = arg, currency
	if places != "" {
		params[contract.ParamFigurePlaces] = places
	}
}

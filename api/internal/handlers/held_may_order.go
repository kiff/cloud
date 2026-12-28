package handlers

import (
	"encoding/json"
	"regexp"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// mayOrderSaid is the sentence for a held page step whose press may place an order, in w's language, and args without the step's own
// word for it (contract.StepMayOrder), which the sentence takes the place of. "" where no step says so, or says it in a way KIFF
// can't read: then args are as they came, and nothing is left out of what KIFF can't say. What's shown, never what is decided on.
func mayOrderSaid(action string, args json.RawMessage, w *words.Words) (json.RawMessage, string) {
	if !contract.IsBrowseAct(action) {
		return args, ""
	}
	call, ok := object(args)
	if !ok {
		return args, ""
	}
	var steps []json.RawMessage
	if json.Unmarshal(call["steps"], &steps) != nil {
		return args, ""
	}
	at, line := -1, ""
	for i, raw := range steps {
		step, ok := object(raw)
		said, has := step[contract.StepMayOrder]
		if !ok || !has {
			continue
		}
		if at >= 0 { // the browser takes one such press a call: two are no call it knows
			return args, ""
		}
		var page string
		if json.Unmarshal(said, &page) != nil {
			return args, ""
		}
		if line = orderLine(page, w); line == "" {
			return args, ""
		}
		if kept, has := step[contract.StepSavedWay]; has {
			if string(kept) != "true" {
				return args, ""
			}
			line += " " + w.SavedWayToPay()
			delete(step, contract.StepSavedWay)
		}
		delete(step, contract.StepMayOrder)
		b, err := json.Marshal(step)
		if err != nil {
			return args, ""
		}
		at, steps[i] = i, b
	}
	if at < 0 {
		return args, ""
	}
	list, err := json.Marshal(steps)
	if err != nil {
		return args, ""
	}
	call["steps"] = list
	out, err := json.Marshal(call)
	if err != nil {
		return args, ""
	}
	return out, line
}

// pageFigure is a total as the browser reads it off a page: a figure, and the currency's code where the page names one.
var pageFigure = regexp.MustCompile(`^([0-9]{1,15}(?:\.[0-9]{1,6})?)(?: ([A-Z]{3}))?$`)

// orderLine words what a page shows for an order: its total, the bare figure where the page names no currency, or that there's none.
// A sum that KIFF can't count, in a currency it doesn't know or with more places than that has, is written as the page has it. ""
// for anything else.
func orderLine(page string, w *words.Words) string {
	if page == contract.OrderNoTotal {
		return w.MayOrder("")
	}
	m := pageFigure.FindStringSubmatch(page)
	switch {
	case m == nil:
		return ""
	case m[2] == "":
		return w.MayOrderBare(m[1])
	}
	if scale, known := currency.Exponent(m[2]); known {
		if minor, ok := permit.MinorUnits(m[1], scale); ok {
			return w.MayOrder(cardwords.MoneyAll(minor, m[2], scale, w))
		}
	}
	return w.MayOrder(page)
}

// withOrder puts line, that a step may place an order, before reason, why the call waits, where that says more than that KIFF asks,
// or can't tell what the step does: the line says both.
func withOrder(line, reason string, w *words.Words) string {
	switch reason {
	case "", w.EachCallAsks, w.HeldUnknownPageStep, w.HeldUnknownMoney:
		return line
	}
	return line + " " + reason
}

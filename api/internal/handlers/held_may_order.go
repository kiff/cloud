package handlers

import (
	"encoding/json"
	"strings"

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

// orderLine words what a page shows for an order: its total in a currency KIFF knows, or that there's none. "" for anything else.
func orderLine(page string, w *words.Words) string {
	if page == contract.OrderNoTotal {
		return w.MayOrder("")
	}
	total, code, _ := strings.Cut(page, " ")
	scale, known := currency.Exponent(code)
	if !known || code != strings.ToUpper(strings.TrimSpace(code)) {
		return ""
	}
	minor, ok := permit.MinorUnits(total, scale)
	if !ok {
		return ""
	}
	return w.MayOrder(cardwords.MoneyAll(minor, code, scale, w))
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

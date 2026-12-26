package contract

import "encoding/json"

// PayRefusedLabel is what the connection server signs a refused pay under, with its step key, apart from its checkouts and its
// describes, so none passes for another.
const PayRefusedLabel = "planque/pay-refused/v1"

// MethodPayRefused is the connection's method the gateway asks for it by, with the case, its version and the pay's holder.
const MethodPayRefused = "planque/pay_refused"

// PayRefused is the connection server's word that it refused a purchase's pay before anything left for the shop, and has
// cancelled the card it had made for it, so nothing can be charged on it either. It's signed only then: a pay that was handed
// over, one whose end isn't known and one that may be sent again have none.
type PayRefused struct {
	V       string `json:"v"`
	Tenant  string `json:"tenant"`
	Case    string `json:"case"`
	Version int    `json:"version"`
	// Holder is the pay's own call, which holds the case's lease.
	Holder string `json:"holder"`
	// Digest is the case's, as the pay carried it.
	Digest string `json:"digest"`
	// Code is why, one of the codes refused before a submit.
	Code string `json:"code"`
}

// refusedPays are the codes that a pay is refused for before anything is handed over and that sending it again doesn't get
// past, each with the step a case ends at for it (PayEndedStep), or "" where no step says it.
var refusedPays = map[string]string{
	"checkout_changed": "checkout_changed",
	"pay_not_approved": "not_approved",
	"pay_off":          "",
	"bad_arguments":    "",
}

// NothingLeft says whether the word r is of a pay that sent nothing, and the step its case ends at. A code that isn't on the
// list is no such word.
func (r PayRefused) NothingLeft() (step string, ok bool) {
	if r.V != PayRefusedLabel {
		return "", false
	}
	step, ok = refusedPays[r.Code]
	return step, ok
}

// PayRefusedVector is one case both sides test: the word, whether nothing left, and the step.
type PayRefusedVector struct {
	ID          string          `json:"id"`
	Refused     json.RawMessage `json:"refused"`
	NothingLeft bool            `json:"nothing_left"`
	Ended       string          `json:"ended,omitempty"`
}

// PayRefusedVectors is those cases.
func PayRefusedVectors() ([]PayRefusedVector, error) {
	b, err := vectorFiles.ReadFile("testdata/pay-refused.json")
	if err != nil {
		return nil, err
	}
	var out []PayRefusedVector
	return out, json.Unmarshal(b, &out)
}

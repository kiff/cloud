package contract

import "encoding/json"

// PermitSettledPays is the claim, in the authorization detail of the permit
// for a pay's describe (IsDescribeID) and for a purchase's pay, that names the account's earlier pays
// whose end was lost and whose person has said since that nothing was
// ordered. The connection server holds the same purchase back while an
// earlier one's end isn't known; on this claim, and on no page and no word of
// a taf's, it stops holding for that pay. Absent when there is none.
const PermitSettledPays = "settled_pays"

// PayNotOrdered is the one outcome said there: its person says that the pay
// ordered nothing. "It went through" is never sent: KIFF ends the second
// purchase itself.
const PayNotOrdered = "not_ordered"

// SettledPay is one of them: the pay's own call, as the case it executed names
// it (the lease's holder), and never an operation made from it; and the outcome.
// It's a list: more than one can have been spoken of, and a describe doesn't say
// what it's for.
type SettledPay struct {
	Op      string `json:"op"`
	Outcome string `json:"outcome"`
}

// PaysNotOrdered are the calls a permit's settled_pays claim, raw,
// lifts the hold of: those said to have ordered nothing. A claim that isn't
// that list, an outcome unknown here and an empty name lift none.
func PaysNotOrdered(raw json.RawMessage) []string {
	var pays []SettledPay
	if len(raw) == 0 || json.Unmarshal(raw, &pays) != nil {
		return nil
	}
	var calls []string
	for _, p := range pays {
		if p.Op != "" && p.Outcome == PayNotOrdered {
			calls = append(calls, p.Op)
		}
	}
	return calls
}

// SettledPaysVector is one case both sides test: the claim KIFF signs, and
// the calls it lifts the hold of.
type SettledPaysVector struct {
	ID    string          `json:"id"`
	Claim json.RawMessage `json:"claim,omitempty"`
	Lifts []string        `json:"lifts"`
}

// SettledPaysVectors is those cases.
func SettledPaysVectors() ([]SettledPaysVector, error) {
	b, err := vectorFiles.ReadFile("testdata/settled-pays.json")
	if err != nil {
		return nil, err
	}
	var out []SettledPaysVector
	return out, json.Unmarshal(b, &out)
}

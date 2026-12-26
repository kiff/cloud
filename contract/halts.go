package contract

import "encoding/json"

// HaltCases are KIFF's word of a halt as it's sent, and its step that says one was lifted (testdata/halts.json): KIFF's API is
// held to them, and whoever reads a halt copies the file, so neither side tests against an answer typed by hand.
type HaltCases struct {
	Step struct {
		Path         string            `json:"path"`
		ReadBack     string            `json:"read_back"`
		Typ          string            `json:"typ"`
		Claims       []string          `json:"claims"`
		ClaimsForAll []string          `json:"claims_for_all"`
		Body         map[string]string `json:"body"`
	} `json:"step"`
	Answers []struct {
		ID     string          `json:"id"`
		Agent  string          `json:"agent"`
		Answer json.RawMessage `json:"answer"`
	} `json:"answers"`
}

// Halts reads the cases.
func Halts() (HaltCases, error) {
	var c HaltCases
	b, err := vectorFiles.ReadFile("testdata/halts.json")
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, err
}

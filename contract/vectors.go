package contract

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed testdata/registrations.json testdata/cards.json testdata/checkouts.json testdata/permits.json testdata/settled-pays.json testdata/halts.json testdata/pay-refused.json
var vectorFiles embed.FS

// Vector is one case of the registration contract: what the probe lists, the
// exact request a connector sends, and what KIFF answers. Its tools and
// request use made-up vendors and tools only.
type Vector struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Caller is "connector" (a connector key: relay or verify) or "person".
	Caller string `json:"caller"`
	// Tools is what the remote server lists, as the probe sees it.
	Tools []Tool `json:"tools"`
	// Request is the exact JSON the connector sends; "{server}" in its url is
	// the test's server.
	Request json.RawMessage `json:"request"`
	Want    Want            `json:"want"`
	// Update, when set, is a relay's PATCH of the tool once it's registered, and what KIFF answers to it.
	Update *Update `json:"update,omitempty"`
}

// Update is a relay's PATCH /v1/connections/{name} of a case's tool: the exact body it sends, and KIFF's answer
// (204 for accepted, else the status and the exact error).
type Update struct {
	Name string          `json:"name"`
	Body json.RawMessage `json:"body"`
	Want Want            `json:"want"`
}

// Want is KIFF's answer: 201 for accepted, else the status and the exact
// error. For an accepted case, Classes is the class KIFF gives each tool it
// stored, on the universal classes, and By is why ("unknown" when only "unknown
// is closed" made it irreversible).
type Want struct {
	Status  int              `json:"status"`
	Error   string           `json:"error,omitempty"`
	Classes map[string]Class `json:"classes,omitempty"`
}

// Class is a tool's class as KIFF gives it, and why.
type Class struct {
	Class string `json:"class"`
	By    string `json:"by,omitempty"`
	// UnknownOnPurpose says a class by "unknown" is reviewed, not drift: the
	// tool stays closed on the universal classes until a rule names it.
	UnknownOnPurpose string `json:"unknown_on_purpose,omitempty"`
}

// Vectors is the registration cases.
func Vectors() ([]Vector, error) {
	b, err := vectorFiles.ReadFile("testdata/registrations.json")
	if err != nil {
		return nil, err
	}
	return vectorsOf(b)
}

// Registered is what planque sends to register the case's tool, on a grant of its own at url (https://<planque>/mcp/<account>/<grant>):
// the case whole, with only the address filled in. A test that needs one of planque's tools takes it from here, so it can't hold a
// field that planque never sends, or leave one out.
func Registered(id, url string) (Registration, error) {
	cases, err := Vectors()
	if err != nil {
		return Registration{}, err
	}
	for _, c := range cases {
		if c.ID != id {
			continue
		}
		b := strings.ReplaceAll(string(c.Request), "{server}", url)
		var r Registration
		return r, json.Unmarshal([]byte(b), &r)
	}
	return Registration{}, fmt.Errorf("the contract has no case %q", id)
}

// VectorsFrom is the registration cases of another commit's file: a deploy runs a connector's pinned cases through
// this commit's rules.
func VectorsFrom(b []byte) ([]Vector, error) { return vectorsOf(b) }

func vectorsOf(b []byte) ([]Vector, error) {
	var v struct {
		Cases []Vector `json:"cases"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return v.Cases, nil
}

// CardVector is one case of the Card contract: a draft's Card as a runtime
// sends it, on the tools the registration cases On connect, and what KIFF
// answers (Want.Status, Want.Error; Want.Classes is unused).
type CardVector struct {
	ID   string          `json:"id"`
	On   []string        `json:"on"`
	Card json.RawMessage `json:"card"`
	Want Want            `json:"want"`
}

// CardVectors is the Card cases.
func CardVectors() ([]CardVector, error) {
	b, err := vectorFiles.ReadFile("testdata/cards.json")
	if err != nil {
		return nil, err
	}
	var v struct {
		Cases []CardVector `json:"cases"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return v.Cases, nil
}

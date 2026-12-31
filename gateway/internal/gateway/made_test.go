package gateway

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/mcp"
)

// Invariant: a call is said to have made a record only where its answer names one, by an id that the call itself didn't
// Category: honesty
// Attack: a card says that the taf made what it only changed, looked at or deleted, and shows that call's values as the record's
// Refused: a look, a delete, an id the call or its connection gave, two ids, and a value too short to be anybody's id
func TestWhatACallMade(t *testing.T) {
	text := func(s string) json.RawMessage { return mcp.TextResult(s, false) }
	coupon := Tool{App: "stripe", FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"PostCoupons"}`), VendorPins: []VendorPin{{Path: "parameters.percent_off", Value: json.Number("50"), Fixed: true}, {Path: "stripe_context", Value: "acct_12345678"}}}
	for name, c := range map[string]struct {
		class  string
		args   string
		answer json.RawMessage
		want   string
	}{
		"at the top":                    {"irreversible", `{"parameters":{"name":"Half price"}}`, text(`{"id":"VqNeYlyu","percent_off":99}`), "VqNeYlyu"},
		"one level down":                {"write", `{}`, text(`{"response_data":{"id":"evt_12345678"}}`), "evt_12345678"},
		"structured, and the same text": {"write", `{}`, json.RawMessage(`{"structuredContent":{"id":"VqNeYlyu"},"content":[{"type":"text","text":"{\"id\":\"VqNeYlyu\"}"}]}`), "VqNeYlyu"},
		"a whole number":                {"money", `{}`, text(`{"data":{"id":9007199254740993}}`), "9007199254740993"},
		"a look":                        {"read", `{}`, text(`{"id":"VqNeYlyu"}`), ""},
		"a class nobody said":           {"", `{}`, text(`{"id":"VqNeYlyu"}`), ""},
		"a delete":                      {"delete", `{}`, text(`{"id":"VqNeYlyu","deleted":true}`), ""},
		"changed: the call names it":    {"irreversible", `{"parameters":{"items":[{"subscription":"sub_12345678"}]}}`, text(`{"id":"sub_12345678"}`), ""},
		"changed: its connection does":  {"irreversible", `{}`, text(`{"id":"acct_12345678"}`), ""},
		"changed: its operation is it":  {"irreversible", `{}`, text(`{"id":"PostCoupons"}`), ""},
		"two ids":                       {"write", `{}`, text(`{"data":{"id":"aaaaaaaa1"},"result":{"id":"bbbbbbbb2"}}`), ""},
		"two answers that differ":       {"write", `{}`, json.RawMessage(`{"structuredContent":{"id":"aaaaaaaa1"},"content":[{"type":"text","text":"{\"id\":\"bbbbbbbb2\"}"}]}`), ""},
		"too short":                     {"write", `{}`, text(`{"id":"1"}`), ""},
		"words":                         {"write", `{}`, text(`{"id":"Half price for two"}`), ""},
		"no id":                         {"write", `{}`, text(`{"coupon":"VqNeYlyu"}`), ""},
		"plain text":                    {"write", `{}`, text(`Made VqNeYlyu.`), ""},
		"arguments that can't be read":  {"write", `{`, text(`{"id":"VqNeYlyu"}`), ""},
	} {
		if got := coupon.made(c.class, json.RawMessage(c.args), c.answer); got != c.want {
			t.Errorf("%s: made %q, want %q", name, got, c.want)
		}
	}
}

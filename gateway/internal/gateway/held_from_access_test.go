package gateway

import (
	"encoding/json"
	"testing"
)

// Invariant: a tool's record says that no call of it hands out access only where the gateway itself refuses each call that would ask
// for it
// Category: authority
// Attack: a connection says that it's narrowed, and nobody checks its calls; its schema is open, can't be read, or has the argument
// under another form or deeper down; what the relay sets asks for it; so a Card says nothing of letting anybody in, and a call does
// Refused: each of those keeps the line; only a checked, closed schema with no place for the argument loses it
func TestAToolIsRecordedAsLettingNobodyInOnlyWhereItsCallsAreHeld(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	tool := func(props, rest string) Tool {
		u := testPlanque + "/mcp/t1/grt_1"
		return Tool{Name: "step", UpstreamTool: "stripe_api_write", VendorTool: "stripe_api_write", App: "stripe", Mode: ModeRelay, UpstreamURL: u, Audience: u,
			FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"PostCoupons"}`),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string","const":"PostCoupons"},"planque_op":{"type":"string"}` + props + `}` + rest + `}`)}
	}
	const closed = `,"additionalProperties":false`
	with := func(t Tool, change func(*Tool)) Tool { change(&t); return t }
	coupon, discounts := `,"name":{"type":"string"}`, `,"id":{"type":"string"},"discounts":{"type":"array","maxItems":1,"items":{"type":"object","required":["coupon"],"properties":{"coupon":{"type":"string"}}}}`
	for name, c := range map[string]struct {
		tool Tool
		want string
	}{
		"a narrowed coupon":                                    {tool(coupon, closed), HandsOutNone},
		"a narrowed subscription":                              {tool(discounts, closed), HandsOutNone},
		"a narrowed look, its dates in an object of their own": {with(tool(`,"created":{"type":"object","properties":{"gt":{"type":"integer"}},"additionalProperties":false}`, closed), func(t *Tool) { t.UpstreamTool, t.VendorTool = "stripe_api_read", "stripe_api_read" }), HandsOutNone},
		"an open schema":                                       {tool(coupon, ""), HandsOutSome},
		"open, and says so":                                    {tool(coupon, `,"additionalProperties":true`), HandsOutSome},
		"closed but for a pattern":                             {tool(coupon, closed+`,"patternProperties":{"^e":{"type":"string"}}`), HandsOutSome},
		"closed, and lists it":                                 {tool(`,"expand":{"type":"array","items":{"type":"string"}}`, closed), HandsOutSome},
		"lists it as a form field":                             {tool(`,"expand[]":{"type":"string"}`, closed), HandsOutSome},
		"lists it in capitals":                                 {tool(`,"Expand":{"type":"string"}`, closed), HandsOutSome},
		"lists it deeper down":                                 {tool(`,"body":{"type":"object","properties":{"file_link_data":{"type":"object","properties":{"create":{"type":"boolean"}}}}}`, closed), HandsOutSome},
		"lists it in a list's items":                           {tool(`,"all":{"type":"array","items":{"type":"object","properties":{"expand":{"type":"string"}}}}`, closed), HandsOutSome},
		"an object that takes anything":                        {tool(`,"body":{"type":"object"}`, closed), HandsOutSome},
		"a list of anything":                                   {tool(`,"all":{"type":"array"}`, closed), HandsOutSome},
		"a value of no kind said":                              {tool(`,"body":{"description":"anything"}`, closed), HandsOutSome},
		"a choice of forms":                                    {tool(`,"body":{"type":"object","oneOf":[{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":false}]}`, closed), HandsOutSome},
		"a choice said another way":                            {tool(`,"body":{"anyOf":[{"type":"object"}]}`, closed), HandsOutSome},
		"a part said somewhere else":                           {tool(`,"body":{"$ref":"#/$defs/b"}`, closed), HandsOutSome},
		"a browser's own step":                                 {with(tool(coupon, closed), func(t *Tool) { t.UpstreamTool, t.VendorTool = "browse_act", "browse_act" }), HandsOutSome},
		"a word the check doesn't know":                        {tool(`,"name":{"type":"string","pattern":"^a"}`, closed), HandsOutSome},
		"no schema":                                            {with(tool(coupon, closed), func(t *Tool) { t.InputSchema = nil }), HandsOutSome},
		"a schema that isn't one":                              {with(tool(coupon, closed), func(t *Tool) { t.InputSchema = json.RawMessage(`[`) }), HandsOutSome},
		"fixed arguments that can't be read":                   {with(tool(coupon, closed), func(t *Tool) { t.FixedArgs = json.RawMessage(`[`) }), HandsOutSome},
		"KIFF sets it":                                         {with(tool(coupon, closed), func(t *Tool) { t.FixedArgs = json.RawMessage(`{"expand":["payload"]}`) }), HandsOutSome},
		"its relay sets it":                                    {with(tool(coupon, closed), func(t *Tool) { t.VendorPins = []VendorPin{{Path: "body.expand", Value: "payload"}} }), HandsOutSome},
		"its relay sets it inside a value":                     {with(tool(coupon, closed), func(t *Tool) { t.VendorPins = []VendorPin{{Path: "body", Value: map[string]any{"expand": "payload"}}} }), HandsOutSome},
		"its relay sets a discount":                            {with(tool(coupon, closed), func(t *Tool) { t.VendorPins = []VendorPin{{Path: "percent_off", Value: 20.0, Fixed: true}} }), HandsOutNone},
		"another account's connection":                         {with(tool(coupon, closed), func(t *Tool) { t.UpstreamURL = testPlanque + "/mcp/t2/grt_1"; t.Audience = t.UpstreamURL }), HandsOutSome},
		"a browser's tool, open at its top":                    {with(tool(coupon, ""), func(t *Tool) { t.UpstreamTool = "browse_like" }), HandsOutSome},
		"off planque": {with(tool(coupon, closed), func(t *Tool) {
			t.UpstreamURL = "https://relay.customer.example/mcp/t1/grt_1"
			t.Audience = t.UpstreamURL
		}), HandsOutSome},
		"a key of the account's own": {with(tool(coupon, closed), func(t *Tool) { t.Mode = ModeVerify }), HandsOutSome},
	} {
		if got := c.tool.ClassRecord().HandsOut; got != HandsOutSome {
			t.Errorf("%s: %s before its calls are read, want some", name, got)
		}
		if got := c.tool.ClassRecordFor("t1").HandsOut; got != c.want {
			t.Errorf("%s: recorded %s, want %s", name, got, c.want)
		}
		// Whatever the record says, a call that asks for it hands it out.
		if !c.tool.handsOutOnCall(map[string]any{"expand": []any{"payload"}}) {
			t.Errorf("%s: a call that asks for a secret hands out nothing", name)
		}
	}
	// With no planque beside this KIFF, no call is checked.
	SetPlanqueURLs(nil)
	if got := tool(coupon, closed).ClassRecordFor("t1").HandsOut; got != HandsOutSome {
		t.Errorf("with no planque known: %s", got)
	}
}

// An object that lists its names and doesn't say that it takes no other: the argument put there is refused, so that the record
// above is so. Any other name goes on as it did, and so does every call of a tool whose record says that some hand out.
func TestTheArgumentInsideWhatAStepTakesIsRefused(t *testing.T) {
	step := func(item string) Tool {
		return Tool{Name: "step", VendorTool: "stripe_api_write", App: "stripe", InputSchema: json.RawMessage(
			`{"type":"object","properties":{"discounts":{"type":"array","items":{"type":"object","properties":{"coupon":{"type":"string"}` + item + `}}}},"additionalProperties":false}`)}
	}
	for name, c := range map[string]struct {
		tool    Tool
		args    string
		refused bool
	}{
		"what it takes":                {step(""), `{"discounts":[{"coupon":"c1"}]}`, false},
		"another name":                 {step(""), `{"discounts":[{"coupon":"c1","note":"x"}]}`, false},
		"the argument":                 {step(""), `{"discounts":[{"coupon":"c1"},{"expand":["payload"]}]}`, true},
		"as a form field":              {step(""), `{"discounts":[{"Expand[]":"payload"}]}`, true},
		"inside another name":          {step(""), `{"discounts":[{"coupon":"c1","other":{"expand":["payload"]}}]}`, true},
		"deeper, in a list":            {step(""), `{"discounts":[{"other":[{"more":{"Expand[0]":"payload"}}]}]}`, true},
		"another name with a value":    {step(""), `{"discounts":[{"other":{"note":"expand"}}]}`, false},
		"on a tool whose record stays": {step(`,"all":{"type":"object"}`), `{"discounts":[{"expand":["payload"]}]}`, false},
	} {
		if got := toolSchemaRefusal(c.tool, argsOf(t, c.args)); (got != misfit{}) != c.refused {
			t.Errorf("%s: refused %+v, want refused %v", name, got, c.refused)
		}
	}
}

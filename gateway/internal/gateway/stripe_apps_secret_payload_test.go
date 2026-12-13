package gateway

import "testing"

// A Stripe Apps secret read answers no secret unless its expand names payload:
// then Stripe answers the plaintext value, which hands out a credential and
// asks every call, whichever tool sends it. Without it, it stays a read a
// Card's count answers.
func TestAStripeAppsSecretReadAsksOnlyWhenItExpandsThePayload(t *testing.T) {
	for _, slug := range []string{"STRIPE_FIND_APPS_SECRET", "STRIPE_LIST_APPS_SECRETS"} {
		tool := realTool{"stripe", slug, "reads an app secret"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"name": "api_key", "scope": map[string]any{"type": "account"}})
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s without expand: %s=%v %s=%v, want a plain read", slug, ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam])
		}
		for _, expand := range []any{[]any{"payload"}, "payload", []any{"data.payload"}, []any{"PAYLOAD"}} {
			p, err = tool.params(map[string]any{"expand": expand})
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s with expand %v: a Card's count answers it", slug, expand)
			}
		}
	}
}

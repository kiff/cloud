package gateway

import "testing"

// Creating or updating a Sentry client key answers the key itself: its DSN,
// secret part included (Sentry's "Create a New Client Key" and "Update a
// Client Key" both answer the key object). Whoever holds the DSN sends
// events into the project. The reads that answer the same key ask on every
// call, so these must too: a Card's count opening one would hand out a key
// on each later call.
func TestASentryClientKeyCreateOrUpdateAsksEveryCall(t *testing.T) {
	for _, name := range []string{"SENTRY_CREATE_PROJECT_KEY_WITH_OPTIONAL_RATE_LIMITING", "SENTRY_UPDATE_PROJECT_KEY_CONFIGURATION"} {
		tool := realTool{"sentry", name, "answers a client key's DSN"}.managed()
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}

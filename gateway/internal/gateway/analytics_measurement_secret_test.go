package gateway

import "testing"

// Google Analytics' measurement protocol secrets list answers each secret's
// value, which Google says to pass as the Measurement Protocol's api_secret
// "when sending hits to this secret's parent property": whoever holds it
// writes events into the property. It hands a credential out, so it is no
// plain read, even with the vendor's read-only mark.
func TestAnAnalyticsMeasurementSecretIsNotAPlainRead(t *testing.T) {
	rt := realTool{"googlesuper", "GOOGLESUPER_LIST_MEASUREMENT_PROTOCOL_SECRETS", "answers each measurement protocol secret's value"}
	tl := rt.managed()
	tl.ReadOnly = true
	if c, why := tl.ClassBy(); !c.Gated() {
		t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
	}
}

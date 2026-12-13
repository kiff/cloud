package components

import (
	"context"
	"strings"
	"testing"
)

// A page's JSON-LD goes into a script element as it is, so a value that
// could close the element renders nothing at all.
func TestAPagesJSONLDNeverClosesItsScript(t *testing.T) {
	t.Parallel()
	if got := PageJSONLDScript(context.Background()); got != "" {
		t.Errorf("no JSON-LD: %q", got)
	}
	ok := `{"@type":"SoftwareApplication","name":"tafs"}`
	if got := PageJSONLDScript(WithPageJSONLD(context.Background(), ok)); !strings.Contains(got, ok) || !strings.HasPrefix(got, `<script type="application/ld+json">`) {
		t.Errorf("a JSON-LD value: %q", got)
	}
	for _, v := range []string{
		`{"name":"</script><script>alert(1)</script>"}`,
		`{"name":"<!--"}`,
		`<`,
	} {
		if got := PageJSONLDScript(WithPageJSONLD(context.Background(), v)); got != "" {
			t.Errorf("%q rendered %q, want nothing", v, got)
		}
	}
}

// A page may carry several objects: each gets its own script element, in
// the order added, and one that could close its element is left out alone.
func TestAPagesJSONLDObjectsEachGetTheirScript(t *testing.T) {
	t.Parallel()
	ctx := WithPageJSONLD(context.Background(), `{"@type":"SoftwareApplication"}`)
	ctx = WithPageJSONLD(ctx, `{"name":"</script>"}`)
	ctx = WithPageJSONLD(ctx, `{"@type":"FAQPage"}`)
	got := PageJSONLDScript(ctx)
	want := `<script type="application/ld+json">{"@type":"SoftwareApplication"}</script><script type="application/ld+json">{"@type":"FAQPage"}</script>`
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

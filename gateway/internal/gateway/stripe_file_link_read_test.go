package gateway

import "testing"

// A Stripe file link's url is "the publicly accessible URL to download the
// file" (Stripe's file link reference): anyone holding it reads the file,
// with no sign-in. The stripe table already holds a file link's create and
// update as hands_out link for that reason. Retrieving or listing file links
// answers the same url, so a Card's count must not answer those reads
// either: each asks on every call. The test fails until it does.
func TestAStripeFileLinkReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"STRIPE_GET_FILE_LINKS_LINK", "STRIPE_LIST_FILE_LINKS"} {
		tool := realTool{"stripe", name, "answers a file's public download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}

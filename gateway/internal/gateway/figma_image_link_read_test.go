package gateway

import "testing"

// Figma's render read answers a map of URLs to the rendered images, which
// "will expire after 30 days", and its image-fills read answers URLs "at
// which the images may be downloaded", for up to 14 days. Neither link needs
// a Figma sign-in: whoever holds one opens the design's images, as with
// Wrike's attachment URL or Dropbox's temporary link. So each asks on every
// call, by a reviewed row. The render read asked before only because no rule
// knows its verb ("unknown is closed"); this pins it to its row, so neither a
// later read verb nor a lost row drops it.
func TestAFigmaImageLinkReadAsksEveryCall(t *testing.T) {
	for _, slug := range []string{
		"FIGMA_RENDER_IMAGES_OF_FILE_NODES",
		"FIGMA_GET_IMAGE_FILLS",
	} {
		tool := realTool{"figma", slug, "answers no-sign-in image links"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", slug, ClassParam, p[ClassParam])
		}
		// Held by its reviewed row, not by "unknown is closed": an unknown
		// class is one an older Card may carry an opening over for.
		if p[OwnerAskParam] != "each_call" || p[ClassByParam] == ClassByUnknown {
			t.Errorf("%s: not held by a reviewed hands_out row (%s=%v %s=%v)", slug, OwnerAskParam, p[OwnerAskParam], ClassByParam, p[ClassByParam])
		}
	}
}

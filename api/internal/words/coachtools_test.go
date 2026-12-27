package words

import (
	"testing"

	"github.com/kiff/cloud/contract"
)

// Each language here has the line, and a name and a sentence for every tool that comes with a job; another has none, and
// reads no English in its place.
func TestCoachsToolsAreWordedWholeOrNotAtAll(t *testing.T) {
	for lang := range coachTools {
		c, ok := Of(lang).CoachTools()
		if !ok || c.Line == "" || c.Each == "" {
			t.Errorf("%s: no line, or nothing to stand over the list", lang)
		}
		if lang != EN && (c.Line == coachTools[EN].Line || c.Each == coachTools[EN].Each) {
			t.Errorf("%s reads English", lang)
		}
		for _, g := range contract.CoachWithJob() {
			if w := c.Tools[g.Tool]; w.Name == "" || w.Does == "" {
				t.Errorf("%s: %s has no words", lang, g.Tool)
			}
		}
	}
	for _, lang := range []Lang{"el", "bn"} {
		if _, has := coachTools[lang]; has {
			continue // its words came
		}
		if c, ok := Of(lang).CoachTools(); ok {
			t.Errorf("%s has no words of its own, and reads %q", lang, c.Line)
		}
	}
}

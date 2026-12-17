package gateway

import "testing"

// figmaThumbnailReads answer a thumbnail_url (or a file's thumbnailUrl), and
// Figma's reference doesn't say that URL needs a sign-in. The image fills
// read's signed URLs open with none, so, where the reference doesn't settle
// it, each of these asks every call as a link, until a read shows otherwise.
var figmaThumbnailReads = []string{
	"FIGMA_GET_FILE_JSON", "FIGMA_GET_FILE_NODES", "FIGMA_GET_COMPONENT", "FIGMA_GET_FILE_METADATA",
	"FIGMA_GET_FILES_IN_A_PROJECT", "FIGMA_GET_VERSIONS_OF_A_FILE",
	"FIGMA_GET_TEAM_COMPONENTS", "FIGMA_GET_FILE_COMPONENTS", "FIGMA_GET_COMPONENT2",
	"FIGMA_GET_TEAM_COMPONENT_SETS", "FIGMA_GET_FILE_COMPONENT_SETS", "FIGMA_GET_COMPONENT_SET",
	"FIGMA_GET_TEAM_STYLES", "FIGMA_GET_FILE_STYLES", "FIGMA_GET_STYLE",
	"FIGMA_DISCOVER_FIGMA_RESOURCES",
}

// figmaHeldReads answer analyses of a file's node tree with no url field.
var figmaHeldReads = []string{
	"FIGMA_DETECT_BACKGROUND", "FIGMA_EXTRACT_DESIGN_TOKENS", "FIGMA_EXTRACT_PROTOTYPE_INTERACTIONS",
}

func figmaTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "figma", ReadOnly: readOnly, Universal: true}
}

func TestEachFigmaReadThatAnswersAThumbnailURLAsksEveryCall(t *testing.T) {
	if len(figmaThumbnailReads) != 16 {
		t.Fatalf("%d thumbnail reads, want 16", len(figmaThumbnailReads))
	}
	for _, n := range figmaThumbnailReads {
		for _, ro := range []bool{true, false} {
			tool := figmaTool(n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("figma", n); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutLink)
		}
	}
}

func TestEachHeldFigmaAnalysisReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	for _, n := range figmaHeldReads {
		tool := figmaTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got == HandsOutEvery {
			t.Errorf("%s: hands out on %q calls, want not every call", n, got)
		}
		if c, _ := figmaTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}

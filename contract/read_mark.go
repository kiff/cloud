package contract

import "regexp"

// ReadMark is which list a relay's read-only mark on a tool comes from, never
// the app's own say: ReadMarkMethod, the operation's own method (GET or HEAD) as
// the relay reads it, or ReadMarkCatalogue followed by the version pinned, a
// connector's catalogue at that version. An app that marks its own tool
// read-only, or a model that says so, has none.
const (
	ReadMarkMethod    = "method"
	ReadMarkCatalogue = "catalogue:"
)

var readMark = regexp.MustCompile(`^(method|catalogue:[0-9A-Za-z_.-]{1,64})$`)

// ValidReadMark says whether s is a mark a relay may give.
func ValidReadMark(s string) bool { return readMark.MatchString(s) }

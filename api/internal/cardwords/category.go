package cardwords

import (
	"regexp"
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
)

// The categories of the person's lines under a Card: what kind of action a
// grant opens, as the apps head them (words.Cards' Cat* words).
const (
	CategoryRead     = "read"
	CategorySearch   = "search"
	CategoryChange   = "change"
	CategorySend     = "send"
	CategoryIdentity = "identity"
	CategoryDataOut  = "data_out"
	CategoryMoney    = "money"
	CategoryClosed   = "closed"
	CategoryUnclear  = "unclear"
)

// browserTool is a browser tool's name without its grant's four-character
// suffix ("browse_open_4vxj" is "browse_open").
var browserTool = regexp.MustCompile(`^(browse_[a-z_]+?)(?:_[a-z0-9]{4})?$`)

var browserCategory = map[string]string{
	"browse_open": CategoryRead, "browse_read": CategoryRead, "browse_find": CategoryRead, "browse_view": CategoryRead,
	"browse_look": CategoryRead, "browse_product": CategoryRead, "browse_product_data": CategoryRead, "browse_checkout": CategoryRead,
	"browse_act": CategorySearch, "browse_pay": CategoryMoney, "browse_hand": CategoryIdentity, "browse_hand_result": CategoryIdentity,
}

// CategoryOf is the category a grant opens, from structure only: a browser
// tool's own name, else its class in KIFF's tables. A money tool its app
// marks read-only (readOnly) is a read. A class KIFF doesn't know is
// unclear, never guessed. A grant's title never decides.
func CategoryOf(g Grant, readOnly bool) string {
	action := strings.ToLower(strings.TrimSpace(g.Action))
	if m := browserTool.FindStringSubmatch(action); m != nil {
		if c, ok := browserCategory[m[1]]; ok {
			return c
		}
	}
	switch strings.ToLower(strings.TrimSpace(g.Class)) {
	case mandate.ClassRead:
		return CategoryRead
	case mandate.ClassMoney:
		if readOnly {
			return CategoryRead
		}
		return CategoryMoney
	case mandate.ClassWrite, mandate.ClassDelete, mandate.ClassIrreversible:
		return CategoryChange
	default:
		return CategoryUnclear
	}
}

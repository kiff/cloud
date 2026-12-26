package words

import (
	_ "embed"
	"encoding/json"

	"github.com/kiff/cloud/contract"
)

// The kinds of shop a Card may name (contract.ShopKinds) in every language a Card is read in but English, whose words are the
// list's own: by language, then by the card issuer's code. A Card names several, and its person reads each before they sign.
//
//go:embed shop_kinds.json
var shopKindsJSON []byte

func init() {
	var said map[string]map[string]string
	if err := json.Unmarshal(shopKindsJSON, &said); err != nil {
		panic("words: shop_kinds.json: " + err.Error())
	}
	english := map[string]string{}
	for _, k := range contract.ShopKinds() {
		english[k.Code] = k.En
	}
	said[string(EN)] = english
	for tag, kinds := range said {
		if w, ok := catalogs[Lang(tag)]; ok {
			for code, line := range kinds {
				w.ShopKinds[code] = line
			}
		} else if core, ok := EmailMore[tag]; ok {
			for code, line := range kinds {
				core["ShopKinds."+code] = line
			}
		}
	}
}

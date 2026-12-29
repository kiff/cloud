package words

import (
	_ "embed"
	"encoding/json"
	"sync"
)

// card_not_ready.json is said at a computer, by language, where it asked a phone for a card that isn't complete.
//
//go:embed card_not_ready.json
var cardNotReadyJSON []byte

var cardNotReady = sync.OnceValue(func() map[Lang]string {
	var m map[Lang]string
	if err := json.Unmarshal(cardNotReadyJSON, &m); err != nil {
		panic("words: card_not_ready.json: " + err.Error())
	}
	return m
})

// CardNotReady is that a phone wasn't asked, since the card isn't complete, and what to do.
func (w *Words) CardNotReady() string {
	if said := cardNotReady()[w.lang]; said != "" {
		return said
	}
	return cardNotReady()[EN]
}

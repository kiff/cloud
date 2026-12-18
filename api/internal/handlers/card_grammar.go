package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/contract"
)

// CardGrammarPath serves KIFF's Card grammar: the quantity forms, windows,
// measures, guard and bounds a Card may say, as the exact bytes of
// contract/cardgrammar.json. It carries no account data and changes
// nothing, so readers (tafs, agents, the apps) draw a Card's form from it
// instead of keeping their own copy.
const CardGrammarPath = "/v1/contract/card-grammar"

// cardGrammarSHA256 is the hex SHA-256 of the grammar's RFC 8785 form: a
// reader that pins it sees any change to the grammar as a new digest.
var cardGrammarSHA256 = func() string {
	c, err := permit.Canonicalize(contract.CardGrammarJSON())
	if err != nil {
		panic("handlers: the Card grammar isn't JSON: " + err.Error())
	}
	sum := sha256.Sum256(c)
	return hex.EncodeToString(sum[:])
}()

// CardGrammar answers GET CardGrammarPath with the file's bytes as they are,
// the digest in KIFF-Grammar-SHA256, and the digest as a strong ETag.
func CardGrammar() http.Handler {
	body := contract.CardGrammarJSON()
	etag := `"` + cardGrammarSHA256 + `"`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("KIFF-Grammar-SHA256", cardGrammarSHA256)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(body)
	})
}

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// The shortest and longest an id is taken for one record's own: a short text ("1", "RAW") is a value that many calls send.
const madeIDMin, madeIDMax = 8, 200

// MadeID is v as the id of a record, or "" where it can't be told from any other value: a text with no space in it or a whole
// number, of eight characters or more.
func MadeID(v any) string {
	var id string
	switch x := v.(type) {
	case string:
		id = x
	case json.Number:
		if id = x.String(); strings.ContainsAny(id, ".eE") {
			return ""
		}
	}
	if len(id) < madeIDMin || len(id) > madeIDMax || strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return ""
	}
	return id
}

// MadeRecord is what the gateway keeps of the id of the record that a call made, and what the API looks one up by: a hash that's the
// account's own, since the call's answer is dropped after some days and the record is used for longer.
func MadeRecord(tenant, id string) string {
	h := sha256.New()
	for _, p := range []string{"kiff/made/v1", tenant, id} {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

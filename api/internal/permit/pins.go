package permit

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/kiff/cloud/contract"
)

// Pin is one value a relay sets in the vendor's body after the permit:
// Value at Path, a vendor's dotted path, or, for a Marker, the permit's op.
type Pin = contract.Pin

var errPins = errors.New("permit: the pins aren't ones a permit signs")

// CanonicalPins is canonicalPins, for a binding KIFF makes itself (a
// purchase case's own pay): the pins as the binding keeps and signs them.
func CanonicalPins(pins []Pin) (string, error) { return canonicalPins(pins) }

// canonicalPins checks pins, as registering a tool does, and returns them as
// the binding keeps them: sorted by path, as JSON; "" for none.
func canonicalPins(pins []Pin) (string, error) {
	if len(pins) == 0 {
		return "", nil
	}
	if contract.VendorPinsRefusal(pins) != "" {
		return "", errPins
	}
	out := append([]Pin(nil), pins...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	b, err := json.Marshal(out)
	if err != nil {
		return "", errPins
	}
	return string(b), nil
}

// signedPins is the permit's pins claim from a binding's: each path's
// value, a marker's being the op. Nil for none.
func signedPins(stored, op string) map[string]any {
	pins := StoredPins(stored)
	if len(pins) == 0 {
		return nil
	}
	out := make(map[string]any, len(pins))
	for _, p := range pins {
		if p.Marker {
			out[p.Path] = op
		} else {
			out[p.Path] = p.Value
		}
	}
	return out
}

// StoredPins are a binding's pins (Binding.Pins), nil for none.
func StoredPins(stored string) []Pin {
	var pins []Pin
	if stored == "" || json.Unmarshal([]byte(stored), &pins) != nil {
		return nil
	}
	return pins
}

// FixedMAC is what a call's record keeps of the values its connection fixed:
// the hex HMAC-SHA-256, under key, the binding's own (Binding.PinsKey), of them
// by path in RFC 8785 form, so 50 and 50.0 are one value. Whoever has the
// binding can check a receipt by it; once the binding is erased nobody can find
// a value by trying. "" where the connection fixed none.
func FixedMAC(b Binding) string {
	fixed := map[string]any{}
	for _, p := range StoredPins(b.Pins) {
		if p.Fixed {
			fixed[p.Path] = p.Value
		}
	}
	key, err := hex.DecodeString(b.PinsKey)
	if len(fixed) == 0 || err != nil || len(key) == 0 {
		return ""
	}
	raw, err := json.Marshal(fixed)
	if err != nil {
		return ""
	}
	form, err := Canonicalize(raw)
	if err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(form)
	return hex.EncodeToString(mac.Sum(nil))
}

// pinsKey is a new key for a binding that fixes a value, "" for any other.
func pinsKey(pins string) (string, error) {
	if !contract.AnyFixed(StoredPins(pins)) {
		return "", nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

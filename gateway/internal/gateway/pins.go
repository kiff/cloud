package gateway

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/kiff/cloud/contract"
)

// VendorPin is a value a relay sets in the vendor's own body after the
// permit (Qonto's status: draft, Stripe's account, a refund's marker), as
// it says at registration. KIFF signs them into the permit, for a tenant
// on KIFF_SIGN_PINS, so the relay can check what it sends against them.
type VendorPin = contract.Pin

// DraftFixed is a relay's evidence that a create makes a draft and leaves
// nothing to send it (contract.DraftFixed, Tool.draftFixed).
type DraftFixed = contract.DraftFixed

// The bounds on a tool's pins.
const (
	MaxVendorPins   = contract.MaxVendorPins
	MaxPinDepth     = contract.MaxPinDepth
	MaxPinPath      = contract.MaxPinPath
	MaxPinValueSize = contract.MaxPinValueSize
)

// VendorPinsRefusal says why pins can't be kept, or "" (contract.VendorPinsRefusal).
func VendorPinsRefusal(pins []VendorPin) string { return contract.VendorPinsRefusal(pins) }

// DecodeVendorPins reads pins as stored, numbers kept exact; none for
// NULL or an empty list.
func DecodeVendorPins(b []byte) ([]VendorPin, error) {
	if len(b) == 0 || string(b) == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	var pins []VendorPin
	if err := dec.Decode(&pins); err != nil {
		return nil, err
	}
	if len(pins) == 0 {
		return nil, nil
	}
	return pins, nil
}

// tools is the tenant's tools from the catalog, each marked PinsSigned
// when the tenant is on SignPins: its permits carry its vendor pins.
func (g *Gateway) tools(ctx context.Context, tenantID string) ([]Tool, error) {
	tools, err := g.Catalog.Tools(ctx, tenantID)
	if err != nil || !g.SignPins[tenantID] {
		return tools, err
	}
	for i := range tools {
		tools[i].PinsSigned = len(tools[i].VendorPins) > 0
	}
	return tools, nil
}

// signedPin is the value the permit signs at path, when the tool's pins
// are signed and one is a value there; ok false otherwise.
func (t Tool) signedPin(path string) (any, bool) {
	if !t.PinsSigned {
		return nil, false
	}
	for _, p := range t.VendorPins {
		if p.Path == path && !p.Marker {
			return p.Value, true
		}
	}
	return nil, false
}

package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/contract"
)

// VendorPin is a value a relay sets in the vendor's own body after the
// permit (Qonto's status: draft, Stripe's account, a refund's marker), as
// it says at registration. KIFF signs them into the permit, for a tenant
// on KIFF_SIGN_PINS, so the relay can check what it sends against them.
type VendorPin = contract.Pin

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
// when the tenant is on SignPins (its permits carry its vendor pins) and
// StepsClassed when its browse_act is classed by its steps. The marks go on
// a copy: a catalog may hand every call the same slice.
func (g *Gateway) tools(ctx context.Context, tenantID string) ([]Tool, error) {
	tools, err := g.Catalog.Tools(ctx, tenantID)
	if err != nil {
		return tools, err
	}
	tools = slices.Clone(tools)
	for i := range tools {
		tools[i].StepsClassed = g.BrowseActSteps && connectionGrant(tools[i], g.Relays, tenantID) != ""
		tools[i].GetSearch = tools[i].StepsClassed && g.BrowseGetSearch
		if g.SignPins[tenantID] {
			tools[i].PinsSigned = len(tools[i].VendorPins) > 0
		}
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

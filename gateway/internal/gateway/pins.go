package gateway

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/kiff/cloud/contract"
)

// VendorPin is a value a relay sets in the vendor's own body after the
// permit (Qonto's status: draft, Stripe's account, a refund's marker), as
// it says at registration. KIFF signs them into the permit, so the relay can
// check what it sends against them.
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
	var pins []VendorPin
	if err := json.Unmarshal(b, &pins); err != nil {
		return nil, err
	}
	if len(pins) == 0 {
		return nil, nil
	}
	return pins, nil
}

// tools is the tenant's tools from the catalog, each marked PinsSigned
// when the tenant is on SignPins: its relay refuses a call whose pins
// differ from the signed ones, so a pin can say what its calls do.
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

// signedPin is the value the relay holds itself to at path, when the tool's
// pins are held for its account and one is a value there; ok false otherwise.
// A value the connection fixes isn't read here: it can raise a class
// (fixedOtherwise) and lowers none.
func (t Tool) signedPin(path string) (any, bool) {
	if !t.PinsSigned {
		return nil, false
	}
	for _, p := range t.VendorPins {
		if p.Path == path && !p.Marker && !p.Fixed {
			return p.Value, true
		}
	}
	return nil, false
}

// fixedOtherwise says that t's connection fixes another value at path than
// v, so what the call itself says there isn't what's sent.
func (t Tool) fixedOtherwise(path string, v any) bool {
	for _, p := range t.VendorPins {
		if p.Path == path && p.Fixed {
			return !reflect.DeepEqual(p.Value, v)
		}
	}
	return false
}

// setsPinned is the path of a value t's connection fixes that args set
// themselves, "" for none: such a call is refused, so whoever is asked never
// reads one value where another is sent.
func (t Tool) setsPinned(args map[string]any) string {
	for _, p := range t.VendorPins {
		if !p.Fixed {
			continue
		}
		at, in := any(args), true
		for _, part := range strings.Split(p.Path, ".") {
			obj, ok := at.(map[string]any)
			if !ok {
				in = false
				break
			}
			if at, in = obj[part]; !in {
				break
			}
		}
		if in {
			return p.Path
		}
	}
	return ""
}

package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// RelayFields are the fields a vendor relay owns on a tool it registered
// (contract.RelayUpdate, the one type both sides use).
type RelayFields = contract.RelayUpdate

type relayState struct {
	App             string              `json:"app"`
	DestructiveHint bool                `json:"destructive_hint"`
	VendorPins      []gateway.VendorPin `json:"vendor_pins"`
	// FixedArgs are the tool's fixed arguments, kept beside the change only
	// when the relay sent them.
	FixedArgs json.RawMessage `json:"fixed_arguments,omitempty"`
	// Class is the tool's class with these fields, as its record has it
	// before the profile's money mark: the change's record says what it
	// moved.
	Class string `json:"class,omitempty"`
}

var (
	errNotRelayTool = errors.New("connection: not a relay's tool")
	errLowers       = errors.New("connection: the change would lower the tool's class")
	errFixedKept    = errors.New("connection: the tool's fixed arguments are kept as they are")
	errFixedBad     = errors.New("connection: fixed arguments the tool can't take")
)

// patchRelay brings a relay's tool up to what the relay registers today
// (K4's app and destructive_hint, step 3's vendor_pins), in place: no Card,
// held call or owner's tap changes. Only the credential that registered the
// tool may, and only for a tool whose stored URL is on a relay's host. It
// never lowers a tool's class: an app may be given to a tool kept with none,
// only one whose reviewed table names the tool, and never changed after;
// the destructive_hint may only be set. A pin may be added, changed or
// removed (a removal is logged), and every PATCH is recorded beside the
// tool, old and new values and the class each gives, with no call's
// contents. Fixed arguments, which narrow the tool, are add-only: given to a
// tool with none (contract.CheckRelayFixed), never changed or taken away.
func (h *Handler) patchRelay(w http.ResponseWriter, r *http.Request, c caller) {
	var req RelayFields
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "send {\"app\", \"destructive_hint\", \"vendor_pins\"}, all three, and fixed_arguments or nothing else")
		return
	}
	if status, msg := contract.CheckRelayUpdate(req); status != 0 {
		writeErr(w, status, msg)
		return
	}
	name := r.PathValue("name")
	var old, next relayState
	var why, vendor string
	var changed bool
	err := h.Store.Change(r.Context(), c.me.TenantID, func(tx *Tx) error {
		conn, err := tx.Get(r.Context(), name)
		if err != nil {
			return err
		}
		// The credential that registered it, never a person's session or
		// another key; and only a relay's tool, by its stored URL.
		if c.me.CredentialID == "" || conn.CreatedBy != c.me.CredentialID {
			return errNotYours
		}
		if !h.onRelay(conn.URL) {
			return errNotRelayTool
		}
		old = relayState{App: conn.App, DestructiveHint: conn.DestructiveHint, VendorPins: conn.VendorPins}
		next = relayState{App: appSlug(*req.App), DestructiveHint: *req.DestructiveHint, VendorPins: *req.VendorPins}
		fixedChanged := false
		if req.FixedArgs != nil {
			// Only what the tool's schema lists as a top-level string, never
			// where KIFF reads or sets a governed value; and add-only.
			want, msg := contract.CheckRelayFixed(req.FixedArgs, conn.InputSchema,
				conn.IdempotencyArg, conn.AmountArg, conn.ResourceArg, conn.AmountPath, conn.ResourcePath)
			if msg != "" {
				why = msg
				return errFixedBad
			}
			have := canonicalFixed(conn.FixedArgs)
			switch {
			case string(have) == string(want):
			case have != nil:
				return errFixedKept
			default:
				fixedChanged = true
			}
			old.FixedArgs, next.FixedArgs = have, want
		}
		vendor = conn.VendorTool
		if vendor == "" {
			vendor = conn.UpstreamTool
		}
		switch {
		case next.App != old.App && (old.App != "" || !gateway.TableNames(next.App, vendor)):
			why = fmt.Sprintf("app %q to %q", old.App, next.App)
			return errLowers
		case old.DestructiveHint && !next.DestructiveHint:
			why = "destructive_hint true to false"
			return errLowers
		}
		if old.App == next.App && old.DestructiveHint == next.DestructiveHint && samePins(old.VendorPins, next.VendorPins) && !fixedChanged {
			return nil
		}
		after := conn
		after.App, after.DestructiveHint, after.VendorPins = next.App, next.DestructiveHint, next.VendorPins
		if fixedChanged {
			after.FixedArgs = next.FixedArgs
		}
		old.Class = classOf(conn, c.me.TenantID).Class
		next.Class = classOf(after, c.me.TenantID).Class
		changed = true
		return tx.SetRelay(r.Context(), name, next, old, c.me.CredentialID)
	}, h.applier(r.Context(), c))
	switch {
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, "no tool named "+name+" is connected")
		return
	case errors.Is(err, errNotYours):
		writeErr(w, http.StatusForbidden, "only the key that registered a tool may change what its relay says of it")
		return
	case errors.Is(err, errNotRelayTool):
		writeErr(w, http.StatusConflict, "this tool isn't a relay's: what KIFF keeps of it changes only in KIFF")
		return
	case errors.Is(err, errLowers):
		if h.Logger != nil {
			h.Logger.WarnContext(r.Context(), "connections: a relay's change that would lower a tool's class was refused",
				slog.String("tenant", c.me.TenantID), slog.String("tool", name), slog.String("change", why))
		}
		writeErr(w, http.StatusConflict, "this change would lower the tool's class ("+why+"), so nothing changed")
		return
	case errors.Is(err, errFixedBad):
		writeErr(w, http.StatusBadRequest, why)
		return
	case errors.Is(err, errFixedKept):
		writeErr(w, http.StatusConflict, "this tool's fixed arguments are kept as they are: they may be given to a tool with none, never changed or taken away")
		return
	}
	var ce contractError
	if errors.As(err, &ce) {
		writeErr(w, http.StatusUnprocessableEntity, "KIFF could not update the account's tool contract, so the tool was not changed: "+ce.Error())
		return
	}
	if err != nil {
		h.fail(w, r, "patch", err)
		return
	}
	for _, p := range removedPins(old.VendorPins, next.VendorPins) {
		if h.Logger != nil {
			h.Logger.WarnContext(r.Context(), "connections: a relay stopped pinning a vendor path",
				slog.String("tenant", c.me.TenantID), slog.String("tool", name), slog.String("path", p))
		}
	}
	if changed && h.ClassLog && h.Logger != nil && old.Class != next.Class {
		h.Logger.InfoContext(r.Context(), "connections: a relay's change moved a tool's class",
			slog.String("tenant", c.me.TenantID), slog.String("tool", name), slog.String("from", old.Class), slog.String("to", next.Class))
	}
	// The tool's class follows what the relay said of it (its app's reviewed
	// table, its hint, its pins): SetRelay cleared its record with the
	// change, and it's written again now, so a Card drafted before the next
	// start opens what the tool is. If this fails the record stays cleared,
	// which opens nothing, until the next start writes it: fails closed.
	if changed {
		if err := h.recordClasses(r.Context(), c.me.TenantID); err != nil && h.Logger != nil {
			h.Logger.WarnContext(r.Context(), "connections: a relay's change wasn't recorded in the tool's class yet",
				slog.String("tenant", c.me.TenantID), slog.String("tool", name), slog.String("err", err.Error()))
		}
	}
	h.log(r, "relay fields updated", c, name)
	w.WriteHeader(http.StatusNoContent)
}

// canonicalFixed is a tool's stored fixed arguments with their keys
// sorted, nil when there are none, so what a relay sends compares with them.
func canonicalFixed(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		// Kept but unreadable: never nil, so it counts as fixed.
		return raw
	}
	if len(m) == 0 {
		return nil
	}
	b, _ := json.Marshal(m)
	return b
}

func samePins(a, b []gateway.VendorPin) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return string(x) == string(y)
}

// removedPins are the paths a, and not b, pins.
func removedPins(a, b []gateway.VendorPin) []string {
	kept := map[string]bool{}
	for _, p := range b {
		kept[p.Path] = true
	}
	var out []string
	for _, p := range a {
		if !kept[p.Path] {
			out = append(out, p.Path)
		}
	}
	return out
}

// SetRelay keeps a relay's fields on its tool, and the change beside it.
func (t *Tx) SetRelay(ctx context.Context, name string, next, old relayState, keyID string) error {
	// The class record goes with the change: cleared here, in the change's
	// own transaction, and written again from the new fields once it's
	// committed. Cleared is "not known yet", which a Card draft opens
	// nothing for, so a re-record that fails, or a draft made before it,
	// never opens what the old fields gave (a relay can make a tool
	// conditioned, which gets no opening).
	// Fixed arguments are written only when the relay sent them; COALESCE
	// keeps the tool's own otherwise (the handler never sends a removal).
	tag, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET app = $3, destructive_hint = $4, vendor_pins = $5, fixed_args = COALESCE($6, fixed_args), updated_at = now(),
			class = '', class_opens = NULL, class_conditioned = false, class_unknown = false
		WHERE tenant_id = $1 AND name = $2`, t.tenantID, name, next.App, next.DestructiveHint, pinsJSON(next.VendorPins), nullJSON(next.FixedArgs))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	o, _ := json.Marshal(old)
	n, _ := json.Marshal(next)
	_, err = t.tx.Exec(ctx, `INSERT INTO gateway.tool_patches (tenant_id, name, key_id, old, new) VALUES ($1, $2, $3, $4, $5)`,
		t.tenantID, name, keyID, o, n)
	return err
}

// recordClasses writes the account's tool class records (RecordClasses, or
// the catalog's on the store's pool).
func (h *Handler) recordClasses(ctx context.Context, tenantID string) error {
	if h.RecordClasses != nil {
		return h.RecordClasses(ctx, tenantID)
	}
	if h.Store == nil || h.Store.Pool == nil {
		return nil
	}
	_, err := gateway.PostgresCatalog{Pool: h.Store.Pool}.RecordTenantClasses(ctx, tenantID)
	return err
}

package connection

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/secret"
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
	// AppName is the app's name for people (contract.Connection.AppName).
	AppName string `json:"app_name,omitempty"`
	// VendorArgs is the relay's word that what a call sends is what the vendor
	// gets (contract.Connection.VendorArgs).
	VendorArgs bool `json:"vendor_args,omitempty"`
	// NoSignIn is the relay's word that the tool's server asks no sign-in (contract.Connection.NoSignIn). Once said, it stays.
	NoSignIn bool `json:"no_sign_in,omitempty"`
	// SchemaChecked is the SHA-256 of the input schema KIFF's own probe of
	// the relay listed when it gave the tool fixed arguments, kept on the
	// change's new side only. The stored schema isn't replaced by it.
	SchemaChecked string `json:"schema_checked,omitempty"`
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
	errMovedWhile   = errors.New("connection: the tool changed while KIFF checked its fixed arguments")
	errProbeFailed  = errors.New("connection: KIFF couldn't list the relay's tools")
	errNotListed    = errors.New("connection: the relay doesn't list the tool")
	// errSame: the relay said what KIFF holds of the tool already. Nothing is written, the account's contract and its permit
	// targets included, so a relay that says all of its tools again holds up nobody.
	errSame = errors.New("connection: the relay's fields are what KIFF holds")
)

// patchRelay brings a relay's tool up to what the relay registers today
// (K4's app and destructive_hint, step 3's vendor_pins), in place: no Card,
// held call or owner's tap changes. Only the credential that registered the
// tool may, and only for a tool whose stored URL is on a relay's host. It
// never lowers a tool's class: an app may be given to a tool kept with none,
// only one whose reviewed table names the tool (any other is left out, and
// the rest is taken), and never changed after;
// the destructive_hint may only be set. vendor_args can lower
// some calls: it says that a call's own arguments are what the vendor gets, so
// one that sends only what KIFF's reviewed row names harmless is a plain change
// (gateway Tool.sheds). Only KIFF's own row decides which. A pin may be added, changed or
// removed (a removal is logged), and every PATCH is recorded beside the
// tool, old and new values and the class each gives, with no call's
// contents. Fixed arguments, which narrow the tool, are add-only: given to a
// tool with none (contract.CheckRelayFixed), never changed or taken away. One
// more is taken beside those it has, each said again as it's kept, only where
// KIFF's own reviewed row says that it does no harm at that very value
// (gateway Tool.HarmlessAt).
func (h *Handler) patchRelay(w http.ResponseWriter, r *http.Request, c caller) {
	var req RelayFields
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "send {\"app\", \"destructive_hint\", \"vendor_pins\"}, all three, fixed_arguments or not, app_name or not, vendor_args or not, no_sign_in or not, and nothing else")
		return
	}
	if status, msg := contract.CheckRelayUpdate(req); status != 0 {
		writeErr(w, status, msg)
		return
	}
	name := r.PathValue("name")
	var old, next relayState
	var why, vendor string
	var changed, unread bool
	// Fixed arguments that a tool doesn't have yet are checked against the
	// tool as KIFF's own probe of the relay lists it now, not the schema
	// stored when it was registered (a relay may list the argument it pins
	// only since). The probe runs first, outside the account's lock.
	var seen *relaySight
	var err error
	if fixedGiven(req.FixedArgs) {
		seen, why, err = h.seeRelayTool(r.Context(), c, name, req.FixedArgs)
	}
	if err == nil {
		err = h.Store.Change(r.Context(), c.me.TenantID, func(tx *Tx) error {
			conn, err := tx.Get(r.Context(), name)
			if err != nil {
				return err
			}
			// The credential that registered it, never a person's session or
			// another key; and only a relay's tool, by its stored URL.
			if c.me.CredentialID == "" || conn.CreatedBy != c.me.CredentialID {
				return errNotYours
			}
			h := h.besideTest(r.Context(), c, conn.Mode, conn.URL, conn.Audience)
			if !h.onRelay(conn.URL) {
				return errNotRelayTool
			}
			// A server that asks no sign-in stays one, whatever the relay says or leaves out later (contract.RelayUpdate.NoSignIn): here, in
			// one place, under the account's lock, so its class and its row are written from the same word.
			old = relayState{App: conn.App, AppName: conn.AppName, DestructiveHint: conn.DestructiveHint, VendorPins: conn.VendorPins, VendorArgs: conn.VendorArgs, NoSignIn: conn.NoSignIn}
			next = relayState{App: appSlug(*req.App), AppName: cmp.Or(h.relayAppName(conn.URL, req.AppName), conn.AppName), DestructiveHint: *req.DestructiveHint, VendorPins: *req.VendorPins, VendorArgs: req.VendorArgs, NoSignIn: conn.NoSignIn || req.NoSignIn}
			fixedChanged := false
			if req.FixedArgs != nil {
				have := canonicalFixed(conn.FixedArgs)
				added, kept := fixedAdded(conn, req.FixedArgs)
				switch {
				case !kept:
					// Add-only: each it has is said again as it's kept, or the
					// change is refused (changed, widened, taken away). They were
					// checked when they were kept.
					return errFixedKept
				case have != nil && added == nil:
					old.FixedArgs, next.FixedArgs = have, have
				default:
					// Only what the tool's schema lists as a top-level string or yes or no, at
					// the one value it lists if it lists one, never where KIFF
					// reads or sets a governed value. The schema is the probe's,
					// for the tool as it was probed: the same URL, upstream tool
					// and credential, still with no fixed arguments.
					schema := conn.InputSchema
					if fixedGiven(added) {
						sealed, err := tx.sealedCredential(r.Context(), name)
						if err != nil {
							return err
						}
						if seen == nil || conn.URL != seen.url || conn.UpstreamTool != seen.tool || !bytes.Equal(sealed, seen.sealed) {
							return errMovedWhile
						}
						schema = seen.schema
					}
					want, msg := contract.CheckRelayFixed(added, schema,
						conn.IdempotencyArg, conn.AmountArg, conn.ResourceArg, conn.AmountPath, conn.ResourcePath)
					if msg != "" {
						why = msg
						return errFixedBad
					}
					if want, msg = fixedWith(have, want); msg != "" {
						why = msg
						return errFixedBad
					}
					if want != nil {
						fixedChanged = true
						sum := sha256.Sum256(schema)
						next.SchemaChecked = hex.EncodeToString(sum[:])
					}
					old.FixedArgs, next.FixedArgs = have, want
				}
			}
			vendor = conn.VendorTool
			if vendor == "" {
				vendor = conn.UpstreamTool
			}
			// An app whose table doesn't name the tool isn't given to it, and the rest of what the relay says is taken all the
			// same: its vendor's own word that a tool destroys something is never lost with an app.
			noApp := old.App == "" && next.App != "" && !gateway.TableNames(next.App, vendor)
			if noApp {
				next.App = ""
			}
			switch {
			case next.App != old.App && old.App != "":
				why = fmt.Sprintf("app %q to %q", old.App, next.App)
				return errLowers
			case old.DestructiveHint && !next.DestructiveHint:
				why = "destructive_hint true to false"
				return errLowers
			}
			if old.App == next.App && old.AppName == next.AppName && old.DestructiveHint == next.DestructiveHint && samePins(old.VendorPins, next.VendorPins) && old.VendorArgs == next.VendorArgs && old.NoSignIn == next.NoSignIn && !fixedChanged {
				// A change kept before whose class was never written again (its caller had gone): it's written now.
				if unread, err = tx.classUnread(r.Context(), name); err != nil {
					return err
				}
				return errSame
			}
			after := conn
			after.App, after.AppName, after.DestructiveHint, after.VendorPins, after.VendorArgs, after.NoSignIn = next.App, next.AppName, next.DestructiveHint, next.VendorPins, next.VendorArgs, next.NoSignIn
			if fixedChanged {
				after.FixedArgs = next.FixedArgs
			}
			old.Class = classOf(conn).Class
			next.Class = classOf(after).Class
			// Nor does any of that rest make the tool less than it was.
			if noApp && lessThan(next.Class, old.Class) {
				why = fmt.Sprintf("class %q to %q, beside an app its table doesn't give it", old.Class, next.Class)
				return errLowers
			}
			changed = true
			return tx.SetRelay(r.Context(), name, next, old, c.me.CredentialID)
		}, h.applier(r.Context(), c))
	}
	switch {
	case errors.Is(err, errSame):
		if unread {
			h.classAgain(r, c, name)
		}
		w.WriteHeader(http.StatusNoContent)
		return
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
	case errors.Is(err, errProbeFailed):
		// The relay couldn't be read: nothing was decided, so it may try again.
		writeErr(w, http.StatusBadGateway, why)
		return
	case errors.Is(err, errNotListed):
		// The relay doesn't list the tool at the URL it was registered
		// with: no fixed arguments can be checked for it, final for this
		// tool as it's registered.
		writeErr(w, http.StatusUnprocessableEntity, why)
		return
	case errors.Is(err, errMovedWhile):
		writeErr(w, http.StatusConflict, "the tool changed while KIFF checked its fixed arguments, so nothing changed; send them again")
		return
	case errors.Is(err, errFixedKept):
		writeErr(w, http.StatusConflict, "this tool's fixed arguments are kept as they are: none is changed or taken away, and one more is taken only where KIFF's own table says that it does no harm at that value")
		return
	}
	var ce contractError
	if errors.As(err, &ce) {
		h.contractFailed(w, r, http.StatusUnprocessableEntity, "KIFF could not update the account's tool contract, so the tool was not changed", ce)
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
		h.classAgain(r, c, name)
	}
	h.log(r, "relay fields updated", c, name)
	w.WriteHeader(http.StatusNoContent)
}

// classRecordLimit bounds the writing of an account's classes after a change that's kept.
const classRecordLimit = 5 * time.Second

// classAgain writes the account's classes after a relay's change, in a time of its own: the change is kept by then, and a relay
// that has stopped waiting must not leave its tool with none. If it fails the record stays cleared, which opens nothing, until
// the relay says the same again or the next start.
func (h *Handler) classAgain(r *http.Request, c caller, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), classRecordLimit)
	defer cancel()
	if err := h.recordClasses(ctx, c.me.TenantID); err != nil && h.Logger != nil {
		h.Logger.WarnContext(ctx, "connections: a relay's change wasn't recorded in the tool's class yet",
			slog.String("tenant", c.me.TenantID), slog.String("tool", name), slog.String("err", err.Error()))
	}
}

// classUnread says name's class was cleared by a change and never written again.
func (t *Tx) classUnread(ctx context.Context, name string) (bool, error) {
	var none bool
	err := t.tx.QueryRow(ctx, `SELECT COALESCE(class, '') = '' FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, t.tenantID, name).Scan(&none)
	return none, err
}

// relaySight is a relay's tool as KIFF saw it before it gave it fixed
// arguments: where it was and with which sealed credential, and the input
// schema KIFF's own probe of it listed then.
type relaySight struct {
	url, tool string
	sealed    []byte
	schema    json.RawMessage
}

// fixedGiven reports whether raw is fixed arguments to give: a JSON object
// with at least one argument.
func fixedGiven(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && len(m) > 0
}

// seeRelayTool probes the relay for the tool the caller would give fixed
// arguments, before the change takes the account's lock: the tool's stored
// URL, credential and upstream name, the same tools/list read registration
// makes. Only the key that registered it, and only a relay's tool, ever
// sends KIFF's probe. A tool that has each of them already, or that they'd
// change, isn't probed: they're compared with what's kept. A probe that fails (502: try again), or
// a listing without the tool (422: final for it as registered), refuses the
// change; there is no fallback.
func (h *Handler) seeRelayTool(ctx context.Context, c caller, name string, fixed json.RawMessage) (*relaySight, string, error) {
	conn, err := h.Store.Get(ctx, c.me.TenantID, name)
	if err != nil {
		return nil, "", err
	}
	if c.me.CredentialID == "" || conn.CreatedBy != c.me.CredentialID {
		return nil, "", errNotYours
	}
	if !h.besideTest(ctx, c, conn.Mode, conn.URL, conn.Audience).onRelay(conn.URL) {
		return nil, "", errNotRelayTool
	}
	if added, kept := fixedAdded(conn, fixed); !kept || added == nil {
		return nil, "", nil
	}
	cred, sealed, err := h.Store.openCredential(ctx, c.me.TenantID, name)
	if err != nil {
		return nil, "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeLimit)
	defer cancel()
	// Two refusals a relay can tell apart: KIFF couldn't read the listing
	// (try again later), or the listing doesn't hold the tool (final for
	// this tool, as listed at its stored URL).
	tools, err := h.listTools(probeCtx, conn.URL, cred)
	if err != nil {
		return nil, secret.Redact("KIFF checks fixed_arguments against the tool as its server lists it, and couldn't list the tools: "+err.Error(), cred), errProbeFailed
	}
	names := make([]string, 0, len(tools))
	for i := range tools {
		if tools[i].Name == conn.UpstreamTool {
			return &relaySight{url: conn.URL, tool: conn.UpstreamTool, sealed: sealed, schema: tools[i].InputSchema}, "", nil
		}
		names = append(names, tools[i].Name)
	}
	if len(names) > 20 {
		names = append(names[:20], "…")
	}
	return nil, "KIFF checks fixed_arguments against the tool as its server lists it, and couldn't: the server has no tool named " +
		conn.UpstreamTool + "; it lists: " + strings.Join(names, ", "), errNotListed
}

// fixedAdded is what given has beside the fixed arguments that c keeps, nil where nothing; and whether it may be taken: each that's
// kept is in it just as it's kept, and what's added to them is harmless by KIFF's own row.
func fixedAdded(c Connection, given json.RawMessage) (added json.RawMessage, kept bool) {
	have := canonicalFixed(c.FixedArgs)
	if have == nil {
		return given, true
	}
	var was, now map[string]any
	if json.Unmarshal(have, &was) != nil || json.Unmarshal(given, &now) != nil {
		return nil, false
	}
	for k, v := range was {
		at, ok := now[k]
		if !ok || !reflect.DeepEqual(v, at) {
			return nil, false
		}
		delete(now, k)
	}
	if len(now) == 0 {
		return nil, true
	}
	added, _ = json.Marshal(now)
	return added, classedToolOf(c).HarmlessAt(added)
}

// fixedWith is a tool's kept fixed arguments with those added, in one canonical form, or why they're too many.
func fixedWith(have, added json.RawMessage) (json.RawMessage, string) {
	if have == nil || added == nil {
		return added, ""
	}
	all := map[string]any{}
	_, _ = json.Unmarshal(have, &all), json.Unmarshal(added, &all)
	b, _ := json.Marshal(all)
	switch {
	case len(all) > contract.MaxFixedArgs:
		return nil, "fixed_arguments can fix at most " + strconv.Itoa(contract.MaxFixedArgs) + " arguments"
	case len(b) > contract.MaxFixedArgsBytes:
		return nil, "fixed_arguments is too long"
	}
	return b, ""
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
	tag, err := t.tx.Exec(ctx, `UPDATE gateway.tools SET app = $3, destructive_hint = $4, vendor_pins = $5, fixed_args = COALESCE($6, fixed_args), vendor_args = $7, app_name = $8, no_sign_in = $9, updated_at = now(),
			class_last = COALESCE(NULLIF(class, ''), class_last), class = '', class_opens = NULL, class_conditioned = false, class_unknown = false, class_unproved = false, class_floor = '', class_known = false, class_hands_out = NULL, amount_unit_said = false, class_sheds = false, class_reaches = NULL, class_said_of = '', class_runs_text = NULL, class_by_itself = ''
		WHERE tenant_id = $1 AND name = $2`, t.tenantID, name, next.App, next.DestructiveHint, pinsJSON(next.VendorPins), nullJSON(next.FixedArgs), next.VendorArgs, next.AppName, next.NoSignIn)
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

// lessThan says whether a tool of the class is lets by a call that one of the class was didn't.
func lessThan(is, was string) bool { return contract.ClassRank(is) < contract.ClassRank(was) }

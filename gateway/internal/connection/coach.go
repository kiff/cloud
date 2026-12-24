package connection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// connectCoach serves POST /v1/connections/coach {connections}: Coach's own
// tools on KIFF's fixed list (contract's coach.json) that the account gave
// already, connected again as KIFF has them now, with no new signature. What
// the account gave is what's connected: being on KIFF's list gives nothing,
// so a tool added to it later is asked for. A tool that a job's one yes gave
// (Handler.CoachURL) is connected here for the first time too. Each is checked as the batch
// checks one, and also:
//   - its name is on the list, the account gave it, and it is that tool
//     (tool == name), with the list's read mark;
//   - it is the account's control server, in verify mode, never by a
//     connector key;
//   - it is at the address where the account's Coach tools already are, on
//     one of the platform's control hosts: the address the first consent
//     signed. An account with none has given nothing yet, and gets nothing.
//
// The two tools of a taf's phone line (contract.PhoneListed) are connected the
// same way, each whole as KIFF writes it and only at tafs cloud's phone
// address. It allows nothing: KIFF refuses both until the taf's person signs a
// Card that names the number.
//
// The contract and permit targets it would write go to apps/api first, which
// grants that exact write only when it renews Coach tools the account has and
// changes nothing else (CoachGrant). Without its grant, nothing is connected.
func (h *Handler) connectCoach(w http.ResponseWriter, r *http.Request, c caller) {
	if c.me.IsConnector() {
		writeErr(w, http.StatusForbidden, "a connector key never connects Coach's tools")
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 256<<10+1))
	if err != nil || len(b) > 256<<10 {
		writeErr(w, http.StatusBadRequest, "the request body must be a JSON object with the documented fields")
		return
	}
	var req batchRequest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "the request body must be a JSON object with the documented fields")
		return
	}
	if msg := checkBatch(req.Connections); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	existing, err := h.Store.List(r.Context(), c.me.TenantID)
	if err != nil {
		h.fail(w, r, "connect coach", err)
		return
	}
	home := coachHome(existing)
	// A job's one yes gave these too: connected for the first time, while that yes isn't carried out (draft_coach.go in
	// apps/api). Where Coach has no tool yet, they go to KIFF's own address for them, never the caller's.
	var signed []string
	if h.CoachURL != "" && gateway.OnControlHost(h.CoachURL) && !slices.ContainsFunc(existing, func(e Connection) bool { return coachGiven(e) && e.URL != h.CoachURL }) {
		if signed, err = h.API.CoachGiven(r.Context(), c.key); err != nil {
			h.fail(w, r, "connect coach", err)
			return
		}
		if len(signed) > 0 {
			home = h.CoachURL
		}
	}
	if home == "" {
		writeErr(w, http.StatusForbidden, "Coach's tools haven't been given on this account yet: give them once, with the device's approval")
		return
	}
	for i := range req.Connections {
		one := &req.Connections[i]
		if phone, ok := contract.PhoneListed(one.Name); ok {
			if !phoneAsWritten(one.createRequest, phone, home) {
				writeErr(w, http.StatusForbidden, one.Name+" is connected only as KIFF writes it, at tafs cloud's own phone address")
				return
			}
			// One connected before KIFF named its app is connected again.
			one.Replace = true
			continue
		}
		if why := coachRefused(one.createRequest, home, signed, existing); why != "" {
			writeErr(w, http.StatusForbidden, one.Name+why)
			return
		}
	}
	toMake, kept, replaced, status, msg := h.planBatch(r.Context(), withListCache(r.Context()), c, req.Connections, existing)
	if status == http.StatusInternalServerError {
		h.fail(w, r, "connect coach", errors.New(msg))
		return
	}
	if status != 0 {
		writeErr(w, status, msg)
		return
	}
	for _, conn := range toMake {
		if !conn.Control || conn.Mode != gateway.ModeVerify {
			writeErr(w, http.StatusForbidden, conn.Name+" is connected only as the account's control server, in verify mode")
			return
		}
	}
	made := make([]string, 0, len(toMake))
	if len(toMake) > 0 {
		err = h.Store.Change(r.Context(), c.me.TenantID, func(tx *Tx) error {
			for _, name := range replaced {
				if err := tx.Delete(r.Context(), name); err != nil {
					return err
				}
			}
			for _, conn := range toMake {
				if err := tx.Insert(r.Context(), conn, ""); err != nil {
					return err
				}
			}
			return nil
		}, h.coachWriter(r.Context(), c))
		if errors.Is(err, ErrExists) {
			writeErr(w, http.StatusConflict, "a tool was connected meanwhile; ask again")
			return
		}
		var ce contractError
		if errors.As(err, &ce) {
			writeErr(w, http.StatusForbidden, "KIFF didn't grant this change to Coach's tools, so none was connected: "+ce.Error())
			return
		}
		if err != nil {
			h.fail(w, r, "connect coach", err)
			return
		}
		for _, conn := range toMake {
			made = append(made, conn.Name)
			h.log(r, "tool connected", c, conn.Name, slog.Bool("coach_list", true))
			h.logClass(r, c, conn)
		}
	}
	status = http.StatusOK
	if len(made) > 0 {
		status = http.StatusCreated
	}
	if kept == nil {
		kept = []string{}
	}
	if replaced == nil {
		replaced = []string{}
	}
	out := map[string]any{"connected": made, "already": kept, "replaced": replaced}
	writeJSON(w, status, out)
}

// phoneApp is the app of a phone line's tool on tafs cloud's own host, for
// every way of connecting one: tafs cloud names none, and with none KIFF's
// reviewed table wouldn't be read, so a claim or a release would run on a
// Card's count of calls, not as money. "" for any other tool.
func phoneApp(control bool, url, tool string) string {
	if _, ok := contract.PhoneListed(tool); ok && control && gateway.OnControlHost(url) {
		return contract.PhoneApp
	}
	return ""
}

// phoneAsWritten says whether req is phone's tool exactly as KIFF writes it, on
// an account whose Coach tools are at home.
func phoneAsWritten(req createRequest, phone contract.PhoneTool, home string) bool {
	at, ok := contract.PhoneAddress(home)
	return ok && reflect.DeepEqual(req, phoneRequest(phone, at))
}

// phoneRequest is the one request that connects t, at tafs cloud's phone
// address.
func phoneRequest(t contract.PhoneTool, at string) createRequest {
	return createRequest{Name: t.Name, URL: at, Tool: t.Name, Mode: string(gateway.ModeVerify), Audience: at, Control: true,
		IdempotencyArg: t.OperationArg, ResourceArg: t.ResourceArg, AmountArg: t.AmountArg, AmountUnit: t.AmountUnit}
}

// coachGiven says whether e is one of Coach's listed tools, given on this account: connected as tafs cloud's own.
func coachGiven(e Connection) bool {
	_, listed := contract.CoachListed(e.Name)
	return listed && e.Control && e.Mode == gateway.ModeVerify && gateway.OnControlHost(e.URL)
}

// coachHome is the one address the account's listed Coach tools are at, on a
// platform control host; "" when it has none there, or they disagree.
func coachHome(existing []Connection) string {
	home := ""
	for _, e := range existing {
		if !coachGiven(e) {
			continue
		}
		if home != "" && home != e.URL {
			return ""
		}
		home = e.URL
	}
	return home
}

// coachWriter is how a Coach change is written: a phone's session only with
// apps/api's grant for it (coachApplier); a person's own session writes the
// contract itself, as its batch does, with no grant to ask for.
func (h *Handler) coachWriter(ctx context.Context, c caller) func([]gateway.Tool) error {
	if c.me.DeviceSession {
		return h.coachApplier(ctx, c)
	}
	return h.applier(ctx, c)
}

// coachApplier writes the account's contract and permit targets as the batch
// does, but only with apps/api's grant for exactly that contract and those
// targets (CoachGrant): apps/api checks the change renews listed Coach tools
// the account has, and nothing else.
func (h *Handler) coachApplier(ctx context.Context, c caller) func([]gateway.Tool) error {
	return func(tools []gateway.Tool) error {
		y, err := gateway.Contract(tools)
		if err != nil {
			return contractError{err}
		}
		ts := permitTargets(tools)
		grant, before, err := h.API.CoachGrant(ctx, c.key, y, ts)
		if err != nil {
			return contractError{err}
		}
		// Each write says what it replaces, as apps/api checked it: it lands
		// only over that.
		ctx := kiffapi.WithDeviceGrant(ctx, grant)
		if err := h.API.ApplyDomain(kiffapi.WithWriteBefore(ctx, before.Contract), c.key, gateway.Domain, y); err != nil {
			return contractError{err}
		}
		if err := h.API.SetPermitTargets(kiffapi.WithWriteBefore(ctx, before.Targets), c.key, ts); err != nil {
			return contractError{err}
		}
		return nil
	}
}

// coachRefused is why one isn't connected with no other signature, after its name, or "": it's a tool of KIFF's list, as the
// list has it, that the account has at home, or that a job's yes gave (signed) and whose permits are for home.
func coachRefused(one createRequest, home string, signed []string, existing []Connection) string {
	listed, ok := contract.CoachListed(one.Name)
	given := slices.Contains(signed, one.Name)
	switch {
	case !ok:
		return " isn't on KIFF's list of Coach's own tools, so it's given with the device's approval"
	case one.Tool != one.Name:
		return " is connected only as the tool of that name"
	case !given && !slices.ContainsFunc(existing, func(e Connection) bool { return e.Name == one.Name && e.URL == home && coachGiven(e) }):
		return " hasn't been given on this account, so it's given with the device's approval"
	case one.ReadOnly != (listed.Kind == contract.CoachRead):
		return "'s read mark isn't the one KIFF's list gives it"
	case one.URL != home:
		return " is connected only where Coach's tools already are"
	case given && one.Audience != home:
		return "'s permits are for where Coach's tools are, and nowhere else"
	}
	return ""
}

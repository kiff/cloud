package connection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// connectCoach serves POST /v1/connections/coach {connections}: Coach's own
// tools on KIFF's fixed list (contract's coach.json), connected with no new
// signature once the account's first consent gave Coach its tools. Each is
// checked as the batch checks one, and also:
//   - its name is on the list, and it is that tool (tool == name), with the
//     list's read mark;
//   - it is the account's control server, in verify mode, never by a
//     connector key;
//   - it is at the address where the account's Coach tools already are, on
//     one of the platform's control hosts: the address the first consent
//     signed. An account with none has given nothing yet, and gets nothing.
//
// The contract and permit targets it would write go to apps/api first, which
// grants that exact write only when it adds or replaces listed Coach tools
// and nothing else (CoachGrant). Without its grant, nothing is connected.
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
	if msg := checkBatch(req.Connections, false); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	// Coach's tools are given with no new signature, so nothing here is
	// signed for a draft to ride on.
	if present(req.Draft) || present(req.Notice) {
		writeErr(w, http.StatusBadRequest, "Coach's batch connects tools only: a draft is signed with the batch itself")
		return
	}
	existing, err := h.Store.List(r.Context(), c.me.TenantID)
	if err != nil {
		h.fail(w, r, "connect coach", err)
		return
	}
	home := coachHome(existing)
	if home == "" {
		writeErr(w, http.StatusForbidden, "Coach's tools haven't been given on this account yet: give them once, with the device's approval")
		return
	}
	for i := range req.Connections {
		one := &req.Connections[i]
		listed, ok := contract.CoachListed(one.Name)
		switch {
		case !ok:
			writeErr(w, http.StatusForbidden, one.Name+" isn't on KIFF's list of Coach's own tools, so it's given with the device's approval")
			return
		case one.Tool != one.Name:
			writeErr(w, http.StatusForbidden, one.Name+" is connected only as the tool of that name")
			return
		case one.ReadOnly != (listed.Kind == contract.CoachRead):
			writeErr(w, http.StatusForbidden, one.Name+"'s read mark isn't the one KIFF's list gives it")
			return
		case one.URL != home:
			writeErr(w, http.StatusForbidden, one.Name+" is connected only where Coach's tools already are")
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
	// Coach's Cards signed with the ceiling gain what's now connected, inside
	// it. The tools stay connected if this fails: asking again grows them.
	if cards, err := h.API.CoachCards(r.Context(), c.key); err != nil {
		h.log(r, "coach's cards not grown", c, "", slog.String("err", err.Error()))
		out["cards_error"] = "Coach's Cards didn't gain the tools yet; ask again"
	} else {
		if cards == nil {
			cards = []kiffapi.CoachCard{}
		}
		out["cards"] = cards
	}
	writeJSON(w, status, out)
}

// coachHome is the one address the account's listed Coach tools are at, on a
// platform control host; "" when it has none there, or they disagree.
func coachHome(existing []Connection) string {
	home := ""
	for _, e := range existing {
		if _, ok := contract.CoachListed(e.Name); !ok || !e.Control || e.Mode != gateway.ModeVerify || !gateway.OnControlHost(e.URL) {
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
// targets (CoachGrant): apps/api checks the change adds or replaces listed
// Coach tools and nothing else.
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

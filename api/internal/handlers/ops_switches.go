package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/switches"
)

// WithOpsSwitches mounts the kill switches on the operator API: list them,
// and turn one off or back on, each change audited with its reason.
func WithOpsSwitches(store switches.Store) OpsOption {
	return func(h *OpsHandler) { h.switches = store }
}

// listSwitches serves GET /v1/ops/switches: every switch, on or off, with
// its last change.
func (h *OpsHandler) listSwitches(w http.ResponseWriter, r *http.Request) {
	all, err := h.switches.All(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the switches couldn't be read; try again"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"switches": all})
}

// setSwitch serves POST /v1/ops/switches/{name} {on, reason}: an operator
// turns a feature off (or back on) at runtime, with no deploy. The reason is
// required; the change is audited before it's made, so no switch moves
// unrecorded.
func (h *OpsHandler) setSwitch(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	// A switch is the operators' and the owner's, never a runtime key's: an
	// agent's or a taf's key changes none, whatever its subject.
	if id.AgentID != "" || id.APIKey {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a switch is changed by a person, never by a key"})
		return
	}
	name := r.PathValue("name")
	if !switches.Valid(name) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such switch: " + name + " (" + strings.Join(switches.Known, ", ") + ")"})
		return
	}
	var body struct {
		On     *bool  `json:"on"`
		Reason string `json:"reason"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.On == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `the body is {"on": true|false, "reason": "…"}`})
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" || len(reason) > 500 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "say why, in at most 500 characters: the reason is kept with the change"})
		return
	}
	all, err := h.switches.All(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the switches couldn't be read; try again"})
		return
	}
	was := true
	for _, s := range all {
		if s.Name == name {
			was = s.On
		}
	}
	entry := operatoraudit.Entry{OperatorSubject: id.Subject, Action: operatoraudit.ActionSwitch, Reason: reason,
		Metadata: map[string]any{"switch": name, "from": was, "to": *body.On}}
	if err := h.audit.Record(r.Context(), entry); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the change couldn't be recorded, so it wasn't made; try again"})
		return
	}
	s := switches.Switch{Name: name, On: *body.On, Reason: reason, ChangedBy: id.Subject, ChangedAt: time.Now().UTC()}
	if err := h.switches.Set(r.Context(), s); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "recorded, but the switch couldn't be changed; try again"})
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// Switches serves GET /v1/switches to any signed-in caller (planque, tafs
// cloud, the apps): each switch's name and whether it's on. A reader reads
// it at most every 10 s, and counts every switch off when a read fails.
// This path has no write.
type Switches struct{ Store switches.Store }

func (s Switches) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/switches", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.IdentityFrom(r.Context()); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in"})
			return
		}
		all, err := s.Store.All(r.Context())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the switches couldn't be read; count them off"})
			return
		}
		on := map[string]bool{}
		for _, sw := range all {
			on[sw.Name] = sw.On
		}
		writeJSON(w, http.StatusOK, map[string]any{"switches": on, "read_every_seconds": int(switches.ReadEvery / time.Second)})
	})
}

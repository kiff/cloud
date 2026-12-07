package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tenant"
)

// setShownName sets the name the account's tafs write on behalf of, or
// clears it with an empty name. Like the account's name, only its owner
// or an admin may, never an agent's key: an agent never decides whose
// name it writes under.
func (h *MeHandler) setShownName(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a session or key is required"})
		return
	}
	if id.AgentID != "" || !can(id, membership.CapAccountSettings) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the account's owner or an admin can change this"})
		return
	}
	var body struct {
		Name *string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Name == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `the body must be {"name": "..."}; an empty name clears it`})
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provide one JSON object"})
		return
	}
	var value any // nil clears
	name := ""
	if strings.TrimSpace(*body.Name) != "" {
		n, valid := tenant.ParseShownName(*body.Name)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the name needs 1 to 80 characters and at most 261 bytes in UTF-8, on one line, with no hidden characters"})
			return
		}
		value, name = n, n
	}
	if err := h.tenants.SetMetadata(r.Context(), id.Tenant, tenant.MetadataKeyShownName, value); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the name could not be saved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"shown_name": name})
}

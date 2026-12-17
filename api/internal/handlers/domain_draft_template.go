package handlers

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/templates"
)

// StandardDomains are the catalogue's domains Coach offers at Setup, in the
// owner's order: refunds, invoices and the support desk. Coach's setup key
// saves a draft of these and no other; a person may draft any template.
var StandardDomains = []string{"card-refund", "invoices", "support-desk"}

// templateDraft is the YAML a draft saved by its slug holds: the catalogue's
// own bytes for ?template=<slug>, and nothing from the call. The request
// carries that one query parameter, once, and no body; anything else is
// refused, never ignored. setupKey limits the slug to StandardDomains; any
// other slug, or one the catalogue doesn't hold, is 404.
func templateDraft(w http.ResponseWriter, r *http.Request, setupKey bool) ([]byte, bool) {
	q := r.URL.Query()
	if len(q) != 1 || len(q["template"]) != 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a template draft takes ?template=<slug> once, and no other parameter"})
		return nil, false
	}
	var one [1]byte
	if n, _ := io.ReadFull(r.Body, one[:]); n > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a template draft takes no body: KIFF writes it from its catalogue"})
		return nil, false
	}
	slug := q.Get("template")
	if slug != strings.ToLower(strings.TrimSpace(slug)) || slug == "" || setupKey && !slices.Contains(StandardDomains, slug) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "template not found"})
		return nil, false
	}
	tmpl, err := templates.Get(slug)
	if err != nil {
		if errors.Is(err, templates.ErrTemplateNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "template not found"})
			return nil, false
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "template lookup failed"})
		return nil, false
	}
	return slices.Clone(tmpl.YAML), true
}

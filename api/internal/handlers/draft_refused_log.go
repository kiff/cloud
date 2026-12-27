package handlers

import (
	"log/slog"
	"net/http"
	"regexp"
)

// refusedAs finds a refusal's own code in its answer (card_not_a_rule), or beside its sentence (reason), as KIFF writes one: never a sentence, which may hold what
// was sent. A quotation mark inside a sentence is escaped, so none reads as this field.
var refusedAs = regexp.MustCompile(`"(?:error|reason)":"([a-z][a-z0-9_]{2,59})"`)

// sayingWhy answers as next does, and writes the code of a draft it refuses in KIFF's log. A refusal that has none is "unnamed"
// there, and its sentence stays out of it.
func (h *MandatesHandler) sayingWhy(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := &answerRecorder{ResponseWriter: w}
		next(rec, r)
		if rec.status < http.StatusBadRequest {
			return
		}
		reason := "unnamed"
		if m := refusedAs.FindSubmatch(rec.head); m != nil {
			reason = string(m[1])
		}
		h.logger.InfoContext(r.Context(), "agent draft: refused", slog.String("route", r.Pattern), slog.Int("status", rec.status), slog.String("reason", reason))
	}
}

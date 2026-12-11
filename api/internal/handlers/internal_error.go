package handlers

import (
	"log/slog"
	"net/http"
)

// internalErrorBody is every 500's answer: fixed, so an internal error's own
// text (a database's, a store's) never reaches the caller. The detail goes to
// the log.
var internalErrorBody = map[string]string{"error": "internal_error"}

// writeInternal answers a 500 with internalErrorBody and logs what failed,
// by the route's pattern (never its path, which holds ids).
func writeInternal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Default().ErrorContext(r.Context(), "internal error", slog.String("route", r.Pattern), slog.String("err", err.Error()))
	writeJSON(w, http.StatusInternalServerError, internalErrorBody)
}

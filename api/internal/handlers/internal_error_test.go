package handlers

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A 500 answers a fixed message: the internal error's own text goes to the
// log, never to the caller.
func TestAnInternalErrorsTextStaysInTheLog(t *testing.T) {
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	defer slog.SetDefault(was)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/things/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeInternal(w, r, errors.New(`pq: relation "secret_table" does not exist`))
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/things/acct_123", nil))
	if rec.Code != http.StatusInternalServerError || strings.TrimSpace(rec.Body.String()) != `{"error":"internal_error"}` {
		t.Fatalf("the answer: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logged.String(), "secret_table") || !strings.Contains(logged.String(), "GET /v1/things/{id}") {
		t.Fatalf("the log should hold the error and the route's pattern: %s", logged.String())
	}
	if strings.Contains(logged.String(), "acct_123") {
		t.Fatalf("the log holds the path's id: %s", logged.String())
	}
}

// No handler answers a 500 with an error's own text: each goes through
// writeInternal, or answers internalErrorBody after logging it.
func TestNoHandlerAnswersAFiveHundredWithItsErrorText(t *testing.T) {
	raw := regexp.MustCompile(`StatusInternalServerError[^\n]*\.Error\(\)`)
	files, _ := filepath.Glob("*.go")
	read := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		read++
		for _, m := range raw.FindAll(b, -1) {
			t.Errorf("%s answers a 500 with an error's text: %s", f, m)
		}
	}
	if read < 50 {
		t.Fatalf("read %d files: the scan isn't reading the handlers", read)
	}
}

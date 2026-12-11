package handlers

import (
	"bytes"
	"errors"
	"io/fs"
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

// No route in the API answers a 500 with an error's own text, in this
// package or any other: each goes through writeInternal (auth's through
// writeJSONError, which fixes a 5xx's answer), or answers internalErrorBody
// after logging it.
func TestNoHandlerAnswersAFiveHundredWithItsErrorText(t *testing.T) {
	raw := regexp.MustCompile(`StatusInternalServerError[^\n]*\.Error\(\)|\.Error\(\)[^\n]*StatusInternalServerError`)
	read := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		read++
		for _, m := range raw.FindAll(b, -1) {
			t.Errorf("%s answers a 500 with an error's text: %s", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 200 {
		t.Fatalf("read %d files: the scan isn't reading the API", read)
	}
}

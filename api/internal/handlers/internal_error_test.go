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

// No route in the API answers a 5xx with an error's own text, in this
// package or any other. A line is refused when it names a 5xx (http's
// constant or a literal 5xx number) and either calls .Error() or passes err
// to a helper that isn't one of those that fix a 5xx's answer (each tested
// on its own: writeInternal and writeServerError here, writeReceiptError
// with a failing store, auth's writeJSONError).
func TestNoHandlerAnswersAFiveHundredWithItsErrorText(t *testing.T) {
	const fiveXX = `(?:http\.Status(?:InternalServerError|NotImplemented|BadGateway|ServiceUnavailable|GatewayTimeout)|\b5\d\d\b)`
	withText := regexp.MustCompile(fiveXX + `[^\n]*\.Error\(\)|\.Error\(\)[^\n]*` + fiveXX)
	passesErr := regexp.MustCompile(`(\w+)\(w,(?: r,)? ` + fiveXX + `, err\)`)
	fixes := map[string]bool{"writeServerError": true, "writeJSONError": true, "writeReceiptError": true}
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
		for i, line := range strings.Split(string(b), "\n") {
			if withText.MatchString(line) {
				t.Errorf("%s:%d answers a 5xx with an error's text: %s", path, i+1, strings.TrimSpace(line))
			}
			for _, m := range passesErr.FindAllStringSubmatch(line, -1) {
				if !fixes[m[1]] {
					t.Errorf("%s:%d passes a 5xx's error to %s, which isn't known to keep its text out: %s", path, i+1, m[1], strings.TrimSpace(line))
				}
			}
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

// writeServerError keeps a 503's status and fixes its body.
func TestAFiveOhThreeKeepsItsTextOut(t *testing.T) {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/v1/x", nil)
	writeServerError(rec, r, http.StatusServiceUnavailable, errors.New(`approvals store: connection refused (approvals-secret)`))
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "approvals-secret") || !strings.Contains(rec.Body.String(), `"internal_error"`) {
		t.Fatalf("a 503: %d %s", rec.Code, rec.Body.String())
	}
}

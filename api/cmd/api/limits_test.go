package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/handlers"
)

// The server sets every timeout, not only the header's: nothing in front of
// it does.
func TestTheAPIServerSetsItsTimeouts(t *testing.T) {
	s := newAPIServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Fatalf("timeouts: header %v, read %v, write %v, idle %v", s.ReadHeaderTimeout, s.ReadTimeout, s.WriteTimeout, s.IdleTimeout)
	}
	if maxRequestBody < handlers.MaxDecideBody {
		t.Fatalf("the server's body cap %d is below the largest a route reads (%d)", maxRequestBody, handlers.MaxDecideBody)
	}
}

// Every body is capped, whatever the route: one that says it's larger is
// refused before it's read, and one that runs past the cap fails its read.
func TestEveryRequestBodyIsCapped(t *testing.T) {
	var readErr error
	var read int
	h := capBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		read, readErr = len(b), err
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Said larger: 413, and the route never runs.
	req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(make([]byte, maxRequestBody+1)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge || read != 0 {
		t.Fatalf("a body said to be one byte over: %d, read %d", res.StatusCode, read)
	}

	// Sent without a length, one byte over: the read fails at the cap.
	req, _ = http.NewRequest(http.MethodPost, srv.URL, io.MultiReader(strings.NewReader(strings.Repeat("a", maxRequestBody)), strings.NewReader("b")))
	req.ContentLength = -1
	res, err = http.DefaultClient.Do(req)
	if err == nil {
		res.Body.Close()
	}
	var tooLarge *http.MaxBytesError
	if !errors.As(readErr, &tooLarge) || read > maxRequestBody {
		t.Fatalf("a streamed body one byte over: read %d, err %v", read, readErr)
	}

	// At the cap, the whole body is read.
	readErr, read = nil, 0
	req, _ = http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(make([]byte, 1024)))
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if readErr != nil || read != 1024 {
		t.Fatalf("a small body: read %d, err %v", read, readErr)
	}
}

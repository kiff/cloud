package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/region"
	"github.com/kiff/cloud/api/internal/stack"
	"github.com/kiff/cloud/api/internal/stream"
)

// frontServer is the server main builds (newAPIServer around apiFront),
// with its write and read timeouts cut to 300 ms, around the live event
// stream and a route that reads its body. The routes stand behind a person's
// identity, as the auth middleware puts it.
func frontServer(t *testing.T, b *stream.Broker) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	handlers.NewStreamHandler(b, logger).Register(mux)
	mux.HandleFunc("POST /v1/read", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, "read", http.StatusBadRequest)
		}
	})
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithIdentity(r.Context(), auth.Identity{Tenant: "t1", Subject: "u",
			MemberRole: membership.RoleViewer, Roles: membership.IdentityRoles(membership.RoleViewer)})
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
	srv := httptest.NewUnstartedServer(nil)
	srv.Config = newAPIServer("", apiFront(routes, region.NewGate(nil, nil, logger), stack.Production.TafsWeb, logger))
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Config.ReadTimeout = 300 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// Through the server main builds, a body over the cap is refused before any
// route reads it.
func TestTheServerMainBuildsRefusesABodyOverTheCap(t *testing.T) {
	srv := frontServer(t, stream.NewBroker())
	res, err := http.Post(srv.URL+"/v1/read", "application/json", bytes.NewReader(make([]byte, maxRequestBody+1)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("a body one byte over the cap: %d, want 413", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/v1/read", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("a small body: %d, want 200", res.StatusCode)
	}
}

// Through the server main builds, every wrapper lets the stream lift its
// deadlines: an event published well past the write timeout still arrives.
func TestTheServerMainBuildsKeepsTheStreamPastItsWriteTimeout(t *testing.T) {
	b := stream.NewBroker()
	srv := frontServer(t, b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/me/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	for b.SubscriberCount("t1") == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(time.Second) // past the 300 ms write timeout
	b.Publish("t1", stream.Event{Type: "decision", Data: map[string]any{"outcome": "allowed"}})
	deadline := time.After(3 * time.Second)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("the stream ended before an event published past the write timeout")
			}
			if strings.HasPrefix(l, "event: decision") {
				return
			}
		case <-deadline:
			t.Fatal("no event a second past the write timeout")
		}
	}
}

// main serves through apiFront, the chain these tests run, and nothing else.
func TestMainServesThroughAPIFront(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "newAPIServer("); n != 1 || !strings.Contains(string(src), "newAPIServer(*addr, apiFront(handler, regionGate, at.TafsWeb, logger))") {
		t.Fatal("main's server isn't newAPIServer around apiFront, which the front tests check")
	}
}

// main makes its logger the default, so the internal errors that handlers
// log through slog.Default (writeInternal, writeServerError, auth's
// writeJSONError) land in the API's own log.
func TestMainLogsInternalErrorsWithItsOwnLogger(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "slog.SetDefault(logger)") {
		t.Fatal("main doesn't make its logger the default: an internal error's text would go to stderr's default, not the API's log")
	}
}

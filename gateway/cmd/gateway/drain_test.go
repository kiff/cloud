package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A call in flight when the gateway is told to stop answers in full, and
// serve returns only after it has, so the pool and the logger it uses are
// never closed under it. A new call after the stop isn't taken.
func TestAStoppingGatewayLetsACallInFlightFinish(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	inside, release := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(inside)
		<-release
		_, _ = io.WriteString(w, "answered")
	})}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, ln, 5*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	answer := make(chan string, 1)
	go func() {
		res, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			answer <- "error: " + err.Error()
			return
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		answer <- string(b)
	}()
	<-inside
	stop() // SIGTERM, with the call in flight.
	select {
	case err := <-done:
		t.Fatalf("serve returned with a call in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := http.Get("http://" + ln.Addr().String() + "/"); err == nil {
		t.Fatal("a new call was taken after the stop")
	}
	close(release)
	if got := <-answer; got != "answered" {
		t.Fatalf("the call in flight: %q", got)
	}
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
}

// The drain is bounded: a call still running at its end is cut, and serve
// returns with the reason, so systemd never has to kill the process.
func TestAStoppingGatewayWaitsNoLongerThanItsDrain(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	inside := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(inside)
		time.Sleep(5 * time.Second)
	})}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, srv, ln, 200*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	go func() { _, _ = http.Get("http://" + ln.Addr().String() + "/") }()
	<-inside
	start := time.Now()
	stop()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "drain") || time.Since(start) > 2*time.Second {
			t.Fatalf("serve after its drain: %v, %v", err, time.Since(start))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve waited past its drain")
	}
}

// The drain covers two whole forwards with a margin, and fits inside the time
// systemd gives the unit to stop (90 seconds unless the unit sets its own).
func TestTheDrainCoversAForwardAndFitsSystemdsStop(t *testing.T) {
	// Two forwards: a pay answered late reads its checkout again, then pays.
	if drainTimeout < 2*forwardTimeout+10*time.Second {
		t.Fatalf("drain %v doesn't cover two forwards of %v with a margin", drainTimeout, forwardTimeout)
	}
	unit, err := os.ReadFile("../../../scripts/systemd/kiff-gateway@.service")
	if err != nil {
		t.Fatal(err)
	}
	stopLimit := 90 * time.Second
	if m := regexp.MustCompile(`(?m)^TimeoutStop(?:Sec)?=(\d+)s?$`).FindSubmatch(unit); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		stopLimit = time.Duration(n) * time.Second
	}
	if drainTimeout+10*time.Second > stopLimit {
		t.Fatalf("drain %v leaves no room in the unit's %v stop", drainTimeout, stopLimit)
	}
}

// A listener that fails under the server is the server's own error, never a
// clean stop: serve answers it, so the process exits non-zero and systemd
// starts it again.
func TestAFailedListenerIsServesError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.NotFoundHandler()}
	done := make(chan error, 1)
	go func() {
		done <- serve(context.Background(), srv, ln, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	time.Sleep(100 * time.Millisecond)
	_ = ln.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("serve answered nil for a listener that failed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve didn't return when its listener failed")
	}
}

// The gateway's forward timeout is the constant the drain is built from, so
// no forward can outlast the drain.
func TestTheGatewaysForwardTimeoutIsTheDrainsOwn(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\s*ForwardTimeout:\s+forwardTimeout,$`).Match(src) {
		t.Fatal("the gateway's ForwardTimeout isn't forwardTimeout")
	}
}

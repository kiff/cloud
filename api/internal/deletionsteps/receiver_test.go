package deletionsteps_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/deletionsteps"
	"github.com/kiff/cloud/api/internal/permit"
)

// Each call carries KIFF's step for that step on that account, with the
// receiver's own route as its audience, and the account in the body; a 2xx
// is done and anything else is owed again.
func TestReceiverStep(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	status := http.StatusOK
	var path, body string
	var step permit.DeletionStep
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		step, _ = permit.VerifyDeletionStep(tok, "https://api.kiff.dev", "ten_1", []permit.PublicKey{key.Public()}, now)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	r := deletionsteps.Receiver{ReceiverName: "planque", URL: srv.URL + "/v1/accounts/{tenant}/kiff-deletion", Key: &key, Iss: "https://api.kiff.dev", Now: func() time.Time { return now }}
	if err := r.Step(context.Background(), "ten_1", permit.StepHalt); err != nil {
		t.Fatal(err)
	}
	var b map[string]string
	_ = json.Unmarshal([]byte(body), &b)
	if path != "/v1/accounts/ten_1/kiff-deletion/halt" || b["tenant"] != "ten_1" || step.Step != permit.StepHalt || step.Aud != srv.URL+"/v1/accounts/ten_1/kiff-deletion" {
		t.Fatalf("path %s, body %s, step %+v", path, body, step)
	}
	status = http.StatusServiceUnavailable
	if err := r.Step(context.Background(), "ten_1", permit.StepErase); err == nil {
		t.Fatal("a 503 counted as done")
	}
}

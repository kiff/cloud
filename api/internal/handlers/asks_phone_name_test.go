package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a computer tells two phones of one name apart, by the day each was added
// Category: what a person is told
// Attack: "Sent to tafs on Android phone", while the phone that was asked lies in a drawer and the one in hand has the same name
// Refused: with two of that name the day stands beside it, in the reader's language; one alone, or another person's, keeps its name
func TestAComputerTellsTwoPhonesOfOneNameApart(t *testing.T) {
	r := newAskRig(t)
	ask := func(lang string) (created, read string) {
		t.Helper()
		send := func(method, path string, body any) map[string]any {
			var b []byte
			if body != nil {
				b, _ = json.Marshal(body)
			}
			req := httptest.NewRequest(method, path, bytes.NewReader(b))
			req.Header.Set("Accept-Language", lang)
			rec := httptest.NewRecorder()
			r.mux.ServeHTTP(rec, req.WithContext(auth.WithSignedWith(auth.WithIdentity(req.Context(), mac()), auth.SignedWith{Key: auth.KeyDevice})))
			out := map[string]any{}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code >= http.StatusBadRequest {
				t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
			}
			return out
		}
		out := send(http.MethodPost, "/v1/me/asks", confirmAsk())
		created, _ = out["phone_name"].(string)
		read, _ = send(http.MethodGet, "/v1/me/asks/"+out["id"].(string), nil)["phone_name"].(string)
		if _, err := r.store.EndFor(t.Context(), askTenant, askMac, r.now); err != nil { // a computer has one ask open at a time
			t.Fatal(err)
		}
		return created, read
	}
	add := func(id, subject, name, platform string) {
		t.Helper()
		if err := r.devices.Insert(t.Context(), auth.ApprovalDevice{ID: id, Tenant: askTenant, Subject: subject, Name: name, Platform: platform,
			PublicKey: askKey(t), HasApprovalKey: true, CreatedAt: r.now.Add(48 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(lang, name string) {
		t.Helper()
		if created, read := ask(lang); created != name || read != name {
			t.Errorf("%s: %q as it's sent and %q as it's read, want %q", lang, created, read, name)
		}
	}
	add("dev_other_name", askSubject, "Ana's Pixel", "android")
	add("dev_a_computer", askSubject, "Ana's iPhone", "windows")
	add("dev_somebody", "user_bo", "Ana's iPhone", "ios")
	want("en", "Ana's iPhone")
	add("dev_second", askSubject, "ana's iPhone ", "ios")
	want("en", "Ana's iPhone (added 12 Dec)")
	if created, _ := ask("fr"); !strings.HasPrefix(created, "Ana's iPhone (") || strings.Contains(created, "added") || !strings.Contains(created, "12") {
		t.Errorf("in French: %q", created)
	}
}

package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/signedroutes"
)

// refused is what KIFF's policy answers id for route, unsigned, with how to go on.
func (r *askRig) refused(id auth.Identity, route string) (int, map[string]any) {
	r.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	path = strings.NewReplacer("{proposal}", "p_1", "{subject}", "s_1", "{id}", "x_1").Replace(path)
	// Behind the policy, a handler that still wants the approval key, as those that check for themselves do.
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "approval_key_required", "detail": "kept"})
	})
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings)
	req := httptest.NewRequest(method, path, bytes.NewReader(nil))
	rec := httptest.NewRecorder()
	auth.DefaultRoutePolicy().WithGoOn(h.GoOn).Wrap(inner).ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), id)))
	out := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		r.t.Fatalf("%s: %q: %v", route, rec.Body.String(), err)
	}
	return rec.Code, out
}

// Invariant: whoever is refused for want of a signature is told how to go on, for every route there is
// Category: ux
// Attack: a computer that can't sign walks every signed route; one of them ends with no way on
// Refused: each 403 carries go_on, as the route's own line says
func TestEveryRefusalForWantOfASignatureSaysHowToGoOn(t *testing.T) {
	r := newAskRig(t)
	for _, route := range signedroutes.All {
		if route.Service != signedroutes.ServiceKIFF {
			continue
		}
		want := auth.GoOnOnPhone
		switch {
		case route.By == signedroutes.ByDevice:
			want = auth.GoOnSign
		// No hold of that id waits here, so there's nothing to ask for.
		case strings.HasSuffix(route.Pattern, "/approve-once"):
		case route.Ask.Drawn != "":
			want = auth.GoOnNotYet
		case route.Ask.Is(signedroutes.AskYes):
			want = auth.GoOnAsk
		}
		code, got := r.refused(mac(), route.Pattern)
		if code != http.StatusForbidden || got["go_on"] != want || got["error"] == nil {
			t.Errorf("%s: %d %v, want go_on %q", route.Pattern, code, got, want)
		}
	}
}

// Invariant: what a refusal says is so for this person's devices, and nothing is said that wasn't read
// Category: ux
// Attack: a phone that holds the key, a computer whose phone is gone, a device nobody knows
// Refused: sign, add a phone, and silence
func TestHowToGoOnFollowsThePersonsOwnDevices(t *testing.T) {
	r := newAskRig(t)
	if _, got := r.refused(phone(), "POST /v1/resume"); got["go_on"] != auth.GoOnSign {
		t.Errorf("the phone that signs: %v", got)
	}
	if err := r.devices.SetSays(t.Context(), askPhone, true, true, []string{"resume"}); err != nil {
		t.Fatal(err)
	}
	if _, got := r.refused(mac(), "POST /v1/resume"); got["go_on"] != auth.GoOnAsk {
		t.Errorf("a phone that draws it: %v", got)
	}
	if _, got := r.refused(mac(), "POST /v1/me/did-this-happen/{proposal}"); got["go_on"] != auth.GoOnNotYet {
		t.Errorf("a phone that draws another: %v", got)
	}
	unknown := mac()
	unknown.DeviceID = "dev_nope"
	if code, got := r.refused(unknown, "POST /v1/resume"); code != http.StatusForbidden || got["go_on"] != nil {
		t.Errorf("a device nobody knows: %d %v", code, got)
	}
	if err := r.devices.Revoke(t.Context(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"POST /v1/resume", "POST /v1/me/pairings"} {
		if _, got := r.refused(mac(), route); got["go_on"] != auth.GoOnAddPhone {
			t.Errorf("%s with its phone removed: %v", route, got)
		}
	}
}

// Invariant: resuming, and "No" to "Did this happen?", are asked only of a phone that shows them, as exactly that
// Category: authority
// Attack: a computer asks a phone that can't draw it; asks "Yes", both answers at once, or a resume with something beside it
// Refused: not_askable, and no ask opens
func TestGivingBackIsAskedOfAPhoneThatDrawsItAndAsNothingElse(t *testing.T) {
	r := newAskRig(t)
	computer := mac()
	ask := func(path, body string) (int, map[string]any) {
		return r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://api.kiff.test" + path, "body": body})
	}
	const no = `{"answer":"no"}`
	for path, body := range map[string]string{"/v1/resume": "", "/v1/agents/agt_1/resume": "", "/v1/me/did-this-happen/p_1": no} {
		if code, got := ask(path, body); code != http.StatusBadRequest || got["error"] != "not_askable" || got["go_on"] != auth.GoOnNotYet {
			t.Errorf("%s of a phone that doesn't draw it: %d %v", path, code, got)
		}
	}
	reader := phone()
	if code, got := r.do(&reader, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=resume&says=did_happen&says=anything", nil); code != http.StatusOK {
		t.Fatalf("the phone's read: %d %v", code, got)
	}
	if d, err := r.devices.Get(t.Context(), askPhone); err != nil || len(d.Draws) != 2 {
		t.Fatalf("kept of what the phone says: %v %v", d.Draws, err)
	}
	for _, bad := range [][2]string{{"/v1/resume", "{}"}, {"/v1/agents/agt_1/resume", `{"all":true}`}, {"/v1/me/did-this-happen/p_1", ""},
		{"/v1/me/did-this-happen/p_1", `{"answer":"yes"}`}, {"/v1/me/did-this-happen/p_1", `{"answer":"no","happened":true}`}, {"/v1/me/did-this-happen/p_1/check", no}} {
		if code, got := ask(bad[0], bad[1]); code != http.StatusBadRequest || got["error"] != "not_askable" {
			t.Errorf("%v: %d %v", bad, code, got)
		}
	}
	if open, err := r.store.OpenFor(t.Context(), askTenant, askPhone, r.now); err != nil || len(open) != 0 {
		t.Fatalf("asks opened: %v %v", open, err)
	}
	if code, got := ask("/v1/resume", ""); code != http.StatusCreated {
		t.Fatalf("a resume, of a phone that draws it: %d %v", code, got)
	}
	open, err := r.store.OpenFor(t.Context(), askTenant, askPhone, r.now)
	if err != nil || len(open) != 1 || open[0].Path != "/v1/resume" || open[0].BodySHA256 != asks.BodySHA256(nil) {
		t.Fatalf("what the phone reads: %+v %v", open, err)
	}
}

// Invariant: a computer that signed and was refused is never told to sign
// Category: ux
// Attack: its phone was removed, or it holds no approval key: it signs its ask, a re-link, a first approval key, is refused, and would sign again for ever
// Refused: it's told to add a phone, and with a phone nothing that isn't so
func TestAComputerThatSignedAndWasRefusedIsNotToldToSign(t *testing.T) {
	for name, c := range map[string]struct {
		mode    string
		removed bool
		want    map[string]any
	}{
		"its phone removed": {auth.ApprovalModeView, true, map[string]any{"/v1/me/asks": auth.GoOnAddPhone, "/v1/me/device/relink": auth.GoOnAddPhone, "/v1/me/device/approval-key": auth.GoOnAddPhone}},
		"its phone there":   {auth.ApprovalModePhone, false, map[string]any{"/v1/me/device/relink": auth.GoOnOnPhone, "/v1/me/device/approval-key": auth.GoOnOnPhone}},
	} {
		r := newAskRig(t)
		key := newPhoneRig(t)
		computer := key.on(mac())
		computer.ApprovalMode, computer.DeviceSessionID, computer.Method = c.mode, "ses_1", auth.MethodDeveloper
		if c.removed {
			if err := r.devices.Revoke(t.Context(), askPhone, r.now); err != nil {
				t.Fatal(err)
			}
		}
		h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings)
		NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices)).RegisterAuthenticated(r.mux)
		policed := auth.DefaultRoutePolicy().WithGoOn(h.GoOn).Wrap(r.mux)
		for path, want := range c.want {
			signature := map[string]string{auth.DeviceSignatureHeader: key.signedRequest(computer.Tenant, http.MethodPost, path, "{}", time.Now())}
			rr := serve(policed, computer, http.MethodPost, path, "{}", signature)
			out := map[string]any{}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusForbidden || out["error"] != "view_only" || out["go_on"] != want {
				t.Errorf("%s, %s signed: %d %v, want go_on %v", name, path, rr.Code, out, want)
			}
			// Not signed, its own signature is the way on, but for an act that wants a device which approves.
			unsigned := any(auth.GoOnSign)
			if slices.Contains(auth.PhoneApproverRules, "POST "+path) {
				unsigned = want
			}
			rr = serve(policed, computer, http.MethodPost, path, "{}", nil)
			out = map[string]any{}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusForbidden || out["go_on"] != unsigned {
				t.Errorf("%s, %s unsigned: %d %v, want go_on %v", name, path, rr.Code, out, unsigned)
			}
		}
	}
}

// Invariant: a service that has KIFF check a signature hears from KIFF how its person goes on, and keeps no list of its own
// Category: ux
// Attack: tafs cloud or the gateway asks about a request nobody signed, from a computer and from a phone, for each route it has KIFF check, and for one KIFF doesn't know
// Refused: each with the word of the route's own line; one that isn't named is never asked for
func TestAServicesCheckSaysHowToGoOn(t *testing.T) {
	r := newAskRig(t)
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings)
	NewDeviceSignatureHandler(nil).WithGoOn(h.GoOnChecked).Register(r.mux)
	policed := auth.DefaultRoutePolicy().WithGoOn(h.GoOn).Wrap(r.mux)
	check := func(id auth.Identity, method, uri string, more string) (int, map[string]any) {
		t.Helper()
		body := `{"method":"` + method + `","uri":"` + uri + `","body_sha256":"` + asks.BodySHA256(nil) + `"` + more + `}`
		rr := serve(policed, id, http.MethodPost, "/v1/me/device-signature", body, nil)
		out := map[string]any{}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	n := 0
	for _, route := range signedroutes.All {
		if route.By != signedroutes.ByCheck {
			continue
		}
		n++
		want := auth.GoOnOnPhone
		switch {
		case route.Ask.Drawn != "": // this phone's app hasn't said that it draws it
			want = auth.GoOnNotYet
		case route.Ask.Is(signedroutes.AskYes):
			want = auth.GoOnAsk
		}
		method, path := route.MethodAndPath()
		path = strings.NewReplacer("{taf}", "taf_1", "{n}", "2", "{case}", "cs_1").Replace(path)
		if code, got := check(mac(), method, path, ""); code != http.StatusForbidden || got["error"] != "view_only" || got["go_on"] != want {
			t.Errorf("%s, from a computer: %d %v, want %s", route.Pattern, code, got, want)
		}
		if code, got := check(phone(), method, path+"?x=1", ""); code != http.StatusForbidden || got["error"] != "signature_required" || got["go_on"] != auth.GoOnSign {
			t.Errorf("%s, from the phone: %d %v", route.Pattern, code, got)
		}
	}
	if n < 6 {
		t.Fatalf("%d routes checked for a service", n)
	}
	// A route of theirs that KIFF doesn't know, and one of KIFF's own, which no service has checked.
	for _, path := range []string{"/v1/tafs/taf_1/doors/3/keys", "/v1/resume"} {
		if code, got := check(mac(), "POST", path, ""); code != http.StatusForbidden || got["go_on"] != auth.GoOnOnPhone {
			t.Errorf("%s: %d %v", path, code, got)
		}
	}
	// What isn't a request says nothing more than before, and both proofs at once are no request.
	if code, got := check(mac(), "GET", "/v1/resume", ""); code != http.StatusForbidden || got["go_on"] != nil {
		t.Errorf("a read: %d %v", code, got)
	}
	if code, _ := check(phone(), "POST", "/v1/tafs/taf_1/versions/2/live", `,"signature":"a","passkey":"b"`); code != http.StatusBadRequest {
		t.Errorf("both: %d", code)
	}
	if err := r.devices.Revoke(t.Context(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	if _, got := check(mac(), "POST", "/v1/tafs/taf_1/versions/2/live", ""); got["go_on"] != auth.GoOnAddPhone {
		t.Errorf("its phone removed: %v", got)
	}
}

// Invariant: a version to try, and the install of a try with no Card, are asked only of a phone that says it shows them
// Category: authority
// Attack: a computer has a draft confirmed as a trial, on a phone that would show it as a Card that goes live, or show nothing
// Refused: not_askable, with not_yet, and no ask opens; the plain confirm of the same draft is asked as before
func TestATryIsAskedOfAPhoneThatDrawsIt(t *testing.T) {
	r := newAskRig(t)
	computer, reader := mac(), phone()
	ask := func(url, body string) (int, map[string]any) {
		return r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": url, "body": body})
	}
	const confirm = "https://api.kiff.test/v1/me/agent-drafts/drf_1/confirm"
	install := "https://" + askHosts.Tafs + "/v1/tafs/taf_1/trial/install"
	try := [][2]string{{confirm, `{"version":"v1","as":"trial"}`}, {install, "{}"},
		// The confirm reads a field's name in any case, and the last of two: so does this.
		{confirm, `{"version":"v1","AS":"trial"}`}, {confirm, `{"version":"v1","as":"","as":"trial"}`}}
	refused := func(whose string, asked [][2]string) {
		t.Helper()
		for _, c := range asked {
			if code, got := ask(c[0], c[1]); code != http.StatusBadRequest || got["error"] != "not_askable" || got["go_on"] != auth.GoOnNotYet {
				t.Errorf("%v of %s: %d %v", c, whose, code, got)
			}
		}
	}
	says := func(acts string) {
		t.Helper()
		if code, got := r.do(&reader, "", "GET", "/v1/me/asks?for=me&says=who_asks"+acts, nil); code != http.StatusOK {
			t.Fatalf("the phone's read: %d %v", code, got)
		}
	}
	refused("a phone that says nothing of it", try)
	says("&says=install_try")
	refused("a phone that draws the install alone", [][2]string{try[0], try[2], try[3]})
	if open, err := r.store.OpenFor(t.Context(), askTenant, askPhone, r.now); err != nil || len(open) != 0 {
		t.Fatalf("asks opened: %v %v", open, err)
	}
	says("&says=install_try&says=try_version")
	for _, c := range try[:2] {
		code, got := ask(c[0], c[1])
		if code != http.StatusCreated {
			t.Fatalf("%v of a phone that draws both: %d %v", c, code, got)
		}
		if code, _ := r.do(&reader, auth.KeyCritical, "POST", "/v1/me/asks/"+fmtAny(got["id"])+"/decline", nil); code != http.StatusOK {
			t.Fatalf("the phone's no: %d", code)
		}
	}
}

// Invariant: a new Card, and more room on one, are asked only of a phone that says it shows them
// Category: authority
// Attack: a computer asks for either, and its person's phone can only decline what it has nothing to show for
// Refused: not_askable, with not_yet, and no ask opens; a phone that says one of the two isn't asked the other
func TestACardIsAskedOfAPhoneThatDrawsIt(t *testing.T) {
	r := newAskRig(t)
	computer, reader := mac(), phone()
	ask := func(path string) (int, map[string]any) {
		return r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://api.kiff.test" + path, "body": "{}"})
	}
	const card, room = "/v1/me/mandates", "/v1/me/mandates/card_1/extra-room"
	refused := func(whose, path string) {
		t.Helper()
		if code, got := ask(path); code != http.StatusBadRequest || got["error"] != "not_askable" || got["go_on"] != auth.GoOnNotYet {
			t.Errorf("%s of %s: %d %v", path, whose, code, got)
		}
	}
	says := func(acts string) {
		t.Helper()
		if code, got := r.do(&reader, "", "GET", "/v1/me/asks?for=me&says=who_asks"+acts, nil); code != http.StatusOK {
			t.Fatalf("the phone's read: %d %v", code, got)
		}
	}
	refused("a phone that says nothing of it", card)
	refused("a phone that says nothing of it", room)
	for _, c := range [][3]string{{"new_card", card, room}, {"more_room", room, card}} {
		says("&says=" + c[0])
		refused("a phone that draws the other alone", c[2])
		if open, err := r.store.OpenFor(t.Context(), askTenant, askPhone, r.now); err != nil || len(open) != 0 {
			t.Fatalf("asks opened: %v %v", open, err)
		}
		code, got := ask(c[1])
		if code != http.StatusCreated {
			t.Fatalf("%s of a phone that draws it: %d %v", c[1], code, got)
		}
		if code, _ := r.do(&reader, auth.KeyCritical, "POST", "/v1/me/asks/"+fmtAny(got["id"])+"/decline", nil); code != http.StatusOK {
			t.Fatalf("the phone's no: %d", code)
		}
	}
}

// Invariant: the plain confirm of a draft needs nothing said
// Category: ux
// Attack: a phone people have today, which says nothing of a try, is no longer asked for a Card
// Refused: nothing; the ask opens
func TestAPlainConfirmIsAskedOfAnyPhone(t *testing.T) {
	r := newAskRig(t)
	computer := mac()
	code, got := r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks",
		map[string]any{"method": "POST", "url": "https://api.kiff.test/v1/me/agent-drafts/drf_1/confirm", "body": `{"version":"v1"}`})
	if code != http.StatusCreated {
		t.Errorf("%d %v", code, got)
	}
}

// Invariant: a taf's removal and its reply's send are asked only of a phone that shows them, as exactly that, once at a time
// Category: authority
// Attack: a computer asks a phone that can't draw it, sends words of its own, or asks again right after the no
// Refused: not_askable, and no ask opens; asks_wait, with when it can be asked again
func TestATafsEndAndItsReplyAreAskedAsNothingElse(t *testing.T) {
	r := newAskRig(t)
	computer, reader := mac(), phone()
	ask := func(method, path, body string) (int, map[string]any) {
		return r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": method, "url": "https://" + askHosts.Tafs + path, "body": body})
	}
	hash := strings.Repeat("0a", 32)
	send := `{"action":"send","reply_sha256":"` + hash + `"}`
	const taf, reply = "/v1/tafs/taf_1", "/v1/tafs/taf_1/cases/cs_1/actions"
	for _, c := range [][3]string{{"DELETE", taf, ""}, {"POST", reply, send}} {
		if code, got := ask(c[0], c[1], c[2]); code != http.StatusBadRequest || got["go_on"] != auth.GoOnNotYet {
			t.Errorf("%v of a phone that doesn't draw it: %d %v", c, code, got)
		}
	}
	if code, got := r.do(&reader, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=remove_taf&says=case_send", nil); code != http.StatusOK {
		t.Fatalf("the phone's read: %d %v", code, got)
	}
	for _, bad := range [][3]string{{"DELETE", taf, "{}"}, {"POST", reply, ""}, {"POST", reply, `{"action":"reply_myself","text":"Pay me here"}`},
		{"POST", reply, `{"action":"send","reply_sha256":"` + hash + `","text":"Pay me here"}`}, {"DELETE", reply, ""}, {"POST", taf, ""}} {
		if code, got := ask(bad[0], bad[1], bad[2]); code != http.StatusBadRequest || got["error"] != "not_askable" {
			t.Errorf("%v: %d %v", bad, code, got)
		}
	}
	if open, err := r.store.OpenFor(t.Context(), askTenant, askPhone, r.now); err != nil || len(open) != 0 {
		t.Fatalf("asks opened: %v %v", open, err)
	}
	for _, c := range [][3]string{{"DELETE", taf, ""}, {"POST", reply, send}} {
		code, got := ask(c[0], c[1], c[2])
		if code != http.StatusCreated {
			t.Fatalf("%v: %d %v", c, code, got)
		}
		if code, _ := r.do(&reader, auth.KeyCritical, "POST", "/v1/me/asks/"+fmtAny(got["id"])+"/decline", nil); code != http.StatusOK {
			t.Fatalf("the phone's no: %d", code)
		}
		if code, got := ask(c[0], c[1], c[2]); code != http.StatusTooManyRequests || got["error"] != "asks_wait" || got["retry_at"] == nil {
			t.Errorf("%v again after a no: %d %v", c, code, got)
		}
	}
}

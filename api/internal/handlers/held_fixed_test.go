package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// heldView is a held call as an app reads it, with what its connection fixes.
func heldView(t *testing.T, args string, req mandate.Request, fixed tooloutcome.Fixed, fixedErr error) map[string]any {
	t.Helper()
	store := mandate.NewMemoryStore()
	req.Domain = "gateway"
	if err := store.SaveException(context.Background(), mandate.Exception{ID: "exc-1", TenantID: "t1", Subject: "agent", CreatedAt: time.Now(),
		ProposalID: "tc-1", Action: "create_half_price_coupon", Request: req, Status: mandate.ExceptionHeld}); err != nil {
		t.Fatal(err)
	}
	h := NewMandatesHandler(store, nil, WithMandatesToolOutcomes(&outcomeAndArgs{args: map[string]json.RawMessage{"tc-1": json.RawMessage(args)},
		fixed: map[string]tooloutcome.Fixed{"tc-1": fixed}, fixedErr: fixedErr}))
	mux := http.NewServeMux()
	h.Register(mux)
	rr := do(t, mux, owner(), http.MethodGet, "/v1/me/card-exceptions/exc-1", nil)
	dec := json.NewDecoder(rr.Body)
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	for k := range v {
		if strings.Contains(k, "fixed") {
			t.Errorf("the view carries %q", k)
		}
	}
	return v
}

func detailsOf(v map[string]any) []string {
	var out []string
	list, _ := v["details"].([]any)
	for _, l := range list {
		out = append(out, l.(string))
	}
	return out
}

func fixedPins(t *testing.T, raw string) tooloutcome.Fixed {
	t.Helper()
	var pins []contract.Pin
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		t.Fatal(err)
	}
	return tooloutcome.Fixed{Pins: pins}
}

// Whoever is asked about a call reads each value its connection fixes, in the
// arguments every app draws and in KIFF's own lines, under who set it.
func TestAHeldCallShowsWhatItsConnectionFixes(t *testing.T) {
	v := heldView(t, `{"name":"Spring","op":"PostCoupons"}`, mandate.Request{}, fixedPins(t, `[
		{"path":"parameters.percent_off","value":50,"fixed":true},
		{"path":"parameters.duration","value":"repeating","fixed":true},
		{"path":"parameters.expand","value":["data.a"],"fixed":true}]`), nil)
	args, _ := v["arguments"].(map[string]any)
	if b, _ := json.Marshal(args); string(b) != `{"duration":"repeating","expand":["data.a"],"name":"Spring","op":"PostCoupons","percent_off":50}` {
		t.Errorf("arguments: %s", b)
	}
	want := []string{"name: Spring", "op: PostCoupons", "Values set when the app was connected, sent as they are:",
		"  percent_off: 50", "  duration: repeating", "  expand:", "    1: data.a"}
	if got := detailsOf(v); !slices.Equal(got, want) {
		t.Errorf("details: %q", got)
	}
	// An app that writes the arguments out itself says whose they are by the reason, which every app shows.
	if why, _ := v["reason_text"].(string); !strings.HasSuffix(why, " · Values set when the app was connected, sent as they are: percent_off, duration, expand") {
		t.Errorf("reason: %q", why)
	}
}

// A fixed value never hides one the call says, nor is hidden with the amount an
// app draws elsewhere: where a name is taken, it goes by its whole path.
func TestAFixedValueKeepsItsOwnNameWhereOneIsTaken(t *testing.T) {
	v := heldView(t, `{"name":"Spring","Amount":100}`, mandate.Request{Parameters: map[string]int64{"Amount": 100}}, fixedPins(t, `[
		{"path":"parameters.name","value":"Winter","fixed":true},
		{"path":"parameters.amount","value":900,"fixed":true},
		{"path":"a.note","value":"x","fixed":true},
		{"path":"b.note","value":"y","fixed":true}]`), nil)
	args, _ := v["arguments"].(map[string]any)
	if b, _ := json.Marshal(args); string(b) != `{"Amount":100,"a.note":"x","b.note":"y","name":"Spring","parameters.amount":900,"parameters.name":"Winter"}` {
		t.Errorf("arguments: %s", b)
	}
	if got := strings.Join(detailsOf(v), "|"); !strings.Contains(got, "  parameters.amount: 900") || !strings.Contains(got, "  parameters.name: Winter") {
		t.Errorf("details: %s", got)
	}
}

// Where the values can't be shown, it says so: asked without them, a call says
// that there are some, and one whose fixed values can't be read has no
// arguments to show at all, never those it has as if they were all.
func TestAHeldCallSaysWhenItsFixedValuesCantBeShown(t *testing.T) {
	v := heldView(t, `{"name":"Spring"}`, mandate.Request{}, tooloutcome.Fixed{Unsaid: true}, nil)
	if got := detailsOf(v); !slices.Equal(got, []string{"name: Spring", "Its connection also sets values that can't be shown here."}) {
		t.Errorf("asked without them: %q", got)
	}
	if why, _ := v["reason_text"].(string); !strings.HasSuffix(why, " · Its connection also sets values that can't be shown here.") || strings.Contains(why, "Set when") {
		t.Errorf("asked without them, the reason: %q", why)
	}
	v = heldView(t, `{"name":"Spring"}`, mandate.Request{}, tooloutcome.Fixed{}, errors.New("db down"))
	if v["arguments"] != nil || v["arguments_unavailable"] != true {
		t.Errorf("unread: %v", v)
	}
	v = heldView(t, `{"name":"Spring"}`, mandate.Request{}, tooloutcome.Fixed{}, nil)
	if got := detailsOf(v); !slices.Equal(got, []string{"name: Spring"}) {
		t.Errorf("none fixed: %q", got)
	}
	if why, _ := v["reason_text"].(string); strings.Contains(why, "connect") {
		t.Errorf("none fixed, the reason: %q", why)
	}
}

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

type madeOutcomes struct {
	outcomeAndArgs
	made    map[string][]tooloutcome.Made
	madeErr error
}

func (m *madeOutcomes) Made(context.Context, string, map[string]json.RawMessage) (map[string][]tooloutcome.Made, error) {
	return m.made, m.madeErr
}

// Invariant: the card of a held call that uses a record says what its taf made that record with, beside the argument that names it
// Category: honesty
// Attack: "VqNeYlyu" is all that its person reads before a discount goes on; or its values are read as what's sent now
// Refused: where the read fails, or two calls answered with the same id, the card says that it can't tell, and gives no value; nothing
// is said where no Card in force grants the step that made it; and no such value is among the call's arguments
func TestAHeldCallSaysWhatItsRecordWasMadeWith(t *testing.T) {
	const args = `{"parameters":{"discounts":[{"coupon":"VqNeYlyu"}]}}`
	at := time.Date(2026, 12, 31, 5, 40, 0, 0, time.UTC)
	half := tooloutcome.Made{Arg: "coupon", ID: "VqNeYlyu", Tool: "create_half_price_coupon", At: at,
		Pins: fixedPins(t, `[{"path":"parameters.duration_in_months","value":2,"fixed":true},{"path":"parameters.percent_off","value":50,"fixed":true}]`).Pins}
	bare := half
	bare.Pins = nil
	view := func(t *testing.T, made []tooloutcome.Made, madeErr error, change func(*mandate.Mandate)) map[string]any {
		t.Helper()
		store := mandate.NewMemoryStore()
		card := mandate.Mandate{ID: "card-1", TenantID: "t1", Subject: "agent", Domain: "gateway", Location: "Europe/Paris", ValidFrom: at.Add(-time.Hour),
			Grants: []mandate.Grant{{Action: "create_half_price_coupon"}, {Action: "keep_subscription"}}}
		change(&card)
		if err := store.Issue(context.Background(), card, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveException(context.Background(), mandate.Exception{ID: "exc-1", TenantID: "t1", Subject: "agent", CreatedAt: time.Now(), ProposalID: "tc-1", Action: "keep_subscription",
			Request: mandate.Request{Domain: "gateway"}, Status: mandate.ExceptionHeld}); err != nil {
			t.Fatal(err)
		}
		h := NewMandatesHandler(store, nil, WithMandatesToolOutcomes(&madeOutcomes{outcomeAndArgs: outcomeAndArgs{args: map[string]json.RawMessage{"tc-1": json.RawMessage(args)}},
			made: map[string][]tooloutcome.Made{"tc-1": made}, madeErr: madeErr}))
		mux := http.NewServeMux()
		h.Register(mux)
		var v map[string]any
		if err := json.Unmarshal(do(t, mux, owner(), http.MethodGet, "/v1/me/card-exceptions/exc-1", nil).Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(v["arguments"]); strings.Contains(string(b), "percent_off") || !strings.Contains(string(b), "VqNeYlyu") {
			t.Errorf("what's sent: %s", b)
		}
		return v
	}
	as := func(*mandate.Mandate) {}
	const heading = "coupon VqNeYlyu · Made by this taf on 31 Dec 2026, 06:40, with these values set when the app was connected:"

	v := view(t, []tooloutcome.Made{half}, nil, as)
	if details := strings.Join(detailsOf(v), "\n"); !strings.Contains(details, heading+"\n  duration_in_months: 2\n  percent_off: 50") {
		t.Errorf("its details:\n%s", details)
	}
	if reason := v["reason_text"].(string); !strings.Contains(reason, heading+" duration_in_months 2, percent_off 50") {
		t.Errorf("its reason: %s", reason)
	}
	// Two records, each beside the argument that names it.
	other := half
	other.Arg, other.ID, other.Pins = "gift", "ZzZzZzZz", fixedPins(t, `[{"path":"parameters.percent_off","value":10,"fixed":true}]`).Pins
	if reason := view(t, []tooloutcome.Made{half, other}, nil, as)["reason_text"].(string); !strings.Contains(reason, heading+" duration_in_months 2, percent_off 50 · gift ZzZzZzZz · ") || !strings.HasSuffix(reason, " percent_off 10") {
		t.Errorf("two records: %s", reason)
	}
	// Nothing its connection fixed: which step made it, and that no figure is shown.
	if reason := view(t, []tooloutcome.Made{bare}, nil, as)["reason_text"].(string); !strings.Contains(reason, "coupon VqNeYlyu · Made by this taf on 31 Dec 2026, 06:40, by its step ") || !strings.Contains(reason, "Its values can't be shown here.") {
		t.Errorf("no values: %s", reason)
	}
	// It couldn't be read, or two calls answered with it: that, once, and no value and no maker.
	unsure := bare
	unsure.Unsure = true
	cant := "coupon VqNeYlyu · " + words.Of(words.EN).MadeUnread()
	for name, v := range map[string]map[string]any{
		"unread":    view(t, []tooloutcome.Made{half}, errors.New("no answer"), as),
		"two of it": view(t, []tooloutcome.Made{unsure}, nil, as),
	} {
		details, reason := strings.Join(detailsOf(v), "\n"), v["reason_text"].(string)
		if strings.Count(details, cant) != 1 || strings.Count(reason, cant) != 1 || strings.Contains(details+reason, "Made by") || strings.Contains(details+reason, "percent_off") {
			t.Errorf("%s: %s\n%s", name, details, reason)
		}
	}
	revoked := at.Add(-time.Minute)
	for name, v := range map[string]map[string]any{
		"none made":         view(t, nil, nil, as),
		"the Card is over":  view(t, []tooloutcome.Made{half}, nil, func(m *mandate.Mandate) { m.RevokedAt = &revoked }),
		"another's Card":    view(t, []tooloutcome.Made{half}, nil, func(m *mandate.Mandate) { m.Subject = "someone_else" }),
		"it lost that step": view(t, []tooloutcome.Made{half}, nil, func(m *mandate.Mandate) { m.Grants = m.Grants[1:] }),
	} {
		if all := v["reason_text"].(string) + strings.Join(detailsOf(v), "\n"); strings.Contains(all, "Made by") || strings.Contains(all, "percent_off") {
			t.Errorf("%s: %s", name, all)
		}
	}
}

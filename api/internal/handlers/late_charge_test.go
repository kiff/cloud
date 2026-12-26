package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

type fakeResumes struct {
	open []string
	went []string
}

func (f *fakeResumes) ResumeSeen(_ context.Context, tenant, card string, seen []string) error {
	if card == "nobodys" {
		return purchase.ErrNotPaused
	}
	for _, o := range f.open {
		if !strings.Contains(" "+strings.Join(seen, " ")+" ", " "+o+" ") {
			return purchase.ErrUnseen
		}
	}
	f.went = append(f.went, tenant+"/"+card)
	return nil
}

// Invariant: buying that a charge paused goes on by its person's signature alone, for the charges they read
// Category: money, authority
// Attack: a taf's own key, or somebody with no signature, lets it go on; one charge isn't among those they were shown; or
// somebody who doesn't run the account lets every Card of it go on
// Refused: each, and nothing goes on
func TestBuyingPausedByAChargeGoesOnByASignature(t *testing.T) {
	f := &fakeResumes{open: []string{"ev_1", "ev_2"}}
	r := newDraftRig(t, WithMandatesChargeResumes(f))
	const path = "/v1/me/purchases/resume"
	body := func(card string, seen ...string) map[string]any {
		return map[string]any{"card": card, "exceptions": seen}
	}
	editor := admin()
	editor.MemberRole = membership.RoleEditor
	for name, c := range map[string]struct {
		send func(*testing.T, *http.ServeMux, auth.Identity, string, string, any) int
		id   auth.Identity
		body map[string]any
		want int
	}{
		"no signature":             {sendPlain, admin(), body("card_1", "ev_1", "ev_2"), http.StatusForbidden},
		"its agent's key":          {sendSigned, agentKey("rae", ""), body("card_1", "ev_1", "ev_2"), http.StatusForbidden},
		"one charge unread":        {sendSigned, admin(), body("card_1", "ev_1"), http.StatusConflict},
		"a Card nothing paused":    {sendSigned, admin(), body("nobodys", "ev_1", "ev_2"), http.StatusNotFound},
		"no Card":                  {sendSigned, admin(), body("", "ev_1", "ev_2"), http.StatusBadRequest},
		"every Card, by an editor": {sendSigned, editor, body(purchase.AllCards, "ev_1", "ev_2"), http.StatusForbidden},
	} {
		if got := c.send(t, r.mux, c.id, http.MethodPost, path, c.body); got != c.want || len(f.went) != 0 {
			t.Errorf("%s: %d, went on %v; want %d", name, got, f.went, c.want)
		}
	}
	for _, card := range []string{"card_1", purchase.AllCards} {
		if got := sendSigned(t, r.mux, admin(), http.MethodPost, path, body(card, "ev_1", "ev_2")); got != http.StatusOK {
			t.Errorf("%s, signed: %d", card, got)
		}
	}
	if len(f.went) != 2 {
		t.Errorf("went on: %v", f.went)
	}
}

func sendPlain(t *testing.T, mux *http.ServeMux, id auth.Identity, method, path string, body any) int {
	return do(t, mux, id, method, path, body).Code
}

func sendSigned(t *testing.T, mux *http.ServeMux, id auth.Identity, method, path string, body any) int {
	return doApproved(t, mux, id, method, path, body).Code
}

// A charge's lines name the sum and the shop, in the reader's language, and one that no purchase goes with says so.
func TestAChargesLinesSayWhatWasTakenAndByWhom(t *testing.T) {
	after := purchase.CardException{ID: "ev_1", Code: purchase.CaptureAfterEnd, Card: "card_1", Merchant: "PAPETERIE {amount}", Amount: 1200, Currency: "eur"}
	none := purchase.CardException{ID: "ev_2", Code: purchase.CaptureNoCase, Card: purchase.AllCards, Merchant: "\u200b", Amount: 500, Currency: "jpy"}
	for name, c := range map[string]struct {
		x          purchase.CardException
		lang, line string
		scale      int
	}{
		"in English":       {after, "en", "PAPETERIE amount charged €12.00 after this purchase was over.", 2},
		"in French":        {after, "fr", "PAPETERIE amount a débité 12,00 € alors que cet achat était terminé.", 2},
		"with no purchase": {none, "en", "A shop charged ¥500 on a payment card made for buying, and no purchase goes with it.", 0},
	} {
		v := chargeViewOf(c.x, c.lang)
		if strings.ReplaceAll(v.Words.Line, "\u00a0", " ") != c.line || v.Scale != c.scale || v.Words.Title == "" || v.Words.Paused == "" || v.Words.Ask == "" || v.Words.Resume == "" {
			t.Errorf("%s: %+v", name, v)
		}
	}
	if one, all := chargeViewOf(after, "en").Words, chargeViewOf(none, "en").Words; one.Paused == all.Paused || one.Resume == all.Resume {
		t.Errorf("one taf's pause and the account's read alike: %q, %q", one.Paused, one.Resume)
	}
	// With no shop's name the stand-in opens the line, and the Ask names no shop: never "ask A shop for the money back".
	if ask := chargeViewOf(none, "en").Words.Ask; strings.Contains(ask, "A shop") {
		t.Errorf("ask with no shop's name: %q", ask)
	}
}

// The account's activity says what was taken of a pay with nothing bought, and nothing else of it is lost.
func TestActivitySaysWhatWasTakenAfterAPurchasesEnd(t *testing.T) {
	row := proposals.CallRow{DecisionRow: proposals.DecisionRow{Outcome: "allowed", ToolOutcome: &tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: purchase.RefusedByPurchase,
		Charged: &tooloutcome.Charge{Amount: 1200, Scale: 2, Currency: "EUR", Shop: "Test Pens"}}}}
	withCallWords(&row, wordsIn("en"))
	withLateCharge(&row, "en")
	if row.Kind != "not_done" || row.Detail != "Test Pens charged €12.00 after this purchase was over." || row.ToolOutcome.Charged == nil {
		t.Errorf("%s %q %+v", row.Kind, row.Detail, row.ToolOutcome)
	}
	row.ToolOutcome.Charged = nil
	withCallWords(&row, wordsIn("en"))
	withLateCharge(&row, "en")
	if row.Detail != "Not bought: the shop didn't confirm the order." {
		t.Errorf("with nothing taken: %q", row.Detail)
	}
}

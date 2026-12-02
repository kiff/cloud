package handlers

import (
	"context"
	"net/http"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// The widening rule of the approval window (kiff/tafs#494): a Card change
// is routine, signed with a tap inside an open window, only when every term
// of every Card it revises is the same as or narrower than the Card in
// force (mandate.Widens, which fails closed). Anything that widens is
// critical: the phone's approval key, behind its fingerprint, every time.
// A new Card is routine only for a holder with no Card in force (a new
// taf's first Cards) and when it opens no category (K4); beside one it holds
// already, it widens. Retiring a
// Card only narrows.

// cardWidening is one way a change widens a Card in force, with the Card.
type cardWidening struct {
	Card string `json:"card"`
	mandate.Widening
}

// widensInForce says how cards widen the Cards in force they revise, each
// as issuing would read it over the Card in force (AsIssuedOver). An
// opening in a reviewed category reads as that category's line, in the
// reader's language (categoryWords).
func (h *MandatesHandler) widensInForce(r *http.Request, tenantID string, cards []mandate.Mandate) ([]cardWidening, error) {
	ws, err := h.widensInForceOf(r.Context(), tenantID, cards)
	if err != nil {
		return nil, err
	}
	return widenWords(replyLanguage(r), h.categoryWords(r, tenantID, ws)), nil
}

// widenWords says each widening in the reader's language (words.WideningIn),
// one not yet worded by its category: its English words stay where that
// language has no wording for it.
func widenWords(lang string, ws []cardWidening) []cardWidening {
	for i, w := range ws {
		if w.Format == "" || w.Words != mandate.English(w.Format, w.Args) {
			continue // worded already (a category's line)
		}
		args := make([]any, len(w.Args))
		for j, a := range w.Args {
			if win, ok := a.(mandate.Window); ok {
				args[j] = words.WindowCode(win)
			} else {
				args[j] = a
			}
		}
		if s, ok := words.WideningIn(words.Lang(lang), w.Format, args); ok {
			ws[i].Words = s
		}
	}
	return ws
}

// categoryWords words each opening that the tool's reviewed table puts in a
// category (the gateway's recorded openings, tooloutcome.ToolOpening) as the
// category's line in the reader's language, once per Card and category:
// the owner reads "Send invoices: …" before the fingerprint, never a tool's
// raw name. An opening in no category, or one whose tool's class can't be
// read, keeps its own words.
func (h *MandatesHandler) categoryWords(r *http.Request, tenantID string, ws []cardWidening) []cardWidening {
	opens := false
	for _, w := range ws {
		opens = opens || w.Opening != nil
	}
	if !opens {
		return ws
	}
	classes := h.toolClasses(r, tenantID)
	lines := wordsIn(replyLanguage(r)).Categories
	seen := map[[2]string]bool{}
	out := make([]cardWidening, 0, len(ws))
	for _, w := range ws {
		if o := w.Opening; o != nil && o.Argument != "" {
			for _, to := range classes[w.Action].Opens {
				line := lines[to.Category]
				if to.Argument != o.Argument || to.Value != o.Value || line == "" {
					continue
				}
				if key := [2]string{w.Card, to.Category}; seen[key] {
					w.Words = ""
				} else {
					seen[key], w.Words = true, line
				}
				break
			}
			if w.Words == "" {
				continue // the category's line is already on this Card
			}
		}
		out = append(out, w)
	}
	return out
}

func (h *MandatesHandler) widensInForceOf(ctx context.Context, tenantID string, cards []mandate.Mandate) ([]cardWidening, error) {
	inForce, err := h.store.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]mandate.Mandate, len(inForce))
	for _, m := range inForce {
		if m.RevokedAt == nil {
			byID[m.ID] = m
		}
	}
	// Who holds a Card in force already: a new Card for one of them adds
	// authority beside it, whatever its own terms.
	holds := map[string]bool{}
	for _, m := range byID {
		for _, h := range m.HolderList() {
			holds[h] = true
		}
	}
	var out []cardWidening
	for _, c := range cards {
		cur, ok := byID[c.ID]
		if !ok {
			// K4: each category a new Card opens is its own line, so a
			// Card's first openings are signed behind the fingerprint too.
			for _, w := range mandate.OpensOnNew(c) {
				out = append(out, cardWidening{Card: c.ID, Widening: w})
			}
			for _, h := range c.HolderList() {
				if holds[h] {
					out = append(out, cardWidening{Card: c.ID, Widening: mandate.Widening{Kind: "new_card",
						Words: "Adds a Card beside the ones its holder already has"}})
					break
				}
			}
			continue
		}
		for _, w := range mandate.Widens(&cur, mandate.AsIssuedOver(c, &cur)) {
			out = append(out, cardWidening{Card: c.ID, Widening: w})
		}
	}
	return out, nil
}

// windowSigned reports whether the request was signed with the device key
// inside an approval window: a routine signature, which a widening refuses.
func windowSigned(r *http.Request) bool {
	with, signed := auth.SignedWithFrom(r.Context())
	return signed && with.Window != ""
}

// windowAgent is the taf whose step opened the approval window a
// window-signed request was signed in ("" for a window opened for none).
func windowAgent(r *http.Request) string {
	with, _ := auth.SignedWithFrom(r.Context())
	return with.WindowAgent
}

// outsideWindow reports whether a window opened for agent may not confirm
// or issue cards (kiff/tafs#494): a tap inside a window speaks for the taf
// whose step opened it, so every holder of each Card, and of the Card in
// force it reissues, must be that taf. A window opened for no taf confirms
// and issues no Card.
func (h *MandatesHandler) outsideWindow(ctx context.Context, tenantID, agent string, cards []mandate.Mandate) (bool, error) {
	if agent == "" {
		return true, nil
	}
	inForce, err := h.store.List(ctx, tenantID)
	if err != nil {
		return false, err
	}
	current := make(map[string]mandate.Mandate, len(inForce))
	for _, m := range inForce {
		if m.RevokedAt == nil {
			current[m.ID] = m
		}
	}
	onlyAgent := func(holders []string) bool {
		if len(holders) == 0 {
			return false
		}
		for _, h := range holders {
			if h != agent {
				return false
			}
		}
		return true
	}
	for _, c := range cards {
		if !onlyAgent(c.HolderList()) {
			return true, nil
		}
		if cur, ok := current[c.ID]; ok && !onlyAgent(cur.HolderList()) {
			return true, nil
		}
	}
	return false, nil
}

// windowScope answers a window-signed Card change for a taf other than the
// one whose step opened the window: nothing changes. Its error is
// critical_key_required, which every shipped app already answers by signing
// again with the approval key behind the fingerprint; reason window_scope
// tells it apart from a widening.
func windowScope(w http.ResponseWriter, agent string) {
	detail := "this approval window was opened for " + agent + ": sign Cards for another taf with the phone's approval key, behind its fingerprint or face, or open a window from that taf's step"
	if agent == "" {
		detail = "this approval window was opened for no taf: sign a Card with the phone's approval key, behind its fingerprint or face, or open a window from the taf's step"
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "critical_key_required", "reason": "window_scope", "detail": detail})
}

// criticalKeyRequired answers a window-signed change that widens a Card in
// force: nothing changes, and the words say each way it widens, so the
// app can say why it asks for the fingerprint.
func criticalKeyRequired(w http.ResponseWriter, ws []cardWidening) {
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "critical_key_required",
		"detail": "this widens a Card in force: sign it with the phone's approval key, behind its fingerprint or face",
		"widens": ws})
}

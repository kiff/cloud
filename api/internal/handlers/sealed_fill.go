package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A sealed fill is a browser step that fills one or two fields with a
// sign-in saved on the owner's phone (planque's browse_act step {saved:
// [{ref, part}]}, the tafs Chrome extension's release v2). The phone
// seals each value to the owner's Chrome, which alone opens it, and the
// extension fills only with the phone's own release (tafs-chrome/release/v2),
// which the phone signs when the owner allows the held step, and which the
// allow carries as {release: {v, chrome_id, op, origin, read_id, fields,
// nonce, exp, sig, seals}}, each field {field_ref, part, seal_sha256}. A seal is ciphertext KIFF can't open: KIFF keeps
// the release whole for the gateway, and never writes a seal in an answer,
// a log line or a decision.
//
// KIFF records the allow, so it refuses one that comes without its release:
// a client that can't make a release (an older app, a desktop) would
// otherwise record an approval the owner never released, even though the
// extension would still refuse the fill. And no lasting answer lets a sealed
// fill go: not Extra room, not "Allow this from now on". Each fill is
// allowed once, by the owner, with its own release.

// releaseAhead is how far ahead a release's exp may be: the extension takes
// at most 2 minutes, and the phone signs 60 s ahead.
const releaseAhead = 2 * time.Minute

// maxSealedRelease bounds a release: the gateway carries it to planque
// base64url in KIFF-Sealed-Release, which planque refuses unread past 4096
// characters, and 3072 bytes is 4096 characters.
const maxSealedRelease = 3072

// maxSeal is a seal's most characters (enc‖ct‖tag, 337 bytes, base64url).
const maxSeal = 450

// savedParts are the parts of a saved sign-in a field may take.
var savedParts = map[string]bool{"username": true, "password": true}

// blockField is one field the hold's block names: the read's ref, and the
// part. planque draws the block before the phone seals anything.
type blockField struct {
	FieldRef string `json:"field_ref"`
	Part     string `json:"part"`
}

// releaseField is one field a release fills: the block's field, and
// seal_sha256, the SHA-256 of that field's seal (its decoded bytes,
// base64url), which the phone signs, so a seal no phone made fails.
type releaseField struct {
	FieldRef   string `json:"field_ref"`
	Part       string `json:"part"`
	SealSHA256 string `json:"seal_sha256"`
}

// sealedRelease is the allow's release v2, as the phone sends it.
type sealedRelease struct {
	V        int            `json:"v"`
	ChromeID string         `json:"chrome_id"`
	Op       string         `json:"op"`
	Origin   string         `json:"origin"`
	ReadID   string         `json:"read_id"`
	Fields   []releaseField `json:"fields"`
	Nonce    string         `json:"nonce"`
	Exp      int64          `json:"exp"`
	Sig      string         `json:"sig"`
	Seals    []string       `json:"seals"`
}

// sealedFillHold reports whether e holds a sealed fill: a gateway call whose
// arguments name a saved step, or a sealed handle (namesSealed).
// It reads the call's arguments, as the gateway stored them; a call the
// gateway has no record of can't be sent, so it isn't one. An error is a
// record that couldn't be read: the caller refuses rather than guess.
func (h *MandatesHandler) sealedFillHold(ctx context.Context, tenantID string, e mandate.Exception) (bool, error) {
	if e.ProposalID == "" || e.Request.Domain != gatewayDomain {
		return false, nil
	}
	if h.outcomes == nil {
		return false, nil // no gateway record here, so no gateway calls either
	}
	// A reader that can't give a gateway hold's arguments can't say it isn't a
	// sealed fill: refused, never taken as none (a wrapped reader once hid them,
	// and every sealed fill read as an ordinary hold).
	ar, ok := h.outcomes.(tooloutcome.ArgumentsReader)
	if !ok {
		return false, errors.New("the held call's arguments can't be read here")
	}
	args, err := ar.Arguments(ctx, tenantID, []string{e.ProposalID})
	if err != nil {
		return false, err
	}
	raw, ok := args[e.ProposalID]
	if !ok {
		return false, nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false, errors.New("held call arguments don't read")
	}
	return namesSealed(v), nil
}

// namesSealed says v names a sealed fill: a step of its own "steps" with a
// "saved" key (release v2), or v1's sealed handle, a "sealed" key whose
// value is "sec_<id>:<part>", at any depth. A saved step is read only in the
// call's own steps, so another tool's "saved" argument is never one. Nothing
// else is checked here: a malformed one still asks for a release, and
// planque and the extension refuse it. v1's handle is still named so a call
// written for it waits for its owner, and is then refused, never sent.
func namesSealed(v any) bool {
	return namesSaved(v) || namesHandle(v)
}

// namesSaved says v's own steps have one with a "saved" key.
func namesSaved(v any) bool {
	m, _ := v.(map[string]any)
	steps, _ := m["steps"].([]any)
	for _, st := range steps {
		if s, ok := st.(map[string]any); ok {
			if _, saved := s["saved"]; saved {
				return true
			}
		}
	}
	return false
}

// namesHandle finds release v1's sealed handle in v, at any depth.
func namesHandle(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "sealed" && strings.HasPrefix(s, "sec_") && strings.Contains(s, ":") {
				return true
			}
			if namesHandle(x) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if namesHandle(x) {
				return true
			}
		}
	}
	return false
}

// releaseRefusal is why raw isn't a release the extension could take, or "".
// KIFF can't check its signature (the step's id and the read it names are
// planque's) or open a seal, so it checks what the extension would refuse on
// sight: release v2, within its bound, every field present, an https origin,
// one or two fields with a part each, one seal of a seal's shape per field,
// a nonce of at least 16 bytes, and an exp still ahead and at most 2 minutes
// away. No answer here quotes the release: a seal is never written back.
func releaseRefusal(raw json.RawMessage, now time.Time) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "this call fills a sign-in saved in Chrome: the allow must carry the phone's release, which this app doesn't make. Allow it on a phone that shows the fill"
	}
	if len(raw) > maxSealedRelease {
		return "the release is longer than a release can be"
	}
	var rel sealedRelease
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&rel) != nil || rel.V != 2 {
		return "the release is release v2: {v, chrome_id, op, origin, read_id, fields, nonce, exp, sig, seals}"
	}
	for _, f := range []string{rel.ChromeID, rel.Op, rel.Origin, rel.ReadID, rel.Sig} {
		if f == "" || len(f) > 1024 || strings.IndexFunc(f, unicode.IsControl) >= 0 {
			return "the release is {v, chrome_id, op, origin, read_id, fields, nonce, exp, sig, seals}, each one line"
		}
	}
	if why := releaseFieldsRefusal(blockFields(rel.Fields)); why != "" {
		return why
	}
	if len(rel.Seals) != len(rel.Fields) {
		return "the release carries one seal for each field"
	}
	for i, seal := range rel.Seals {
		if !sealShape(seal) {
			return "a seal isn't a seal's shape"
		}
		// The phone signed each seal's digest: a seal that isn't the one it
		// signed (one made from the Chrome's public key by whoever carried
		// the release) is refused here, as planque and the Chrome refuse it.
		raw, err := base64.RawURLEncoding.Strict().DecodeString(seal)
		sum := sha256.Sum256(raw)
		if err != nil || rel.Fields[i].SealSHA256 != base64.RawURLEncoding.EncodeToString(sum[:]) {
			return "a seal isn't the one the phone signed"
		}
	}
	if !strings.HasPrefix(rel.Origin, "https://") {
		return "the release's origin is an https origin"
	}
	if n, err := base64.RawURLEncoding.DecodeString(rel.Nonce); err != nil || len(n) < 16 {
		return "the release's nonce is at least 16 random bytes, base64url without padding"
	}
	exp := time.UnixMilli(rel.Exp)
	if !exp.After(now) || exp.After(now.Add(releaseAhead)) {
		return "the release has expired, or isn't due yet: check that the phone's clock is right, then allow again"
	}
	return ""
}

// blockFields is a release's fields as the block names them.
func blockFields(fs []releaseField) []blockField {
	out := make([]blockField, len(fs))
	for i, f := range fs {
		out[i] = blockField{FieldRef: f.FieldRef, Part: f.Part}
	}
	return out
}

// releaseFieldsRefusal is why fs aren't a release's fields, or "": one or
// two, each a field's ref from the read and a part, no ref or part twice.
func releaseFieldsRefusal(fs []blockField) string {
	if len(fs) < 1 || len(fs) > 2 {
		return "the release fills one or two fields"
	}
	refs, parts := map[string]bool{}, map[string]bool{}
	for _, f := range fs {
		switch {
		case f.FieldRef == "" || len(f.FieldRef) > 64 || strings.IndexFunc(f.FieldRef, unicode.IsControl) >= 0:
			return "each field names its ref from the read"
		case !savedParts[f.Part]:
			return "each field's part is username or password"
		case refs[f.FieldRef] || parts[f.Part]:
			return "a release names a field, and a part, once"
		}
		refs[f.FieldRef], parts[f.Part] = true, true
	}
	return ""
}

// sealShape says seal is base64url without padding, at most maxSeal
// characters: what planque and the extension take as a seal.
func sealShape(seal string) bool {
	if seal == "" || len(seal) > maxSeal {
		return false
	}
	for _, r := range seal {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// refuseSealedFill answers an allow of hold id and reports refused when it
// is a sealed fill the allow can't take: any answer but approve-once with a
// release (change-card, an external approver's approve). A refusal is
// always taken: it takes power away. sealed says the hold is a sealed fill
// whose allow was taken, with its release checked: the caller keeps that
// release once the hold is approved (keepSealedRelease).
func (h *MandatesHandler) refuseSealedFill(w http.ResponseWriter, r *http.Request, ident auth.Identity, tenantID, id, answer string, release json.RawMessage) (refused, sealed bool) {
	if answer == "reject" {
		return false, false
	}
	e, err := h.store.Exception(r.Context(), tenantID, id)
	if errors.Is(err, mandate.ErrExceptionNotFound) {
		return false, false // answered as before: 404
	}
	if err == nil {
		var sealed bool
		sealed, err = h.sealedFillHold(r.Context(), tenantID, e)
		if err == nil && !sealed {
			return false, false
		}
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "mandates: held call not read for a sealed fill",
			slog.String("tenant", tenantID), slog.String("exception", id), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "KIFF couldn't read the held call to check it: try again"})
		return true, true
	}
	if answer != "approve-once" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "sealed_fill_once",
			"detail": "this call fills a sign-in saved in Chrome: it's allowed once, with the phone's release, never by a change to the Card"})
		return true, true
	}
	// Only a phone makes a release, so only a phone allows a fill: a session
	// with no device key (the dashboard, the CLI) or an API key is refused,
	// as a purchase is, and KIFF's receipt carries the phone's signed answer
	// for every fill. KIFF can't check the release's own signature; this is
	// its own check of who allowed it.
	if len(ident.DeviceKey) == 0 || ident.APIKey || ident.Method == auth.MethodAPIKey {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "device_required",
			"detail": "a fill of a saved sign-in is allowed on the phone, which makes its release"})
		return true, true
	}
	// The owner allows a fill only from a card that showed it: planque's
	// signed block, kept on the hold (browser_block.go), and the release is
	// for the Chrome, step and origin that block names.
	var block json.RawMessage
	if blocks, ok := h.store.(mandate.BrowserBlocks); ok {
		block, err = blocks.BrowserBlock(r.Context(), tenantID, e.ProposalID)
	}
	if err != nil || len(block) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "release_required", "detail": "the hold can't show what it fills, so it can't be allowed"})
		return true, true
	}
	why := releaseRefusal(release, h.now())
	if why == "" {
		why = releaseFitsBlock(release, block)
	}
	if why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "release_required", "detail": why})
		return true, true
	}
	return false, true
}

// keepSealedRelease keeps an approved sealed fill's release until the
// gateway sends the call (mandate.SealedReleases). A release not kept fails
// closed: the call goes without one, and the Chrome fills nothing
// (release_missing), so the owner is asked to allow again.
func (h *MandatesHandler) keepSealedRelease(ctx context.Context, tenantID, id string, release json.RawMessage) {
	keeper, ok := h.store.(mandate.SealedReleases)
	if !ok {
		h.logger.ErrorContext(ctx, "mandates: sealed release not kept: the store keeps none", slog.String("tenant", tenantID), slog.String("exception", id))
		return
	}
	if err := keeper.KeepSealedRelease(ctx, tenantID, id, release); err != nil {
		h.logger.ErrorContext(ctx, "mandates: sealed release not kept",
			slog.String("tenant", tenantID), slog.String("exception", id), slog.String("err", err.Error()))
	}
}

// handSealedRelease puts the release the owner's phone gave for this sealed
// fill on its allowed decision, taken once (mandate.SealedReleases). Only a
// gateway call the gateway marked sealed_fill asks, so no other decision
// reads the store. A release not there, or past its exp, leaves none: the
// Chrome then fills nothing.
func (h *ProposalsHandler) handSealedRelease(ctx context.Context, tenantID string, prop kiffproposal.ActionProposal, spec domain.Spec, resp *proposalResponse) {
	if resp.Outcome != string(outcomeAllowed) || spec.Domain != gatewayDomain {
		return
	}
	if code, _ := prop.Parameters[GatewayOwnerAskParam].(string); code != words.OwnerAskSealedFill {
		return
	}
	if h.sealedReleases == nil {
		return
	}
	raw, err := h.sealedReleases.TakeSealedRelease(ctx, tenantID, prop.ID, h.now())
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: sealed release not read", slog.String("tenant", tenantID), slog.String("proposal", prop.ID), slog.String("err", err.Error()))
		return
	}
	resp.SealedRelease = raw
}

// WithProposalsSealedReleases is where the decide path takes a sealed fill's
// release from, once the owner allowed it (handSealedRelease).
func WithProposalsSealedReleases(r mandate.SealedReleases) ProposalsOption {
	return func(h *ProposalsHandler) { h.sealedReleases = r }
}

// PhoneOnly reports whether a held call is answered on the phone itself,
// over what it drew: a purchase (its case's purchase line) or a sealed fill
// (its release). A computer never asks the phone to approve one once
// (AsksHandler.WithPhoneOnly). An error means KIFF couldn't tell.
func (h *MandatesHandler) PhoneOnly(ctx context.Context, tenantID string, e mandate.Exception) (bool, error) {
	if h.purchaseHolds != nil {
		_, err := h.purchaseHolds.ByException(ctx, tenantID, e.ID)
		switch {
		case err == nil:
			return true, nil
		case !errors.Is(err, purchase.ErrNoCase):
			return false, err
		}
	}
	return h.sealedFillHold(ctx, tenantID, e)
}

package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: with KIFF's ceiling on, a signed draft takes a ceiling KIFF adds only when the digest it signed names it: the preview answers that digest, a signed submit carrying it is stored with the ceiling and confirmed, and one carrying no digest, another digest, or a ceiling KIFF would remove is refused
// Category: authority
// Attack: a signed submit takes a ceiling it wasn't shown (no digest, or the digest of nothing), or KIFF strips a ceiling the owner signed, so the Card stored is wider than the bytes signed
// Refused: 409 read_again for no digest or another one, 409 for a ceiling removed, nothing stored; the digest the preview answered is taken, with the ceiling in the Card issued
func TestASignedDraftTakesKIFFsCeilingOnlyByTheDigestItSigned(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: shopYAML}, WithGuardOnAccept(true))
	// Money lookups held for the owner, with no total of their own: KIFF's rule 2 bounds them by its ceiling alone.
	bare := func(id string) map[string]any {
		return map[string]any{"id": id, "subject": "rae", "domain": "shop", "on_exceed": "owner",
			"grants": []map[string]any{{"action": "list_orders", "opens": []map[string]any{{"class": "money"}}}}}
	}
	preview := func(c map[string]any) (int, map[string]any) {
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	submit := func(c map[string]any, digest any) (int, map[string]any) {
		body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}}
		if digest != nil {
			body["openings_digest"] = digest
		}
		return r.submit(admin(), body)
	}
	guarded := func(id string) bool {
		ms, _ := r.store.List(context.Background(), "t1")
		for _, m := range ms {
			if m.ID == id && m.Active(r.now) {
				for _, a := range m.Aggregates {
					if a.Guard() && a.Limit == mandate.GuardLimit && a.Window == mandate.WindowCalendarDay {
						return true
					}
				}
			}
		}
		return false
	}

	code, out := preview(bare("rae-a"))
	digest, _ := out["openings_digest"].(string)
	if code != http.StatusOK || digest == "" || digest == openingsDigest(nil, nil, nil) {
		t.Fatalf("preview of Cards KIFF adds its ceiling to: %d %v", code, out)
	}
	// The Cards previewed are the Cards stored, ceiling in; their lines never draw it.
	if shown := mustJSON(t, out["cards"]); !strings.Contains(shown, `"origin":"guard"`) || strings.Contains(mustJSON(t, out["cards"].([]any)[0].(map[string]any)["lines"]), "10") {
		t.Fatalf("the preview's Cards: %s", shown)
	}

	for name, d := range map[string]any{"no digest": nil, "the digest of nothing": openingsDigest(nil, nil, nil), "another digest": "sha256:00"} {
		if code, out := submit(bare("rae-a"), d); code != http.StatusConflict || out["error"] != errReadAgain || r.cardActive("rae-a") {
			t.Errorf("%s: %d %v, issued %v", name, code, out, r.cardActive("rae-a"))
		}
	}

	code, out = submit(bare("rae-a"), digest)
	if code != http.StatusCreated || out["status"] != "confirmed" || !guarded("rae-a") {
		t.Fatalf("signed with the preview's digest: %d %v, guarded %v", code, out, guarded("rae-a"))
	}

	// A ceiling the owner signed where KIFF's rules put none is never removed after the signature, digest or not.
	withGuard := map[string]any{"id": "rae-g", "subject": "rae", "domain": "shop", "grants": []map[string]any{{"action": "list_orders"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}, {"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day", "origin": "guard"}}}
	if code, out := submit(withGuard, openingsDigest(nil, nil, nil)); code != http.StatusConflict || out["error"] != ceilingNotKIFFs || r.cardActive("rae-g") {
		t.Errorf("a signed ceiling KIFF would remove: %d %v", code, out)
	}
}

// Invariant: the digest names each ceiling KIFF adds with the ceiling itself, one JSON line each, so no opening's value can spell a ceiling line and a ceiling changed since the preview isn't the one signed
// Category: authority
// Attack: an opening's value carrying a newline and a ceiling line's bytes, so one set of lines reads as another; or KIFF's ceiling changed between preview and submit riding the old digest
// Refused: each such digest differs from the real one
func TestTheDigestCantBeSpelledByAnotherLine(t *testing.T) {
	before := []json.RawMessage{json.RawMessage(`{"id":"c","grants":[{"action":"refund"}]}`)}
	fill := func(value string) []json.RawMessage {
		b, _ := json.Marshal(map[string]any{"id": "c", "grants": []any{map[string]any{"action": "refund", "opens": []any{map[string]any{"class": "money", "argument": "op", "value": value}}}}})
		return []json.RawMessage{b}
	}
	g := mandate.KIFFGuard()
	guardLine, _ := json.Marshal([]any{"guard", 0, "c", string(g.Quantity.Kind), g.Limit, string(g.Window), string(g.Origin)})
	real := openingsDigest(before, fill("x"), []int{0})
	if spelled := openingsDigest(before, fill("x\"]\n"+string(guardLine)), nil); spelled == real {
		t.Fatal("an opening's value spelled KIFF's ceiling line")
	}
	opening, _ := json.Marshal([]any{"opening", "c", "refund", "money", "op", "x"})
	sum := sha256.Sum256([]byte(string(opening) + "\n" + string(guardLine) + "\n"))
	if want := "sha256:" + hex.EncodeToString(sum[:]); real != want {
		t.Fatalf("the digest isn't each line with the ceiling itself: %s, want %s", real, want)
	}
	other, _ := json.Marshal([]any{"guard", 0, "c", string(g.Quantity.Kind), g.Limit + 1, string(g.Window), string(g.Origin)})
	sum = sha256.Sum256([]byte(string(opening) + "\n" + string(other) + "\n"))
	if "sha256:"+hex.EncodeToString(sum[:]) == real {
		t.Fatal("another ceiling read as KIFF's")
	}
}

// Invariant: a signed submit KIFF adds a ceiling to carries a digest whether or not it confirms; one that adds nothing and needn't confirm carries none, as before
// Category: authority
// Attack: a signer that can't confirm (so its digest isn't required for openings) gets a ceiling it never read
// Refused: openingsRead is false for an add with no digest, required or not, and with no want at all
func TestACeilingKIFFAddsNeedsTheDigestEvenWhereOpeningsDont(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	got := openingsDigest(nil, nil, []int{0})
	if openingsRead(req, got, true) {
		t.Error("no want at all: a ceiling added was taken")
	}
	loose := withOpeningsWant(req, openingsWant{})
	if openingsRead(loose, got, true) {
		t.Error("a digest not required: a ceiling added was taken with none")
	}
	if !openingsRead(loose, openingsDigest(nil, nil, nil), false) || !openingsRead(req, openingsDigest(nil, nil, nil), false) {
		t.Error("nothing added, nothing required: refused")
	}
	if !openingsRead(withOpeningsWant(req, openingsWant{digest: got}), got, true) {
		t.Error("the digest naming the ceiling: refused")
	}
}

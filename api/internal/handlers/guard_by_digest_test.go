package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/kiff/cloud/api/internal/words"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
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
	// The Cards previewed are the Cards stored, ceiling in; their lines say it in words, never its figure.
	lines := mustJSON(t, out["cards"].([]any)[0].(map[string]any)["lines"])
	if shown := mustJSON(t, out["cards"]); !strings.Contains(shown, `"origin":"guard"`) || !strings.Contains(lines, words.Of(words.EN).KiffStopAsks) || strings.ContainsAny(strings.ReplaceAll(lines, "10 minutes", ""), "0123456789") {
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

// Invariant: KIFF's rule 1 reads a drafted Card beside the Cards in force, which always carry their domain's id: a held money Card whose every action a Card in force bounds by an owner's money total gets KIFF's ceiling, as on the path that issues it
// Category: authority
// Attack: none widens here; a drafted Card read with no domain id never matches a Card in force, so a Card KIFF's rules bound by its ceiling alone is refused (409, or 400 "bounds nothing") where it is a Card
// Refused: nothing; the preview answers 200 with the ceiling in, and the signed submit with its digest is stored with it
func TestRule1ReadsADraftBesideTheCardsInForce(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: shopYAML}, WithGuardOnAccept(true))
	ctx := context.Background()
	// rae's refunds Card in force, with an owner's money total over every refund: its domain id is set, as issuing sets it.
	inForce := mandate.Mandate{ID: "rae-refund", TenantID: "t1", Subject: "rae", Domain: "shop", DomainID: "shop",
		Grants:     []mandate.Grant{{Action: "refund_order"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Limit: 50000, Window: mandate.WindowCalendarDay}},
	}
	if err := r.store.Issue(ctx, inForce, "alice"); err != nil {
		t.Fatal(err)
	}
	if !r.cardActive("rae-refund") {
		t.Fatal("the Card in force isn't active")
	}
	// Held for the owner, refunds opening money, a per-call cap, no total of its own: rule 1, bounded by rae-refund.
	held := map[string]any{"id": "rae-money", "subject": "rae", "domain": "shop", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "refund_order", "opens": []map[string]any{{"class": "money"}},
			"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 1000}}}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{held}})
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	digest, _ := out["openings_digest"].(string)
	if rr.Code != http.StatusOK || !strings.Contains(mustJSON(t, out["cards"]), `"origin":"guard"`) || digest == openingsDigest(nil, nil, nil) {
		t.Fatalf("a held Card bounded by a Card in force: %d %v", rr.Code, out)
	}
}

// Invariant: a signed Card KIFF adds its ceiling to keeps every other term exactly as signed, an int64 above 2^53 included
// Category: money
// Attack: the re-encoding that adds KIFF's ceiling reads numbers through float64, so a per-call max of 9007199254740995 is stored as 9007199254740996, one unit wider than the owner signed
// Refused: nothing is widened; the Card stored holds the max signed, to the unit
func TestKIFFsCeilingKeepsEverySignedNumber(t *testing.T) {
	const max int64 = 9007199254740995 // 2^53 + 3: float64 can't hold it
	raw := []json.RawMessage{json.RawMessage(`{"id":"c","subject":"rae","domain":"shop","on_exceed":"owner","grants":[{"action":"list_orders","opens":[{"class":"money"}],"per_action_max":[{"quantity":"sum(limit)","max":9007199254740995}]}]}`)}
	// Rule 1: held, opening money, a per-call cap, every action bounded by an owner's money total on a Card in force.
	cards := []mandate.Mandate{{ID: "c", TenantID: "t1", Subject: "rae", Domain: "shop", DomainID: "shop", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "list_orders", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
			PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "limit"}, Max: max}}}}}}
	inForce := []mandate.Mandate{{ID: "b", TenantID: "t1", Subject: "rae", Domain: "shop", DomainID: "shop",
		Grants:     []mandate.Grant{{Action: "list_orders"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "limit"}, Limit: 500, Window: mandate.WindowCalendarDay}}}}
	out, ch := guardsApplied(raw, cards, inForce, nil, time.Now())
	if len(ch.added) != 1 {
		t.Fatalf("KIFF's ceiling wasn't added: %+v", ch)
	}
	if !strings.Contains(string(out[0]), `"max":9007199254740995`) || !strings.Contains(string(out[0]), `"origin":"guard"`) {
		t.Fatalf("the Card re-encoded: %s, want max %d kept and the ceiling in", out[0], max)
	}
}

// Invariant: a refused Card in force bounded only by a count total bounds a held money Card's every action (rule 1 reads an owner's count total as a bound): with KIFF's ceiling on, the held Card's preview answers with the ceiling in, and the signed submit carrying that digest is stored and confirmed
// Category: authority
// Attack: none widens here; a count total read as no bound leaves the held money Card with no aggregate, refused 400 "a mandate with no aggregate bounds nothing" where KIFF's rules give it a ceiling, so the switch turns a Card the owner may sign into a refusal
// Refused: nothing; the preview answers 200 with KIFF's ceiling in, and the signed submit with its digest answers 201
func TestARefusedCountTotalBoundsAHeldMoneyCard(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: shopYAML}, WithGuardOnAccept(true))
	// rae's refunds Card in force: up to 100 a refund, refused past 5 a day, a count and no money total.
	refused := mandate.Mandate{ID: "rae-refund", TenantID: "t1", Subject: "rae", Domain: "shop", DomainID: "shop", OnExceed: mandate.OnExceedRefuse,
		Grants:     []mandate.Grant{{Action: "refund_order", PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 100}}}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}}
	if err := r.store.Issue(context.Background(), refused, "alice"); err != nil {
		t.Fatal(err)
	}
	// Held for the owner, refunds opening money, up to 50 a call, no total of its own.
	held := map[string]any{"id": "rae-money", "subject": "rae", "domain": "shop", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "refund_order", "opens": []map[string]any{{"class": "money"}},
			"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 50}}}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{held}})
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusOK || !strings.Contains(mustJSON(t, out["cards"]), `"origin":"guard"`) {
		t.Fatalf("a held money Card bounded by a refused count total: %d %v", rr.Code, out)
	}
	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{held}, "openings_digest": out["openings_digest"]})
	if code != http.StatusCreated {
		t.Fatalf("the signed submit with the preview's digest: %d %v", code, d)
	}
}

// Invariant: a signer who may not confirm (an editor: Cards, but not keys) needs KIFF's digest for a ceiling KIFF adds, as an owner does: a signed submit carrying none is refused and nothing is stored
// Category: authority
// Attack: an editor's signed bytes take KIFF's ceiling unshown, since its digest isn't required for openings
// Refused: 409 read_again, no draft and no Card; the preview's digest is taken, as a draft that waits for an owner
func TestAMemberWhoCantConfirmNeedsTheDigestForKIFFsCeiling(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: shopYAML}, WithGuardOnAccept(true))
	editor := auth.Identity{Subject: "erin", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleEditor,
		Roles: membership.IdentityRoles(membership.RoleEditor)}
	if mayConfirm(editor) {
		t.Fatal("the editor may confirm, so this row reads nothing new")
	}
	bare := map[string]any{"id": "rae-e", "subject": "rae", "domain": "shop", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "list_orders", "opens": []map[string]any{{"class": "money"}}}}}
	body := func(digest string) map[string]any {
		b := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{bare}}
		if digest != "" {
			b["openings_digest"] = digest
		}
		return b
	}
	drafts := func() int {
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts", nil)
		var out struct {
			Drafts []any `json:"drafts"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return len(out.Drafts)
	}
	if code, out := r.submit(editor, body("")); code != http.StatusConflict || out["error"] != errReadAgain || r.cardActive("rae-e") || drafts() != 0 {
		t.Fatalf("an editor's signed submit with no digest: %d %v, issued %v, drafts %d", code, out, r.cardActive("rae-e"), drafts())
	}
	rr := do(t, r.mux, editor, http.MethodPost, "/v1/me/agent-drafts/preview", body(""))
	var p map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &p)
	digest, _ := p["openings_digest"].(string)
	if rr.Code != http.StatusOK || digest == "" {
		t.Fatalf("the editor's preview: %d %v", rr.Code, p)
	}
	if code, out := r.submit(editor, body(digest)); code != http.StatusCreated || out["status"] != "draft" || r.cardActive("rae-e") {
		t.Fatalf("an editor's signed submit with the preview's digest: %d %v, issued %v", code, out, r.cardActive("rae-e"))
	}
}

package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// doIn is do in lang, as an app's Accept-Language asks for its lines.
func doIn(t *testing.T, mux *http.ServeMux, id auth.Identity, lang, method, path string, body any) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Accept-Language", lang)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusOK {
		t.Fatalf("%s %s in %s: %d %s", method, path, lang, rr.Code, rr.Body.String())
	}
	return out
}

func refundDraft(max int) map[string]any {
	return map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{cardMax("rae-refund", "rae", max)}}
}

func digestsOf(v map[string]any) kiffDigests {
	return kiffDigests{Rows: jsonStr(v["kiff_rows_digest"]), Lines: jsonStr(v["kiff_lines_digest"]), Lang: jsonStr(v["kiff_lines_lang"])}
}

func withDigests(body map[string]any, d kiffDigests) map[string]any {
	out := map[string]any{}
	for k, v := range body {
		out[k] = v
	}
	out["kiff_rows_digest"], out["kiff_lines_digest"], out["kiff_lines_lang"] = d.Rows, d.Lines, d.Lang
	return out
}

// Rows 1 and 2: a preview serves both digests and the lines' language. The rows' digest carries no words, so it's
// the same in every language; the lines' digest binds the words served and their language, so it isn't.
func TestAPreviewServesTheRowsDigestApartFromItsWords(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "irreversible"}}))
	en := digestsOf(doIn(t, r.mux, agentKey("setup-agent", ""), "en", http.MethodPost, "/v1/me/agent-drafts/preview", refundDraft(10000)))
	fr := digestsOf(doIn(t, r.mux, agentKey("setup-agent", ""), "fr-FR,fr;q=0.9", http.MethodPost, "/v1/me/agent-drafts/preview", refundDraft(10000)))
	if !en.whole() || !fr.whole() {
		t.Fatalf("a preview without its digests: %+v %+v", en, fr)
	}
	if en.Lang != "en" || fr.Lang != "fr" {
		t.Errorf("the lines' language: %q %q", en.Lang, fr.Lang)
	}
	if en.Rows != fr.Rows {
		t.Error("the rows' digest changes with the language: it carries words")
	}
	if en.Lines == fr.Lines {
		t.Error("the lines' digest is the same in English and French: it doesn't bind the words")
	}
}

// Rows 3 to 6, 9 and 11: a submit carrying its preview's digests is taken while a preview of the same body in the
// same language still answers both, and the draft holds them; a gate, a body or a line changed since is refused and
// nothing is stored. A submit with none is taken as before; one with part of them is refused.
// Category: authority
// Attack: a sheet's rows are drawn from one preview and the draft stored is another
func TestASubmitIsHeldToTheRowsItsSheetDrew(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	agent := agentKey("setup-agent", "")
	preview := func(lang string, max int) kiffDigests {
		return digestsOf(doIn(t, r.mux, agent, lang, http.MethodPost, "/v1/me/agent-drafts/preview", refundDraft(max)))
	}
	stored := func() int {
		ds, _ := r.drafts.Waiting(t.Context(), "t1", r.now)
		return len(ds)
	}

	read := preview("fr", 10000)

	// Row 4: KIFF's class for the tool changes after the preview, so its gate does.
	tools["refund"] = tooloutcome.ToolClass{Class: "read"}
	if code, out := r.submit(agent, withDigests(refundDraft(10000), read)); code != http.StatusConflict || out["error"] != "rows_changed" {
		t.Fatalf("a gate changed since the preview: %d %v", code, out)
	}
	tools["refund"] = tooloutcome.ToolClass{Class: "irreversible"}

	// Row 5: the body changed, its gates the same.
	if code, out := r.submit(agent, withDigests(refundDraft(9000), read)); code != http.StatusConflict || out["error"] != "rows_changed" {
		t.Fatalf("a body changed since the preview: %d %v", code, out)
	}
	// Row 11: the lines' digest from another language, the rows' the same.
	en := preview("en", 10000)
	if code, out := r.submit(agent, withDigests(refundDraft(10000), kiffDigests{Rows: read.Rows, Lines: en.Lines, Lang: read.Lang})); code != http.StatusConflict || out["error"] != "rows_changed" {
		t.Fatalf("lines from another preview: %d %v", code, out)
	}
	// Part of them: refused as malformed.
	if code, out := r.submit(agent, withDigests(refundDraft(10000), kiffDigests{Rows: read.Rows})); code != http.StatusBadRequest {
		t.Fatalf("the rows' digest alone: %d %v", code, out)
	}
	if n := stored(); n != 0 {
		t.Fatalf("a refused submit stored %d drafts", n)
	}

	// Row 3 and 9: equal, taken, and the draft holds them and reads them back.
	code, d := r.submit(agent, withDigests(refundDraft(10000), read))
	if code != http.StatusCreated {
		t.Fatalf("the preview's digests: %d %v", code, d)
	}
	got := doIn(t, r.mux, admin(), "en", http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
	if digestsOf(got) != read {
		t.Fatalf("the draft reads back %+v, not %+v", digestsOf(got), read)
	}

	// Row 6: none, as before.
	if code, out := r.submit(agent, refundDraft(10000)); code != http.StatusCreated || out["kiff_rows_digest"] != nil {
		t.Fatalf("a submit without digests: %d %v", code, out)
	}
}

// Row 10: an approval signs the digests its sheet drew. A draft holding them is confirmed only by an approval
// carrying the same; an approval carrying them confirms only a draft holding the same. Nothing is issued otherwise.
// Category: authority
// Attack: an approval signed over one set of rows confirms a draft holding another
func TestAnApprovalSignsTheRowsItsSheetDrew(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "irreversible"}}))
	agent := agentKey("setup-agent", "")
	read := digestsOf(doIn(t, r.mux, agent, "en", http.MethodPost, "/v1/me/agent-drafts/preview", refundDraft(10000)))
	code, d := r.submit(agent, withDigests(refundDraft(10000), read))
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	confirm := func(id, version string, dg kiffDigests) int {
		body := map[string]any{"version": version}
		if !dg.empty() {
			body = withDigests(body, dg)
		}
		// Behind the fingerprint, as a phone approves an irreversible Card.
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body).Code
	}
	id, version := d["id"].(string), d["version"].(string)
	if c := confirm(id, version, kiffDigests{}); c != http.StatusConflict {
		t.Errorf("an approval without the digests its draft holds: %d", c)
	}
	other := read
	other.Rows = "sha256:" + hex.EncodeToString(make([]byte, 32))
	if c := confirm(id, version, other); c != http.StatusConflict {
		t.Errorf("an approval signed over other rows: %d", c)
	}
	if r.cardActive("rae-refund") {
		t.Fatal("a refused approval issued the Card")
	}
	if c := confirm(id, version, read); c != http.StatusOK {
		t.Fatalf("the approval over the rows the draft holds: %d", c)
	}
	if !r.cardActive("rae-refund") {
		t.Fatal("the approval issued nothing")
	}

	// A draft holding none, confirmed by an approval carrying some: refused.
	code, plain := r.submit(agent, map[string]any{"agent_id": "sam", "label": "Sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, plain)
	}
	if c := confirm(plain["id"].(string), plain["version"].(string), read); c != http.StatusConflict {
		t.Errorf("an approval's digests over a draft that holds none: %d", c)
	}
}

// Row 7: a grant KIFF can't class is bound as unknown, so its digest differs from the same grant asking.
func TestAGrantWithNoClassIsBoundAsUnknown(t *testing.T) {
	t.Parallel()
	shown := func(gate string) []any {
		return []any{map[string]any{"grants": []any{map[string]any{"action": "refund", "gate": gate}}, "lines": []any{"Refunds a charge"}}}
	}
	unknown := kiffDigestsOf("en", []byte(`[]`), shown(gateUnknown), nil)
	asks := kiffDigestsOf("en", []byte(`[]`), shown(gateAsks), nil)
	if unknown.Rows == "" || unknown.Rows == asks.Rows {
		t.Fatalf("an unknown gate isn't bound apart from asks: %q %q", unknown.Rows, asks.Rows)
	}
	if unknown.Lines != asks.Lines {
		t.Error("a gate changed the lines' digest: the rows' carries it")
	}
}

// kiffRowsVector is tafs's vectors/kiff-rows-digest.json, byte for byte (testdata/kiff-rows-digest.json): every app
// rebuilds both digests from it as KIFF does.
const kiffRowsVector = "sha256:7bf4343d290853dbfe6157aae257f835cd7c2659ac77f9a8c031cc21b7f3fdeb"

// Row 8: the encoding is canonical (keys sorted, no whitespace, no HTML escaping, UTF-8 as served), pinned by the
// shared vector, whose bytes are pinned here too.
func TestTheDigestsMatchTheSharedVector(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/kiff-rows-digest.json")
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(b); "sha256:"+hex.EncodeToString(sum[:]) != kiffRowsVector {
		t.Fatalf("testdata/kiff-rows-digest.json isn't the shared vector's bytes: sha256:%x", sum)
	}
	var v struct {
		Cases []struct {
			Name          string          `json:"name"`
			Lang          string          `json:"lang"`
			Cards         json.RawMessage `json:"cards"`
			Shown         []any           `json:"shown"`
			CategoryLines any             `json:"category_lines"`
			Rows          string          `json:"kiff_rows_digest"`
			Lines         string          `json:"kiff_lines_digest"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Cases) == 0 {
		t.Fatalf("the vector: %v", err)
	}
	for _, c := range v.Cases {
		got := kiffDigestsOf(c.Lang, c.Cards, c.Shown, c.CategoryLines)
		if got.Rows != c.Rows || got.Lines != c.Lines {
			t.Errorf("%s: got %s %s, the vector says %s %s", c.Name, got.Rows, got.Lines, c.Rows, c.Lines)
		}
	}
	// Key order and HTML characters don't move it: the same object written two ways digests the same.
	a := kiffDigest(map[string]any{"b": "<&>", "a": 1})
	if a != kiffDigest(map[string]any{"a": 1, "b": "<&>"}) || a != "sha256:"+hexSum(`{"a":1,"b":"<&>"}`) {
		t.Errorf("the canonical encoding: %s", a)
	}
}

func hexSum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

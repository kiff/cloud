package handlers_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/words"
)

// A change that widens a Card is signed on the phone, behind the fingerprint
// or face: the API refuses it from a browser's session with
// critical_key_required. The Card forms then say so in the reader's
// language, and where to finish it, never the bare code, and nothing is
// issued.
func TestAWideningCardFormSendsThePersonToThePhone(t *testing.T) {
	t.Parallel()
	api := &cardAPI{reject: "critical_key_required", rejectStatus: http.StatusForbidden}
	h, c := toolCardRig(t, api)
	post := func(path, lang string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept-Language", lang)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, tc := range []struct {
		form, lang, path string
		values           url.Values
	}{
		{"the Cards form", "fr-FR,fr;q=0.9", "/cards", url.Values{"subject": {"refund-agent"}, "domain": {"refunds"}, "actions": {"ISSUE_REFUND"},
			"quantity_kind": {"count"}, "limit": {"9"}, "window": {"calendar_day"}}},
		{"a tool's Card form", "en", "/tools/issue_refund/card", url.Values{"agent": {"refund-agent"}, "calls": {"9"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}},
		{"a tool's Card form", "ar", "/tools/issue_refund/card", url.Values{"agent": {"refund-agent"}, "calls": {"9"}, "window": {"calendar_day"}, "on_exceed": {"refuse"}}},
	} {
		rec := post(tc.path, tc.lang, tc.values)
		body := html.UnescapeString(rec.Body.String())
		// The line stands alone, isolated, with no English sentence glued in
		// front of it.
		want := "\u2068" + words.CardPhone(words.UpgradeFromHeader(tc.lang)) + "\u2069"
		if !strings.Contains(body, want) || strings.Contains(body, "critical_key_required") || strings.Contains(body, ": "+want) {
			t.Errorf("%s in %s: %d, want the phone line %q and no code; got %s", tc.form, tc.lang, rec.Code, want, body)
		}
	}
	if len(api.issued) != 0 {
		t.Fatalf("issued %v", api.issued)
	}
}

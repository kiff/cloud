package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/tafscloud"
	"github.com/kiff/cloud/web/internal/words"
)

type fakeBuyingAPI struct {
	buying          tafscloud.Buying
	places          tafscloud.BuyingPlaces
	readErr, setErr error
	bearer          string
	got             *tafscloud.BuyingProfile
	gotVersion      int
}

func (f *fakeBuyingAPI) Buying(_ context.Context, bearer string) (tafscloud.Buying, error) {
	f.bearer = bearer
	return f.buying, f.readErr
}

func (f *fakeBuyingAPI) SetBuying(_ context.Context, bearer string, p tafscloud.BuyingProfile, version int) (tafscloud.Buying, error) {
	f.bearer, f.got, f.gotVersion = bearer, &p, version
	return f.buying, f.setErr
}

func (f *fakeBuyingAPI) BuyingPlaces(context.Context, string) (tafscloud.BuyingPlaces, error) {
	return f.places, nil
}

func serveBuying(api *fakeBuyingAPI, r *http.Request) (int, string, http.Header) {
	mux := http.NewServeMux()
	NewBuyingSettingsHandler(api, StaticBearerSource(), nil).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec.Code, rec.Body.String(), rec.Header()
}

// shown is s as the page writes it (html/template escapes more than
// HTMLEscapeString: a "+" too).
func shown(s string) string {
	var b strings.Builder
	_ = shownText.Execute(&b, s)
	return b.String()
}

var shownText = template.Must(template.New("shown").Parse("{{.}}"))

// buyingVector is tafs's vectors/buying-profile.json (copied as
// testdata/buying-profile.json, as api/internal/mandate's is): every change
// Settings › Buying may send, and tafs cloud's answer.
type buyingVector struct {
	Hidden   [][2]string `json:"hidden"`
	Tafs     []string    `json:"tafs"`
	Profiles []struct {
		Name    string          `json:"name"`
		Company bool            `json:"company"`
		Body    json.RawMessage `json:"body"`
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
	} `json:"profiles"`
}

func readBuyingVector(t *testing.T) buyingVector {
	t.Helper()
	raw, err := os.ReadFile("testdata/buying-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var v buyingVector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Profiles) == 0 || len(v.Hidden) == 0 {
		t.Fatal("the vector has no profiles or no hidden set")
	}
	return v
}

// The page refuses exactly the characters tafs cloud refuses.
func TestBuyingHiddenSetIsTheVectors(t *testing.T) {
	t.Parallel()
	v := readBuyingVector(t)
	var want [][2]rune
	for _, h := range v.Hidden {
		lo, err1 := strconv.ParseInt(h[0], 16, 32)
		hi, err2 := strconv.ParseInt(h[1], 16, 32)
		if err1 != nil || err2 != nil {
			t.Fatalf("range %v", h)
		}
		want = append(want, [2]rune{rune(lo), rune(hi)})
	}
	if !reflect.DeepEqual(hiddenRanges, want) {
		t.Fatalf("the page's hidden set isn't the vector's:\n got %v\nwant %v", hiddenRanges, want)
	}
	for _, r := range []rune{0x200C, 0x200D, 'a', 'é', 'ß', '中', 0x05D0} {
		if hasHidden(string(r)) {
			t.Errorf("U+%04X is refused, and names are written with it", r)
		}
	}
}

// formOf is the form a person fills to send body, or false when no form can
// say it (a field the profile doesn't have).
func formOf(t *testing.T, body json.RawMessage) (url.Values, bool) {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatal(err)
	}
	only := func(raw json.RawMessage, keys ...string) (map[string]string, bool) {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return nil, false
		}
		out := map[string]string{}
		for k, x := range m {
			s, ok := x.(string)
			if !ok || !contains(keys, k) {
				return nil, false
			}
			out[k] = s
		}
		return out, true
	}
	addrKeys := []string{"name", "line1", "line2", "postal_code", "city", "region", "country"}
	f := url.Values{"lang": {"en"}, "version": {"3"}}
	for k, raw := range top {
		switch k {
		case "buyer":
			b, ok := only(raw, "name", "email", "phone")
			if !ok {
				return nil, false
			}
			f.Set("buyer_name", b["name"])
			f.Set("buyer_email", b["email"])
			f.Set("buyer_phone", b["phone"])
		case "deliver_to":
			var list []json.RawMessage
			if json.Unmarshal(raw, &list) != nil {
				return nil, false
			}
			for _, a := range list {
				m, ok := only(a, addrKeys...)
				if !ok {
					return nil, false
				}
				for _, ak := range addrKeys {
					f.Add("d_"+ak, m[ak])
				}
			}
		case "invoice":
			var inv map[string]json.RawMessage
			if json.Unmarshal(raw, &inv) != nil {
				return nil, false
			}
			for ik, iv := range inv {
				switch ik {
				case "name", "vat_number":
					var s string
					if json.Unmarshal(iv, &s) != nil {
						return nil, false
					}
					f.Set("i_"+ik, s)
				case "address":
					m, ok := only(iv, addrKeys...)
					if !ok {
						return nil, false
					}
					for _, ak := range addrKeys {
						name := "i_" + ak
						if ak == "name" {
							name = "i_addr_name"
						}
						f.Set(name, m[ak])
					}
				default:
					return nil, false
				}
			}
		case "documents_to":
			d, ok := only(raw, "kind", "connection", "folder", "taf")
			if !ok {
				return nil, false
			}
			f.Set("doc_kind", d["kind"])
			// Each kind's own "connected app" list: the form sends both.
			switch d["kind"] {
			case "drive":
				f.Set("doc_drive", d["connection"])
			case "accounting":
				f.Set("doc_accounting", d["connection"])
			}
			f.Set("doc_folder", d["folder"])
			f.Set("doc_taf", d["taf"])
		default:
			return nil, false
		}
	}
	return f, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func vectorHidden(v buyingVector, body json.RawMessage) bool {
	var walk func(any) bool
	walk = func(x any) bool {
		switch x := x.(type) {
		case string:
			for _, r := range x {
				for _, h := range v.Hidden {
					lo, _ := strconv.ParseInt(h[0], 16, 32)
					hi, _ := strconv.ParseInt(h[1], 16, 32)
					if int64(r) >= lo && int64(r) <= hi {
						return true
					}
				}
			}
		case map[string]any:
			for _, y := range x {
				if walk(y) {
					return true
				}
			}
		case []any:
			for _, y := range x {
				if walk(y) {
					return true
				}
			}
		}
		return false
	}
	var decoded any
	_ = json.Unmarshal(body, &decoded)
	return walk(decoded)
}

// Every case in the vector, typed into the form: a character that doesn't
// show is refused on the page with tafs cloud's code and never sent; anything
// else is sent exactly as the vector's body, and tafs cloud's answer is
// worded by its code, at its fields. A case no form can type (a field the
// profile doesn't have) is one tafs cloud alone refuses.
func TestBuyingFormWalksTheVector(t *testing.T) {
	t.Parallel()
	v := readBuyingVector(t)
	en := words.BuyingIn("en")
	walked := 0
	for _, c := range v.Profiles {
		t.Run(c.Name, func(t *testing.T) {
			form, ok := formOf(t, c.Body)
			if !ok {
				if c.Code != "not_a_profile" && c.Code != "documents_to" {
					t.Fatalf("no form types this case, and tafs cloud refuses it with %q", c.Code)
				}
				return
			}
			walked++
			api := &fakeBuyingAPI{}
			if !c.OK {
				api.setErr = &tafscloud.BuyingRefusal{Code: c.Code}
			}
			status, body, hdr := serveBuying(api, settingsRequest(http.MethodPost, BuyingSettingsPath, form, true))
			if vectorHidden(v, c.Body) {
				if api.got != nil {
					t.Fatal("a character that doesn't show was sent to tafs cloud")
				}
				if status != http.StatusOK || !strings.Contains(body, shown(en.Refusal(words.BuyingHidden))) {
					t.Fatalf("status %d; the hidden line isn't shown", status)
				}
				if !strings.Contains(body, `data-code="`+c.Code+`"`) {
					t.Errorf("refused, but not as tafs cloud's %q", c.Code)
				}
				return
			}
			if api.got == nil {
				t.Fatal("nothing was sent to tafs cloud")
			}
			var want tafscloud.BuyingProfile
			if err := json.Unmarshal(c.Body, &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(*api.got, want) {
				t.Errorf("sent %+v\nwant %+v", *api.got, want)
			}
			if api.gotVersion != 3 {
				t.Errorf("drafted on version %d, want the form's 3", api.gotVersion)
			}
			if c.OK {
				if status != http.StatusSeeOther || !strings.HasPrefix(hdr.Get("Location"), BuyingSettingsPath+"?saved=1") {
					t.Errorf("kept, but status %d to %q", status, hdr.Get("Location"))
				}
				return
			}
			if !strings.Contains(body, shown(en.Refusal(c.Code))) || !strings.Contains(body, `data-code="`+c.Code+`"`) {
				t.Errorf("refused %q, and the page doesn't say so", c.Code)
			}
			// What was typed stays, to correct.
			var b struct {
				Buyer struct{ Name string } `json:"buyer"`
			}
			_ = json.Unmarshal(c.Body, &b)
			if b.Buyer.Name != "" && !strings.Contains(body, `value="`+shown(b.Buyer.Name)+`"`) {
				t.Errorf("the typed name isn't kept")
			}
		})
	}
	if walked < len(v.Profiles)-3 {
		t.Errorf("walked %d of %d cases through the form", walked, len(v.Profiles))
	}
}

// The refused-on-the-page line in every language the apps speak.
func TestBuyingHiddenInEveryLanguage(t *testing.T) {
	t.Parallel()
	for _, lang := range words.UpgradeLanguages {
		form := url.Values{"lang": {lang}, "version": {"0"}, "buyer_name": {"Ana\u202eLind"}, "buyer_email": {"orders@example.com"},
			"d_line1": {"1 Main St"}, "d_postal_code": {"75002"}, "d_city": {"Paris"}, "d_country": {"FR"}, "doc_kind": {"files"}}
		api := &fakeBuyingAPI{}
		_, body, _ := serveBuying(api, settingsRequest(http.MethodPost, BuyingSettingsPath, form, true))
		w := words.BuyingIn(lang)
		for _, s := range []string{w.Refusal(words.BuyingHidden), w.BuyerTitle, w.Save} {
			if !strings.Contains(body, shown(s)) {
				t.Errorf("%s: %q isn't on the page", lang, s)
			}
		}
		if api.got != nil {
			t.Errorf("%s: sent", lang)
		}
	}
}

// A change on a stale version shows the profile as it stands, never what
// was typed over it.
func TestBuyingStaleShowsItAsItStands(t *testing.T) {
	t.Parallel()
	now := tafscloud.Buying{Version: 7, Profile: &tafscloud.BuyingProfile{
		Buyer:       tafscloud.BuyingBuyer{Name: "Bo Berg", Email: "bo@example.com"},
		DeliverTo:   []tafscloud.BuyingAddress{{Line1: "4 Narva mnt", PostalCode: "10117", City: "Tallinn", Country: "EE"}},
		DocumentsTo: tafscloud.BuyingDocuments{Kind: "drive", Connection: "Google Drive", Folder: "Invoices"},
	}}
	api := &fakeBuyingAPI{setErr: &tafscloud.BuyingRefusal{Code: "stale", Current: &now}}
	form := url.Values{"lang": {"fr"}, "version": {"6"}, "buyer_name": {"Ana Lind"}, "buyer_email": {"orders@example.com"},
		"d_line1": {"12 rue de la Paix"}, "d_postal_code": {"75002"}, "d_city": {"Paris"}, "d_country": {"FR"}, "doc_kind": {"files"}}
	status, body, _ := serveBuying(api, settingsRequest(http.MethodPost, BuyingSettingsPath, form, true))
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	fr := words.BuyingIn("fr")
	for _, want := range []string{shown(fr.Refusal("stale")), `value="Bo Berg"`, `name="version" value="7"`, `value="Tallinn"`, `value="drive" checked`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "Ana Lind") || strings.Contains(body, "rue de la Paix") {
		t.Error("the stale change is shown over the profile as it stands")
	}
}

// Who doesn't manage billing sees why, and no form.
func TestBuyingForbiddenShowsNoForm(t *testing.T) {
	t.Parallel()
	api := &fakeBuyingAPI{readErr: &tafscloud.BuyingRefusal{Code: "forbidden"}}
	status, body, _ := serveBuying(api, settingsRequest(http.MethodGet, BuyingSettingsPath+"?lang=de", nil, true))
	de := words.BuyingIn("de")
	if status != http.StatusOK || !strings.Contains(body, shown(de.Refusal("forbidden"))) {
		t.Fatalf("status %d, no forbidden line", status)
	}
	if strings.Contains(body, "<form") {
		t.Error("a form for who can't change it")
	}
}

func TestBuyingReadShowsTheProfile(t *testing.T) {
	t.Parallel()
	api := &fakeBuyingAPI{
		buying: tafscloud.Buying{Version: 2, Profile: &tafscloud.BuyingProfile{
			Buyer:       tafscloud.BuyingBuyer{Name: "Ana Lind", Email: "orders@example.com"},
			DeliverTo:   []tafscloud.BuyingAddress{{Line1: "12 rue de la Paix", PostalCode: "75002", City: "Paris", Country: "FR"}},
			DocumentsTo: tafscloud.BuyingDocuments{Kind: "taf", Taf: "taf_gone"},
		}},
		places: tafscloud.BuyingPlaces{
			Tafs:        []tafscloud.Taf{{ID: "taf_books", Name: "Books"}},
			Connections: []tafscloud.BuyingConnection{{Grant: "g_drive1", Name: "Google Drive", Taf: "taf_books"}, {Grant: "g_qonto", Name: "Qonto"}},
		},
	}
	status, body, hdr := serveBuying(api, settingsRequest(http.MethodGet, BuyingSettingsPath+"?lang=ar&saved=1", nil, true))
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if api.bearer != "bearer-1" {
		t.Errorf("bearer %q", api.bearer)
	}
	ar := words.BuyingIn("ar")
	for _, want := range []string{`dir="rtl"`, shown(ar.Saved), shown(ar.Who), shown(ar.NeverAsked), `name="version" value="2"`, `value="Ana Lind"`,
		`<option value="taf_books">Books</option>`, `<option value="taf_gone" selected>`,
		`<select name="doc_drive"><option value=""></option><option value="g_drive1">Google Drive</option>`,
		`<option value="g_qonto">Qonto</option>`, shown(ar.InvoiceHelpCompany), shown(ar.InvoiceHelpPerson)} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// One kept address, then blank ones up to five, with one way to remove each kept one.
	if n := strings.Count(body, `name="d_line1"`); n != MaxDeliverTo {
		t.Errorf("%d address rows, want %d", n, MaxDeliverTo)
	}
	if n := strings.Count(body, `name="d_remove"`); n != 1 {
		t.Errorf("%d remove boxes, want 1", n)
	}
	if !strings.Contains(hdr.Get("Content-Security-Policy"), "default-src 'none'") || hdr.Get("Cache-Control") != "no-store" {
		t.Error("headers")
	}
}

func TestBuyingNoneYetIsAnEmptyForm(t *testing.T) {
	t.Parallel()
	_, body, _ := serveBuying(&fakeBuyingAPI{}, settingsRequest(http.MethodGet, BuyingSettingsPath, nil, true))
	for _, want := range []string{`name="version" value="0"`, `value="files" checked`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// Removing an address, blank rows and an empty invoice aren't sent.
func TestBuyingFormLeavesOutWhatIsntThere(t *testing.T) {
	t.Parallel()
	f := url.Values{"buyer_name": {"Ana Lind"}, "buyer_email": {"orders@example.com"}, "doc_kind": {"files"}, "doc_folder": {"left over"}, "d_remove": {"1"}}
	for i, line := range []string{"A", "B", "", "C"} {
		for _, k := range []string{"d_name", "d_line2", "d_region"} {
			f.Add(k, "")
		}
		f.Add("d_line1", line)
		f.Add("d_postal_code", map[bool]string{true: "", false: fmt.Sprint(i)}[line == ""])
		f.Add("d_city", map[bool]string{true: "", false: "Paris"}[line == ""])
		f.Add("d_country", map[bool]string{true: "", false: "FR"}[line == ""])
	}
	p := profileFromForm(f)
	var lines []string
	for _, a := range p.DeliverTo {
		lines = append(lines, a.Line1)
	}
	if !reflect.DeepEqual(lines, []string{"A", "C"}) {
		t.Errorf("addresses %v, want A and C", lines)
	}
	if p.Invoice != nil {
		t.Error("an empty invoice is sent")
	}
	if p.DocumentsTo != (tafscloud.BuyingDocuments{Kind: "files"}) {
		t.Errorf("documents %+v carry what files doesn't take", p.DocumentsTo)
	}
}

func TestBuyingSignedOutAndCrossSite(t *testing.T) {
	t.Parallel()
	status, _, hdr := serveBuying(&fakeBuyingAPI{}, settingsRequest(http.MethodGet, BuyingSettingsPath, nil, false))
	if status != http.StatusFound || !strings.HasPrefix(hdr.Get("Location"), "/sign-in?next=") {
		t.Errorf("signed out: %d to %q", status, hdr.Get("Location"))
	}
	r := settingsRequest(http.MethodPost, BuyingSettingsPath, url.Values{"buyer_name": {"x"}}, true)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	api := &fakeBuyingAPI{}
	if status, _, _ := serveBuying(api, r); status != http.StatusForbidden || api.got != nil {
		t.Errorf("cross-site: %d, sent %v", status, api.got != nil)
	}
	api = &fakeBuyingAPI{setErr: tafscloud.ErrSignedOut}
	form := url.Values{"buyer_name": {"Ana"}, "buyer_email": {"a@example.com"}, "doc_kind": {"files"}}
	if status, _, hdr := serveBuying(api, settingsRequest(http.MethodPost, BuyingSettingsPath, form, true)); status != http.StatusSeeOther || !strings.HasPrefix(hdr.Get("Location"), "/sign-in") {
		t.Errorf("signed out on save: %d", status)
	}
}

// Drive and accounting are chosen from the account's own connections, by
// grant, never typed: the same list under both, and neither can be picked
// with none. The invoice help says only what applies when tafs cloud says
// who's buying.
func TestBuyingPlacesAreChosenNotTyped(t *testing.T) {
	t.Parallel()
	company := true
	api := &fakeBuyingAPI{places: tafscloud.BuyingPlaces{
		Tafs:        []tafscloud.Taf{},
		Connections: []tafscloud.BuyingConnection{{Grant: "g_drive1", Name: "Google Drive", Taf: "taf_books"}},
		Company:     &company,
	}}
	_, body, _ := serveBuying(api, settingsRequest(http.MethodGet, BuyingSettingsPath, nil, true))
	en := words.BuyingIn("en")
	for _, kind := range []string{"drive", "accounting"} {
		if !strings.Contains(body, `value="`+kind+`">`) {
			t.Errorf("%s can't be chosen, with an app connected", kind)
		}
		if !strings.Contains(body, `<select name="doc_`+kind+`"><option value=""></option><option value="g_drive1">Google Drive</option>`) {
			t.Errorf("%s doesn't offer the connection", kind)
		}
	}
	// An empty list keeps its choice, with a line under it saying why
	// there's nothing to pick; Save is left to tafs cloud's documents_to.
	if !strings.Contains(body, `value="taf">`) || !strings.Contains(body, shown(en.DocumentsNoTaf)) {
		t.Error("with no taf, the choice or its line is missing")
	}
	if strings.Contains(body, shown(en.DocumentsNoConnection)) {
		t.Error("says there's no connected app, with one")
	}
	for _, not := range []string{`name="doc_connection"`, shown(en.InvoiceHelpPerson)} {
		if strings.Contains(body, not) {
			t.Errorf("shows %q", not)
		}
	}
	if !strings.Contains(body, shown(en.InvoiceHelpCompany)) {
		t.Error("a company's invoice help is missing")
	}
	// Each kind takes its own list's grant, never the other's.
	f := url.Values{"doc_kind": {"accounting"}, "doc_drive": {"g_drive1"}, "doc_accounting": {"g_qonto"}, "doc_folder": {"x"}}
	_, none, _ := serveBuying(&fakeBuyingAPI{places: tafscloud.BuyingPlaces{Tafs: []tafscloud.Taf{}, Connections: []tafscloud.BuyingConnection{}}},
		settingsRequest(http.MethodGet, BuyingSettingsPath, nil, true))
	for _, want := range []string{`value="drive">`, `value="accounting">`} {
		if !strings.Contains(none, want) {
			t.Errorf("with no connection: missing %q", want)
		}
	}
	if strings.Count(none, shown(en.DocumentsNoConnection)) != 2 || strings.Contains(none, `name="doc_drive"`) {
		t.Error("with no connection, each choice needs its line and no empty list")
	}
	// Lists tafs cloud couldn't read are never shown as empty ones.
	_, unread, _ := serveBuying(&fakeBuyingAPI{}, settingsRequest(http.MethodGet, BuyingSettingsPath, nil, true))
	if strings.Contains(unread, shown(en.DocumentsNoConnection)) || strings.Contains(unread, shown(en.DocumentsNoTaf)) ||
		strings.Count(unread, shown(en.Unavailable)) != 3 {
		t.Error("unread lists read as empty ones")
	}
	if d := profileFromForm(f).DocumentsTo; d != (tafscloud.BuyingDocuments{Kind: "accounting", Connection: "g_qonto"}) {
		t.Errorf("accounting sends %+v", d)
	}
	f.Set("doc_kind", "drive")
	if d := profileFromForm(f).DocumentsTo; d != (tafscloud.BuyingDocuments{Kind: "drive", Connection: "g_drive1", Folder: "x"}) {
		t.Errorf("drive sends %+v", d)
	}
}

// settingsRequest is a request to a settings page, with a form when given and
// a signed-in session when signedIn.
func settingsRequest(method, target string, form url.Values, signedIn bool) *http.Request {
	var r *http.Request
	if form != nil {
		r = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	if signedIn {
		r = r.WithContext(withSession(r.Context(), session.Session{Subject: "alice", Bearer: "bearer-1", ExpiresAt: time.Now().Add(time.Hour)}))
	}
	return r
}

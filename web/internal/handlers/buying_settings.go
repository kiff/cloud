package handlers

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/tafscloud"
	"github.com/kiff/cloud/web/internal/words"
)

// BuyingSettingsPath is Settings › Buying: what a taf's orders need besides
// the payment (who they're in the name of, where they're delivered, what
// invoices say, where the shop's documents go). Only who manages the
// account's billing reads or changes it: tafs cloud answers anyone else 403.
//
// The profile gives no taf anything. Each buying taf's Card is drafted from
// it, and only the person's signature on that Card lets a taf buy. tafs cloud
// checks every change whole (tafs' Buying page, vectors/buying-profile.json)
// and answers a refusal's code, which the page words; the page itself refuses
// only a character that doesn't show, the same set tafs cloud refuses, before
// anything is sent.
const BuyingSettingsPath = "/dashboard/buying"

// MaxDeliverTo is how many delivery addresses a profile holds.
const MaxDeliverTo = 5

// BuyingSettingsAPI is what the page needs from tafs cloud.
type BuyingSettingsAPI interface {
	Buying(ctx context.Context, bearer string) (tafscloud.Buying, error)
	SetBuying(ctx context.Context, bearer string, p tafscloud.BuyingProfile, version int) (tafscloud.Buying, error)
	BuyingPlaces(ctx context.Context, bearer string) (tafscloud.BuyingPlaces, error)
}

// BuyingSettingsHandler serves the page, behind RequireSession.
type BuyingSettingsHandler struct {
	tafs    BuyingSettingsAPI
	bearers BearerSource
	logger  *slog.Logger
}

// NewBuyingSettingsHandler wires the page.
func NewBuyingSettingsHandler(tafs BuyingSettingsAPI, bearers BearerSource, logger *slog.Logger) *BuyingSettingsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &BuyingSettingsHandler{tafs: tafs, bearers: bearers, logger: logger}
}

// Register mounts the page and its form.
func (h *BuyingSettingsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+BuyingSettingsPath, h.show)
	mux.HandleFunc("POST "+BuyingSettingsPath, h.set)
}

func (h *BuyingSettingsHandler) bearer(r *http.Request) (string, bool) {
	s, ok := SessionFrom(r.Context())
	if !ok {
		return "", false
	}
	if h.bearers != nil {
		b, err := h.bearers.BearerFor(r.Context(), s)
		return b, err == nil
	}
	return s.Bearer, s.Bearer != ""
}

func (h *BuyingSettingsHandler) signIn(w http.ResponseWriter, r *http.Request, status int) {
	http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(BuyingSettingsPath+"?lang="+settingsLang(r)), status)
}

func (h *BuyingSettingsHandler) show(w http.ResponseWriter, r *http.Request) {
	bearer, ok := h.bearer(r)
	if !ok {
		h.signIn(w, r, http.StatusFound)
		return
	}
	v := newBuyingView(settingsLang(r))
	got, err := h.tafs.Buying(r.Context(), bearer)
	var refused *tafscloud.BuyingRefusal
	switch {
	case errors.Is(err, tafscloud.ErrSignedOut):
		h.signIn(w, r, http.StatusFound)
		return
	case errors.As(err, &refused):
		v.refuse(refused.Code)
	case err != nil:
		h.logger.WarnContext(r.Context(), "buying settings: read failed", slog.String("err", err.Error()))
		v.Problem = v.W.Unavailable
	default:
		v.fill(got.Profile, got.Version)
		v.places(h.places(r, bearer))
		if r.URL.Query().Get("saved") == "1" {
			v.Saved = v.W.Saved
		}
	}
	h.render(w, r, v)
}

// set changes the profile from the form, drafted on the version it was read
// at. A refusal keeps what was typed, with the refusal's words at its field;
// a stale change shows the profile as it now stands instead.
func (h *BuyingSettingsHandler) set(w http.ResponseWriter, r *http.Request) {
	if !fromThisPage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	bearer, ok := h.bearer(r)
	if !ok {
		h.signIn(w, r, http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	lang := settingsLang(r)
	want := profileFromForm(r.PostForm)
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	v := newBuyingView(lang)
	if code := hiddenIn(want); code != "" {
		v.fill(&want, version)
		v.places(h.places(r, bearer))
		v.At, v.Problem = code, v.W.Refusal(words.BuyingHidden)
		h.render(w, r, v)
		return
	}
	_, err := h.tafs.SetBuying(r.Context(), bearer, want, version)
	var refused *tafscloud.BuyingRefusal
	switch {
	case err == nil:
		http.Redirect(w, r, BuyingSettingsPath+"?saved=1&lang="+url.QueryEscape(lang), http.StatusSeeOther)
		return
	case errors.Is(err, tafscloud.ErrSignedOut):
		h.signIn(w, r, http.StatusSeeOther)
		return
	case errors.As(err, &refused) && refused.Code == "stale":
		// Someone changed it meanwhile: show it as it stands, never what
		// this change would have overwritten.
		if refused.Current != nil {
			v.fill(refused.Current.Profile, refused.Current.Version)
		} else if got, rerr := h.tafs.Buying(r.Context(), bearer); rerr == nil {
			v.fill(got.Profile, got.Version)
		}
		v.Problem = v.W.Refusal("stale")
	case errors.As(err, &refused):
		v.refuse(refused.Code)
		if refused.Code != "forbidden" {
			v.fill(&want, version)
		}
	default:
		h.logger.WarnContext(r.Context(), "buying settings: change failed", slog.String("err", err.Error()))
		v.fill(&want, version)
		v.Problem = v.W.Unavailable
	}
	if v.Loaded {
		v.places(h.places(r, bearer))
	}
	h.render(w, r, v)
}

// places are what "which taf" and "connected app" offer, from tafs cloud's
// light read of where documents may go; none when they can't be read (tafs
// cloud still checks the one chosen).
func (h *BuyingSettingsHandler) places(r *http.Request, bearer string) tafscloud.BuyingPlaces {
	p, err := h.tafs.BuyingPlaces(r.Context(), bearer)
	if err != nil {
		h.logger.WarnContext(r.Context(), "buying settings: places read failed", slog.String("err", err.Error()))
		return tafscloud.BuyingPlaces{}
	}
	return p
}

// profileFromForm is the profile the form asks for, as typed: a delivery
// address left blank or ticked for removal is left out, the invoice is sent
// only when one of its fields is filled, and the documents' place carries
// only what its kind takes. Nothing is changed, so tafs cloud judges what
// was typed.
func profileFromForm(f url.Values) tafscloud.BuyingProfile {
	p := tafscloud.BuyingProfile{
		Buyer:     tafscloud.BuyingBuyer{Name: f.Get("buyer_name"), Email: f.Get("buyer_email"), Phone: f.Get("buyer_phone")},
		DeliverTo: []tafscloud.BuyingAddress{},
	}
	removed := map[string]bool{}
	for _, i := range f["d_remove"] {
		removed[i] = true
	}
	at := func(k string, i int) string {
		if vs := f[k]; i < len(vs) {
			return vs[i]
		}
		return ""
	}
	for i := range f["d_line1"] {
		a := tafscloud.BuyingAddress{
			Name: at("d_name", i), Line1: at("d_line1", i), Line2: at("d_line2", i), PostalCode: at("d_postal_code", i),
			City: at("d_city", i), Region: at("d_region", i), Country: at("d_country", i),
		}
		if removed[strconv.Itoa(i)] || a == (tafscloud.BuyingAddress{}) {
			continue
		}
		p.DeliverTo = append(p.DeliverTo, a)
	}
	inv := tafscloud.BuyingInvoice{
		Name: f.Get("i_name"), VATNumber: f.Get("i_vat_number"),
		Address: tafscloud.BuyingAddress{
			Name: f.Get("i_addr_name"), Line1: f.Get("i_line1"), Line2: f.Get("i_line2"), PostalCode: f.Get("i_postal_code"),
			City: f.Get("i_city"), Region: f.Get("i_region"), Country: f.Get("i_country"),
		},
	}
	if inv != (tafscloud.BuyingInvoice{}) {
		p.Invoice = &inv
	}
	switch kind := f.Get("doc_kind"); kind {
	case "drive":
		p.DocumentsTo = tafscloud.BuyingDocuments{Kind: kind, Connection: f.Get("doc_drive"), Folder: f.Get("doc_folder")}
	case "accounting":
		p.DocumentsTo = tafscloud.BuyingDocuments{Kind: kind, Connection: f.Get("doc_accounting")}
	case "taf":
		p.DocumentsTo = tafscloud.BuyingDocuments{Kind: kind, Taf: f.Get("doc_taf")}
	default:
		p.DocumentsTo = tafscloud.BuyingDocuments{Kind: kind}
	}
	return p
}

// hiddenRanges are the code points no field of a buying profile may hold:
// tafs cloud's HIDDEN, its vectors/buying-profile.json "hidden" (every
// control, format character and line or paragraph separator Unicode 15.1
// names, plus the Hangul fillers, U+034F, the variation selectors, the Khmer
// invisible vowels, the Mongolian variation selectors and the braille blank,
// which all draw as nothing). The joiners U+200C and U+200D aren't in it:
// names are written with them. The tests hold it to the vector.
var hiddenRanges = [][2]rune{
	{0x0000, 0x001F}, {0x007F, 0x009F}, {0x00AD, 0x00AD}, {0x034F, 0x034F}, {0x0600, 0x0605}, {0x061C, 0x061C},
	{0x06DD, 0x06DD}, {0x070F, 0x070F}, {0x0890, 0x0891}, {0x08E2, 0x08E2}, {0x115F, 0x1160}, {0x17B4, 0x17B5},
	{0x180B, 0x180F}, {0x200B, 0x200B}, {0x200E, 0x200F}, {0x2028, 0x202E}, {0x2060, 0x2064}, {0x2066, 0x206F},
	{0x2800, 0x2800}, {0x3164, 0x3164}, {0xFE00, 0xFE0F}, {0xFEFF, 0xFEFF}, {0xFFA0, 0xFFA0}, {0xFFF9, 0xFFFB},
	{0x110BD, 0x110BD}, {0x110CD, 0x110CD}, {0x13430, 0x1343F}, {0x1BCA0, 0x1BCA3}, {0x1D173, 0x1D17A}, {0xE0000, 0xE007F},
}

func hasHidden(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		for _, h := range hiddenRanges {
			if r >= h[0] && r <= h[1] {
				return true
			}
		}
		return false
	}) >= 0
}

// hiddenIn is the code tafs cloud would refuse p with for a character that
// doesn't show, checking the fields in tafs cloud's order, or "".
func hiddenIn(p tafscloud.BuyingProfile) string {
	anyHidden := func(fs ...string) bool {
		for _, f := range fs {
			if hasHidden(f) {
				return true
			}
		}
		return false
	}
	addr := func(a tafscloud.BuyingAddress) bool {
		return anyHidden(a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country)
	}
	switch {
	case hasHidden(p.Buyer.Name):
		return "buyer_name"
	case hasHidden(p.Buyer.Email):
		return "buyer_email"
	case hasHidden(p.Buyer.Phone):
		return "buyer_phone"
	}
	for _, a := range p.DeliverTo {
		if addr(a) {
			return "deliver_to"
		}
	}
	if i := p.Invoice; i != nil {
		if hasHidden(i.Name) || addr(i.Address) {
			return "invoice"
		}
		if hasHidden(i.VATNumber) {
			return "vat_number"
		}
	}
	if d := p.DocumentsTo; anyHidden(d.Kind, d.Connection, d.Folder, d.Taf) {
		return "documents_to"
	}
	return ""
}

// buyingSection is where a code's words show: by the fields it's about, or
// at the top.
func buyingSection(code string) string {
	switch code {
	case "buyer_name", "buyer_email", "buyer_phone":
		return "buyer"
	case "deliver_to":
		return "deliver"
	case "invoice", "invoice_needed", "vat_number":
		return "invoice"
	case "documents_to", "documents_files_only", "documents_taf":
		return "documents"
	}
	return ""
}

type buyingView struct {
	Lang, HTMLLang string
	RTL            bool
	W              words.Buying
	Saved, Problem string
	// At is the refused code; its section shows Problem.
	At        string
	Loaded    bool
	Forbidden bool
	Version   int
	Buyer     tafscloud.BuyingBuyer
	Addresses []buyingAddressRow
	Invoice   tafscloud.BuyingInvoice
	Documents tafscloud.BuyingDocuments
	Tafs      []tafscloud.Taf
	// Connections are what drive and accounting each offer, by grant.
	Connections []tafscloud.BuyingConnection
	// TafsRead and ConnectionsRead say each list was read, so an empty
	// list's line ("no taf yet", "no connected app yet") is said only when
	// it's true, and a list that couldn't be read says so instead.
	TafsRead, ConnectionsRead bool
	// Company is whether the account is a company's, when tafs cloud says.
	Company *bool
}

type buyingAddressRow struct {
	Index int
	tafscloud.BuyingAddress
	Kept bool
}

func newBuyingView(lang string) buyingView {
	return buyingView{Lang: lang, HTMLLang: components.LangTag(strings.ToLower(lang)), RTL: components.IsRightToLeft(strings.ToLower(lang)), W: words.BuyingIn(lang)}
}

// ProblemIn is Problem when the refusal is about section s ("" for the top).
func (v buyingView) ProblemIn(s string) string {
	if buyingSection(v.At) == s {
		return v.Problem
	}
	return ""
}

// refuse words a refusal by its code. forbidden shows no form.
func (v *buyingView) refuse(code string) {
	v.At, v.Problem = code, v.W.Refusal(code)
	if code == "forbidden" {
		v.Forbidden, v.Loaded = true, false
	}
}

// fill shows p (none yet: an empty form) drafted on version, with blank
// address rows up to MaxDeliverTo.
func (v *buyingView) fill(p *tafscloud.BuyingProfile, version int) {
	v.Loaded, v.Version, v.Addresses = true, version, nil
	if p == nil {
		p = &tafscloud.BuyingProfile{DocumentsTo: tafscloud.BuyingDocuments{Kind: "files"}}
	}
	v.Buyer, v.Documents = p.Buyer, p.DocumentsTo
	v.Invoice = tafscloud.BuyingInvoice{}
	if p.Invoice != nil {
		v.Invoice = *p.Invoice
	}
	for i, a := range p.DeliverTo {
		v.Addresses = append(v.Addresses, buyingAddressRow{Index: i, BuyingAddress: a, Kept: true})
	}
	for i := len(v.Addresses); i < MaxDeliverTo; i++ {
		v.Addresses = append(v.Addresses, buyingAddressRow{Index: i})
	}
}

// places are the choices for "which taf" and each kind's "connected app":
// what tafs cloud offers, and the one chosen even when it isn't among them
// (or they couldn't be read), so a save never drops it unseen; tafs cloud
// then says it isn't one.
func (v *buyingView) places(p tafscloud.BuyingPlaces) {
	v.Company = p.Company
	v.Tafs, v.Connections = p.Tafs, p.Connections
	v.TafsRead, v.ConnectionsRead = p.Tafs != nil, p.Connections != nil
	d := v.Documents
	switch {
	case d.Kind == "taf" && d.Taf != "" && !slices.ContainsFunc(v.Tafs, func(t tafscloud.Taf) bool { return t.ID == d.Taf }):
		v.Tafs = append(v.Tafs, tafscloud.Taf{ID: d.Taf, Name: d.Taf})
	case (d.Kind == "drive" || d.Kind == "accounting") && d.Connection != "" &&
		!slices.ContainsFunc(v.Connections, func(c tafscloud.BuyingConnection) bool { return c.Grant == d.Connection }):
		v.Connections = append(v.Connections, tafscloud.BuyingConnection{Grant: d.Connection, Name: d.Connection})
	}
}

// ShowsCompanyHelp and ShowsPersonHelp say which invoice help line applies:
// both while tafs cloud doesn't say which the account is.
func (v buyingView) ShowsCompanyHelp() bool { return v.Company == nil || *v.Company }
func (v buyingView) ShowsPersonHelp() bool  { return v.Company == nil || !*v.Company }

func (h *BuyingSettingsHandler) render(w http.ResponseWriter, r *http.Request, v buyingView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if err := buyingPage.Execute(w, v); err != nil {
		h.logger.ErrorContext(r.Context(), "buying settings: render", slog.String("err", err.Error()))
	}
}

var buyingPage = template.Must(template.New("buying").Parse(`<!doctype html>
<html lang="{{.HTMLLang}}"{{if .RTL}} dir="rtl"{{end}}>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="robots" content="noindex">
  <title>{{.W.Title}}</title>
  <style>
    :root { color-scheme: light dark; --ink: #1b1b1f; --soft: #5b5b66; --bg: #ffffff; --line: #e4e4ea; --amber: #c77d00; --bad: #b42318; }
    @media (prefers-color-scheme: dark) { :root { --ink: #ececf1; --soft: #a0a0ab; --bg: #111114; --line: #2a2a31; --amber: #f0a43a; --bad: #f97066; } }
    body { margin: 0; font: 16px/1.45 system-ui, -apple-system, sans-serif; color: var(--ink); background: var(--bg); }
    main { max-width: 560px; margin: 0 auto; padding: 24px 16px 40px; }
    h1 { font-size: 24px; margin: 0 0 8px; }
    .intro, .help, small { color: var(--soft); }
    .intro { margin: 0 0 12px; }
    fieldset { border: 1px solid var(--line); border-radius: 12px; padding: 16px; margin: 0 0 16px; min-width: 0; }
    fieldset fieldset { margin: 0 0 12px; }
    legend { font-weight: 600; padding: 0 4px; }
    fieldset p { margin: 0 0 12px; }
    label { display: block; margin: 0 0 12px; }
    label small { display: block; }
    input[type=text], input[type=email], input[type=tel], select { display: block; box-sizing: border-box; width: 100%; font: inherit; padding: 8px 10px; margin-top: 4px; border: 1px solid var(--line); border-radius: 8px; background: var(--bg); color: var(--ink); }
    .choice { margin: 0 0 8px; }
    .go { padding: 12px 16px; border-radius: 10px; font: inherit; font-weight: 600; background: var(--amber); color: #fff; border: 0; }
    .note { margin: 0 0 16px; }
    .bad { color: var(--bad); }
  </style>
</head>
<body>
<main>
  <h1>{{.W.Title}}</h1>
  <p class="intro">{{.W.Intro}}</p>
  <p class="help">{{.W.Who}}</p>
  {{if .Saved}}<p class="note" role="status">{{.Saved}}</p>{{end}}
  {{with .ProblemIn ""}}<p class="note bad" role="alert" data-code="{{$.At}}">{{.}}</p>{{end}}
  {{if .Loaded}}
  <form method="post">
    <input type="hidden" name="lang" value="{{.Lang}}">
    <input type="hidden" name="version" value="{{.Version}}">
    <fieldset id="buyer">
      <legend>{{.W.BuyerTitle}}</legend>
      {{with .ProblemIn "buyer"}}<p class="bad" role="alert" data-code="{{$.At}}">{{.}}</p>{{end}}
      <label>{{.W.BuyerName}}<input type="text" name="buyer_name" value="{{.Buyer.Name}}" autocomplete="name" required></label>
      <label>{{.W.BuyerEmail}}<small>{{.W.BuyerEmailHelp}}</small><input type="email" name="buyer_email" value="{{.Buyer.Email}}" autocomplete="email" required></label>
      <label>{{.W.BuyerPhone}}<small>{{.W.BuyerPhoneHelp}}</small><input type="tel" name="buyer_phone" value="{{.Buyer.Phone}}" autocomplete="tel" placeholder="+33612345678"></label>
    </fieldset>
    <fieldset id="deliver">
      <legend>{{.W.DeliverTitle}}</legend>
      <p class="help">{{.W.DeliverHelp}}</p>
      {{with .ProblemIn "deliver"}}<p class="bad" role="alert" data-code="{{$.At}}">{{.}}</p>{{end}}
      {{range .Addresses}}
      <fieldset>
        {{if not .Kept}}<legend>{{$.W.AddAddress}}</legend>{{end}}
        <label>{{$.W.AddressName}}<input type="text" name="d_name" value="{{.Name}}"></label>
        <label>{{$.W.AddressLine1}}<input type="text" name="d_line1" value="{{.Line1}}" autocomplete="address-line1"></label>
        <label>{{$.W.AddressLine2}}<input type="text" name="d_line2" value="{{.Line2}}" autocomplete="address-line2"></label>
        <label>{{$.W.AddressPostalCode}}<input type="text" name="d_postal_code" value="{{.PostalCode}}" autocomplete="postal-code"></label>
        <label>{{$.W.AddressCity}}<input type="text" name="d_city" value="{{.City}}" autocomplete="address-level2"></label>
        <label>{{$.W.AddressRegion}}<input type="text" name="d_region" value="{{.Region}}" autocomplete="address-level1"></label>
        <label>{{$.W.AddressCountry}}<input type="text" name="d_country" value="{{.Country}}" maxlength="2" autocomplete="country" placeholder="FR"></label>
        {{if .Kept}}<label class="choice"><input type="checkbox" name="d_remove" value="{{.Index}}"> {{$.W.RemoveAddress}}</label>{{end}}
      </fieldset>
      {{end}}
    </fieldset>
    <fieldset id="invoice">
      <legend>{{.W.InvoiceTitle}}</legend>
      {{if .ShowsCompanyHelp}}<p class="help">{{.W.InvoiceHelpCompany}}</p>{{end}}
      {{if .ShowsPersonHelp}}<p class="help">{{.W.InvoiceHelpPerson}}</p>{{end}}
      {{with .ProblemIn "invoice"}}<p class="bad" role="alert" data-code="{{$.At}}">{{.}}</p>{{end}}
      <label>{{.W.InvoiceName}}<input type="text" name="i_name" value="{{.Invoice.Name}}" autocomplete="organization"></label>
      <fieldset>
        <legend>{{.W.InvoiceAddress}}</legend>
        <label>{{.W.AddressName}}<input type="text" name="i_addr_name" value="{{.Invoice.Address.Name}}"></label>
        <label>{{.W.AddressLine1}}<input type="text" name="i_line1" value="{{.Invoice.Address.Line1}}"></label>
        <label>{{.W.AddressLine2}}<input type="text" name="i_line2" value="{{.Invoice.Address.Line2}}"></label>
        <label>{{.W.AddressPostalCode}}<input type="text" name="i_postal_code" value="{{.Invoice.Address.PostalCode}}"></label>
        <label>{{.W.AddressCity}}<input type="text" name="i_city" value="{{.Invoice.Address.City}}"></label>
        <label>{{.W.AddressRegion}}<input type="text" name="i_region" value="{{.Invoice.Address.Region}}"></label>
        <label>{{.W.AddressCountry}}<input type="text" name="i_country" value="{{.Invoice.Address.Country}}" maxlength="2" placeholder="FR"></label>
      </fieldset>
      <label>{{.W.InvoiceVAT}}<input type="text" name="i_vat_number" value="{{.Invoice.VATNumber}}" placeholder="FR12345678901"></label>
    </fieldset>
    <fieldset id="documents">
      <legend>{{.W.DocumentsTitle}}</legend>
      <p class="help">{{.W.DocumentsHelp}}</p>
      {{with .ProblemIn "documents"}}<p class="bad" role="alert" data-code="{{$.At}}">{{.}}</p>{{end}}
      <label class="choice"><input type="radio" name="doc_kind" value="files"{{if eq .Documents.Kind "files"}} checked{{end}}> {{.W.DocumentsFiles}}</label>
      <label class="choice"><input type="radio" name="doc_kind" value="drive"{{if eq .Documents.Kind "drive"}} checked{{end}}> {{.W.DocumentsDrive}}</label>
      {{if .Connections}}<fieldset>
        <label>{{.W.DocumentsConnection}}<select name="doc_drive"><option value=""></option>{{range .Connections}}<option value="{{.Grant}}"{{if and (eq $.Documents.Kind "drive") (eq .Grant $.Documents.Connection)}} selected{{end}}>{{.Name}}</option>{{end}}</select></label>
        <label>{{.W.DocumentsFolder}}<input type="text" name="doc_folder" value="{{.Documents.Folder}}"></label>
      </fieldset>{{else if .ConnectionsRead}}<p class="help">{{.W.DocumentsNoConnection}}</p>{{else}}<p class="help">{{.W.Unavailable}}</p>{{end}}
      <label class="choice"><input type="radio" name="doc_kind" value="accounting"{{if eq .Documents.Kind "accounting"}} checked{{end}}> {{.W.DocumentsAccounting}}</label>
      {{if .Connections}}<fieldset>
        <label>{{.W.DocumentsConnection}}<select name="doc_accounting"><option value=""></option>{{range .Connections}}<option value="{{.Grant}}"{{if and (eq $.Documents.Kind "accounting") (eq .Grant $.Documents.Connection)}} selected{{end}}>{{.Name}}</option>{{end}}</select></label>
      </fieldset>{{else if .ConnectionsRead}}<p class="help">{{.W.DocumentsNoConnection}}</p>{{else}}<p class="help">{{.W.Unavailable}}</p>{{end}}
      <label class="choice"><input type="radio" name="doc_kind" value="taf"{{if eq .Documents.Kind "taf"}} checked{{end}}> {{.W.DocumentsTaf}}</label>
      {{if .Tafs}}<label>{{.W.DocumentsWhichTaf}}<select name="doc_taf"><option value=""></option>{{range .Tafs}}<option value="{{.ID}}"{{if eq .ID $.Documents.Taf}} selected{{end}}>{{.Name}}</option>{{end}}</select></label>{{else if .TafsRead}}<p class="help">{{.W.DocumentsNoTaf}}</p>{{else}}<p class="help">{{.W.Unavailable}}</p>{{end}}
    </fieldset>
    <p class="help">{{.W.NeverAsked}}</p>
    <button class="go" type="submit">{{.W.Save}}</button>
  </form>
  {{end}}
</main>
</body>
</html>
`))

// settingsLang is a settings page's language: ?lang= when it names one of the
// 43 the tafs apps speak (the apps open the page with theirs), the form's own
// lang on a POST, else the browser's, else English.
func settingsLang(r *http.Request) string {
	if l := words.UpgradeTag(r.URL.Query().Get("lang")); l != "" {
		return l
	}
	if r.Method == http.MethodPost {
		if l := words.UpgradeTag(r.PostFormValue("lang")); l != "" {
			return l
		}
	}
	return words.UpgradeFromHeader(r.Header.Get("Accept-Language"))
}

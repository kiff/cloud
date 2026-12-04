package handlers

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/tafscloud"
	"github.com/kiff/cloud/web/internal/words"
)

// CoachSettingsPath is the person's Coach settings: how their chats with
// Coach start (the mode, the hands, how long), the stamps no mode removes,
// and where each taf's step log is. It's the one place these change; the apps
// show them read-only, with a link here.
//
// Settings give Coach nothing. Each chat's grant is still given by the person
// in the app, signed with the approval key, and only a grant lets Coach act.
// So the session alone changes them here, and tafs cloud refuses a setting
// that says more than a grant could (a member's Admin).
const CoachSettingsPath = "/dashboard/coach"

// CoachSettingsAPI is what the page needs from tafs cloud.
type CoachSettingsAPI interface {
	CoachSettings(ctx context.Context, bearer string) (tafscloud.CoachSettingsView, error)
	SetCoachSettings(ctx context.Context, bearer string, s tafscloud.CoachSettings) (tafscloud.CoachSettingsView, error)
}

// CoachSettingsHandler serves the page, behind RequireSession.
type CoachSettingsHandler struct {
	tafs    CoachSettingsAPI
	bearers BearerSource
	logger  *slog.Logger
}

// NewCoachSettingsHandler wires the page.
func NewCoachSettingsHandler(tafs CoachSettingsAPI, bearers BearerSource, logger *slog.Logger) *CoachSettingsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CoachSettingsHandler{tafs: tafs, bearers: bearers, logger: logger}
}

// Register mounts the page and its form.
func (h *CoachSettingsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+CoachSettingsPath, h.show)
	mux.HandleFunc("POST "+CoachSettingsPath, h.set)
}

func (h *CoachSettingsHandler) bearer(r *http.Request) (string, bool) {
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

func (h *CoachSettingsHandler) signIn(w http.ResponseWriter, r *http.Request, status int) {
	http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(CoachSettingsPath+"?lang="+coachLang(r)), status)
}

// coachLang is the page's language: ?lang= when it names one of the 43 the
// tafs apps speak (the apps open the page with theirs), the form's own
// lang on a POST, else the browser's, else English.
func coachLang(r *http.Request) string {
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

func (h *CoachSettingsHandler) show(w http.ResponseWriter, r *http.Request) {
	bearer, ok := h.bearer(r)
	if !ok {
		h.signIn(w, r, http.StatusFound)
		return
	}
	v := newCoachView(coachLang(r))
	got, err := h.tafs.CoachSettings(r.Context(), bearer)
	switch {
	case errors.Is(err, tafscloud.ErrSignedOut):
		h.signIn(w, r, http.StatusFound)
		return
	case err != nil:
		h.logger.WarnContext(r.Context(), "coach settings: read failed", slog.String("err", err.Error()))
		v.Problem = v.W.Unavailable
	default:
		v.fill(got)
	}
	if r.URL.Query().Get("saved") == "1" && v.Problem == "" {
		v.Saved = v.W.Saved
	}
	h.render(w, r, v)
}

// set changes the settings from the form: one mode, the hands ticked, the
// minutes. tafs cloud checks them whole, as it checks a grant's request.
func (h *CoachSettingsHandler) set(w http.ResponseWriter, r *http.Request) {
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
	minutes, _ := strconv.Atoi(r.PostFormValue("minutes"))
	want := tafscloud.CoachSettings{Mode: r.PostFormValue("mode"), Hands: r.PostForm["hands"], Minutes: minutes}
	if want.Hands == nil {
		want.Hands = []string{}
	}
	lang := coachLang(r)
	_, err := h.tafs.SetCoachSettings(r.Context(), bearer, want)
	switch {
	case err == nil:
		http.Redirect(w, r, CoachSettingsPath+"?saved=1&lang="+url.QueryEscape(lang), http.StatusSeeOther)
		return
	case errors.Is(err, tafscloud.ErrSignedOut):
		h.signIn(w, r, http.StatusSeeOther)
		return
	}
	v := newCoachView(lang)
	v.Problem = v.W.Unavailable
	if errors.Is(err, tafscloud.ErrRefused) {
		v.Problem = v.W.Refused
	} else {
		h.logger.WarnContext(r.Context(), "coach settings: change failed", slog.String("err", err.Error()))
	}
	// Show what's kept, never what was refused.
	if got, rerr := h.tafs.CoachSettings(r.Context(), bearer); rerr == nil {
		v.fill(got)
	}
	h.render(w, r, v)
}

type coachView struct {
	Lang, HTMLLang string
	RTL            bool
	W              words.Coach
	Saved, Problem string
	Loaded         bool
	Minutes, Max   int
	Modes          []coachModeRow
	Hands          []coachHandRow
	Stamps         []string
}

func newCoachView(lang string) coachView {
	return coachView{Lang: lang, HTMLLang: components.LangTag(strings.ToLower(lang)), RTL: components.IsRightToLeft(strings.ToLower(lang)), W: words.CoachIn(lang)}
}

type coachModeRow struct {
	ID, Name, Help    string
	MaxMinutes        int
	Allowed, Selected bool
}

type coachHandRow struct {
	ID, Name, Help string
	Tools, On      bool
}

// coachStamps maps tafs cloud's stamp ids to the words' Stamps, in
// the grant's order (tafs' Coach grant, its Settings).
var coachStamps = map[string]int{
	"money_and_cards":   0,
	"first_send":        1,
	"deletes":           2,
	"sign_ins_and_keys": 3,
	"store":             4,
	"legal_and_owner":   5,
	"install":           6,
}

func (v *coachView) mode(id string) (name, help string, ok bool) {
	switch id {
	case "ask":
		return v.W.ModeAsk, v.W.ModeAskBody, true
	case "go":
		return v.W.ModeGo, v.W.ModeGoBody, true
	case "admin":
		return v.W.ModeAdmin, v.W.ModeAdminBody, true
	}
	return "", "", false
}

func (v *coachView) hand(id string) (name, help string, ok bool) {
	switch id {
	case "app":
		return v.W.HandApp, v.W.HandAppBody, true
	case "web":
		return v.W.HandWeb, v.W.HandWebBody, true
	case "device":
		return v.W.HandOther, v.W.HandOtherBody, true
	case "connections":
		return v.W.HandConnections, v.W.HandConnectionsBody, true
	}
	return "", "", false
}

// fill words tafs cloud's ids. An id the page has no words for is left out,
// never shown raw.
func (v *coachView) fill(got tafscloud.CoachSettingsView) {
	v.Loaded = true
	v.Minutes = got.Settings.Minutes
	for _, m := range got.Modes {
		name, help, ok := v.mode(m.ID)
		if !ok {
			continue
		}
		if m.Allowed && m.MaxMinutes > v.Max {
			v.Max = m.MaxMinutes
		}
		v.Modes = append(v.Modes, coachModeRow{ID: m.ID, Name: name, Help: help, MaxMinutes: m.MaxMinutes, Allowed: m.Allowed, Selected: m.ID == got.Settings.Mode})
	}
	on := map[string]bool{}
	for _, h := range got.Settings.Hands {
		on[h] = true
	}
	for _, hd := range got.Hands {
		name, help, ok := v.hand(hd.ID)
		if !ok {
			continue
		}
		// A hand with no tools yet says so (HandOtherBody is "Not
		// available yet."), and can't be ticked.
		if !hd.Tools {
			help = v.W.HandOtherBody
		}
		v.Hands = append(v.Hands, coachHandRow{ID: hd.ID, Name: name, Help: help, Tools: hd.Tools, On: on[hd.ID] && hd.Tools})
	}
	for _, s := range got.Stamps {
		if i, ok := coachStamps[s]; ok {
			v.Stamps = append(v.Stamps, v.W.Stamps[i])
		}
	}
}

func (h *CoachSettingsHandler) render(w http.ResponseWriter, r *http.Request, v coachView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if err := coachPage.Execute(w, v); err != nil {
		h.logger.ErrorContext(r.Context(), "coach settings: render", slog.String("err", err.Error()))
	}
}

var coachPage = template.Must(template.New("coach").Parse(`<!doctype html>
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
    h2 { font-size: 17px; margin: 0 0 10px; }
    .intro, .help, small { color: var(--soft); }
    .intro { margin: 0 0 20px; }
    fieldset, .row { border: 1px solid var(--line); border-radius: 12px; padding: 16px; margin: 0 0 16px; }
    legend { font-weight: 600; padding: 0 4px; }
    fieldset p { margin: 0 0 12px; }
    label { display: block; margin: 0 0 12px; }
    label:last-child { margin-bottom: 0; }
    label small { display: block; margin-inline-start: 26px; }
    input[type=number] { width: 6em; font: inherit; padding: 6px 8px; }
    .go { padding: 12px 16px; border-radius: 10px; font: inherit; font-weight: 600; background: var(--amber); color: #fff; border: 0; }
    .note { margin: 0 0 16px; }
    .bad { color: var(--bad); }
    ul { margin: 0; padding-inline-start: 20px; }
    li { margin: 0 0 6px; }
  </style>
</head>
<body>
<main>
  <h1>{{.W.Title}}</h1>
  <p class="intro">{{.W.Intro}}</p>
  {{if .Saved}}<p class="note" role="status">{{.Saved}}</p>{{end}}
  {{if .Problem}}<p class="note bad" role="alert">{{.Problem}}</p>{{end}}
  {{if .Loaded}}
  <form method="post">
    <input type="hidden" name="lang" value="{{.Lang}}">
    <fieldset>
      <legend>{{.W.ModeTitle}}</legend>
      <p class="help">{{.W.ModeLead}}</p>
      {{range .Modes}}
      <label><input type="radio" name="mode" value="{{.ID}}"{{if .Selected}} checked{{end}}{{if not .Allowed}} disabled{{end}}> {{.Name}}
        <small>{{.Help}}</small></label>
      {{end}}
      <p class="help">{{.W.ModeNote}}</p>
    </fieldset>
    <fieldset>
      <legend>{{.W.HandsTitle}}</legend>
      <p class="help">{{.W.HandsLead}}</p>
      {{range .Hands}}
      <label><input type="checkbox" name="hands" value="{{.ID}}"{{if .On}} checked{{end}}{{if not .Tools}} disabled{{end}}> {{.Name}}
        <small>{{.Help}}</small></label>
      {{end}}
    </fieldset>
    <fieldset>
      <legend>{{.W.MinutesTitle}}</legend>
      <label><input type="number" name="minutes" min="1"{{if .Max}} max="{{.Max}}"{{end}} value="{{.Minutes}}" required> <small>{{.W.MinutesLead}}</small></label>
    </fieldset>
    <button class="go" type="submit">{{.W.Save}}</button>
  </form>
  {{end}}
  <section class="row" style="margin-top:16px">
    <h2>{{.W.StampsTitle}}</h2>
    <p class="help">{{.W.StampsLead}}</p>
    {{if .Stamps}}<ul>{{range .Stamps}}<li>{{.}} <small>· {{$.W.AlwaysOn}}</small></li>{{end}}</ul>{{end}}
  </section>
  <section class="row">
    <h2>{{.W.StepLogTitle}}</h2>
    <p class="help">{{.W.StepLogBody}}</p>
    <p class="help">{{.W.AccountLog}}</p>
  </section>
</main>
</body>
</html>
`))

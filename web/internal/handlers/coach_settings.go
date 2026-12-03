package handlers

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/kiff/cloud/web/internal/tafscloud"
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
	http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(CoachSettingsPath), status)
}

func (h *CoachSettingsHandler) show(w http.ResponseWriter, r *http.Request) {
	bearer, ok := h.bearer(r)
	if !ok {
		h.signIn(w, r, http.StatusFound)
		return
	}
	v := coachView{W: coachEN}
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
	_, err := h.tafs.SetCoachSettings(r.Context(), bearer, want)
	switch {
	case err == nil:
		http.Redirect(w, r, CoachSettingsPath+"?saved=1", http.StatusSeeOther)
		return
	case errors.Is(err, tafscloud.ErrSignedOut):
		h.signIn(w, r, http.StatusSeeOther)
		return
	}
	v := coachView{W: coachEN, Problem: coachEN.Unavailable}
	if errors.Is(err, tafscloud.ErrRefused) {
		v.Problem = coachEN.Refused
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
	W              coachWords
	Saved, Problem string
	Loaded         bool
	Minutes        int
	Modes          []coachModeRow
	Hands          []coachHandRow
	Stamps         []string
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

// fill words tafs cloud's ids. An id the page has no words for is left out,
// never shown raw.
func (v *coachView) fill(got tafscloud.CoachSettingsView) {
	v.Loaded = true
	v.Minutes = got.Settings.Minutes
	for _, m := range got.Modes {
		w, ok := v.W.Modes[m.ID]
		if !ok {
			continue
		}
		v.Modes = append(v.Modes, coachModeRow{ID: m.ID, Name: w[0], Help: w[1], MaxMinutes: m.MaxMinutes, Allowed: m.Allowed, Selected: m.ID == got.Settings.Mode})
	}
	on := map[string]bool{}
	for _, h := range got.Settings.Hands {
		on[h] = true
	}
	for _, hd := range got.Hands {
		w, ok := v.W.Hands[hd.ID]
		if !ok {
			continue
		}
		v.Hands = append(v.Hands, coachHandRow{ID: hd.ID, Name: w[0], Help: w[1], Tools: hd.Tools, On: on[hd.ID]})
	}
	for _, s := range got.Stamps {
		if w, ok := v.W.Stamps[s]; ok {
			v.Stamps = append(v.Stamps, w)
		}
	}
}

// coachWords are the page's words. English until the translations land; each
// map is keyed by tafs cloud's ids, as [name, help].
type coachWords struct {
	Title, Intro, ModeH, HandsH, MinutesH, MinutesHelp, Save, NoTools, NotYours string
	StampsH, StampsHelp, StepsH, StepsHelp, Saved, Unavailable, Refused       string
	Modes, Hands                                                               map[string][2]string
	Stamps                                                                     map[string]string
}

var coachEN = coachWords{
	Title:       "Coach",
	Intro:       "How a chat with Coach starts. In each chat you still choose, and confirm with your fingerprint in the app: these are only where that starts.",
	ModeH:       "How Coach works",
	HandsH:      "What Coach may use",
	MinutesH:    "For how long",
	MinutesHelp: "Minutes, up to each way's longest. Stop in the app ends it at once.",
	Save:        "Save",
	NoTools:     "Not yet",
	NotYours:    "For the account's owner or an admin",
	StampsH:     "Always asks you first",
	StampsHelp:  "These wait for your signed answer whatever you choose here. They can't be switched off.",
	StepsH:      "What Coach did",
	StepsHelp:   "Each taf's steps are on the taf in the app: every call Coach made, when, and how it went. Never what it sent.",
	Saved:       "Saved.",
	Unavailable: "Your Coach settings can't be read just now. Try again in a moment.",
	Refused:     "That wasn't saved: pick one way, at least one thing Coach may use, and minutes within that way's longest.",
	Modes: map[string][2]string{
		"ask":   {"Ask each step", "Coach reads and proposes. You do each step, or approve each one."},
		"go":    {"Go, stamp the big ones", "Coach works through one job's tafs, and stops at each stamp below."},
		"admin": {"Admin", "Account-wide: every taf's settings, labels, missions, the business text, pausing and resuming. It removes no stamp."},
	},
	Hands: map[string][2]string{
		"app":         {"The tafs app", "Setting tafs up, and the app itself, step by step."},
		"web":         {"Websites", "Your Chrome, or KIFF's browser, on the sites you allowed."},
		"device":      {"Other apps on this device", "Other apps, where your device allows it."},
		"connections": {"Connections", "Apps you connected, and doors to your own software."},
	},
	Stamps: map[string]string{
		"money_and_cards":   "Money and Cards: a Card, its limits, any payment or purchase",
		"first_send":        "The first send to other people, and the first to each new recipient",
		"deletes":           "Deleting a taf, a version, a connection or data",
		"sign_ins_and_keys": "A new sign-in, a password or a code, and keys",
		"store":             "App store purchases",
		"legal_and_owner":   "Terms, consent, who signs, and the account's owner",
		"install":           "Installing a version that adds a tool, a limit, a place, a connection or a recipient",
	},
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
<html lang="en">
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
    .intro, .help { color: var(--soft); }
    .intro { margin: 0 0 20px; }
    fieldset, .row { border: 1px solid var(--line); border-radius: 12px; padding: 16px; margin: 0 0 16px; }
    legend { font-weight: 600; padding: 0 4px; }
    label { display: block; margin: 0 0 12px; }
    label:last-child { margin-bottom: 0; }
    label small { display: block; color: var(--soft); margin-left: 26px; }
    input[type=number] { width: 6em; font: inherit; padding: 6px 8px; }
    .go { padding: 12px 16px; border-radius: 10px; font: inherit; font-weight: 600; background: var(--amber); color: #fff; border: 0; }
    .note { margin: 0 0 16px; }
    .bad { color: var(--bad); }
    ul { margin: 0; padding-left: 20px; }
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
    <fieldset>
      <legend>{{.W.ModeH}}</legend>
      {{range .Modes}}
      <label><input type="radio" name="mode" value="{{.ID}}"{{if .Selected}} checked{{end}}{{if not .Allowed}} disabled{{end}}> {{.Name}}
        <small>{{.Help}}{{if not .Allowed}} {{$.W.NotYours}}.{{end}}</small></label>
      {{end}}
    </fieldset>
    <fieldset>
      <legend>{{.W.HandsH}}</legend>
      {{range .Hands}}
      <label><input type="checkbox" name="hands" value="{{.ID}}"{{if .On}} checked{{end}}{{if not .Tools}} disabled{{end}}> {{.Name}}
        <small>{{.Help}}{{if not .Tools}} {{$.W.NoTools}}.{{end}}</small></label>
      {{end}}
    </fieldset>
    <fieldset>
      <legend>{{.W.MinutesH}}</legend>
      <label><input type="number" name="minutes" min="1" value="{{.Minutes}}" required> <small>{{.W.MinutesHelp}}</small></label>
    </fieldset>
    <button class="go" type="submit">{{.W.Save}}</button>
  </form>
  {{end}}
  <section class="row" style="margin-top:16px">
    <h2>{{.W.StampsH}}</h2>
    <p class="help">{{.W.StampsHelp}}</p>
    {{if .Stamps}}<ul>{{range .Stamps}}<li>{{.}}</li>{{end}}</ul>{{end}}
  </section>
  <section class="row">
    <h2>{{.W.StepsH}}</h2>
    <p class="help">{{.W.StepsHelp}}</p>
  </section>
</main>
</body>
</html>
`))

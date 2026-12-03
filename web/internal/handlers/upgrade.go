package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/pages"
	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/words"
)

// The web's point of sale, app.kiff.dev/upgrade (pages.Upgrade): the plans
// and packs KIFF's offering lists for the signed-in person's account, each
// Buy a POST of the offering id that opens KIFF's checkout and sends the
// browser to Stripe's page. Stripe sends it back to /upgrade?paid=plan or
// ?paid=pack, or to /upgrade when the person cancels: fixed addresses the
// API sets, never one from the request.
//
// Only someone who manages the account's billing (billing.manage) is offered
// Buy; the API refuses anyone else's checkout regardless. A Buy is a POST,
// so the server's same-origin check (SameOriginOnly) refuses one sent from
// another site.
const (
	// upgradeCookie remembers, for an hour, what this browser went to pay
	// for and the page's language and app, so the page Stripe sends it
	// back to knows which item to look for in KIFF's state, in the same
	// language. Sealed, and never proof of a payment: the page says only
	// what KIFF shows, and nothing is bought or granted from it.
	upgradeCookie    = "kiff_upgrade"
	upgradeCookieTTL = time.Hour
	upgradeSeal      = "upgrade-checkout"
)

// UpgradeRoutes are the outer mux's patterns for /upgrade. A GET of the
// Buy address (a Buy posted while signed out comes back to it after
// signing in) goes back to the page; it never buys.
var UpgradeRoutes = []string{"GET " + pages.UpgradePath, "POST " + pages.UpgradeBuyPath, "GET " + pages.UpgradeBuyPath}

// UpgradeHandler serves /upgrade.
type UpgradeHandler struct {
	api      *apiclient.Client
	sessions *session.Manager
	bearers  BearerSource
	logger   *slog.Logger
	// TalkURL is Company's way to a person: the booking link when one is
	// configured, else pages.CompanyMail.
	TalkURL string
}

// NewUpgradeHandler wires /upgrade to the API through the person's session.
func NewUpgradeHandler(api *apiclient.Client, sessions *session.Manager, bearers BearerSource, logger *slog.Logger) *UpgradeHandler {
	if logger == nil {
		logger = slog.Default()
	}
	if bearers == nil {
		bearers = StaticBearerSource()
	}
	return &UpgradeHandler{api: api, sessions: sessions, bearers: bearers, logger: logger, TalkURL: pages.CompanyMail}
}

// Register mounts the page and its Buy on a mux behind RequireSession.
func (h *UpgradeHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+pages.UpgradePath, h.page)
	mux.HandleFunc("POST "+pages.UpgradeBuyPath, h.buy)
	mux.HandleFunc("GET "+pages.UpgradeBuyPath, func(w http.ResponseWriter, r *http.Request) {
		// The page, with the language and app the Buy's address kept
		// (UpgradeQuery has already cleaned them).
		upgradeHeaders(w)
		p := pages.ParseUpgradeParams(r.URL.Query())
		http.Redirect(w, r, pages.UpgradeParams{Lang: p.Lang, From: p.From}.URL(), http.StatusSeeOther)
	})
}

// UpgradeQuery keeps only /upgrade's own parameters, each to its allowed
// values (pages.ParseUpgradeParams), before anything else reads the
// request: the sign-in a signed-out visit is sent to comes back with those
// and nothing else.
func UpgradeQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = pages.ParseUpgradeParams(r.URL.Query()).Encode()
		r2.RequestURI = r2.URL.RequestURI()
		next.ServeHTTP(w, r2)
	})
}

// upgradeHeaders: the page is one person's, never cached or framed, and
// sends no Referer to the pages it links (Stripe's among them).
func upgradeHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self' https://"+stripeCheckoutHost)
}

func (h *UpgradeHandler) bearer(ctx context.Context, s session.Session) (string, error) {
	if tok, ok := ctx.Value(requestBearerKey{}).(string); ok && tok != "" {
		return tok, nil
	}
	return h.bearers.BearerFor(ctx, s)
}

// signIn clears a session the API no longer takes and signs in again,
// coming back to target.
func (h *UpgradeHandler) signIn(w http.ResponseWriter, r *http.Request, target string) {
	h.sessions.Clear(w)
	http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(target), http.StatusFound)
}

func (h *UpgradeHandler) page(w http.ResponseWriter, r *http.Request) {
	upgradeHeaders(w)
	s, ok := SessionFrom(r.Context())
	if !ok {
		http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	p := pages.ParseUpgradeParams(r.URL.Query())
	// Back from Stripe: the language and app this browser left with,
	// unless the address says otherwise.
	mark, marked := h.readMark(r)
	if p.Paid != "" && marked {
		if p.Lang == "" {
			p.Lang = mark.Lang
		}
		if p.From == "" {
			p.From = mark.From
		}
	}
	lang := p.Lang
	if lang == "" {
		lang = words.UpgradeFromHeader(r.Header.Get("Accept-Language"))
	}
	v := pages.UpgradeView{Lang: lang, W: words.UpgradeIn(lang), Params: p, TalkURL: h.TalkURL}
	if f, ok := h.sessions.ReadFlash(w, r); ok && f != nil && f.Kind == session.FlashError {
		v.Flash = f.Message
	}

	if h.api == nil {
		v.LoadError = v.W.LoadFailed
		h.render(w, r, v)
		return
	}
	bearer, err := h.bearer(r.Context(), s)
	if err != nil {
		h.signIn(w, r, r.URL.RequestURI())
		return
	}
	var (
		me          *apiclient.Me
		meErr, oErr error
		offering    *apiclient.Offering
		wg          sync.WaitGroup
	)
	wg.Add(2)
	go func() { defer wg.Done(); me, meErr = h.api.GetMeBearer(r.Context(), bearer) }()
	go func() { defer wg.Done(); offering, oErr = h.api.OfferingBearer(r.Context(), bearer, "web", lang) }()
	wg.Wait()
	if errors.Is(meErr, apiclient.ErrUnauthorized) || errors.Is(oErr, apiclient.ErrUnauthorized) {
		h.signIn(w, r, r.URL.RequestURI())
		return
	}
	if meErr != nil {
		h.logger.WarnContext(r.Context(), "upgrade: me read failed", slog.String("err", meErr.Error()))
	} else if me != nil {
		v.KnowsAccount = true
		v.Email = me.Email
		v.AccountName = firstNonEmpty(me.DisplayName, me.TenantSlug, me.TenantID)
		v.ManagesBilling = me.Can("billing.manage")
		// The account this request selected, which the page names and
		// each Buy posts back, so a Buy is only ever for this account.
		v.AccountID = apiclient.TenantFrom(r.Context())
	}
	if oErr != nil {
		h.logger.WarnContext(r.Context(), "upgrade: offering read failed", slog.String("err", oErr.Error()))
		v.LoadError = v.W.LoadFailed
	} else {
		v.Offering = offering
		// A plan or pack the request names counts only when it's listed.
		if it, ok := offering.Item(p.Plan); !ok || it.Kind != "plan" {
			v.Params.Plan = ""
		}
		if it, ok := offering.Item(p.Pack); !ok || it.Kind != "pack" {
			v.Params.Pack = ""
		}
		if p.Paid != "" && marked {
			if it, ok := offering.Item(mark.Item); ok {
				v.PaidItem = &it
			}
		}
	}
	h.render(w, r, v)
}

func (h *UpgradeHandler) render(w http.ResponseWriter, r *http.Request, v pages.UpgradeView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.Upgrade(v).Render(r.Context(), w); err != nil {
		h.logger.ErrorContext(r.Context(), "upgrade: render failed", slog.String("err", err.Error()))
	}
}

// buy opens KIFF's checkout for the posted offering id, as Settings does
// (POST /v1/me/billing/checkout with {plan} or {pack}), and sends the
// browser to Stripe's page. Only an id the account's offering lists with
// Buy is sent, and only as the offering names it.
func (h *UpgradeHandler) buy(w http.ResponseWriter, r *http.Request) {
	upgradeHeaders(w)
	s, ok := SessionFrom(r.Context())
	if !ok {
		http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(pages.UpgradePath), http.StatusFound)
		return
	}
	_ = r.ParseForm()
	keep := pages.ParseUpgradeParams(url.Values{"lang": {r.PostFormValue("lang")}, "from": {r.PostFormValue("from")}})
	id := r.PostFormValue("item")
	// back goes to the page again, with the item chosen; failed says, in the
	// page's language, that the checkout didn't open.
	back := func(kind string, failed bool) {
		p := keep
		if pages.ParseUpgradeParams(url.Values{kind: {id}}) != (pages.UpgradeParams{}) {
			if kind == "pack" {
				p.Pack = id
			} else {
				p.Plan = id
			}
		}
		if failed {
			lang := keep.Lang
			if lang == "" {
				lang = words.UpgradeFromHeader(r.Header.Get("Accept-Language"))
			}
			_ = h.sessions.IssueFlash(w, session.Flash{Kind: session.FlashError, Message: words.UpgradeIn(lang).CheckoutFailed})
		}
		http.Redirect(w, r, p.URL(), http.StatusSeeOther)
	}
	// The Buy is for the account the page showed: the one this request has
	// selected now. Another (switched to in another tab, or chosen when the
	// shown one's membership ended), or none, buys nothing and asks KIFF
	// nothing; the page, drawn again, shows which account it is.
	if shown, selected := strings.TrimSpace(r.PostFormValue("tenant")), apiclient.TenantFrom(r.Context()); shown == "" || selected == "" || shown != selected {
		http.Redirect(w, r, keep.URL(), http.StatusSeeOther)
		return
	}
	if h.api == nil {
		back("plan", true)
		return
	}
	bearer, err := h.bearer(r.Context(), s)
	if err != nil {
		h.signIn(w, r, keep.URL())
		return
	}
	offering, err := h.api.OfferingBearer(r.Context(), bearer, "web", keep.Lang)
	switch {
	case errors.Is(err, apiclient.ErrUnauthorized):
		h.signIn(w, r, keep.URL())
		return
	case err != nil:
		h.logger.WarnContext(r.Context(), "upgrade: offering read failed", slog.String("err", err.Error()))
		back("plan", true)
		return
	}
	item, ok := offering.Item(id)
	if !ok || !offering.Buyable(item) {
		// Not for sale to this account here now (the page draws no Buy for
		// it): the page says why.
		back(item.Kind, false)
		return
	}
	var dest string
	if item.Kind == "pack" {
		dest, err = h.api.UpgradePackCheckoutBearer(r.Context(), bearer, item.ID)
	} else {
		dest, err = h.api.UpgradeCheckoutBearer(r.Context(), bearer, item.ID)
	}
	switch {
	case err == nil && stripePage(dest):
		h.setMark(w, upgradeMark{Item: item.ID, Lang: keep.Lang, From: keep.From})
		http.Redirect(w, r, dest, http.StatusSeeOther)
	case errors.Is(err, apiclient.ErrUnauthorized):
		h.signIn(w, r, keep.URL())
	case errors.Is(err, apiclient.ErrAlreadySubscribed), errors.Is(err, apiclient.ErrBilledByApple), errors.Is(err, apiclient.ErrNoCheckout):
		// The account's offering has changed, or the person can't
		// choose: the page, read again, says which.
		back(item.Kind, false)
	default:
		if err == nil {
			err = errors.New("checkout answered an address that isn't Stripe's checkout")
		}
		h.logger.WarnContext(r.Context(), "upgrade: checkout failed", slog.String("item", item.ID), slog.String("err", err.Error()))
		back(item.Kind, true)
	}
}

// stripeCheckoutHost is the one host a checkout may send the browser to.
const stripeCheckoutHost = "checkout.stripe.com"

// stripePage says dest is a page the browser may be sent to: an https
// address on Stripe's checkout host exactly, with no port and no userinfo.
// Anything else the checkout answers goes nowhere.
func stripePage(dest string) bool {
	u, err := url.Parse(dest)
	return err == nil && u.Scheme == "https" && u.Host == stripeCheckoutHost &&
		u.User == nil && u.Opaque == ""
}

// upgradeMark is what the upgrade cookie remembers.
type upgradeMark struct{ Item, Lang, From string }

func (h *UpgradeHandler) setMark(w http.ResponseWriter, m upgradeMark) {
	v := url.Values{"item": {m.Item}, "lang": {m.Lang}, "from": {m.From}}.Encode()
	http.SetCookie(w, &http.Cookie{
		Name: upgradeCookie, Value: h.sessions.Seal(upgradeSeal, v), Path: pages.UpgradePath,
		MaxAge: int(upgradeCookieTTL.Seconds()), HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteLaxMode,
	})
}

// readMark reads the upgrade cookie, each value checked again as a request's
// would be.
func (h *UpgradeHandler) readMark(r *http.Request) (upgradeMark, bool) {
	c, err := r.Cookie(upgradeCookie)
	if err != nil {
		return upgradeMark{}, false
	}
	raw, ok := h.sessions.Open(upgradeSeal, c.Value)
	if !ok {
		return upgradeMark{}, false
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return upgradeMark{}, false
	}
	p := pages.ParseUpgradeParams(url.Values{"plan": {q.Get("item")}, "lang": {q.Get("lang")}, "from": {q.Get("from")}})
	return upgradeMark{Item: p.Plan, Lang: p.Lang, From: p.From}, true
}

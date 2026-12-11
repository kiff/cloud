package handlers

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// OfferingHandler answers what one channel sells this account now, in the
// reader's language:
//
//	GET /v1/offering?channel=web|apple|google[&country=XX][&lang=xx]
//
// What's listed is offering.Offered for the channel: Solo's plans, then the
// packs of credits, each on sale there by its switch (Company is sold by
// seats on kiff.dev's own page, and isn't listed). Packs are listed only
// while a Solo plan runs. On the web, an item is listed only at the price
// KIFF pinned at boot, which is the price shown and the one its checkout
// charges; a store's channel shows no price, since the store's own is the
// one a buyer is charged. The account's current Solo plan is always listed,
// as current and never to buy, even when it isn't on sale there now (its
// switch off, or its web price not pinned, when it has no price): an app
// always knows which plan the others would replace. words.none is said when
// nothing but that plan is listed.
//
// buy is said only on what the account can buy in this channel now, by the
// rules each checkout keeps: never the current plan; no plan in a channel
// that doesn't bill the account's plan; no other plan while kiff.dev bills
// one, since its billing portal doesn't switch plans. ?country= is for
// display only: it decides the words, never what is listed or charged.
type OfferingHandler struct {
	tenants tenant.Store
	items   []offering.Item
	catalog packs.Catalog
	logger  *slog.Logger
	now     func() time.Time
	// on says a switch is on (switches.Reader.On). Nil: nothing is on sale.
	on func(ctx context.Context, name string) bool
	// tiersOn says the solo_tiers switch is on; nil or off, Solo Plus and
	// Solo Max are listed only to an account already on one.
	tiersOn func(ctx context.Context) bool
	// tierChanges says an app on a store ("apple", "google") can change a
	// tier (MeterUsageHandler.WithTierChanges), and "web" that kiff.dev can
	// change one in place (tier_changes_web).
	tierChanges func(ctx context.Context, store string) bool
	// amounts are the web prices pinned at boot, by item id.
	amounts billing.Amounts
	// bought says which packs sold once the account has bought.
	bought packs.BoughtRead
}

// NewOfferingHandler sells what catalog lists, as offering.Catalog reads it.
func NewOfferingHandler(tenants tenant.Store, catalog packs.Catalog, logger *slog.Logger) *OfferingHandler {
	if tenants == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &OfferingHandler{tenants: tenants, items: offering.Catalog(catalog), catalog: catalog, logger: logger, now: time.Now}
}

// WithSwitches reads what's on sale from on (the sold.<item>.<channel>
// switches). A reader that can't read the switches says every one is off,
// so nothing is listed.
func (h *OfferingHandler) WithSwitches(on func(ctx context.Context, name string) bool) *OfferingHandler {
	h.on = on
	return h
}

// WithTiers lists Solo Plus and Solo Max while on says the solo_tiers switch
// is on, as the checkouts sell them.
func (h *OfferingHandler) WithTiers(on func(ctx context.Context) bool) *OfferingHandler {
	h.tiersOn = on
	return h
}

// WithTierChanges says, by store, whether an app on it can change a tier.
func (h *OfferingHandler) WithTierChanges(on func(ctx context.Context, store string) bool) *OfferingHandler {
	h.tierChanges = on
	return h
}

// WithWebPrices shows on the web the prices pinned at boot
// (billing.Stripe.ResolveTierPrices, ResolvePackPrices). Nil: nothing is
// listed on the web.
func (h *OfferingHandler) WithWebPrices(amounts billing.Amounts) *OfferingHandler {
	h.amounts = amounts
	return h
}

// WithBought lists a pack sold once per account until it's bought.
func (h *OfferingHandler) WithBought(b packs.BoughtRead) *OfferingHandler {
	h.bought = b
	return h
}

// WithClock sets the clock, for tests.
func (h *OfferingHandler) WithClock(now func() time.Time) *OfferingHandler {
	h.now = now
	return h
}

// Register mounts the route.
func (h *OfferingHandler) Register(mux *http.ServeMux) {
	if h == nil {
		return
	}
	mux.HandleFunc("GET /v1/offering", h.offering)
}

// offeringView is the answer. A field that doesn't apply is absent, never
// null.
type offeringView struct {
	Channel string `json:"channel"`
	Store   string `json:"store"`
	// Country is ?country=, as sent, for display only.
	Country string `json:"country,omitempty"`
	// BilledBy is who bills the account's plan: stripe, apple, google or
	// contract; absent with no plan.
	BilledBy string `json:"billed_by,omitempty"`
	// ManageURL is the store's subscriptions page when this channel's store
	// bills the plan.
	ManageURL string             `json:"manage_url,omitempty"`
	Items     []offeringItemView `json:"items"`
	Words     offeringWordsView  `json:"words"`
}

type offeringItemView struct {
	ID       string             `json:"id"`
	Kind     string             `json:"kind"`
	Name     string             `json:"name"`
	Who      string             `json:"who,omitempty"`
	WhoKey   string             `json:"who_key,omitempty"`
	Credits  int64              `json:"credits"`
	Line     string             `json:"line"`
	BarPct   int                `json:"bar_pct,omitempty"`
	Included []string           `json:"included,omitempty"`
	Product  string             `json:"product"`
	Price    *offeringPriceView `json:"price,omitempty"`
	Buy      bool               `json:"buy,omitempty"`
	// Current is a plan's only: whether it's the account's plan now.
	Current           *bool  `json:"current,omitempty"`
	Badge             string `json:"badge,omitempty"`
	BadgeKey          string `json:"badge_key,omitempty"`
	Featured          bool   `json:"featured,omitempty"`
	Change            string `json:"change,omitempty"`
	ChangeNote        string `json:"change_note,omitempty"`
	GoogleReplacement string `json:"google_replacement,omitempty"`
	// Scheduled is a plan's only: the store has scheduled the account's move to it at the renewal (a downgrade
	// chosen in the period), and ScheduledLine says when. It has no buy: choosing it again would ask the store for the
	// same change.
	Scheduled     bool   `json:"scheduled,omitempty"`
	ScheduledLine string `json:"scheduled_line,omitempty"`
	Once          bool   `json:"once,omitempty"`
}

// offeringPriceView is a web item's price as KIFF pinned it at boot: its
// amount in the currency's minor unit, and in the reader's words, with the
// price per 1,000 credits rounded half up to that unit.
type offeringPriceView struct {
	Cents       int64  `json:"cents"`
	Currency    string `json:"currency"`
	Text        string `json:"text"`
	PerThousand string `json:"per_thousand"`
	VAT         string `json:"vat"`
}

// offeringWordsView are the lines that depend on the account, the channel
// or the country.
type offeringWordsView struct {
	Renews          string `json:"renews,omitempty"`
	PacksTitle      string `json:"packs_title,omitempty"`
	PacksSub        string `json:"packs_sub,omitempty"`
	CancelFirst     string `json:"cancel_first,omitempty"`
	BilledElsewhere string `json:"billed_elsewhere,omitempty"`
	PerMonth        string `json:"per_month,omitempty"`
	None            string `json:"none,omitempty"`
}

// taxAddedAtCheckout are the countries whose store prices are shown before
// tax, added at checkout: there a store's price doesn't include VAT.
var taxAddedAtCheckout = map[string]bool{"US": true, "CA": true}

// storeOf is the store that bills t's plan, "apple" or "google"; "" for
// none or another.
func storeOf(t tenant.Tenant) string {
	switch tenant.BillingSourceOf(t) {
	case tenant.BillingApple:
		return "apple"
	case tenant.BillingGoogle:
		return "google"
	}
	return ""
}

// channelOf is the channel that bills t's plan: web for Stripe, a store's;
// "" for none, or a contract.
func channelOf(t tenant.Tenant) offering.Channel {
	switch tenant.BillingSourceOf(t) {
	case tenant.BillingStripe:
		return offering.Web
	case tenant.BillingApple:
		return offering.Apple
	case tenant.BillingGoogle:
		return offering.Google
	}
	return ""
}

// renewalOf is when t's plan renews, in the account's own zone: near
// midnight UTC, the date its owner reads would otherwise be the day before
// or after.
func renewalOf(t tenant.Tenant, now time.Time) time.Time {
	_, renews := tenant.Period(t, now)
	if loc, err := time.LoadLocation(tenant.TimeZoneFor(t)); err == nil {
		renews = renews.In(loc)
	}
	return renews
}

func (h *OfferingHandler) offering(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to an account"})
		return
	}
	q := r.URL.Query()
	ch := offering.Channel(q.Get("channel"))
	switch ch {
	case offering.Web, offering.Apple, offering.Google:
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "channel is web, apple or google"})
		return
	}
	country := strings.ToUpper(strings.TrimSpace(q.Get("country")))
	if country != "" && (len(country) != 2 || strings.Trim(country, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "country is an ISO 3166-1 alpha-2 code"})
		return
	}
	lang := q.Get("lang")
	if lang == "" {
		lang = r.Header.Get("Accept-Language")
	}
	t, err := h.tenants.Get(r.Context(), id.Tenant)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "offering: read account failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "offering unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, h.view(r.Context(), id, t, ch, country, words.OfferingWordsFor(lang)))
}

// view is what ch sells t, as id reads it.
func (h *OfferingHandler) view(ctx context.Context, id auth.Identity, t tenant.Tenant, ch offering.Channel, country string, say words.OfferingWords) offeringView {
	v := offeringView{Channel: string(ch), Store: string(ch), Country: country, BilledBy: string(tenant.BillingSourceOf(t)), Items: []offeringItemView{}}
	kind, _ := meter.KindOf(t)
	cur := tenant.SoloTierOf(t)
	billedHere := channelOf(t) == ch
	store := storeOf(t)
	switch {
	case billedHere && ch == offering.Apple:
		v.ManageURL = AppleManageURL
	case billedHere && ch == offering.Google:
		v.ManageURL = GoogleManageURL
	}
	// A change of tier where the plan is billed: in a store, from inside the app, once an app there can make it; on
	// kiff.dev, in place (POST /v1/me/billing/tier), while tier_changes_web is on.
	changesIn := store
	if ch == offering.Web {
		changesIn = "web"
	}
	changes := billedHere && changesIn != "" && h.tierChanges != nil && h.tierChanges(ctx, changesIn)
	pays := mayAddTasks(id)
	on := func(name string) bool { return h.on != nil && h.on(ctx, name) }
	tiers := h.tiersOn != nil && h.tiersOn(ctx)
	var bought map[string]bool
	boughtKnown := h.bought == nil
	if h.bought != nil {
		var err error
		if bought, err = h.bought.BoughtPacks(ctx, t.ID); err != nil {
			h.logger.WarnContext(ctx, "offering: bought packs unreadable; no pack sold once is listed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		} else {
			boughtKnown = true
		}
	}
	w := say.Plan
	var renews time.Time
	if kind == meter.BalanceSolo {
		renews = renewalOf(t, h.now())
	}
	// The tier the store moves the account to at its renewal, from its own record of the renewal.
	next, nextAt, hasNext := tenant.SoloTierNext(t, h.now())
	hasNext = hasNext && kind == meter.BalanceSolo && next != cur
	var plans, packsListed int
	// The country is for display only: what's listed is the channel's, whatever an app sends.
	var listed []offering.Item
	if kind == meter.BalanceSolo {
		listed = withCurrentPlan(h.items, offering.Offered(h.items, on, offering.Request{Channel: ch}), cur)
	} else {
		listed = offering.Offered(h.items, on, offering.Request{Channel: ch})
	}
	for _, it := range listed {
		row := offeringItemView{ID: it.ID, Kind: string(it.Kind), Name: it.Name, Credits: it.Credits, Product: it.Products[ch]}
		if ch == offering.Web {
			a, ok := h.amounts[it.ID]
			switch {
			case ok:
				row.Price = priceView(a, it.Credits, say.Tag)
			case !isCurrentPlan(it, kind, cur):
				// Not pinned at boot: its checkout refuses it, so it isn't listed. The current plan still is, with no price.
				continue
			}
		}
		switch {
		case it.Kind == offering.Plan:
			tier, solo := soloTierOf(it.ID)
			if !solo {
				// Company is sold by seats, on kiff.dev's own page.
				continue
			}
			current := kind == meter.BalanceSolo && tier == cur
			if tier != tenant.TierSolo && !tiers && !current {
				continue
			}
			row.Current = &current
			row.Who, row.WhoKey = say.Line(words.OfferWho+it.ID), words.OfferWho+it.ID
			row.Line = w.Line(it.Credits)
			row.Included = []string{say.Count(words.OfferIncCredits, it.Credits), say.Line(words.OfferIncCoach),
				say.Line(words.OfferIncFree), say.Line(words.OfferIncPacks)}
			switch it.ID {
			case offering.SoloPlus:
				row.Badge, row.BadgeKey, row.Featured = say.Line(words.OfferBadgeNew), words.OfferBadgeNew, true
			case offering.SoloMax:
				row.Badge, row.BadgeKey = say.Line(words.OfferBadgeBestValue), words.OfferBadgeBestValue
			}
			switch {
			case current:
			case hasNext && tier == next:
				row.Scheduled, row.ScheduledLine = true, w.Downgrade(it.Name, nextAt)
			case kind == meter.BalanceNone:
				// A first purchase.
				row.Buy = pays
			case kind == meter.BalanceSolo && changes:
				// The other product in the same subscription group, bought from inside the app.
				row.Buy = pays
				if d := tierRank(tier) - tierRank(cur); d > 0 {
					row.Change, row.ChangeNote = "upgrade", w.Upgrade
					if ch == offering.Google {
						row.GoogleReplacement = "charge_full_price"
					}
				} else {
					row.Change, row.ChangeNote = "downgrade", w.Downgrade(it.Name, renews)
					if ch == offering.Google {
						row.GoogleReplacement = "deferred"
					}
				}
			}
			plans++
		case it.Kind == offering.Pack && it.Credits > 0:
			// A pack is sold only while a Solo plan runs, whoever bills it.
			if kind != meter.BalanceSolo || (it.Once && (!boughtKnown || bought[it.ID])) {
				continue
			}
			if !it.Once {
				row.Name = say.Count(words.OfferPackLine, it.Credits)
			}
			row.Line = say.Count(words.OfferPackLine, it.Credits)
			row.Buy, row.Once = pays, it.Once
			packsListed++
		default:
			continue
		}
		v.Items = append(v.Items, row)
	}
	// Each plan's bar is its credits as a share of the largest plan listed, at least 2.
	var largest int64
	for _, row := range v.Items {
		if row.Kind == string(offering.Plan) {
			largest = max(largest, row.Credits)
		}
	}
	for i := range v.Items {
		if row := &v.Items[i]; row.Kind == string(offering.Plan) && largest > 0 {
			row.BarPct = max(2, int(math.Round(float64(row.Credits)*100/float64(largest))))
		}
	}
	if plans > 0 {
		v.Words.Renews = say.Line(map[offering.Channel]string{offering.Web: words.OfferRenewsWeb, offering.Apple: words.OfferRenewsAppStore,
			offering.Google: words.OfferRenewsGoogle}[ch])
		v.Words.PerMonth = say.Line(words.OfferPerMonth)
		if ch == offering.Web || (country != "" && !taxAddedAtCheckout[country]) {
			v.Words.PerMonth = say.Line(words.OfferPerMonthVAT)
		}
		if kind == meter.BalanceSolo {
			switch {
			case channelOf(t) == offering.Web && !changes:
				// Stripe bills the plan, and it isn't changed in place here: the billing portal doesn't switch plans,
				// here or in a store.
				v.Words.CancelFirst = w.CancelFirst
			case store != "" && !billedHere:
				if h.tierChanges != nil && h.tierChanges(ctx, store) {
					v.Words.BilledElsewhere = w.BilledBy(store)
				} else {
					v.Words.BilledElsewhere = w.ManagedBy(store)
				}
			case store != "" && !changes:
				// Billed here, by a store whose app can't change a tier yet: managed in its own subscriptions.
				v.Words.BilledElsewhere = w.ManagedBy(store)
			}
		}
	}
	if packsListed > 0 {
		v.Words.PacksTitle, v.Words.PacksSub = say.Line(words.OfferPacksTitle), say.Line(words.OfferPacksSub)
	}
	if !slices.ContainsFunc(v.Items, func(row offeringItemView) bool { return row.Current == nil || !*row.Current }) {
		// Nothing but the plan the account is already on: nothing is on sale here.
		v.Words.None = say.Line(words.OfferNone)
	}
	return v
}

// withCurrentPlan is offered with the account's current Solo plan in it, in
// catalog order, even when that plan isn't on sale in the channel or the
// country now (its switch off): an app always knows which plan it would
// replace, and draws it as the current one, never as one to buy.
func withCurrentPlan(items, offered []offering.Item, cur tenant.SoloTier) []offering.Item {
	var out []offering.Item
	for _, it := range items {
		tier, solo := soloTierOf(it.ID)
		if (it.Kind == offering.Plan && solo && tier == cur) || slices.ContainsFunc(offered, func(o offering.Item) bool { return o.ID == it.ID }) {
			out = append(out, it)
		}
	}
	return out
}

// isCurrentPlan says it is the Solo plan an account of kind is on.
func isCurrentPlan(it offering.Item, kind meter.BalanceKind, cur tenant.SoloTier) bool {
	tier, solo := soloTierOf(it.ID)
	return it.Kind == offering.Plan && solo && kind == meter.BalanceSolo && tier == cur
}

// soloTierOf is the Solo tier an offering plan id is: "solo", "solo_plus",
// "solo_max"; false for any other plan.
func soloTierOf(id string) (tenant.SoloTier, bool) {
	switch id {
	case offering.Solo:
		return tenant.TierSolo, true
	case offering.SoloPlus:
		return tenant.TierPlus, true
	case offering.SoloMax:
		return tenant.TierMax, true
	}
	return "", false
}

// priceView is a pinned amount for credits, in the words of tag's language.
func priceView(a billing.Amount, credits int64, tag string) *offeringPriceView {
	exp, _ := currency.Exponent(a.Currency)
	w := words.Of(words.Lang(tag))
	p := &offeringPriceView{Cents: a.Minor, Currency: a.Currency, Text: cardwords.Money(a.Minor, a.Currency, exp, w), VAT: "included"}
	if credits > 0 {
		// Per 1,000 credits, in the currency's minor unit, rounded half up.
		per := (2*a.Minor*1000 + credits) / (2 * credits)
		p.PerThousand = cardwords.MoneyAll(per, a.Currency, exp, w)
	}
	return p
}

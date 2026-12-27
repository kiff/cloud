package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/starts"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tenant"
)

// MeHandler exposes GET /v1/me, returning the authenticated
// subject's tenant and identity attribution. The dashboard's
// "who am I" probe consumes this on every page load to render
// the user's tenant slug + id, replacing the operator-key
// shortcut that previously hard-coded one demo tenant.
//
// The response carries only data the caller could derive from
// their own token + a tenant lookup; nothing leaks across
// tenants. Returns 401 when no identity is on the context, or
// when identity has no tenant (defence in depth — the auth
// middleware already enforces this).
type MeHandler struct {
	starts     starts.Store
	tenants    tenant.Store
	emails     EmailLookup
	logger     *slog.Logger
	governance GovernanceReader
	devices    auth.DeviceStore
	purchases  PurchaseAvailability
	// cardPays is the currencies in which an account's Card may buy by itself (WithMeCardPays). Nil: none.
	cardPays func(tenant string) []string
	// cardExceptions reads the account's open card exceptions; nil lists none.
	cardExceptions CardExceptions
	// ownUse keeps each person to their part of them (WithMeCardExceptions).
	ownUse *OwnUse
	// rates and ratesOn are the accounts' rates and the ops_discounts switch
	// (WithMeRate); now is the clock they're read at.
	rates   billing.DiscountStore
	ratesOn func(ctx context.Context) bool
	now     func() time.Time
	// passkeys are those the sessions approve with (WithMePasskeys).
	passkeys auth.PasskeyStore
}

// WithMeRate has /v1/me say the account's rate, for Plan & usage, while
// ops_discounts is on: the same rate a kiff.dev checkout carries, so the
// account never sees a price its checkout won't charge.
func WithMeRate(rates billing.DiscountStore, on func(ctx context.Context) bool) MeOption {
	return func(h *MeHandler) { h.rates, h.ratesOn = rates, on }
}

// GovernanceReader reads an account's governance policy (membership.Store
// is one).
type GovernanceReader interface {
	Governance(ctx context.Context, tenantID string) (membership.Governance, error)
}

// WithMeGovernance makes /v1/me's capabilities follow the account's
// separation of duties: holds.answer is listed only for a person who may
// answer under it (membership.AnswersHolds), as the hold gate decides, so a
// phone offers Approve only to whoever KIFF lets answer.
func WithMeGovernance(g GovernanceReader) MeOption {
	return func(h *MeHandler) { h.governance = g }
}

// WithMeDevices lets /v1/me say which device a device's session belongs to
// and its platform (device_id, device_platform), read from KIFF's own
// device record for the verified session, never from the request.
// WithMePurchases has /v1/me say whether the account may have Cards that
// buy, in KIFF's words for why not, for the apps to draw as sent.
func WithMePurchases(available PurchaseAvailability) MeOption {
	return func(h *MeHandler) { h.purchases = available }
}

// WithMeCardPays has /v1/me's purchases say in which currencies the
// account's Card may buy by itself, from what decides whether such a Card is
// signed (WithMandatesCardPays), so an assistant offers no more than that.
func WithMeCardPays(in func(tenant string) []string) MeOption {
	return func(h *MeHandler) { h.cardPays = in }
}

// CardExceptions reads an account's open card exceptions (purchase.Store's
// OpenExceptions).
type CardExceptions func(ctx context.Context, tenant string) ([]purchase.CardException, error)

// WithMeCardExceptions has /v1/me's purchases list the account's open card
// exceptions, as codes and facts, for tafs cloud to word as Needs you: to
// the account's people and its account keys only, never to an agent's
// runtime key, and to each person only the part of the account they read
// (own, as the held calls are: nil, everyone reads all).
func WithMeCardExceptions(read CardExceptions, own *OwnUse) MeOption {
	return func(h *MeHandler) { h.cardExceptions, h.ownUse = read, own }
}

// WithMePasskeys lets /v1/me say whether a session that approves with a passkey has one (can_approve).
func WithMePasskeys(p auth.PasskeyStore) MeOption {
	return func(h *MeHandler) { h.passkeys = p }
}

func WithMeDevices(d auth.DeviceStore) MeOption {
	return func(h *MeHandler) { h.devices = d }
}

// MeOption configures a MeHandler.
type MeOption func(*MeHandler)

// WithMeEmails resolves the email of a phone's developer session, which
// carries none. The email is read from Clerk when asked, never
// stored (the operator-console design, owneremail). A failed lookup leaves it out; /v1/me still
// answers.
func WithMeEmails(e EmailLookup, logger *slog.Logger) MeOption {
	return func(h *MeHandler) { h.emails, h.logger = e, logger }
}

// NewMeHandler wraps the cloud's tenant store.
func NewMeHandler(tenants tenant.Store, opts ...MeOption) *MeHandler {
	h := &MeHandler{tenants: tenants}
	for _, o := range opts {
		o(h)
	}
	return h
}

// email is the caller's email: as their sign-in carries it, else, for a
// phone's developer session, as Clerk has it for their subject. Nothing
// else is looked up: the web dashboard calls /v1/me with a browser session
// on nearly every page and has the email from its own Clerk sign-in, and a
// key's caller is an agent, which has no need of it.
func (h *MeHandler) email(r *http.Request, id auth.Identity) string {
	if id.Email != "" || h.emails == nil || id.APIKey || id.Subject == "" ||
		id.Method != auth.MethodDeveloper {
		return id.Email
	}
	e, err := h.emails.EmailForSubject(r.Context(), id.Subject)
	if err != nil {
		if h.logger != nil {
			h.logger.WarnContext(r.Context(), "me: email lookup failed", slog.String("err", err.Error()))
		}
		return ""
	}
	return e
}

// Register attaches the route to mux. Idempotent if mux has not
// seen the pattern before.
func (h *MeHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/me", h.get)
	mux.HandleFunc("PUT /v1/me/account-kind", h.setAccountKind)
	mux.HandleFunc("PUT /v1/me/time-zone", h.setTimeZone)
	mux.HandleFunc("PUT /v1/me/account-name", h.setAccountName)
	mux.HandleFunc("PUT /v1/me/shown-name", h.setShownName)
	mux.HandleFunc("PUT /v1/me/chat-approvals", h.setChatApprovals)
}

// setChatApprovals records whether a held call is also offered in the
// agent's chat. Like the account kind, only the
// owner or an admin may set it, never an agent's key: an agent must not
// decide how its own holds reach the owner.
func (h *MeHandler) setChatApprovals(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a session or key is required"})
		return
	}
	if !can(id, membership.CapAccountSettings) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the account's owner or an admin can change this"})
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Enabled == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `the body must be {"enabled": true} or {"enabled": false}`})
		return
	}
	v := "off"
	if *body.Enabled {
		v = "on"
	}
	if err := h.tenants.SetMetadata(r.Context(), id.Tenant, tenant.MetadataKeyChatApprovals, v); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the choice could not be saved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"chat_approvals": *body.Enabled})
}

// setAccountKind records whether the account is personal or a company's.
// Only the account's owner or an admin may set it, never
// an agent's key: it changes what the account's people see, not what
// any agent may do.
func (h *MeHandler) setAccountKind(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a session or key is required"})
		return
	}
	if !can(id, membership.CapAccountSettings) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the account's owner or an admin can choose what the account is for"})
		return
	}
	var body struct {
		Kind string `json:"kind"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `the body must be {"kind": "personal"} or {"kind": "company"}`})
		return
	}
	kind, ok := tenant.ParseAccountKind(body.Kind)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `kind must be "personal" or "company"`})
		return
	}
	if err := h.tenants.SetMetadata(r.Context(), id.Tenant, tenant.MetadataKeyAccountKind, string(kind)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the choice could not be saved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"account_kind": string(kind)})
}

// MeResponse is the body of GET /v1/me. The shape is intentionally
// minimal; clients (the dashboard, future SDKs) should treat
// unknown fields as forward-compatible additions.
type MeResponse struct {
	TimeZone    string `json:"time_zone"`
	Subject     string `json:"subject"`
	Email       string `json:"email,omitempty"`
	TenantID    string `json:"tenant_id"`
	TenantSlug  string `json:"tenant_slug"`
	DisplayName string `json:"tenant_display_name,omitempty"`
	// AccountName is the name an admin gave the account (PUT /v1/me/account-name); absent when nobody did. DisplayName is a
	// label for a screen, and can be its reader's own address or "Unnamed account": what goes to people outside the account
	// is read from here, never from there.
	AccountName string `json:"account_name,omitempty"`
	// ShownName is the name the account's tafs write on behalf of, set by
	// its owner or an admin (PUT /v1/me/shown-name); absent when none is
	// set. Never filled from the display name, which can hold an email.
	ShownName string   `json:"shown_name,omitempty"`
	APIKey    bool     `json:"api_key"`
	Roles     []string `json:"roles,omitempty"`
	// WaitsForStart: the key's agent is a new taf its person hasn't started,
	// so nothing it calls is sent (starts.go).
	WaitsForStart bool `json:"waits_for_start,omitempty"`
	// AgentID is the agent the authenticating key is bound to, so a
	// caller holding only that key (the KIFF gateway, the cards-for-any-agent design) can name
	// the agent in the proposals it sends. Empty for unbound keys and
	// sessions.
	AgentID string `json:"agent_id,omitempty"`
	// CredentialID is the id of the key the caller authenticated with,
	// including the key behind an OAuth access token. The
	// gateway keys retries on it, because access tokens rotate hourly.
	// Empty for sessions.
	CredentialID string `json:"credential_id,omitempty"`
	// Resource is the gateway URL an OAuth access token was issued for;
	// the gateway refuses the token at any other
	// URL. Empty for keys and sessions.
	Resource string `json:"resource,omitempty"`

	// MemberRole is the person's role on this account; empty
	// for keys. Capabilities is what the caller may do here, for keys
	// too, so the dashboard and the gateway ask one question instead of
	// reading role names.
	MemberRole   string   `json:"member_role,omitempty"`
	Capabilities []string `json:"capabilities"`
	// DeviceSession is true for a phone's session bound to its key.
	DeviceSession bool `json:"device_session,omitempty"`
	// ApprovalMode is how a device's session approves
	// (auth.ShownApprovalMode): view, key, passkey or device_key. Empty for
	// other callers.
	ApprovalMode string `json:"approval_mode,omitempty"`
	// CanApprove is whether a device's session has what it approves with: an approval key, or a passkey KIFF would take from it now
	// (auth.CanApprove). The mode says how it would, and never that it can. Absent for other callers, and where it couldn't be
	// read: a reader that goes by it takes absent for no.
	CanApprove *bool `json:"can_approve,omitempty"`
	// SessionPurpose is "voice" for a voice call's session
	// (POST /v1/me/sessions/voice), and SessionTaf and SessionAgent the taf
	// it was asked for and its agent, from KIFF's record of the session; all
	// absent otherwise.
	SessionPurpose string `json:"session_purpose,omitempty"`
	SessionTaf     string `json:"session_taf,omitempty"`
	SessionAgent   string `json:"session_agent,omitempty"`
	// DeviceID and DevicePlatform are the device a device's session
	// belongs to and its platform (ios, ipados, macos, android, windows,
	// linux, or chrome for the browser extension), from KIFF's record of
	// the verified session and its device, never from the request.
	// DeviceID is sent whenever that record checks out; DevicePlatform only
	// when the record has one (a device kept from before platforms has
	// none, and a Chrome always has "chrome", set at its pairing). When the
	// record can't be read, neither is sent, so a reader that filters by
	// platform falls back to its closed default. Empty for other callers.
	DeviceID       string `json:"device_id,omitempty"`
	DevicePlatform string `json:"device_platform,omitempty"`
	// SessionID is the id of KIFF's record of this very session, for a
	// session a device signed in (never a voice call's): the app backend
	// records it with the phone's alerts, and stops them when KIFF's signed
	// session_ended names it. It is the record's id, never the token or the
	// token's hash, and only the session itself reads it. Empty for other
	// callers.
	SessionID string `json:"session_id,omitempty"`
	// SeparationOfDuties is the account's policy, for a person: with it
	// on, only approvers answer held calls (Capabilities says already
	// whether this person may). Absent for keys, or when it can't be read.
	SeparationOfDuties *bool `json:"separation_of_duties,omitempty"`

	// Plan and MonthlyProposalLimit surface the tenant's effective
	// plan state so the dashboard can render "you are on the Free
	// / Dev plan" + an upgrade CTA without a second round-trip.
	// Resolved via tenant.PlanFor; defaults to free_dev when the
	// metadata key is absent. MonthlyProposalLimit is zero-or-less
	// for unlimited tiers (no such tier in v0.1; reserved for the
	// founder-led pilot path documented in the offer doc).
	//
	// surfaces the same fields on /v1/me/usage so a dashboard
	// can render plan + counters in a single call. Carrying them
	// here too keeps /v1/me self-contained for the "who am I"
	// probe; the two endpoints stay consistent because both read
	// from tenant.PlanFor.
	Plan                 string `json:"plan,omitempty"`
	MonthlyProposalLimit int    `json:"monthly_proposal_limit,omitempty"`

	// MaxDomains is the tenant's plan cap on domain count (the multi-domain design
	// D4); zero-or-less is unlimited. The dashboard renders
	// "N of M domains" and gates the "New domain" affordance from it.
	MaxDomains int `json:"max_domains,omitempty"`

	// CanonicalPlan is the consumption model canonical plan
	// (developer/growth/scale/enterprise) the tenant resolves to,
	// independent of whether Plan carries a legacy alias. The web
	// reads this directly for plan display instead of re-deriving
	// the canonical plan from the legacy alias table.
	CanonicalPlan string `json:"canonical_plan,omitempty"`

	// BillingStatus is the Stripe-synced subscription state written
	// by the billing webhook: "active", "past_due"
	// (grace — the runtime keeps serving), or "canceled".
	// Empty when the tenant has never carried a subscription. The
	// dashboard renders a non-alarming past_due banner from it.
	BillingStatus string `json:"billing_status,omitempty"`

	// HasBilling reports whether the tenant has a linked Stripe
	// customer (a subscription was activated at some point). The
	// dashboard gates the "Manage billing" (Customer Portal) action
	// on this — a tenant with no Stripe customer has no portal.
	HasBilling bool `json:"has_billing,omitempty"`

	// AnchorChain is the public chain this tenant's receipts anchor on:
	// "sepolia" on every plan today ("mainnet" is supported in code but
	// not offered). The signed receipt is the core beneath either; this
	// field never means "no anchoring."
	AnchorChain string `json:"anchor_chain,omitempty"`
	// AccountKind is "personal" or "company", or empty
	// while the account's owner has not chosen yet.
	AccountKind string `json:"account_kind,omitempty"`
	// ChatApprovals is whether a held call is also offered in the agent's
	// chat: the owner's choice, else on for a personal account.
	ChatApprovals bool `json:"chat_approvals"`
	// Purchases says whether the account may have Cards that buy, and,
	// when not, KIFF's words for why, which the apps draw as sent (no
	// button to set one up). Absent when KIFF doesn't serve purchases.
	Purchases *MePurchases `json:"purchases,omitempty"`
	// Rate is the account's rate while it's in force, for the people who
	// manage its billing: facts, worded by the apps and the web. Absent
	// when there's none, it can't be read, or the caller doesn't manage
	// billing.
	Rate *MeRate `json:"rate,omitempty"`
}

// MeRate is an account's rate: the percentage off, what it's off ("plan",
// "packs" or "both"), and the last day it applies (YYYY-MM-DD, UTC).
type MeRate struct {
	Percent int    `json:"percent"`
	Covers  string `json:"covers"`
	Until   string `json:"until"`
}

// MePurchases is /v1/me's purchases: available, or words saying why not.
type MePurchases struct {
	Available bool   `json:"available"`
	Words     string `json:"words,omitempty"`
	// CardPays is the currencies in which the account's Card may buy by
	// itself, up to its figure and inside its total. [] is none: each
	// purchase asks.
	CardPays []string `json:"card_pays"`
	// Exceptions are the charges the owner must see, each pausing buying
	// until the owner resumes it: the facts, and KIFF's words for them in the
	// reader's language (chargeView). [] when there are none; absent when
	// they couldn't be read, which is never "none".
	Exceptions *[]chargeView `json:"exceptions,omitempty"`
}

func (h *MeHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "identity has no tenant"})
		return
	}
	t, err := h.tenants.Get(r.Context(), id.Tenant)
	if err != nil {
		if errors.Is(err, tenant.ErrNotFound) {
			// The tenant was provisioned then deleted. The
			// dashboard treats this as "session is no longer
			// usable; please sign in again."
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "tenant not found"})
			return
		}
		writeInternal(w, r, err)
		return
	}
	// Unread is no answer: the gateway sends nothing for a taf it can't place.
	waits := false
	if h.starts != nil && id.AgentID != "" {
		if waits, _, err = h.starts.Waits(r.Context(), id.Tenant, id.AgentID); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	limits := tenant.PlanFor(t)
	// email=no: the caller shows no address and tells nobody by one, as most calls of our own servers don't, so nothing is
	// asked of the sign-in provider. The account then reads as anybody but its maker sees it: its name, else Unnamed.
	email, viewer := "", ""
	if r.URL.Query().Get("email") != "no" {
		email, viewer = h.email(r, id), id.Subject
	}
	caps, sod := h.capabilities(r.Context(), id, t.ID)
	deviceID, platform := h.device(r.Context(), id)
	var canApprove *bool
	if id.ShownApprovalMode() != "" {
		at := time.Now()
		if h.now != nil {
			at = h.now()
		}
		if can, err := auth.CanApprove(r.Context(), h.passkeys, id, at); err == nil {
			canApprove = &can
		}
	}
	writeJSON(w, http.StatusOK, MeResponse{
		Subject:     id.Subject,
		Email:       email,
		TenantID:    t.ID,
		TenantSlug:  t.Slug,
		DisplayName: h.accountName(r.Context(), t, viewer, email),
		AccountName: tenant.GivenNameFor(t),
		ShownName:   tenant.ShownNameFor(t),
		APIKey:      id.APIKey,
		// Roles are surfaced so the dashboard's onboarding mint
		// can request a key that matches the caller's authority.
		// The cloud's keys handler refuses any role escalation
		// (rolesAreSubsetOf), so exposing the read here is safe:
		// the caller already knows what they hold.
		Roles:         append([]string(nil), id.Roles...),
		AgentID:       id.AgentID,
		WaitsForStart: waits,
		CredentialID:  id.Metadata["api_key_id"],
		Resource:      id.Metadata["oauth_resource"],
		MemberRole:    string(id.MemberRole),
		Capabilities:  caps,
		// A phone's session: other KIFF services, such as the
		// gateway, let it read but not change the account.
		DeviceSession:      len(id.DeviceKey) > 0,
		ApprovalMode:       id.ShownApprovalMode(),
		CanApprove:         canApprove,
		SessionPurpose:     id.SessionPurpose,
		SessionTaf:         id.SessionTaf,
		SessionAgent:       id.SessionAgent,
		DeviceID:           deviceID,
		DevicePlatform:     platform,
		SessionID:          ownSessionID(id),
		SeparationOfDuties: sod,
		// Plan + limit so the dashboard can render plan state
		// without a second round-trip. See struct doc.
		Plan:                 string(limits.Plan),
		MonthlyProposalLimit: limits.MonthlyProposalLimit,
		MaxDomains:           limits.MaxDomains,
		CanonicalPlan:        string(limits.Canonical),
		BillingStatus:        metaString(t, billing.MetaBillingStatus),
		HasBilling:           metaString(t, billing.MetaStripeCustomerID) != "",
		AnchorChain:          string(limits.AnchorChain),
		AccountKind:          string(tenant.AccountKindFor(t)),
		ChatApprovals:        tenant.ChatApprovalsFor(t),
		TimeZone:             tenant.TimeZoneFor(t),
		Purchases:            h.purchasesOf(r, id),
		Rate:                 h.rateOf(r.Context(), id),
	})
}

// rateOf is the account's rate as /v1/me says it: in force, its coupon
// made, and ops_discounts on, as a checkout reads it; only to whoever
// manages the account's billing (the owner, an admin, an account key),
// never to an agent's key or a connector. A rate that can't be read is
// left out.
func (h *MeHandler) rateOf(ctx context.Context, id auth.Identity) *MeRate {
	if h.rates == nil || h.ratesOn == nil || !h.ratesOn(ctx) {
		return nil
	}
	allowed := id.ManagesAccount() || id.ReadOnlyAccountKey()
	if id.MemberRole != "" {
		allowed = membership.Can(id.MemberRole, membership.CapBilling)
	}
	if !allowed || id.AgentID != "" || id.IsConnector() {
		return nil
	}
	d, ok, err := h.rates.Open(ctx, id.Tenant)
	if err != nil {
		if h.logger != nil {
			h.logger.WarnContext(ctx, "me: the account's rate can't be read", slog.String("err", err.Error()))
		}
		return nil
	}
	now := time.Now
	if h.now != nil {
		now = h.now
	}
	if !ok || d.CouponID == "" || !d.ActiveAt(now().UTC()) {
		return nil
	}
	return &MeRate{Percent: d.Rate, Covers: d.Covers, Until: d.EndsAt.UTC().AddDate(0, 0, -1).Format("2006-01-02")}
}

// purchasesOf is whether the account may have Cards that buy. A read that
// fails says not available, never available.
func (h *MeHandler) purchasesOf(r *http.Request, id auth.Identity) *MePurchases {
	if h.purchases == nil {
		return nil
	}
	tenant := id.Tenant
	a, err := h.purchases(r.Context(), tenant)
	if err != nil {
		a = purchase.Availability{Why: purchase.WhyOff}
	}
	out := &MePurchases{Available: a.Available, Words: purchase.AvailabilityWords(a, r.Header.Get("Accept-Language")), CardPays: []string{}}
	if a.Available && h.cardPays != nil {
		out.CardPays = append(out.CardPays, h.cardPays(tenant)...)
	}
	if x, ok := h.cardExceptionsFor(r.Context(), id); ok {
		lang := replyLanguage(r)
		said := make([]chargeView, 0, len(x))
		for _, c := range x {
			said = append(said, chargeViewOf(c, lang))
		}
		out.Exceptions = &said
	}
	return out
}

// cardExceptionsFor is the part of the account's open card exceptions id
// reads, and false when it reads none of them or they couldn't be read
// (never "none"). They're the account's money, read as the card holds are
// (exceptionsIdentity): a person whose role may read, or an account key
// (full or read-only); never an agent's runtime key or a connector, which
// read only their own agent's holds. A person not reading the whole account
// reads a capture_after_end of an agent whose holds they read, and no
// capture_no_case: it names no agent and pauses the whole account's buying,
// so it's the admins' and the owner's.
func (h *MeHandler) cardExceptionsFor(ctx context.Context, id auth.Identity) ([]purchase.CardException, bool) {
	if h.cardExceptions == nil {
		return nil, false
	}
	allowed := id.ManagesAccount() || id.ReadOnlyAccountKey()
	if id.MemberRole != "" {
		allowed = membership.Can(id.MemberRole, membership.CapRead)
	}
	if !allowed || id.AgentID != "" || id.IsConnector() {
		return nil, false
	}
	scope, err := h.ownUse.Scope(ctx, id, id.Tenant)
	if err != nil {
		return nil, false
	}
	all, err := h.cardExceptions(ctx, id.Tenant)
	if err != nil {
		return nil, false
	}
	out := make([]purchase.CardException, 0, len(all))
	for _, x := range all {
		switch {
		case scope.Whole():
		case x.Code == purchase.CaptureAfterEnd && x.Agent != "" && scope.Hold(x.Agent, ""):
		default:
			continue
		}
		out = append(out, x)
	}
	return out, true
}

// accountName is the account's name for people. When the account
// is named by the caller's own email, the email already read is used: the
// dashboard asks /v1/me on nearly every page, and its owner shouldn't cost a
// Clerk lookup each time.
func (h *MeHandler) accountName(ctx context.Context, t tenant.Tenant, subject, email string) string {
	if name, first := tenant.NameFor(t); name == "" && first != "" && first == subject && email != "" {
		return email
	}
	return accountLabel(ctx, t, h.emails, subject)
}

// metaString reads a string value from a tenant's metadata bag,
// returning "" when the key is absent or not a string. The billing
// webhook writes billing_status / stripe_customer_id as
// strings via tenant.SetMetadata.
func metaString(t tenant.Tenant, key string) string {
	if t.Metadata == nil {
		return ""
	}
	if v, ok := t.Metadata[key].(string); ok {
		return v
	}
	return ""
}

// capabilities is what the caller may do here. For a person, holds.answer
// follows the account's separation of duties, as the hold gate does; sod is
// that policy, nil for a key or when it can't be read (the role alone then
// decides, and the hold gate still checks each answer).
func (h *MeHandler) capabilities(ctx context.Context, id auth.Identity, tenantID string) ([]string, *bool) {
	caps := capabilitiesOf(id)
	if h.governance == nil || id.APIKey || id.MemberRole == "" {
		return caps, nil
	}
	gov, err := h.governance.Governance(ctx, tenantID)
	if err != nil {
		// Safe, as the hold gate still checks each answer, but the app may then
		// offer Approve that the gate refuses: worth seeing.
		if h.logger != nil {
			h.logger.WarnContext(ctx, "me: governance unreadable; holds.answer follows the role alone",
				slog.String("tenant", tenantID), slog.String("err", err.Error()))
		}
		return caps, nil
	}
	sod := gov.SeparationOfDuties
	if membership.AnswersHolds(id.MemberRole, sod) {
		return caps, &sod
	}
	out := caps[:0]
	for _, c := range caps {
		if c != string(membership.CapHoldsAnswer) {
			out = append(out, c)
		}
	}
	return out, &sod
}

// capHoldsAllow says KIFF offers "Allow this from now on" on a held call
// (POST /v1/me/card-exceptions/{id}/allow-draft and the replay), to whoever
// manages the account's Cards. The apps show the button only with it, so it
// goes out in the same change that makes the routes live.
const capHoldsAllow = "holds.allow"

// capabilitiesOf lists what id may do on its account (auth.Identity.Can).
func capabilitiesOf(id auth.Identity) []string {
	all := []membership.Capability{membership.CapRead, membership.CapPersonal, membership.CapCardsManage,
		membership.CapDomainsManage, membership.CapToolsConnect, membership.CapActionsPropose,
		membership.CapHoldsAnswer, membership.CapKeysManage, membership.CapBilling, membership.CapMembersManage,
		membership.CapGovernance, membership.CapAccountSettings, membership.CapExport, membership.CapDelete}
	out := []string{}
	for _, c := range all {
		if id.Can(c) {
			out = append(out, string(c))
		}
	}
	if id.Can(membership.CapCardsManage) {
		out = append(out, capHoldsAllow)
	}
	return out
}

// device is the verified session's device and that device's platform, from
// KIFF's device record: only for a device's session, only for a device of
// the same person on the same account that isn't removed. The platform is ""
// for a device kept from before platforms; the id is still sent.
func (h *MeHandler) device(ctx context.Context, id auth.Identity) (string, string) {
	if h.devices == nil || len(id.DeviceKey) == 0 || id.DeviceID == "" {
		return "", ""
	}
	d, err := h.devices.Get(ctx, id.DeviceID)
	if err != nil || d.Tenant != id.Tenant || d.Subject != id.Subject || d.IsRevoked() {
		if err != nil && h.logger != nil {
			h.logger.Warn("me: device record unreadable", slog.String("tenant", id.Tenant), slog.String("error", err.Error()))
		}
		return "", ""
	}
	return d.ID, d.Platform
}

// ownSessionID is the caller's own session record id, for a session a device
// signed in that isn't a voice call's; "" for any other caller.
func ownSessionID(id auth.Identity) string {
	if id.Method != auth.MethodDeveloper || id.SessionPurpose != "" {
		return ""
	}
	return id.DeviceSessionID
}

package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// CeilingCards are the Cards the re-issue reads and grows.
type CeilingCards interface {
	List(ctx context.Context, tenantID string) ([]mandate.Mandate, error)
	Revisions(ctx context.Context, tenantID, mandateID string) ([]mandate.Revision, error)
	ReissueInCeiling(ctx context.Context, tenantID, mandateID string, expect int64, add func(cur mandate.Mandate) mandate.Mandate, at time.Time) ([]string, error)
}

// CoachCardsHandler serves POST /v1/me/coach-cards, with no body: once the
// account's contract holds a tool newly on KIFF's list for Coach (connected
// with POST /v1/connections/coach), each of Coach's Cards signed with the
// ceiling "Coach's listed tools" gains it, with no new signature. Nothing in
// the request names a tool: what is added comes from KIFF's list as deployed
// (contract/coach.json), the account's contract, and the Cards in force, and
// only inside the ceiling the owner signed (mandate.CheckCeilingReissue,
// under each Card's lock). A tool another Card already holds for the same
// agent keeps that Card's terms and isn't added, in force or not: one the
// owner revoked, or let end, stays theirs to give again. So does a tool the
// Card itself held in any earlier revision: one the owner took off it is
// never put back without them.
type CoachCardsHandler struct {
	cards  CeilingCards
	source domain.Source
	now    func() time.Time
	logger *slog.Logger
}

// NewCoachCardsHandler grows cards' ceiling Cards with what source's gateway
// domain declares.
func NewCoachCardsHandler(cards CeilingCards, source domain.Source) *CoachCardsHandler {
	return &CoachCardsHandler{cards: cards, source: source, now: time.Now, logger: slog.Default()}
}

// WithLogger substitutes the logger each re-issue is logged to.
func (h *CoachCardsHandler) WithLogger(l *slog.Logger) *CoachCardsHandler {
	if l != nil {
		h.logger = l
	}
	return h
}

// Register attaches the route to the authenticated mux.
func (h *CoachCardsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/me/coach-cards", h.reissue)
}

func (h *CoachCardsHandler) reissue(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.AgentID != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a person's or their phone's session grows Coach's Cards"})
		return
	}
	if id.ViewOnly() {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	connected, err := h.connected(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account's contract could not be read"})
		return
	}
	cards, err := h.cards.List(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account's Cards could not be read"})
		return
	}
	now := h.now()
	out := []map[string]any{}
	for _, c := range cards {
		if c.Ceiling != mandate.CeilingCoachListed || !c.Active(now) || c.ArchivedAt != nil {
			continue
		}
		revs, err := h.cards.Revisions(r.Context(), id.Tenant, c.ID)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "a Card's history could not be read"})
			return
		}
		onOther := heldBefore(cards, c, revs)
		if len(mandate.CoachAdditions(c, connected, onOther)) == 0 {
			continue
		}
		added, err := h.cards.ReissueInCeiling(r.Context(), id.Tenant, c.ID, int64(len(revs)), func(cur mandate.Mandate) mandate.Mandate {
			return mandate.WithCoachTools(cur, mandate.CoachAdditions(cur, connected, onOther))
		}, now)
		switch {
		case errors.Is(err, mandate.ErrNotInForce), errors.Is(err, mandate.ErrOutsideCeiling), errors.Is(err, mandate.ErrNotFound),
			errors.Is(err, mandate.ErrCardRevised):
			// Revoked or changed since it was read: it keeps what it has.
			h.logger.InfoContext(r.Context(), "coach's card kept as it is", slog.String("tenant", id.Tenant),
				slog.String("card", c.ID), slog.String("why", err.Error()))
			continue
		case err != nil:
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "a Card could not be re-issued"})
			return
		}
		h.logger.InfoContext(r.Context(), "coach's card re-issued inside its ceiling", slog.String("event", "coach_card_reissued"),
			slog.String("tenant", id.Tenant), slog.String("card", c.ID), slog.String("tools", strings.Join(added, ",")))
		out = append(out, map[string]any{"id": c.ID, "added": added})
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": out})
}

// connected says whether the account's gateway contract declares an action.
// An account with no gateway domain has connected nothing.
func (h *CoachCardsHandler) connected(ctx context.Context, tenantID string) (func(string) bool, error) {
	d, err := h.source.LoadByDomain(ctx, tenantID, "gateway")
	if errors.Is(err, domain.ErrDomainNotFound) {
		return func(string) bool { return false }, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Actions []struct {
			Name string `yaml:"name"`
		} `yaml:"actions"`
	}
	if err := yaml.Unmarshal(d.YAML, &doc); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(doc.Actions))
	for _, a := range doc.Actions {
		names = append(names, a.Name)
	}
	return func(action string) bool { return slices.Contains(names, action) }, nil
}

// heldBefore says whether an action is already the owner's to give: on
// another Card of c's domain for one of c's holders, in force, revoked or
// ended, or on c in any of its revisions (revs, the history read with it).
func heldBefore(cards []mandate.Mandate, c mandate.Mandate, revs []mandate.Revision) func(string) bool {
	has := func(gs []mandate.Grant, action string) bool {
		return slices.ContainsFunc(gs, func(g mandate.Grant) bool { return strings.EqualFold(g.Action, action) })
	}
	return func(action string) bool {
		for _, rv := range revs {
			if has(rv.Grants, action) {
				return true
			}
		}
		for _, o := range cards {
			if o.ID == c.ID || o.Domain != c.Domain || o.Environment != c.Environment {
				continue
			}
			if slices.ContainsFunc(o.HolderList(), func(s string) bool { return slices.Contains(c.HolderList(), s) }) && has(o.Grants, action) {
				return true
			}
		}
		return false
	}
}

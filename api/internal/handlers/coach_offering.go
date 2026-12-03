package handlers

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/words"
)

// CoachOffering serves POST /v1/coach/offering {permit, channel}: what one
// channel sells the account now, for Coach, exactly as GET /v1/offering
// answers it to the permit's person. Coach's tools run in tafs cloud, which
// holds no session of the person's: the permit KIFF issued for the Coach
// call is the credential, checked as POST /v1/coach/credits checks it, and
// only a permit for CoachOfferingTool reads here.
//
// The account and the person are the permit's, never the body's: the body
// names the permit and the channel (apple, google or web, exactly), and
// nothing else. The words are in the person's own language, the one their
// app last showed them (personlang), since Coach's request isn't theirs.
// It sends no country, so the words are those GET /v1/offering draws when
// none is sent. Read only: the answer is the offering's, nothing more.
type CoachOffering struct {
	Grants   *RunGrants
	Targets  permit.Targets
	Offering *OfferingHandler
}

// Register attaches the route to the public mux: the permit is its
// credential.
func (c *CoachOffering) Register(mux *http.ServeMux) {
	if c.Offering == nil {
		return
	}
	mux.HandleFunc("POST /v1/coach/offering", c.offering)
}

// coachOfferingRequest reads the body: a JSON object with only permit and
// channel, each a string, the keys exactly so. Anything else, a tenant, an
// account or a person among them, is refused.
func coachOfferingRequest(w http.ResponseWriter, r *http.Request) (raw string, ch offering.Channel, ok bool) {
	var body map[string]json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := dec.Decode(&body); err != nil || dec.Decode(&struct{}{}) != io.EOF {
		return "", "", false
	}
	for k, v := range body {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return "", "", false
		}
		switch k {
		case "permit":
			raw = s
		case "channel":
			ch = offering.Channel(s)
		default:
			return "", "", false
		}
	}
	switch ch {
	case offering.Apple, offering.Google, offering.Web:
	default:
		return "", "", false
	}
	return raw, ch, raw != ""
}

func (c *CoachOffering) offering(w http.ResponseWriter, r *http.Request) {
	raw, ch, ok := coachOfferingRequest(w, r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "send the permit and the channel (apple, google or web), and nothing else"})
		return
	}
	g := c.Grants
	claims, ok := coachPermit(w, r, g, c.Targets, raw, g.now())
	if !ok {
		return
	}
	if claims.Details[0].Tool != CoachOfferingTool {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_permit", "detail": "not a permit for Coach's read of what's on sale"})
		return
	}
	ctx := r.Context()
	tenantID, person := claims.Details[0].Tenant, claims.Act.Sub
	logger := g.Logger
	if logger == nil {
		logger = slog.Default()
	}
	unavailable := func(what string, err error) {
		logger.ErrorContext(ctx, "coach offering: "+what+" failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "offering unavailable"})
	}
	// The person reads it as their session would: with their role on the
	// account, which says what they may buy.
	m, err := g.Access.liveMember(ctx, tenantID, person)
	if err != nil {
		unavailable("read membership", err)
		return
	}
	if m == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not_member", "detail": "the permit's person isn't an active member of the account"})
		return
	}
	t, err := c.Offering.tenants.Get(ctx, tenantID)
	if err != nil {
		unavailable("read account", err)
		return
	}
	id := auth.Identity{Subject: person, Tenant: tenantID, MemberRole: m.Role, Roles: membership.IdentityRoles(m.Role)}
	v := c.Offering.view(ctx, id, t, ch, "", words.OfferingWordsFor(string(personlang.Of(t, person))))
	logger.InfoContext(ctx, "coach offering: answered", slog.String("tenant", tenantID), slog.String("channel", string(ch)))
	writeJSON(w, http.StatusOK, v)
}

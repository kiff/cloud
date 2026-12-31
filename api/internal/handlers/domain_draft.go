package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/domainwords"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// DraftHandler exposes the cloud's tenant-managed-DRAFT surface
// for KIFF Studio (the Studio MVP design MVP-2):
//
//	GET    /v1/me/domain/draft     — return the tenant's current
//	                                  draft YAML (raw bytes), or
//	                                  404 when no draft exists.
//	PUT    /v1/me/domain/draft     — upsert a draft from the
//	                                  request body. Validation is
//	                                  best-effort: if the YAML is
//	                                  shape-correct enough to parse
//	                                  the response carries the
//	                                  parsed summary; if not, the
//	                                  draft still saves (drafts may
//	                                  be invalid mid-edit) and the
//	                                  response carries the issues.
//	DELETE /v1/me/domain/draft     — discard the tenant's draft.
//	                                  Used when a user clicks "back
//	                                  to template view" or similar.
//	POST   /v1/me/domain/draft/activate
//	                                — promote the draft to active
//	                                  in a single transaction:
//	                                  upsert tenant_domains, delete
//	                                  draft, reset runtime cache.
//	                                  Resolver never sees a missing-
//	                                  domain window.
//
// Trust boundary mirrors DomainHandler: tenant always comes from
// the authenticated identity, never from the body. The draft
// surface does NOT enforce executor-registry membership at PUT
// time — that check runs at activate. A draft can reference an
// unknown executor mid-edit; the activate path will reject it
// with the canonical 422.
//
// Why a separate handler from DomainHandler:
//
//   - DomainHandler's GET / PUT operate on the active row and
//     are authoritative for the runtime resolver. A failed PUT
//     leaves the prior YAML in place.
//   - DraftHandler operates on the auto-save row. Its semantics
//     are "always accept; the user is mid-edit." Mixing the two
//     would muddle the runtime contract with the editor UX.
//
// The two share the underlying source/registry/runtimes deps so
// activate can reuse the same primitives.
type DraftHandler struct {
	source   domain.Source
	drafts   domain.DraftSource
	registry *executors.Registry
	runtimes RuntimeResetter
	pool     *pgxpool.Pool
	controls domain.ControlStore // may be nil; control records are best-effort
	units    AccountUnits        // where a template draft's currency comes from; nil: none known
	logger   *slog.Logger

	maxYAMLBytes int64

	// maxDomainsFor is the tenant's plan domain cap (<= 0 unlimited; nil
	// unenforced), checked when a signed draft adds a domain.
	maxDomainsFor func(ctx context.Context, tenantID string) int
}

// WithDraftMaxDomains enforces the plan's domain cap on activate: a
// signed draft that adds a domain beside those in force is refused once
// the tenant is at its cap, as create is.
func WithDraftMaxDomains(fn func(ctx context.Context, tenantID string) int) DraftOption {
	return func(h *DraftHandler) { h.maxDomainsFor = fn }
}

// DraftOption configures DraftHandler.
type DraftOption func(*DraftHandler)

// WithDraftLogger substitutes the logger.
func WithDraftLogger(l *slog.Logger) DraftOption {
	return func(h *DraftHandler) {
		if l != nil {
			h.logger = l
		}
	}
}

// WithDraftControlStore wires the control store so activations
// create a control record automatically.
func WithDraftControlStore(s domain.ControlStore) DraftOption {
	return func(h *DraftHandler) {
		h.controls = s
	}
}

// NewDraftHandler wires the dependencies. pool may be nil — the
// activate path falls back to a non-transactional save+delete
// when no pool is provided (used by tests with the in-memory
// sources). In production the pool is always set, so activate
// runs as a single transaction.
func NewDraftHandler(
	source domain.Source,
	drafts domain.DraftSource,
	registry *executors.Registry,
	runtimes RuntimeResetter,
	pool *pgxpool.Pool,
	opts ...DraftOption,
) *DraftHandler {
	h := &DraftHandler{
		source:       source,
		drafts:       drafts,
		registry:     registry,
		runtimes:     runtimes,
		pool:         pool,
		logger:       slog.Default(),
		maxYAMLBytes: 256 * 1024,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Register attaches the draft routes to mux.
func (h *DraftHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/me/domain/draft", h.get)
	mux.HandleFunc("PUT /v1/me/domain/draft", h.put)
	mux.HandleFunc("DELETE /v1/me/domain/draft", h.delete)
	mux.HandleFunc("POST /v1/me/domain/draft/activate", h.activate)
}

// draftResponse is the body returned by GET / PUT on success.
// Mirrors validateResponse (the active-domain shape) so a client
// rendering the draft can use the same view code, plus an
// updated_at and a per-call issues list (drafts may be invalid).
type draftResponse struct {
	YAML      string `json:"yaml"`
	UpdatedAt int64  `json:"updated_at"`
	// Digest is what activating this draft signs (domain.DraftDigest of
	// the stored bytes), and PreparedBy who saved it, read from the row.
	Digest     string                  `json:"digest"`
	PreparedBy string                  `json:"prepared_by"`
	Parsed     *validateResponse       `json:"parsed,omitempty"`
	Issues     []validateIssueResponse `json:"issues,omitempty"`
	// Lines is what the person reads before signing this draft
	// (domainwords.Lines), in their language; LinesError says why there
	// are none. activate refuses a draft without lines in the activator's
	// language (422 draft_unworded), so what's signed is what was read.
	Lines      []string `json:"lines,omitempty"`
	LinesError string   `json:"lines_error,omitempty"`
}

// Why a draft has no lines (draftResponse.LinesError).
const (
	// linesUnworded: KIFF can't word every part of the draft truly
	// (domainwords.ErrUnworded), so it words none of it.
	linesUnworded = "unworded"
	// linesInvalid: the draft doesn't parse; its issues say why.
	linesInvalid = "invalid"
	// linesUnknown: KIFF couldn't read whether a domain is active, so it
	// can't say whether signing replaces it.
	linesUnknown = "unknown"
)

// domainHoldsNoTaf refuses a domain prepared for a taf. A taf's calls are all
// decided in the gateway's domain, by its Cards: a domain signed beside it is
// read for none of them, so "a refund only when it's paid" would hold nothing
// the person read. It comes back when a taf's calls are decided in it.
func domainHoldsNoTaf(w http.ResponseWriter) {
	writeJSON(w, http.StatusConflict, map[string]string{"error": "domain_holds_no_taf",
		"message": "a domain doesn't hold a taf's calls yet, so none is prepared for one. What the person wants held goes on the taf's Card"})
}

// draftLines are a parsed draft's lines in lang: who prepared it (from its
// row), and that signing replaces the active domain exactly when one is.
func (h *DraftHandler) draftLines(ctx context.Context, tenant string, yaml []byte, spec domain.Spec, by, lang string) ([]string, string) {
	// Signing replaces exactly the domain the draft names, when it is in
	// force (activate writes by the draft's own domain id); any other
	// domain stays as it is, so its presence alone isn't a replace.
	replaces := false
	id, _ := domain.DeriveStorageIdentity(yaml) // the id activate writes
	if _, err := h.source.LoadByDomain(ctx, tenant, id); err == nil {
		replaces = true
	} else if !errors.Is(err, domain.ErrDomainNotFound) {
		h.logger.ErrorContext(ctx, "draft: active domain unread for lines",
			slog.String("tenant", tenant),
			slog.String("err", err.Error()),
		)
		return nil, linesUnknown
	}
	lines, err := domainwords.Lines(spec, words.Lang(lang), domainwords.Context{
		PreparedBy: domainwords.PreparedBy(by),
		Replaces:   replaces,
	})
	if err != nil {
		return nil, linesUnworded
	}
	return lines, ""
}

// waiting is the tenant's draft, as the person can read, sign or finish it:
// ErrDraftNotFound for one Coach saved before it could save none, since signing
// it would hold nothing on their taf (domainHoldsNoTaf). Their own save
// replaces it.
func (h *DraftHandler) waiting(ctx context.Context, tenant string) (domain.TenantDraft, error) {
	td, err := h.drafts.Load(ctx, tenant)
	if err == nil && td.PreparedBy == domain.PreparedByCoach {
		return domain.TenantDraft{}, domain.ErrDraftNotFound
	}
	return td, err
}

// get returns the tenant's current draft YAML.
func (h *DraftHandler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requireIdentity(w, r)
	if !ok {
		return
	}

	td, err := h.waiting(r.Context(), id.Tenant)
	if err != nil {
		if errors.Is(err, domain.ErrDraftNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no draft"})
			return
		}
		h.logger.ErrorContext(r.Context(), "draft: load failed",
			slog.String("tenant", id.Tenant),
			slog.String("err", err.Error()),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "load draft failed"})
		return
	}
	resp := draftResponse{
		YAML:       string(td.YAML),
		UpdatedAt:  td.UpdatedAt,
		Digest:     domain.DraftDigest(td.YAML),
		PreparedBy: td.PreparedBy,
	}
	if parsed, perr := domain.ParseAndBuild(td.YAML, h.registry); perr == nil {
		summary := summaryFromParse(parsed, 0)
		resp.Parsed = &summary
		resp.Lines, resp.LinesError = h.draftLines(r.Context(), id.Tenant, td.YAML, parsed.Spec, td.PreparedBy, replyLanguage(r))
	} else {
		resp.Issues = issuesFromError(perr)
		resp.LinesError = linesInvalid
	}
	writeJSON(w, http.StatusOK, resp)
}

// put upserts the tenant's draft. Always saves; validation is
// best-effort and reported in the response.
func (h *DraftHandler) put(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requireIdentity(w, r)
	if !ok {
		return
	}

	// Coach prepares a domain for a taf, and a domain holds nothing on a taf's
	// calls (domainHoldsNoTaf), so it saves none.
	if auth.IsSetup(id) {
		domainHoldsNoTaf(w)
		return
	}
	// A standard domain by its slug (?template=): KIFF's catalogue YAML,
	// never the caller's.
	var yamlBytes []byte
	if _, bySlug := r.URL.Query()["template"]; bySlug {
		if yamlBytes, ok = templateDraft(w, r); !ok {
			return
		}
		filled, err := withAccountUnit(r.Context(), h.units, id.Tenant, yamlBytes)
		var unknown unitUnknown
		switch {
		case errors.As(err, &unknown):
			writeJSON(w, http.StatusConflict, map[string]string{"error": "account_unit_unknown", "reason": unknown.reason,
				"message": "this domain's amounts need the account's currency, and its connected money tools don't name exactly one counted in cents; nothing was saved"})
			return
		case err != nil:
			h.logger.ErrorContext(r.Context(), "draft: the account's unit couldn't be read", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account's money tools couldn't be read; try again"})
			return
		}
		yamlBytes = filled
	} else {
		if yamlBytes, ok = h.readYAMLBody(w, r); !ok {
			return
		}
	}

	// Who wrote it, from the caller and never a body: only the person's own
	// session is the person. An API key (a runtime key, an account key an app
	// or a script uses) saved what an app gave it: observed.
	by := domain.PreparedByPerson
	if id.APIKey {
		by = domain.PreparedByObserved
	}
	// A draft that would add a domain past the plan's cap is refused here
	// too, so no one reads and signs one that activate would refuse.
	if !h.withinCap(w, r, id.Tenant, yamlBytes) {
		return
	}
	if err := h.drafts.Save(r.Context(), id.Tenant, yamlBytes, by); err != nil {
		if errors.Is(err, domain.ErrPersonsDraft) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "persons_draft",
				"message": "the person has a domain draft of their own open; yours wasn't saved. Tell them, and ask whether to replace it"})
			return
		}
		h.logger.ErrorContext(r.Context(), "draft: save failed",
			slog.String("tenant", id.Tenant),
			slog.String("err", err.Error()),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "save draft failed"})
		return
	}

	resp := draftResponse{
		YAML:       string(yamlBytes),
		Digest:     domain.DraftDigest(yamlBytes),
		PreparedBy: by,
	}
	td, lerr := h.drafts.Load(r.Context(), id.Tenant)
	if lerr == nil {
		resp.UpdatedAt = td.UpdatedAt
	}
	if parsed, perr := domain.ParseAndBuild(yamlBytes, h.registry); perr == nil {
		summary := summaryFromParse(parsed, 0)
		resp.Parsed = &summary
		resp.Lines, resp.LinesError = h.draftLines(r.Context(), id.Tenant, yamlBytes, parsed.Spec, by, replyLanguage(r))
	} else {
		resp.Issues = issuesFromError(perr)
		resp.LinesError = linesInvalid
	}
	writeJSON(w, http.StatusOK, resp)
}

// delete discards the tenant's draft.
func (h *DraftHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requireIdentity(w, r)
	if !ok {
		return
	}
	if err := h.drafts.Delete(r.Context(), id.Tenant); err != nil {
		h.logger.ErrorContext(r.Context(), "draft: delete failed",
			slog.String("tenant", id.Tenant),
			slog.String("err", err.Error()),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "delete draft failed"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// activate promotes the draft to active. Validates one last time
// against the executor registry; if invalid, the draft stays put
// and the response carries the issues. On success: upsert the
// active row, delete the draft, reset the runtime cache.
//
// Transactional path (pool set): the upsert and delete share a
// single BEGIN/COMMIT so the resolver, which only reads the
// active table, never sees a missing-domain window.
//
// Non-transactional fallback (pool nil, used by in-memory tests):
// upsert active, then delete draft as separate calls. The
// resolver still sees no gap because the upsert lands first.
func (h *DraftHandler) activate(w http.ResponseWriter, r *http.Request) {
	id, ok := h.requireIdentity(w, r)
	if !ok {
		return
	}
	if !requireManagement(w, id) {
		return
	}
	// The person activates the draft they were shown: its digest, signed
	// with the request (PhoneSignedRules on a phone). A draft saved since,
	// by Coach or anyone, is refused, never activated.
	var body struct {
		Digest string `json:"digest"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || len(body.Digest) != 64 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "digest_required",
			"message": "activate names the draft it activates: {\"digest\": the draft's digest as GET /v1/me/domain/draft served it}"})
		return
	}

	td, err := h.waiting(r.Context(), id.Tenant)
	if err != nil {
		if errors.Is(err, domain.ErrDraftNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no draft to activate"})
			return
		}
		h.logger.ErrorContext(r.Context(), "draft: activate-load failed",
			slog.String("tenant", id.Tenant),
			slog.String("err", err.Error()),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "load draft failed"})
		return
	}

	if domain.DraftDigest(td.YAML) != body.Digest {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "draft_changed",
			"message": "the draft changed since it was shown; read it again and sign what it says now"})
		return
	}
	parsed, err := domain.ParseAndBuild(td.YAML, h.registry)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, validateErrorResponse{
			Error:  "draft fails validation; cannot activate",
			Issues: issuesFromError(err),
		})
		return
	}
	// The person signs only what they could read: a draft KIFF can't word
	// in the activator's language (a custom domain named in another, a name
	// missing, an amount with no unit) is refused, never activated unread.
	if _, why := h.draftLines(r.Context(), id.Tenant, td.YAML, parsed.Spec, td.PreparedBy, replyLanguage(r)); why != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "draft_unworded", "lines_error": why,
			"message": "KIFF can't word this draft in your language, so it can't be signed: a custom domain is read only by the names it gives in the signer's language, every state, action, parameter and role named"})
		return
	}

	// A signed draft that adds a domain beside those in force counts
	// against the plan's cap, as create does; one that rewrites a domain
	// in force adds nothing.
	if !h.withinCap(w, r, id.Tenant, td.YAML) {
		return
	}

	if !postureReadable(w, r, h.controls, h.logger, id.Tenant) {
		return
	}
	if err := h.commitActivate(r.Context(), id.Tenant, td.YAML); errors.Is(err, errDraftChanged) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "draft_changed",
			"message": "the draft changed since it was shown; read it again and sign what it says now"})
		return
	} else if errors.Is(err, errNoDefaultDomain) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no_default_domain",
			"message": "this account has domains in force and none is its default, so KIFF won't choose one; nothing was activated"})
		return
	} else if err != nil {
		h.logger.ErrorContext(r.Context(), "draft: activate failed",
			slog.String("tenant", id.Tenant),
			slog.String("err", err.Error()),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "activate draft failed"})
		return
	}

	if h.runtimes != nil {
		h.runtimes.ResetTenant(id.Tenant)
	}

	// Create a control record for this activation. Best-effort:
	// a failure here does not roll back the domain activation.
	// The control record is the product audit trail; the domain
	// is the runtime contract. They are independent concerns.
	if h.controls != nil {
		ctrl := NewControlFromParse(id.Tenant, id.Subject, parsed)
		if cerr := activateControl(r.Context(), h.controls, ctrl); cerr != nil {
			h.logger.WarnContext(r.Context(), "draft: create control record failed",
				slog.String("tenant", id.Tenant),
				slog.String("domain", parsed.Spec.Domain),
				slog.String("err", cerr.Error()),
			)
		}
	}

	// Read the new version of the row the signed bytes went to: the
	// draft's own domain, not the default (activate writes by domain id).
	version := 0
	signedID, _ := domain.DeriveStorageIdentity(td.YAML)
	if active, lerr := h.source.LoadByDomain(r.Context(), id.Tenant, signedID); lerr == nil {
		version = active.Version
	}

	h.logger.InfoContext(r.Context(), "draft: activated",
		slog.String("tenant", id.Tenant),
		slog.String("domain", parsed.Spec.Domain),
		slog.Int("version", version),
	)

	writeJSON(w, http.StatusOK, summaryFromParse(parsed, version))
}

// commitActivate runs the upsert + draft-delete. When pool is
// set, both happen in one transaction. Otherwise they run as
// separate calls (in-memory tests).
func (h *DraftHandler) commitActivate(ctx context.Context, tenantID string, yaml []byte) error {
	// The Source / DraftSource interfaces don't expose
	// transactions; the Postgres implementations write to
	// distinct tables, so the cleanest path is to run a tx
	// scoped to this handler when the pool is available.
	if h.pool != nil {
		return h.commitActivateTx(ctx, tenantID, yaml)
	}
	if err := h.activateByID(ctx, tenantID, yaml); err != nil {
		return err
	}
	return h.drafts.Delete(ctx, tenantID)
}

// activateByID writes the signed bytes to the domain they name and to no
// other: the default when it is that domain (or there is none yet), else
// that domain's own row, made beside the default when it isn't in force.
// Signing one domain never changes another; renaming the default is its
// own act, never a side effect of signing a different domain.
func (h *DraftHandler) activateByID(ctx context.Context, tenantID string, yaml []byte) error {
	id, _ := domain.DeriveStorageIdentity(yaml)
	def, err := h.source.Load(ctx, tenantID)
	switch {
	case errors.Is(err, domain.ErrDomainNotFound):
		return h.source.Save(ctx, tenantID, yaml)
	case err != nil:
		return err
	case def.IsDefault && def.DomainID == id:
		return h.source.Save(ctx, tenantID, yaml)
	}
	_, lerr := h.source.LoadByDomain(ctx, tenantID, id)
	switch {
	case lerr != nil && !errors.Is(lerr, domain.ErrDomainNotFound):
		return lerr
	case !def.IsDefault:
		// Domains in force, none the default (a gateway made by create on
		// an account with no domain): the signed domain becomes the
		// default, its own row promoted if it's among them; no other
		// row changes.
		if p, ok := h.source.(defaultPromoter); ok {
			return p.SaveAsDefault(ctx, tenantID, yaml)
		}
		return errNoDefaultDomain
	case lerr == nil:
		return h.source.UpdateByDomain(ctx, tenantID, id, yaml)
	}
	return h.source.Create(ctx, tenantID, yaml)
}

// defaultPromoter is a Source that can make the signed domain the default
// when none is, by its own domain_id, changing no other row.
type defaultPromoter interface {
	SaveAsDefault(ctx context.Context, tenantID string, yaml []byte) error
}

// errNoDefaultDomain is an activate KIFF can't write without choosing
// rows it wasn't asked to: refused, nothing written.
var errNoDefaultDomain = errors.New("domains in force, none the default")

// activateAsDefaultSQL makes the signed domain the default when the tenant
// has none: inserted, or its own row (by domain_id) updated and promoted.
// No default exists (the caller locked and found none), so the
// one-default index can't clash.
const activateAsDefaultSQL = `
	INSERT INTO ` + tenant.MetaSchema + `.tenant_domains AS td
		(tenant_id, domain_id, slug, yaml, version, is_default, created_at, updated_at)
	VALUES ($1, $2, $3, $4, 1, TRUE, NOW(), NOW())
	ON CONFLICT (tenant_id, domain_id) DO UPDATE
	SET yaml = EXCLUDED.yaml,
	    version = td.version + 1,
	    slug = EXCLUDED.slug,
	    is_default = TRUE,
	    updated_at = NOW()
`

// activateOtherSQL writes a signed domain that isn't the tenant's default
// to its own row: inserted beside the default, or updated in place by its
// domain_id. Never the default row (the caller checked).
const activateOtherSQL = `
	INSERT INTO ` + tenant.MetaSchema + `.tenant_domains AS td
		(tenant_id, domain_id, slug, yaml, version, is_default, created_at, updated_at)
	VALUES ($1, $2, $3, $4, 1, FALSE, NOW(), NOW())
	ON CONFLICT (tenant_id, domain_id) DO UPDATE
	SET yaml = EXCLUDED.yaml,
	    version = td.version + 1,
	    slug = EXCLUDED.slug,
	    updated_at = NOW()
	WHERE NOT td.is_default
`

// commitActivateTx runs the activate as a single Postgres
// transaction. The active-row upsert reuses
// domain.TenantDomainUpsertSQL — the same statement
// PostgresSource.Save runs on the legacy active-row path — so a
// future schema change only has to land in one place. The
// transaction also deletes the draft row, so the resolver
// (which reads only the active table) never sees a missing-domain
// window.
// errDraftChanged is an activate whose draft row changed after its digest
// was checked.
var errDraftChanged = errors.New("draft changed since it was read")

func (h *DraftHandler) commitActivateTx(ctx context.Context, tenantID string, yaml []byte) error {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The draft row, re-read under its lock: a save between the digest
	// check and here would otherwise be deleted unread, or the bytes
	// promoted wouldn't be the ones signed.
	var now []byte
	const lock = `SELECT yaml FROM ` + tenant.MetaSchema + `.tenant_domain_drafts WHERE tenant_id = $1 FOR UPDATE`
	if err := tx.QueryRow(ctx, lock, tenantID).Scan(&now); err != nil || !bytes.Equal(now, yaml) {
		return errDraftChanged
	}
	domainID, slug := domain.DeriveStorageIdentity(yaml)
	// The default row, locked: the signed bytes go to it only when it is
	// the domain they name, or there is none yet (activateByID's rule).
	write := domain.TenantDomainUpsertSQL
	var def string
	const lockDefault = `SELECT domain_id FROM ` + tenant.MetaSchema + `.tenant_domains WHERE tenant_id = $1 AND is_default FOR UPDATE`
	switch err := tx.QueryRow(ctx, lockDefault, tenantID).Scan(&def); {
	case errors.Is(err, pgx.ErrNoRows):
		// No default: the signed domain becomes it, its own row promoted
		// in place if it's already in force; no other row changes.
		write = activateAsDefaultSQL
	case err != nil:
		return err
	case def != domainID:
		write = activateOtherSQL
	}
	tag, err := tx.Exec(ctx, write, tenantID, domainID, slug, yaml)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errDraftChanged
	}

	// Only the row holding the bytes signed is deleted; any other is a
	// draft saved since, kept, and the activate is refused.
	const del = `DELETE FROM ` + tenant.MetaSchema + `.tenant_domain_drafts WHERE tenant_id = $1 AND yaml = $2`
	tag, err = tx.Exec(ctx, del, tenantID, yaml)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errDraftChanged
	}
	return tx.Commit(ctx)
}

func (h *DraftHandler) requireIdentity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return auth.Identity{}, false
	}
	if strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "identity has no tenant"})
		return auth.Identity{}, false
	}
	return id, true
}

func (h *DraftHandler) readYAMLBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	limit := h.maxYAMLBytes
	if limit <= 0 {
		limit = 256 * 1024
	}
	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()
	yamlBytes, err := io.ReadAll(body)
	if err != nil {
		var max *http.MaxBytesError
		if errors.As(err, &max) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
				"error": "yaml body exceeds limit",
			})
			return nil, false
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "could not read yaml body",
		})
		return nil, false
	}
	if len(strings.TrimSpace(string(yamlBytes))) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "yaml body is empty",
		})
		return nil, false
	}
	return yamlBytes, true
}

// codeDomainLimit names the plan-cap refusal for every reader (Coach, the
// dashboard, the apps), so each words it from the code, never the English.
const codeDomainLimit = "domain_limit_reached"

// withinCap answers whether yaml may come into force under the tenant's
// plan cap: a domain already in force always may (it adds nothing); a new
// one only below the cap. When it may not, it writes the refusal (403,
// code domain_limit_reached) and returns false.
func (h *DraftHandler) withinCap(w http.ResponseWriter, r *http.Request, tenantID string, yaml []byte) bool {
	if h.maxDomainsFor == nil {
		return true
	}
	max := h.maxDomainsFor(r.Context(), tenantID)
	if max <= 0 {
		return true
	}
	signed, _ := domain.DeriveStorageIdentity(yaml)
	existing, err := h.source.List(r.Context(), tenantID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "draft: list failed on the cap check", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "domain cap unread"})
		return false
	}
	if slices.ContainsFunc(existing, func(d domain.TenantDomain) bool { return d.DomainID == signed }) || len(existing) < max {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":       "domain limit reached for this plan; delete a domain or upgrade",
		"code":        codeDomainLimit,
		"max_domains": max,
		"count":       len(existing),
	})
	return false
}

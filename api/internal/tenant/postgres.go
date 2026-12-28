package tenant

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/onetx"
	"github.com/kiff/cloud/api/internal/pgschema"
)

// MetaSchema is the Postgres schema where the cloud's bookkeeping
// tables live (currently just `tenants`; api_keys, anchor records,
// and billing data join later). It is distinct from the per-tenant
// `kiff_t_<id>` schemas that hold framework-side data.
const MetaSchema = "cloud_meta"

//go:embed sql/cloud_meta.sql
var cloudMetaSQL string

// CloudMetaSQL returns the DDL that creates `cloud_meta` and its
// tables. Idempotent — every CREATE uses IF NOT EXISTS. Exposed so
// integration tests, demos, and the kiff-tenant CLI can apply the
// schema with a single call.
func CloudMetaSQL() string { return cloudMetaSQL }

// ApplyCloudMeta runs the bookkeeping DDL against the given pool.
// Idempotent. Call once at API startup.
func ApplyCloudMeta(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pgschema.Apply(ctx, pool, "tenant/cloud_meta", cloudMetaSQL); err != nil {
		return fmt.Errorf("apply cloud_meta schema: %w", err)
	}
	return nil
}

// PostgresStore is the production-grade Store. All queries are
// schema-qualified against MetaSchema so the pool's search_path
// does not need to point at cloud_meta.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore wraps the given pool. The caller is responsible
// for the pool's lifetime and for ApplyCloudMeta having been called.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// Create implements Store.
func (s *PostgresStore) Create(ctx context.Context, t Tenant) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.Status == "" {
		t.Status = StatusProvisioning
	}
	// Always persist a fresh salt at creation time; tests and
	// auto-provisioning paths leave RedactionSalt empty, and
	// callers that already have one (operator-led migrations,
	// rare) can pass it through unchanged.
	if len(t.RedactionSalt) == 0 {
		salt, err := NewRedactionSalt()
		if err != nil {
			return err
		}
		t.RedactionSalt = salt
	} else if len(t.RedactionSalt) != RedactionSaltSize {
		return fmt.Errorf("%w: redaction salt must be %d bytes (got %d)", ErrInvalidTenant, RedactionSaltSize, len(t.RedactionSalt))
	}
	meta, err := json.Marshal(t.Metadata)
	if err != nil {
		return fmt.Errorf("marshal metadata: %w", err)
	}

	const stmt = `
		INSERT INTO ` + MetaSchema + `.tenants
			(id, slug, display_name, status, created_at, provisioned_at, metadata, redaction_salt)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
	`
	_, err = s.pool.Exec(ctx, stmt,
		t.ID, t.Slug, t.DisplayName, string(t.Status), t.CreatedAt, t.ProvisionedAt, string(meta), t.RedactionSalt,
	)
	if err != nil {
		if isUniqueViolation(err, "tenants_slug_key") {
			return ErrDuplicateSlug
		}
		return fmt.Errorf("insert tenant: %w", err)
	}
	return nil
}

// Get implements Store.
func (s *PostgresStore) Get(ctx context.Context, id string) (Tenant, error) {
	const stmt = `
		SELECT id, slug, display_name, status, created_at, provisioned_at, metadata, redaction_salt
		FROM ` + MetaSchema + `.tenants
		WHERE id = $1
	`
	row := onetx.Of(ctx, s.pool).QueryRow(ctx, stmt, id)
	return scanTenant(row)
}

// GetBySlug implements Store.
func (s *PostgresStore) GetBySlug(ctx context.Context, slug string) (Tenant, error) {
	const stmt = `
		SELECT id, slug, display_name, status, created_at, provisioned_at, metadata, redaction_salt
		FROM ` + MetaSchema + `.tenants
		WHERE slug = $1 AND status NOT IN ('deleted', 'deleted_pending')
	`
	row := s.pool.QueryRow(ctx, stmt, slug)
	return scanTenant(row)
}

// List implements Store.
func (s *PostgresStore) List(ctx context.Context, filter ListFilter) ([]Tenant, error) {
	args := []any{}
	stmt := `
		SELECT id, slug, display_name, status, created_at, provisioned_at, metadata, redaction_salt
		FROM ` + MetaSchema + `.tenants
	`
	var where []string
	if filter.Status != "" {
		args = append(args, string(filter.Status))
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if filter.ID != "" {
		args = append(args, filter.ID)
		where = append(where, fmt.Sprintf("id = $%d", len(args)))
	}
	if filter.HasMetadata != "" {
		args = append(args, filter.HasMetadata)
		where = append(where, fmt.Sprintf("COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) ? $%d", len(args)))
	}
	if len(where) > 0 {
		stmt += " WHERE " + strings.Join(where, " AND ")
	}
	stmt += " ORDER BY created_at"

	rows, err := s.pool.Query(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	defer rows.Close()

	out := make([]Tenant, 0)
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetStatus implements Store.
func (s *PostgresStore) SetStatus(ctx context.Context, id string, status Status, provisionedAt *time.Time) error {
	return SetStatusQ(ctx, s.pool, id, status, provisionedAt)
}

// AddAIGoOn implements Store: one UPDATE sets the period and its count
// together, the count computed from the row as it is, so a failed write
// changes neither and concurrent go-ons both count.
func (s *PostgresStore) AddAIGoOn(ctx context.Context, id string, period time.Time) (int, error) {
	if strings.TrimSpace(id) == "" {
		return 0, ErrNotFound
	}
	const stmt = `
		UPDATE ` + MetaSchema + `.tenants
		SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object(
			$1::text, $3::text,
			$2::text, CASE WHEN metadata->>$1 = $3 THEN COALESCE((metadata->>$2)::int, 0) + 1 ELSE 1 END)
		WHERE id = $4
		RETURNING (metadata->>$2)::int
	`
	var n int
	err := s.pool.QueryRow(ctx, stmt, MetadataKeyAIGoOn, MetadataKeyAIGoOns, period.UTC().Format(time.RFC3339), id).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("add ai go-on: %w", err)
	}
	return n, nil
}

// RaiseSpendLimit implements Store: one conditional UPDATE, so of two
// raises from the same limit only one applies, and its record in the same
// transaction.
func (s *PostgresStore) RaiseSpendLimit(ctx context.Context, id string, from, to, unset int64, rec BillingChange) error {
	if strings.TrimSpace(id) == "" {
		return ErrNotFound
	}
	if err := rec.valid(); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("raise spend limit: %w", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE `+MetaSchema+`.tenants
		SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object($1::text, $3::bigint)
		WHERE id = $4 AND COALESCE((metadata->>$1)::bigint, $5::bigint) = $2::bigint`,
		MetadataKeySpendLimitCents, from, to, id, unset)
	if err != nil {
		return fmt.Errorf("raise spend limit: %w", err)
	}
	if tag.RowsAffected() == 1 {
		if err := insertBillingChange(ctx, tx, rec.stamped(id)); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("raise spend limit: %w", err)
		}
		return nil
	}
	_ = tx.Rollback(ctx)
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return ErrLimitChanged
}

// TurnVoiceIntoLimit implements Store: the account's row locked, the setting
// read under the lock, and the setting and its record written only when it
// changes, in one transaction.
func (s *PostgresStore) TurnVoiceIntoLimit(ctx context.Context, id string, on bool, rec BillingChange) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, ErrNotFound
	}
	rec.Kind = BillingChangeVoiceIntoLimit
	if err := rec.valid(); err != nil {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("turn voice into limit: %w", err)
	}
	defer tx.Rollback(ctx)
	var raw []byte
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb)->$1
		FROM `+MetaSchema+`.tenants WHERE id = $2 FOR UPDATE`, MetadataKeyVoiceIntoLimit, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("turn voice into limit: %w", err)
	}
	var stored any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &stored)
	}
	was := VoiceIntoLimitOf(Tenant{Metadata: map[string]any{MetadataKeyVoiceIntoLimit: stored}}).On
	if was == on {
		return false, nil
	}
	encoded, err := json.Marshal(VoiceIntoLimitValue(on, rec.By, rec.At))
	if err != nil {
		return false, fmt.Errorf("encode metadata value: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE `+MetaSchema+`.tenants
		SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object($1::text, $2::jsonb)
		WHERE id = $3`, MetadataKeyVoiceIntoLimit, string(encoded), id); err != nil {
		return false, fmt.Errorf("turn voice into limit: %w", err)
	}
	rec.Kind, rec.From, rec.To = BillingChangeVoiceIntoLimit, onOff(was), onOff(on)
	if err := insertBillingChange(ctx, tx, rec.stamped(id)); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("turn voice into limit: %w", err)
	}
	return true, nil
}

// MarkCreditsWarned implements Store: one conditional UPDATE, so a
// warning goes out once however many look at once.
func (s *PostgresStore) MarkCreditsWarned(ctx context.Context, id string, period time.Time, pct int) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, ErrNotFound
	}
	at := period.UTC().Format(time.RFC3339)
	tag, err := s.pool.Exec(ctx, `
		UPDATE `+MetaSchema+`.tenants
		SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object($1::text, $3::text, $2::text, $4::int)
		WHERE id = $5 AND NOT (COALESCE(metadata->>$1, '') = $3 AND COALESCE((metadata->>$2)::int, 0) >= $4)`,
		MetadataKeyCreditsWarnedPeriod, MetadataKeyCreditsWarnedPct, at, pct, id)
	if err != nil {
		return false, fmt.Errorf("mark credits warned: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	if _, err := s.Get(ctx, id); err != nil {
		return false, err
	}
	return false, nil
}

// SetMetadata implements Store. Merges one key into the existing
// metadata JSONB column so unrelated keys are preserved. Passing
// value=nil deletes the key. The query is parameterized; both key
// and value are bound through pgx's parameter substitution to
// keep operator strings out of the SQL text.
//
// The NULLIF(metadata, 'null'::jsonb) guard matters: a freshly
// created tenant whose Metadata map was nil is stored as the JSON
// value `null` (not SQL NULL), and plain COALESCE does not catch it.
// `'null'::jsonb || {...}` yields a JSON *array*, and `'null'::jsonb
// - key` errors on a scalar — either way the metadata is corrupted.
// Coercing jsonb-null to '{}' first keeps the merge/delete object-safe.
func (s *PostgresStore) SetMetadata(ctx context.Context, id, key string, value any) error {
	if strings.TrimSpace(id) == "" {
		return ErrNotFound
	}
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("tenant: SetMetadata requires a non-empty key")
	}
	if value == nil {
		const stmt = `
			UPDATE ` + MetaSchema + `.tenants
			SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) - $1
			WHERE id = $2
		`
		tag, err := s.pool.Exec(ctx, stmt, key, id)
		if err != nil {
			return fmt.Errorf("delete tenant metadata key: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode metadata value: %w", err)
	}
	const stmt = `
		UPDATE ` + MetaSchema + `.tenants
		SET metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object($1::text, $2::jsonb)
		WHERE id = $3
	`
	tag, err := s.pool.Exec(ctx, stmt, key, string(encoded), id)
	if err != nil {
		return fmt.Errorf("set tenant metadata: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete implements Store.
func (s *PostgresStore) Delete(ctx context.Context, id string) error {
	const stmt = `DELETE FROM ` + MetaSchema + `.tenants WHERE id = $1`
	tag, err := s.pool.Exec(ctx, stmt, id)
	if err != nil {
		return fmt.Errorf("delete tenant: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// NullRedactionSalt implements Store. Zeroes the stored salt so
// historical on-chain hashes for this tenant are permanently
// unreconstructable. Called by Deprovision after the schema is
// dropped. Idempotent — nulling an already-null salt is a no-op.
func (s *PostgresStore) NullRedactionSalt(ctx context.Context, id string) error {
	const stmt = `UPDATE ` + MetaSchema + `.tenants SET redaction_salt = NULL WHERE id = $1`
	tag, err := s.pool.Exec(ctx, stmt, id)
	if err != nil {
		return fmt.Errorf("null redaction salt: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// scanTenant abstracts row scanning so QueryRow and Query share
// columns. The interface accepts both *pgx.Row and pgx.Rows because
// they share Scan.
type scannable interface {
	Scan(dest ...any) error
}

func scanTenant(row scannable) (Tenant, error) {
	var (
		t           Tenant
		statusText  string
		provisioned *time.Time
		metaBytes   []byte
		salt        []byte
	)
	err := row.Scan(&t.ID, &t.Slug, &t.DisplayName, &statusText, &t.CreatedAt, &provisioned, &metaBytes, &salt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Tenant{}, ErrNotFound
		}
		return Tenant{}, fmt.Errorf("scan tenant: %w", err)
	}
	t.Status = Status(statusText)
	t.ProvisionedAt = provisioned
	if len(metaBytes) > 0 {
		var meta map[string]any
		if err := json.Unmarshal(metaBytes, &meta); err != nil {
			return Tenant{}, fmt.Errorf("decode metadata: %w", err)
		}
		t.Metadata = meta
	}
	// salt is nil for legacy rows pending backfill; pass through
	// unchanged so callers can use Tenant.HasRedactionSalt.
	t.RedactionSalt = salt
	return t, nil
}

// isUniqueViolation reports whether err is a Postgres unique-constraint
// violation on the named constraint. Used by Create to translate the
// driver error into ErrDuplicateSlug.
func isUniqueViolation(err error, constraint string) bool {
	type pgErrCode interface {
		SQLState() string
	}
	type pgErrName interface {
		ConstraintName() string
	}
	var coder pgErrCode
	if !errors.As(err, &coder) || coder.SQLState() != "23505" {
		return false
	}
	if namer, ok := err.(pgErrName); ok {
		return namer.ConstraintName() == constraint
	}
	return constraint == "" || true
}

// StampErasing implements ErasingStamper: erasing_at is set only while the
// account is still deleted_pending, in the one UPDATE, so it serializes with
// the restore's (SetStatusFromQ refuses an account being erased).
func (s *PostgresStore) StampErasing(ctx context.Context, id string, at time.Time) error {
	const stmt = `
		UPDATE ` + MetaSchema + `.tenants
		SET metadata = jsonb_set(COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb), '{` + MetadataKeyErasingAt + `}', to_jsonb($1::text))
		WHERE id = $2 AND status = $3
	`
	tag, err := s.pool.Exec(ctx, stmt, at.UTC().Format(time.RFC3339), id, string(StatusDeletedPending))
	if err != nil {
		return fmt.Errorf("stamp erasing_at: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrStatusChanged
	}
	return nil
}

// RestoreByLink implements LinkRestorer in one UPDATE: the status, the
// deletion's origin, the erase, the window and the link's hash are all
// checked under the row's lock, and the hash goes with the status change,
// so two clicks at once restore once and the sweep's erasing stamp and a
// restore never both win (StampErasing needs deleted_pending).
func (s *PostgresStore) RestoreByLink(ctx context.Context, id, hash string, now time.Time) error {
	const stmt = `
		UPDATE ` + MetaSchema + `.tenants
		SET status = $1,
		    metadata = COALESCE(NULLIF(metadata, 'null'::jsonb), '{}'::jsonb) - '` + MetadataKeyRestoreLink + `'
		WHERE id = $2 AND status = $3
		  AND metadata->>'` + MetadataKeyRestoreLink + `' = $4
		  AND metadata->>'` + MetadataKeyDeletedVia + `' = $5
		  AND NOT (metadata ? '` + MetadataKeyErasingAt + `')
		  AND NOT (metadata ? '` + MetadataKeyDeleteIntent + `')
		  AND (metadata->>'` + MetadataKeyGraceWindowEnds + `')::timestamptz > $6
	`
	if hash == "" {
		return ErrRestoreRefused
	}
	tag, err := s.pool.Exec(ctx, stmt, string(StatusActive), id, string(StatusDeletedPending), hash, DeletedViaWeb, now.UTC())
	if err != nil {
		return fmt.Errorf("restore by link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRestoreRefused
	}
	return nil
}

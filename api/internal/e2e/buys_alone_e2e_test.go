package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const firstCase = "pc_first"

// boughtBefore keeps a purchase tenantID's owner approved themselves at site, and the bank's word that it was charged: a Card
// buys by itself only at a shop it knows so.
func boughtBefore(t *testing.T, pool *pgxpool.Pool, tenantID, site string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `WITH k AS (INSERT INTO purchase.cases (tenant_id, case_id, version, digest, body, state, card_id, currency, max_amount, decided, decided_at, approved_once, outcome, created_at, updated_at)
			VALUES ($1, $2, 1, 'sha256:first', jsonb_build_object('merchant', jsonb_build_object('site', $3::text)), 'done', 'card_first', 'EUR', 100, '{"decided_by":"owner"}', now() - interval '30 days', true, 'ordered', now() - interval '30 days', now() - interval '30 days') RETURNING tenant_id)
		INSERT INTO purchase.card_events (event_id, tenant_id, case_id, version, card, kind, authorization_id, amount, at)
			SELECT 'evt_first_' || tenant_id, tenant_id, $2, 1, 'ic_first', 'capture', 'iauth_first', 100, now() - interval '30 days' FROM k`, tenantID, firstCase, site); err != nil {
		t.Fatal(err)
	}
}

// issueBuyingAlone puts card, whose purchase rule buys within its limits without asking, in force as one signed before KIFF
// refused such a Card: its owner signs it asking each time, and its mode is then written where it's stored. What such a Card
// does is still held here, and that none is signed now is held on the way.
func issueBuyingAlone(t *testing.T, pool *pgxpool.Pool, api, owner, tenantID string, card any) (int, map[string]any) {
	t.Helper()
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusBadRequest {
		t.Fatalf("a Card that buys without asking: %d %v, want it refused", code, out)
	}
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	var asking map[string]any
	if err := json.Unmarshal(bytes.Replace(raw, []byte(`"within_limits"`), []byte(`"ask_each_time"`), 1), &asking); err != nil {
		t.Fatal(err)
	}
	code, out := issueCard(t, api, owner, tenantID, asking)
	if code != http.StatusCreated && code != http.StatusOK {
		return code, out
	}
	tag, err := pool.Exec(context.Background(), `UPDATE cloud_meta.mandates SET grants = replace(grants::text, '"ask_each_time"', '"within_limits"')::jsonb
		WHERE tenant_id = $1 AND id = $2 AND grants::text LIKE '%"ask_each_time"%'`, tenantID, asking["id"])
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("the Card's mode as it was signed before: %d rows, %v", tag.RowsAffected(), err)
	}
	return code, out
}

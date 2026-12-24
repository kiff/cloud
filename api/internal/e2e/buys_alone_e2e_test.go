package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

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

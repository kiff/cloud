package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// changeCard is titleCard sent as a change made from revision rev.
func changeCard(id string, limit int, rev int64) map[string]any {
	b := titleCard(id, "")
	b["aggregates"] = []map[string]any{{"quantity": "sum(amount)", "limit": limit, "window": "calendar_day"}}
	b["expected_revision"] = rev
	return b
}

// listedCard reads one Card's revision and changeable from GET /v1/me/mandates.
func listedCard(t *testing.T, mux *http.ServeMux, id string) (int64, bool) {
	t.Helper()
	rr := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates", nil)
	var body struct {
		Mandates []struct {
			ID         string `json:"id"`
			Revision   *int64 `json:"revision"`
			Changeable *bool  `json:"changeable"`
		} `json:"mandates"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode list: %v body=%s", err, rr.Body.String())
	}
	for _, m := range body.Mandates {
		if m.ID == id {
			if m.Revision == nil || m.Changeable == nil {
				t.Fatalf("the Card view must serve revision and changeable: %s", rr.Body.String())
			}
			return *m.Revision, *m.Changeable
		}
	}
	t.Fatalf("Card %s not listed: %s", id, rr.Body.String())
	return 0, false
}

func revisionsOf(t *testing.T, store *mandate.MemoryStore, id string) int {
	t.Helper()
	revs, err := store.Revisions(context.Background(), "t1", id)
	if err != nil {
		t.Fatal(err)
	}
	return len(revs)
}

func changeRefused(t *testing.T, mux *http.ServeMux, body map[string]any, code string) {
	t.Helper()
	rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", body)
	if rr.Code != http.StatusPreconditionFailed {
		t.Fatalf("status = %d, want 412 (%s): %s", rr.Code, code, rr.Body.String())
	}
	var got struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if got.Code != code {
		t.Fatalf("code = %q, want %q: %s", got.Code, code, rr.Body.String())
	}
}

// A change made from the revision KIFF serves is issued, and the Card's
// revision moves on; KIFF serves both what to send back and whether the
// Card can still be changed.
func TestACardChangeFromItsCurrentRevisionIsIssued(t *testing.T) {
	mux, store := titleServer(t)
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 500000, 0)); rr.Code != http.StatusCreated {
		t.Fatalf("a new Card from revision 0: status = %d: %s", rr.Code, rr.Body.String())
	}
	rev, changeable := listedCard(t, mux, "card-a")
	if rev != 1 || !changeable {
		t.Fatalf("after one issue: revision %d changeable %v, want 1 true", rev, changeable)
	}
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 400000, rev)); rr.Code != http.StatusCreated {
		t.Fatalf("a change from the current revision: status = %d: %s", rr.Code, rr.Body.String())
	}
	if rev, _ := listedCard(t, mux, "card-a"); rev != 2 || revisionsOf(t, store, "card-a") != 2 {
		t.Fatalf("revision after the change = %d, want 2", rev)
	}
}

// A change made from a revision the Card has moved on from is refused,
// and nothing is written: it would overwrite terms nobody reviewed with it.
func TestACardChangeFromAStaleRevisionIsRefused(t *testing.T) {
	mux, store := titleServer(t)
	doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 500000, 0))
	doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 400000, 1))
	changeRefused(t, mux, changeCard("card-a", 300000, 1), "card_revised")
	// A "new Card" that already exists is a stale read too.
	changeRefused(t, mux, changeCard("card-a", 300000, 0), "card_revised")
	if n := revisionsOf(t, store, "card-a"); n != 2 {
		t.Fatalf("a refused change wrote a revision: %d, want 2", n)
	}
}

// A revoke writes no revision, so the revision alone can't catch one: a
// change to a revoked, archived or ended Card is refused on its own, and
// KIFF serves it as not changeable.
func TestACardChangeToACardNoLongerInForceIsRefused(t *testing.T) {
	for name, end := range map[string]func(*mandate.MemoryStore){
		"revoked": func(s *mandate.MemoryStore) {
			if err := s.Revoke(context.Background(), "t1", "card-a", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
		},
		"archived": func(s *mandate.MemoryStore) {
			_ = s.Revoke(context.Background(), "t1", "card-a", time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC))
			if err := s.Archive(context.Background(), "t1", "card-a", time.Date(2026, 9, 12, 11, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			mux, store := titleServer(t)
			doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 500000, 0))
			end(store)
			rev, changeable := listedCard(t, mux, "card-a")
			if changeable {
				t.Fatalf("a %s Card is served as changeable", name)
			}
			changeRefused(t, mux, changeCard("card-a", 400000, rev), "card_not_changeable")
			if n := revisionsOf(t, store, "card-a"); n != 1 {
				t.Fatalf("a refused change wrote a revision: %d, want 1", n)
			}
		})
	}
}

// Without expected_revision a change is issued as before: the field is
// optional until every client sends it.
func TestACardChangeWithoutExpectedRevisionIsIssuedAsBefore(t *testing.T) {
	mux, _ := titleServer(t)
	doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", titleCard("card-a", ""))
	doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", titleCard("card-a", ""))
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", titleCard("card-a", "")); rr.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-b", 1, -1)); rr.Code != http.StatusBadRequest {
		t.Fatalf("a negative expected_revision: status = %d, want 400", rr.Code)
	}
}

// A change keeps what the owner already set for the Card's time: a revoke
// set for later still lands, and a start the body leaves out is the
// Card's own, so a change never cancels a revoke or starts a Card early.
func TestACardChangeKeepsAScheduledRevokeAndTheStart(t *testing.T) {
	mux, store := titleServer(t)
	starts := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	first := changeCard("card-a", 500000, 0)
	first["valid_from"] = starts
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", first); rr.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
	revokes := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	if err := store.Revoke(context.Background(), "t1", "card-a", revokes); err != nil {
		t.Fatal(err)
	}
	rev, changeable := listedCard(t, mux, "card-a")
	if !changeable {
		t.Fatal("a Card that starts later, revoked for later still, must be changeable")
	}
	if rr := doApproved(t, mux, owner(), http.MethodPost, "/v1/me/mandates", changeCard("card-a", 400000, rev)); rr.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
	ms, _ := store.List(context.Background(), "t1")
	if len(ms) != 1 || ms[0].RevokedAt == nil || !ms[0].RevokedAt.Equal(revokes) {
		t.Fatalf("the change cancelled the revoke set for later: %+v", ms[0].RevokedAt)
	}
	if !ms[0].ValidFrom.Equal(starts) {
		t.Fatalf("the change moved the Card's start to %v, want %v", ms[0].ValidFrom, starts)
	}
}

package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The outcomes reader the API is wired with reads a case's pay as its case says, and keeps every other read the
// handlers find on it by assertion: a held call's arguments (the sealed-fill check, the hold list), its evidence and
// what the gateway verified. A wrapper once hid them, and every hold read as arguments unavailable and not sealed.
func TestTheWiredOutcomesReaderKeepsEveryRead(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	r := toolOutcomes(routerDeps{pool: pool})
	if _, ok := r.(purchase.PostgresPayOutcomes); !ok {
		t.Fatalf("wired %T, not the pay-aware reader", r)
	}
	if _, ok := r.(tooloutcome.ArgumentsReader); !ok {
		t.Fatal("no Arguments: a sealed fill would read as an ordinary hold")
	}
	if _, ok := r.(tooloutcome.MadeReader); !ok {
		t.Fatal("no reads of what was made before: a held call names a record and says nothing of it")
	}
	if _, ok := r.(tooloutcome.EvidenceReader); !ok {
		t.Fatal("no evidence reads")
	}
	if _, ok := r.(tooloutcome.VerifiedReader); !ok {
		t.Fatal("no verified reads")
	}
	if toolOutcomes(routerDeps{}) != nil {
		t.Fatal("no database, yet a reader")
	}
}

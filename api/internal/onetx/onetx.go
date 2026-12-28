// Package onetx has what's read inside a transaction read on that transaction's own connection.
//
// A transaction keeps one connection of its pool. A store that's asked for something meanwhile, and goes to the same pool for it,
// takes a second one: as many of those at once as the pool has connections wait for each other, and every other call with them. So
// whoever runs somebody else's code inside a transaction hands it a context that carries it (With), and a store asks for what to
// read on (Of): that transaction, or its pool where there's none.
package onetx

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is what a store reads and writes on: a pool, or a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type key struct{}

type carried struct {
	pool *pgxpool.Pool
	tx   pgx.Tx
}

// With is ctx with tx, a transaction of pool's, for as long as tx is open. One goroutine at a time reads on it, as on any
// transaction.
func With(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, key{}, carried{pool, tx})
}

// Of is what to read on: the transaction of pool's that ctx carries, or pool. One of another pool's is never answered.
func Of(ctx context.Context, pool *pgxpool.Pool) Querier {
	if c, ok := ctx.Value(key{}).(carried); ok && c.pool == pool {
		return c.tx
	}
	return pool
}

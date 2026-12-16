// Package indexer stores complete, contiguous factory log ranges.
package indexer

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/lib/pq"
	"github.com/mush0n/token-dna/internal/discovery"
)

//go:embed schema.sql
var schema string

type Checkpoint struct {
	First, Next, Ordinal uint64
	Hash                 string
}

func Open() (*sql.DB, error) {
	dsn := os.Getenv("TOKENDNA_DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("set TOKENDNA_DATABASE_URL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL configuration")
	}
	db.SetMaxOpenConns(2)
	db.SetConnMaxLifetime(10 * time.Minute)
	return db, nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkpoint(ctx context.Context, db queryer, scope string) (Checkpoint, error) {
	var cp Checkpoint
	err := db.QueryRowContext(ctx, "SELECT first_block,next_block,last_hash,last_ordinal FROM td_pair_checkpoint WHERE scope=$1", scope).Scan(&cp.First, &cp.Next, &cp.Hash, &cp.Ordinal)
	return cp, err
}

// The advisory lock serializes writers for one chain/factory namespace.
// Compare-and-swap rejects a concurrent writer with a stale cursor.
func commit(ctx context.Context, db *sql.DB, scope string, before, after Checkpoint, rows []discovery.Created) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", scope); err != nil {
		return err
	}
	current, err := checkpoint(ctx, tx, scope)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if current != before {
		return errors.New("checkpoint changed concurrently; resume")
	}
	if len(rows) > 0 {
		stmt, err := tx.PrepareContext(ctx, pq.CopyIn("td_pairs", "scope", "pair", "token0", "token1", "created_block", "block_hash", "ordinal"))
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			if _, err = stmt.ExecContext(ctx, scope, r.Pair, r.Token0, r.Token1, int64(r.Block), r.Hash, int64(r.Ordinal)); err != nil {
				return err
			}
		}
		if _, err = stmt.ExecContext(ctx); err != nil {
			return err
		}
		if err = stmt.Close(); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO td_pair_checkpoint(scope,first_block,next_block,last_hash,last_ordinal) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(scope) DO UPDATE SET next_block=excluded.next_block,last_hash=excluded.last_hash,last_ordinal=excluded.last_ordinal,updated_at=now()`, scope, after.First, after.Next, after.Hash, after.Ordinal)
	if err != nil {
		return err
	}
	return tx.Commit()
}

type Coverage struct {
	Status         string
	First, Through uint64
	Truncated      bool
}

// Lookup uses both token indexes and a consistent database snapshot. Refuse
// another fork's checkpoint rather than silently trusting stale rows.
func Lookup(ctx context.Context, call discovery.Call, scope, token string, end uint64) ([]discovery.Event, Coverage) {
	c := Coverage{Status: "UNAVAILABLE"}
	db, err := Open()
	if err != nil {
		return nil, c
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, c
	}
	defer tx.Rollback()
	cp, err := checkpoint(ctx, tx, scope)
	if err != nil {
		return nil, c
	}
	c.First, c.Through = cp.First, cp.Next-1
	h, err := header(ctx, call, c.Through)
	if err != nil {
		return nil, c
	}
	if h != cp.Hash {
		c.Status = "HASH_MISMATCH"
		return nil, c
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN token0=$2 THEN token1 ELSE token0 END,pair,created_block
 FROM td_pairs WHERE scope=$1 AND (token0=$2 OR token1=$2) AND created_block<=$3
 ORDER BY created_block DESC,ordinal DESC LIMIT 49`, scope, token, end)
	if err != nil {
		return nil, c
	}
	defer rows.Close()
	var result []discovery.Event
	for rows.Next() {
		var e discovery.Event
		if rows.Scan(&e.Quote, &e.Pair, &e.Block) != nil {
			return nil, c
		}
		result = append(result, e)
	}
	if rows.Err() != nil {
		return nil, c
	}
	c.Status = "READY"
	if len(result) > 48 {
		c.Truncated = true
		result = result[:48]
	}
	return result, c
}

func Scope(factory string) string {
	return fmt.Sprintf("56/%s/%s", factory, os.Getenv("TOKENDNA_INDEX_NAMESPACE"))
}

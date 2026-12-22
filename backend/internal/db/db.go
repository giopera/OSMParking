// Package db holds the database helpers: connection, schema migration and the
// kv_state checkpoint store.
package db

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schemaSQL string

// Querier is what both a pool and a transaction offer.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Connect opens a pool, waiting for the database to come up (e.g. after a reboot).
func Connect(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = maxConns
	// A database that is down must answer 503 quickly.
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	for delay := time.Second; ; delay = min(delay*2, 30*time.Second) {
		if err = pool.Ping(ctx); err == nil {
			return pool, nil
		}
		slog.Warn("database not ready, retrying", "err", err, "in", delay)
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// Migrate runs the idempotent schema.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialise concurrent migrations (api and worker starting together).
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(4245)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schemaSQL)
		return err
	})
}

// GetState decodes a kv_state value into v. It returns false when the key does not exist.
func GetState(ctx context.Context, q Querier, key string, v any) (bool, error) {
	var raw []byte
	err := q.QueryRow(ctx, "SELECT value FROM kv_state WHERE key = $1", key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

// SetState upserts a kv_state value.
func SetState(ctx context.Context, q Querier, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO kv_state (key, value, updated_at) VALUES ($1, $2::jsonb, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, string(b))
	return err
}

// DeleteState removes a kv_state key.
func DeleteState(ctx context.Context, q Querier, key string) error {
	_, err := q.Exec(ctx, "DELETE FROM kv_state WHERE key = $1", key)
	return err
}

// IsUnavailable reports errors caused by the database being unreachable
// (as opposed to a bad query).
func IsUnavailable(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && len(pgErr.Code) == 5 {
		// Class 08: connection exception; 57P: operator intervention (shutdown).
		return pgErr.Code[:2] == "08" || pgErr.Code[:3] == "57P"
	}
	var connErr *pgconn.ConnectError
	return errors.As(err, &connErr) || pgconn.Timeout(err)
}

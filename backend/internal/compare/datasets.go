// Package compare keeps the places of the towns' open data in the database and
// compares them with the parkings of OpenStreetMap.
package compare

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/opendata"
)

const (
	readEvery  = 24 * time.Hour
	retryEvery = time.Hour
)

// Read reads the datasets that are due, one or all of them. A dataset that
// cannot be read keeps its places, and its error goes in the table `dataset`:
// the others, and the map, are not affected.
func Read(ctx context.Context, pool *pgxpool.Pool, userAgent string, all bool) error {
	type state struct {
		hash, failure *string
		tried         time.Time
	}
	states := map[string]state{}
	rows, err := pool.Query(ctx, "SELECT key, hash, error, tried_at FROM dataset")
	if err != nil {
		return err
	}
	var key string
	var st state
	if _, err := pgx.ForEachRow(rows, []any{&key, &st.hash, &st.failure, &st.tried}, func() error {
		states[key] = st
		return nil
	}); err != nil {
		return err
	}
	for key := range states {
		if opendata.ByKey(key) == nil { // no longer in the list
			if err := drop(ctx, pool, key); err != nil {
				return err
			}
		}
	}
	for i := range opendata.Sources {
		s := &opendata.Sources[i]
		st, known := states[s.Key]
		every := readEvery
		if st.failure != nil {
			every = retryEvery
		}
		outdated := st.hash != nil && !opendata.Current(*st.hash)
		if known && time.Since(st.tried) < every && !(outdated && st.failure == nil) {
			continue
		}
		if err := read(ctx, pool, s, userAgent, st.hash); err != nil {
			return err
		}
		if !all {
			return nil
		}
	}
	return nil
}

func read(ctx context.Context, pool *pgxpool.Pool, s *opendata.Source, userAgent string, old *string) error {
	places, hash, err := s.Fetch(ctx, http.DefaultClient, userAgent)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && (old == nil || *old != hash) {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store(ctx, tx, s, places, hash) })
		if db.IsUnavailable(err) {
			return err
		}
	}
	if err != nil {
		slog.Warn("dataset not read", "dataset", s.Key, "err", err)
		_, err = pool.Exec(ctx, `INSERT INTO dataset (key, tried_at, error) VALUES ($1, now(), $2)
			ON CONFLICT (key) DO UPDATE SET tried_at = now(), error = EXCLUDED.error`, s.Key, err.Error())
		return err
	}
	_, err = pool.Exec(ctx, "UPDATE dataset SET tried_at = now(), read_at = now(), error = NULL WHERE key = $1", s.Key)
	return err
}

// store replaces the places of a dataset.
func store(ctx context.Context, tx pgx.Tx, s *opendata.Source, places []opendata.Place, hash string) error {
	var before int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM place WHERE source = $1 AND match <> $2", s.Key, OSMOnly).Scan(&before); err != nil {
		return err
	}
	if len(places) < before/2 {
		return fmt.Errorf("only %d places, there were %d: kept the old ones", len(places), before)
	}
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE new_place (ref text, x float8, y float8, capacity int, mixed boolean,
		name text, address text, facts jsonb) ON COMMIT DROP`); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"new_place"},
		[]string{"ref", "x", "y", "capacity", "mixed", "name", "address", "facts"},
		pgx.CopyFromSlice(len(places), func(i int) ([]any, error) {
			p := places[i]
			facts, err := json.Marshal(p.Facts)
			return []any{p.Ref, p.X, p.Y, p.Capacity, p.Mixed, p.Name, p.Address, string(facts)}, err
		})); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM place WHERE source = $1", s.Key); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO place (source, ref, kind, geom, capacity, mixed, name, address, facts, match, spaces)
		SELECT $1, ref, $2, ST_Transform(ST_SetSRID(ST_MakePoint(x, y), $3::int), 4326), NULLIF(capacity, 0), mixed, name, address, facts, $4, $5
		FROM new_place`, s.Key, int16(s.Kind), s.EPSG(), Pending, NoSpaces); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO dataset (key, hash, tried_at, changed_at) VALUES ($1, $2, now(), now())
		ON CONFLICT (key) DO UPDATE SET hash = EXCLUDED.hash, changed_at = now()`, s.Key, hash); err != nil {
		return err
	}
	slog.Info("dataset read", "dataset", s.Key, "places", len(places), "before", before)
	return nil
}

func drop(ctx context.Context, pool *pgxpool.Pool, key string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM place WHERE source = $1", key); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM dataset WHERE key = $1", key); err != nil {
			return err
		}
		// Compare again, for a new generation.
		_, err := tx.Exec(ctx, `UPDATE kv_state SET value = value || '{"model": 0}' WHERE key = 'compare'`)
		return err
	})
}

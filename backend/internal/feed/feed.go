// Package feed follows the OSM parkings kept by the OSM updater
// (github.com/giopera/osm-updater, on the same Docker network). It asks the
// updater to track them, and copies what the map needs from the view
// osm_feeds.<OSM_FEED_NAME> to the table `parking`.
package feed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

// View is the quoted name of the feed's view.
func View(cfg *config.Config) string {
	return pgx.Identifier{"osm_feeds", cfg.FeedName}.Sanitize()
}

// Register creates (or confirms) the subscription with the updater's control
// API. Idempotent.
func Register(ctx context.Context, cfg *config.Config) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := json.Marshal(map[string]any{"filters": parking.Filters,
		"description": "Parking viewer: OSM parkings, their capacity and reserved spaces"})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, cfg.UpdaterURL+"/v1/subscriptions/"+cfg.FeedName, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", cfg.UserAgent)
	if cfg.UpdaterToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.UpdaterToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("updater: HTTP %d: %.300s", resp.StatusCode, b)
	}
	var sub struct{ View, Status string }
	if err := json.Unmarshal(b, &sub); err != nil {
		return err
	}
	slog.Info("OSM feed registered with the updater", "view", sub.View, "status", sub.Status)
	return nil
}

// State is what the updater says about the feed (kv_state "osm").
type State struct {
	Feed        string          `json:"feed"`
	Status      string          `json:"feed_status"` // backfill, catching_up or ready
	DataVersion int64           `json:"data_version"`
	Timestamp   string          `json:"data_timestamp"` // OSM data replicated up to
	Source      string          `json:"source"`
	Sequence    json.RawMessage `json:"sequence"`
}

// ReadState reads the feed's state from the updater's tables; nil if the feed
// is not registered yet.
func ReadState(ctx context.Context, q db.Querier, cfg *config.Config) (*State, error) {
	s := &State{Feed: "osm_feeds." + cfg.FeedName}
	err := q.QueryRow(ctx, "SELECT status, data_version FROM osmu.subscription WHERE name = $1", cfg.FeedName).
		Scan(&s.Status, &s.DataVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = q.QueryRow(ctx, "SELECT value FROM osmu.state WHERE key = 'replication'").Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var rep struct {
		Timestamp, Source string
		Sequence          json.RawMessage
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, err
	}
	s.Timestamp, s.Source, s.Sequence = rep.Timestamp, rep.Source, rep.Sequence
	return s, nil
}

// Data describes the content of the table `parking` (kv_state "data").
type Data struct {
	Generation   int       `json:"generation"` // grows with every change
	Objects      int       `json:"objects"`
	BuiltAt      time.Time `json:"built_at"`
	DataVersion  int64     `json:"data_version"`  // of the feed
	OSMTimestamp string    `json:"osm_timestamp"` // OSM data it reflects
	Model        int       `json:"model"`
}

// Sync brings the table `parking` in line with the feed: only the rows that
// changed are read and written, in one transaction. It returns whether
// anything changed.
func Sync(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) (bool, error) {
	view := View(cfg)
	changed := false
	start := time.Now()
	// One snapshot for the feed, its version and the table.
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var data Data
		if _, err := db.GetState(ctx, tx, "data", &data); err != nil {
			return err
		}
		st, err := ReadState(ctx, tx, cfg)
		if err != nil {
			return err
		}
		if st == nil || st.Status != "ready" {
			return nil // never show a partial import
		}

		rows, err := tx.Query(ctx, `
			SELECT f.osm_type::text, f.osm_id, f.tags, ST_X(f.point), ST_Y(f.point), f.updated_at
			FROM `+view+` f LEFT JOIN parking p USING (osm_type, osm_id)
			WHERE $1 OR p.osm_id IS NULL OR p.feed_at <> f.updated_at`, data.Model != parking.ModelVersion)
		if err != nil {
			return err
		}
		var put [][]any
		var hide [][]any // in the feed, but not something the map shows
		var (
			typ  string
			id   int64
			x, y float64
			at   time.Time
		)
		var tags map[string]string
		for rows.Next() {
			tags = nil
			if err := rows.Scan(&typ, &id, &tags, &x, &y, &at); err != nil {
				rows.Close()
				return err
			}
			if info, ok := parking.Classify(tags); ok {
				put = append(put, []any{typ, id, x, y, int16(info.Kind), int16(info.Reserved), info.Capacity, at})
			} else {
				hide = append(hide, []any{typ, id})
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			CREATE TEMP TABLE put (osm_type char(1), osm_id bigint, x float8, y float8, kind smallint, reserved smallint,
				capacity integer, feed_at timestamptz) ON COMMIT DROP;
			CREATE TEMP TABLE hide (osm_type char(1), osm_id bigint) ON COMMIT DROP`); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"put"},
			[]string{"osm_type", "osm_id", "x", "y", "kind", "reserved", "capacity", "feed_at"}, pgx.CopyFromRows(put)); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"hide"}, []string{"osm_type", "osm_id"}, pgx.CopyFromRows(hide)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO parking (osm_type, osm_id, geom, kind, reserved, capacity, feed_at)
			SELECT osm_type, osm_id, ST_SetSRID(ST_MakePoint(x, y), 4326), kind, reserved, capacity, feed_at FROM put
			ON CONFLICT (osm_type, osm_id) DO UPDATE SET geom = EXCLUDED.geom, kind = EXCLUDED.kind,
				reserved = EXCLUDED.reserved, capacity = EXCLUDED.capacity, feed_at = EXCLUDED.feed_at`); err != nil {
			return err
		}
		gone, err := tx.Exec(ctx, `DELETE FROM parking p
			WHERE NOT EXISTS (SELECT 1 FROM `+view+` f WHERE f.osm_type = p.osm_type AND f.osm_id = p.osm_id)
			   OR EXISTS (SELECT 1 FROM hide h WHERE h.osm_type = p.osm_type AND h.osm_id = p.osm_id)`)
		if err != nil {
			return err
		}

		changed = len(put) > 0 || gone.RowsAffected() > 0
		if changed || data.Generation == 0 {
			data.Generation++
			data.BuiltAt = time.Now().UTC().Truncate(time.Second)
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM parking").Scan(&data.Objects); err != nil {
			return err
		}
		data.DataVersion, data.OSMTimestamp, data.Model = st.DataVersion, st.Timestamp, parking.ModelVersion
		if err := db.SetState(ctx, tx, "data", data); err != nil {
			return err
		}
		if changed {
			slog.Info("parkings updated", "changed", len(put), "removed", gone.RowsAffected(), "total", data.Objects,
				"generation", data.Generation, "took", time.Since(start).Round(time.Millisecond))
		}
		return nil
	})
	return changed, err
}

// Package feed follows the OSM parkings kept by the OSM updater
// (github.com/giopera/osm-updater, on the same Docker network). It asks the
// updater to track them, and copies what the map needs from the view
// osm_feeds.<OSM_FEED_NAME> to the tables `parking` and `facility`.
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
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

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
	body, err := json.Marshal(map[string]any{"filters": parking.Filters, "areas": true,
		"description": "Parking viewer: OSM parkings, single spaces, ticket machines, entrances and gates, and streets with parking lanes"})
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

// Registration is the last successful Register (kv_state "feed.registered").
type Registration struct {
	At      time.Time `json:"at"`
	Filters []string  `json:"filters"`
	Areas   bool      `json:"areas"` // with the polygons of relations
}

// Current reports whether the updater knows the filters of this version. Until
// then the feed lacks some objects: it must not be read.
func (r Registration) Current() bool { return r.Areas && slices.Equal(r.Filters, parking.Filters) }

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

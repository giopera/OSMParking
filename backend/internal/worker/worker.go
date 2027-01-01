// Package worker is the long-running job loop: it registers the OSM feed with
// the updater, refreshes the parking table when the feed changes, and reads
// the towns' open data and compares it with OSM.
//
// There is no cron: the last run of every job is in the database, so after a
// reboot the loop sees what is overdue and catches up immediately.
package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/compare"
	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

const period = 15 * time.Second

type retry struct {
	at    time.Time
	delay time.Duration
}

// Worker runs the job loop.
type Worker struct {
	cfg     *config.Config
	pool    *pgxpool.Pool
	retries map[string]retry
	once    bool // everything that is due in one step
}

func New(cfg *config.Config, pool *pgxpool.Pool) *Worker {
	return &Worker{cfg: cfg, pool: pool, retries: map[string]retry{}}
}

// run runs a job, unless it failed recently: it is retried after 1 minute,
// then 2, 4... up to an hour. The error is kept in kv_state for /v1/status.
func (w *Worker) run(ctx context.Context, name string, job func() error) bool {
	r := w.retries[name]
	if ctx.Err() != nil || time.Now().Before(r.at) {
		return false
	}
	err := job()
	if err == nil {
		delete(w.retries, name)
		if err := db.DeleteState(ctx, w.pool, "error."+name); err != nil {
			slog.Warn("cannot clear the error", "job", name, "err", err)
		}
		return true
	}
	if ctx.Err() != nil {
		return false // shutting down
	}
	r.delay = min(max(r.delay*2, time.Minute), time.Hour)
	r.at = time.Now().Add(r.delay)
	w.retries[name] = r
	slog.Error("job failed", "job", name, "err", err, "retry_in", r.delay)
	// The database itself may be the problem: ignore a failure here.
	_ = db.SetState(ctx, w.pool, "error."+name, map[string]any{"error": err.Error(), "at": time.Now().UTC().Format(time.RFC3339)})
	return false
}

// Step runs whatever is due.
func (w *Worker) Step(ctx context.Context) error {
	// Register the feed (idempotent). If the updater's API is down the feed
	// keeps working, as long as the subscription exists in the database.
	var reg feed.Registration
	if _, err := db.GetState(ctx, w.pool, "feed.registered", &reg); err != nil {
		return err
	}
	if (!reg.Current() || time.Since(reg.At) >= w.cfg.FeedRegisterInterval) &&
		w.run(ctx, "osm_feed", func() error { return feed.Register(ctx, w.cfg) }) {
		reg = feed.Registration{At: time.Now().UTC(), Filters: parking.Filters, Areas: true}
		if err := db.SetState(ctx, w.pool, "feed.registered", reg); err != nil {
			return err
		}
	}

	w.run(ctx, "sync", func() error {
		st, err := feed.ReadState(ctx, w.pool, w.cfg)
		if err != nil || st == nil {
			return err
		}
		if err := db.SetState(ctx, w.pool, "osm", st); err != nil {
			return err
		}
		var data feed.Data
		if _, err := db.GetState(ctx, w.pool, "data", &data); err != nil {
			return err
		}
		upToDate := data.DataVersion == st.DataVersion && data.Model == parking.ModelVersion
		if st.Status != "ready" || upToDate || time.Since(data.BuiltAt) < w.cfg.SyncMinInterval {
			return nil
		}
		_, err = feed.Sync(ctx, w.cfg, w.pool)
		return err
	})

	// The towns' open data: one dataset per step, so that the OSM data does not
	// wait for slow sites; then the comparison, as soon as either changes.
	if w.cfg.OpenData {
		w.run(ctx, "open_data", func() error { return compare.Read(ctx, w.pool, w.cfg.UserAgent, w.once) })
	}
	w.run(ctx, "compare", func() error {
		due, err := compare.Due(ctx, w.pool)
		if err != nil || !due {
			return err
		}
		return compare.Run(ctx, w.pool)
	})
	return db.SetState(ctx, w.pool, "worker.heartbeat", time.Now().UTC().Format(time.RFC3339))
}

// Loop runs Step every 15 seconds until ctx is cancelled (or once). Database
// errors are logged and retried; the pool reconnects by itself.
func (w *Worker) Loop(ctx context.Context, once bool) {
	slog.Info("worker started")
	w.once = once
	for ctx.Err() == nil {
		if err := w.Step(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("worker step failed (database unavailable?), retrying", "err", err)
		}
		if once {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(period):
		}
	}
	slog.Info("worker stopped")
}

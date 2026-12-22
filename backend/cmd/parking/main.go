// Command parking runs the backend of the parking viewer: the HTTP API and
// the worker.
//
//	parking serve              HTTP API on LISTEN_ADDR (default :8000)
//	parking worker [--once]    follow the OSM feed and refresh the data
//	parking sync               refresh the data now
//	parking healthcheck        exit 0 if the local API answers /healthz
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/api"
	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/worker"
)

const usage = "usage: parking serve | worker [--once] | sync | healthcheck"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cfg := config.Load()
	switch strings.Join(args, " ") {
	case "serve":
		return withDB(ctx, cfg, 10, func(pool *pgxpool.Pool) error { return serve(ctx, cfg, pool) })
	case "worker", "worker --once":
		return withDB(ctx, cfg, 3, func(pool *pgxpool.Pool) error {
			worker.New(cfg, pool).Loop(ctx, len(args) == 2)
			return nil
		})
	case "sync":
		return withDB(ctx, cfg, 2, func(pool *pgxpool.Pool) error {
			changed, err := feed.Sync(ctx, cfg, pool)
			if err == nil && !changed {
				fmt.Println("nothing to update (or the feed is not ready yet)")
			}
			return err
		})
	case "healthcheck":
		return healthcheck(cfg)
	}
	return errors.New(usage)
}

// withDB connects (waiting for the database), creates or upgrades the schema, and calls f.
func withDB(ctx context.Context, cfg *config.Config, conns int32, f func(*pgxpool.Pool) error) error {
	pool, err := db.Connect(ctx, cfg.DatabaseURL, conns)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	return f(pool)
}

func serve(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) error {
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.New(cfg, pool),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	slog.Info("API listening", "addr", cfg.ListenAddr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func healthcheck(cfg *config.Config) error {
	addr := cfg.ListenAddr
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: HTTP %d", resp.StatusCode)
	}
	return nil
}

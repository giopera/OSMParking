// Package config reads the runtime configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL string

	// OpenStreetMap data comes from the OSM updater (github.com/giopera/osm-updater).
	UpdaterURL           string
	UpdaterToken         string
	FeedName             string
	FeedRegisterInterval time.Duration
	// At least this long between two refreshes of the parking table: every
	// refresh starts a new generation, which empties the browsers' caches.
	SyncMinInterval time.Duration
	// Read the towns' open data (see package opendata) every day.
	OpenData bool

	// API
	CORSOrigins    string
	APIMaxFeatures int
	ListenAddr     string

	UserAgent string
}

func env(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

func envInt(name string, def int) int {
	v, ok := os.LookupEnv(name)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		panic("invalid " + name + ": " + v)
	}
	return n
}

func envBool(name string, def bool) bool {
	v, ok := os.LookupEnv(name)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		panic("invalid " + name + ": " + v)
	}
	return b
}

func envSeconds(name string, def int) time.Duration {
	return time.Duration(envInt(name, def)) * time.Second
}

func Load() *Config {
	return &Config{
		DatabaseURL: env("DATABASE_URL", "postgresql://parking:parking@localhost:5432/parking"),

		UpdaterURL:           strings.TrimRight(env("UPDATER_URL", "http://osm-updater:8000"), "/"),
		UpdaterToken:         env("UPDATER_TOKEN", ""),
		FeedName:             env("OSM_FEED_NAME", "parking_osm"),
		FeedRegisterInterval: envSeconds("FEED_REGISTER_INTERVAL", 3600),
		SyncMinInterval:      envSeconds("SYNC_MIN_INTERVAL", 180),
		OpenData:             envBool("OPEN_DATA", true),

		CORSOrigins:    env("CORS_ORIGINS", "https://parking.giope.re,https://giopera.github.io,http://localhost:5173,http://localhost:8000"),
		APIMaxFeatures: envInt("API_MAX_FEATURES", 4000),
		ListenAddr:     env("LISTEN_ADDR", ":8000"),

		UserAgent: env("USER_AGENT", "OSMParking/1.0 (+https://github.com/giopera/OSMParking)"),
	}
}

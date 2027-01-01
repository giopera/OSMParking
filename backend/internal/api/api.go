// Package api is the read-only HTTP API of the parking viewer.
package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

// Version of the API, reported by / and /v1/status.
const Version = "1.4.0"

//go:embed openapi.json
var openapiJSON []byte

// Server serves the API.
type Server struct {
	cfg     *config.Config
	pool    *pgxpool.Pool
	origins []string
}

// New builds the handler.
func New(cfg *config.Config, pool *pgxpool.Pool) http.Handler {
	s := &Server{cfg: cfg, pool: pool, origins: splitList(cfg.CORSOrigins)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /v1/parkings", s.parkings)
	mux.HandleFunc("GET /v1/parkings/{id}", s.parking)
	mux.HandleFunc("GET /v1/stats", s.stats)
	mux.HandleFunc("GET /v1/datasets", s.datasets)
	mux.HandleFunc("GET /v1/places", s.places)
	mux.HandleFunc("GET /v1/places/{id...}", s.place)
	mux.HandleFunc("GET /v1/status", s.status)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /docs", docs)
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openapiJSON)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { detail(w, r, http.StatusNotFound, "Not Found") })
	return s.cors(recoverer(mux))
}

// ---- helpers ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Error("encoding response", "err", err)
		http.Error(w, `{"detail":"Internal Server Error"}`, http.StatusInternalServerError)
		return
	}
	body := buf.Bytes()
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Add("Vary", "Accept-Encoding")
	if len(body) >= 1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		var z bytes.Buffer
		zw := gzip.NewWriter(&z)
		zw.Write(body)
		zw.Close()
		body = z.Bytes()
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
}

func detail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	w.Header().Del("ETag")
	w.Header().Del("Cache-Control")
	writeJSON(w, r, status, map[string]string{"detail": msg})
}

// fail answers a database error: 503 when the database is unreachable.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // the client went away
	}
	if db.IsUnavailable(err) || errors.Is(err, context.DeadlineExceeded) {
		slog.Warn("database unavailable", "err", err)
		w.Header().Set("Retry-After", "30")
		detail(w, r, http.StatusServiceUnavailable, "database temporarily unavailable")
		return
	}
	slog.Error("request failed", "path", r.URL.Path, "err", err)
	detail(w, r, http.StatusInternalServerError, "Internal Server Error")
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "path", r.URL.Path, "err", v)
				detail(w, r, http.StatusInternalServerError, "Internal Server Error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// cors lets the web panel's origins read the API. Every request is a simple
// GET, but preflights are answered too.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		origin := r.Header.Get("Origin")
		if slices.Contains(s.origins, "*") {
			h.Set("Access-Control-Allow-Origin", "*")
		} else {
			h.Add("Vary", "Origin")
			if origin != "" && slices.Contains(s.origins, origin) {
				h.Set("Access-Control-Allow-Origin", origin)
			}
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET")
			h.Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
			h.Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// data returns the state of the parking table (generation 0: no data yet).
func (s *Server) data(ctx context.Context) (d feed.Data, err error) {
	_, err = db.GetState(ctx, s.pool, "data", &d)
	return d, err
}

// cached sets ETag and Cache-Control, and reports whether the client already
// has this generation of the response (304 has then been written).
func cached(w http.ResponseWriter, r *http.Request, generation int) bool {
	sum := sha1.Sum(fmt.Appendf(nil, "%s|%d|%s", Version, generation, r.URL.RequestURI()))
	tag := `W/"` + hex.EncodeToString(sum[:10]) + `"`
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "public, max-age=60")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

func withTimeout(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 30*time.Second)
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func intParam(q url.Values, name string, def, lo, hi int) (int, error) {
	if !q.Has(name) {
		return def, nil
	}
	n, err := strconv.Atoi(q.Get(name))
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", name, lo, hi)
	}
	return n, nil
}

func round6(f float64) float64 { return math.Round(f*1e6) / 1e6 }

// reservedList is the API form of a mask: never null.
func reservedList(m parking.Reserved) []string {
	out := []string{}
	for i, name := range parking.ReservedNames {
		if m&(1<<i) != 0 {
			out = append(out, name)
		}
	}
	return out
}

// flagList is the API form of the problems, noteList of the notes: never null.
func flagList(m parking.Flag) []string { return flagNames(m &^ parking.Notes) }
func noteList(m parking.Flag) []string { return flagNames(m & parking.Notes) }

func flagNames(m parking.Flag) []string {
	out := []string{}
	for i, name := range parking.FlagNames {
		if m&(1<<i) != 0 {
			out = append(out, name)
		}
	}
	return out
}

func osmURL(typ string, id int64) string {
	name := map[string]string{"n": "node", "w": "way", "r": "relation"}[typ]
	return fmt.Sprintf("https://www.openstreetmap.org/%s/%d", name, id)
}

type point struct {
	Type        string     `json:"type"`
	Coordinates [2]float64 `json:"coordinates"`
}

func newPoint(x, y float64) point { return point{"Point", [2]float64{round6(x), round6(y)}} }

// ---- endpoints -------------------------------------------------------------

func (s *Server) root(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, 200, map[string]any{"name": "Parking viewer API", "version": Version, "docs": "/docs",
		"endpoints": []string{"/v1/parkings", "/v1/parkings/{id}", "/v1/stats", "/v1/datasets", "/v1/places", "/v1/places/{id}", "/v1/status"}})
}

// enumParam reads a comma-separated list of names as their positions in all.
func enumParam(q url.Values, name string, all []string) ([]int16, error) {
	var out []int16
	for _, v := range splitList(q.Get(name)) {
		i := slices.Index(all, v)
		if i < 0 {
			return nil, errors.New(name + " must be among " + strings.Join(all, ", "))
		}
		out = append(out, int16(i))
	}
	return out, nil
}

// area is what every map request has.
type area struct {
	bbox        [4]float64
	limit, grid int
}

func (s *Server) parseArea(q url.Values) (p area, err error) {
	parts := strings.Split(q.Get("bbox"), ",")
	if len(parts) != 4 {
		return p, errors.New("bbox is required: minLon,minLat,maxLon,maxLat")
	}
	for i, x := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return p, errors.New("bbox must be minLon,minLat,maxLon,maxLat")
		}
		p.bbox[i] = f
	}
	b := p.bbox
	if !(-180 <= b[0] && b[0] < b[2] && b[2] <= 180 && -90 <= b[1] && b[1] < b[3] && b[3] <= 90) {
		return p, errors.New("invalid bbox")
	}
	if p.limit, err = intParam(q, "limit", s.cfg.APIMaxFeatures, 1, math.MaxInt32); err != nil {
		return p, err
	}
	p.limit = min(p.limit, s.cfg.APIMaxFeatures)
	p.grid, err = intParam(q, "grid", 48, 1, 256)
	return p, err
}

// cell is the side of a cell of the grid, in degrees.
func (p *area) cell() float64 {
	return max(p.bbox[2]-p.bbox[0], p.bbox[3]-p.bbox[1]) / float64(p.grid)
}

type query struct {
	area
	vehicles []int16
	kinds    []int16
	reserved parking.Reserved // any of these
	problems *bool
	shapes   bool // also the shape of the areas
}

func (s *Server) parseQuery(q url.Values) (*query, error) {
	p := &query{}
	var err error
	if p.area, err = s.parseArea(q); err != nil {
		return nil, err
	}
	if p.vehicles, err = enumParam(q, "vehicles", parking.Vehicles[:]); err != nil {
		return nil, err
	}
	if p.kinds, err = enumParam(q, "kinds", parking.Kinds[:]); err != nil {
		return nil, err
	}
	switch v := q.Get("problems"); v {
	case "":
	case "yes", "no":
		b := v == "yes"
		p.problems = &b
	default:
		return nil, errors.New("problems must be yes or no")
	}
	switch v := q.Get("shapes"); v {
	case "", "no":
	case "yes":
		p.shapes = true
	default:
		return nil, errors.New("shapes must be yes or no")
	}
	for _, name := range splitList(q.Get("reserved")) {
		i := slices.Index(parking.ReservedNames[:], name)
		if i < 0 {
			return nil, errors.New("reserved must be among " + strings.Join(parking.ReservedNames[:], ", "))
		}
		p.reserved |= 1 << i
	}
	return p, nil
}

// problemsSQL is the mask of the problems of a row, without the notes.
var problemsSQL = fmt.Sprintf("flags & %d", ^parking.Notes)

// where is the SQL condition, with arguments $1 to $8.
var where = `shown AND geom && ST_MakeEnvelope($1::float8, $2::float8, $3::float8, $4::float8, 4326)
	AND ($5::smallint[] IS NULL OR kind = ANY($5)) AND ($6::smallint = 0 OR reserved & $6 <> 0)
	AND ($7::smallint[] IS NULL OR vehicle = ANY($7)) AND ($8::boolean IS NULL OR (` + problemsSQL + ` <> 0) = $8)`

func (p *query) args(more ...any) []any {
	return append([]any{p.bbox[0], p.bbox[1], p.bbox[2], p.bbox[3], p.kinds, int16(p.reserved), p.vehicles, p.problems}, more...)
}

func (s *Server) parkings(w http.ResponseWriter, r *http.Request) {
	p, err := s.parseQuery(r.URL.Query())
	if err != nil {
		detail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := withTimeout(r)
	defer cancel()
	d, err := s.data(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	if cached(w, r, d.Generation) {
		return
	}
	// Stop counting at the limit: from far away there are hundreds of thousands.
	var n int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM parking WHERE "+where+" LIMIT $9) t",
		p.args(p.limit+1)...).Scan(&n); err != nil {
		fail(w, r, err)
		return
	}
	clustered := n > p.limit
	var features []any
	if clustered {
		features, err = s.clusters(ctx, p)
	} else {
		features, err = s.points(ctx, p)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, r, 200, map[string]any{"type": "FeatureCollection", "clustered": clustered, "generation": d.Generation,
		"features": features})
}

func (s *Server) points(ctx context.Context, p *query) ([]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT osm_type::text, osm_id, ST_X(geom), ST_Y(geom), vehicle, kind, reserved, capacity, flags, has_spaces,
			CASE WHEN $10 AND ST_Dimension(shape) = 2 THEN ST_AsGeoJSON(shape, 6) END
		FROM parking WHERE `+where+` LIMIT $9`, p.args(p.limit, p.shapes)...)
	if err != nil {
		return nil, err
	}
	out := []any{}
	var (
		typ                     string
		id                      int64
		x, y                    float64
		vehicle, kind, reserved int16
		capacity                *int32
		flags                   int32
		hasSpaces               bool
		shape                   *string
	)
	_, err = pgx.ForEachRow(rows, []any{&typ, &id, &x, &y, &vehicle, &kind, &reserved, &capacity, &flags, &hasSpaces, &shape}, func() error {
		props := map[string]any{"id": typ + strconv.FormatInt(id, 10), "vehicle": parking.Vehicle(vehicle).String(),
			"kind": parking.Kind(kind).String(), "reserved": reservedList(parking.Reserved(reserved))}
		if capacity != nil {
			props["capacity"] = *capacity
		}
		if hasSpaces {
			props["has_spaces"] = true
		}
		if names := flagList(parking.Flag(flags)); len(names) > 0 {
			props["flags"] = names
		}
		if names := noteList(parking.Flag(flags)); len(names) > 0 {
			props["notes"] = names
		}
		if shape != nil {
			props["shape"] = json.RawMessage(*shape)
		}
		out = append(out, map[string]any{"type": "Feature", "geometry": newPoint(x, y), "properties": props})
		return nil
	})
	return out, err
}

// clusters aggregates on a grid (`grid` cells across the bbox).
func (s *Server) clusters(ctx context.Context, p *query) ([]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+cellSQL("$9")+`,
		       vehicle, kind, reserved, CASE WHEN `+problemsSQL+` <> 0 THEN 'problems' WHEN flags <> 0 THEN 'notes' ELSE '' END, has_spaces
		FROM parking WHERE `+where+` GROUP BY 1, 2, 6, 7, 8, 9, 10 ORDER BY 1, 2`, p.args(p.cell())...)
	if err != nil {
		return nil, err
	}
	var (
		c                       cellCount
		vehicle, kind, reserved int16
		state                   string
		hasSpaces               bool
	)
	return grid(rows, &c, []any{&vehicle, &kind, &reserved, &state, &hasSpaces}, func() string {
		k := []string{parking.Kind(kind).String(), strings.Join(reservedList(parking.Reserved(reserved)), ","),
			parking.Vehicle(vehicle).String(), state}
		if hasSpaces {
			k = append(k, "spaces")
		}
		return strings.Join(k, "|")
	})
}

// cellCount is what the first columns of a clusters query say, see cellSQL.
type cellCount struct {
	cell   [2]int
	n      int
	sx, sy float64
}

// cellSQL are those columns. Cells are anchored at 0,0, so adjacent tiles
// requested separately line up.
func cellSQL(side string) string {
	return fmt.Sprintf(`floor(ST_X(geom) / %[1]s::float8)::int, floor(ST_Y(geom) / %[1]s::float8)::int, count(*)::int, sum(ST_X(geom)), sum(ST_Y(geom))`, side)
}

// grid makes one feature for each cell, with the objects counted by label.
func grid(rows pgx.Rows, c *cellCount, more []any, label func() string) ([]any, error) {
	type cluster struct {
		n      int
		sx, sy float64
		counts map[string]int
	}
	var order []*cluster
	cells := map[[2]int]*cluster{}
	if _, err := pgx.ForEachRow(rows, append([]any{&c.cell[0], &c.cell[1], &c.n, &c.sx, &c.sy}, more...), func() error {
		k := cells[c.cell]
		if k == nil {
			k = &cluster{counts: map[string]int{}}
			cells[c.cell] = k
			order = append(order, k)
		}
		k.n += c.n
		k.sx += c.sx
		k.sy += c.sy
		k.counts[label()] += c.n
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, map[string]any{"type": "Feature", "geometry": newPoint(k.sx/float64(k.n), k.sy/float64(k.n)),
			"properties": map[string]any{"cluster": true, "count": k.n, "counts": k.counts}})
	}
	return out, nil
}

var idRE = regexp.MustCompile(`^([nwr])([0-9]{1,18})$`)

// parking reads one object straight from the feed, so it is as fresh as the updater.
func (s *Server) parking(w http.ResponseWriter, r *http.Request) {
	m := idRE.FindStringSubmatch(r.PathValue("id"))
	if m == nil {
		detail(w, r, http.StatusBadRequest, "id must be n, w or r followed by the OSM id")
		return
	}
	typ := m[1]
	id, _ := strconv.ParseInt(m[2], 10, 64) // 18 digits always fit
	ctx, cancel := withTimeout(r)
	defer cancel()
	var (
		version int
		edited  *time.Time
		tags    map[string]string
		x, y    float64
		geom    []byte
		flags   int32
		kind    *int16
		inside  *int // spaces mapped inside a parking
	)
	err := s.pool.QueryRow(ctx, `SELECT f.version, f.timestamp, f.tags, ST_X(f.point), ST_Y(f.point), ST_AsGeoJSON(COALESCE(p.shape, f.geom), 6),
			COALESCE(p.flags, 0), p.kind
		FROM `+feed.View(s.cfg)+` f LEFT JOIN parking p USING (osm_type, osm_id)
		WHERE osm_type = $1 AND osm_id = $2`, typ, id).Scan(&version, &edited, &tags, &x, &y, &geom, &flags, &kind)
	info, shown := parking.Classify(tags)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !shown) {
		detail(w, r, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if kind != nil && parking.Kind(*kind) < parking.KindSpace {
		if err := s.pool.QueryRow(ctx, `SELECT sum(COALESCE(s.capacity, 1))::int FROM parking p JOIN parking s ON ST_Intersects(p.shape, s.geom)
			WHERE p.osm_type = $1 AND p.osm_id = $2 AND ST_Dimension(p.shape) = 2 AND s.kind = $3`, typ, id, int16(parking.KindSpace)).Scan(&inside); err != nil {
			fail(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, r, 200, map[string]any{"type": "Feature", "id": m[0], "geometry": newPoint(x, y),
		"properties": map[string]any{
			"id": m[0], "vehicle": info.Vehicle.String(), "kind": info.Kind.String(), "flags": flagList(parking.Flag(flags)), "notes": noteList(parking.Flag(flags)),
			"reserved": reservedList(info.Reserved), "capacity": info.Capacity, "spaces_inside": inside,
			"version": version, "edited_at": edited, "tags": tags, "shape": json.RawMessage(geom), "url": osmURL(typ, id),
		}})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withTimeout(r)
	defer cancel()
	d, err := s.data(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	if cached(w, r, d.Generation) {
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT vehicle, kind, reserved, flags, count(*)::int, COALESCE(sum(capacity), 0)::bigint,
			count(*) FILTER (WHERE has_spaces)::int
		FROM parking WHERE shown GROUP BY 1, 2, 3, 4`)
	if err != nil {
		fail(w, r, err)
		return
	}
	type vehicleStats struct {
		Total        int   `json:"total"`         // parkings, without the single spaces
		WithCapacity int   `json:"with_capacity"` // those with capacity=*
		Capacity     int64 `json:"capacity"`      // their spaces
		WithSpaces   int   `json:"with_spaces"`   // those with single spaces mapped inside
	}
	kinds, reserved, flags, vehicles := map[string]int{}, map[string]int{}, map[string]int{}, map[string]*vehicleStats{}
	for _, name := range parking.Kinds {
		kinds[name] = 0
	}
	for _, name := range append(parking.ReservedNames[:], "no_reserved") {
		reserved[name] = 0
	}
	for _, name := range parking.FlagNames {
		flags[name] = 0
	}
	for _, name := range parking.Vehicles {
		vehicles[name] = &vehicleStats{}
	}
	var vehicle, kind, mask int16
	var flag int32
	var n, withSpaces, total, problems, notes int
	var capacity int64
	if _, err := pgx.ForEachRow(rows, []any{&vehicle, &kind, &mask, &flag, &n, &capacity, &withSpaces}, func() error {
		total += n
		kinds[parking.Kind(kind).String()] += n
		for _, name := range reservedList(parking.Reserved(mask)) {
			reserved[name] += n
		}
		if mask == 0 && parking.Kind(kind) <= parking.KindSpace {
			reserved["no_reserved"] += n
		}
		for _, name := range flagNames(parking.Flag(flag)) {
			flags[name] += n
		}
		if parking.Flag(flag)&^parking.Notes != 0 {
			problems += n
		} else if flag != 0 {
			notes += n
		}
		if parking.Kind(kind) < parking.KindSpace { // a single space is already counted in its parking
			v := vehicles[parking.Vehicle(vehicle).String()]
			v.Total += n
			v.Capacity += capacity
			v.WithSpaces += withSpaces
			if parking.Kind(kind) == parking.KindCapacity {
				v.WithCapacity += n
			}
		}
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, r, 200, map[string]any{"generation": d.Generation, "total": total, "vehicles": vehicles, "kinds": kinds,
		"reserved": reserved, "problems": problems, "notes": notes, "flags": flags, "capacity_total": vehicles["car"].Capacity})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withTimeout(r)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT key, value FROM kv_state")
	if err != nil {
		fail(w, r, err)
		return
	}
	kv, errs := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	var key string
	var value []byte
	if _, err := pgx.ForEachRow(rows, []any{&key, &value}, func() error {
		if job, isErr := strings.CutPrefix(key, "error."); isErr {
			errs[job] = json.RawMessage(bytes.Clone(value))
		} else {
			kv[key] = json.RawMessage(bytes.Clone(value))
		}
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	var osm feed.State
	var data feed.Data
	for k, v := range map[string]any{"osm": &osm, "data": &data} {
		if raw, ok := kv[k]; ok {
			if err := json.Unmarshal(raw, v); err != nil {
				fail(w, r, err)
				return
			}
		}
	}
	failed, err := s.failedDatasets(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	// The data on the map reflects everything replicated so far, unless a
	// change is still waiting for the next refresh.
	pending := osm.DataVersion != data.DataVersion
	current := osm.Timestamp
	if pending {
		current = data.OSMTimestamp
	}
	writeJSON(w, r, 200, map[string]any{
		"version": Version, "ok": len(errs) == 0 && data.Generation > 0 && osm.Status == "ready",
		"osm": kv["osm"], "data": kv["data"], "pending_refresh": pending, "current_as_of": current,
		"worker_heartbeat": kv["worker.heartbeat"], "errors": errs,
		"compare": kv["compare"], "datasets_failed": failed,
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, r, 200, map[string]bool{"ok": true})
}

const docsHTML = `<!DOCTYPE html>
<html><head><title>Parking viewer API</title>
<link type="text/css" rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
</head><body><div id="swagger-ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({url: "openapi.json", dom_id: "#swagger-ui", deepLinking: true});</script>
</body></html>`

func docs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(docsHTML))
}

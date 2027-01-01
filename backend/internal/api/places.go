package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/giopera/OSMParking/backend/internal/compare"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/opendata"
)

// compared returns the state of the comparison (generation 0: not done yet).
func (s *Server) compared(ctx context.Context) (st compare.State, err error) {
	_, err = db.GetState(ctx, s.pool, "compare", &st)
	return st, err
}

// placesWhere is the SQL condition, with arguments $1 to $5. Places not
// compared yet are left out.
const placesWhere = `match < 6 AND geom && ST_MakeEnvelope($1::float8, $2::float8, $3::float8, $4::float8, 4326)
	AND ($5::smallint[] IS NULL OR kind = ANY($5))`

func (s *Server) places(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a, err := s.parseArea(q)
	if err != nil {
		detail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	kinds, err := enumParam(q, "kinds", opendata.Kinds[:])
	if err != nil {
		detail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := withTimeout(r)
	defer cancel()
	st, err := s.compared(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	if cached(w, r, int(st.Generation)) {
		return
	}
	args := func(more any) []any { return []any{a.bbox[0], a.bbox[1], a.bbox[2], a.bbox[3], kinds, more} }
	var n int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM place WHERE "+placesWhere+" LIMIT $6) t", args(a.limit+1)...).Scan(&n); err != nil {
		fail(w, r, err)
		return
	}
	clustered := n > a.limit
	var features []any
	if clustered {
		features, err = s.placeClusters(ctx, args(a.cell()))
	} else {
		features, err = s.placePoints(ctx, args(a.limit))
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, r, 200, map[string]any{"type": "FeatureCollection", "clustered": clustered, "generation": st.Generation, "features": features})
}

func (s *Server) placeClusters(ctx context.Context, args []any) ([]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+cellSQL("$6")+`, match, spaces, kind
		FROM place WHERE `+placesWhere+` GROUP BY 1, 2, 6, 7, 8 ORDER BY 1, 2`, args...)
	if err != nil {
		return nil, err
	}
	var c cellCount
	var match, spaces, kind int16
	return grid(rows, &c, []any{&match, &spaces, &kind}, func() string {
		return compare.Match(match).String() + "|" + compare.Spaces(spaces).String() + "|" + opendata.Kind(kind).String()
	})
}

func (s *Server) placePoints(ctx context.Context, args []any) ([]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT source, ref, kind, match, spaces, name, address, capacity, osm_capacity, ST_X(geom), ST_Y(geom),
			ST_X(osm_geom), ST_Y(osm_geom), distance
		FROM place WHERE `+placesWhere+` LIMIT $6`, args...)
	if err != nil {
		return nil, err
	}
	out := []any{}
	var (
		source, ref, name, address string
		kind, match, spaces        int16
		capacity, osmCapacity      *int32
		x, y                       float64
		osmX, osmY                 *float64
		distance                   *float32
	)
	_, err = pgx.ForEachRow(rows, []any{&source, &ref, &kind, &match, &spaces, &name, &address, &capacity, &osmCapacity, &x, &y, &osmX, &osmY, &distance}, func() error {
		props := map[string]any{"id": source + ":" + ref, "kind": opendata.Kind(kind).String(), "match": compare.Match(match).String(),
			"spaces": compare.Spaces(spaces).String()}
		if name = cmp.Or(name, address); name != "" {
			props["name"] = name
		}
		if capacity != nil {
			props["capacity"] = *capacity
		}
		if osmCapacity != nil {
			props["osm_capacity"] = *osmCapacity
		}
		if distance != nil && *distance >= 1 { // otherwise it is on the OSM object
			props["osm"] = newPoint(*osmX, *osmY).Coordinates
			props["distance_m"] = int(*distance + 0.5)
		}
		out = append(out, map[string]any{"type": "Feature", "geometry": newPoint(x, y), "properties": props})
		return nil
	})
	return out, err
}

// datasetInfo is the part of a dataset that comes from the list in opendata.
func datasetInfo(s *opendata.Source) map[string]any {
	info := map[string]any{"key": s.Key, "title": s.Title, "town": s.Town, "publisher": s.Publisher, "kind": s.Kind.String(),
		"page": s.Page, "licence": s.Licence, "complete": !s.Partial}
	if s.AsOf != "" {
		info["as_of"] = s.AsOf
	}
	return info
}

func (s *Server) place(w http.ResponseWriter, r *http.Request) {
	source, ref, ok := strings.Cut(r.PathValue("id"), ":")
	info := opendata.ByKey(source)
	if !ok || info == nil {
		detail(w, r, http.StatusNotFound, "not found")
		return
	}
	ctx, cancel := withTimeout(r)
	defer cancel()
	var (
		name, address         string
		facts                 json.RawMessage
		match, spaces         int16
		capacity, osmCapacity *int32
		mixed                 bool
		x, y                  float64
		distance              *float64
		typ                   *string
		id                    *int64
		tags                  map[string]string
		shape                 *string
		edited                *time.Time
		version               *int
		osmX, osmY            *float64
		others                int
	)
	err := s.pool.QueryRow(ctx, `SELECT p.name, p.address, p.facts, p.match, p.spaces, p.capacity, p.osm_capacity, p.mixed, ST_X(p.geom), ST_Y(p.geom), p.distance,
			p.osm_type::text, p.osm_id, f.tags, ST_AsGeoJSON(COALESCE(k.shape, f.geom), 6), f.timestamp, f.version, ST_X(f.point), ST_Y(f.point),
			(SELECT count(*) FROM place o WHERE o.source = p.source AND o.osm_type = p.osm_type AND o.osm_id = p.osm_id AND o.ref <> p.ref)::int
		FROM place p LEFT JOIN `+feed.View(s.cfg)+` f USING (osm_type, osm_id) LEFT JOIN parking k USING (osm_type, osm_id)
		WHERE p.source = $1 AND p.ref = $2 AND p.match < 6`, source, ref).
		Scan(&name, &address, &facts, &match, &spaces, &capacity, &osmCapacity, &mixed, &x, &y, &distance, &typ, &id, &tags, &shape, &edited, &version, &osmX, &osmY, &others)
	if errors.Is(err, pgx.ErrNoRows) {
		detail(w, r, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	props := map[string]any{"id": r.PathValue("id"), "kind": info.Kind.String(), "match": compare.Match(match).String(), "spaces": compare.Spaces(spaces).String(),
		"name": name, "address": address, "facts": facts, "capacity": capacity, "mixed": mixed, "dataset": datasetInfo(info)}
	if typ != nil && tags != nil { // it may have been deleted since the comparison
		props["osm"] = map[string]any{"id": *typ + strconv.FormatInt(*id, 10), "tags": tags, "shape": json.RawMessage(*shape), "capacity": osmCapacity,
			"distance_m": distance, "other_places": others, "edited_at": edited, "version": version, "url": osmURL(*typ, *id),
			"point": newPoint(*osmX, *osmY).Coordinates}
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, r, 200, map[string]any{"type": "Feature", "id": r.PathValue("id"), "geometry": newPoint(x, y), "properties": props})
}

// datasets lists the datasets with the result of the comparison.
func (s *Server) datasets(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withTimeout(r)
	defer cancel()
	st, err := s.compared(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	type read struct {
		at, changed *time.Time
		failure     *string
	}
	reads := map[string]read{}
	rows, err := s.pool.Query(ctx, "SELECT key, read_at, changed_at, error FROM dataset")
	if err != nil {
		fail(w, r, err)
		return
	}
	var key string
	var d read
	if _, err := pgx.ForEachRow(rows, []any{&key, &d.at, &d.changed, &d.failure}, func() error { reads[key] = d; return nil }); err != nil {
		fail(w, r, err)
		return
	}
	type counts struct {
		match, spaces map[string]int
		bbox          [4]float64
	}
	all := map[string]*counts{}
	rows, err = s.pool.Query(ctx, `SELECT source, match, spaces, count(*)::int, min(ST_X(geom)), min(ST_Y(geom)), max(ST_X(geom)), max(ST_Y(geom))
		FROM place WHERE match < 6 GROUP BY 1, 2, 3`)
	if err != nil {
		fail(w, r, err)
		return
	}
	var match, spaces int16
	var n int
	var b [4]float64
	if _, err := pgx.ForEachRow(rows, []any{&key, &match, &spaces, &n, &b[0], &b[1], &b[2], &b[3]}, func() error {
		c := all[key]
		if c == nil {
			c = &counts{map[string]int{}, map[string]int{}, b}
			all[key] = c
		}
		c.match[compare.Match(match).String()] += n
		c.spaces[compare.Spaces(spaces).String()] += n
		c.bbox = [4]float64{round6(min(c.bbox[0], b[0])), round6(min(c.bbox[1], b[1])), round6(max(c.bbox[2], b[2])), round6(max(c.bbox[3], b[3]))}
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	out := []any{}
	for i := range opendata.Sources {
		src := &opendata.Sources[i]
		info := datasetInfo(src)
		if d, ok := reads[src.Key]; ok {
			info["read_at"], info["changed_at"], info["error"] = d.at, d.changed, d.failure
		}
		if c := all[src.Key]; c != nil {
			total, found := 0, 0
			for m := range compare.OSMOnly {
				total += c.match[m.String()]
				if m.Found() {
					found += c.match[m.String()]
				}
			}
			info["counts"], info["spaces"], info["bbox"], info["total"], info["found"] = c.match, c.spaces, c.bbox, total, found
		}
		out = append(out, info)
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, r, 200, map[string]any{"generation": st.Generation, "compared_at": st.BuiltAt, "datasets": out})
}

// failedDatasets are those whose last reading failed: their places are the old ones.
func (s *Server) failedDatasets(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, "SELECT key FROM dataset WHERE error IS NOT NULL ORDER BY key")
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if out == nil {
		out = []string{}
	}
	return out, err
}

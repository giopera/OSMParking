package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/worker"
)

// The updater's side of the database, as its clients see it.
const fakeUpdater = `
	DROP SCHEMA IF EXISTS osm_feeds, osmu CASCADE;
	DROP TABLE IF EXISTS kv_state, parking, facility, dataset, public.place; -- PostGIS has a tiger.place
	CREATE EXTENSION IF NOT EXISTS postgis;
	CREATE SCHEMA osmu;
	CREATE SCHEMA osm_feeds;
	CREATE TABLE osmu.subscription (name text PRIMARY KEY, status text, data_version bigint);
	CREATE TABLE osmu.state (key text PRIMARY KEY, value jsonb);
	INSERT INTO osmu.state VALUES ('replication', '{"timestamp": "2026-12-22T08:00:00+00:00", "sequence": 7, "source": "region"}');
	CREATE TABLE osm_feeds.parking_osm (osm_type char(1), osm_id bigint, version int, timestamp timestamptz, tags jsonb,
		geom geometry, point geometry, area geometry, updated_at timestamptz DEFAULT clock_timestamp(), PRIMARY KEY (osm_type, osm_id));
	INSERT INTO osm_feeds.parking_osm (osm_type, osm_id, version, timestamp, tags, geom, point)
	SELECT t, id, 1, '2026-01-01', tags::jsonb, g, ST_Centroid(g) FROM (VALUES
		('w', 1, '{"amenity": "parking", "capacity": "120", "capacity:disabled": "4", "name": "P1"}',
			ST_GeomFromText('POLYGON((9 45, 9.001 45, 9.001 45.001, 9 45))', 4326)),
		('n', 1, '{"amenity": "parking"}', ST_SetSRID(ST_MakePoint(9.01, 45.01), 4326)),
		('n', 2, '{"amenity": "parking_space", "parking_space": "disabled"}', ST_SetSRID(ST_MakePoint(9.02, 45.02), 4326)),
		('n', 3, '{"amenity": "parking", "capacity:women": "2"}', ST_SetSRID(ST_MakePoint(12.5, 41.9), 4326)),
		('n', 4, '{"barrier": "lift_gate"}', ST_SetSRID(ST_MakePoint(9.03, 45.03), 4326))
	) v(t, id, tags, g);`

func get(t *testing.T, h http.Handler, path string, header ...string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var body map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v: %s", path, err, w.Body)
		}
	}
	return w, body
}

func TestFeedToAPI(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	registered := 0
	updater := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/v1/subscriptions/parking_osm" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		registered++
		fmt.Fprint(w, `{"view": "osm_feeds.parking_osm", "status": "backfill"}`)
	}))
	defer updater.Close()
	t.Setenv("UPDATER_URL", updater.URL)
	t.Setenv("UPDATER_TOKEN", "secret")
	t.Setenv("SYNC_MIN_INTERVAL", "0")
	t.Setenv("OPEN_DATA", "false") // see TestOpenData
	cfg := config.Load()
	pool, err := db.Connect(ctx, url, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	// The test replaces the updater's schemas: never run it on a real updater's database.
	var real bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('osmu.object') IS NOT NULL").Scan(&real); err != nil || real {
		t.Fatal("DATABASE_URL is a real OSM updater database (or not readable)", err)
	}
	exec(fakeUpdater)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	h := New(cfg, pool)
	step := func(w *worker.Worker) feed.Data {
		t.Helper()
		if err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
		return state(t, ctx, pool)
	}
	w := worker.New(cfg, pool)

	// Nothing to show while the feed is being imported.
	exec("INSERT INTO osmu.subscription VALUES ('parking_osm', 'catching_up', 1)")
	if d := step(w); d.Generation != 0 || registered != 1 {
		t.Fatalf("%+v, registered %d", d, registered)
	}
	if _, s := get(t, h, "/v1/status"); s["ok"] != false {
		t.Fatalf("status %v", s)
	}
	if _, fc := get(t, h, "/v1/parkings?bbox=6,35,19,48"); len(fc["features"].([]any)) != 0 {
		t.Fatalf("%v", fc)
	}

	exec("UPDATE osmu.subscription SET status = 'ready', data_version = 2")
	if d := step(w); d.Generation != 1 || d.Objects != 4 || registered != 1 {
		t.Fatalf("%+v, registered %d", d, registered)
	}
	if _, s := get(t, h, "/v1/status"); s["ok"] != true || s["pending_refresh"] != false || s["current_as_of"] != "2026-12-22T08:00:00+00:00" {
		t.Fatalf("status %v", s)
	}

	// Points, filters.
	ids := func(q string) map[string]bool {
		t.Helper()
		_, fc := get(t, h, "/v1/parkings?bbox=6,35,19,48"+q)
		out := map[string]bool{}
		for _, f := range fc["features"].([]any) {
			out[f.(map[string]any)["properties"].(map[string]any)["id"].(string)] = true
		}
		return out
	}
	for q, want := range map[string]map[string]bool{
		"":                                  {"w1": true, "n1": true, "n2": true, "n3": true},
		"&reserved=disabled":                {"w1": true, "n2": true},
		"&reserved=disabled,woman":          {"w1": true, "n2": true, "n3": true},
		"&kinds=none":                       {"n1": true},
		"&kinds=space,none&reserved=woman":  {},
		"&kinds=capacity&reserved=disabled": {"w1": true},
	} {
		if got := ids(q); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", q, got, want)
		}
	}

	// Clusters when there are more than `limit` objects.
	_, fc := get(t, h, "/v1/parkings?bbox=6,35,19,48&limit=2&grid=4")
	fs := fc["features"].([]any)
	if fc["clustered"] != true || len(fs) != 2 {
		t.Fatalf("clusters %v", fc)
	}
	p := fs[0].(map[string]any)["properties"].(map[string]any)
	want := map[string]any{"capacity|disabled|car|": 1.0, "none||car|notes": 1.0, "space|disabled|car|problems": 1.0}
	if p["count"] != 3.0 || !reflect.DeepEqual(p["counts"], want) {
		t.Fatalf("cluster %v", p)
	}

	// Caching and CORS.
	r1, _ := get(t, h, "/v1/stats", "Origin", "https://parking.giope.re")
	if r1.Header().Get("Access-Control-Allow-Origin") != "https://parking.giope.re" {
		t.Fatal("no CORS header")
	}
	if r2, _ := get(t, h, "/v1/stats", "If-None-Match", r1.Header().Get("ETag")); r2.Code != 304 {
		t.Fatalf("status %d", r2.Code)
	}
	if r, _ := get(t, h, "/v1/stats", "Origin", "https://example.com"); r.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS header for another origin")
	}

	// Details and errors.
	_, one := get(t, h, "/v1/parkings/w1")
	p = one["properties"].(map[string]any)
	if p["capacity"] != 120.0 || p["shape"].(map[string]any)["type"] != "Polygon" || p["url"] != "https://www.openstreetmap.org/way/1" {
		t.Fatalf("details %v", p)
	}
	for path, code := range map[string]int{
		"/v1/parkings/n99": 404, "/v1/parkings/n4": 200, "/v1/parkings/x1": 400, "/v1/parkings": 400,
		"/v1/parkings?bbox=1,2,3": 400, "/v1/parkings?bbox=9,45,8,46": 400, "/v1/parkings?bbox=NaN,1,2,3": 400,
		"/v1/parkings?bbox=6,35,19,48&kinds=x": 400, "/v1/parkings?bbox=6,35,19,48&vehicles=x": 400, "/v1/parkings?bbox=6,35,19,48&problems=x": 400, "/v1/parkings?bbox=6,35,19,48&limit=0": 400,
		"/healthz": 200, "/nothing": 404, "/openapi.json": 200,
	} {
		if r, _ := get(t, h, path); r.Code != code {
			t.Errorf("%s: %d, want %d", path, r.Code, code)
		}
	}

	// Changes: one edited, one removed, one that is no longer a parking.
	exec(`UPDATE osm_feeds.parking_osm SET tags = tags || '{"capacity": "9"}', updated_at = clock_timestamp() WHERE osm_type = 'n' AND osm_id = 1;
		DELETE FROM osm_feeds.parking_osm WHERE osm_id = 3;
		UPDATE osm_feeds.parking_osm SET tags = '{"parking_space": "disabled", "highway": "service"}', updated_at = clock_timestamp() WHERE osm_id = 2;
		UPDATE osmu.subscription SET data_version = 3`)
	if d := step(w); d.Generation != 2 || d.Objects != 2 {
		t.Fatalf("%+v", d)
	}
	_, s := get(t, h, "/v1/stats")
	if s["total"] != 2.0 || s["capacity_total"] != 129.0 || s["kinds"].(map[string]any)["capacity"] != 2.0 ||
		s["reserved"].(map[string]any)["no_reserved"] != 1.0 {
		t.Fatalf("stats %v", s)
	}
	// A new version without changes to the parkings keeps the generation.
	exec("UPDATE osmu.subscription SET data_version = 4")
	if d := step(w); d.Generation != 2 || d.DataVersion != 4 {
		t.Fatalf("%+v", d)
	}

	// Checks: flags come and go with the objects around the parkings.
	version := 4
	flags := func(sql string) map[string]string {
		t.Helper()
		version++
		exec(sql + fmt.Sprintf("; UPDATE osmu.subscription SET data_version = %d", version))
		step(w)
		_, fc := get(t, h, "/v1/parkings?bbox=9.4,45.4,9.6,45.6")
		out := map[string]string{}
		for _, f := range fc["features"].([]any) {
			p := f.(map[string]any)["properties"].(map[string]any)
			fs, _ := p["flags"].([]any)
			out[p["id"].(string)] = strings.Trim(fmt.Sprint(fs), "[]")
		}
		return out
	}
	add := func(id int, tags, wkt string) string {
		return fmt.Sprintf(`; INSERT INTO osm_feeds.parking_osm (osm_type, osm_id, version, timestamp, tags, geom, point)
			SELECT CASE ST_Dimension(g) WHEN 0 THEN 'n' ELSE 'w' END, %d, 1, '2026-01-01', '%s', g, ST_Centroid(g) FROM ST_GeomFromText('%s', 4326) g`, id, tags, wkt)
	}
	// Car parkings with single spaces inside after each of these, when there are any.
	withSpaces := map[string]float64{"surface, too small, with a node inside": 1, "ticket machine at a free parking, more spaces than the capacity": 1,
		"a smaller parking drawn over it, a space drawn too large, an open line": 1, "a relation with its polygon": 1}
	// The same parkings on the map: marked as points, and counted apart in the clusters.
	spacesOnMap := func(name string) {
		t.Helper()
		_, fc := get(t, h, "/v1/parkings?bbox=9.4,45.4,9.6,45.6")
		points, clustered := 0.0, 0.0
		for _, f := range fc["features"].([]any) {
			if f.(map[string]any)["properties"].(map[string]any)["has_spaces"] == true {
				points++
			}
		}
		_, fc = get(t, h, "/v1/parkings?bbox=9.4,45.4,9.6,45.6&limit=1")
		for _, f := range fc["features"].([]any) {
			for key, n := range f.(map[string]any)["properties"].(map[string]any)["counts"].(map[string]any) {
				if strings.HasSuffix(key, "|spaces") {
					clustered += n.(float64)
				}
			}
		}
		if want := withSpaces[name]; points != want || clustered != want {
			t.Errorf("%s: %v points and %v in clusters with spaces inside, want %v", name, points, clustered, want)
		}
	}
	const area = "POLYGON((9.5 45.5, 9.501 45.5, 9.501 45.501, 9.5 45.501, 9.5 45.5))" // about 78 x 111 m
	for _, c := range []struct {
		name, sql string
		want      map[string]string
	}{
		{"alone", "SELECT" + add(50, `{"amenity": "parking", "parking": "underground", "fee": "yes", "capacity": "100"}`, area) +
			add(51, `{"amenity": "bicycle_parking"}`, "POINT(9.5005 45.5005)"), map[string]string{"w50": "no_entrance no_payment", "n51": ""}},
		{"entrance and gate", "SELECT" + add(52, `{"amenity": "parking_entrance", "parking": "underground"}`, "POINT(9.5015 45.5)") +
			add(53, `{"barrier": "lift_gate"}`, "POINT(9.5005 45.4999)"), map[string]string{"w50": "", "n51": "", "n52": "", "n53": ""}},
		{"gate too far, not shown", "UPDATE osm_feeds.parking_osm SET geom = ST_SetSRID(ST_MakePoint(9.5005, 45.498), 4326), updated_at = clock_timestamp() WHERE osm_id = 53",
			map[string]string{"w50": "no_payment", "n51": "", "n52": ""}},
		{"ticket machine there, but alone", `UPDATE osm_feeds.parking_osm SET tags = '{"vending": "parking_tickets"}', geom = ST_SetSRID(ST_MakePoint(9.5005, 45.4985), 4326), updated_at = clock_timestamp() WHERE osm_id = 53`,
			map[string]string{"w50": "", "n51": "", "n52": "", "n53": "machine_alone machine_tag"}},
		{"a street with parking lanes", `UPDATE osm_feeds.parking_osm SET tags = '{"amenity": "vending_machine", "vending": "parking_tickets"}', updated_at = clock_timestamp() WHERE osm_id = 53` +
			add(56, `{"highway": "residential", "parking:left": "lane"}`, "LINESTRING(9.5 45.4983, 9.501 45.4983)"),
			map[string]string{"w50": "", "n51": "", "n52": "", "n53": ""}},
		{"entrance removed", "DELETE FROM osm_feeds.parking_osm WHERE osm_id = 52", map[string]string{"w50": "no_entrance", "n51": "", "n53": ""}},
		{"surface, too small, with a node inside", `UPDATE osm_feeds.parking_osm SET tags = '{"amenity": "parking", "capacity": "9000", "capacity:disabled": "1"}', updated_at = clock_timestamp() WHERE osm_id = 50` +
			add(54, `{"amenity": "parking"}`, "POINT(9.5005 45.5005)") + add(55, `{"amenity": "parking_space", "parking_space": "disabled", "capacity": "2"}`, "POINT(9.5002 45.5005)"),
			map[string]string{"w50": "disabled_spaces capacity_area", "n51": "", "n53": "", "n54": "duplicate", "n55": ""}},
		{"ticket machine at a free parking, more spaces than the capacity", `UPDATE osm_feeds.parking_osm SET tags = '{"amenity": "parking", "fee": "no", "capacity": "1"}', updated_at = clock_timestamp() WHERE osm_id = 50;
			UPDATE osm_feeds.parking_osm SET geom = ST_SetSRID(ST_MakePoint(9.5005, 45.49998), 4326), updated_at = clock_timestamp() WHERE osm_id = 53`,
			map[string]string{"w50": "capacity_area fee_missing spaces_capacity", "n51": "", "n53": "", "n54": "duplicate", "n55": ""}},
		{"a smaller parking drawn over it, a space drawn too large, an open line", "SELECT" +
			add(57, `{"amenity": "parking"}`, "POLYGON((9.5006 45.5, 9.501 45.5, 9.501 45.501, 9.5006 45.501, 9.5006 45.5))") +
			add(58, `{"amenity": "parking_space"}`, "POLYGON((9.5001 45.5001, 9.5003 45.5001, 9.5003 45.5003, 9.5001 45.5003, 9.5001 45.5001))") +
			add(59, `{"amenity": "parking"}`, "LINESTRING(9.501 45.5, 9.502 45.5)"),
			map[string]string{"w50": "capacity_area fee_missing spaces_capacity", "n51": "", "n53": "", "n54": "duplicate", "n55": "",
				"w57": "overlap", "w58": "space_area", "w59": "open_way"}},
		{"areas removed", "DELETE FROM osm_feeds.parking_osm WHERE osm_id IN (50, 57, 58, 59)",
			map[string]string{"n51": "", "n53": "machine_alone", "n54": "", "n55": "space_alone"}},
		{"a relation with its polygon", "SELECT" + add(60, `{"amenity": "parking"}`, "POINT(9.5005 45.5005)") + `;
			UPDATE osm_feeds.parking_osm SET osm_type = 'r', area = ST_Multi(ST_GeomFromText('` + area + `', 4326)) WHERE osm_id = 60`,
			map[string]string{"n51": "", "n53": "", "n54": "duplicate", "n55": "", "r60": "fee_missing"}},
	} {
		if got := flags(c.sql); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
		spacesOnMap(c.name)
		_, s := get(t, h, "/v1/stats")
		if got := s["vehicles"].(map[string]any)["car"].(map[string]any)["with_spaces"]; got != withSpaces[c.name] {
			t.Errorf("%s: %v parkings with spaces inside, want %v", c.name, got, withSpaces[c.name])
		}
	}
	_, one = get(t, h, "/v1/parkings/r60")
	p = one["properties"].(map[string]any)
	if p["spaces_inside"] != 2.0 || p["shape"].(map[string]any)["type"] != "MultiPolygon" {
		t.Errorf("details of a relation %v", p)
	}
	_, fc = get(t, h, "/v1/parkings?bbox=9.4,45.4,9.6,45.6&shapes=yes")
	for _, f := range fc["features"].([]any) {
		p := f.(map[string]any)["properties"].(map[string]any)
		if _, has := p["shape"]; has != (p["id"] == "r60") {
			t.Errorf("shape of %v: %v", p["id"], has)
		}
		if _, has := p["notes"]; has != (p["id"] == "n54" || p["id"] == "n55") {
			t.Errorf("notes of %v: %v", p["id"], p["notes"])
		}
	}
	if got := ids("&vehicles=bicycle"); !reflect.DeepEqual(got, map[string]bool{"n51": true}) {
		t.Errorf("bicycles: %v", got)
	}

	// A version with other filters waits for the updater to know them.
	exec(`UPDATE kv_state SET value = '{"at": "2026-12-22T08:00:00Z", "filters": ["nwr/amenity=parking"], "areas": true}' WHERE key = 'feed.registered';
		UPDATE osm_feeds.parking_osm SET updated_at = clock_timestamp() WHERE osm_id = 54; UPDATE osmu.subscription SET data_version = 99`)
	before := state(t, ctx, pool)
	if changed, err := feed.Sync(ctx, cfg, pool); err != nil || changed {
		t.Fatalf("read a feed with old filters: %v %v", changed, err)
	}
	n := registered
	if d := step(w); registered != n+1 || d.Generation != before.Generation+1 {
		t.Fatalf("%+v after %+v, registered %d after %d", d, before, registered, n)
	}
}

func state(t *testing.T, ctx context.Context, pool *pgxpool.Pool) feed.Data {
	t.Helper()
	var d feed.Data
	if _, err := db.GetState(ctx, pool, "data", &d); err != nil {
		t.Fatal(err)
	}
	return d
}

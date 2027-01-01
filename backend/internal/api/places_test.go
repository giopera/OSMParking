package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/giopera/OSMParking/backend/internal/compare"
	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/opendata"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

func TestOpenData(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	// Two datasets of the list, served from here. About 0.00001 degrees are a metre.
	racks := `[{"id_ras": "1", "stalli": "8", "longitude": "9.70000", "latitude": "45.70002"},
		{"id_ras": "2", "stalli": "8", "longitude": "9.70000", "latitude": "45.70007"},
		{"id_ras": "3", "stalli": "5", "longitude": "9.71000", "latitude": "45.70030"},
		{"id_ras": "4", "stalli": "5", "longitude": "9.72000", "latitude": "45.70000"}]`
	spaces := `{"features": [
		{"geometry": {"type": "Point", "coordinates": [9.7305, 45.7005]}, "properties": {"via": "ROMA", "numero": 1}},
		{"geometry": {"type": "Point", "coordinates": [9.74, 45.7]}, "properties": {"via": "MILANO", "numero": 1}}]}`
	broken := false
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case broken:
			http.Error(w, "no", http.StatusBadGateway)
		case r.URL.Path == "/racks":
			fmt.Fprint(w, racks)
		default:
			fmt.Fprint(w, spaces)
		}
	}))
	defer site.Close()
	all := opendata.Sources
	defer func() { opendata.Sources = all }()
	racksSource, spacesSource := *opendata.ByKey("bergamo-rastrelliere"), *opendata.ByKey("bologna-disabili")
	racksSource.URL, spacesSource.URL = site.URL+"/racks", site.URL+"/spaces"
	opendata.Sources = []opendata.Source{racksSource, spacesSource}

	ctx := context.Background()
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
	var real bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('osmu.object') IS NOT NULL").Scan(&real); err != nil || real {
		t.Fatal("DATABASE_URL is a real OSM updater database (or not readable)", err)
	}
	exec(fakeUpdater)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	add := func(typ string, id int, tags, wkt string) {
		t.Helper()
		exec(fmt.Sprintf(`INSERT INTO osm_feeds.parking_osm (osm_type, osm_id, version, timestamp, tags, geom, point)
			SELECT '%s', %d, 1, '2026-01-01', '%s', g, ST_Centroid(g) FROM ST_GeomFromText('%s', 4326) g`, typ, id, tags, wkt))
	}
	add("n", 10, `{"amenity": "bicycle_parking", "capacity": "16"}`, "POINT(9.7 45.7)")
	add("n", 11, `{"amenity": "bicycle_parking"}`, "POINT(9.71 45.7)")
	add("n", 12, `{"amenity": "bicycle_parking"}`, "POINT(9.72 45.701)") // 111 m from the closest
	add("n", 13, `{"amenity": "bicycle_parking"}`, "POINT(9.76 45.7)")   // not where the dataset is
	add("w", 20, `{"amenity": "parking"}`, "POLYGON((9.73 45.7, 9.731 45.7, 9.731 45.701, 9.73 45.701, 9.73 45.7))")
	add("n", 21, `{"amenity": "parking_space", "parking_space": "disabled"}`, "POINT(9.74 45.70001)")
	exec("INSERT INTO osmu.subscription VALUES ('parking_osm', 'ready', 1)")
	if err := db.SetState(ctx, pool, "feed.registered", feed.Registration{At: time.Now(), Filters: parking.Filters, Areas: true}); err != nil {
		t.Fatal(err)
	}
	h := New(cfg, pool)
	places := func() map[string]string {
		t.Helper()
		_, fc := get(t, h, "/v1/places?bbox=9,45,10,46")
		out := map[string]string{}
		for _, f := range fc["features"].([]any) {
			p := f.(map[string]any)["properties"].(map[string]any)
			out[p["id"].(string)] = fmt.Sprint(p["match"], " ", p["spaces"])
		}
		return out
	}

	// Places that are not compared yet are not on the map.
	if err := compare.Read(ctx, pool, "test", false); err != nil {
		t.Fatal(err)
	}
	if got := places(); len(got) != 0 {
		t.Fatalf("not compared: %v", got)
	}
	if err := compare.Read(ctx, pool, "test", false); err != nil { // the second dataset
		t.Fatal(err)
	}
	if due, err := compare.Due(ctx, pool); due || err != nil {
		t.Fatal("due without OSM data", err)
	}
	sync := func() {
		t.Helper()
		if _, err := feed.Sync(ctx, cfg, pool); err != nil {
			t.Fatal(err)
		}
		if err := compare.Run(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if due, err := compare.Due(ctx, pool); due || err != nil {
		t.Fatal("due after the comparison", err)
	}
	const space = "bologna-disabili:9.74000,45.70000"
	want := map[string]string{
		"bergamo-rastrelliere:1": "near ok", "bergamo-rastrelliere:2": "shared ok", // 8 + 8 = 16
		"bergamo-rastrelliere:3": "probable missing", "bergamo-rastrelliere:4": "missing none",
		"bergamo-rastrelliere:osm-n12":      "osm_only none",
		"bologna-disabili:9.73050,45.70050": "partial none", space: "near ok",
	}
	if got := places(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}

	_, fc := get(t, h, "/v1/places?bbox=6,35,19,48&limit=1&grid=1&kinds=disabled")
	counts := fc["features"].([]any)[0].(map[string]any)["properties"].(map[string]any)["counts"]
	if fc["clustered"] != true || !reflect.DeepEqual(counts, map[string]any{"near|ok|disabled": 1.0, "partial|none|disabled": 1.0}) {
		t.Errorf("clusters %v", fc)
	}
	_, one := get(t, h, "/v1/places/bergamo-rastrelliere:2")
	p := one["properties"].(map[string]any)
	if o := p["osm"].(map[string]any); o["id"] != "n10" || o["capacity"] != 16.0 || o["other_places"] != 1.0 || p["capacity"] != 8.0 ||
		p["dataset"].(map[string]any)["town"] != "Bergamo" {
		t.Errorf("details %v", p)
	}
	_, d := get(t, h, "/v1/datasets")
	if first := d["datasets"].([]any)[0].(map[string]any); first["total"] != 4.0 || first["found"] != 3.0 || first["error"] != nil {
		t.Errorf("datasets %v", first)
	}
	for path, code := range map[string]int{"/v1/places": 400, "/v1/places?bbox=6,35,19,48&kinds=x": 400, "/v1/places/bergamo-rastrelliere:99": 404,
		"/v1/places/x:1": 404, "/v1/places/n1": 404, "/v1/places/bergamo-rastrelliere:osm-n12": 200, "/v1/places/bergamo-rastrelliere:4": 200} {
		if r, _ := get(t, h, path); r.Code != code {
			t.Errorf("%s: %d, want %d", path, r.Code, code)
		}
	}

	// The same result keeps the generation, so that browsers keep their cache.
	r1, _ := get(t, h, "/v1/places?bbox=9,45,10,46")
	sync()
	if r2, _ := get(t, h, "/v1/places?bbox=9,45,10,46", "If-None-Match", r1.Header().Get("ETag")); r2.Code != 304 {
		t.Errorf("status %d without changes", r2.Code)
	}

	// A site that is down, or a list cut short, keeps the old places.
	for _, short := range []bool{false, true} {
		broken, racks = !short, `[{"id_ras": "1", "stalli": "8", "longitude": "9.70000", "latitude": "45.70002"}]`
		exec("UPDATE dataset SET tried_at = now() - interval '2 days'")
		if err := compare.Read(ctx, pool, "test", true); err != nil {
			t.Fatal(err)
		}
		if got := places(); !reflect.DeepEqual(got, want) {
			t.Errorf("short %v: %v", short, got)
		}
		_, s := get(t, h, "/v1/status")
		failed := []any{"bergamo-rastrelliere"}
		if !short {
			failed = append(failed, "bologna-disabili")
		}
		if !slices.Equal(s["datasets_failed"].([]any), failed) {
			t.Errorf("short %v: failed %v", short, s["datasets_failed"])
		}
	}

	// An OSM object removed, and a dataset no longer in the list.
	exec("DELETE FROM osm_feeds.parking_osm WHERE osm_id = 21; UPDATE osmu.subscription SET data_version = 2")
	sync()
	if got := places()[space]; got != "missing none" {
		t.Errorf("object removed: %s", got)
	}
	opendata.Sources = opendata.Sources[1:]
	if err := compare.Read(ctx, pool, "test", true); err != nil {
		t.Fatal(err)
	}
	if due, err := compare.Due(ctx, pool); !due || err != nil {
		t.Error("not due after a dataset was removed", err)
	}
	if got := places(); len(got) != 2 {
		t.Errorf("dataset removed: %v", got)
	}
}

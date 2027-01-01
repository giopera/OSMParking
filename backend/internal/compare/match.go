package compare

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/feed"
	"github.com/giopera/OSMParking/backend/internal/opendata"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

// ModelVersion changes when the same data gives a different comparison.
const ModelVersion = 1

// Match says whether a place of a dataset is on OSM. Stored in the database.
type Match int16

const (
	Near     Match = iota // an object of its own, close
	Probable              // an object of its own, not so close
	Shared                // one object on OSM for several places
	Partial               // OSM has the parking without this detail: disabled spaces, or only the entrance
	Missing
	OSMOnly    // an OSM object that the dataset lacks
	Pending    // not compared yet
	numMatches = iota - 1
)

// Matches are the API names, without Pending.
var Matches = [numMatches]string{"near", "probable", "shared", "partial", "missing", "osm_only"}

func (m Match) String() string { return Matches[m] }

// Found reports whether the place is on OSM.
func (m Match) Found() bool { return m <= Shared }

// Spaces compares the number of spaces. Stored in the database.
type Spaces int16

const (
	SpacesSame   Spaces = iota
	SpacesAbsent        // OSM does not say how many
	SpacesDiffer
	NoSpaces  // nothing to compare
	numSpaces = iota
)

// SpacesNames are the API names.
var SpacesNames = [numSpaces]string{"ok", "missing", "conflict", "none"}

func (s Spaces) String() string { return SpacesNames[s] }

const (
	matchEvery = 15 * time.Minute
	// Around the places of a dataset, in metres: there it should list everything.
	covered = 250
)

// Distances in metres, by opendata.Kind. Chosen on the real data: moving the
// datasets 150 m away, as many places as by chance fall within them.
var rules = [...]struct{ near, probable float64 }{
	opendata.Bicycle:    {15, 40},
	opendata.Car:        {20, 50},
	opendata.Disabled:   {15, 30},
	opendata.Motorcycle: {15, 30},
	opendata.Meter:      {15, 30},
}

const (
	maxDistance = 50
	// How far is OSM's object without the detail (Partial): a parking without
	// disabled spaces must be right there, an entrance may be around the corner.
	hostDistance, entranceDistance = 3, 30
	// Single disabled spaces are preferred to parkings that have some.
	lotPenalty = 5
	// A parking with many spaces is not a tiny one next to it.
	bigParking, minArea = 50, 3
)

// objects is the condition for an OSM object p to be of the kind of a place pl.
var objects = strings.NewReplacer(
	"$car", fmt.Sprint(int(parking.Car)), "$bicycle", fmt.Sprint(int(parking.Bicycle)), "$motorcycle", fmt.Sprint(int(parking.Motorcycle)),
	"$space", fmt.Sprint(int(parking.KindSpace)), "$payment", fmt.Sprint(int(parking.KindPayment)), "$disabled", fmt.Sprint(int(parking.Disabled)),
).Replace(`CASE pl.kind
	WHEN 0 THEN p.kind < $space AND (p.vehicle = $bicycle OR (pl.mixed AND p.vehicle = $motorcycle))
	WHEN 1 THEN p.kind < $space AND p.vehicle = $car
	WHEN 2 THEN p.kind <= $space AND p.vehicle = $car AND p.reserved & $disabled <> 0
	WHEN 3 THEN p.kind < $space AND p.vehicle = $motorcycle
	WHEN 4 THEN p.kind = $payment END`)

var hosts = fmt.Sprintf(`CASE pl.kind
	WHEN 1 THEN p.kind = %d
	WHEN 2 THEN p.kind < %d AND p.vehicle = %d AND p.level = %d AND p.reserved & %d = 0 END`,
	parking.KindEntrance, parking.KindSpace, parking.Car, parking.Ground, parking.Disabled)

// capacity is the number of spaces of an OSM object for the kind of pl.
var capacity = fmt.Sprintf(`CASE WHEN p.kind = %d THEN COALESCE(p.capacity, 1) WHEN pl.kind = %d THEN p.disabled ELSE p.capacity END`,
	parking.KindSpace, opendata.Disabled)

type placeKey struct{ source, ref string }

type osmKey struct {
	typ string
	id  int64
}

// pair is a place and an OSM object close to it.
type pair struct {
	place    placeKey
	object   osmKey
	kind     opendata.Kind
	mixed    bool
	wanted   *int32  // spaces in the dataset
	got      *int32  // spaces on OSM
	single   bool    // the OSM object is for one place only: a single space, a ticket machine
	host     bool    // see Partial
	distance float64 // metres
	rank     float64 // distance, corrected by preference
	x, y     float64 // the point of the object closest to the place
}

type result struct {
	pair
	match  Match
	spaces Spaces
}

// State describes the comparison (kv_state "compare").
type State struct {
	Generation    int64     `json:"generation"` // when the result last changed: grows with every change
	BuiltAt       time.Time `json:"built_at"`
	OSMGeneration int       `json:"osm_generation"`
	Model         int       `json:"model"`
}

// Due reports whether the comparison is out of date.
func Due(ctx context.Context, q db.Querier) (bool, error) {
	var st State
	var data feed.Data
	if _, err := db.GetState(ctx, q, "compare", &st); err != nil {
		return false, err
	}
	if _, err := db.GetState(ctx, q, "data", &data); err != nil || data.Generation == 0 {
		return false, err
	}
	if st.Model != ModelVersion || (st.OSMGeneration != data.Generation && time.Since(st.BuiltAt) >= matchEvery) {
		return true, nil
	}
	var pending bool
	err := q.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM place WHERE match = $1)", Pending).Scan(&pending)
	return pending, err
}

// Run compares all the places with OSM and stores what changed.
func Run(ctx context.Context, pool *pgxpool.Pool) error {
	start := time.Now()
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var st State
		var data feed.Data
		if _, err := db.GetState(ctx, tx, "compare", &st); err != nil {
			return err
		}
		if _, err := db.GetState(ctx, tx, "data", &data); err != nil {
			return err
		}
		pairs, err := readPairs(ctx, tx)
		if err != nil {
			return err
		}
		results, used := assign(pairs)
		changed, err := save(ctx, tx, results, used)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Second)
		if changed > 0 || st.Model != ModelVersion {
			st.Generation = max(st.Generation+1, now.Unix())
			slog.Info("open data compared", "changed", changed, "took", time.Since(start).Round(time.Millisecond))
		}
		st.BuiltAt, st.OSMGeneration, st.Model = now, data.Generation, ModelVersion
		return db.SetState(ctx, tx, "compare", st)
	})
}

func readPairs(ctx context.Context, tx pgx.Tx) ([]pair, error) {
	rows, err := tx.Query(ctx, fmt.Sprintf(`
		SELECT source, ref, kind, mixed, wanted, typ, id, got, single, host, distance, ST_X(closest), ST_Y(closest) FROM (
			SELECT pl.source, pl.ref, pl.kind, pl.mixed, pl.capacity AS wanted, p.osm_type::text AS typ, p.osm_id AS id, %[1]s AS got,
				p.kind >= %[2]d AS single, NOT %[3]s AS host, ST_Distance(p.shape::geography, pl.geom::geography) AS distance,
				ST_ClosestPoint(p.shape, pl.geom) AS closest, p.level = %[5]d AND ST_Dimension(p.shape) = 2 AS ground, p.shape
			FROM place pl JOIN parking p ON p.shape && ST_Expand(pl.geom, 0.0007, 0.00046) AND (%[3]s OR %[4]s)
			WHERE pl.match <> $1
		) t
		WHERE distance <= $2 AND NOT (kind = %[6]d AND COALESCE(wanted, 0) >= %[7]d AND NOT host
			AND (COALESCE(got < wanted / 4, false) OR (ground AND ST_Area(shape::geography) < wanted * %[8]d)))`,
		capacity, parking.KindSpace, objects, hosts, parking.Ground, opendata.Car, bigParking, minArea), OSMOnly, maxDistance)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p pair, err error) {
		err = row.Scan(&p.place.source, &p.place.ref, &p.kind, &p.mixed, &p.wanted, &p.object.typ, &p.object.id, &p.got, &p.single, &p.host,
			&p.distance, &p.x, &p.y)
		p.rank = p.distance
		if p.kind == opendata.Disabled && !p.single {
			p.rank += lotPenalty
		}
		return p, err
	})
}

// assign gives each place its OSM object, the closest pairs first. used are the
// objects that belong to a place of each source, also when they are more than
// the places: three racks on OSM can be one in the dataset.
func assign(pairs []pair) (results []result, used map[string]map[osmKey]bool) {
	slices.SortFunc(pairs, func(a, b pair) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.place.source, b.place.source), cmp.Compare(a.place.ref, b.place.ref),
			cmp.Compare(a.object.typ, b.object.typ), cmp.Compare(a.object.id, b.object.id))
	})
	used = map[string]map[osmKey]bool{}
	found := map[placeKey]int{} // index in results
	taken := func(p pair) bool { return used[p.place.source][p.object] }
	add := func(p pair, m Match) {
		found[p.place] = len(results)
		results = append(results, result{p, m, NoSpaces})
		if m != Partial {
			if used[p.place.source] == nil {
				used[p.place.source] = map[osmKey]bool{}
			}
			used[p.place.source][p.object] = true
		}
	}
	each := func(f func(pair)) {
		for _, p := range pairs {
			if _, done := found[p.place]; !done {
				f(p)
			}
		}
	}
	each(func(p pair) {
		if !p.host && p.distance <= rules[p.kind].near && !taken(p) {
			add(p, Near)
		}
	})
	each(func(p pair) {
		if !p.host && p.distance <= rules[p.kind].near && !p.single { // taken by another place
			add(p, Shared)
		}
	})
	each(func(p pair) {
		if !p.host && p.distance <= rules[p.kind].probable && !taken(p) {
			add(p, Probable)
		}
	})
	each(func(p pair) {
		if p.host && ((p.kind == opendata.Disabled && p.distance <= hostDistance) || (p.kind == opendata.Car && p.distance <= entranceDistance)) {
			add(p, Partial)
		}
	})

	// Spaces: the places that share an object are added up, and so are the
	// other objects next to them.
	type group struct {
		wanted, got     int32
		unknown, absent bool
		members         []int
	}
	type groupKey struct {
		source string
		object osmKey
	}
	groups := map[groupKey]*group{}
	for i, r := range results {
		if r.match == Partial {
			continue
		}
		k := groupKey{r.place.source, r.object}
		g := groups[k]
		if g == nil {
			g = &group{absent: r.got == nil}
			if r.got != nil {
				g.got = *r.got
			}
			groups[k] = g
		}
		g.members = append(g.members, i)
		if r.wanted == nil || r.mixed {
			g.unknown = true
		} else {
			g.wanted += *r.wanted
		}
	}
	for _, p := range pairs {
		i, ok := found[p.place]
		if !ok || p.host || taken(p) || !results[i].match.Found() || p.distance > rules[p.kind].near {
			continue
		}
		used[p.place.source][p.object] = true
		g := groups[groupKey{p.place.source, results[i].object}]
		if p.got == nil {
			g.absent = true
		} else {
			g.got += *p.got
		}
	}
	for _, g := range groups {
		s := SpacesSame
		switch diff := max(g.wanted-g.got, g.got-g.wanted); {
		case g.unknown || results[g.members[0]].kind == opendata.Meter:
			s = NoSpaces
		case g.absent:
			s = SpacesAbsent
		case diff > g.wanted/10: // counted on different days, or a garage's round number
			s = SpacesDiffer
		}
		for _, i := range g.members {
			results[i].spaces = s
			if !g.absent {
				got := g.got
				results[i].got = &got
			} else {
				results[i].got = nil
			}
		}
	}
	return results, used
}

// save writes the results and returns how many rows changed.
func save(ctx context.Context, tx pgx.Tx, results []result, used map[string]map[osmKey]bool) (changed int64, err error) {
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE result (source text, ref text, match smallint, spaces smallint, osm_type char(1), osm_id bigint,
			osm_geom geometry, x float8, y float8, osm_capacity int, distance real) ON COMMIT DROP;
		CREATE TEMP TABLE used (kind smallint, osm_type char(1), osm_id bigint) ON COMMIT DROP`); err != nil {
		return 0, err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"result"},
		[]string{"source", "ref", "match", "spaces", "osm_type", "osm_id", "x", "y", "osm_capacity", "distance"},
		pgx.CopyFromSlice(len(results), func(i int) ([]any, error) {
			r := results[i]
			return []any{r.place.source, r.place.ref, int16(r.match), int16(r.spaces), r.object.typ, r.object.id, r.x, r.y, r.got, float32(r.distance)}, nil
		})); err != nil {
		return 0, err
	}
	var usedRows [][]any
	for source, objects := range used {
		if s := opendata.ByKey(source); s != nil {
			for o := range objects {
				usedRows = append(usedRows, []any{int16(s.Kind), o.typ, o.id})
			}
		}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"used"}, []string{"kind", "osm_type", "osm_id"}, pgx.CopyFromRows(usedRows)); err != nil {
		return 0, err
	}
	var complete []string // the datasets that should list everything
	for _, s := range opendata.Sources {
		if !s.Partial {
			complete = append(complete, s.Key)
		}
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"ANALYZE result, used", nil},
		{`UPDATE result SET osm_geom = ST_SetSRID(ST_MakePoint(x, y), 4326)`, nil},
		{`UPDATE place pl SET match = n.match, spaces = n.spaces, osm_type = n.osm_type, osm_id = n.osm_id, osm_geom = n.osm_geom,
				osm_capacity = n.osm_capacity, distance = n.distance
			FROM (SELECT q.source, q.ref, COALESCE(r.match, $1) AS match, COALESCE(r.spaces, $2) AS spaces, r.osm_type, r.osm_id, r.osm_geom,
				r.osm_capacity, r.distance FROM place q LEFT JOIN result r USING (source, ref) WHERE q.match <> $3) n
			WHERE pl.source = n.source AND pl.ref = n.ref AND
				(pl.match, pl.spaces, pl.osm_type, pl.osm_id, pl.osm_geom::bytea, pl.osm_capacity, pl.distance) IS DISTINCT FROM
				(n.match, n.spaces, n.osm_type, n.osm_id, n.osm_geom::bytea, n.osm_capacity, n.distance)`,
			[]any{int16(Missing), int16(NoSpaces), int16(OSMOnly)}},
		// What OSM has and the closest dataset of that kind does not.
		{fmt.Sprintf(`CREATE TEMP TABLE extra ON COMMIT DROP AS
			SELECT DISTINCT ON (pl.kind, p.osm_type, p.osm_id) pl.source, 'osm-' || p.osm_type || p.osm_id AS ref, pl.kind, p.geom,
				p.osm_type, p.osm_id, %s AS osm_capacity
			FROM place pl JOIN parking p ON p.geom && ST_Expand(pl.geom, 0.0034, 0.0023) AND ST_DWithin(p.geom::geography, pl.geom::geography, %d)
				AND NOT (p.kind < %d AND p.vehicle = %d AND pl.kind = %d) AND %s
			WHERE pl.match <> %d AND pl.source = ANY ('{%s}')
				AND NOT EXISTS (SELECT 1 FROM used u WHERE u.kind = pl.kind AND u.osm_type = p.osm_type AND u.osm_id = p.osm_id)
			ORDER BY pl.kind, p.osm_type, p.osm_id, pl.geom <-> p.geom, pl.ref`,
			capacity, covered, parking.KindSpace, parking.Motorcycle, opendata.Bicycle, objects, OSMOnly, strings.Join(complete, ",")), nil},
		{`DELETE FROM place pl WHERE match = $1 AND NOT EXISTS (SELECT 1 FROM extra e WHERE e.source = pl.source AND e.ref = pl.ref)`,
			[]any{int16(OSMOnly)}},
		{`INSERT INTO place AS pl (source, ref, kind, geom, match, spaces, osm_type, osm_id, osm_capacity)
			SELECT source, ref, kind, geom, $1, $2, osm_type, osm_id, osm_capacity FROM extra
			ON CONFLICT (source, ref) DO UPDATE SET geom = EXCLUDED.geom, osm_capacity = EXCLUDED.osm_capacity
			WHERE (pl.geom::bytea, pl.osm_capacity) IS DISTINCT FROM (EXCLUDED.geom::bytea, EXCLUDED.osm_capacity)`,
			[]any{int16(OSMOnly), int16(NoSpaces)}},
	} {
		tag, err := tx.Exec(ctx, q.sql, q.args...)
		if err != nil {
			return 0, err
		}
		if strings.Contains(q.sql, " place ") && !strings.HasPrefix(q.sql, "CREATE") {
			changed += tag.RowsAffected()
		}
	}
	return changed, nil
}

package feed

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/giopera/OSMParking/backend/internal/config"
	"github.com/giopera/OSMParking/backend/internal/db"
	"github.com/giopera/OSMParking/backend/internal/parking"
)

const (
	// Distances of the checks, in metres.
	entranceDistance = 100
	barrierDistance  = 60
	ticketDistance   = 200
	chargingDistance = 100
	machineDistance  = 50
	// The largest of them in degrees, with a margin: a box that surely holds
	// everything within that distance, up to 48° of latitude.
	reachX, reachY = 0.0028, 0.0019
	// "Touching" and "next to", in degrees: 4 to 5.5 m and 15 to 22 m in Italy.
	// Precise enough there, and much faster than metres.
	touching, nextTo = 0.00005, 0.0002
	// Square metres for one space, access lanes included. A car alone covers
	// about 8.
	minLotArea, maxLotArea = 7, 100
	// Square metres of a single space for a car, usually 10 to 15.
	minSpaceArea, maxSpaceArea = 5, 40
	// Above this many changes, check everything again.
	checkAll = 20000
)

// In the conditions below, p is the object to check. Parkings are the kinds
// before KindSpace.
var (
	isLot  = fmt.Sprintf("p.kind < %d", parking.KindSpace)
	isArea = "ST_Dimension(p.shape) = 2"

	rules = []struct {
		flag parking.Flag
		when string
	}{
		{parking.NoEntrance, asks(parking.CheckEntrance) + " AND NOT " + near(parking.Entrance, entranceDistance)},
		{parking.NoPayment, asks(parking.CheckPayment) + " AND NOT " + near(parking.Barrier, barrierDistance) +
			" AND NOT " + near(parking.TicketMachine, ticketDistance)},
		{parking.NoChargingStation, asks(parking.CheckCharging) + " AND NOT " + near(parking.ChargingStation, chargingDistance)},
		{parking.Duplicate, isLot + " AND ST_Dimension(p.shape) = 0 AND " + anyLot(`a.vehicle = p.vehicle AND a.level = p.level
			AND ST_Dimension(a.shape) = 2 AND ST_Intersects(a.shape, p.shape)`)},
		{parking.DisabledSpaces, fmt.Sprintf("%s AND p.vehicle = %d AND p.disabled IS NOT NULL AND %s AND %s > p.disabled",
			isLot, parking.Car, isArea, spacesInside(parking.Disabled))},
		{parking.CapacityArea, fmt.Sprintf("%s AND p.capacity > 0 AND %s AND ST_Area(p.shape::geography) / p.capacity NOT BETWEEN %d AND %d",
			asks(parking.CheckArea), isArea, minLotArea, maxLotArea)},
		{parking.MachineAlone, fmt.Sprintf(`%s AND NOT %s AND NOT EXISTS (SELECT 1 FROM parking a
			WHERE a.kind <= %d AND a.vehicle IN (%d, %d) AND %s)`, asks(parking.CheckMachine), near(parking.StreetParking, machineDistance),
			parking.KindSpace, parking.Car, parking.Motorcycle, within("a", machineDistance))},
		{parking.SpaceAlone, fmt.Sprintf("p.kind = %d AND NOT %s", parking.KindSpace,
			anyLot(fmt.Sprintf("ST_DWithin(a.shape, p.shape, %g)", touching)))},
		{parking.FeeMissing, fmt.Sprintf(`%s AND %s AND EXISTS (SELECT 1 FROM facility f WHERE f.kind & %d <> 0 AND ST_DWithin(f.shape, p.shape, %g))`,
			asks(parking.CheckFee), isArea, parking.TicketMachine, touching)},
		{parking.SpacesCapacity, fmt.Sprintf("%s AND p.vehicle = %d AND p.level = %d AND p.capacity > 0 AND %s AND %s > p.capacity",
			isLot, parking.Car, parking.Ground, isArea, spacesInside(0))},
		{parking.SpaceArea, fmt.Sprintf("%s AND %s AND ST_Area(p.shape::geography) / GREATEST(p.capacity, 1) NOT BETWEEN %d AND %d",
			asks(parking.CheckSpaceArea), isArea, minSpaceArea, maxSpaceArea)},
		{parking.OpenWay, asks(parking.CheckClosed) + " AND ST_Dimension(p.shape) = 1"},
		// The smaller of the two is flagged. ST_Intersection fails on invalid polygons.
		{parking.Overlap, isLot + " AND " + isArea + " AND ST_IsValid(p.shape) AND " + anyLot(`a.vehicle = p.vehicle AND a.level = p.level
			AND ST_Dimension(a.shape) = 2 AND ST_Intersects(a.shape, p.shape)
			AND (ST_Area(a.shape), a.osm_type, a.osm_id) > (ST_Area(p.shape), p.osm_type, p.osm_id)
			AND CASE WHEN ST_IsValid(a.shape) THEN ST_Area(ST_Intersection(a.shape, p.shape)) > ST_Area(p.shape) / 2 ELSE false END`)},
		{parking.OnNode, asks(parking.CheckNode) + " AND p.osm_type = 'n'"},
	}
)

func asks(c parking.Check) string { return fmt.Sprintf("p.checks & %d <> 0", c) }

// within reports whether p is at most so many metres from the row alias.
func within(alias string, metres int) string {
	return fmt.Sprintf("%[1]s.shape && ST_Expand(p.shape, %[2]g, %[3]g) AND ST_DWithin(%[1]s.shape::geography, p.shape::geography, %[4]d)",
		alias, reachX, reachY, metres)
}

func near(kind parking.Facility, metres int) string {
	return fmt.Sprintf("EXISTS (SELECT 1 FROM facility f WHERE f.kind & %d <> 0 AND %s)", kind, within("f", metres))
}

func anyLot(condition string) string {
	return fmt.Sprintf("EXISTS (SELECT 1 FROM parking a WHERE a.kind < %d AND %s)", parking.KindSpace, condition)
}

// spacesInside counts the single spaces mapped in p, all or of one type.
func spacesInside(t parking.Reserved) string {
	return fmt.Sprintf(`(SELECT sum(COALESCE(s.capacity, 1)) FROM parking s
		WHERE s.kind = %d AND (%[2]d = 0 OR s.reserved & %[2]d <> 0) AND ST_Intersects(p.shape, s.geom))`, parking.KindSpace, t)
}

// hasSpaces reports whether p is a parking with single spaces mapped in its area.
var hasSpaces = fmt.Sprintf(`%s AND %s AND EXISTS (SELECT 1 FROM parking s WHERE s.kind = %d AND ST_Intersects(p.shape, s.geom))`,
	isLot, isArea, parking.KindSpace)

// flagsSQL computes the flags of the objects listed in the table `dirty`,
// whether they are on the map and whether they have spaces mapped inside.
var flagsSQL = func() string {
	flags := "p.tag_flags"
	for _, r := range rules {
		flags += fmt.Sprintf("\n\t\t\t| CASE WHEN %s THEN %d ELSE 0 END", r.when, r.flag)
	}
	return fmt.Sprintf(`
	UPDATE parking p SET flags = n.flags, shown = n.shown, has_spaces = n.has_spaces FROM (
		SELECT p.osm_type, p.osm_id, %s AS flags,
			CASE p.show
				WHEN %d THEN EXISTS (SELECT 1 FROM parking a WHERE a.kind <= %d AND ST_DWithin(a.shape, p.shape, %g))
				WHEN %d THEN NOT %s
				ELSE true END AS shown,
			%s AS has_spaces
		FROM parking p JOIN dirty USING (osm_type, osm_id)
	) n
	WHERE p.osm_type = n.osm_type AND p.osm_id = n.osm_id AND (p.flags, p.shown, p.has_spaces) <> (n.flags, n.shown, n.has_spaces)`,
		flags, parking.NearParking, parking.KindSpace, nextTo, parking.WithoutParking, anyLot("ST_Intersects(a.shape, p.shape)"), hasSpaces)
}()

// Sync brings the tables `parking` and `facility` in line with the feed: only
// the rows that changed are read and written, in one transaction, and only the
// parkings near a change are checked again. It returns whether the map changed.
func Sync(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) (bool, error) {
	changed := false
	// One snapshot for the feed, its version and the tables.
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) (err error) {
		changed, err = sync(ctx, cfg, tx)
		return err
	})
	return changed, err
}

func sync(ctx context.Context, cfg *config.Config, tx pgx.Tx) (bool, error) {
	view := View(cfg)
	start := time.Now()
	var data Data
	if _, err := db.GetState(ctx, tx, "data", &data); err != nil {
		return false, err
	}
	st, err := ReadState(ctx, tx, cfg)
	if err != nil {
		return false, err
	}
	if st == nil || st.Status != "ready" {
		return false, nil // never show a partial import
	}
	var reg Registration
	if _, err := db.GetState(ctx, tx, "feed.registered", &reg); err != nil {
		return false, err
	}
	if !reg.Current() {
		return false, nil // the feed is still the one of an earlier version
	}

	put, facilities, read, err := readChanges(ctx, tx, view, data.Model != parking.ModelVersion)
	if err != nil {
		return false, err
	}
	// `area` is where something changed, before and after; `dirty` the parkings to check.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE read (osm_type char(1), osm_id bigint, PRIMARY KEY (osm_type, osm_id)) ON COMMIT DROP;
		CREATE TEMP TABLE put (osm_type char(1), osm_id bigint, vehicle smallint, kind smallint, reserved smallint, capacity integer,
			disabled integer, level smallint, show smallint, checks smallint, tag_flags integer) ON COMMIT DROP;
		CREATE TEMP TABLE put_facility (osm_type char(1), osm_id bigint, kind smallint) ON COMMIT DROP;
		CREATE TEMP TABLE area (geom geometry) ON COMMIT DROP;
		CREATE TEMP TABLE dirty (osm_type char(1), osm_id bigint, PRIMARY KEY (osm_type, osm_id)) ON COMMIT DROP`); err != nil {
		return false, err
	}
	for _, t := range []struct {
		name string
		cols []string
		rows [][]any
	}{
		{"read", []string{"osm_type", "osm_id"}, read},
		{"put", []string{"osm_type", "osm_id", "vehicle", "kind", "reserved", "capacity", "disabled", "level", "show", "checks", "tag_flags"}, put},
		{"put_facility", []string{"osm_type", "osm_id", "kind"}, facilities},
	} {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{t.name}, t.cols, pgx.CopyFromRows(t.rows)); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, "ANALYZE read, put, put_facility"); err != nil {
		return false, err
	}

	// Out: what left the feed, and every row read again (put back below if it still counts).
	var gone int64
	if err := tx.QueryRow(ctx, `
		WITH old AS (
			DELETE FROM parking p
			WHERE NOT EXISTS (SELECT 1 FROM `+view+` f WHERE f.osm_type = p.osm_type AND f.osm_id = p.osm_id)
			   OR EXISTS (SELECT 1 FROM read r WHERE r.osm_type = p.osm_type AND r.osm_id = p.osm_id
			      AND NOT EXISTS (SELECT 1 FROM put n WHERE n.osm_type = r.osm_type AND n.osm_id = r.osm_id))
			RETURNING shape
		), old_facility AS (
			DELETE FROM facility p
			WHERE NOT EXISTS (SELECT 1 FROM `+view+` f WHERE f.osm_type = p.osm_type AND f.osm_id = p.osm_id)
			   OR EXISTS (SELECT 1 FROM read r WHERE r.osm_type = p.osm_type AND r.osm_id = p.osm_id)
			RETURNING shape
		), moved AS (
			SELECT p.shape FROM parking p JOIN put USING (osm_type, osm_id)
		), a AS (
			INSERT INTO area SELECT shape FROM (TABLE old UNION ALL TABLE old_facility UNION ALL TABLE moved) t WHERE shape IS NOT NULL
		)
		SELECT count(*) FROM old`).Scan(&gone); err != nil {
		return false, err
	}
	// In.
	if _, err := tx.Exec(ctx, `
		INSERT INTO parking (osm_type, osm_id, geom, shape, vehicle, kind, reserved, capacity, disabled, level, show, checks, tag_flags, feed_at)
		SELECT osm_type, osm_id, f.point, COALESCE(f.area, f.geom), n.vehicle, n.kind, n.reserved, n.capacity, n.disabled, n.level, n.show, n.checks, n.tag_flags, f.updated_at
		FROM put n JOIN `+view+` f USING (osm_type, osm_id)
		ON CONFLICT (osm_type, osm_id) DO UPDATE SET geom = EXCLUDED.geom, shape = EXCLUDED.shape, vehicle = EXCLUDED.vehicle,
			kind = EXCLUDED.kind, reserved = EXCLUDED.reserved, capacity = EXCLUDED.capacity, disabled = EXCLUDED.disabled,
			level = EXCLUDED.level, show = EXCLUDED.show, checks = EXCLUDED.checks, tag_flags = EXCLUDED.tag_flags, feed_at = EXCLUDED.feed_at`); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO facility (osm_type, osm_id, kind, shape, feed_at)
		SELECT osm_type, osm_id, n.kind, f.geom, f.updated_at FROM put_facility n JOIN `+view+` f USING (osm_type, osm_id)`); err != nil {
		return false, err
	}

	// Check the parkings near a change.
	if len(read)+int(gone) > checkAll {
		_, err = tx.Exec(ctx, "ANALYZE parking, facility; INSERT INTO dirty SELECT osm_type, osm_id FROM parking")
	} else {
		_, err = tx.Exec(ctx, fmt.Sprintf(`
			INSERT INTO area SELECT shape FROM parking JOIN put USING (osm_type, osm_id)
				UNION ALL SELECT shape FROM facility JOIN put_facility USING (osm_type, osm_id);
			INSERT INTO dirty SELECT DISTINCT p.osm_type, p.osm_id FROM area a JOIN parking p ON p.shape && ST_Expand(a.geom, %g, %g)`,
			reachX, reachY))
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "ANALYZE dirty"); err != nil {
		return false, err
	}
	flagged, err := tx.Exec(ctx, flagsSQL)
	if err != nil {
		return false, err
	}

	changed := len(put) > 0 || gone > 0 || flagged.RowsAffected() > 0
	if changed || data.Generation == 0 {
		data.Generation++
		data.BuiltAt = time.Now().UTC().Truncate(time.Second)
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM parking WHERE shown").Scan(&data.Objects); err != nil {
		return false, err
	}
	data.DataVersion, data.OSMTimestamp, data.Model = st.DataVersion, st.Timestamp, parking.ModelVersion
	if err := db.SetState(ctx, tx, "data", data); err != nil {
		return false, err
	}
	if changed {
		slog.Info("parkings updated", "changed", len(put), "removed", gone, "flags_changed", flagged.RowsAffected(),
			"total", data.Objects, "generation", data.Generation, "took", time.Since(start).Round(time.Millisecond))
	}
	return changed, nil
}

// readChanges classifies the feed rows that are new or changed (or all of
// them): rows for `parking`, rows for `facility`, and the ids of everything read.
func readChanges(ctx context.Context, tx pgx.Tx, view string, all bool) (put, facilities, read [][]any, err error) {
	rows, err := tx.Query(ctx, `
		SELECT f.osm_type::text, f.osm_id, f.tags
		FROM `+view+` f LEFT JOIN parking p USING (osm_type, osm_id) LEFT JOIN facility k USING (osm_type, osm_id)
		WHERE $1 OR COALESCE(p.feed_at, k.feed_at) IS DISTINCT FROM f.updated_at`, all)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	var (
		typ  string
		id   int64
		tags map[string]string
	)
	for rows.Next() {
		tags = nil
		if err := rows.Scan(&typ, &id, &tags); err != nil {
			return nil, nil, nil, err
		}
		read = append(read, []any{typ, id})
		if i, ok := parking.Classify(tags); ok {
			put = append(put, []any{typ, id, int16(i.Vehicle), int16(i.Kind), int16(i.Reserved), i.Capacity, i.Disabled,
				int16(i.Level), int16(i.Show), int16(i.Checks), int32(i.Flags)})
			if f := parking.FacilityOf(tags); f != 0 {
				facilities = append(facilities, []any{typ, id, int16(f)})
			}
		} else {
			// Kept also when it means nothing (a street without parking), so that
			// it is not read again every time.
			facilities = append(facilities, []any{typ, id, int16(parking.FacilityOf(tags))})
		}
	}
	return put, facilities, read, rows.Err()
}

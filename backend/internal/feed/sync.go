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
	// The largest of them in degrees, with a margin: a box that surely holds
	// everything within that distance, up to 48° of latitude.
	reachX, reachY = 0.0028, 0.0019
	// Square metres for one space, access lanes included. A car alone covers
	// about 8.
	minSpaceArea, maxSpaceArea = 7, 100
	// Above this many changes, check everything again.
	checkAll = 20000
)

// flagsSQL computes the flags of the parkings p listed in the table `dirty`.
var flagsSQL = fmt.Sprintf(`
	UPDATE parking p SET flags = n.flags FROM (
		SELECT p.osm_type, p.osm_id, p.tag_flags
			| CASE WHEN p.checks & %[1]d <> 0 AND NOT %[2]s THEN %[3]d ELSE 0 END
			| CASE WHEN p.checks & %[4]d <> 0 AND NOT %[5]s AND NOT %[6]s THEN %[7]d ELSE 0 END
			| CASE WHEN p.checks & %[8]d <> 0 AND NOT %[9]s THEN %[10]d ELSE 0 END
			| CASE WHEN p.kind <> %[11]d AND ST_Dimension(p.shape) = 0 AND EXISTS (SELECT 1 FROM parking a
				WHERE a.kind <> %[11]d AND a.vehicle = p.vehicle AND a.level = p.level
				AND ST_Dimension(a.shape) = 2 AND ST_Intersects(a.shape, p.shape)) THEN %[12]d ELSE 0 END
			| CASE WHEN p.kind <> %[11]d AND p.vehicle = %[13]d AND p.disabled IS NOT NULL AND ST_Dimension(p.shape) = 2 AND (
				SELECT sum(COALESCE(s.capacity, 1)) FROM parking s
				WHERE s.kind = %[11]d AND s.reserved & %[14]d <> 0 AND ST_Intersects(p.shape, s.geom)) > p.disabled THEN %[15]d ELSE 0 END
			| CASE WHEN p.checks & %[16]d <> 0 AND p.capacity > 0 AND ST_Dimension(p.shape) = 2
				AND ST_Area(p.shape::geography) / p.capacity NOT BETWEEN %[17]d AND %[18]d THEN %[19]d ELSE 0 END AS flags
		FROM parking p JOIN dirty USING (osm_type, osm_id)
	) n
	WHERE p.osm_type = n.osm_type AND p.osm_id = n.osm_id AND p.flags <> n.flags`,
	parking.CheckEntrance, near(parking.Entrance, entranceDistance), parking.NoEntrance,
	parking.CheckPayment, near(parking.Barrier, barrierDistance), near(parking.TicketMachine, ticketDistance), parking.NoPayment,
	parking.CheckCharging, near(parking.ChargingStation, chargingDistance), parking.NoChargingStation,
	parking.KindSpace, parking.Duplicate, parking.Car, parking.Disabled, parking.DisabledSpaces,
	parking.CheckArea, minSpaceArea, maxSpaceArea, parking.CapacityArea)

func near(kind parking.Facility, metres int) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM facility f WHERE f.kind & %d <> 0
		AND f.shape && ST_Expand(p.shape, %g, %g) AND ST_DWithin(f.shape::geography, p.shape::geography, %d))`,
		kind, reachX, reachY, metres)
}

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
		CREATE TEMP TABLE read (osm_type char(1), osm_id bigint) ON COMMIT DROP;
		CREATE TEMP TABLE put (osm_type char(1), osm_id bigint, vehicle smallint, kind smallint, reserved smallint, capacity integer,
			disabled integer, level smallint, checks smallint, tag_flags integer) ON COMMIT DROP;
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
		{"put", []string{"osm_type", "osm_id", "vehicle", "kind", "reserved", "capacity", "disabled", "level", "checks", "tag_flags"}, put},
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
		INSERT INTO parking (osm_type, osm_id, geom, shape, vehicle, kind, reserved, capacity, disabled, level, checks, tag_flags, feed_at)
		SELECT osm_type, osm_id, f.point, f.geom, n.vehicle, n.kind, n.reserved, n.capacity, n.disabled, n.level, n.checks, n.tag_flags, f.updated_at
		FROM put n JOIN `+view+` f USING (osm_type, osm_id)
		ON CONFLICT (osm_type, osm_id) DO UPDATE SET geom = EXCLUDED.geom, shape = EXCLUDED.shape, vehicle = EXCLUDED.vehicle,
			kind = EXCLUDED.kind, reserved = EXCLUDED.reserved, capacity = EXCLUDED.capacity, disabled = EXCLUDED.disabled,
			level = EXCLUDED.level, checks = EXCLUDED.checks, tag_flags = EXCLUDED.tag_flags, feed_at = EXCLUDED.feed_at`); err != nil {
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
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM parking").Scan(&data.Objects); err != nil {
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
				int16(i.Level), int16(i.Checks), int32(i.Flags)})
		} else if f := parking.FacilityOf(tags); f != 0 {
			facilities = append(facilities, []any{typ, id, int16(f)})
		}
	}
	return put, facilities, read, rows.Err()
}

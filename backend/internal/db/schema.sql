-- Parking viewer schema. Idempotent: safe to run at every start. With the OSM
-- updater's database the tables go to the schema named like the login role
-- (`parking`).

-- Small key/value store for checkpoints. Updated in the same transaction as
-- the data it describes, so a crash never desynchronises them.
CREATE TABLE IF NOT EXISTS kv_state (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One row per OSM object of the feed, with what the map needs. Tags and
-- geometry are not copied: the details endpoint reads them from the feed.
CREATE TABLE IF NOT EXISTS parking (
    osm_type   char(1) NOT NULL,
    osm_id     bigint NOT NULL,
    geom       geometry(Point, 4326) NOT NULL,
    kind       smallint NOT NULL,           -- see package parking: Kind*
    reserved   smallint NOT NULL,           -- bit mask: Reserved*
    capacity   integer,                     -- the number in capacity=*, if it is one
    feed_at    timestamptz NOT NULL,        -- updated_at of the feed row this comes from
    PRIMARY KEY (osm_type, osm_id)
);
CREATE INDEX IF NOT EXISTS parking_geom_idx ON parking USING gist (geom);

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

-- One row per parking, single space, ticket machine, entrance... of the feed,
-- with what the map and the checks need. Tags are not copied: the details endpoint reads them from the feed.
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

-- Added in 1.1: rows of an earlier version are filled at the next refresh.
ALTER TABLE parking
    ADD COLUMN IF NOT EXISTS vehicle   smallint NOT NULL DEFAULT 0,  -- Vehicle
    ADD COLUMN IF NOT EXISTS shape     geometry(Geometry, 4326),     -- as mapped: a point or an area
    ADD COLUMN IF NOT EXISTS disabled  integer,                      -- the number in capacity:disabled=*
    ADD COLUMN IF NOT EXISTS level     smallint NOT NULL DEFAULT 0,  -- Level*
    ADD COLUMN IF NOT EXISTS checks    smallint NOT NULL DEFAULT 0,  -- bit mask: Check*, what to look for around it
    ADD COLUMN IF NOT EXISTS tag_flags integer NOT NULL DEFAULT 0,   -- bit mask: Flag, from the tags alone
    ADD COLUMN IF NOT EXISTS flags     integer NOT NULL DEFAULT 0;   -- bit mask: Flag, all of them
CREATE INDEX IF NOT EXISTS parking_shape_idx ON parking USING gist (shape);

-- Added in 1.2: equipment and ordinary spaces.
ALTER TABLE parking
    ADD COLUMN IF NOT EXISTS show      smallint NOT NULL DEFAULT 0,    -- Show: when it is on the map
    ADD COLUMN IF NOT EXISTS shown     boolean  NOT NULL DEFAULT true; -- the answer

-- Added in 1.3.
ALTER TABLE parking
    ADD COLUMN IF NOT EXISTS has_spaces boolean NOT NULL DEFAULT false; -- a parking with single spaces mapped inside

-- What the checks look for near a parking: entrances, barriers, ticket
-- machines, charging stations, streets with parking lanes. Kind 0 means
-- nothing: the row only remembers that the object has been read.
CREATE TABLE IF NOT EXISTS facility (
    osm_type   char(1) NOT NULL,
    osm_id     bigint NOT NULL,
    kind       smallint NOT NULL,           -- bit mask: Facility
    shape      geometry(Geometry, 4326) NOT NULL,
    feed_at    timestamptz NOT NULL,
    PRIMARY KEY (osm_type, osm_id)
);
CREATE INDEX IF NOT EXISTS facility_shape_idx ON facility USING gist (shape);

-- Added in 1.4: the towns' open data and its comparison with OSM.
CREATE TABLE IF NOT EXISTS dataset (
    key        text PRIMARY KEY,            -- see package opendata: Sources
    hash       text,                        -- of the file the places come from
    read_at    timestamptz,                 -- last time the file was read without errors
    changed_at timestamptz,                 -- last time its content changed
    tried_at   timestamptz NOT NULL,
    error      text                         -- of the last attempt, if it failed
);

-- One row per place of a dataset, plus one per OSM object that a dataset lacks
-- (ref 'osm-n123'). The columns from "match" on come from the comparison.
CREATE TABLE IF NOT EXISTS place (
    source       text NOT NULL,
    ref          text NOT NULL,
    kind         smallint NOT NULL,         -- opendata.Kind
    geom         geometry(Point, 4326) NOT NULL,
    capacity     integer,
    mixed        boolean NOT NULL DEFAULT false,
    name         text NOT NULL DEFAULT '',
    address      text NOT NULL DEFAULT '',
    facts        jsonb NOT NULL DEFAULT '[]',
    match        smallint NOT NULL,         -- compare.Match
    spaces       smallint NOT NULL,         -- compare.Spaces
    osm_type     char(1),
    osm_id       bigint,
    osm_geom     geometry(Point, 4326),     -- where the line to the OSM object ends
    osm_capacity integer,
    distance     real,                      -- metres
    PRIMARY KEY (source, ref)
);
CREATE INDEX IF NOT EXISTS place_geom_idx ON place USING gist (geom);

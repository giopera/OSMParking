# Parcheggi · parking capacity on OpenStreetMap

[![AI Slop Inside](https://sladge.net/badge.svg)](https://sladge.net)

A map of the parkings of Italy in **OpenStreetMap**, with their capacity and
their reserved spaces (disabled, parents, charging, women, men, emergency). It
shows where the capacity is missing, so that it can be added.

Same design as its sisters [CSCS](https://github.com/giopera/pun-viewer)
(charging stations) and [FSCS](https://github.com/giopera/fuel-viewer) (fuel):

- **Web panel:** `web/` (static, GitHub Pages; at <https://parking.giope.re>)
- **API:** `backend/` (Go, Docker Compose; at <https://api-parking.giope.re>)

```
 ┌─ osm-updater stack (github.com/giopera/osm-updater) ───────────────────┐
 │ OSM Italy extract + minutely diffs ──► updater ──► PostGIS             │
 │                                    control API ◄── "track parkings"    │
 └────────────────────────────────────────────┬───────────────────────────┘
                       view osm_feeds.parking_osm │ (schema `parking`: our table)
 ┌─ this stack ───────────────────────────────▼───────────────────────────┐
 │ worker: classifies the parkings that changed ──► API ──► web panel     │
 └────────────────────────────────────────────────────────────────────────┘
```

No Overpass: the browser only talks to the API, and the data follows
OpenStreetMap within a few minutes. The site covers Italy, the region the
updater tracks.

## What is shown

The feed has `amenity=parking` (nodes, ways and relations) and the single
reserved spaces: `amenity=parking_space` with `parking_space=disabled`,
`parent`, `charging`, `woman`, `man` or `emergency`.

**Kind** (outer ring of the clusters)

| Kind | Meaning |
| --- | --- |
| `capacity` | Parking with the total number of spaces, `capacity=*` |
| `partial` | Parking with some `capacity:<type>=*` but no total |
| `none` | Parking without any information about its spaces |
| `space` | A single reserved space |

**Reserved spaces** (inner ring of the clusters; a parking can have several)

| Type | Tags |
| --- | --- |
| `disabled` | `capacity:disabled` |
| `parent` | `capacity:parent`, `capacity:parents`, `capacity:baby` |
| `charging` | `capacity:charging` |
| `woman` | `capacity:woman`, `capacity:women` |
| `man` | `capacity:man`, `capacity:men` |
| `emergency` | `capacity:emergency` |
| `other` | Any other `capacity:<type>`, for example `capacity:hgv` |

`capacity:<type>=0` or `no` says that there are no such spaces: it is shown in
the details, but the parking is not put in that type.

## API

All endpoints are read-only and return JSON, with ETag caching and gzip.
`GET /docs` has the OpenAPI page.

| Endpoint | Description |
| --- | --- |
| `GET /v1/parkings?bbox=minLon,minLat,maxLon,maxLat` | Parkings as GeoJSON, or clusters on a grid when there are more than `limit`. Filters: `kinds`, `reserved` (comma-separated). |
| `GET /v1/parkings/{id}` | One object (`n123`, `w123` or `r123`): all its tags, its shape, its last edit. |
| `GET /v1/stats` | Number of objects per kind and per type of reserved space, total capacity. |
| `GET /v1/status` | State of the OSM feed, last refresh, errors. |
| `GET /healthz` | 200 when the database answers. |

## Running the API (Docker)

Requirements: Docker with the Compose plugin and a running
[osm-updater](https://github.com/giopera/osm-updater) stack on the same host
(it owns PostGIS and the Docker network `osm`). Italy has about 340,000
parkings: update osm-updater first, to a version that supports dense features.

```sh
# 1. In the osm-updater directory: update it, then make a database login
git pull && docker compose pull && docker compose up -d
docker compose exec updater osm-updater add-client parking
#    prints postgresql://parking:<password>@postgis:5432/geo

# 2. Here
git clone https://github.com/giopera/OSMParking.git && cd OSMParking
cp .env.example .env        # set PARKING_DATABASE_URL (step 1) and UPDATER_TOKEN (the updater's CONTROL_TOKEN)
docker compose up -d        # pulls ghcr.io/giopera/osmparking (or: docker compose up -d --build)
docker compose logs -f worker
```

At the first start the worker registers the feed; the updater imports it from
the extract it keeps on disk and catches up with the diffs, then the
parkings appear. Point the reverse proxy at `127.0.0.1:8082`:

```caddy
api-parking.giope.re {
    reverse_proxy 127.0.0.1:8082
}
```

To update: `git pull && docker compose pull && docker compose up -d`.

Useful commands:

```sh
docker compose exec worker parking sync           # refresh the data now
curl -s localhost:8082/v1/status | jq
```

The worker keeps no schedule in memory: its state is in the database, and each
refresh is one transaction, so it can be stopped at any time and the API keeps
serving the last complete data.

## Web panel

`web/` is a static page in Italian (MapLibre GL, no build step). It is
published by the `web panel` workflow: in the repository settings, Pages →
Source must be **GitHub Actions**.

Set the API URL and the MapTiler key in `web/config.js` (when MapTiler refuses
the key, the official OSM vector tiles are used). To test locally:

```sh
python -m http.server -d web 5173    # then open http://localhost:5173/?api=http://localhost:8082
```

`web/ui.css` and `web/ui.js` (header, site menu, place search, status, details panel, tag tables, editor
links) are the same files in all five map sites: charging, fuel, parking, signs and lights. The
`data-site` attribute of `<body>` selects the site. After a change, copy both files to the other
repositories.

## Development

```sh
cd backend
go vet ./...
DATABASE_URL=postgresql://parking:parking@localhost:5432/parking go test ./...   # an empty test database; without DATABASE_URL only the unit tests run
go build ./cmd/parking
```

| Package | |
| --- | --- |
| `cmd/parking` | Command line |
| `internal/parking` | Classification of the tags |
| `internal/feed` | The updater's feed and the refresh of the table |
| `internal/worker` | Job loop |
| `internal/api` | HTTP API |
| `internal/db` | Pool, schema (`schema.sql`), checkpoints |

## Licences

- Code: see `LICENSE` (GPL-3.0).
- OpenStreetMap data © OpenStreetMap contributors, [ODbL](https://www.openstreetmap.org/copyright).
- Basemap: MapTiler, or the OSM vector tiles with the CC0 "colorful" style in `web/basemap/`.

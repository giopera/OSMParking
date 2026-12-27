# Parcheggi · parking capacity on OpenStreetMap

[![AI Slop Inside](https://sladge.net/badge.svg)](https://sladge.net)

A map of the car, bicycle, motorcycle and scooter parkings of Italy in
**OpenStreetMap**, with their capacity and their reserved spaces (disabled,
parents, charging, women, men, emergency). It shows where the capacity is
missing and what looks wrong, so that it can be fixed.

Same design as its sisters [CSCS](https://github.com/giopera/pun-viewer)
(charging stations) and [FSCS](https://github.com/giopera/fuel-viewer) (fuel):

- **Web panel:** `web/` (static, GitHub Pages; at <https://parking.giope.re>)
- **API:** `backend/` (Go, Docker Compose; at <https://api-parking.giope.re>)

```
 ┌─ osm-updater stack (github.com/giopera/osm-updater) ───────────────────┐
 │ OSM Italy extract + minutely diffs ──► updater ──► PostGIS             │
 │                                    control API ◄── "track parkings"    │
 └────────────────────────────────────────────┬───────────────────────────┘
                       view osm_feeds.parking_osm │ (schema `parking`: our tables)
 ┌─ this stack ───────────────────────────────▼───────────────────────────┐
 │ worker: classifies the parkings that changed ──► API ──► web panel     │
 └────────────────────────────────────────────────────────────────────────┘
```

No Overpass: the browser only talks to the API, and the data follows
OpenStreetMap within a few minutes. The site covers Italy, the region the
updater tracks.

## What is shown

**Vehicle** (drawing in the symbol)

| Vehicle | Tags |
| --- | --- |
| `car` | `amenity=parking`, and the single reserved spaces: `amenity=parking_space` with `parking_space=disabled`, `parent`, `charging`, `woman`, `man` or `emergency` |
| `bicycle` | `amenity=bicycle_parking` |
| `motorcycle` | `amenity=motorcycle_parking` |
| `scooter` | `amenity=kick-scooter_parking`, `amenity=small_electric_vehicle_parking` |

**Kind** (colour of the symbol, outer ring of the clusters)

| Kind | Meaning |
| --- | --- |
| `capacity` | Parking with the total number of spaces, `capacity=*` |
| `partial` | Parking with some `capacity:<type>=*` but no total |
| `none` | Parking without any information about its spaces |
| `space` | A single reserved space |

**Reserved spaces** (ring of the symbol, middle ring of the clusters; a parking can have several)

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

**Problems** (orange dot, inner ring of the clusters). The legend only tells
parkings with and without problems; the details say which ones:

| Flag | Found when |
| --- | --- |
| `no_entrance` | `parking=underground` or `multi-storey`, without an `amenity=parking_entrance` within 100 m |
| `no_payment` | `fee=yes` (or paid at some hours), without a `barrier=lift_gate`, `swing_gate`, `sliding_beam` or `toll_booth` within 60 m or a `vending=parking_tickets` within 200 m |
| `no_charging_station` | Charging spaces, without an `amenity=charging_station` within 100 m |
| `duplicate` | A node inside the area of another parking for the same vehicle and on the same level |
| `disabled_spaces` | More single disabled spaces mapped inside than `capacity:disabled` |
| `capacity_area` | Less than 7 m² or more than 100 m² for one space (car parkings at ground level or on a roof) |
| `capacity_value` | `capacity` is not a positive number |
| `capacity_types` | A `capacity:<type>` greater than `capacity` |
| `fee_conflict` | `fee=no` with a `charge` or a `payment:*` |
| `parking_value` | A value of `parking=*` that is not in the OSM wiki |
| `generic_name` | `name` is only a description, such as "Parcheggio" |

For these checks the feed also has the entrances, barriers, ticket machines and
charging stations; they are not shown. When one of them changes, the parkings
around it are checked again.

## API

All endpoints are read-only and return JSON, with ETag caching and gzip.
`GET /docs` has the OpenAPI page.

| Endpoint | Description |
| --- | --- |
| `GET /v1/parkings?bbox=minLon,minLat,maxLon,maxLat` | Parkings as GeoJSON, or clusters on a grid when there are more than `limit`. Filters: `vehicles`, `kinds`, `reserved` (comma-separated), `problems` (`yes` or `no`). |
| `GET /v1/parkings/{id}` | One object (`n123`, `w123` or `r123`): all its tags, its shape, its problems, its last edit. |
| `GET /v1/stats` | Number of objects per vehicle, kind, type of reserved space and problem, total capacity. |
| `GET /v1/status` | State of the OSM feed, last refresh, errors. |
| `GET /healthz` | 200 when the database answers. |

## Running the API (Docker)

Requirements: Docker with the Compose plugin and a running
[osm-updater](https://github.com/giopera/osm-updater) stack on the same host
(it owns PostGIS and the Docker network `osm`). The feed has about 420,000
objects: update osm-updater first, to a version that supports dense features.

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

To update: `git pull && docker compose pull && docker compose up -d`. When a new
version tracks other tags, the worker tells the updater, which imports the feed
again: meanwhile the API serves the previous data, and the other programs that
use the updater get no OSM changes.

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

The address keeps the open parking (`?r=w123`), so a link opens the same details.

Set the API URL and the MapTiler key in `web/config.js` (when MapTiler refuses
the key, the official OSM vector tiles are used). To test locally:

```sh
python -m http.server -d web 5173    # then open http://localhost:5173/?api=http://localhost:8082
```

`web/ui.css` and `web/ui.js` (header, site menu, place search, status, details panel, tag tables, editor
links) are the same files in all the giope.re map sites, and so is `web/vendor/` (MapLibre GL 4.7.1). The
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
| `internal/parking` | Classification of the tags (`parking.go`), problems (`checks.go`) |
| `internal/feed` | The updater's feed, the refresh of the tables and the checks around each parking (`sync.go`) |
| `internal/worker` | Job loop |
| `internal/api` | HTTP API |
| `internal/db` | Pool, schema (`schema.sql`), checkpoints |

## Licences

- Code: see `LICENSE` (GPL-3.0).
- OpenStreetMap data © OpenStreetMap contributors, [ODbL](https://www.openstreetmap.org/copyright).
- Basemap: MapTiler, or the OSM vector tiles with the CC0 "colorful" style in `web/basemap/`.

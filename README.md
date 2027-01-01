# Parcheggi · parking capacity on OpenStreetMap

[![AI Slop Inside](https://sladge.net/badge.svg)](https://sladge.net)

A map of the car, bicycle, motorcycle and scooter parkings of Italy in
**OpenStreetMap**, with their capacity and their reserved spaces (disabled,
parents, charging, women, men, emergency), and of what belongs to them: single
spaces, ticket machines, entrances, gates. It shows where the capacity is
missing and what looks wrong, so that it can be fixed. A separate tab, "Dati
Aperti", compares it with the parking places published by the towns.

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
| `car` | `amenity=parking`, and the single spaces, `amenity=parking_space` |
| `bicycle` | `amenity=bicycle_parking` |
| `motorcycle` | `amenity=motorcycle_parking` |
| `scooter` | `amenity=kick-scooter_parking`, `amenity=small_electric_vehicle_parking` |

**Kind** (colour of the symbol, outer ring of the clusters, where the single spaces are not counted)

| Kind | Meaning |
| --- | --- |
| `capacity` | Parking with the total number of spaces, `capacity=*` |
| `partial` | Parking with some `capacity:<type>=*` but no total |
| `none` | Parking without any information about its spaces |
| `space` | A single space, or a few equal ones: `amenity=parking_space` |
| `payment` | A ticket machine, `vending=parking_tickets`; next to a parking also `amenity=payment_terminal`, `payment_centre` and `ticket_validator` |
| `entrance` | `amenity=parking_entrance` |
| `gate` | `barrier=lift_gate`, `swing_gate`, `sliding_gate`, `sliding_beam`, `toll_booth` or `height_restrictor`, next to a parking |
| `charging` | `amenity=charging_station` next to a parking |
| `untagged` | Looks like a parking or a space (`parking=*`, `parking_space=*`, `building=parking`) but has no `amenity=*` |

"Next to" is within about 20 m. From zoom 15 the parkings and the spaces are drawn
as coloured areas; a space has the colour of the type it is reserved for. The
kinds from `payment` on are squares, and have no vehicle and no reserved spaces.

**Parkings with single spaces mapped inside** (middle ring of the clusters): up close
the spaces themselves are drawn.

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
the details, but the parking is not put in that type. The type of a single space
comes from `parking_space`, or from access tags such as `disabled=designated`.

**Problems** (orange dot or outline, inner ring of the clusters). The legend only
tells objects with and without problems, and those that are only a node; the
details say which problems:

| Flag | Found when |
| --- | --- |
| `no_entrance` | `parking=underground` or `multi-storey`, without an `amenity=parking_entrance` within 100 m |
| `no_payment` | `fee=yes` (or paid at some hours), without a `barrier=lift_gate`, `swing_gate`, `sliding_beam` or `toll_booth` within 60 m or a `vending=parking_tickets` within 200 m |
| `no_charging_station` | Charging spaces, without an `amenity=charging_station` within 100 m |
| `duplicate` | A node inside the area of another parking for the same vehicle and on the same level |
| `disabled_spaces` | More single disabled spaces mapped inside than `capacity:disabled` |
| `capacity_area` | Less than 7 m² or more than 100 m² for one space (car parkings at ground level or on a roof) |
| `capacity_value` | `capacity` is not a positive number, or a `capacity:<type>` is not a number, `yes` or `no` |
| `capacity_types` | A `capacity:<type>` greater than `capacity` |
| `fee_conflict` | `fee=no` with a `charge` or a `payment:*` |
| `parking_value` | A value of `parking=*` that is not in the OSM wiki |
| `generic_name` | `name` is only a description, such as "Parcheggio" |
| `machine_alone` | A ticket machine without a parking, a space or a street with parking lanes (`parking:left`, `right`, `both`) within 50 m |
| `space_alone` | A space that no parking contains (with 5 m of tolerance) |
| `no_amenity` | `parking=*`, `parking_space=*` or `building=parking` without `amenity=*` or another main tag |
| `machine_tag` | `vending=parking_tickets` without `amenity=vending_machine` |
| `fee_missing` | A ticket machine at the parking, but `fee` is missing or `no` |
| `spaces_capacity` | More single spaces mapped inside than `capacity` |
| `space_area` | A car space of less than 5 m² or more than 40 m², divided by its `capacity` |
| `space_capacity` | `capacity:<type>` on a single space, instead of `parking_space` |
| `space_tag` | `parking_space=*` on a whole parking |
| `open_way` | An area drawn as an open line |
| `overlap` | More than half of the area is inside another parking for the same vehicle and on the same level |
| `old_tags` | `disabled_spaces`, `parking:orientation` or `bicycle_parking=sheffield` |
| `entrance_type` | An entrance without `parking=underground`, `multi-storey`, `rooftop` or a kind of garage |

One flag is a note, not a problem: `on_node`, a car or motorcycle parking (not
underground) or a space mapped as a node.

The rules come from the OSM wiki
([parking](https://wiki.openstreetmap.org/wiki/Tag:amenity=parking),
[parking_space](https://wiki.openstreetmap.org/wiki/Tag:amenity=parking_space),
[parking_entrance](https://wiki.openstreetmap.org/wiki/Tag:amenity=parking_entrance)),
from the validators of [Osmose](https://github.com/osm-fr/osmose-backend) (capacity
values, open areas) and [JOSM](https://josm.openstreetmap.de) (a parking inside another, type of
entrances, deprecated tags) and from the deprecated tags of
[iD](https://github.com/openstreetmap/id-tagging-schema). `parking`, `access` and `fee`, which
Osmose, JOSM and StreetComplete ask for, are missing on most parkings: the details suggest them
without a flag. Osmose also looks for parkings without a road: that needs all the roads, too many
for this feed.

For these checks the feed also has the streets with parking lanes; they are not
shown. When something changes, the objects around it are checked again.

## Open data of the towns

The tab "Dati Aperti" has 66 datasets of 48 towns and a region: bicycle racks, car parks,
disabled and motorcycle spaces, ticket machines. They are listed in `internal/opendata/sources.go`, with
their licence. The worker reads each one once a day from the site of the publisher; two of
Turin, published only as shapefiles in 7z archives, are in `internal/opendata/static/`.
When a site does not answer, or its list is suddenly less than half as long, the last good
list stays and `/v1/status` names it in `datasets_failed`.

**Match** (outer ring of the clusters)

| `match` | Meaning |
| --- | --- |
| `near` | An OSM object of the same type within 15 m (20 m for car parks) |
| `probable` | The same within 30 m (racks 40 m, car parks 50 m) |
| `shared` | One OSM object for several places of the dataset |
| `partial` | The parking is on OSM without `capacity:disabled`, or only its entrance is |
| `missing` | Nothing on OSM |
| `osm_only` | On OSM within 250 m of the places of a dataset that should be complete, but not in it |

**Number of spaces** (middle ring): `ok`, `missing` on OSM, `conflict` (more than 10% apart) or
`none` (nothing to compare). Neighbouring places or objects that belong together are added up.

There are no common ids, so the match is only by type and distance: `near` can be wrong where
racks are close to each other. The distances were chosen by comparing the same datasets moved
150 m away, which shows how many places match by chance.

Bergamo and Cremona publish every single space: neighbours less than 1.5 m apart become one parking,
and car spaces only from five together on.

Only public domain (CC0) and IODL 2.0 datasets offer their number of spaces for OSM. CC BY 4.0 needs a
[waiver](https://blog.openstreetmap.org/2017/03/17/use-of-cc-by-data/) from the publisher: for
those the page only says where to look.

The readers in `formats.go` and `shapefile.go` take GeoJSON, JSON, CSV (also in Windows' encoding)
and zipped shapefiles. Lists with addresses only are left out: they cannot be put on the map.

To add a dataset, add it to `sources.go` with a function that reads one row, and raise
`Version` in `opendata.go` when rows already stored are read differently.

## API

All endpoints are read-only and return JSON, with ETag caching and gzip.
`GET /docs` has the OpenAPI page.

| Endpoint | Description |
| --- | --- |
| `GET /v1/parkings?bbox=minLon,minLat,maxLon,maxLat` | Parkings as GeoJSON, or clusters on a grid when there are more than `limit`. Filters: `vehicles`, `kinds`, `reserved` (comma-separated), `problems` (`yes` or `no`). With `shapes=yes` also the polygons of the areas. |
| `GET /v1/parkings/{id}` | One object (`n123`, `w123` or `r123`): all its tags, its shape, its problems, the number of spaces mapped inside, its last edit. |
| `GET /v1/places?bbox=minLon,minLat,maxLon,maxLat` | Places of the open datasets with `match` and `spaces`, or clusters. Filter: `kinds` (`bicycle`, `car`, `disabled`, `motorcycle`, `meter`). |
| `GET /v1/places/{id}` | One place (`bologna-rastrelliere:225`), its dataset and the OSM object found for it. |
| `GET /v1/datasets` | The datasets with publisher, licence and how many places are on OSM. |
| `GET /v1/stats` | Number of objects per vehicle, kind, type of reserved space and problem, total capacity, number of parkings with single spaces mapped inside. |
| `GET /v1/status` | State of the OSM feed, last refresh, errors. |
| `GET /healthz` | 200 when the database answers. |

## Running the API (Docker)

Requirements: Docker with the Compose plugin and a running
[osm-updater](https://github.com/giopera/osm-updater) stack on the same host
(it owns PostGIS and the Docker network `osm`). The feed has about 720,000
objects, with the polygons of relations: osm-updater must be 0.4.0 or later.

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

The address keeps the open parking or place (`?r=w123`) and the tab (`?vista=dati`), so a link opens the same details.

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
| `internal/opendata` | The open datasets: where they are and how to read them |
| `internal/compare` | Daily reading of the datasets, comparison with OSM |
| `internal/worker` | Job loop |
| `internal/api` | HTTP API |
| `internal/db` | Pool, schema (`schema.sql`), checkpoints |

## Licences

- Code: see `LICENSE` (GPL-3.0).
- OpenStreetMap data © OpenStreetMap contributors, [ODbL](https://www.openstreetmap.org/copyright).
- Open data of the towns: see `internal/opendata/sources.go`; the page names each publisher and licence.
- Basemap: MapTiler, or the OSM vector tiles with the CC0 "colorful" style in `web/basemap/`.

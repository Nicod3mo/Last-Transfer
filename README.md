# Last Transfer

[![CI](https://github.com/Nicod3mo/Last-Transfer/actions/workflows/ci.yml/badge.svg)](https://github.com/Nicod3mo/Last-Transfer/actions/workflows/ci.yml)

A night dispatcher has one decision to make: **should the last bus wait for the incoming train?**

Last Transfer replays one interchange from a GTFS Schedule feed and compares a proposed hold with the
published timetable. It shows exactly when the transferring group reaches the bus, how many riders make
it, and how many passenger-minutes the hold adds for the people already aboard. It is a public web app
with no keys or accounts: the basemap, feed and scenario are bundled.

- **Map view**: MapLibre GL JS draws a bundled local GeoJSON basemap, and deck.gl's `TripsLayer` draws
  the trails through the first-party MapLibre overlay (`@deck.gl/maplibre`). The train and the held bus
  are two colored trails that meet at the interchange, and a ghost trail shows the bus as published.
- **Three controls, one scenario**: a hold slider, a playback scrubber and a text command
  (`hold N2 60s`) all drive the same simulation.
- **Timetable view**: the whole replay as tables, used automatically when WebGL2 is unavailable.
- **Links**: the address bar and *Copy link* restore the bundled scenario's hold (`/?hold=60&t=24:00:30`).

## The acceptance case

The bundled feed (a fictional town, Port Meridian) is seeded so the decision turns on one second:

| | |
|---|---|
| R1 train arrives at the interchange | 23:59:30 |
| Walk from the platform to bus bay N2 | 90 s, so the group reaches the bus at 24:01:00 |
| N2 published departure | 24:00:00 |
| Transferring riders / passengers aboard N2 | 8 / 20 |

| Hold | Bus leaves | Riders who make it | Added passenger-minutes aboard |
|---|---|---|---|
| 0 s | 24:00:00 | 0 of 8 | 0 |
| 59 s | 24:00:59 | 0 of 8 | 19.67 |
| **60 s** | **24:01:00** | **8 of 8** | **20** |

Boarding is allowed at the exact departure second, which is why 60 s is enough. Times keep GTFS
service-day hours past midnight (`24:00:00`, not `00:00:00`), so the bus stays after the train.

The case is checked at every layer: Go tests on the imported fixture, Rust tests on the importer's
output (`server/tests/acceptance.rs`), API tests, the post-deploy smoke command, and the browser smoke
test (`web/tests/smoke.spec.js`).

## Run it

With Docker:

```sh
docker build -t last-transfer .
docker run --rm -p 8080:8080 last-transfer
```

Open <http://localhost:8080/?hold=60>. The container reads `PORT` (default `8080`) and answers
`GET /health` with `{"status":"ok"}`.

## How it fits together

```
GTFS ZIP + scenario JSON ──► Go importer ──► normalized scenario JSON ──► Rust simulation + HTTP API ──► web UI
 (stops, trips,               (archive/zip,     (two trips, interchange,     (Axum, serde)                  (MapLibre,
  stop_times, routes)          encoding/csv)     riders, service-day times)                                 deck.gl)
```

```
fixtures/   bundled feed sources, feed ZIP, scenario input, normalized scenario
importer/   Go importer library, lasttransfer-import CLI, packfeed (rebuilds the fixture ZIP)
server/     Rust simulation and HTTP API; serves the built UI
web/        UI (Vite), local basemap, Playwright smoke test
scripts/    post-deploy smoke command
```

The server embeds the bundled normalized scenario and feed at compile time. The Docker build runs the Go
importer on the bundled feed and builds the server around that output, failing if the committed copy has
drifted.

## Importer CLI

Use the same importer on an agency's own feed:

```sh
cd importer
go run ./cmd/lasttransfer-import \
  -feed agency-gtfs.zip -scenario scenario.json \
  -feeder-trip <train trip_id> -bus-trip <bus trip_id> \
  -o normalized.json
```

It reads `trips.txt`, `stop_times.txt`, `stops.txt` and `routes.txt` (plus `agency.txt` and
`feed_info.txt` when present) and keeps only the two selected trips. Files are streamed, so a full agency
feed doesn't need to fit in memory. Stops without times (non-timepoints) are interpolated by distance.

The scenario JSON holds what the feed can't:

```json
{
  "name": "Port Meridian: last N2 after the 23:35 R1",
  "from_stop_id": "INT_RAIL",
  "to_stop_id": "INT_BUS",
  "walk_seconds": 90,
  "transferring_riders": 8,
  "onboard_passengers": 20
}
```

`walk_seconds`, `transferring_riders` and `onboard_passengers` are required. `from_stop_id` (where riders
leave the train) and `to_stop_id` (where they board the bus) are optional. If they're missing, the
importer looks for the same stop, then a shared `parent_station`, then the closest pair of stops within
1 km, and fails if none fits.

Load the resulting `normalized.json` in the UI under **Data and downloads**. The bundled basemap only
covers the demo town, so other places are drawn on a plain background. The bundled feed, scenario input
and normalized scenario can be downloaded from the same panel or from `/downloads/...`.

## HTTP API

| Method and path | |
|---|---|
| `GET /health` | `{"status":"ok"}` |
| `GET /api/scenario` | The bundled normalized scenario |
| `GET /api/simulate?hold=60` | Simulate the bundled scenario with a hold in seconds |
| `GET /api/simulate?command=hold%20N2%2060s` | The same, from a text command |
| `POST /api/simulate` | `{"scenario": {...}, "hold_seconds": 60}` or `{"command": "hold N2 60s"}`; omit `scenario` to use the bundled one |
| `GET /downloads/port-meridian-gtfs.zip` | The bundled GTFS feed |
| `GET /downloads/port-meridian.scenario.json` | The importer's input for it |
| `GET /downloads/port-meridian.normalized.json` | The importer's output for it |

A simulation returns the group's arrival at the bus, the published and held departures, the outcome
(`riders_make_it`, `riders_saved`, `margin_seconds`, `minimum_hold_seconds`,
`added_onboard_passenger_minutes`, a plain-language `summary`) and the baseline and held timetables.
Errors come back as `{"error": "..."}` with a 4xx status.

Commands are `hold <bus> <duration>` and `release <bus>`, where the bus is the scenario's route short
name, `route_id` or `trip_id`, ignoring case. Durations look like `60s`, `90`, `1m`, `1m30s` or
`2 minutes`.

## Input limits

| Input | Limit |
|---|---|
| Feed ZIP (importer) | 256 MiB on disk, 200 entries |
| Expansion (importer) | 512 MiB per file and 1 GiB in total, counted on the bytes actually decompressed; above 1 MiB a file may expand at most 100:1; lines up to 64 KiB. The CLI's `-max-*` flags adjust these |
| Scenario JSON (importer) | 64 KiB; unknown fields are rejected |
| Walk time | 0 to 3,600 s |
| Transferring riders, passengers aboard | 0 to 1,000 each |
| Stops per trip | 2 to 500 |
| Service-day times | up to 48:00:00 |
| Names and IDs | 200 characters |
| Hold | 0 to 1,800 s (the slider covers 0 to 300 s; commands can go further) |
| Text command | 64 characters |
| API request body (uploads) | 256 KiB |

## Model and simplifying assumptions

- One interchange, two trips: the feeder train and the bus that may hold.
- The train runs exactly to its published times; the replay compares a hold with the timetable, not with
  live data.
- The transferring riders walk together for a fixed time and board instantly. Boarding at the departure
  second counts.
- A hold delays the bus's departure from the interchange and every later stop by the same amount, with
  no recovery time.
- The cost counted is passenger-minutes for riders already aboard (`aboard × hold`). Riders waiting at
  later stops and vehicle capacity aren't modeled.
- **Downstream connections are outside this model**: missed or made connections beyond this bus, and
  later trips, are not considered.

## Develop

```sh
# Go importer
cd importer && go vet ./... && go test ./...

# Rust server (serves ../web/dist when it exists)
cd server && cargo test --locked && cargo run

# Web UI (proxies /api to the server on :8080)
cd web && npm ci && npm run dev

# Browser smoke test against a running server
cd web && npx playwright install chromium && BASE_URL=http://localhost:8080 npx playwright test
```

Set `PW_CHANNEL=msedge` or `PW_CHANNEL=chrome` to use an installed browser instead of Playwright's
Chromium. After editing the fixture sources, rebuild the ZIP and the normalized scenario:

```sh
cd importer
go run ./cmd/packfeed -dir ../fixtures/port-meridian-gtfs -o ../fixtures/port-meridian-gtfs.zip
go run ./cmd/lasttransfer-import -feed ../fixtures/port-meridian-gtfs.zip \
  -scenario ../fixtures/port-meridian.scenario.json \
  -feeder-trip R1-2335 -bus-trip N2-2350 -o ../fixtures/port-meridian.normalized.json
```

Dependency versions are locked: `go.mod` (the importer uses only the standard library), `Cargo.lock`
with `rust-toolchain.toml`, `package-lock.json` with exact versions, pinned base images in the
`Dockerfile`, and pinned action versions in CI.

## CI

`.github/workflows/ci.yml` runs on every push and pull request:

1. **Go importer**: gofmt, vet, tests, and a check that the committed normalized scenario matches the
   importer's output.
2. **Bundled feed**: MobilityData's GTFS validator (v8.0.1) must report no errors for
   `fixtures/port-meridian-gtfs.zip`.
3. **Rust server**: rustfmt, clippy with warnings denied, tests.
4. **Web build**: `npm ci` and the production build.
5. **Acceptance**: builds the Docker image, runs it with `PORT=9090`, runs the post-deploy smoke command
   against it, then runs the Playwright smoke test (map view, the shared controls, a copied link, and the
   timetable view with WebGL disabled). Screenshots of the map and timetable views are kept as a
   build artifact.

## Deploy

Any container host works: the image listens on `PORT` and reports health at `/health`. For Fly.io,
`fly.toml` describes the service (port 8080, HTTPS, a `/health` check, machines that stop when idle).

```sh
fly auth login
fly apps create <your-app-name>      # then set app = "<your-app-name>" in fly.toml
fly deploy
bash scripts/smoke.sh https://<your-app-name>.fly.dev
```

The smoke command passes when the deployment is healthy and the bundled fixture's 60-second hold saves
all eight riders for 20 onboard passenger-minutes, while 59 seconds saves no one. It needs only `bash`
and `curl`.

## References

- Timetable format: [GTFS Schedule reference](https://gtfs.org/documentation/schedule/reference/)
- Animation: [deck.gl TripsLayer](https://deck.gl/docs/api-reference/geo-layers/trips-layer)

## License

[MIT](LICENSE)

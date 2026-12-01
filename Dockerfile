# syntax=docker/dockerfile:1

# 1. Run the Go importer over the bundled GTFS feed. The server embeds this
#    output, and the build stops if the committed copy has drifted from it.
FROM golang:1.24.13-trixie AS importer
WORKDIR /src/importer
COPY importer/ ./
COPY fixtures/ /src/fixtures/
RUN go test ./... \
 && go run ./cmd/lasttransfer-import \
      -feed ../fixtures/port-meridian-gtfs.zip \
      -scenario ../fixtures/port-meridian.scenario.json \
      -feeder-trip R1-2335 -bus-trip N2-2350 \
      -o /out/port-meridian.normalized.json \
 && cmp /out/port-meridian.normalized.json ../fixtures/port-meridian.normalized.json

# 2. Build the web UI.
FROM node:24.22.3-trixie-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 3. Build the Rust server around the importer's output.
FROM rust:1.95.0-slim-trixie AS server
WORKDIR /src
COPY fixtures/ fixtures/
COPY --from=importer /out/port-meridian.normalized.json fixtures/port-meridian.normalized.json
COPY server/ server/
WORKDIR /src/server
RUN cargo build --release --locked

# 4. Runtime: one binary and the built UI.
FROM debian:trixie-20261123-slim
RUN useradd --system --uid 10001 --no-create-home app
COPY --from=server /src/server/target/release/last-transfer /usr/local/bin/last-transfer
COPY --from=web /src/web/dist /app/web
ENV PORT=8080 STATIC_DIR=/app/web
EXPOSE 8080
USER app
CMD ["last-transfer"]

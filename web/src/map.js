// Map view: MapLibre draws the bundled local GeoJSON basemap; deck.gl's
// TripsLayer draws the trails, interleaved through the first-party
// MapLibre overlay so both share one WebGL2 context.

import { Map as MapLibreMap, setWorkerUrl } from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url';
import 'maplibre-gl/dist/maplibre-gl.css';
import { MapLibreOverlay } from '@deck.gl/maplibre';
import { TripsLayer } from '@deck.gl/geo-layers';
import { PathLayer, ScatterplotLayer, TextLayer } from '@deck.gl/layers';

setWorkerUrl(workerUrl);

const TRAIL_SECONDS = 240;
// One font setup for every text layer, so they share a single glyph atlas.
const TEXT = {
  fontFamily: 'Inter, ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
  fontWeight: 600,
  fontSettings: { sdf: true },
  characterSet: 'auto',
};
const COLOR = {
  feeder: [242, 165, 65],
  bus: [76, 201, 240],
  ghost: [226, 232, 245],
  walk: [124, 255, 178],
  miss: [255, 93, 115],
  ink: [5, 9, 19],
  stop: [214, 222, 240],
  label: [200, 210, 230],
  area: [112, 128, 160],
};

const basemapStyle = (url) => ({
  version: 8,
  // The basemap is tiny: tiling it up to z12 and overzooming beyond keeps
  // the number of tiles, and the time until the whole map shows, low.
  sources: { base: { type: 'geojson', data: url, maxzoom: 12 } },
  layers: [
    { id: 'sea', type: 'background', paint: { 'background-color': '#050913' } },
    fill('land', '#0c1220'),
    fill('water', '#050913'),
    fill('park', '#0e1f19'),
    {
      id: 'river',
      type: 'line',
      source: 'base',
      filter: ['==', ['get', 'kind'], 'river'],
      layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': '#07101f', 'line-width': ['interpolate', ['linear'], ['zoom'], 11, 3, 15, 16] },
    },
    road('minor', '#172036', 0.6, 3),
    road('major', '#202b44', 1.2, 7),
    {
      id: 'rail',
      type: 'line',
      source: 'base',
      filter: ['==', ['get', 'kind'], 'rail'],
      paint: {
        'line-color': '#34405e',
        'line-width': ['interpolate', ['linear'], ['zoom'], 11, 1, 15, 3],
        'line-dasharray': [3, 2],
      },
    },
    { ...fill('station', '#17203a'), paint: { 'fill-color': '#17203a', 'fill-outline-color': '#2d3b60' } },
  ],
});

function fill(kind, color) {
  return { id: kind, type: 'fill', source: 'base', filter: ['==', ['get', 'kind'], kind], paint: { 'fill-color': color } };
}

function road(cls, color, thin, thick) {
  return {
    id: `road-${cls}`,
    type: 'line',
    source: 'base',
    filter: ['all', ['==', ['get', 'kind'], 'road'], ['==', ['get', 'class'], cls]],
    layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': color, 'line-width': ['interpolate', ['linear'], ['zoom'], 11, thin, 15, thick] },
  };
}

function rgb(hex, fallback) {
  return /^[0-9a-f]{6}$/i.test(hex || '') ? [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16)) : fallback;
}

// A trip as TripsLayer data: one vertex per arrival and, when the vehicle
// dwells, a second vertex (nudged a hair to avoid a zero-length segment) at
// its departure. Timestamps are seconds after the replay's origin.
function trip(rows, origin, color) {
  const path = [];
  const timestamps = [];
  for (const r of rows) {
    path.push([r.lon, r.lat]);
    timestamps.push(r.arrival - origin);
    if (r.departure > r.arrival) {
      path.push([r.lon + 1e-7, r.lat + 1e-7]);
      timestamps.push(r.departure - origin);
    }
  }
  return { path, timestamps, color };
}

function positionAt(t, rel) {
  const ts = t.timestamps;
  if (rel < ts[0] || rel > ts[ts.length - 1]) return null;
  let i = 1;
  while (i < ts.length - 1 && ts[i] < rel) i += 1;
  const span = ts[i] - ts[i - 1];
  const f = span > 0 ? (rel - ts[i - 1]) / span : 1;
  const [a, b] = [t.path[i - 1], t.path[i]];
  return [a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f];
}

function buildModel(sim) {
  const { timetable } = sim;
  const origin = Math.min(timetable.feeder[0].arrival, timetable.bus_baseline[0].arrival);
  const feederColor = rgb(sim.scenario.feeder_color, COLOR.feeder);
  const busColor = rgb(sim.scenario.bus_color, COLOR.bus);
  const from = timetable.feeder.find((r) => r.interchange);
  const to = timetable.bus_held.find((r) => r.interchange);
  const seen = new Set();
  const stops = [...timetable.feeder, ...timetable.bus_baseline].filter((s) => {
    if (seen.has(s.stop_id)) return false;
    seen.add(s.stop_id);
    return true;
  });
  const feeder = trip(timetable.feeder, origin, feederColor);
  const busHeld = trip(timetable.bus_held, origin, busColor);
  const busBase = trip(timetable.bus_baseline, origin, COLOR.ghost);
  return {
    sim,
    origin,
    from,
    to,
    stops,
    feederColor,
    busColor,
    feeder,
    busHeld,
    busBase,
    // Stable arrays, so deck.gl only re-uploads trails when the simulation changes.
    routeData: [feeder, busBase],
    ghostData: [busBase],
    trailData: [feeder, busHeld],
    labels: [
      ...stops.filter((s) => !s.interchange).map((s) => ({ position: [s.lon, s.lat], text: s.name, size: 12 })),
      { position: [from.lon, from.lat], text: sim.scenario.interchange, size: 13, strong: true },
    ],
  };
}

// Where the transferring group is at time t, if visible.
function groupAt(model, t) {
  const { sim, from, to, busHeld, origin } = model;
  const { group, bus, outcome } = sim;
  if (t < group.feeder_arrival) return null;
  if (t < group.reaches_bus_stop) {
    const f = group.walk_seconds > 0 ? (t - group.feeder_arrival) / group.walk_seconds : 1;
    return {
      position: [from.lon + (to.lon - from.lon) * f, from.lat + (to.lat - from.lat) * f],
      color: COLOR.walk,
      text: `${group.riders} walking`,
    };
  }
  if (!outcome.makes_it) return { position: [to.lon, to.lat], color: COLOR.miss, text: `${group.riders} stranded` };
  if (t <= bus.departure) return { position: [to.lon, to.lat], color: COLOR.walk, text: 'boarding' };
  const riding = t - bus.departure < 120 && positionAt(busHeld, t - origin);
  return riding ? { position: riding, color: COLOR.walk, text: `+${group.riders} aboard`, riding: true } : null;
}

function layers(model, t, areaLabels) {
  const rel = t - model.origin;
  const vehicles = [
    { position: positionAt(model.feeder, rel), color: model.feederColor },
    { position: positionAt(model.busHeld, rel), color: model.busColor },
  ].filter((v) => v.position);
  const ghost = positionAt(model.busBase, rel);
  const group = groupAt(model, t);
  const trails = {
    getPath: (d) => d.path,
    getTimestamps: (d) => d.timestamps,
    getColor: (d) => d.color,
    capRounded: true,
    jointRounded: true,
    fadeTrail: true,
    trailLength: TRAIL_SECONDS,
    currentTime: rel,
  };
  return [
    new PathLayer({
      id: 'routes',
      data: model.routeData,
      getPath: (d) => d.path,
      getColor: (d) => [...(d === model.busBase ? model.busColor : d.color), 55],
      getWidth: 3,
      widthUnits: 'pixels',
      capRounded: true,
      jointRounded: true,
    }),
    new TripsLayer({ id: 'baseline-trail', data: model.ghostData, ...trails, opacity: 0.45, widthMinPixels: 4 }),
    new TripsLayer({ id: 'trails', data: model.trailData, ...trails, opacity: 1, widthMinPixels: 6 }),
    new ScatterplotLayer({
      id: 'stops',
      data: model.stops,
      getPosition: (d) => [d.lon, d.lat],
      getRadius: (d) => (d.interchange ? 6 : 4),
      radiusUnits: 'pixels',
      getFillColor: COLOR.ink,
      getLineColor: (d) => (d.interchange ? [255, 255, 255] : COLOR.stop),
      stroked: true,
      lineWidthUnits: 'pixels',
      getLineWidth: 1.5,
    }),
    new ScatterplotLayer({
      id: 'ghost-bus',
      data: ghost ? [ghost] : [],
      getPosition: (d) => d,
      getRadius: 8,
      radiusUnits: 'pixels',
      filled: false,
      stroked: true,
      getLineColor: [...COLOR.ghost, 200],
      lineWidthUnits: 'pixels',
      getLineWidth: 2,
    }),
    new ScatterplotLayer({
      id: 'vehicles',
      data: vehicles,
      getPosition: (d) => d.position,
      getRadius: 7,
      radiusUnits: 'pixels',
      getFillColor: (d) => d.color,
      stroked: true,
      getLineColor: COLOR.ink,
      lineWidthUnits: 'pixels',
      getLineWidth: 2,
    }),
    new ScatterplotLayer({
      id: 'group',
      data: group && !group.riding ? [group] : [],
      getPosition: (d) => d.position,
      getRadius: 6,
      radiusUnits: 'pixels',
      getFillColor: (d) => d.color,
      stroked: true,
      getLineColor: COLOR.ink,
      lineWidthUnits: 'pixels',
      getLineWidth: 2,
    }),
    new TextLayer({
      id: 'areas',
      data: areaLabels,
      getPosition: (d) => d.position,
      getText: (d) => d.text,
      getSize: 11,
      getColor: COLOR.area,
      ...TEXT,
    }),
    new TextLayer({
      id: 'stop-labels',
      data: model.labels,
      getPosition: (d) => d.position,
      getText: (d) => d.text,
      getSize: (d) => d.size,
      getColor: (d) => (d.strong ? [255, 255, 255] : COLOR.label),
      getTextAnchor: 'start',
      getAlignmentBaseline: 'center',
      getPixelOffset: [11, 0],
      outlineWidth: 4,
      outlineColor: [...COLOR.ink, 255],
      ...TEXT,
    }),
    new TextLayer({
      id: 'group-label',
      data: group ? [group] : [],
      getPosition: (d) => d.position,
      getText: (d) => d.text,
      getSize: 12,
      getColor: (d) => d.color,
      getPixelOffset: [0, -16],
      outlineWidth: 4,
      outlineColor: [...COLOR.ink, 255],
      ...TEXT,
    }),
  ];
}

export async function createMapView(container, { basemapUrl, onFirstRender }) {
  const map = new MapLibreMap({
    container,
    style: basemapStyle(basemapUrl),
    center: [-30.02, -39.997],
    zoom: 13,
    minZoom: 9,
    maxZoom: 18,
    attributionControl: false,
    dragRotate: false,
    pitchWithRotate: false,
    touchPitch: false,
    fadeDuration: 0,
  });
  map.touchZoomRotate.disableRotation();
  map.keyboard.disableRotation();
  let model = null;
  let lastTime = 0;
  let drawn = false;
  const overlay = new MapLibreOverlay({
    interleaved: true,
    layers: [],
    // The first frame with the replay's layers can lag the map's load event
    // (shaders, label atlas); report it so the UI knows the map is showing.
    onAfterRender: () => {
      if (!drawn && model) {
        drawn = true;
        onFirstRender?.();
      }
    },
  });
  map.addControl(overlay);

  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('The map did not finish loading.')), 15000);
    map.once('load', () => {
      clearTimeout(timer);
      resolve();
    });
  });

  let areaLabels = [];
  try {
    const geojson = await (await fetch(basemapUrl)).json();
    areaLabels = geojson.features
      .filter((f) => f.properties?.kind === 'label')
      .map((f) => ({ position: f.geometry.coordinates, text: f.properties.name }));
  } catch {
    // Area names are decoration; the replay works without them.
  }

  return {
    setSimulation(sim) {
      model = buildModel(sim);
    },
    fit() {
      if (!model) return;
      const lons = model.stops.map((s) => s.lon);
      const lats = model.stops.map((s) => s.lat);
      map.fitBounds(
        [
          [Math.min(...lons), Math.min(...lats)],
          [Math.max(...lons), Math.max(...lats)],
        ],
        { padding: { top: 48, bottom: 48, left: 48, right: 150 }, duration: 0, maxZoom: 15.5 },
      );
    },
    render(t) {
      lastTime = t;
      if (model) overlay.setProps({ layers: layers(model, t, areaLabels) });
    },
    resize() {
      map.resize();
      this.render(lastTime);
    },
  };
}

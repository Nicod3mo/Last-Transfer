import './style.css';
import { bundledScenario, simulate } from './api.js';
import { fmt, minutes, parse, plural } from './time.js';
import { renderTimetable } from './timetable.js';

const SLIDER_MAX = 300;
const API_MAX_HOLD = 1800;
const UPLOAD_LIMIT = 256 * 1024;

const $ = (id) => document.getElementById(id);
const els = {
  mapView: $('map-view'),
  map: $('map'),
  mapLoading: $('map-loading'),
  timetableView: $('timetable-view'),
  timetable: $('timetable'),
  webglNotice: $('webgl-notice'),
  viewToggle: $('view-toggle'),
  copy: $('copy-link'),
  toast: $('toast'),
  scenarioName: $('scenario-name'),
  interchange: $('interchange-name'),
  hold: $('hold'),
  holdOut: $('hold-out'),
  commandForm: $('command-form'),
  command: $('command'),
  commandError: $('command-error'),
  reach: $('stat-reach'),
  reachNote: $('stat-reach-note'),
  depart: $('stat-depart'),
  departNote: $('stat-depart-note'),
  riders: $('stat-riders'),
  ridersNote: $('stat-riders-note'),
  cost: $('stat-cost'),
  costNote: $('stat-cost-note'),
  verdict: $('verdict'),
  minHold: $('min-hold-text'),
  useMinHold: $('use-min-hold'),
  file: $('scenario-file'),
  dataError: $('data-error'),
  reset: $('reset-scenario'),
  play: $('play'),
  scrubber: $('scrubber'),
  clock: $('clock'),
  speed: $('speed'),
  status: $('status'),
};

const params = new URLSearchParams(location.search);
const state = {
  bundled: null,
  scenario: null,
  uploaded: false,
  sim: null,
  hold: readHold(params.get('hold')),
  t: null,
  range: { start: 0, end: 1 },
  playing: false,
  speed: Number(els.speed.value),
  mode: 'loading',
  webgl: false,
};
let mapView = null;
let requestSeq = 0;

class StaleResponse extends Error {}

function readHold(value) {
  const n = Number.parseInt(value ?? '', 10);
  return Number.isInteger(n) && n >= 0 && n <= API_MAX_HOLD ? n : 0;
}

function webgl2Available() {
  try {
    return Boolean(document.createElement('canvas').getContext('webgl2'));
  } catch {
    return false;
  }
}

// Every control funnels through here, so the slider, the command box and the
// scrubber always show one consistent simulation. Late answers are dropped.
async function requestSim(args) {
  const mine = ++requestSeq;
  const sim = await simulate({ ...args, scenario: state.uploaded ? state.scenario : undefined });
  if (mine !== requestSeq) throw new StaleResponse();
  return sim;
}

function setScenario(scenario, uploaded) {
  state.scenario = scenario;
  state.uploaded = uploaded;
  updateRange();
}

function updateRange() {
  const { feeder, bus } = state.scenario;
  const start = Math.min(feeder.stops[0].departure, bus.stops[0].departure) - 60;
  const end = Math.max(feeder.stops.at(-1).arrival, bus.stops.at(-1).arrival + Math.max(SLIDER_MAX, state.hold)) + 60;
  state.range = { start, end };
  els.scrubber.min = String(start);
  els.scrubber.max = String(end);
}

function defaultStart(sim) {
  return Math.max(state.range.start, sim.group.feeder_arrival - 300);
}

function acceptSim(sim) {
  state.sim = sim;
  state.hold = sim.hold_seconds;
  if (sim.hold_seconds > Number(els.hold.max)) els.hold.max = String(sim.hold_seconds);
  updateRange();
  els.hold.value = String(sim.hold_seconds);
  els.holdOut.textContent = `${sim.hold_seconds} s`;
  renderPanel(sim);
  history.replaceState(null, '', `${location.pathname}?hold=${sim.hold_seconds}`);
  mapView?.setSimulation(sim);
  if (state.mode === 'timetable') renderTimetable(els.timetable, sim);
  drawFrame();
}

function renderPanel(sim) {
  const { scenario, group, bus, outcome: o } = sim;
  els.scenarioName.textContent = scenario.name;
  els.interchange.textContent = scenario.interchange;
  document.querySelectorAll('.bus-route').forEach((n) => (n.textContent = scenario.bus_route));
  document.querySelectorAll('.feeder-route').forEach((n) => (n.textContent = scenario.feeder_route));
  els.command.placeholder = `hold ${scenario.bus_route} 60s`;

  els.reach.textContent = group.reaches_bus_stop_text;
  els.reachNote.textContent = o.makes_it
    ? o.margin_seconds === 0
      ? 'as the doors close'
      : `${o.margin_seconds} s to spare`
    : `${-o.margin_seconds} s after it leaves`;
  els.depart.textContent = bus.departure_text;
  els.departNote.textContent = sim.hold_seconds
    ? `published ${bus.scheduled_departure_text}, +${sim.hold_seconds} s`
    : 'as published';
  els.riders.textContent = `${o.riders_make_it} of ${group.riders}`;
  els.ridersNote.textContent = o.riders_saved
    ? `${plural(o.riders_saved, 'rider', 'riders')} saved by the hold`
    : o.makes_it
      ? 'they connect without a hold'
      : `${plural(o.riders_stranded, 'rider', 'riders')} stranded`;
  els.cost.textContent = minutes(o.added_onboard_passenger_minutes);
  els.costNote.textContent = `for the ${plural(o.onboard_passengers, 'rider', 'riders')} aboard`;
  els.verdict.textContent = o.summary;
  els.minHold.textContent =
    o.minimum_hold_seconds === 0
      ? 'The group connects without any hold.'
      : `Shortest hold that connects: ${o.minimum_hold_seconds} s.`;
  els.useMinHold.hidden = o.minimum_hold_seconds === 0 || o.minimum_hold_seconds === sim.hold_seconds;
  els.useMinHold.textContent = `Hold ${o.minimum_hold_seconds} s`;
  document.body.dataset.outcome = o.makes_it ? 'connects' : 'misses';
}

function describe(sim, t) {
  const { group, bus, outcome, scenario, timetable } = sim;
  const first = timetable.feeder[0];
  if (t < first.departure) return `${scenario.feeder_route} has not left ${first.name} yet.`;
  if (t < group.feeder_arrival) return `${scenario.feeder_route} is running, due at ${group.feeder_arrival_text}.`;
  const busGone = t >= bus.departure;
  const togo = Math.ceil(group.reaches_bus_stop - t);
  if (t < group.reaches_bus_stop) {
    return busGone
      ? `${bus.route} has left; the group is still walking, ${togo} s away.`
      : `The group is walking to ${bus.route}: ${togo} s to go.`;
  }
  if (!busGone) return `The group reached ${bus.route} and is boarding.`;
  return outcome.makes_it
    ? `${bus.route} left at ${bus.departure_text} with the group aboard.`
    : `${bus.route} left at ${bus.departure_text}; ${plural(group.riders, 'rider is', 'riders are')} stranded.`;
}

function drawFrame() {
  if (state.t == null || !state.sim) return;
  els.scrubber.value = String(Math.round(state.t));
  els.clock.textContent = fmt(state.t);
  els.status.textContent = describe(state.sim, state.t);
  mapView?.render(state.t);
}

let rafId = 0;
let lastTick = 0;

function play() {
  if (state.t >= state.range.end) state.t = state.range.start;
  state.playing = true;
  lastTick = 0;
  els.play.textContent = 'Pause';
  els.play.setAttribute('aria-label', 'Pause');
  if (!rafId) rafId = requestAnimationFrame(tick);
}

function pause() {
  state.playing = false;
  els.play.textContent = 'Play';
  els.play.setAttribute('aria-label', 'Play');
  cancelAnimationFrame(rafId);
  rafId = 0;
}

function tick(now) {
  rafId = 0;
  if (!state.playing) return;
  if (lastTick) {
    state.t += ((now - lastTick) / 1000) * state.speed;
    if (state.t > state.range.end) state.t = state.range.start;
  }
  lastTick = now;
  drawFrame();
  rafId = requestAnimationFrame(tick);
}

let holdTimer = 0;
function scheduleHold(hold) {
  clearTimeout(holdTimer);
  holdTimer = setTimeout(async () => {
    try {
      acceptSim(await requestSim({ hold }));
      els.commandError.textContent = '';
    } catch (err) {
      if (!(err instanceof StaleResponse)) toast(err.message);
    }
  }, 40);
}

async function runCommand(text) {
  els.commandError.textContent = '';
  try {
    acceptSim(await requestSim({ command: text }));
  } catch (err) {
    if (!(err instanceof StaleResponse)) els.commandError.textContent = err.message;
  }
}

async function setMode(mode) {
  if (mode === 'map' && !mapView) {
    try {
      const { createMapView } = await import('./map.js');
      mapView = await createMapView(els.map, {
        basemapUrl: '/basemap.geojson',
        onFirstRender: () => {
          document.body.dataset.mapReady = 'true';
          els.mapLoading.hidden = true;
        },
      });
      mapView.setSimulation(state.sim);
    } catch (err) {
      console.error(err);
      state.webgl = false;
      mapView = null;
      mode = 'timetable';
    }
  }
  state.mode = mode;
  document.body.dataset.mode = mode;
  els.mapView.hidden = mode !== 'map';
  els.timetableView.hidden = mode !== 'timetable';
  els.webglNotice.hidden = state.webgl;
  els.viewToggle.textContent = mode === 'map' ? 'Timetable view' : 'Map view';
  els.viewToggle.setAttribute('aria-pressed', String(mode === 'timetable'));
  els.viewToggle.disabled = !state.webgl;
  els.viewToggle.title = state.webgl ? '' : 'The map needs WebGL2';
  if (mode === 'timetable') {
    renderTimetable(els.timetable, state.sim);
  } else {
    mapView.resize();
    mapView.fit();
  }
  drawFrame();
}

async function copyLink() {
  const url = new URL(location.pathname, location.origin);
  url.searchParams.set('hold', String(state.hold));
  url.searchParams.set('t', fmt(state.t));
  const link = url.toString();
  els.copy.dataset.link = link;
  const note = state.uploaded ? ' It opens the bundled scenario with this hold.' : '';
  try {
    await navigator.clipboard.writeText(link);
    toast(`Link copied.${note}`);
  } catch {
    toast(`Copy this link: ${link}${note}`, 8000);
  }
}

async function loadFile() {
  const file = els.file.files?.[0];
  els.dataError.textContent = '';
  if (!file) return;
  try {
    if (file.size > UPLOAD_LIMIT) throw new Error('That file is over 256 KB, the upload limit.');
    let scenario;
    try {
      scenario = JSON.parse(await file.text());
    } catch {
      throw new Error('That file is not valid JSON.');
    }
    const mine = ++requestSeq;
    const sim = await simulate({ hold: 0, scenario });
    if (mine !== requestSeq) return;
    setScenario(scenario, true);
    state.t = defaultStart(sim);
    acceptSim(sim);
    mapView?.fit();
    els.reset.hidden = false;
    toast(`Loaded ${sim.scenario.name}.`);
  } catch (err) {
    els.dataError.textContent = err.message;
  } finally {
    els.file.value = '';
  }
}

async function resetScenario() {
  setScenario(state.bundled, false);
  try {
    const sim = await requestSim({ hold: 0 });
    state.t = defaultStart(sim);
    acceptSim(sim);
    mapView?.fit();
    els.reset.hidden = true;
  } catch (err) {
    if (!(err instanceof StaleResponse)) els.dataError.textContent = err.message;
  }
}

let toastTimer = 0;
function toast(message, ms = 2600) {
  els.toast.textContent = message;
  els.toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (els.toast.hidden = true), ms);
}

function bindControls() {
  els.hold.max = String(Math.max(SLIDER_MAX, state.hold));
  els.hold.addEventListener('input', () => {
    const hold = Number(els.hold.value);
    els.holdOut.textContent = `${hold} s`;
    scheduleHold(hold);
  });
  els.commandForm.addEventListener('submit', (event) => {
    event.preventDefault();
    runCommand(els.command.value);
  });
  els.useMinHold.addEventListener('click', () => scheduleHold(state.sim.outcome.minimum_hold_seconds));
  els.scrubber.addEventListener('input', () => {
    pause();
    state.t = Number(els.scrubber.value);
    drawFrame();
  });
  els.play.addEventListener('click', () => (state.playing ? pause() : play()));
  els.speed.addEventListener('change', () => (state.speed = Number(els.speed.value)));
  els.copy.addEventListener('click', copyLink);
  els.viewToggle.addEventListener('click', () => setMode(state.mode === 'map' ? 'timetable' : 'map'));
  els.file.addEventListener('change', loadFile);
  els.reset.addEventListener('click', resetScenario);
}

async function init() {
  bindControls();
  try {
    state.bundled = await bundledScenario();
    setScenario(state.bundled, false);
    const sim = await requestSim({ hold: state.hold });
    const t = parse(params.get('t'));
    state.t = t ?? defaultStart(sim);
    acceptSim(sim);
  } catch (err) {
    document.body.dataset.mode = 'error';
    els.scenarioName.textContent = 'Could not load the scenario';
    els.verdict.textContent = `${err.message} Reload to try again.`;
    return;
  }
  state.webgl = webgl2Available();
  await setMode(state.webgl && params.get('view') !== 'timetable' ? 'map' : 'timetable');
  if (t0Requested() || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  play();
}

function t0Requested() {
  return parse(params.get('t')) !== null;
}

init();

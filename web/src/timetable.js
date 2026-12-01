// Timetable view: the whole replay as text, used when WebGL is unavailable
// and whenever someone prefers tables to the map.

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key === 'className') node.className = value;
    else node.setAttribute(key, value);
  }
  for (const child of children) {
    if (child != null) node.append(child);
  }
  return node;
}

function table(caption, headers, rows) {
  return el(
    'table',
    { className: 'tt' },
    el('caption', {}, caption),
    el('thead', {}, el('tr', {}, ...headers.map((h) => el('th', { scope: 'col' }, h)))),
    el(
      'tbody',
      {},
      ...rows.map(({ cells, interchange }) =>
        el(
          'tr',
          interchange ? { className: 'interchange' } : {},
          ...cells.map((cell, i) =>
            i === 0
              ? el('th', { scope: 'row' }, cell.text)
              : el('td', cell.changed ? { className: 'changed' } : {}, cell.text),
          ),
        ),
      ),
    ),
  );
}

export function renderTimetable(root, sim) {
  if (!sim) return;
  const { scenario, group, bus, outcome, timetable } = sim;
  const feederRows = timetable.feeder.map((r) => ({
    interchange: r.interchange,
    cells: [{ text: r.name }, { text: r.arrival_text }, { text: r.departure_text }],
  }));
  const last = timetable.bus_baseline.length - 1;
  const busRows = timetable.bus_baseline.map((base, i) => {
    const held = timetable.bus_held[i];
    const baseTime = i === last ? base.arrival_text : base.departure_text;
    const heldTime = i === last ? held.arrival_text : held.departure_text;
    return {
      interchange: base.interchange,
      cells: [{ text: base.name }, { text: baseTime }, { text: heldTime, changed: heldTime !== baseTime }],
    };
  });
  const walk = el(
    'p',
    { className: 'tt-walk' },
    `Walk ${group.walk_seconds} s from ${group.from_stop_name} to ${group.to_stop_name}: ` +
      `${group.feeder_arrival_text} → ${group.reaches_bus_stop_text}. ` +
      (outcome.makes_it
        ? `${group.riders} riders board ${bus.route}, which leaves at ${bus.departure_text}.`
        : `${bus.route} leaves at ${bus.departure_text}; ${group.riders} riders are stranded.`),
  );
  root.replaceChildren(
    el('p', { className: 'tt-summary' }, outcome.summary),
    table(
      `${scenario.feeder_route} ${scenario.feeder_route_name} (trip ${scenario.feeder_trip_id})`.replace(/\s+/g, ' '),
      ['Stop', 'Arrives', 'Departs'],
      feederRows,
    ),
    walk,
    table(
      `${scenario.bus_route} ${scenario.bus_route_name} (trip ${scenario.bus_trip_id})`.replace(/\s+/g, ' '),
      ['Stop', 'Published', sim.hold_seconds ? `With ${sim.hold_seconds} s hold` : 'With no hold'],
      busRows,
    ),
  );
}

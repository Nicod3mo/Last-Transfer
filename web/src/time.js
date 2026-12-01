// Service-day times: seconds after the start of the GTFS service day, with
// hours allowed past 23 so a midnight bus reads 24:00:00.

const pad = (n) => String(n).padStart(2, '0');

export function fmt(secs) {
  const s = Math.max(0, Math.round(secs));
  return `${pad(Math.floor(s / 3600))}:${pad(Math.floor((s % 3600) / 60))}:${pad(s % 60)}`;
}

export function parse(text) {
  const m = /^(\d{1,2}):([0-5]\d):([0-5]\d)$/.exec(String(text ?? '').trim());
  return m ? Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3]) : null;
}

export function minutes(value) {
  return Number.isInteger(value) ? String(value) : value.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
}

export function plural(n, one, many) {
  return `${n} ${n === 1 ? one : many}`;
}

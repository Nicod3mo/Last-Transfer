// Client for the Rust API. Every control (slider, command, upload) goes
// through POST /api/simulate, so they all share one simulation.

async function readJson(res) {
  try {
    return await res.json();
  } catch {
    return { error: `The server answered ${res.status}.` };
  }
}

export async function bundledScenario() {
  const res = await fetch('/api/scenario');
  const body = await readJson(res);
  if (!res.ok) throw new Error(body.error || `The server answered ${res.status}.`);
  return body;
}

export async function simulate({ hold, command, scenario }) {
  const body = {};
  if (scenario) body.scenario = scenario;
  if (command !== undefined) body.command = command;
  else body.hold_seconds = hold ?? 0;
  const res = await fetch('/api/simulate', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  });
  const data = await readJson(res);
  if (!res.ok) throw new Error(data.error || `The server answered ${res.status}.`);
  return data;
}

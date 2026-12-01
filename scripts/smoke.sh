#!/usr/bin/env bash
# Post-deploy smoke check for Last Transfer.
#
#   bash scripts/smoke.sh https://last-transfer.fly.dev
#
# Passes when the deployment is healthy and the bundled fixture's 60-second
# hold saves all eight riders for 20 onboard passenger-minutes, while 59
# seconds saves no one.
set -euo pipefail

base="${1:-}"
if [[ -z "$base" ]]; then
  echo "usage: $0 https://your-app.fly.dev" >&2
  exit 2
fi
base="${base%/}"

fetch() {
  curl --fail --silent --show-error --max-time 15 --retry 3 --retry-delay 2 "$base$1"
}

expect() {
  local body="$1" want="$2" what="$3"
  if [[ "$body" != *"$want"* ]]; then
    echo "smoke: FAIL $what: expected $want in" >&2
    printf '%s\n' "${body:0:600}" >&2
    exit 1
  fi
}

health=$(fetch /health)
expect "$health" '"status":"ok"' "/health"

hold60=$(fetch '/api/simulate?hold=60')
expect "$hold60" '"hold_seconds":60' "60 s hold"
expect "$hold60" '"reaches_bus_stop_text":"24:01:00"' "60 s hold"
expect "$hold60" '"riders_saved":8' "60 s hold"
expect "$hold60" '"added_onboard_passenger_minutes":20.0' "60 s hold"

hold59=$(fetch '/api/simulate?hold=59')
expect "$hold59" '"riders_saved":0' "59 s hold"

echo "smoke: ok: $base holds N2 60 s, saving 8 riders for 20 onboard passenger-minutes"

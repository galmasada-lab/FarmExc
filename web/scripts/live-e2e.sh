#!/usr/bin/env bash
# Runs e2e/live.spec.ts against a real farmexcd: builds the server, gives it a fresh PostgreSQL
# database and a temporary journal directory, serves the static site with /api proxied to it, and
# cleans everything up afterwards.
#
#   FARMEXC_TEST_DATABASE_URL=postgres://postgres:pw@127.0.0.1:5432/postgres?sslmode=disable \
#     scripts/live-e2e.sh            (from web/, after npm run build)
set -euo pipefail

: "${FARMEXC_TEST_DATABASE_URL:?set FARMEXC_TEST_DATABASE_URL to a role that may create databases}"
here="$(cd "$(dirname "$0")/.." && pwd)"
port="${FARMEXC_E2E_PORT:-18080}"
work="$(mktemp -d)"
db="farmexc_e2e_$(date +%s)_$$"
pid=""

admin_url="$FARMEXC_TEST_DATABASE_URL"
db_url="$(printf '%s' "$admin_url" | sed -E "s#/[^/?]*(\?|$)#/${db}\1#")"

cleanup() {
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  psql "$admin_url" -qc "DROP DATABASE IF EXISTS ${db} WITH (FORCE)" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

psql "$admin_url" -qc "CREATE DATABASE ${db}"
(cd "$here/../server" && go build -o "$work/farmexcd" ./cmd/farmexcd)

secret="e2e-secret-e2e-secret-e2e-secret-e2e"
# Rate limits are off here because every test request comes from 127.0.0.1; deploy/rehearse.sh
# checks them on the production stack.
FARMEXC_MODE=simulation \
FARMEXC_LISTEN="127.0.0.1:${port}" \
FARMEXC_DATA="$work/journal" \
FARMEXC_JWT_SECRET="$secret" \
FARMEXC_DATABASE_URL="$db_url" \
FARMEXC_RATE_LIMITS=off \
FARMEXC_MARKET_MAKER=off \
FARMEXC_TRADING_HOURS=off \
  "$work/farmexcd" >"$work/farmexcd.log" 2>&1 &
pid=$!

for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:${port}/healthz" >/dev/null 2>&1; then break; fi
  if ! kill -0 "$pid" 2>/dev/null; then cat "$work/farmexcd.log"; echo "farmexcd exited" >&2; exit 1; fi
  sleep 0.2
done
curl -fsS "http://127.0.0.1:${port}/healthz" >/dev/null || { cat "$work/farmexcd.log"; exit 1; }

# An operator token minted the way the owner does on the server (farmexc-admin-token).
admin_token="$(FARMEXC_JWT_SECRET="$secret" "$work/farmexcd" admin-token e2e-ops | head -1)"

cd "$here"
status=0
FARMEXC_E2E_ADMIN_TOKEN="$admin_token" FARMEXC_API="http://127.0.0.1:${port}" npx playwright test e2e/live.spec.ts "$@" || status=$?
if [ "$status" -ne 0 ]; then echo "--- farmexcd log ---"; tail -50 "$work/farmexcd.log"; fi
exit "$status"

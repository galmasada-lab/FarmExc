#!/usr/bin/env bash
# Local go-live rehearsal: builds and starts the real production stack (deploy/docker-compose.yml:
# PostgreSQL, farmexcd, Caddy with the website) on this machine under *.localhost names, then checks
# what farmexc-golive checks on the server, plus trading, WebSocket, restarts and shared-host mode.
#
#   deploy/rehearse.sh            (needs Docker with compose; ports 80, 443 and 8480 free)
#
# Caddy issues a certificate from its own local CA for *.localhost names, so this exercises the same
# Caddyfile as production; only the certificate issuer differs (Let's Encrypt on the server).
# Behind a TLS-intercepting proxy set REHEARSE_CA=/path/to/ca-bundle.crt so the builds can download.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
project="farmexc-rehearse"
www=www.farmexc.localhost
apex=farmexc.localhost
R=(--resolve "$www:443:127.0.0.1" --resolve "$apex:443:127.0.0.1")
B="https://$www"
J='content-type: application/json'
failures=0

pass() { printf '  [ok]   %s\n' "$*"; }
fail() { printf '  [FAIL] %s\n' "$*"; failures=$((failures + 1)); }
expect() { # name, got, want
  if [[ $2 == "$3" ]]; then pass "$1"; else fail "$1: got '$2', want '$3'"; fi
}

mkdir -p "$work/data/journal" "$work/data/postgres" "$work/data/caddy"
cat >"$work/env" <<EOF
FARMEXC_MODE=simulation
FARMEXC_DOMAIN=$www
FARMEXC_APEX=$apex
FARMEXC_DATA=$work/data
POSTGRES_USER=farmexc
POSTGRES_DB=farmexc
POSTGRES_PASSWORD=$(openssl rand -hex 16)
FARMEXC_JWT_SECRET=$(openssl rand -hex 32)
FARMEXC_ENV_FILE=$work/env
# The rehearsal trades at whatever time CI runs; production keeps trading hours on.
FARMEXC_TRADING_HOURS=off
EOF

files=(-f "$here/docker-compose.yml")
if [[ -n ${REHEARSE_CA:-} ]]; then
  mkdir -p "$work/ca" && cp "$REHEARSE_CA" "$work/ca/ca-bundle.crt"
  cat >"$work/override.yml" <<EOF
services:
  farmexcd:
    build: {network: host, additional_contexts: {proxyca: $work/ca}, args: {HTTPS_PROXY: "${HTTPS_PROXY:-}", https_proxy: "${HTTPS_PROXY:-}"}}
  caddy:
    build: {network: host, additional_contexts: {proxyca: $work/ca}, args: {HTTPS_PROXY: "${HTTPS_PROXY:-}", https_proxy: "${HTTPS_PROXY:-}"}}
EOF
  files+=(-f "$work/override.yml")
fi
dc() { docker compose -p "$project" --env-file "$work/env" "${files[@]}" "$@"; }

cleanup() {
  if [[ $failures -gt 0 ]]; then dc logs --tail 60 || true; fi
  dc down -v --remove-orphans >/dev/null 2>&1 || true
  docker run --rm -v "$work:/w" alpine:3.22 rm -rf /w/data >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

wait_healthy() { # url, extra curl args...
  local url=$1; shift
  for _ in $(seq 1 90); do
    if curl -fsS -k --max-time 3 "$@" "$url" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  return 1
}

echo "== Build (arm64 and amd64 use the same Dockerfiles; this builds for $(uname -m))"
dc build -q

echo "== Public mode (Caddy owns 80/443, apex -> www, automatic HTTPS)"
dc up -d --quiet-pull
wait_healthy "$B/healthz" "${R[@]}" || fail "/healthz never answered"
expect "/healthz 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/healthz")" 200
expect "/healthz reports simulation" "$(curl -sk "${R[@]}" "$B/healthz" | jq -r .mode)" simulation
expect "http://apex -> https://www in one hop" \
  "$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' -H "Host: $apex" http://127.0.0.1/markets/?a=1)" \
  "301 https://$www/markets/?a=1"
expect "https://apex -> https://www" \
  "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code} %{redirect_url}' "https://$apex/x")" "301 https://$www/x"
expect "http://www -> https://www" \
  "$(curl -s -o /dev/null -w '%{http_code}' -H "Host: $www" http://127.0.0.1/)" 308
expect "home page 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/")" 200
expect "trade page 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/trade/")" 200
expect "unknown page 404" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/no-such-page/")" 404
curl -sk "${R[@]}" "$B/no-such-page/" | grep -qi 'simulat' && pass "404 page is the site's own" || fail "404 page is not the site's"
headers="$(curl -sk "${R[@]}" -D - -o /dev/null "$B/")"
for h in content-security-policy strict-transport-security x-frame-options x-content-type-options referrer-policy "x-farmexc-mode: simulation"; do
  grep -qi "^$h" <<<"$headers" && pass "header $h" || fail "missing header $h"
done
grep -qi '^server:' <<<"$headers" && fail "Server header leaks" || pass "no Server header"
asset="$(curl -sk "${R[@]}" "$B/" | grep -oE '/_next/static/[^"]+\.js' | head -1)"
grep -qi 'immutable' <<<"$(curl -sk "${R[@]}" -D - -o /dev/null "$B$asset")" && pass "static assets cached as immutable" || fail "static asset caching"

echo "== Trading through Caddy"
pw='rehearsal password 2026'
t1="$(curl -sk "${R[@]}" -X POST "$B/api/v1/session" -H "$J" -d "{\"account\":\"reh-buyer\",\"password\":\"$pw\",\"create\":true}" | jq -r .data.token)"
t2="$(curl -sk "${R[@]}" -X POST "$B/api/v1/session" -H "$J" -d "{\"account\":\"reh-seller\",\"password\":\"$pw\",\"create\":true}" | jq -r .data.token)"
[[ $t1 == ey* && $t2 == ey* ]] && pass "accounts opened with passwords" || fail "account creation"
sym="$(curl -sk "${R[@]}" "$B/api/v1/instruments" | jq -r '[.data[] | select(.status=="open")][0].symbol')"
px="$(curl -sk "${R[@]}" "$B/api/v1/instruments" | jq -r --arg s "$sym" '.data[] | select(.symbol==$s) | .settlementCents')"
curl -sk "${R[@]}" -X POST "$B/api/v1/orders" -H "$J" -H "Authorization: Bearer $t1" \
  -d "{\"symbol\":\"$sym\",\"side\":\"buy\",\"type\":\"limit\",\"priceCents\":$px,\"qty\":2}" >/dev/null
got="$(curl -sk "${R[@]}" -X POST "$B/api/v1/orders" -H "$J" -H "Authorization: Bearer $t2" \
  -d "{\"symbol\":\"$sym\",\"side\":\"sell\",\"type\":\"limit\",\"priceCents\":$px,\"qty\":2}" | jq -r '[.data.events[].type] | index("trade") != null')"
expect "a simulated trade on $sym" "$got" true
ws=(--http1.1 -sk "${R[@]}" -o /dev/null -w '%{http_code}' -m 3 -H 'Connection: Upgrade' -H 'Upgrade: websocket'
  -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==')
expect "WebSocket upgrade through Caddy" "$(curl "${ws[@]}" -H "Origin: $B" "$B/api/v1/stream" || true)" 101
expect "WebSocket from another site refused" "$(curl "${ws[@]}" -H 'Origin: https://evil.example' "$B/api/v1/stream" || true)" 403
tok="$(dc exec -T farmexcd farmexcd admin-token rehearsal | head -1)"
[[ $tok == ey* ]] && pass "farmexc-admin-token works in the container" || fail "admin token"
pc="$(dc exec -T farmexcd farmexcd partners-check || true)"
[[ $pc == *"No partner connector is on"* ]] && pass "logistics partner connectors are off by default" || fail "partners-check: $pc"
fills() { curl -sk "${R[@]}" "$B/api/v1/fills" -H "Authorization: Bearer $t1" | jq '.data.fills // .data | length'; }
myfills="$(fills)"
[[ $myfills -ge 1 ]] && pass "the trade is in the buyer's own history ($myfills fill)" || fail "buyer has no fills"
quoting=0
for _ in $(seq 1 30); do
  quoting="$(curl -sk "${R[@]}" "$B/api/v1/admin/market-maker" -H "Authorization: Bearer $tok" | jq '[.data.books[] | select(.quoting)] | length')"
  [[ $quoting -ge 6 ]] && break
  sleep 2
done
[[ $quoting -ge 6 ]] && pass "simulated market maker quoting ($quoting books so far)" || fail "market maker not quoting ($quoting)"

echo "== Security on the production stack"
expect "session without a password refused" \
  "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' -X POST "$B/api/v1/session" -H "$J" -d '{"account":"reh-buyer"}')" 400
expect "wrong password refused" \
  "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' -X POST "$B/api/v1/session" -H "$J" -d '{"account":"reh-buyer","password":"not the password 1"}')" 401
codes=""
for _ in $(seq 1 12); do
  codes+="$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code} ' -X POST "$B/api/v1/session" -H "$J" -d '{"account":"reh-guess","password":"guessing password"}')"
done
[[ $codes == *429* ]] && pass "login rate limit per address (429 after 10 tries)" || fail "no login rate limit: $codes"
expect "no CORS for other sites" \
  "$(curl -sk "${R[@]}" -D - -o /dev/null -H 'Origin: https://evil.example' "$B/api/v1/instruments" | grep -ci '^access-control-allow-origin' || true)" 0

echo "== Launch waitlist on the production stack"
expect "settlement prices page 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/markets/settlement/")" 200
expect "settlement prices API marked simulated" "$(curl -sk "${R[@]}" "$B/api/v1/settlements" | jq -r .data.simulated)" true
expect "warehouse stock report API 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/api/v1/reports/stocks")" 200
expect "/join/ page 200" "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' "$B/join/")" 200
expect "waitlist sign-up accepted" \
  "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' -X POST "$B/api/v1/waitlist" -H "$J" -d '{"email":"rehearsal@example.org","name":"Rehearsal Grower","country":"IL","role":"farmer","produce":"dates","consent":true,"website":""}')" 202
waitlisted() { curl -sk "${R[@]}" "$B/api/v1/admin/waitlist" -H "Authorization: Bearer $tok" | jq -r '[.data.signups[] | select(.email == "rehearsal@example.org")] | length'; }
expect "operator sees the sign-up" "$(waitlisted)" 1

echo "== Restart: state survives (journal + database on the host)"
dc restart >/dev/null 2>&1
wait_healthy "$B/healthz" "${R[@]}" || fail "/healthz after restart"
t1="$(curl -sk "${R[@]}" -X POST "$B/api/v1/session" -H "$J" -d "{\"account\":\"reh-buyer\",\"password\":\"$pw\"}" | jq -r .data.token)"
expect "the buyer signs in again and still has its trade after restart" "$(fills)" "$myfills"
expect "waitlist sign-up survives the restart" "$(waitlisted)" 1
expect "journal owned by the unprivileged farmexcd user" "$(stat -c %u "$work/data/journal")" 10001

echo "== Shared-host mode (another web server owns 80/443; FarmExc on 127.0.0.1:8480)"
cat >>"$work/env" <<EOF
FARMEXC_PROXY_MODE=behind-proxy
FARMEXC_CADDYFILE=Caddyfile.behind-proxy
FARMEXC_HTTP_PORT=127.0.0.1:8480
FARMEXC_HTTPS_PORT=127.0.0.1:8481
EOF
dc up -d >/dev/null 2>&1
wait_healthy "http://127.0.0.1:8480/healthz" -H "Host: $www" || fail "/healthz on 127.0.0.1:8480"
expect "shared mode /healthz 200" "$(curl -s -o /dev/null -w '%{http_code}' -H "Host: $www" http://127.0.0.1:8480/healthz)" 200
expect "shared mode apex -> https://www" \
  "$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' -H "Host: $apex" http://127.0.0.1:8480/a)" "301 https://$www/a"
expect "shared mode serves the site over plain HTTP to the proxy" \
  "$(curl -s -o /dev/null -w '%{http_code}' -H "Host: $www" http://127.0.0.1:8480/markets/)" 200
expect "shared mode publishes nothing on public port 443" \
  "$(curl -sk "${R[@]}" -o /dev/null -w '%{http_code}' --max-time 3 "$B/healthz" || true)" 000
expect "trade history still there in shared mode" \
  "$(curl -s -H "Host: $www" "http://127.0.0.1:8480/api/v1/fills" -H "Authorization: Bearer $t1" | jq '.data.fills // .data | length')" "$myfills"

echo
if [[ $failures -gt 0 ]]; then echo "Rehearsal FAILED: $failures check(s)."; exit 1; fi
echo "Rehearsal passed: the stack is deployment-ready."

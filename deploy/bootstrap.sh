#!/usr/bin/env bash
# FarmExc server bootstrap (Ubuntu 24.04 on Oracle Cloud Always Free Ampere, Hetzner or any other
# host; arm64 or amd64). Oracle's Ubuntu images block ports 80/443 in iptables; step 2 opens them.
#
# Ways to run it (all idempotent, safe to run again):
#   1. New server, Hetzner "Cloud config":
#        #cloud-config
#        runcmd:
#          - curl -fsSL https://raw.githubusercontent.com/galmasada-lab/FarmExc/main/deploy/bootstrap.sh | bash
#   2. Any server, one line from the Mac (bootstrap, then go live):
#        ssh -t root@SERVER_IP 'curl -fsSL https://raw.githubusercontent.com/galmasada-lab/FarmExc/main/deploy/bootstrap.sh | bash && farmexc-golive'
#   3. After logging in:  sudo bash bootstrap.sh
#
# It prepares the machine only. Go-live itself is:  sudo farmexc-golive
# On a server that already runs something else (another site, another project) it is safe: it does
# not upgrade or restart other software, adds nothing outside /opt/farmexc, /etc/farmexc,
# /var/lib/farmexc and the farmexc-* commands, and farmexc-golive does not take ports 80/443 if
# another web server already has them (shared-host mode, see DEPLOYMENT.md).
# Nothing here costs money: Docker, Caddy and Let's Encrypt are free.
set -euo pipefail

REPO_URL="https://github.com/galmasada-lab/FarmExc.git"
APP_DIR=/opt/farmexc
CONF_DIR=/etc/farmexc
DATA_DIR=/var/lib/farmexc
SKIP_SYSTEMD=${SKIP_SYSTEMD:-0}   # used only by the automated container test

log() { printf '\n==> %s\n' "$*"; }

[[ $EUID -eq 0 ]] || { echo "Run as root: sudo bash $0"; exit 1; }
. /etc/os-release
[[ "${ID:-}" == "ubuntu" ]] || { echo "This script expects Ubuntu 24.04 (found ${ID:-unknown}). On Oracle Cloud choose the Canonical Ubuntu 24.04 image, not Oracle Linux."; exit 1; }
export DEBIAN_FRONTEND=noninteractive

log "1/7 Base tools"
apt-get update -q
# A full upgrade only on a fresh machine: on a server that already runs other software (Docker is
# already there) FarmExc does not upgrade or restart anything it does not own.
if ! command -v docker >/dev/null; then
  apt-get -y -q -o Dpkg::Options::=--force-confold upgrade
fi
apt-get install -y -q ca-certificates curl git gnupg dnsutils openssl iproute2 iptables netfilter-persistent \
  iptables-persistent unattended-upgrades jq
if [[ $SKIP_SYSTEMD != 1 ]]; then
  dpkg-reconfigure -f noninteractive unattended-upgrades || true
fi

log "2/7 Firewall: allow 80 and 443 (no-op where they are already open)"
for rule in "-p tcp --dport 80" "-p tcp --dport 443" "-p udp --dport 443"; do
  # shellcheck disable=SC2086
  iptables -C INPUT $rule -m conntrack --ctstate NEW -j ACCEPT 2>/dev/null ||
    iptables -I INPUT 1 $rule -m conntrack --ctstate NEW -j ACCEPT
done
netfilter-persistent save >/dev/null 2>&1 || true

log "3/7 Docker with the compose plugin (official repository, arm64 and amd64)"
if ! command -v docker >/dev/null; then
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu ${VERSION_CODENAME} stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -q
  apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
elif ! docker compose version >/dev/null 2>&1; then
  # Docker came from Ubuntu's own packages: add Ubuntu's compose v2 package, leave Docker alone.
  apt-get install -y -q docker-compose-v2 || apt-get install -y -q docker-compose-plugin
fi
if [[ $SKIP_SYSTEMD != 1 ]]; then systemctl enable --now docker; fi
id ubuntu >/dev/null 2>&1 && usermod -aG docker ubuntu || true

log "4/7 Swap file (4 GB safety margin for builds; skipped if the server already has swap)"
if [[ $SKIP_SYSTEMD != 1 ]] && [[ -z "$(swapon --show --noheadings)" ]]; then
  fallocate -l 4G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

log "5/7 Directories and secrets"
install -d -m 0750 "$CONF_DIR" "$DATA_DIR" "$DATA_DIR/journal" "$DATA_DIR/postgres" "$DATA_DIR/caddy"
install -d -m 0755 "$APP_DIR"
if [[ ! -f $CONF_DIR/env ]]; then
  umask 077
  cat > "$CONF_DIR/env" <<EOF
# Generated on $(date -u +%F). Never commit this file.
FARMEXC_MODE=simulation
FARMEXC_DOMAIN=www.farmexc.com
FARMEXC_APEX=farmexc.com
FARMEXC_DATA=$DATA_DIR
POSTGRES_USER=farmexc
POSTGRES_DB=farmexc
POSTGRES_PASSWORD=$(openssl rand -hex 24)
FARMEXC_JWT_SECRET=$(openssl rand -hex 32)
EOF
  umask 022
fi
chmod 600 "$CONF_DIR/env"

log "6/7 Service and helper commands"
cat > /etc/systemd/system/farmexc.service <<EOF
[Unit]
Description=FarmExc (docker compose)
Requires=docker.service
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
WorkingDirectory=$APP_DIR/deploy
EnvironmentFile=$CONF_DIR/env
ExecStart=/usr/bin/docker compose --env-file $CONF_DIR/env up -d --build --remove-orphans
ExecStop=/usr/bin/docker compose --env-file $CONF_DIR/env down
TimeoutStartSec=1200

[Install]
WantedBy=multi-user.target
EOF

cat > /usr/local/sbin/farmexc-golive <<'GOLIVE'
#!/usr/bin/env bash
# Go live: fetch the code, start FarmExc, verify DNS and HTTPS.
# Usage: sudo farmexc-golive [--check]
# Non-interactive (works in a one-line ssh command). If another web server already uses ports
# 80/443, FarmExc runs behind it (shared-host mode) and this prints the block to add to that server.
set -euo pipefail
REPO_URL="https://github.com/galmasada-lab/FarmExc.git"
APP_DIR=/opt/farmexc
ENV_FILE=/etc/farmexc/env
LOCAL_PORT=8480           # shared-host mode: FarmExc's own Caddy listens on 127.0.0.1:8480 (plain HTTP)
APEX=farmexc.com
WWW=www.farmexc.com

ok()   { printf '  [ok]   %s\n' "$*"; }
bad()  { printf '  [FAIL] %s\n' "$*"; FAILED=1; }

check() {
  FAILED=0
  local ip
  ip=$(curl -fsS4 --max-time 10 https://checkip.amazonaws.com | tr -d '[:space:]') || ip=""
  echo "This server's public IP: ${ip:-unknown}"
  for name in "$APEX" "$WWW"; do
    for ns in 1.1.1.1 8.8.8.8; do
      got=$(dig +short "$name" A @"$ns" 2>/dev/null | grep -E '^[0-9.]+$' | sort -u | paste -sd, - || true)
      if [[ -n $ip && $got == "$ip" ]]; then ok "$name -> $got (via $ns)"; else bad "$name -> ${got:-nothing} via $ns, expected $ip"; fi
    done
  done
  if dig +short CAA "$APEX" @1.1.1.1 | grep -q letsencrypt.org; then ok "CAA allows Let's Encrypt"; else printf '  [note] no CAA record (optional)\n'; fi
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 "https://$WWW/healthz" || true)
  [[ $code == 200 ]] && ok "https://$WWW/healthz answers 200" || bad "https://$WWW/healthz answered ${code:-nothing}"
  issuer=$(echo | openssl s_client -connect "$WWW:443" -servername "$WWW" 2>/dev/null | openssl x509 -noout -issuer 2>/dev/null || true)
  [[ $issuer == *"Let's Encrypt"* ]] && ok "certificate from Let's Encrypt" || bad "certificate issuer: ${issuer:-none}"
  loc=$(curl -s -o /dev/null -w '%{redirect_url}' --max-time 15 "http://$APEX/" || true)
  [[ $loc == https://$WWW/* ]] && ok "http://$APEX redirects to https://$WWW" || bad "http://$APEX redirects to '${loc:-nowhere}'"
  return $FAILED
}

setting() { grep -E "^$1=" "$ENV_FILE" | tail -1 | cut -d= -f2- || true; }
set_setting() {
  if grep -qE "^$1=" "$ENV_FILE"; then sed -i -E "s|^$1=.*|$1=$2|" "$ENV_FILE"; else echo "$1=$2" >> "$ENV_FILE"; fi
}

# Which process (if any, other than FarmExc's own containers) listens on 80 or 443.
port_owner() {
  ss -ltnpH '( sport = :80 or sport = :443 )' 2>/dev/null | grep -v docker-proxy | grep -oE 'users:\(\("[^"]+"' | head -1 | cut -d'"' -f2 || true
}
farmexc_running() { docker ps --format '{{.Names}}' 2>/dev/null | grep -q '^farmexc-caddy'; }

print_proxy_block() {
  local owner=$1
  echo
  echo "  ============================================================================"
  echo "  Ports 80/443 on this server belong to '${owner:-another web server}', so FarmExc runs"
  echo "  behind it on 127.0.0.1:$LOCAL_PORT. Add this to that web server once (Claude can do it"
  echo "  over ssh on request), then run: sudo farmexc-golive --check"
  echo "  ----------------------------------------------------------------------------"
  case "$owner" in
    caddy*)
      cat <<EOF
  # Caddyfile of the existing Caddy (then: caddy reload, or restart its container)
  $WWW, $APEX {
      reverse_proxy 127.0.0.1:$LOCAL_PORT
  }
EOF
      ;;
    *)
      cat <<EOF
  # nginx: /etc/nginx/sites-available/farmexc, then
  #   ln -s /etc/nginx/sites-available/farmexc /etc/nginx/sites-enabled/ && nginx -t && systemctl reload nginx
  #   certbot --nginx -d $WWW -d $APEX --redirect      (free Let's Encrypt certificate)
  server {
      listen 80;
      server_name $WWW $APEX;
      location / {
          proxy_pass http://127.0.0.1:$LOCAL_PORT;
          proxy_http_version 1.1;
          proxy_set_header Host \$host;
          proxy_set_header Upgrade \$http_upgrade;
          proxy_set_header Connection \$http_connection;
          proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
          proxy_set_header X-Forwarded-Proto \$scheme;
          proxy_read_timeout 1h;
      }
  }
EOF
      ;;
  esac
  echo "  ============================================================================"
}

[[ $EUID -eq 0 ]] || { echo "Run as root: sudo farmexc-golive"; exit 1; }
[[ -f $ENV_FILE ]] || { echo "Run deploy/bootstrap.sh first (it creates $ENV_FILE)."; exit 1; }
if [[ ${1:-} == --check ]]; then check; exit $?; fi

echo "Step 1/4: Fetch the code"
if [[ -d $APP_DIR/.git ]]; then git -C "$APP_DIR" pull --ff-only -q; else git clone -q --depth 1 "$REPO_URL" "$APP_DIR"; fi
if [[ ! -f $APP_DIR/deploy/docker-compose.yml ]]; then
  echo "  deploy/docker-compose.yml is not in the repository yet (it arrives in build Phase 4)."
  echo "  The server is ready; run 'sudo farmexc-golive' again once the build reports it is deployment-ready."
  exit 0
fi

echo "Step 2/4: Public or shared-host mode"
mode=$(setting FARMEXC_PROXY_MODE)
if [[ -z $mode ]]; then
  owner=$(port_owner)
  if [[ -n $owner ]] && ! farmexc_running; then mode=behind-proxy; else mode=public; fi
  set_setting FARMEXC_PROXY_MODE "$mode"
fi
if [[ $mode == behind-proxy ]]; then
  set_setting FARMEXC_CADDYFILE Caddyfile.behind-proxy
  set_setting FARMEXC_HTTP_PORT "127.0.0.1:$LOCAL_PORT"
  set_setting FARMEXC_HTTPS_PORT "127.0.0.1:$((LOCAL_PORT + 1))"
  echo "  Shared-host mode: another web server owns ports 80/443; FarmExc listens on 127.0.0.1:$LOCAL_PORT."
else
  set_setting FARMEXC_CADDYFILE Caddyfile
  echo "  Public mode: FarmExc's Caddy serves ports 80/443 and gets the certificate itself."
fi

echo "Step 3/4: Build and start FarmExc (first time 5-10 minutes)"
systemctl daemon-reload
systemctl enable farmexc >/dev/null
systemctl restart farmexc
for _ in $(seq 1 60); do
  if curl -fsS --max-time 3 -H "Host: $WWW" "http://127.0.0.1:${LOCAL_PORT}/healthz" >/dev/null 2>&1 ||
     curl -fsSk --max-time 3 --resolve "$WWW:443:127.0.0.1" "https://$WWW/healthz" >/dev/null 2>&1; then
    echo "  FarmExc is running."; break
  fi
  sleep 5
done

if [[ $mode == behind-proxy ]]; then
  print_proxy_block "$(port_owner)"
  echo
  echo "Step 4/4: Verify"
  if check; then echo; echo "FarmExc is live at https://$WWW (simulation mode)."; exit 0; fi
  echo "Some checks fail until the block above is added to the existing web server (and DNS points here)."
  exit 1
fi

echo "Step 4/4: Verify (certificate issuance can take a minute)"
for attempt in 1 2 3 4 5 6; do
  if check; then echo; echo "FarmExc is live at https://$WWW (simulation mode)."; exit 0; fi
  echo "  ...retrying in 20 s ($attempt/6)"; sleep 20
done
echo "Some checks failed. See DEPLOYMENT.md, section 'If a check fails'."
exit 1
GOLIVE
chmod 0755 /usr/local/sbin/farmexc-golive

cat > /usr/local/sbin/farmexc-update <<'UPDATE'
#!/usr/bin/env bash
# Pull the latest code and restart.  Usage: sudo farmexc-update
set -euo pipefail
git -C /opt/farmexc pull --ff-only
systemctl restart farmexc
systemctl --no-pager status farmexc | head -5
UPDATE
chmod 0755 /usr/local/sbin/farmexc-update

cat > /usr/local/sbin/farmexc-admin-token <<'ADMINTOKEN'
#!/usr/bin/env bash
# Print a 12-hour operator token for https://www.farmexc.com/admin/ .
# Usage: sudo farmexc-admin-token [operator-name]
set -euo pipefail
cd /opt/farmexc/deploy
exec docker compose --env-file /etc/farmexc/env exec -T farmexcd farmexcd admin-token "$@"
ADMINTOKEN
chmod 0755 /usr/local/sbin/farmexc-admin-token
cat > /usr/local/sbin/farmexc-set-keys <<'SETKEYS'
#!/usr/bin/env bash
# Add the logistics partner keys (DEPLOYMENT.md Part C), switch those connectors on and check each
# one with a live read call. Connectors only read prices, schedules and tracking; nothing is booked.
# Usage: sudo farmexc-set-keys          asks for each key (Enter keeps the current one, '-' clears it)
#        sudo farmexc-set-keys --off    switches every partner connector off again
set -euo pipefail
ENV_FILE=${FARMEXC_ENV_FILE:-/etc/farmexc/env}
TEST_MODE=${FARMEXC_SET_KEYS_TEST:-0} # 1: no restart and no live check (CI)
if [[ $TEST_MODE != 1 && $EUID -ne 0 ]]; then echo "Run as root: sudo farmexc-set-keys"; exit 1; fi
[[ -f $ENV_FILE ]] || { echo "$ENV_FILE not found: run the go-live first (DEPLOYMENT.md Part B)."; exit 1; }

get() { awk -v k="$1" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) } END { print v }' "$ENV_FILE"; }
setv() { # setv KEY VALUE ('' removes the line)
  local tmp
  tmp=$(mktemp "$ENV_FILE.XXXXXX")
  K="$1" V="$2" awk 'BEGIN { k = ENVIRON["K"]; v = ENVIRON["V"] }
    index($0, k "=") == 1 { if (!done && v != "") print k "=" v; done = 1; next }
    { print }
    END { if (!done && v != "") print k "=" v }' "$ENV_FILE" > "$tmp"
  chmod 0600 "$tmp"
  mv "$tmp" "$ENV_FILE"
}
valid() { [[ $1 =~ ^[A-Za-z0-9._~+/=:@-]+$ ]]; }
ask() { # ask KEY "question" secret(0|1)
  local cur val hint
  cur=$(get "$1")
  if [[ $3 == 1 ]]; then hint=${cur:+set; Enter keeps it}; else hint=$cur; fi
  while true; do
    if [[ $3 == 1 ]]; then read -r -s -p "  $2 [${hint:-not set}]: " val; echo; else read -r -p "  $2 [${hint:-not set}]: " val; fi
    [[ -z $val ]] && return 0
    if [[ $val == - ]]; then setv "$1" ""; return 0; fi
    if valid "$val"; then setv "$1" "$val"; return 0; fi
    echo "  That does not look like a key (letters, digits and ._~+/=:@- only). Try again."
  done
}
restart() {
  [[ $TEST_MODE == 1 ]] && { echo "(test mode: no restart)"; return 0; }
  cd /opt/farmexc/deploy
  docker compose --env-file "$ENV_FILE" up -d farmexcd >/dev/null
  for _ in $(seq 1 30); do docker compose --env-file "$ENV_FILE" exec -T farmexcd true 2>/dev/null && return 0; sleep 2; done
  echo "farmexcd did not come back; see: cd /opt/farmexc/deploy && sudo docker compose logs --tail 50 farmexcd"
  exit 1
}

if [[ ${1:-} == --off ]]; then
  setv FARMEXC_PARTNERS off
  restart
  echo "All logistics partner connectors are off. Keys stay in $ENV_FILE."
  exit 0
fi

echo "Logistics partner keys (DEPLOYMENT.md Part C). Press Enter to skip any you do not have yet."
echo
echo "C1. Maersk Track & Trace (free, developer.maersk.com app)"
ask FARMEXC_DCSA_TNT_KEY "Consumer Key" 1
if [[ -n $(get FARMEXC_DCSA_TNT_KEY) ]]; then
  setv FARMEXC_DCSA_TNT_URL https://api.maersk.com/track-and-trace-private
  setv FARMEXC_DCSA_TNT_KEY_HEADER Consumer-Key
else
  setv FARMEXC_DCSA_TNT_URL ""
  setv FARMEXC_DCSA_TNT_KEY_HEADER ""
fi
echo
echo "C2. Maersk spot prices (only after Maersk has approved spot-offer access)"
ask FARMEXC_MAERSK_CLIENT_ID "Spot offers Consumer Key" 1
ask FARMEXC_MAERSK_CLIENT_SECRET "Secret, if Maersk issued one" 1
echo
echo "C3. Terminal49 container tracking (needs a paid plan; skip unless approved)"
ask FARMEXC_TRACKING_KEY "API key" 1
echo
echo "C4. Optional: another carrier's DCSA sailing schedules"
ask FARMEXC_DCSA_SCHEDULES_URL "Base URL" 0
ask FARMEXC_DCSA_SCHEDULES_KEY "Key" 1
ask FARMEXC_DCSA_SCHEDULES_KEY_HEADER "Key header name (e.g. API-Key)" 0
echo
echo "D. Free farm data (docs/agdata.md)"
echo "D1. TomorrowNow Africa forecasts (token from TomorrowNow)"
ask FARMEXC_TOMORROWNOW_TOKEN "API token" 1
echo "D2. Google Agricultural Understanding field mapping (key of the allowlisted Cloud project)"
ask FARMEXC_GOOGLE_ALU_KEY "API key" 1
echo
echo "E. Official market data (docs/official-data-sources.md; free keys, sent by email at signup)"
echo "E1. USDA NASS Quick Stats key (US crop condition)"
ask FARMEXC_USDA_NASS_KEY "API key" 1
echo "E2. api.data.gov key (USDA FAS world supply and stocks)"
ask FARMEXC_USDA_FAS_KEY "API key" 1
echo "E3. data.gov.in key (India Agmarknet daily mandi prices)"
ask FARMEXC_DATA_GOV_IN_KEY "API key" 1
echo "E4. USDA My Market News key (My Profile on mymarketnews.ams.usda.gov; daily US cash prices)"
ask FARMEXC_USDA_MMN_KEY "API key" 1
echo "E5. South Korea KAMIS key (kamis.or.kr > Open-API > 이용신청; daily wholesale and retail prices)"
ask FARMEXC_KAMIS_KEY "API key (p_cert_key)" 1
echo "E6. KAMIS member id the key was issued to (p_cert_id)"
ask FARMEXC_KAMIS_ID "Member id" 0
echo
echo "F. WhatsApp line for farmers (docs/whatsapp-setup.md; Meta WhatsApp Cloud API)"
echo "F1. FarmExc's WhatsApp number, with country code (e.g. +447700900123)"
ask FARMEXC_WHATSAPP_NUMBER "Number" 0
echo "F2. Phone number ID (Meta: WhatsApp > API Setup)"
ask FARMEXC_WHATSAPP_PHONE_ID "Phone number ID" 0
echo "F3. Permanent access token (Meta: system user token)"
ask FARMEXC_WHATSAPP_TOKEN "Access token" 1
echo "F4. App secret (Meta: App settings > Basic)"
ask FARMEXC_WHATSAPP_APP_SECRET "App secret" 1
echo
echo "G. Price cross-check (docs/official-data-sources.md; free key from agriculturalwholesaleprices.com/signup,"
echo "   used only to compare FarmExc's official prices with theirs, never shown)"
ask FARMEXC_AWP_KEY "API key" 1
echo
echo "H. Farmer chat assistant (docs/assistant.md; Anthropic API, paid per use: set a key only after"
echo "   the owner approved the cost). Off while the key is empty."
echo "H1. Anthropic API key (console.anthropic.com > API keys)"
ask FARMEXC_ANTHROPIC_KEY "API key" 1
echo "H2. Model (empty = claude-opus-5-5; claude-sonnet-5-5 or claude-haiku-5-5 cost less)"
ask FARMEXC_ASSISTANT_MODEL "Model" 0
echo "H3. Spending cap per day in US dollars (empty = 5); the assistant pauses for the day at the cap"
ask FARMEXC_ASSISTANT_DAILY_USD "Dollars per day" 0

partners=$(get FARMEXC_DCSA_TNT_KEY)$(get FARMEXC_MAERSK_CLIENT_ID)$(get FARMEXC_TRACKING_KEY)$(get FARMEXC_DCSA_SCHEDULES_URL)
farmdata=$(get FARMEXC_TOMORROWNOW_TOKEN)$(get FARMEXC_GOOGLE_ALU_KEY)
official=$(get FARMEXC_USDA_NASS_KEY)$(get FARMEXC_USDA_FAS_KEY)$(get FARMEXC_DATA_GOV_IN_KEY)$(get FARMEXC_USDA_MMN_KEY)$(get FARMEXC_KAMIS_KEY)$(get FARMEXC_AWP_KEY)
whatsapp=$(get FARMEXC_WHATSAPP_TOKEN)
helper=$(get FARMEXC_ANTHROPIC_KEY)
if [[ -n $whatsapp && -z $(get FARMEXC_WHATSAPP_VERIFY_TOKEN) ]]; then
  setv FARMEXC_WHATSAPP_VERIFY_TOKEN "$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
fi
if [[ -n $partners ]]; then
  setv FARMEXC_PARTNERS live
else
  setv FARMEXC_PARTNERS off
  echo
  echo "No logistics partner keys: partner connectors stay off."
  if [[ -z $farmdata$official$whatsapp$helper ]]; then exit 0; fi
fi
echo
echo "Saved in $ENV_FILE. Restarting the engine and checking each key with one live read call..."
restart
if [[ $TEST_MODE == 1 ]]; then echo "(test mode: no live check)"; exit 0; fi
ok=1
if [[ -n $partners ]]; then
  docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd partners-check || ok=0
fi
if [[ -n $farmdata ]]; then
  docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd agdata-check || ok=0
fi
if [[ -n $official ]]; then
  for src in usda-nass usda-nass-prices usda-psd agmarknet usda-mmn kr-kamis; do
    case $src in
      usda-nass|usda-nass-prices) [[ -n $(get FARMEXC_USDA_NASS_KEY) ]] || continue ;;
      usda-psd) [[ -n $(get FARMEXC_USDA_FAS_KEY) ]] || continue ;;
      agmarknet) [[ -n $(get FARMEXC_DATA_GOV_IN_KEY) ]] || continue ;;
      usda-mmn) [[ -n $(get FARMEXC_USDA_MMN_KEY) ]] || continue ;;
      kr-kamis) [[ -n $(get FARMEXC_KAMIS_KEY) ]] || continue ;;
    esac
    docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd marketintel-sync "$src" || ok=0
  done
  if [[ -n $(get FARMEXC_AWP_KEY) ]]; then
    docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd marketintel-crosscheck || ok=0
  fi
fi
if [[ -n $whatsapp ]]; then
  docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd whatsapp-check || ok=0
  echo "WhatsApp webhook for Meta (WhatsApp > Configuration): callback URL https://farmexc.com/api/v1/farmer/inbound/whatsapp"
  echo "  verify token: $(get FARMEXC_WHATSAPP_VERIFY_TOKEN)   then subscribe to the 'messages' field."
fi
if [[ -n $helper ]]; then
  docker compose --env-file "$ENV_FILE" exec -T farmexcd farmexcd assistant-check || ok=0
fi
if [[ $ok == 1 ]]; then
  echo
  echo "Done: live partner and farm data is on (bookings stay simulated)."
else
  echo
  echo "A check FAILED (above). Re-run sudo farmexc-set-keys to fix that key, or sudo farmexc-set-keys --off."
  exit 1
fi
SETKEYS
chmod 0755 /usr/local/sbin/farmexc-set-keys
if [[ $SKIP_SYSTEMD != 1 ]]; then systemctl daemon-reload; fi

log "7/7 Done"
cat <<EOF

Server prepared. Next:  sudo farmexc-golive
(Repository: $REPO_URL  Data: $DATA_DIR  Secrets: $CONF_DIR/env)
EOF

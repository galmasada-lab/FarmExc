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
if [[ $SKIP_SYSTEMD != 1 ]]; then systemctl daemon-reload; fi

log "7/7 Done"
cat <<EOF

Server prepared. Next:  sudo farmexc-golive
(Repository: $REPO_URL  Data: $DATA_DIR  Secrets: $CONF_DIR/env)
EOF

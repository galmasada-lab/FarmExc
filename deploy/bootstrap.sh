#!/usr/bin/env bash
# FarmExc server bootstrap for Oracle Cloud Always Free (Ubuntu 24.04, Ampere A1 or x86).
#
# Two ways to run it (both idempotent, safe to run again):
#   1. Paste this whole file into "Initialization script" when creating the instance
#      (Create instance -> Show advanced options -> Management -> Paste cloud-init script).
#   2. Or after logging in:  sudo bash bootstrap.sh
#
# It prepares the machine only. Go-live itself is:  sudo farmexc-golive
# Nothing here costs money: Docker, Caddy (inside the app) and Let's Encrypt are free.
set -euo pipefail

REPO_SSH="git@github.com:galmasada-lab/FarmExc.git"
APP_DIR=/opt/farmexc
CONF_DIR=/etc/farmexc
DATA_DIR=/var/lib/farmexc
SKIP_SYSTEMD=${SKIP_SYSTEMD:-0}   # used only by the automated container test

log() { printf '\n==> %s\n' "$*"; }

[[ $EUID -eq 0 ]] || { echo "Run as root: sudo bash $0"; exit 1; }
. /etc/os-release
[[ "${ID:-}" == "ubuntu" ]] || { echo "This script expects Ubuntu (found ${ID:-unknown})."; exit 1; }
export DEBIAN_FRONTEND=noninteractive

log "1/7 System updates and base tools"
apt-get update -q
apt-get -y -q -o Dpkg::Options::=--force-confold upgrade
apt-get install -y -q ca-certificates curl git gnupg dnsutils openssl openssh-client iptables netfilter-persistent \
  iptables-persistent unattended-upgrades jq
if [[ $SKIP_SYSTEMD != 1 ]]; then
  dpkg-reconfigure -f noninteractive unattended-upgrades || true
fi

log "2/7 Firewall: open 80 and 443 (Oracle's Ubuntu image blocks them in iptables by default)"
for rule in "-p tcp --dport 80" "-p tcp --dport 443" "-p udp --dport 443"; do
  # shellcheck disable=SC2086
  iptables -C INPUT $rule -m conntrack --ctstate NEW -j ACCEPT 2>/dev/null ||
    iptables -I INPUT 1 $rule -m conntrack --ctstate NEW -j ACCEPT
done
netfilter-persistent save >/dev/null 2>&1 || true

log "3/7 Docker (official repository, works on arm64 and amd64)"
if ! command -v docker >/dev/null; then
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu ${VERSION_CODENAME} stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -q
  apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-compose-plugin
fi
if [[ $SKIP_SYSTEMD != 1 ]]; then systemctl enable --now docker; fi
id ubuntu >/dev/null 2>&1 && usermod -aG docker ubuntu || true

log "4/7 Swap file (4 GB safety margin for builds)"
if [[ $SKIP_SYSTEMD != 1 ]] && ! swapon --show | grep -q /swapfile; then
  fallocate -l 4G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

log "5/7 Directories, secrets and deploy key"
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
if [[ ! -f $CONF_DIR/deploy_key ]]; then
  ssh-keygen -q -t ed25519 -N "" -C "farmexc-server-deploy" -f "$CONF_DIR/deploy_key"
fi
chmod 600 "$CONF_DIR/deploy_key"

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
TimeoutStartSec=900

[Install]
WantedBy=multi-user.target
EOF

cat > /usr/local/sbin/farmexc-golive <<'GOLIVE'
#!/usr/bin/env bash
# Go live: fetch the code, start FarmExc, verify DNS and HTTPS.  Usage: sudo farmexc-golive [--check]
set -euo pipefail
REPO_SSH="git@github.com:galmasada-lab/FarmExc.git"
APP_DIR=/opt/farmexc
CONF_DIR=/etc/farmexc
APEX=farmexc.com
WWW=www.farmexc.com
export GIT_SSH_COMMAND="ssh -i $CONF_DIR/deploy_key -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new"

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

[[ $EUID -eq 0 ]] || { echo "Run as root: sudo farmexc-golive"; exit 1; }
if [[ ${1:-} == --check ]]; then check; exit $?; fi

echo "Step 1/4: GitHub access for this server (read-only deploy key)"
until git ls-remote "$REPO_SSH" HEAD >/dev/null 2>&1; do
  echo
  echo "  Add this key at https://github.com/galmasada-lab/FarmExc/settings/keys/new"
  echo "  Title: farmexc-server   Key: (the line below)   leave 'Allow write access' OFF, then Add key."
  echo
  cat "$CONF_DIR/deploy_key.pub"
  echo
  read -r -p "  Press Enter once the key is added... " _
done
echo "  GitHub access works."

echo "Step 2/4: Fetch the code"
if [[ -d $APP_DIR/.git ]]; then git -C "$APP_DIR" pull --ff-only; else git clone --depth 1 "$REPO_SSH" "$APP_DIR"; fi

echo "Step 3/4: Start FarmExc"
if [[ ! -f $APP_DIR/deploy/docker-compose.yml ]]; then
  echo "  deploy/docker-compose.yml is not in the repository yet (it arrives in build Phase 4)."
  echo "  The server is ready; run 'sudo farmexc-golive' again once the build reports it is deployment-ready."
  exit 0
fi
systemctl daemon-reload
systemctl enable farmexc >/dev/null
systemctl restart farmexc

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
export GIT_SSH_COMMAND="ssh -i /etc/farmexc/deploy_key -o IdentitiesOnly=yes"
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
(Repository: $REPO_SSH  Data: $DATA_DIR  Secrets: $CONF_DIR/env)
EOF

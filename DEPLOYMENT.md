# FarmExc — Deployment (Oracle Cloud Always Free, or Hetzner)

Goal: **go-live in under 15 minutes**, with as little typing as possible. Everything runs from one public repository (no keys to add), and every command below is copy-paste; replace only `SERVER_IP`.

| Part | When | Who | Time |
|---|---|---|---|
| A. Choose and prepare the server | Any time before go-live | Gal (one command or one form) | 2–10 min, once |
| B. Go-live | When `PROGRESS.md` says "deployment-ready" | Gal: DNS + one command | 10–15 min |

The site always runs in **simulation mode** (paper money) — see ARCHITECTURE.md D1. Docker, Caddy and Let's Encrypt certificates are free.

---

## Part A — Choose where it runs

| Option | Extra cost | Notes |
|---|---|---|
| **A-0. Oracle Cloud Always Free** (first choice once Gal's account is open) | **€0** | Arm Ampere A1 VM (up to 4 OCPU / 24 GB free; 2 OCPU / 12 GB is plenty) with the **Canonical Ubuntu 24.04** image. Steps in A-0 below. |
| A-1. Gal's existing Hetzner server** (recommended) | **€0** | FarmExc keeps to its own folders, containers, database and secrets (`/opt/farmexc`, `/etc/farmexc`, `/var/lib/farmexc`) and does not upgrade or restart the other project's software. Needs about **3 GB free memory** and 10 GB disk. If another web server already uses ports 80/443, FarmExc runs behind it (shared-host mode, below). |
| A-2. A new server in a separate Hetzner project `farmexc` | about **€6/month** excl. VAT: **CX23** (x86, 2 vCPU, 4 GB) €5.49 or **CAX11** (Arm, 2 vCPU, 4 GB) €5.99 (prices since 15 Jun 2026), plus the public IPv4 address (about €0.50) | Fully separate machine, billed hourly from creation. Do not add backups, volumes or load balancers (each costs extra). |

### A-0. Oracle Cloud Always Free (10 min)
Oracle Cloud console → **Compute → Instances → Create instance**:

| Setting | Value |
|---|---|
| Name | `farmexc-1` |
| Image | **Change image → Ubuntu → Canonical Ubuntu 24.04** (not Oracle Linux; the scripts expect Ubuntu) |
| Shape | **Change shape → Ampere → VM.Standard.A1.Flex**, 2 OCPU, 12 GB memory (shows "Always Free-eligible") |
| Networking | Create a new virtual cloud network and public subnet; **Assign a public IPv4 address: yes** |
| SSH keys | Upload your Mac's public key (`~/.ssh/id_ed25519.pub`) |
| Advanced options → Management → Initialization script | **Paste cloud-init script**: exactly the 3-line `#cloud-config` block shown in A-2 below |

**Create**, then copy the **Public IP address** (`SERVER_IP`). Then open the web ports in Oracle's network firewall (once, 2 min): instance page → **Subnet** link → **Security Lists** → *Default Security List* → **Add Ingress Rules**: Source CIDR `0.0.0.0/0`, IP protocol **TCP**, destination port **80,443** → Add; then one more rule with protocol **UDP**, port **443**. (Ubuntu's own firewall on Oracle images, which blocks these ports, is opened by `bootstrap.sh`.)

On Oracle the login user is `ubuntu`, not `root`, so the go-live command in B2 is:
```bash
ssh -t ubuntu@SERVER_IP sudo farmexc-golive
```
If "Out of capacity" appears for the Ampere shape, try another availability domain or try again later; it is free capacity, not a billing problem.

### A-1. Existing server: check room (1 min)
```bash
ssh root@SERVER_IP 'free -h; nproc; df -h /; ss -ltnp | grep -E ":(80|443) "'
```
Paste the output to Claude. Nothing else is needed before go-live day.

### A-2. New server (5 min)
https://console.hetzner.com → **+ New project** `farmexc` → **Add Server**: Location **Nuremberg** or **Falkenstein** · Image **Ubuntu 24.04** · Type **Shared vCPU → CX23** (or Arm64 **CAX11**) · Public IPv4 **on** · SSH key: your Mac's key · Name `farmexc-1` · **Cloud config**, paste exactly:
```yaml
#cloud-config
runcmd:
  - curl -fsSL https://raw.githubusercontent.com/galmasada-lab/FarmExc/main/deploy/bootstrap.sh | bash
```
**Create & Buy now**, and copy its IPv4 address (`SERVER_IP`). The server prepares itself in 5–8 minutes.

**Firewall (optional).** Hetzner servers have no cloud firewall unless you add one, and the site works without it. If you want one: Firewalls → Create firewall → inbound TCP 22, TCP 80, TCP 443, UDP 443 → apply to `farmexc-1` (free).

### A3. Optional, saves up to an hour on go-live day
Not needed any more: since 2026-12-18 the DNS for farmexc.com is hosted at **Cloudflare** (free plan, in Gal's Cloudflare account), whose records already use a short automatic TTL. GoDaddy is still the registrar; its nameservers are set to `fay.ns.cloudflare.com` and `merlin.ns.cloudflare.com`.

---

## Part B — Go-live (10–15 minutes)

### B1. Point the domain at the server (3 min)
Cloudflare → **farmexc.com → DNS → Records** (DNS moved from GoDaddy to Cloudflare on 2026-12-18; GoDaddy stays the registrar). Today the records are the GoDaddy parking addresses imported by Cloudflare (`@` → `3.33.130.190` and `15.197.148.33`, `www` → `farmexc.com`). Make the web records look exactly like this:

| Type | Name | Value | Proxy status | Action |
|---|---|---|---|---|
| A | `@` | `SERVER_IP` | **DNS only** (grey cloud) | Edit the existing `@` A record to `SERVER_IP` and switch the cloud to grey |
| A | `@` | `15.197.148.33` | — | **Delete** this second parking record (keep only one `@` A record) |
| CNAME | `www` | `farmexc.com` | **DNS only** (grey cloud) | Keep, switch the cloud to grey |
| CAA | `@` | `0 issue "letsencrypt.org"` (Flags `0`, Tag `issue`, CA domain `letsencrypt.org`) | — | **Add** |

The proxy must be off (grey): the go-live check expects the names to resolve to `SERVER_IP`, and Caddy gets its own Let's Encrypt certificate. Proxying through Cloudflare can be turned on later, with SSL/TLS mode **Full (strict)**.

**Do not touch the email records** (3 × `MX` `route1/2/3.mx.cloudflare.net`, `TXT` SPF `v=spf1 include:_spf.mx.cloudflare.net ~all`, `TXT` `cf2024-1._domainkey`). They run the free Cloudflare Email Routing that forwards `gal@farmexc.com` to Gal's FarmExc Gmail.

### B2. Start FarmExc (5–10 min, one command, unattended)
Existing server (A-1), from the Mac's Terminal:
```bash
ssh -t root@SERVER_IP 'curl -fsSL https://raw.githubusercontent.com/galmasada-lab/FarmExc/main/deploy/bootstrap.sh | bash && farmexc-golive'
```
New server (A-2), already prepared by its cloud config:
```bash
ssh -t root@SERVER_IP farmexc-golive
```
The script downloads the code (public repository, nothing to add on GitHub), builds and starts the database, matching engine, website and Caddy, waits for the Let's Encrypt certificate, runs the checks below and prints **"FarmExc is live at https://www.farmexc.com (simulation mode)."**

**Shared-host mode.** If another web server (nginx, Caddy, …) already owns ports 80/443 on the server, `farmexc-golive` does not touch it: FarmExc listens only on `127.0.0.1:8480` and the script prints the exact block to add to that web server (for nginx also the free `certbot` command). Claude can add it over SSH on request; then run `sudo farmexc-golive --check`. The choice is saved as `FARMEXC_PROXY_MODE` in `/etc/farmexc/env`.

### B3. What the script verifies (`sudo farmexc-golive --check` runs it again any time)
- `farmexc.com` and `www.farmexc.com` resolve to `SERVER_IP` at both Cloudflare (1.1.1.1) and Google (8.8.8.8) DNS
- `https://www.farmexc.com/healthz` answers 200
- the certificate is issued by Let's Encrypt
- `http://farmexc.com` redirects to `https://www.farmexc.com`

### If a check fails
| Check | Usual cause | Fix |
|---|---|---|
| Name does not resolve to `SERVER_IP` | DNS not updated yet, or a second `@` record left | Re-check B1; wait 5–10 min; run `sudo farmexc-golive --check` |
| `/healthz` not 200, certificate missing | Ports 80/443 closed | If you added a Hetzner firewall, it must allow TCP 80, TCP 443, UDP 443 (A-2) |
| Shared-host mode: `/healthz` not 200 | The existing web server has no FarmExc block yet | Add the block `farmexc-golive` printed, reload that web server, `sudo farmexc-golive --check` |
| Certificate missing, ports open | DNS still pointing elsewhere when Caddy asked | Fix DNS, then `sudo systemctl restart farmexc` |
| Anything else | — | `sudo journalctl -u farmexc -n 100` and `cd /opt/farmexc/deploy && sudo docker compose logs --tail 100` |

**Roll back** at any time by setting the `@` A record back to `3.33.130.190` in Cloudflare DNS.

---

## After go-live
- **Updates:** `sudo farmexc-update` (pulls the latest code from GitHub and restarts). Automatic deploys from GitHub can be added later.
- **Operator desk:** `sudo farmexc-admin-token` prints a 12-hour operator token; paste it on https://www.farmexc.com/admin/ to review surveillance alerts (wash trades, spoofing, layering), approve participant profiles, halt or resume a contract, issue warehouse receipts, record inspections and decide delivery disputes (paper money only). Do not share the token.
- **Data:** everything lives in `/var/lib/farmexc` (order journal, snapshots, database, certificates). Secrets are in `/etc/farmexc/env` (created on the server, never in GitHub).
- **Security updates:** installed automatically (unattended-upgrades).
- **Costs:** €0 on the existing server (A-1); about €6 a month for a separate CX23/CAX11 with IPv4 (A-2), billed from creation. Do not add Hetzner load balancers, volumes, backups or other paid extras; Docker, Caddy and Let's Encrypt certificates are free.

## Part C — Logistics partner accounts (after go-live, about 15 minutes; Claude reminds Gal, Gal never has to remind Claude)
Free accounts in FarmExc's name, so the logistics connectors (`server/internal/logistics/connect`) can read real tracking, and later real spot prices. Every connector stays **off** until its key is added, and connectors only *read*: nothing is booked with a carrier while FarmExc runs in simulation. Checked against the providers' own pages on 7 Dec 2026.

**C1. Maersk developer account: container tracking (free, 10 min)**
1. Open https://developer.maersk.com → **Register**, and create the account with the FarmExc company email (as on maersk.com/support/faqs/how-to-start-with-api: register, create your app, get your consumer keys).
2. Signed in, go to **My Apps → Create App** (name `farmexc`). Under the API products, pick **Track & Trace** only.
3. Open the app and copy its **Consumer Key**.
4. If the portal shows a price or a paid plan for the product, **stop** and tell Claude. Part C must cost nothing.

**C2. Maersk spot prices (only when Maersk agrees, no cost)**
Maersk's spot-offer API is not self-service. Maersk onboards each customer, issues a test key and then a production key. Ask through the Maersk account contact, or spotapisupport@maersk.com, for **Product Offers API access for FarmExc**. Do nothing else until they answer. When they send a Consumer Key (and maybe a secret), add it with C4. Until then FarmExc uses its own freight tables, marked as estimates.

**C3. Terminal49 container tracking: skip for now (paid)**
Terminal49's free plan cannot read containers through the API: a paid plan or a 7-day trial is needed. Maersk tracking (C1) covers FarmExc's own simulated shipments. Turn Terminal49 on only if Gal later decides to pay for it. Then: app.terminal49.com → **Developers → API Keys → Create**, copy the key once, and add it with C4.

**Air rates.** No account now. Air quotes come from a simulated table until an air partner is chosen.

**C4. Add the keys (2 min, copy-paste):**
```bash
ssh -t root@SERVER_IP farmexc-set-keys
```
The script asks for each key. Press **Enter** to skip one you don't have, or type `-` to remove a stored key. Keys are typed hidden and saved only in `/etc/farmexc/env`, never in GitHub. The script switches on the connectors that have keys, restarts the engine (about 10 seconds; the website stays up) and makes **one live read call per partner**. You'll see a line like `OK  DCSA track & trace  key accepted`, or `FAILED` with the partner's answer. `sudo farmexc-set-keys --off` switches every connector off again and keeps the keys. The same script also asks for the two free farm-data keys (section D: TomorrowNow token, Google Agricultural Understanding key; docs/agdata.md) and checks them with `farmexcd agdata-check`. Section H is the farmer chat assistant (docs/assistant.md): an Anthropic API key (paid per use, only after the owner approved the cost), the model and a daily dollar cap; it is checked with `farmexcd assistant-check`.

Booking freight for other people for a fee is freight forwarding, and some countries license it. Until a licensed forwarder partner is chosen, live booking stays off. Only tracking, schedules and (after C2) spot prices are live.

---

## What the build provides (contract for Phase 4 — met 7 Dec 2026)
| Requirement | Where |
|---|---|
| Settings from `/etc/farmexc/env` (`FARMEXC_MODE`, `FARMEXC_DOMAIN`, `FARMEXC_APEX`, `POSTGRES_*`, `FARMEXC_JWT_SECRET`) | `deploy/docker-compose.yml` (`env_file`, and `--env-file` for interpolation) |
| All state under `/var/lib/farmexc` (`journal/`, `postgres/`, `caddy/`) | compose volumes; farmexcd runs as uid 10001, a one-shot `journal-perms` service owns the journal for it |
| Caddy on `80/tcp`, `443/tcp`, `443/udp`; `https://www.farmexc.com` with automatic Let's Encrypt; `farmexc.com` (http and https) → `https://www.farmexc.com` in one hop | `deploy/Caddyfile`, `deploy/caddy-common.caddy` (shared site config, security headers incl. CSP and HSTS) |
| Shared-host mode (another web server owns 80/443) | `deploy/Caddyfile.behind-proxy`, selected by `FARMEXC_CADDYFILE`; ports from `FARMEXC_HTTP_PORT`/`FARMEXC_HTTPS_PORT` (bound to 127.0.0.1) |
| Escrow provider layer: sandbox by default, nothing to set. Optional in `/etc/farmexc/env`: `FARMEXC_ESCROW_PLATFORM_FEE_BPS` (default 50), `FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT` (default 0), `FARMEXC_ESCROW_WEBHOOK_SECRET` (≥32 characters, turns on `/api/v1/webhooks/escrow/sandbox`). `FARMEXC_ESCROW_PROVIDER=tazapay` needs its keys and talks to Tazapay's sandbox unless `FARMEXC_ESCROW_TAZAPAY_ENV=production` with `FARMEXC_ESCROW_REAL_MONEY_APPROVED=yes` (owner guide: `docs/tazapay.md`); any other provider refuses to start (D1) | `server/internal/escrow/config.go`, ARCHITECTURE.md §6a |
| Public proofs: escrow audit logs and shipment passports anchored in Bitcoin through the free OpenTimestamps calendars, on by default (`FARMEXC_ANCHOR=opentimestamps` in `deploy/docker-compose.yml`; put `FARMEXC_ANCHOR=off` in `/etc/farmexc/env` to stop). Needs outbound HTTPS to the calendars; nothing to sign up for. Optional: `FARMEXC_ANCHOR_EVERY` (default 1h), `FARMEXC_ANCHOR_CALENDARS` | `server/internal/anchor`, ARCHITECTURE.md §6b |
| Sanctions screening of every participant profile against the UN, EU and US Treasury (OFAC) lists, downloaded daily, on by default (`FARMEXC_SANCTIONS=live` in `deploy/docker-compose.yml`; `FARMEXC_SANCTIONS=off` in `/etc/farmexc/env` to stop). Free, no keys. Needs outbound HTTPS to scsanctions.un.org, webgate.ec.europa.eu and sanctionslistservice.ofac.treas.gov. Optional: `FARMEXC_SANCTIONS_EVERY` (default 24h). Check on `/admin/`: "Sanctions screening" shows each list's entries and last download | `server/internal/sanctions`, ARCHITECTURE.md §8a |
| `GET /healthz` 200 when engine, database and website are up | Caddy (website) proxies `/healthz` to farmexcd, which checks every engine shard and pings PostgreSQL |
| `arm64` and `amd64` | `server/Dockerfile`, `deploy/web.Dockerfile`: cross-compiled on the build machine, no `RUN` in runtime stages; CI builds arm64 |
| `restart: unless-stopped` | every long-running service |
| Rehearsed | `deploy/rehearse.sh` runs the real stack locally under `*.localhost` names (Caddy's local CA in place of Let's Encrypt) and checks health, redirects, headers, a trade, WebSocket, restart persistence and shared-host mode; runs in CI on every push |

Works on Hetzner and any other Ubuntu 24.04 server. `bootstrap.sh` is idempotent, `shellcheck` clean and run twice in CI.

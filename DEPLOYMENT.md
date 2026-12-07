# FarmExc — Deployment (Hetzner Cloud, Gal's existing account)

Goal: **go-live in under 15 minutes**. The slow, one-time part (creating the server) is done beforehand in Part A, and the server prepares itself automatically while it boots.

| Part | When | Who | Time |
|---|---|---|---|
| A. Create the server | About a week before go-live (it is billed from creation) | Gal | 10 min, once |
| B. Go-live | When `PROGRESS.md` says "deployment-ready" | Gal, with the helper script | 10–15 min |

**Hosting decision (5 Dec 2026):** Oracle Cloud Always Free refused the sign-up three times (its fraud check), so FarmExc runs on Gal's existing **Hetzner Cloud** account instead. Cost: one small shared server, roughly €5–8 a month depending on the plan (Hetzner's site shows plans from about €5.49/month excl. VAT). Everything else stays free: Docker, Caddy, Let's Encrypt certificates. The domain stays at GoDaddy (nameservers `ns31/ns32.domaincontrol.com`).

The site always runs in **simulation mode** (paper money) — see ARCHITECTURE.md D1.

---

## Part A — One-time preparation

### A1. Create the server in Hetzner Cloud (10 min)
Sign in at https://console.hetzner.com, open a project (a new one called `farmexc` keeps it apart from the other project), then **Add Server**:

| Setting | Value |
|---|---|
| Location | **Nuremberg** or **Falkenstein** (Germany) |
| Image | **Ubuntu 24.04** |
| Type | Shared vCPU, **Arm64 (Ampere)** if available, otherwise x86. At least **4 GB RAM**; **8 GB recommended** (database, engine, website and certificates on one machine) |
| Networking | Public IPv4 **on** (IPv6 may stay on) |
| SSH keys | Add your Mac's public key, or leave empty and Hetzner emails a root password |
| Firewalls | **Create firewall** → inbound rules: TCP 22, TCP 80, TCP 443, UDP 443 (any source) → apply to this server |
| Cloud config | Paste the **whole** content of [`deploy/bootstrap.sh`](deploy/bootstrap.sh) |
| Name | `farmexc-1` |

Click **Create & Buy now**. Copy the server's **IPv4 address** — written below as `SERVER_IP`.

### A2. Check the server prepared itself (2 min)
On the Mac, in Terminal:
```bash
ssh root@SERVER_IP
cloud-init status --wait        # wait for: status: done
tail -3 /var/log/cloud-init-output.log   # ends with: Server prepared. Next: sudo farmexc-golive
```
If you did not paste the script in A1, run it now instead: copy `deploy/bootstrap.sh` to the server and run `bash bootstrap.sh` (5–8 minutes). Claude can do this step on request if given SSH access.

### A3. Lower the DNS TTL at GoDaddy (2 min, at least a day before go-live)
GoDaddy → **My Products → farmexc.com → DNS**. Edit the `A` record named `@` and set **TTL to the lowest value offered (600 seconds)** without changing its value. This makes the switch on go-live day take effect within minutes.

---

## Part B — Go-live (10–15 minutes)

### B1. Point the domain at the server (3 min)
GoDaddy → **My Products → farmexc.com → DNS → DNS Records**. Today the records are GoDaddy's parking addresses (`@` → `3.33.130.190` and `15.197.148.33`, `www` → `farmexc.com`). Make the table look exactly like this:

| Type | Name | Value | TTL | Action |
|---|---|---|---|---|
| A | `@` | `SERVER_IP` | 600 seconds | Edit the existing `@` A record to `SERVER_IP` |
| A | `@` | `15.197.148.33` | — | **Delete** this second parking record (keep only one `@` A record) |
| CNAME | `www` | `@` (shown as `farmexc.com`) | 1 hour | Keep as it is |
| CAA | `@` | `0 issue "letsencrypt.org"` (Flags `0`, Tag `issue`, Value `letsencrypt.org`) | 1 hour | **Add** |

Also make sure **no GoDaddy Website Builder site or Domain Forwarding** is connected to farmexc.com (GoDaddy → farmexc.com → *Forwarding*: none). Otherwise GoDaddy puts its own records back.

Do **not** add an `AAAA` (IPv6) record: the server is configured for IPv4, and a wrong IPv6 record would break certificate issuance.

### B2. Start FarmExc (5–8 min)
```bash
ssh root@SERVER_IP
farmexc-golive
```
The first time, it prints a **deploy key** and the exact GitHub page to add it on (`github.com/galmasada-lab/FarmExc/settings/keys/new`, title `farmexc-server`, *Allow write access* **off**). Add it, press Enter, and the script then:
1. downloads the code,
2. starts the database, matching engine, website and Caddy,
3. waits for Let's Encrypt to issue the certificate,
4. checks everything (below) and prints **"FarmExc is live at https://www.farmexc.com (simulation mode)."**

### B3. What the script verifies (`sudo farmexc-golive --check` runs it again any time)
- `farmexc.com` and `www.farmexc.com` resolve to `SERVER_IP` at both Cloudflare (1.1.1.1) and Google (8.8.8.8) DNS
- `https://www.farmexc.com/healthz` answers 200
- the certificate is issued by Let's Encrypt
- `http://farmexc.com` redirects to `https://www.farmexc.com`

### If a check fails
| Check | Usual cause | Fix |
|---|---|---|
| Name does not resolve to `SERVER_IP` | DNS not updated yet, or a second `@` record left | Re-check B1; wait 5–10 min; run `sudo farmexc-golive --check` |
| `/healthz` not 200, certificate missing | Ports 80/443 closed | Re-check the Hetzner firewall in A1 (TCP 80, TCP 443, UDP 443) |
| Certificate missing, ports open | DNS still pointing elsewhere when Caddy asked | Fix DNS, then `sudo systemctl restart farmexc` |
| Anything else | — | `sudo journalctl -u farmexc -n 100` and `cd /opt/farmexc/deploy && sudo docker compose logs --tail 100` |

**Roll back** at any time by setting the `@` A record back to `3.33.130.190` at GoDaddy.

---

## After go-live
- **Updates:** `sudo farmexc-update` (pulls the latest code from GitHub and restarts). Automatic deploys from GitHub can be added later.
- **Operator desk:** `sudo farmexc-admin-token` prints a 12-hour operator token; paste it on https://www.farmexc.com/admin/ to review surveillance alerts (wash trades, spoofing, layering), approve participant profiles, halt or resume a contract, issue warehouse receipts, record inspections and decide delivery disputes (paper money only). Do not share the token.
- **Data:** everything lives in `/var/lib/farmexc` (order journal, snapshots, database, certificates). Secrets are in `/etc/farmexc/env` (created on the server, never in GitHub).
- **Security updates:** installed automatically (unattended-upgrades).
- **Costs:** one Hetzner Cloud server (roughly €5–8 a month, billed from creation; the plan's included traffic is far more than the site needs). Do not add Hetzner load balancers, volumes, backups or other paid extras; Docker, Caddy and Let's Encrypt certificates are free.

## Part C — Logistics partner accounts (after go-live, about 20 minutes; Claude reminds Gal, Gal never has to remind Claude)
Free accounts in FarmExc's name so the logistics connectors (PROGRESS.md Phase 5) can use real schedules, rates, tracking and reefer temperatures. All connectors stay off until their key is added.
- **C1. Maersk customer account** (free; gives the customer code the Maersk APIs need) — steps to be written by the build when the Maersk connector is done.
- **C2. Terminal49 developer key** (free tier, ~100 containers) — steps to be written by the build.
- **C3. WebCargo (Freightos) account** for air rates/booking — steps to be written by the build.
- **C4. Add the keys:** `sudo farmexc-set-keys` asks for each key, stores it in `/etc/farmexc/env`, switches that connector on and runs a live check — to be built with the connectors.
- Booking freight for other people for a fee is freight forwarding and needs a licence in some countries; until a licensed forwarder partner is chosen, live booking stays off and only schedules, rates, tracking and temperatures are live.

---

## What the build must provide (contract for Phase 4)
`deploy/bootstrap.sh` and `farmexc-golive` expect the repository to contain `deploy/docker-compose.yml` that:
- reads settings from `/etc/farmexc/env` (`FARMEXC_MODE`, `FARMEXC_DOMAIN`, `FARMEXC_APEX`, `POSTGRES_*`, `FARMEXC_JWT_SECRET`);
- stores all state under `/var/lib/farmexc` (`journal/`, `postgres/`, `caddy/`);
- runs Caddy publishing `80/tcp`, `443/tcp` and `443/udp`, serving `https://www.farmexc.com` with an automatic Let's Encrypt certificate and redirecting `farmexc.com` (http and https) to `https://www.farmexc.com`;
- answers `GET /healthz` with 200 when the engine, database and website are up;
- builds for both `arm64` (Hetzner Arm64 / Ampere) and `amd64`;
- restarts every service automatically (`restart: unless-stopped`).

Works on Hetzner and any other Ubuntu 24.04 server (the script was first written for Oracle; nothing in it is Oracle-specific except the harmless firewall step). The scripts were tested on Ubuntu 24.04: `shellcheck` clean; bootstrap run twice (second run keeps secrets and the deploy key, firewall rules not duplicated); `farmexc-golive` tested for the deploy-key prompt, the clone, the "not packaged yet" stop, and failure reporting.

# FarmExc — Deployment (Oracle Cloud Always Free, $0/month)

Goal: **go-live in under 15 minutes**. That is possible because the slow, one-time parts (Oracle account, server creation) are done beforehand in Part A, and the server prepares itself automatically while it boots.

| Part | When | Who | Time |
|---|---|---|---|
| A. Oracle account and server | Any day before go-live | Gal | 25–40 min, once (account verification can add waiting time) |
| B. Go-live | When `PROGRESS.md` says "deployment-ready" | Gal, with the helper script | 10–15 min |

Everything stays free: Oracle Always Free (Ampere A1, 2 OCPU / 12 GB, which is the whole Always Free Ampere allowance since Oracle halved it in 2026), Docker, Caddy, Let's Encrypt certificates. The domain stays at GoDaddy, where it is today (nameservers `ns31/ns32.domaincontrol.com`).

The site always runs in **simulation mode** (paper money) — see ARCHITECTURE.md D1.

---

## Part A — One-time preparation

### A1. Create the Oracle Cloud account (10–20 min)
1. Go to https://signup.oracle.com and choose the free tier.
2. Enter your details. Oracle asks for a payment card **only to verify identity**; Always Free resources are not charged. Do not upgrade to a paid account.
3. **Home region:** choose one close to Europe and the Middle East (for example Germany Central – Frankfurt). It **cannot be changed later**, and free Ampere servers are only available in your home region.
4. Wait for the "account ready" email, then sign in at https://cloud.oracle.com.

### A2. Create the server (10 min)
In the Oracle console: **☰ menu → Compute → Instances → Create instance.**

| Setting | Value |
|---|---|
| Name | `farmexc-1` |
| Image | **Canonical Ubuntu 24.04** (click *Change image* → Ubuntu) |
| Shape | *Change shape* → **Ampere** → `VM.Standard.A1.Flex`, **2 OCPUs, 12 GB memory** (shows "Always Free-eligible") |
| Networking | *Create new virtual cloud network* and *new public subnet*; **Assign a public IPv4 address: Yes** |
| SSH keys | *Generate a key pair for me* → **Save private key** (keep the file safe, e.g. `farmexc.key`) |
| Boot volume | *Specify a custom boot volume size*: **100 GB** (Always Free includes 200 GB in total) |
| Initialization script | *Show advanced options → Management → Paste cloud-init script*: paste the **whole** content of [`deploy/bootstrap.sh`](deploy/bootstrap.sh) |

Click **Create**. When the instance is *Running*, copy its **Public IPv4 address** — written below as `SERVER_IP`.

> **"Out of capacity" error?** Free Ampere capacity is sometimes full. Try another *Availability domain* in the same screen, try again a few hours later, or temporarily choose 1 OCPU / 6 GB (you can resize to 2 / 12 later for free).

### A3. Open web ports in Oracle's network firewall (3 min)
**☰ → Networking → Virtual cloud networks →** your new VCN **→ Security → Security lists → Default Security List → Add Ingress Rules**, three rules:

| Source CIDR | IP protocol | Destination port |
|---|---|---|
| `0.0.0.0/0` | TCP | `80` |
| `0.0.0.0/0` | TCP | `443` |
| `0.0.0.0/0` | UDP | `443` |

(Port 22 for SSH is already open by default. The server's own firewall is opened by the bootstrap script.)

### A4. Check the server prepared itself (2 min)
On the Mac, in Terminal (replace the key path and `SERVER_IP`):
```bash
chmod 600 ~/Downloads/farmexc.key
ssh -i ~/Downloads/farmexc.key ubuntu@SERVER_IP
cloud-init status --wait        # wait for: status: done
sudo tail -3 /var/log/cloud-init-output.log   # ends with: Server prepared. Next: sudo farmexc-golive
```
If you did not paste the script in A2, run it now instead: copy `deploy/bootstrap.sh` to the server and run `sudo bash bootstrap.sh` (takes 5–8 minutes).

### A5. Lower the DNS TTL at GoDaddy (2 min, at least a day before go-live)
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
ssh -i ~/Downloads/farmexc.key ubuntu@SERVER_IP
sudo farmexc-golive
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
| `/healthz` not 200, certificate missing | Port 80/443 closed in Oracle | Re-check A3 (all three rules) |
| Certificate missing, ports open | DNS still pointing elsewhere when Caddy asked | Fix DNS, then `sudo systemctl restart farmexc` |
| Anything else | — | `sudo journalctl -u farmexc -n 100` and `cd /opt/farmexc/deploy && sudo docker compose logs --tail 100` |

**Roll back** at any time by setting the `@` A record back to `3.33.130.190` at GoDaddy.

---

## After go-live
- **Updates:** `sudo farmexc-update` (pulls the latest code from GitHub and restarts). Automatic deploys from GitHub can be added later.
- **Data:** everything lives in `/var/lib/farmexc` (order journal, snapshots, database, certificates). Secrets are in `/etc/farmexc/env` (created on the server, never in GitHub).
- **Security updates:** installed automatically (unattended-upgrades).
- **Costs:** stay within Always Free: Ampere A1 up to 2 OCPU / 12 GB in total (one instance, or two of 1 OCPU), 200 GB of boot and block storage in total, 10 TB outbound data a month. Do not add load balancers or other paid services.
- **Idle reclamation:** Oracle may reclaim an Always Free instance that is idle for 7 days (95th-percentile CPU, network and memory all below 20%). A quiet simulated exchange can look idle. Data lives on the boot volume, but a reclaimed instance has to be recreated (Part A2) and FarmExc reinstalled. Oracle says Always Free resources stay free after an upgrade to a paid (pay-as-you-go) account, which avoids reclamation, but the account could then be charged for anything beyond the free limits; that choice is the owner's.

---

## What the build must provide (contract for Phase 4)
`deploy/bootstrap.sh` and `farmexc-golive` expect the repository to contain `deploy/docker-compose.yml` that:
- reads settings from `/etc/farmexc/env` (`FARMEXC_MODE`, `FARMEXC_DOMAIN`, `FARMEXC_APEX`, `POSTGRES_*`, `FARMEXC_JWT_SECRET`);
- stores all state under `/var/lib/farmexc` (`journal/`, `postgres/`, `caddy/`);
- runs Caddy publishing `80/tcp`, `443/tcp` and `443/udp`, serving `https://www.farmexc.com` with an automatic Let's Encrypt certificate and redirecting `farmexc.com` (http and https) to `https://www.farmexc.com`;
- answers `GET /healthz` with 200 when the engine, database and website are up;
- builds for both `arm64` (Oracle Ampere) and `amd64`;
- restarts every service automatically (`restart: unless-stopped`).

The scripts were tested on Ubuntu 24.04: `shellcheck` clean; bootstrap run twice (second run keeps secrets and the deploy key, firewall rules not duplicated); `farmexc-golive` tested for the deploy-key prompt, the clone, the "not packaged yet" stop, and failure reporting.

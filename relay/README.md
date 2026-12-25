**English** · [Tiếng Việt](README.vi.md)

# VNVR Relay

The server in the middle for VNVR remote access (the Hub role). Protocol: [docs/reference/hub-protocol.md](../docs/reference/hub-protocol.md#relay-websocket).

The Relay does only four things:
- keeps the WSS connections of Hubs (a Hub proves its key by challenge–response);
- forwards **sealed packets** between Client and Hub by `hub_id` (the Relay cannot read or change them);
- issues short-lived TURN credentials **after the Hub has accepted the session** (the bundled coturn, or [Cloudflare TURN](#cloudflare-turn));
- counts each Hub's TURN traffic per month and applies the Free / VNVR Cloud plan limits ([docs/reference/relay-licence.md](../docs/reference/relay-licence.md)). Self-hosted installs have no limit by default.

The Relay keeps no list of paired devices and has no right to let anyone view a camera. An attacker who takes over the Relay still cannot view anything: a Client only trusts packets signed by the Hub key it paired with on the LAN.

It is a separate Go module (`github.com/vnvr-app/vnvr-desktop/relay`).

## Self-hosting with Docker Compose

You need: a Linux server with a public IP (VPS), Docker + Docker Compose, and two domain names pointing to that IP (for example `relay.example.com` for signaling, `turn.example.com` for TURN).

If the server already runs a website, Redis or other services, see [Installing on a server that runs other services](#installing-on-a-server-that-runs-other-services).

1. Open the firewall: `80/tcp`, `443/tcp`, `3478/udp`, `3478/tcp`, `5349/tcp`, `49152-49999/udp`.
2. Get the source and configure:

   ```bash
   cd relay
   cp .env.example .env
   openssl rand -hex 32        # paste into TURN_SECRET in .env
   ```

   Fill in `RELAY_DOMAIN`, `TURN_DOMAIN`, `ACME_EMAIL`, `PUBLIC_IP`. For your own use you can set the `LIMIT_*` values to `0`.
3. Run:

   ```bash
   docker compose up -d --build
   curl https://relay.example.com/healthz     # returns "ok"
   ```

   Caddy requests Let's Encrypt certificates for both domains; coturn uses the `TURN_DOMAIN` certificate for `turns:`.
4. On the Hub computer: **Hub › This computer's Hub › Relay › Self-hosted**, enter `wss://relay.example.com`. Paired devices receive the new address by themselves; no new pairing is needed.

Update: `git pull && docker compose up -d --build`. The Relay stores a single file: TURN traffic per Hub for the month (`/data/usage.json`, volume `relay_data`); losing it only "forgives" that month's usage. After a restart, Hubs reconnect by themselves within a few seconds.

### Counting TURN traffic and limits (VNVR Cloud)

TURN credentials have the username `<expiry>:<hub_id>.<session>`, so every byte of a session through TURN is attributed to that Hub (both ends use the same credentials).

coturn sends traffic reports to Redis (`redis-statsdb`, the `stats` service in `docker-compose.yml`, open on `127.0.0.1` only, password = `TURN_SECRET`). The Relay subscribes to the channel `turn/realm/*/user/*/allocation/*/traffic` (deltas, roughly every 4096 packets and when an allocation closes), adds `rcvb + sentb` per `hub_id` and stores it per UTC month. coturn's Prometheus exporter is not used: it only updates when an allocation ends, and coturn documents that the username label leaks memory with temporary usernames.

By default the Relay **always issues TURN** for a session the Hub has accepted (unless `TURN_REQUIRE_LICENCE` is on, see below): viewers can always watch. When a Hub has used up `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` (or already has `LIMIT_TURN_SESSIONS_PER_GW` TURN sessions), a new session gets TURN with `limit: "turn_quota"` (or `"turn_sessions"`), and the Hub sends the sub-stream instead of the main stream for sessions through TURN. The limit is "soft": running sessions do not change midway.

VNVR Cloud licences: set `LICENCE_PUBLIC_KEY` (the public key). The Hub sends its licence when it connects; the Relay checks signature, hub id and expiry **locally** (it calls nothing), then applies the limits in the licence. Create keys and licences with the development tool:

```bash
go run ./cmd/vnvr-licence keygen -out ~/secure/licence.key     # prints LICENCE_PUBLIC_KEY=...
go run ./cmd/vnvr-licence issue -key ~/secure/licence.key -hub <hub_id> -days 31 -turn-gb 100 -turn-sessions 8
go run ./cmd/vnvr-licence verify -pub <public key> -hub <hub_id> <licence>
```

**Never** put the private key on the Relay server or in the source repository.

### Usage of one account (account page on vnvr.app)

With `USAGE_API_TOKEN` set (32 characters or more) the Relay serves `GET /v1/usage?account=<acct>` with
`Authorization: Bearer <token>`, returning `{metered, bytes, cap, periodStart, resetAt}` for the current month:
the total of every Hub whose licence carries that `acct`. `cap` is `LIMIT_TURN_BYTES_PER_GW_PER_MONTH`. When empty
the path does not exist (404). Self-hosting does not need it.

### TURN only for licensed Hubs (public Relay)

When a Relay is open to strangers, anyone who generates an Ed25519 key is a "Hub". `TURN_REQUIRE_LICENCE=1` stops that ([relay-licence.md](../docs/reference/relay-licence.md#limits)):
- A Hub without a valid licence gets **STUN** only (direct connections still work, nothing goes through the server).
- `FREE_LICENCE_PUBLIC_KEY`: the key of free licences (issued by the account service of the operator). A licence signed with this key is **always** the Free plan, whatever it says; limits do not exceed `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` and `LIMIT_TURN_SESSIONS_PER_GW` (when non-zero). If a licence has `acct` (a signed-in account), all Hubs of that account share the monthly byte limit.
- For the Free plan the limit becomes **hard**: when the month's bytes are used up or the TURN session count is reached, no TURN is issued, and `limit` is still sent. Paid plans (`LICENCE_PUBLIC_KEY`) stay soft as above.
- Cloudflare TURN follows the same rule.

Off (the default), the Relay behaves as before; self-hosting needs no setting.

### coturn security

`turnserver.conf` (used by both installs):
- `use-auth-secret`: only credentials issued by the Relay are accepted.
- Session and time limits: `user-quota`, `max-allocate-lifetime` 30 minutes.
- **All private ranges and 127.0.0.1 are blocked** (`denied-peer-ip`) so TURN cannot become a way into the server's network.
- `no-tcp-relay`: UDP relay only (WebRTC needs only UDP); TCP allocation requests are refused (error 442).
- coturn 4.19 accepts only TLS 1.2/1.3 and has the admin CLI off by default; no verbose logging.

### Stopping TURN from reaching other services on the machine

coturn **exempts its own IP from blocking**, so that two peers that both need TURN can still connect to each other. The consequence (tested): a TURN client can send UDP packets to **other services listening on the machine's public IP** (DNS, WireGuard, HTTP/3...), and the packets appear to come from the server itself; `denied-peer-ip` cannot block this.

The fix: coturn starts as root to read the certificate, then switches to its own user `vnvr-turn` (uid 10666, `deploy/coturn/Dockerfile`, `--proc-user`). `scripts/turn-firewall.sh` adds the iptables chain `VNVR-TURN`: UDP packets **from uid 10666** to any address of the machine are dropped, except the relay port range 49152–49999 (TURN-to-TURN on the same machine still works). Other programs are not affected.

```bash
sudo sh scripts/turn-firewall.sh add       # safe to run repeatedly; status / remove
# restore it after a reboot:
sudo install -m 755 scripts/turn-firewall.sh /usr/local/sbin/vnvr-turn-firewall
sudo cp deploy/vnvr-turn-firewall.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now vnvr-turn-firewall
```

It applies to both installs. A dedicated server with no other UDP service can skip it, but turning it on is recommended.

The bandwidth ceiling is set in the compose file: at most `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS` bytes per second for all allocations together, but each viewer has only one allocation carrying video. How it is computed and changed: [Tuning a running server](#tuning-a-running-server).

## Relay over Cloudflare Tunnel (no public IP)

For people running their own or a fork: the Relay runs on a machine at home or in the office and reaches the internet through a Cloudflare Tunnel, with no open port. You need a domain added to Cloudflare (a free account is enough).

1. Cloudflare Zero Trust → Networks → Tunnels → create a tunnel of type Cloudflared, copy the token.
2. In the tunnel, add a public hostname (for example `relay.example.com`) pointing to `http://relay:8080`.
3. `cp .env.tunnel.example .env.tunnel`, fill in `TUNNEL_TOKEN`.
4. `docker compose -f docker-compose.tunnel.yml --env-file .env.tunnel up -d --build`
5. Check that `https://relay.example.com/healthz` returns `ok`, then in the app choose Hub → Relay → Self-hosted and enter `wss://relay.example.com`.

The tunnel carries signaling (WebSocket) only, not TURN's UDP. Devices connect directly with the help of STUN; where they cannot, add your own Cloudflare TURN key (`CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET`), and Cloudflare bills your account. This Relay is open to anyone who knows the address; for private use, do not publish the domain.

`relay.vnvr.app` is for VNVR Cloud users only and cannot be entered as a self-hosted relay.

## Installing on a server that runs other services

Use this when the VPS already runs a web server (nginx), Redis, databases... that **must not be touched**. Files: `docker-compose.shared.yml`, `.env.shared.example`, `deploy/nginx-relay.conf`, `scripts/check-host.sh`.

How it differs from the dedicated-server install:

| | Dedicated server (`docker-compose.yml`) | Shared (`docker-compose.shared.yml`) |
|---|---|---|
| Ports 80/443 | Taken by Caddy | **Untouched**; your nginx forwards `RELAY_DOMAIN` to `127.0.0.1:8090` |
| Certificates | Requested by Caddy | Your certbot; coturn sees only the `TURN_DOMAIN` folder, read-only |
| Statistics Redis | `127.0.0.1:6379` | `127.0.0.1:6390` (`STATS_PORT`), does not touch a running Redis; admin commands disabled |
| coturn listens on | All IPs | `TURN_LISTEN_IP` only (not 127.0.0.1, not Docker networks) |
| coturn runs as | uid 10666, no capabilities | uid 10666, no capabilities |
| TURN bandwidth ceiling | ~none | ~100 Mbps (change in `.env.shared`) |
| CPU/RAM ceiling | None | coturn 1 core/512 MB, Relay 0.5/256 MB, Redis 0.25/128 MB |
| Under overload | | Yields CPU (`cpu_shares`), and is killed by the OS first before RAM runs out (`oom_score_adj`) |
| Containers | | Own project name `vnvr-relay`, all capabilities dropped, `no-new-privileges`, read-only filesystem (Relay, Redis), logs at most 30 MB per container |

Before installing: back up the server configuration and certificates.

**Install Docker without restarting running services.** Ubuntu 24.04 restarts services that use old libraries after every `apt` run (needrestart). Preview the package list, then turn that off for this install:

```bash
apt-get install -s docker.io docker-compose-v2 docker-buildx | grep -E '^(Inst|Remv)|upgraded'
# continue only when it says "0 upgraded" and has no Remv line
sudo NEEDRESTART_SUSPEND=1 apt-get install -y docker.io docker-compose-v2 docker-buildx
systemctl is-active nginx                    # and your other services: must still be active
```

**Copy the install files from your development computer.** Servers often lack `rsync`; `tar` over SSH always works (`--no-xattrs` is for macOS only). Do not copy real `.env*` files:

```bash
COPYFILE_DISABLE=1 tar --no-xattrs --exclude .env --exclude .env.shared -C relay -czf - . \
  | ssh USER@SERVER 'mkdir -p ~/vnvr-relay && tar -xzf - -C ~/vnvr-relay && ls -A ~/vnvr-relay'
```

Steps:

1. **Domains:** point `relay.example.com` and `turn.example.com` (A records) to the server's IP. On Cloudflare choose **DNS only**: the proxy does not carry TURN and hides users' IPs. Do not create AAAA records.

   If `check-host.sh` says a name is not pointing here although the record is correct, the server still remembers the "not found" answer from before the record existed. Run `sudo resolvectl flush-caches` and try again; if still wrong, wait 30 minutes (the DNS zone's cache time).
2. **Certificates and nginx:** request **two separate certificates** (coturn looks for `live/<TURN_DOMAIN>/`), then add the sample nginx file. It only adds new server blocks and does not edit running sites; keep the name `vnvr-relay.conf` (the uninstall script looks for it).

   ```bash
   sudo certbot certonly --nginx -d relay.example.com
   sudo certbot certonly --nginx -d turn.example.com
   # change the domain names in deploy/nginx-relay.conf, then (Debian/Ubuntu):
   sudo cp deploy/nginx-relay.conf /etc/nginx/sites-available/vnvr-relay.conf
   sudo ln -s ../sites-available/vnvr-relay.conf /etc/nginx/sites-enabled/
   # other distributions: sudo cp deploy/nginx-relay.conf /etc/nginx/conf.d/vnvr-relay.conf
   sudo nginx -t && sudo systemctl reload nginx
   ```

3. **Configure and check before installing** (the script only reads, it changes nothing):

   ```bash
   cd relay
   cp .env.shared.example .env.shared        # .env.shared is in .gitignore
   openssl rand -hex 32                      # paste into TURN_SECRET
   sudo sh scripts/check-host.sh .env.shared
   ```

   The script reports ports taken by other services, IPs, domains, certificates, uid 10666 and the bandwidth ceiling. Fix every **LỖI** (error; the script prints Vietnamese) before installing.
4. **Firewall:** open only `3478/udp`, `3478/tcp`, `5349/tcp`, `49152-49999/udp` in addition. Do **not** open `8090` or `6390`. Turn on the rule that stops TURN from reaching other services (see [Stopping TURN from reaching other services on the machine](#stopping-turn-from-reaching-other-services-on-the-machine)):

   ```bash
   sudo install -m 755 scripts/turn-firewall.sh /usr/local/sbin/vnvr-turn-firewall
   sudo cp deploy/vnvr-turn-firewall.service /etc/systemd/system/
   sudo systemctl daemon-reload && sudo systemctl enable --now vnvr-turn-firewall
   ```

5. **Run:**

   ```bash
   docker compose -f docker-compose.shared.yml --env-file .env.shared up -d --build
   ```

6. **Certificate renewal:** coturn reads the certificate at start-up, so restart coturn when the `TURN_DOMAIN` certificate is renewed (running TURN sessions drop and the app reconnects). certbot runs this hook for **every** certificate on the machine, so it must filter by name, otherwise renewing another site also cuts off viewers:

   ```bash
   sudo mkdir -p /etc/letsencrypt/renewal-hooks/deploy
   sudo tee /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh >/dev/null <<'HOOK'
   #!/bin/sh
   case "$RENEWED_LINEAGE" in
   */turn.example.com) docker restart vnvr-relay-coturn-1 ;;
   esac
   HOOK
   sudo chmod +x /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh
   ```

7. **Check after installing, on the server** (read-only):

   ```bash
   sudo sh scripts/verify-install.sh .env.shared
   ```

   It checks that the containers run, coturn runs as uid 10666 with no capabilities, ports listen in the right places (Relay and Redis on 127.0.0.1 only, coturn CLI closed), `/healthz` answers directly and through nginx, the Relay receives coturn's statistics, and the `VNVR-TURN` firewall is on and comes back after a reboot.
8. **Check the ports from outside**, on **another computer in another network** (laptop on 4G), with Go or a prebuilt file:

   ```bash
   cd relay
   go run ./cmd/vnvr-turncheck -turn turn.example.com -relay relay.example.com -secret <TURN_SECRET>
   # or: go build -o vnvr-turncheck ./cmd/vnvr-turncheck  and copy it over
   ```

   It uses a real TURN client to check:
   - STUN/TURN on `3478/udp`, TURN on `3478/tcp` and `5349/tcp` (TLS, valid certificate, days left are printed).
   - **The range `49152-49999/udp` is really open from the internet**: it sends a packet from outside to the relay address and waits for coturn to forward it.
   - Relaying to private IPs is refused (403), and so are TCP allocations (442).
   - `https://RELAY_DOMAIN/healthz`.
   - **`8090`, `6390`, `5766` are closed from outside.**

   It exits with code 1 if anything fails. The TURN username uses the hub id `turncheckzzzzzz2`, so the few KB of a check show up under that id.

Update: `git pull && docker compose -f docker-compose.shared.yml --env-file .env.shared up -d --build`.

### Uninstalling completely

```bash
sudo sh scripts/uninstall.sh --dry-run     # shows what would be removed, removes nothing
sudo sh scripts/uninstall.sh               # asks first, then removes (dedicated server: add --dedicated)
```

It removes only what the VNVR install created:
- The project's containers, networks, volumes (including TURN traffic statistics) and locally built images.
- The `vnvr-turn-firewall` unit, the iptables chain `VNVR-TURN`, `/usr/local/sbin/vnvr-turn-firewall`.
- The renewal hook `vnvr-coturn.sh`.
- The nginx file `vnvr-relay.conf`: removed, then `nginx -t`; if nginx reports an error (for example another file includes it) the **file is put back** and nginx is unchanged.
- ufw rules opened for TURN (if ufw is used).

Options: `--delete-certs` (delete the certificates of both domains, kept by default), `--purge-images` (delete the downloaded coturn/redis/caddy images, **skipping images other containers use**), `--yes` (do not ask). Safe to run repeatedly. The source and `.env.shared` are kept.

### Tuning a running server

Edit `.env.shared`, then run in the install folder:

```bash
sudo sh scripts/check-host.sh .env.shared        # with the Relay running, "port in use" lines are normal
sudo docker compose -f docker-compose.shared.yml --env-file .env.shared up -d
sudo sh scripts/verify-install.sh .env.shared
```

Only containers whose settings changed are recreated. Changing a TURN setting cuts off people watching through TURN, and they reconnect. After editing `turnserver.conf` add `--force-recreate coturn`, because compose does not notice that the file's contents changed.

**Viewers and bandwidth.** A viewer can hold up to about 6 allocations (one at each end when UDP works). Those six are UDP, TCP and TLS at both ends (a phone with both Wi-Fi and 4G holds more, up to `user-quota` = 12), but only one carries video. coturn reserves `TURN_MAX_BPS` for **every** allocation, so `TURN_BPS_CAPACITY` must equal `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS`.

| Bandwidth for TURN | `TURN_TOTAL_QUOTA` | `TURN_MAX_BPS` | `TURN_BPS_CAPACITY` | Simultaneous viewers through TURN |
|---|---|---|---|---|
| ~50 Mbps | `60` | `625000` | `37500000` | ~10 |
| ~100 Mbps (default) | `120` | `625000` | `75000000` | ~20 |
| ~200 Mbps | `240` | `625000` | `150000000` | ~40 |
| ~300 Mbps | `360` | `625000` | `225000000` | ~60 |

One machine tops out at 848 allocations (port range 49152–49999), about 140 viewers. From ~200 Mbps up, set `TURN_CPUS=2.0`.

The "bandwidth" figure is an estimate for everyone watching main streams at once, not a hard ceiling. **Do not set `TURN_TOTAL_QUOTA` below 60**: a device moving from Wi-Fi to 4G cannot give its old allocations back, and they stay for up to 10 minutes. At 20, about five connections fill it. When it is full, people on 4G cannot connect; the website and other services are not affected.

**Other settings often changed:** `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` (for example `5GB`) before letting outsiders use it; `TURN_CPUS`, `TURN_MEM` when coturn hits its ceiling (`docker stats`). Changing `TURN_SECRET`: every open TURN session has to reconnect; Hubs need no new pairing.

### When users on 4G cannot watch

1. From another network: `vnvr-turncheck` (step 8). If everything passes, ports and certificates are not the cause.
2. On the server, look for quota errors (486) and check allocations:

   ```bash
   sudo docker logs --since 1h vnvr-relay-coturn-1 2>&1 | grep -c 'error 486'
   sudo docker stats --no-stream
   ```

   If not 0, raise `TURN_TOTAL_QUOTA` and `TURN_BPS_CAPACITY`.
3. On the Hub computer, read `logs/core.log`, lines with `component=hub-peer`:
   - `remote session connected ... path=relay`: connected, through TURN.
   - `did not connect in time`: both sides met through the Relay but had no path for video.
   - `replaced by a newer one of the same device`: the phone changed networks, normal.
   - No lines at all: the Hub is not reaching the Relay, see `relay connection ended`.

## Cloudflare TURN

Optional. When on, the video of sessions that cannot connect directly goes through Cloudflare instead of this server; the server only does signaling. coturn keeps running as the fallback.

- Billing is by Cloudflare: see its [TURN FAQ](https://developers.cloudflare.com/realtime/turn/faq/).
- **Privacy:** video stays end-to-end encrypted (DTLS). Cloudflare sees both ends' IPs, times, volume and `hub_id` (a label used for counting).
- **Falls back to coturn by itself** when Cloudflare errors or does not answer within 3 seconds (retried after 30 seconds), and when `CF_TURN_BYTES_PER_MONTH` is reached. Only new sessions change path; running ones are not cut.
- **The monthly ceiling is soft:** figures are read every 5 minutes, and open sessions continue through Cloudflare. So set it below 1,000 GB. It is counted per UTC month; Cloudflare's billing period may differ, so also set a cost alert in the Cloudflare dashboard.
- **TURN credentials last 48 hours** (the maximum). Cloudflare cuts the session at expiry, so a screen left open reconnects every two days.

**Turning it on:**

1. In [Cloudflare › Realtime › TURN Server](https://dash.cloudflare.com/?to=/:account/realtime/turn), create a TURN key. The secret is shown once.
2. Create an API token with only **Account › Account Analytics › Read**, limited to that account.
3. Fill `CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET`, `CF_ACCOUNT_ID`, `CF_ANALYTICS_TOKEN` into `.env.shared` (or `.env`) on the server. Do not send these two secrets over chat or put them in the repository.
4. Test before turning on. This does not touch the running Relay and prints no secret:

   ```bash
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared build relay
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared run --rm --no-deps relay check-cloudflare
   ```
5. If everything passes, turn it on (only the Relay restarts; Hubs reconnect within seconds):

   ```bash
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared up -d relay
   sudo docker logs vnvr-relay-relay-1 2>&1 | grep -i cloudflare
   ```

**Turning it off:** clear `CF_TURN_KEY_ID` and `CF_TURN_KEY_SECRET`, run `up -d relay` again. If a secret leaks: create a new key, replace both ID and secret, then delete the old key in the Cloudflare dashboard.

`vnvr-turncheck` checks coturn only; for Cloudflare use `check-cloudflare`.

## Configuration (environment variables)

| Variable | Default | |
|---|---|---|
| `LISTEN_ADDR` | `127.0.0.1:8090` | HTTP address (Caddy does TLS for WSS) |
| `TURN_SECRET` | — | Secret shared with coturn (`static-auth-secret`) |
| `TURN_URLS` | — | List of `stun:`/`turn:`/`turns:`, comma-separated |
| `TURN_TTL_SECONDS` | `600` | Lifetime of TURN credentials |
| `LIMIT_SIGNAL_PER_IP_PER_MIN` | `30` | Signaling packets per IP per minute (0 = no limit). IPv6 is counted per /64 |
| `LIMIT_SIGNAL_PER_GW_PER_MIN` | `120` | Signaling packets **sent by Clients** to each Hub per minute. Addresses the Hub has accepted before have their own budget of the same size, which strangers cannot drain; one IP gets only 1/8 (at least 5) of a Hub. What the Hub sends itself: at most 4 times this |
| `LIMIT_TURN_SESSIONS_PER_GW` | `4` | Simultaneous original-quality TURN sessions per Hub; extra sessions still get TURN, at standard quality (Free plan with `TURN_REQUIRE_LICENCE`: extra sessions get no TURN). The Relay only counts sessions whose Client still holds its signaling connection |
| `LIMIT_CONN_PER_IP_PER_MIN` | `60` | New WebSocket connections per IP per minute |
| `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` | `0` | TURN bytes per Hub per UTC month (`5GB`, `500MB` also work); over it TURN is still issued and the Hub sends standard quality. 0 = no limit. Needs a counting source (`TURN_STATS_REDIS` or `DEV_TURN`) |
| `CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET` | — | Cloudflare TURN key. If set, sessions use Cloudflare TURN and `TURN_URLS` is the fallback |
| `CF_ACCOUNT_ID`, `CF_ANALYTICS_TOKEN` | — | Read traffic per Hub. Without them per-Hub limits have no effect with Cloudflare |
| `CF_TURN_BYTES_PER_MONTH` | `0` | Total Cloudflare bytes per month; at that point new sessions use `TURN_URLS`. 0 = no ceiling (sample `.env`: `950GB`) |
| `CF_TURN_TTL_SECONDS` | `172800` | Lifetime of Cloudflare TURN credentials (at most 48 hours) |
| `USAGE_FILE` | — (memory only) | JSON file storing monthly traffic (Docker: `/data/usage.json`) |
| `TURN_STATS_REDIS` | — | `host:port` of the Redis receiving coturn's `redis-statsdb` |
| `TURN_STATS_REDIS_PASSWORD` | — | That Redis's password |
| `LICENCE_PUBLIC_KEY` | — | Ed25519 public key (base64url) for checking licences; several keys comma-separated. Empty = licences are ignored |
| `FREE_LICENCE_PUBLIC_KEY` | — | Public keys of Free-plan licences, comma-separated |
| `TURN_REQUIRE_LICENCE` | — | `1`: only Hubs with a valid licence get TURN; Free-plan limits become hard |
| `SIGNAL_REQUIRE_LICENCE` | — | `1`: a Hub without a valid licence (or with a revoked one) cannot connect to the Relay at all, signaling included. Old app versions that cannot register lose remote viewing through the Relay, so turn it on only once users have updated |
| `LICENCE_REVOKED` | — | Licence ids (`id`) revoked before expiry, comma-separated |
| `USAGE_API_TOKEN` | — | 32 characters or more: serves `GET /v1/usage` (see [Usage of one account](#usage-of-one-account-account-page-on-vnvrapp)) |
| `TRUST_PROXY` | — | `1`: take the real IP from `X-Forwarded-For` (behind Caddy) |
| `DEV_TURN` | — | Development only: also run a TURN server (Pion) on this address |
| `DEV_TURN_IP` | first private IP | Relay address of the development TURN |

Variables for the compose files only (coturn and containers), not read by the Relay program:

| Variable | Dedicated | Shared | |
|---|---|---|---|
| `TURN_TOTAL_QUOTA` | `2000` | `120` | Maximum TURN allocations on the whole server (≈ 6 per viewer) |
| `TURN_MAX_BPS` | `625000` | `625000` | Maximum bytes per second per allocation (≈ 5 Mbps) |
| `TURN_BPS_CAPACITY` | `0` (no ceiling) | `75000000` | Total bytes per second coturn may reserve; equals `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS` |
| `TURN_LISTEN_IP` | — | required | IP on the network card coturn listens and relays on |
| `RELAY_PORT`, `STATS_PORT` | — | `8090`, `6390` | Ports on 127.0.0.1 for the Relay and the statistics Redis |
| `CERT_ROOT` | — | `/etc/letsencrypt` | certbot folder |
| `TURN_CPUS`/`TURN_MEM`, `RELAY_CPUS`/`RELAY_MEM`, `STATS_CPUS`/`STATS_MEM` | — | `1.0`/`512m`, `0.5`/`256m`, `0.25`/`128m` | CPU and RAM ceiling of each container |

## Running on a development computer (no Docker)

```bash
cd relay
TURN_SECRET=dev DEV_TURN=0.0.0.0:3478 go run ./cmd/vnvr-relay
```

To try limits: add `LIMIT_TURN_BYTES_PER_GW_PER_MONTH=2MB USAGE_FILE=/tmp/usage.json`; the development TURN counts bytes like coturn.

On the Hub choose Relay **Self-hosted** `ws://127.0.0.1:8090` (`ws://` is accepted only for `localhost`/`127.0.0.1`). The development TURN does not block private IPs; **do not use it on a real server**.

## Tests

```bash
go test -race ./...
```

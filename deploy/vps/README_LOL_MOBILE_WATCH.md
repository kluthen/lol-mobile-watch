# lol-mobile-watch on this VPS — up / down / update runbook

> **Retired**: the stack was removed from the VPS. Current target: [`k8s/README.md`](../../k8s/README.md).

Public URL: **https://lol.upsilon-hub.com** (DNS A → `51.210.178.153`, Route 53, owner's account).
Mobile web app (static, served by the shared Caddy), relay API (`lmw-api`, Go) that calls the
Riot Games API with the key kept server-side, and MediaMTX (`lmw-mediamtx`) that receives the
agents' streams (WHIP) and serves them to phones (WHEP).
Repository: `kluthen/lol-mobile-watch` (private); this file is `deploy/vps/README_LOL_MOBILE_WATCH.md`.
MediaMTX in detail (publish/read rules, OBS settings, troubleshooting): `docs/mediamtx.md` in the repo.

The VPS has **one shared Caddy** (`~/caddy`, container `caddy`). Its rules and the registration
procedure: **`~/README_SHARED_CADDY.md`** (read it first; this file only adds what is specific to
lol-mobile-watch).

## Hard rules (shared VPS)

1. **filetstudio must stay served at all times.** Never touch `~/crochethub` or its containers.
   Never `docker system prune` / `docker network prune` / `docker volume prune`.
2. **Never stop, restart or recreate the shared Caddy.** A config change is a graceful
   `caddy reload` after `caddy validate` (the deploy script does exactly that, with rollback).
3. In `~/caddy`, this app owns **only** `conf/sites/lol-mobile-watch.caddy`, `www/lol-mobile-watch/`
   (+ `.prev` / `.new` during a deploy) and its entry `caddy_lol-mobile-watch` in the `networks:` of
   `compose.yaml`. Never edit `conf/Caddyfile` or another app's files.
4. This app is its own compose project (`name: lol-mobile-watch`, this directory). Run compose only
   from `~/lol-mobile-watch`: it can only affect `lmw-api` and `lmw-mediamtx`.
5. Ports: **8091** (API) internal only; **8889** (MediaMTX signalling) internal for Caddy and published
   **only on the Tailscale address** `100.126.172.117:8889` (agents' WHIP); **8189 UDP+TCP** published
   on the host for WebRTC media. Never 8080 or 3000 (the host firewall drops them). Docker-published
   ports bypass ufw; do not edit the host firewall.
6. **Secrets live only in `.env`** (mode 600, this directory): `RIOT_API` and
   `MTX_AUTHINTERNALUSERS_0_PASS` (agents' publish password). Not in the images, `compose.yaml`,
   `mediamtx.yml`, the site file, or git.

## How it is wired

```
browser ──https──> caddy :443  lol.upsilon-hub.com (Let's Encrypt)
                     ├─ /api/*  ─ caddy_lol-mobile-watch ─> lmw-api:8091 ──> Riot API
                     ├─ /mtx/*  ─ caddy_lol-mobile-watch ─> lmw-mediamtx:8889  (WHIP/WHEP signalling,
                     │                                       prefix stripped; Location rewritten back)
                     └─ else   ─ /srv/www/lol-mobile-watch (static Vue app, SPA fallback)
agent OBS ──http (tailnet)──> 100.126.172.117:8889 ──> lmw-mediamtx   (WHIP publish, only way in)
phone / OBS <── WebRTC media ──> 51.210.178.153:8189 UDP (TCP fallback) ── lmw-mediamtx
```

| Item | Value |
|---|---|
| Directory | `~/lol-mobile-watch`: `compose.yaml`, `mediamtx.yml`, `.env`, `site/lol-mobile-watch.caddy` (copy of the live site file), `DEPLOYED_COMMIT(.prev)`, this README |
| `lmw-api` | image `lmw-api:vps` (built from the repo, distroless, non-root), read-only rootfs, caps dropped, 128 MB, no host port |
| `lmw-mediamtx` | image `bluenviron/mediamtx:1.21.3`, WebRTC only, read-only rootfs, caps dropped, 256 MB; advertises `51.210.178.153` as its only ICE host |
| Network | `caddy_lol-mobile-watch` (external; only `caddy`, `lmw-api`, `lmw-mediamtx`) |
| Static files | `~/caddy/www/lol-mobile-watch/` (previous version in `lol-mobile-watch.prev/`), incl. `config.json` (`mediamtx_url`: `https://lol.upsilon-hub.com/mtx`) |
| Site file | `~/caddy/conf/sites/lol-mobile-watch.caddy` |

## Access (as of 2026-11-03: deliberately minimal, to harden later)

- Web app and API: **public, no auth, no rate limit**. The Riot key is a development key
  (100 requests / 2 min, expires every 24 h): anyone can exhaust it.
- MediaMTX **publish**: tailnet only **and** token. Agents publish to
  `http://100.126.172.117:8889/<path>/whip` with Bearer token `agent:<password>`
  (`MTX_AUTHINTERNALUSERS_0_PASS` in `.env`; `mediamtx_bearer` in the agent config). MediaMTX trusts
  no proxy header and allows the `agent` user only from `MTX_AUTHINTERNALUSERS_0_IPS` = the gateway
  of `caddy_lol-mobile-watch` (`10.0.6.1/32`, set by `deploy.sh`), which is how clients of the
  tailnet-bound port appear; Caddy itself is `10.0.6.2`. Measured 2026-11-03:

  | Publish attempt | Result |
  |---|---|
  | `https://lol.upsilon-hub.com/mtx/…/whip`, no token / right token | 401 / 401 |
  | `http://100.126.172.117:8889/…/whip`, no token / right token | 401 / accepted |
  | `51.210.178.153:8889` | closed |

  If the network is ever recreated with another subnet, `deploy.sh` picks the new gateway up.
- MediaMTX **read**: open to anyone who knows a path.

Finding kept for later (tailnet-only attempt, same day): behind Docker port publishing, Caddy sees
tailnet clients and public-IPv6 clients as `10.0.3.1` (gateway of `caddy_filetstudio`); only public
IPv4 clients keep their address. `remote_ip` cannot restrict a site to the tailnet on this host.

## Update (from the repo, on the dev machine)

```bash
deploy/vps/deploy.sh            # builds web + API, ships them, (re)starts containers, validates + reloads Caddy
```

It builds `web/dist` (+ `config.json`), builds `lmw-api:vps` locally and loads it here
(`docker save | ssh docker load`), swaps the static directory atomically, generates the MediaMTX
publish password in `.env` if missing, runs `docker compose up -d` here, then backup → write →
validate → reload of the site file (old file put back if validation fails), and checks
filetstudio / infinite-flow still answer plus the app's own endpoints.
First install only: `deploy/vps/deploy.sh register` (network, `docker network connect`,
`~/caddy/compose.yaml` entry with a backup, `RIOT_API` sent over stdin).

## Day-to-day (on this VPS)

```bash
cd ~/lol-mobile-watch
docker compose ps
docker compose logs --tail 50 api            # or: mediamtx
docker compose restart api                   # only lmw-api (or mediamtx)
cat DEPLOYED_COMMIT
grep ^MTX_AUTHINTERNALUSERS_0_PASS .env      # agents' publish password
```

Change the Riot key (development keys expire every 24 h) or the publish password: edit `.env`,
then `docker compose up -d` (recreates only what changed).

## Rollback

```bash
W=~/caddy/www; mv $W/lol-mobile-watch $W/lol-mobile-watch.bad && mv $W/lol-mobile-watch.prev $W/lol-mobile-watch
```
The API image is rebuilt on each deploy: to roll it back, redeploy the previous commit.

## Down / removal

```bash
cd ~/lol-mobile-watch && docker compose down          # stops lmw-api and lmw-mediamtx only
# full removal (README_SHARED_CADDY.md §3): delete the site file (validate, reload),
# docker network disconnect caddy_lol-mobile-watch caddy, remove the entry from
# ~/caddy/compose.yaml, docker network rm caddy_lol-mobile-watch, rm -r ~/caddy/www/lol-mobile-watch*
```

## Checks

```bash
curl -sI https://lol.upsilon-hub.com | head -1                                            # HTTP/2 200
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/sdp' \
  --data 'v=0' https://lol.upsilon-hub.com/mtx/check/whip                                   # 401 (no token)
docker exec caddy nc -zv -w3 lmw-api 8091; docker exec caddy nc -zv -w3 lmw-mediamtx 8889  # open
```

End-to-end media check from any machine (repo `tools/webrtccheck`, publishes a dummy H264 stream
over WHIP then reads it over WHEP; expect "OK" and ~30 packets/s):

```bash
MTX_BEARER=agent:<password> go run ./tools/webrtccheck \
  -pub http://100.126.172.117:8889 -base https://lol.upsilon-hub.com/mtx   # publish via tailnet, read public
```
Runs 2026-11-03 from armenelos: ICE connected both ways, ~30 packets/s, DELETE 200.

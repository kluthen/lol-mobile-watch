# lol-mobile-watch on this VPS — up / down / update runbook

Mobile web app (static, served by the shared Caddy) + relay API (`lmw-api`, Go) that calls the
Riot Games API with the key kept server-side. Meant for **tailnet users only** for now: it answers on
`http://vps-5718ad52.tail7b2df4.ts.net` (MagicDNS name, resolves only on the tailnet). See "Access"
for what is and is not enforced.
Repository: `kluthen/lol-mobile-watch` (private); this file is `deploy/vps/README_LOL_MOBILE_WATCH.md`.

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
   from `~/lol-mobile-watch`: it can only affect `lmw-api`.
5. Port **8091** (never 8080 or 3000: the host firewall drops them, container-to-container included).
6. **One secret: `.env`** (`RIOT_API=…`, mode 600) in this directory, nowhere else: not in the image,
   not in `compose.yaml`, not in the site file, not in git.

## How it is wired

```
phone (tailnet) -> caddy :80, Host vps-5718ad52.tail7b2df4.ts.net
                     |-- public IPv4 client ---------------------> 403
                     |-- /api/* -- network caddy_lol-mobile-watch --> lmw-api:8091 --> Riot API
                     '-- else ---- /srv/www/lol-mobile-watch (static Vue app, SPA fallback)
phone --WebRTC (WHEP)--> MediaMTX on armenelos http://100.78.85.1:8889 (not on this VPS)
```

| Item | Value |
|---|---|
| Directory | `~/lol-mobile-watch`: `compose.yaml`, `.env`, `site/lol-mobile-watch.caddy` (copy of the live site file), `DEPLOYED_COMMIT(.prev)`, this README |
| Container | `lmw-api`, image `lmw-api:vps` (distroless, non-root), read-only rootfs, caps dropped, 128 MB, no host port |
| Network | `caddy_lol-mobile-watch` (external; only `caddy` and `lmw-api`) |
| Static files | `~/caddy/www/lol-mobile-watch/` (previous version in `lol-mobile-watch.prev/`), incl. `config.json` (`mediamtx_url`) |
| Site file | `~/caddy/conf/sites/lol-mobile-watch.caddy` |

## Access (what is enforced, as of 2026-11-03)

Caddy runs behind Docker's port publishing. Measured with a temporary header echoing
`{remote_host}`:

| Client | Address seen by Caddy |
|---|---|
| tailnet (phone, laptop), IPv4 or IPv6 | `10.0.3.1` (gateway of `caddy_filetstudio`) |
| internet, IPv4 | the real public address |
| internet, IPv6 (`2001:41d0:305:2100::a842`) | `10.0.3.1` too |

So the site file rejects **public IPv4** (`not remote_ip private_ranges 100.64.0.0/10` → 403), but
cannot tell a tailnet client from an internet IPv6 client that sends the right `Host` header. The
name is not in public DNS and no certificate is issued for it, so it is obscure, not protected.
Real tailnet-only options (host-level, need the owner): `tailscale serve` on a port other than 443
(443 on the Tailscale IP is FiletStudio's deploy channel), or app-level auth. The deploy script
checks the public-IPv4 case (expects 403) after every deploy.

## Update (from the repo, on the dev machine)

```bash
deploy/vps/deploy.sh            # builds web + API, ships them, restarts lmw-api, validates + reloads Caddy
```

It builds `web/dist` (+ `config.json`), builds `lmw-api:vps` locally and loads it here
(`docker save | ssh docker load`), swaps the static directory atomically, runs
`docker compose up -d` here, then backup → write → validate → reload of the site file (old file put
back if validation fails), and checks filetstudio / infinite-flow still answer.
First install only: `deploy/vps/deploy.sh register` (network, `docker network connect`,
`~/caddy/compose.yaml` entry with a backup, `.env` sent over stdin).

## Day-to-day (on this VPS)

```bash
cd ~/lol-mobile-watch
docker compose ps
docker compose logs --tail 50 api
docker compose restart api                    # only lmw-api
cat DEPLOYED_COMMIT
```

Change the Riot key (development keys expire every 24 h): edit `.env`, then
`docker compose up -d` (recreates `lmw-api` only).

## Rollback

```bash
W=~/caddy/www; mv $W/lol-mobile-watch $W/lol-mobile-watch.bad && mv $W/lol-mobile-watch.prev $W/lol-mobile-watch
```
The API image is rebuilt on each deploy: to roll it back, redeploy the previous commit.

## Down / removal

```bash
cd ~/lol-mobile-watch && docker compose down          # stops lmw-api only
# full removal (README_SHARED_CADDY.md §3): delete the site file (validate, reload),
# docker network disconnect caddy_lol-mobile-watch caddy, remove the entry from
# ~/caddy/compose.yaml, docker network rm caddy_lol-mobile-watch, rm -r ~/caddy/www/lol-mobile-watch*
```

## Checks

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://vps-5718ad52.tail7b2df4.ts.net/          # 200 from the tailnet
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: vps-5718ad52.tail7b2df4.ts.net' http://51.210.178.153/   # 403 from public IPv4
docker exec caddy nc -zv -w3 lmw-api 8091                                                 # open
```

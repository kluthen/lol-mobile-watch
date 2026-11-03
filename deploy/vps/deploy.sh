#!/usr/bin/env bash
# Deploy lol-mobile-watch (web + relay API) to the VPS shared Caddy. Run from the repo root:
#   deploy/vps/deploy.sh            # build, ship, (re)start lmw-api, update the site file
#   deploy/vps/deploy.sh register   # once: network, Caddy hook-up, ~/lol-mobile-watch, .env
# Rules followed: ~/README_SHARED_CADDY.md on the VPS (own files only, validate then graceful
# reload, never restart caddy, never prune).
set -euo pipefail

HOST=${VPS_HOST:-vps}
APP=lol-mobile-watch
NET=caddy_$APP
SITE_NAME=lol.upsilon-hub.com
MEDIAMTX_URL=${MEDIAMTX_URL:-https://$SITE_NAME/mtx}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

register() {
  [ -f .env ] || { echo ".env manquant (RIOT_API)"; exit 1; }
  echo "== register: réseau $NET, branchement de caddy, ~/$APP, .env"
  ssh "$HOST" bash -s -- "$APP" "$NET" <<'REMOTE'
set -euo pipefail
APP=$1 NET=$2
docker network inspect "$NET" >/dev/null 2>&1 || docker network create "$NET"
docker inspect caddy --format '{{json .NetworkSettings.Networks}}' | grep -q "\"$NET\"" \
  || docker network connect "$NET" caddy
# Persist the network in the shared Caddy compose file (no recreate: the live connect did the job).
C=~/caddy/compose.yaml
if ! grep -q "$NET" "$C"; then
  cp "$C" "$C.bak_$(date -u +%Y%m%d_%H%M%S)"
  python3 - "$C" "$NET" <<'PY'
import sys
p, net = sys.argv[1], sys.argv[2]
s = open(p).read()
anchor = "      - caddy_infinite-flow\n"
assert anchor in s, "ancre introuvable dans compose.yaml"
s = s.replace(anchor, anchor + f"      - {net}\n", 1)
s = s.rstrip("\n") + (f"\n  # lol-mobile-watch (~/lol-mobile-watch, container lmw-api). Ajouté le "
     f"{__import__('datetime').date.today()} ; caddy branché à chaud (docker network connect).\n"
     f"  {net}:\n    external: true\n")
open(p, "w").write(s)
PY
  (cd ~/caddy && docker compose config -q) && echo "caddy compose.yaml: OK"
fi
mkdir -p ~/"$APP" ~/caddy/www/"$APP"
REMOTE
  # The key travels on stdin only (never on a command line, never in a log).
  grep '^RIOT_API=' .env | ssh "$HOST" "umask 077; cat > ~/$APP/.env && chmod 600 ~/$APP/.env"
  echo "register: fait"
}

deploy() {
  local commit; commit=$(git rev-parse --short HEAD)$(git diff --quiet HEAD -- api web deploy || echo -dirty)
  echo "== build web ($commit)"
  (cd web && npm ci --silent && npm run build --silent >/dev/null)
  printf '{"mediamtx_url": "%s"}\n' "$MEDIAMTX_URL" > web/dist/config.json

  echo "== build + envoi de l'image lmw-api:vps"
  docker build -q -t lmw-api:vps api >/dev/null
  docker save lmw-api:vps | gzip | ssh "$HOST" 'gunzip | docker load -q'

  echo "== envoi des fichiers"
  ssh "$HOST" "mkdir -p ~/$APP/site && rm -rf ~/caddy/www/$APP.new && mkdir -p ~/caddy/www/$APP.new"
  tar -C web/dist -cf - . | ssh "$HOST" "tar -xf - -C ~/caddy/www/$APP.new"
  tar -C deploy/vps -cf - compose.yaml mediamtx.yml lol-mobile-watch.caddy README_LOL_MOBILE_WATCH.md \
    | ssh "$HOST" "tar -xf - -C ~/$APP && mv ~/$APP/lol-mobile-watch.caddy ~/$APP/site/"

  echo "== mise en service"
  ssh "$HOST" bash -s -- "$APP" "$commit" "$SITE_NAME" <<'REMOTE'
set -euo pipefail
APP=$1 COMMIT=$2 SITE_NAME=$3
cd ~/"$APP"
[ -f .env ] || { echo "~/$APP/.env manquant: lancer d'abord 'deploy.sh register'"; exit 1; }
# Agents' publish password for MediaMTX: generated once, kept in .env only.
if ! grep -q '^MTX_AUTHINTERNALUSERS_0_PASS=' .env; then
  (umask 077; echo "MTX_AUTHINTERNALUSERS_0_PASS=$(head -c 24 /dev/urandom | base64 | tr -d '/+=' )" >> .env)
  echo "mot de passe de publication MediaMTX généré dans ~/$APP/.env"
fi
# Publish allowed only from the tailnet-bound port: MediaMTX sees those clients as the gateway of
# caddy_lol-mobile-watch (measured 2026-11-03), Caddy's own address is .2.
GW=$(docker network inspect caddy_lol-mobile-watch --format '{{range .IPAM.Config}}{{.Gateway}}{{end}}')
[ -n "$GW" ] || { echo "passerelle de caddy_lol-mobile-watch introuvable"; exit 1; }
grep -v '^MTX_AUTHINTERNALUSERS_0_IPS=' .env > .env.tmp || true
echo "MTX_AUTHINTERNALUSERS_0_IPS=$GW/32" >> .env.tmp; chmod 600 .env.tmp; mv .env.tmp .env
# Static files: atomic swap, previous version kept as $APP.prev
W=~/caddy/www
rm -rf "$W/$APP.prev"; [ -d "$W/$APP" ] && mv "$W/$APP" "$W/$APP.prev"; mv "$W/$APP.new" "$W/$APP"
# API
docker compose up -d --remove-orphans 2>&1 | grep -v '^\s*$' || true
# Site file: backup → write → validate → reload (rollback on failure)
S=~/caddy/conf/sites/$APP.caddy
cp "$S" "/tmp/$APP.caddy.bak" 2>/dev/null || rm -f "/tmp/$APP.caddy.bak"
cat site/"$APP".caddy > "$S"
if ! docker exec caddy caddy validate --config /etc/caddy/Caddyfile >/tmp/$APP.validate 2>&1; then
  if [ -f "/tmp/$APP.caddy.bak" ]; then cat "/tmp/$APP.caddy.bak" > "$S"; else rm -f "$S"; fi
  tail -5 /tmp/$APP.validate; echo "site file invalide: précédent remis"; exit 1
fi
docker exec caddy caddy reload --config /etc/caddy/Caddyfile 2>&1 | grep -iv 'not formatted' || true
[ -f DEPLOYED_COMMIT ] && mv DEPLOYED_COMMIT DEPLOYED_COMMIT.prev
echo "$COMMIT $(date -u +%FT%TZ)" > DEPLOYED_COMMIT
for i in $(seq 1 20); do docker exec caddy nc -z -w2 lmw-api 8091 2>/dev/null && break; sleep 0.5; done
for t in lmw-api:8091 lmw-mediamtx:8889; do docker exec caddy nc -zv -w3 ${t%:*} ${t#*:} 2>&1 | tail -1; done
for h in filetstudio.com www.filetstudio.com infinite.upsilon-hub.com; do
  printf '%-28s ' "$h"; curl -sI --max-time 10 "https://$h" | head -1 || echo "NO ANSWER"
done
REMOTE

  echo "== vérifications (https://$SITE_NAME)"
  chk() { printf '%-36s ' "$1"; shift; curl -s -o /dev/null -w '%{http_code}\n' --max-time 15 "$@" || echo "échec"; }
  chk "/ (200)" "https://$SITE_NAME/"
  chk "/config.json (200)" "https://$SITE_NAME/config.json"
  chk "/api/players invalide (400)" "https://$SITE_NAME/api/players/xx/a/b"
  chk "/mtx WHIP sans jeton (401)" -X POST -H 'Content-Type: application/sdp' --data 'v=0' "https://$SITE_NAME/mtx/check/whip"
  [ -n "${MTX_BEARER:-}" ] && chk "/mtx WHIP avec jeton (401: pas tailnet)" -X POST -H 'Content-Type: application/sdp' -H "Authorization: Bearer $MTX_BEARER" --data 'v=0' "https://$SITE_NAME/mtx/check/whip"
  [ -n "${MTX_BEARER:-}" ] && chk "tailnet WHIP avec jeton (400: auth OK)" -X POST -H 'Content-Type: application/sdp' -H "Authorization: Bearer $MTX_BEARER" --data 'v=0' "http://100.126.172.117:8889/check/whip"
  chk "/mtx WHEP flux absent (404)" -X POST -H 'Content-Type: application/sdp' --data 'v=0' "https://$SITE_NAME/mtx/check/whep"
}

case "${1:-deploy}" in
  register) register ;;
  deploy) deploy ;;
  *) echo "usage: $0 [register|deploy]"; exit 2 ;;
esac

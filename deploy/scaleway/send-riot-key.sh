#!/usr/bin/env bash
# Send the Riot API key (RIOT_API in the repo's .env) to the Scaleway VM and restart the API with
# it. The key is not in cloud-init, so changing it (the development key expires every 24 h) does
# not re-create the VM. From the repo root:
#   deploy/scaleway/send-riot-key.sh
# Run it once after `terraform apply` creates the VM, before send-images.sh, then after each key
# change. The key travels on stdin, never on a command line. It is checked against Riot first.
# HOST (default: terraform output public_ip) and SSH_KEY (default: ~/.ssh/lmw_scaleway_ed25519)
# can be overridden from the environment.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

RIOT_API=$(set -a; . ./.env; printf '%s' "${RIOT_API:-}")
[ -n "$RIOT_API" ] || { echo "RIOT_API manquant dans .env"; exit 1; }
HOST=${HOST:-$(terraform -chdir=terraform/lol-scaleway output -raw public_ip)}
SSH_KEY=${SSH_KEY:-$HOME/.ssh/lmw_scaleway_ed25519}

code=$(curl -s -o /dev/null -w '%{http_code}' -H @- https://euw1.api.riotgames.com/lol/status/v4/platform-data <<<"X-Riot-Token: $RIOT_API")
[ "$code" = 200 ] || { echo "clé Riot refusée par Riot (HTTP $code): expirée ? (developer.riotgames.com)"; exit 1; }

# Replace the RIOT_API line of /opt/lol/.env (kept mode 600), then recreate the api container if
# its image is already there (on a fresh VM, send-images.sh starts everything afterwards).
ssh -i "$SSH_KEY" -o StrictHostKeyChecking=accept-new "root@$HOST" '
  set -eu
  IFS= read -r key
  cd /opt/lol
  umask 077
  { grep -v "^RIOT_API=" .env || true; printf "RIOT_API=%s\n" "$key"; } > .env.new
  mv .env.new .env
  if docker image inspect lmw-api:live >/dev/null 2>&1; then
    docker compose up -d api
  else
    echo "clé écrite; lmw-api pas encore chargée: lancer send-images.sh"
  fi
' <<<"$RIOT_API"
echo "clé Riot envoyée à $HOST"

#!/usr/bin/env bash
# Build lmw-api and lmw-web here and send them to the Scaleway VM over SSH (no registry: our
# accounts cannot create the IAM key the VM would pull with), then start or update the stack.
# From the repo root, once `terraform apply` has created the VM:
#   deploy/scaleway/send-images.sh
# Images are tagged with the commit (git short sha) and `live`, which compose.yaml runs.
# Rollback on the VM: docker tag lmw-api:<old sha> lmw-api:live && docker compose up -d
# HOST (default: terraform output public_ip) and SSH_KEY (default: ~/.ssh/lmw_scaleway_ed25519)
# can be overridden from the environment.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

git diff --quiet HEAD -- api web || { echo "api/ ou web/ a des changements non commités: commiter d'abord (le tag est le commit)"; exit 1; }
TAG=$(git rev-parse --short HEAD)
HOST=${HOST:-$(terraform -chdir=terraform/lol-scaleway output -raw public_ip)}
SSH_KEY=${SSH_KEY:-$HOME/.ssh/lmw_scaleway_ed25519}
remote() { ssh -i "$SSH_KEY" -o StrictHostKeyChecking=accept-new "root@$HOST" "$@"; }

for app in api web; do
  docker build -q --platform linux/amd64 -t "lmw-$app:$TAG" "$app" >/dev/null
done

echo "attente de cloud-init sur $HOST…"
remote 'cloud-init status --wait >/dev/null'

echo "envoi de lmw-api:$TAG et lmw-web:$TAG…"
docker save "lmw-api:$TAG" "lmw-web:$TAG" | gzip | remote 'gunzip | docker load -q'

remote "docker tag lmw-api:$TAG lmw-api:live && docker tag lmw-web:$TAG lmw-web:live \
  && cd /opt/lol && docker compose up -d --remove-orphans && docker compose ps"

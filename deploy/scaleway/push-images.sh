#!/usr/bin/env bash
# Build lmw-api and lmw-web and push them to the group's Scaleway registry. From the repo root:
#   deploy/scaleway/push-images.sh
# Prints the tag (git short sha) to put in terraform/lol-scaleway/terraform.tfvars as image_tag;
# the VM itself is set up entirely by cloud-init at `terraform apply` (no deploy from here).
# Needs SCW_SECRET_KEY in the repo's .env (a key allowed to push to the registry).
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"
REGISTRY=${REGISTRY:-rg.fr-par.scw.cloud/lol-watch-bastien-gabien-clement}

git diff --quiet HEAD -- api web || { echo "api/ ou web/ a des changements non commités: commiter d'abord (le tag est le commit)"; exit 1; }
TAG=$(git rev-parse --short HEAD)
set -a; . ./.env; set +a
docker login "$REGISTRY" -u nologin --password-stdin <<<"${SCW_SECRET_KEY:?SCW_SECRET_KEY manquant dans .env}" >/dev/null
for app in api web; do
  docker build -q --platform linux/amd64 -t "$REGISTRY/lmw-$app:$TAG" "$app" >/dev/null
  docker push -q "$REGISTRY/lmw-$app:$TAG"
done
echo "image_tag = \"$TAG\""

#!/usr/bin/env bash
# Try the manifests on a local two-node minikube (profile "lol"). No registry, no managed
# database, no public IP: images are loaded into the nodes, PostgreSQL runs in the cluster,
# secrets are throwaway (RIOT_API from ../.env).
#   minikube start -p lol --nodes=2 --memory=1800 --cpus=2 --addons=metrics-server
set -euo pipefail
cd "$(dirname "$0")/.."
k() { kubectl --context lol "$@"; }
repo=rg.fr-par.scw.cloud/lol-watch-bastien-gabien-clement
# One tag per build: the nodes keep the image they already have under a tag they know.
declare -A image
for app in api web; do
  id=$(docker build -q "$app")
  image[$app]="$repo/lmw-$app:local-${id:7:12}"
  docker tag "$id" "${image[$app]}"
  minikube -p lol image load "${image[$app]}"
done
riot=$(sed -n 's/^RIOT_API=//p' .env)
k apply -f k8s/namespace.yaml
k apply -f k8s/local/postgres.yaml
k -n lol rollout status deployment/postgres --timeout=180s
k -n lol create secret generic api --dry-run=client -o yaml \
  --from-env-file=<(printf 'RIOT_API=%s\nAGENT_TOKEN=local-test\nDATABASE_URL=%s\n' "$riot" \
    'postgres://postgres:local-test@postgres:5432/postgres?sslmode=disable') | k apply -f -
k -n lol create secret generic mediamtx --dry-run=client -o yaml \
  --from-literal=publish-pass=local-test | k apply -f -
for f in k8s/*.yaml; do k apply -f "$f"; done
k -n lol set env deployment/mediamtx -c public-ip IP_TYPE=InternalIP
k -n lol set env deployment/api RELAY_ADDRESS_TYPE=InternalIP
for app in api web; do
  k -n lol set image "deployment/$app" "$app=${image[$app]}"
done
# The Secret may have changed even when the image did not.
k -n lol rollout restart deployment/api

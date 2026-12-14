#!/usr/bin/env bash
# Creates or updates the cluster Secrets from ../.env and the Terraform state. Needs
# KUBECONFIG, and AGENT_TOKEN and MTX_PUBLISH_PASS in .env. Nothing secret goes on argv.
set -euo pipefail
cd "$(dirname "$0")"
set -a; . ../.env; set +a
: "${RIOT_API:?}" "${AGENT_TOKEN:?add it to .env}" "${MTX_PUBLISH_PASS:?add it to .env}"
database_url=$(../terraform/infra-kapsule/tf.sh output -raw database_url)

kubectl apply -f namespace.yaml
kubectl -n lol create secret generic api --dry-run=client -o yaml \
  --from-env-file=<(printf 'RIOT_API=%s\nAGENT_TOKEN=%s\nDATABASE_URL=%s\n' \
    "$RIOT_API" "$AGENT_TOKEN" "$database_url") | kubectl apply -f -
kubectl -n lol create secret generic mediamtx --dry-run=client -o yaml \
  --from-file=publish-pass=<(printf %s "$MTX_PUBLISH_PASS") | kubectl apply -f -

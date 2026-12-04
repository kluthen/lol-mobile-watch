#!/usr/bin/env bash
# terraform with the repo's .env loaded: Scaleway credentials (SCW_*) and the Riot key
# (RIOT_API → TF_VAR_riot_api_key). TF_INPUT=0: a missing variable is an error, never a prompt
# (a prompt left waiting holds the state lock). From this folder:
#   ./tf.sh plan -out=tfplan
#   ./tf.sh apply tfplan
set -euo pipefail
cd "$(dirname "$0")"
set -a; . ../../.env; set +a
export TF_VAR_riot_api_key="${RIOT_API:?RIOT_API manquant dans .env}"
export TF_INPUT=0
exec terraform "$@"

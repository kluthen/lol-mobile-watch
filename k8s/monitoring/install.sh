#!/usr/bin/env bash
# Prometheus, Grafana and the adapter on the current context (or the one given), after the
# application is deployed.
#   ./install.sh [context]
#   kubectl -n obs port-forward svc/mon-grafana 3000:80   # user admin, password:
#   kubectl -n obs get secret mon-grafana -o jsonpath='{.data.admin-password}' | base64 -d
set -euo pipefail
cd "$(dirname "$0")"
ctx=${1:-$(kubectl config current-context)}
repo=https://prometheus-community.github.io/helm-charts
helm --kube-context "$ctx" upgrade --install mon kube-prometheus-stack --repo $repo \
  --version 96.2.1 -n obs --create-namespace -f values-stack.yaml --wait --timeout 10m
helm --kube-context "$ctx" upgrade --install adapt prometheus-adapter --repo $repo \
  --version 5.4.4 -n obs -f adapter-values.yaml --wait --timeout 5m
for f in podmonitor debit dashboard hpa-video; do kubectl --context "$ctx" apply -f $f.yaml; done

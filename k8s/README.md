# Kubernetes manifests (Kapsule)

After `terraform/infra-kapsule` is applied:

    export KUBECONFIG=$PWD/../kubeconfig
    ./secrets.sh
    kubectl apply -f .

Still to do before this works:

- Push `lmw-api:tp1` and `lmw-web:tp1` to the registry, and create the `registry` pull secret
  (`kubectl -n lol create secret docker-registry registry ...`) with a read-only key if we can get one.
- Have the API pick a relay per session (2 MediaMTX).
- `node_count = 2` in `terraform.tfvars`, one worker per relay.
- Check that 30080, 30030 (Grafana), 8889 (TCP) and 8189 (UDP/TCP) are reachable on the workers.

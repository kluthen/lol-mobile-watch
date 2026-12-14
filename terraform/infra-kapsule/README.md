# Kapsule (course slides 18-26)

Private network, Kapsule cluster, a fixed pool of DEV1-M workers and a private managed
PostgreSQL. Own local state, separate from `../lol-scaleway`.

    ./tf.sh init
    ./tf.sh plan -out=tfplan
    ./tf.sh apply tfplan          # billed
    (umask 077; ./tf.sh output -raw kubeconfig > ../../kubeconfig)

Set `equipe` and `node_count = 2` (one worker per MediaMTX relay) in `terraform.tfvars`. The
security group opens 30080 (web), 30030 (Grafana), 8889 (WHIP/WHEP) and 8189 UDP/TCP (media).
Deploying the application afterwards: [`../../k8s/README.md`](../../k8s/README.md).

    ./tf.sh destroy               # stops the billing

The API key needs rights on Kubernetes, Private Networks, Block Storage, Load Balancers and
managed databases. The state and `kubeconfig` hold secrets: both stay out of Git.

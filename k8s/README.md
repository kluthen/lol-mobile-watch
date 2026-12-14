# Déploiement Kubernetes (Kapsule)

```
 navigateur ──HTTP :30080──▶ web (nginx) ──/api──▶ api (3 répliques) ──▶ PostgreSQL managé
     │                                              │ liste les pods mediamtx prêts,
     │                                              │ un relais libre par session
     └──WHEP :8889 + média :8189──▶ mediamtx ◀──WHIP :8889── agent Windows
                                    (un par nœud, 2 à 3)
```

| Fichier | Contenu |
|---|---|
| `api.yaml` | API, 3 répliques, droits de lecture des pods et des nœuds (découverte des relais) |
| `hpa-api.yaml` | HPA de l'API : 3 à 6 répliques, 60 % CPU |
| `mediamtx.yaml` | relais vidéo, 2 répliques en `hostPort`, jamais deux sur le même nœud |
| `web.yaml` | app Vue, NodePort 30080 |
| `secrets.sh` | Secrets `api` et `mediamtx` à partir de `../.env` et de l'état Terraform |
| `local.sh`, `local/` | essai sur un minikube à deux nœuds |
| `monitoring/` | Prometheus, Grafana (NodePort 30030), adaptateur et HPA de MediaMTX |

Pas de Load Balancer ni de stockage bloc (droits refusés à nos comptes) : on entre par
l'IP publique d'un nœud, **en HTTP**. Les jetons des agents passent donc en clair.

## Répartition sur les relais

Chaque MediaMTX ne connaît que ses propres flux. À la création d'une session, l'API choisit le
relais le moins chargé qui a encore une place (`RELAY_CAPACITY`, 1 flux par relais ici) et
donne son adresse à l'agent (`mediamtx_url`) et aux spectateurs (`relay_url`). Si tous sont
pris, la demande est refusée (503). Plusieurs spectateurs d'une même partie partagent la
session, donc le relais.

`monitoring/hpa-video.yaml` ajoute un troisième relais quand le débit sortant moyen dépasse
4 Mbit/s par relais. Il lui faut un nœud libre (`node_count = 3`), et il ne redescend jamais :
cela couperait des flux en cours.

## Déployer

Dans `.env` à la racine : `SCW_*`, `RIOT_API`, `AGENT_TOKEN`, `MTX_PUBLISH_PASS`
(voir `.env.example`).

```bash
# 1. infrastructure (payante), depuis terraform/infra-kapsule
#    terraform.tfvars : equipe, node_count = 2 (un nœud par relais)
./tf.sh init && ./tf.sh plan -out=tfplan && ./tf.sh apply tfplan
(umask 077; ./tf.sh output -raw kubeconfig > ../../kubeconfig)

# 2. images, depuis la racine (à refaire à chaque changement de api/ ou web/)
repo=rg.fr-par.scw.cloud/lol-watch-bastien-gabien-clement
docker login rg.fr-par.scw.cloud -u nologin --password-stdin   # clé secrète Scaleway
for app in api web; do docker build -t $repo/lmw-$app:tp1 $app && docker push $repo/lmw-$app:tp1; done

# 3. cluster, depuis k8s/
export KUBECONFIG=$PWD/../kubeconfig
./secrets.sh
kubectl -n lol create secret docker-registry registry --docker-server=rg.fr-par.scw.cloud \
  --docker-username=nologin --docker-password=<clé, en lecture seule si possible>
kubectl apply -f .
./monitoring/install.sh

# 4. DNS : enregistrement A vers l'IP publique d'un nœud (à la main)
kubectl get nodes -o wide
```

La balise `tp1` est réutilisée : après avoir repoussé une image sur un cluster déjà en marche,
`kubectl -n lol rollout restart deployment/api deployment/web` (si le nœud garde l'ancienne,
changer de balise).

## Agents Windows

Dans `config.json` : `central_url` = `http://<site>:30080`, `central_token` = `AGENT_TOKEN`,
`mediamtx_bearer` = `agent:<MTX_PUBLISH_PASS>`. L'adresse du relais vient de l'API avec chaque
partie : `mediamtx_url` ne sert pas.

## Démonstration à deux spectateurs

Un agent diffuse une partie à la fois : il faut **deux PC agents** pour voir deux parties,
chacune sur son relais (tableau de bord « LoL Watch » dans Grafana).

## Essai local

```bash
minikube start -p lol --nodes=2 --memory=1800 --cpus=2 --addons=metrics-server
./local.sh
./monitoring/install.sh lol
```

## Arrêter

`./tf.sh destroy` depuis `terraform/infra-kapsule`, puis supprimer l'enregistrement DNS.

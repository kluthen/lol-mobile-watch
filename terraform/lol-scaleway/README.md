# Infrastructure Scaleway

Cette configuration crée une VM Scaleway destinée à héberger les composants de
`lol-mobile-watch` :

- une IP publique réservée ;
- une instance Ubuntu Noble ;
- un groupe de sécurité pour SSH, HTTP, le signalling WebRTC et les médias
  WebRTC ;
- Docker et le plugin Docker Compose installés par cloud-init.

Le bootstrap prépare la machine, mais ne déploie pas l'application. Le
déploiement applicatif actuellement documenté dans le dépôt cible le VPS
existant et se fait avec [`deploy/vps/deploy.sh`](../../deploy/vps/deploy.sh).

## Pré-requis

1. Installer Terraform `>= 1.6`.
2. Disposer d'un compte Scaleway et d'une paire de clés API, ou définir
   `SCW_ACCESS_KEY`, `SCW_SECRET_KEY` et `SCW_DEFAULT_PROJECT_ID` dans
   l'environnement.
3. Créer une clé SSH dans Scaleway et disposer de sa clé publique localement.
4. Remplacer `203.0.113.10/32` par l'IP publique d'administration réelle.
   Ne pas utiliser `0.0.0.0/0` pour SSH.

Le provider accepte aussi les variables `SCW_DEFAULT_REGION` et
`SCW_DEFAULT_ZONE`; les valeurs Terraform du projet restent la source de
configuration utilisée ici.

## Utilisation

Depuis ce dossier :

```powershell
Copy-Item terraform.tfvars.example terraform.tfvars
# Modifier terraform.tfvars avec les valeurs réelles
terraform init
terraform fmt -check
terraform validate
terraform plan -out=tfplan
terraform apply tfplan
```

Les sorties affichent l'adresse IP publique et les URL de service. Après le
premier démarrage, vérifier cloud-init sur la VM :

```bash
sudo cloud-init status --wait
docker --version
docker compose version
```

Pour supprimer les ressources créées par cette configuration :

```powershell
terraform destroy
```

## Réseau ouvert

| Port | Protocole | Usage | Accès |
| --- | --- | --- | --- |
| 22 | TCP | SSH | `admin_cidr` uniquement |
| 80 | TCP | HTTP / reverse proxy | public |
| 8889 | TCP | MediaMTX WHIP/WHEP signalling | public |
| 8189 | UDP/TCP | médias WebRTC et fallback TCP | public |

Le port API `8091` n'est pas ouvert par le groupe de sécurité. Il doit rester
interne au réseau Docker ou être protégé par un reverse proxy. Le port 443
n'est pas ouvert automatiquement, car cette configuration ne déploie pas de
TLS/reverse proxy.

## Points d'attention

- `terraform.tfvars` contient potentiellement des informations sensibles et
  est ignoré par Git. Ne jamais y stocker de clé Riot ou de secret applicatif.
- L'état Terraform (`*.tfstate`) est également ignoré. Pour un usage d'équipe,
  configurer un backend distant verrouillé avant le premier `apply`.
- Le fichier `cloud-init.yaml` installe Docker depuis les paquets Ubuntu, sans
  exécuter de script distant.

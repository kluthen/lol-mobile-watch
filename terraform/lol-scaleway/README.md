# Infrastructure Scaleway

Cette configuration crée deux VM Scaleway, chacune directement sur Internet par
sa propre IP publique réservée :

- `api` : API relais derrière Caddy (HTTPS) ;
- `mtx` : MediaMTX derrière Caddy (signalling WHIP/WHEP en HTTPS) et médias
  WebRTC sur 8189 UDP/TCP ;
- un groupe de sécurité par VM, SSH limité à `admin_cidrs` ;
- une clé SSH publique par personne (`ssh_public_keys`) ;
- en option, les enregistrements DNS `api.<zone>` et `mtx.<zone>` si la zone
  est hébergée chez Scaleway Domains & DNS (`dns_zone`) ;
- Docker et Docker Compose installés par cloud-init (`cloud-init-<rôle>.yaml`).

Les deux VM ne se parlent pas : pas de réseau privé pour l'instant. Il viendra
avec la base managée (API + base sur un `scaleway_vpc_private_network`).

Le bootstrap prépare les machines, mais ne déploie pas l'application ni ses
secrets (cloud-init est lisible dans les métadonnées et dans l'état Terraform).
Le déploiement actuel cible le VPS existant :
[`deploy/vps/deploy.sh`](../../deploy/vps/deploy.sh).

## Pré-requis

1. Installer Terraform `>= 1.6`.
2. Disposer d'un compte Scaleway et d'une paire de clés API, ou définir
   `SCW_ACCESS_KEY`, `SCW_SECRET_KEY` et `SCW_DEFAULT_PROJECT_ID` dans
   l'environnement.
3. Chacun ajoute sa clé SSH **publique** dans `ssh_public_keys`. Aucune clé
   privée n'est partagée ; chacun a aussi sa propre clé API Scaleway.
4. Mettre dans `admin_cidrs` les IP publiques réelles des admins (`/32`).
   `0.0.0.0/0` est refusé.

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

| VM | Port | Protocole | Usage | Accès |
| --- | --- | --- | --- | --- |
| api, mtx | 22 | TCP | SSH | `admin_cidrs` uniquement |
| api, mtx | 80 | TCP | ACME (certificat) et redirection HTTPS | public |
| api | 443 | TCP | API (mobile, web, agents) | public |
| mtx | 443 | TCP | WHIP (agents, jeton Bearer) et WHEP (mobiles) | public |
| mtx | 8189 | UDP/TCP | médias WebRTC et fallback TCP | public |

Les ports internes (`8091` de l'API, `8889` de MediaMTX) ne sont pas ouverts :
Caddy les joint par le réseau Docker. La publication WHIP n'est plus filtrée par
le tailnet : seul le jeton `agent:<mot de passe>` la protège.
`mediamtx.yml` doit annoncer l'IP de sortie `mtx_public_ip` dans
`webrtcAdditionalHosts`.

## Points d'attention

- `terraform.tfvars` contient potentiellement des informations sensibles et
  est ignoré par Git. Ne jamais y stocker de clé Riot ou de secret applicatif.
- L'état Terraform (`*.tfstate`) est également ignoré. Pour un usage d'équipe,
  configurer un backend distant verrouillé avant le premier `apply`.
- Les fichiers `cloud-init-*.yaml` installent Docker depuis les paquets Ubuntu,
  sans exécuter de script distant ; celui de `mtx` agrandit aussi les tampons UDP.
- HTTPS exige un nom de domaine pointant vers chaque IP (Caddy obtient le
  certificat via le port 80).

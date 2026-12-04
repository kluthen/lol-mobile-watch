# Infrastructure Scaleway

Cette configuration crée une seule VM Scaleway (DEV1-M), directement sur
Internet par son IP publique réservée. Tout y tourne en Docker Compose :

- `caddy` : HTTPS sur 443 (application web, `/api/*` → `api`,
  `/mtx/*` → `mediamtx`), certificat ACME via le port 80 ;
- `api` : API relais (application mobile, web, agents Windows) ;
- `mediamtx` : publication WHIP (agents, jeton Bearer) et lecture WHEP
  (mobiles) derrière Caddy, médias WebRTC directement sur 8189 UDP/TCP.

Terraform crée aussi :

- un groupe de sécurité, SSH limité à `admin_cidrs` ;
- en option, l'enregistrement DNS `<dns_name>.<dns_zone>` si la zone est
  hébergée chez Scaleway Domains & DNS (`dns_zone`) ;
- tout le reste par cloud-init au premier démarrage (`cloud-init.tf`) : Docker,
  `compose.yaml` et `mediamtx.yml` de
  [`deploy/scaleway/`](../../deploy/scaleway/), un `.env` avec les variables et
  les secrets, les clés SSH des admins, les images publiques (Caddy, MediaMTX).

Pas de réseau privé pour l'instant. Il viendra avec la base managée (API + base
sur un `scaleway_vpc_private_network`).

Pas de registre ni de clé IAM : nos comptes Scaleway (membres de
l'organisation de l'école) n'ont aucun droit IAM. Après l'`apply`,
[`deploy/scaleway/send-images.sh`](../../deploy/scaleway/send-images.sh)
construit `lmw-api` et `lmw-web` en local, les envoie par SSH et démarre la
stack ; c'est aussi lui qui déploie chaque nouvelle version.
La clé Riot ne passe pas par Terraform :
[`deploy/scaleway/send-riot-key.sh`](../../deploy/scaleway/send-riot-key.sh)
l'écrit sur la VM par SSH (avant `send-images.sh`, puis à chaque nouvelle clé).
Toute modification de cloud-init (clé SSH, fichier de déploiement) recrée la
VM, car cloud-init ne s'exécute qu'au premier démarrage ; l'IP réservée, donc
le DNS, ne change pas. Exploitation :
[`deploy/scaleway/README.md`](../../deploy/scaleway/README.md).

Le mot de passe de publication MediaMTX passe par cloud-init : il est dans
l'état Terraform et dans les
métadonnées de la VM. Scaleway ne sert `user_data` qu'aux ports source
privilégiés, et une règle iptables posée par cloud-init interdit aux conteneurs
de joindre le service de métadonnées (jusqu'au prochain redémarrage).

## Pré-requis

1. Installer Terraform `>= 1.6`.
2. Disposer d'un compte Scaleway et d'une paire de clés API, ou définir
   `SCW_ACCESS_KEY`, `SCW_SECRET_KEY` et `SCW_DEFAULT_PROJECT_ID` dans
   l'environnement.
3. Chacun ajoute sa clé SSH **publique** dans `ssh_public_keys` : cloud-init
   l'installe pour root (nos comptes n'ont pas les droits IAM pour enregistrer
   des clés dans le projet). Aucune clé
   privée n'est partagée ; chacun a aussi sa propre clé API Scaleway.
4. Mettre dans `admin_cidrs` les IP publiques réelles des admins (`/32`).
   `0.0.0.0/0` est refusé.

Le provider accepte aussi les variables `SCW_DEFAULT_REGION` et
`SCW_DEFAULT_ZONE`; les valeurs Terraform du projet restent la source de
configuration utilisée ici.

## Utilisation

Depuis ce dossier. `tf.sh` lance `terraform` après avoir chargé le `.env` du
dépôt (`SCW_*`), sans jamais poser de question (`TF_INPUT=0`) :

```bash
cp terraform.tfvars.example terraform.tfvars
# Modifier terraform.tfvars avec les valeurs réelles
./tf.sh init
terraform fmt -check
./tf.sh validate
./tf.sh plan -out=tfplan
./tf.sh apply tfplan
```

Sous PowerShell, sans `tf.sh` : définir `SCW_ACCESS_KEY`, `SCW_SECRET_KEY`,
`SCW_DEFAULT_PROJECT_ID`, puis
`terraform plan -input=false -out=tfplan`.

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
| 22 | TCP | SSH | `admin_cidrs` uniquement |
| 80 | TCP | ACME (certificat) et redirection HTTPS | public |
| 443 | TCP | web, API (mobile, web, agents), WHIP (jeton Bearer), WHEP | public |
| 8189 | UDP/TCP | médias WebRTC et fallback TCP | public |

Les ports internes (`8091` de l'API, `8889` de MediaMTX) ne sont pas ouverts :
Caddy les joint par le réseau Docker. La publication WHIP n'est plus filtrée par
le tailnet : seul le jeton `agent:<mot de passe>` la protège.
`mediamtx.yml` doit annoncer l'IP de sortie `public_ip` dans
`webrtcAdditionalHosts`.

## Points d'attention

- `terraform.tfvars` contient potentiellement des informations sensibles et
  est ignoré par Git. Ne jamais y stocker de clé Riot ou de secret applicatif.
- L'état Terraform (`*.tfstate`) est également ignoré. Pour un usage d'équipe,
  configurer un backend distant verrouillé avant le premier `apply`.
- cloud-init installe Docker depuis les paquets Ubuntu, sans exécuter de
  script distant, et agrandit les tampons UDP pour WebRTC.
- HTTPS exige un nom de domaine pointant vers l'IP (Caddy obtient le
  certificat via le port 80).

# lol-mobile-watch

Regarder depuis un mobile une partie de League of Legends en cours : on choisit un joueur
(Riot ID), un PC Windows du groupe lance le spectateur et diffuse la partie en WebRTC.

```
 Mobile (Vue)            API relais                        Agent Windows (PC du groupe)
 ────────────            ──────────                        ────────────────────────────
 Riot ID ──────────▶  Riot API → partie en cours
 « Regarder » ─────▶  choisit un agent libre ──────────▶  client LoL : lance le spectateur
                                                          OBS : stream WHIP
 lecture WHEP ◀──────────── MediaMTX ◀────────────────────────────┘
```

En cible Kubernetes : 3 répliques de l'API (état partagé dans PostgreSQL) et 2 relais
MediaMTX, chaque session recevant un relais libre ([`k8s/README.md`](k8s/README.md)).

## Composants

| Dossier | Rôle | État |
|---|---|---|
| [`docker-compose.yml`](docker-compose.yml) | Environnement local : MediaMTX + API + app web | fonctionne |
| [`terraform/infra-kapsule/`](terraform/infra-kapsule/) + [`k8s/`](k8s/) | Cible actuelle : cluster Kapsule, PostgreSQL managé, manifestes, Prometheus et Grafana | essayé sur Kapsule puis détruit ; à redéployer pour une démo |
| [`terraform/lol-scaleway/`](terraform/lol-scaleway/) + [`deploy/scaleway/`](deploy/scaleway/) | Ancienne cible : une VM Scaleway, Docker Compose | VM supprimée |
| [`deploy/vps/`](deploy/vps/) | Première cible : VPS partagé | retiré du VPS |
| [`web/`](web/) | App mobile Vue 3 : recherche Riot ID, partie en cours, lecteur WebRTC (client WHEP minimal) | fonctionne ; « Regarder » demande la partie à l'API, qui la confie à un agent libre, puis lit son flux |
| [`agent/`](agent/) | Agent Windows en Go : client LoL (LCU) + OBS, UI et API locales ([README](agent/README.md)) | pris en main par l'API relais (`central_url`) ; lancement du spectateur à fiabiliser |
| [`api/`](api/) | API relais en Go : Riot ID → compte → partie en cours (clé Riot côté serveur, cache) | agents et sessions en mémoire, ou dans PostgreSQL (`DATABASE_URL`) pour plusieurs répliques ; choix d'un relais vidéo par session |
| [`tools/webrtccheck/`](tools/webrtccheck/) | Diagnostic sans OBS : publie un faux flux H264 (WHIP), le relit (WHEP) | `MTX_BEARER=agent:<mdp> go run ./tools/webrtccheck` (publie via Tailscale, lit en public) |

## Démarrage local

```bash
cp .env.example .env                # puis RIOT_API=<clé de developer.riotgames.com>
docker compose up -d --build        # mediamtx (réseau host) + api + app web sur :8090
```

| Port | Usage |
|---|---|
| TCP 8889 | MediaMTX WebRTC : `/<path>/whip` (OBS) et `/<path>/whep` (lecteur) |
| UDP 8189 | média WebRTC (indispensable : sans lui, connexion OK mais écran noir) |
| TCP 8090 | app web (relaie `/api` vers l'API) |
| TCP 8091 | API relais (localhost uniquement) |
| TCP 9997 | API MediaMTX (localhost uniquement) : `curl -s localhost:9997/v3/paths/list` |

Le pare-feu doit laisser passer TCP 8889, TCP 8090 et **UDP 8189**.

Dev : `cd api && go run ./cmd/api` (lit `../.env`) puis `cd web && npm install && npm run dev` → `http://<ip-pc>:5173` (Vite relaie `/api` vers `:8091`).

### OBS (Paramètres → Stream)

- Service : **WHIP**
- Serveur : `http://<hôte-mediamtx>:8889/<path>/whip` (ex. `http://localhost:8889/live/whip`)
- Bearer token : vide

Sortie (mode avancé), pour une latence minimale : CBR 3000–6000 kbps, images clés **1 s**,
pas de B-frames, profil `baseline`, tune faible latence (x264 `zerolatency` ou NVENC « Low latency »).

Source pour un test d'écran sous Linux : *Capture d'écran (PipeWire)* (Wayland).
Sur les PC agents, l'agent pilote OBS lui-même via obs-websocket : voir [`agent/README.md`](agent/README.md).

### Mobile

Ouvrir `http://<ip-pc>:8090` (même Wi-Fi, ou IP Tailscale).
Options d'URL : `?path=<flux>` (défaut `live`), `?server=http://hote:8889`.
La vidéo démarre muette (règle d'autoplay mobile) : bouton 🔇 pour le son.

## Déploiement (Kapsule)

Rien n'est en ligne en ce moment. Procédure complète (Terraform, images, secrets, monitoring,
DNS, configuration des agents) : [`k8s/README.md`](k8s/README.md).

Le site est servi en HTTP sur `:30080` d'un nœud, Grafana sur `:30030`.
Fonctionnement de MediaMTX (WHIP/WHEP, jeton, droits, dépannage) :
[`docs/mediamtx.md`](docs/mediamtx.md).

## Agent Windows

```bash
cd agent && make test windows       # → agent/bin/lmw-agent.exe (compilé depuis Linux)
```

Sur le PC : client League connecté, OBS ≥ 30 avec le serveur WebSocket activé et une scène
`Spectateur`, puis l'agent lancé **dans la session utilisateur** (pas via SSH).
UI et API locales sur `http://127.0.0.1:8765`.

## Reste à faire

- HTTPS et nom stable sur Kapsule (les jetons des agents passent en clair).
- Essai avec deux vrais PC agents et deux parties en parallèle (testé seulement avec de faux agents).
- TURN, authentification MediaMTX déléguée à l'API, test de charge.

## Limites connues

- Site et API publics sans authentification ni limite de requêtes (à durcir) : la clé Riot de
  développement peut être épuisée par n'importe qui.
- MediaMTX sur Kapsule : publication protégée par le seul jeton, lecture ouverte. Le MediaMTX local
  (compose) n'a aucune authentification : réservé au développement.
- Un relais MediaMTX = un flux (`RELAY_CAPACITY`) : au plus une session par relais.
- Le spectateur Riot a environ 3 min de retard, non réductible.
- Un PC agent = une partie à la fois ; le compte LoL du PC ne peut pas jouer pendant ce temps.
- Clé Riot de développement : expire toutes les 24 h, 100 requêtes / 2 min ; `featured-games` lui est refusé (403).
- Certains réseaux filtrent les domaines Riot (connexion réinitialisée au TLS) : l'API doit tourner sur un réseau qui les laisse passer.

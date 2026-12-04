# lol-mobile-watch

Regarder depuis un mobile une partie de League of Legends en cours : on choisit un joueur
(Riot ID), un PC Windows du groupe lance le spectateur et diffuse la partie en WebRTC.

```
 Mobile (Vue)            API relais (à venir)              Agent Windows (PC du groupe)
 ────────────            ────────────────────              ────────────────────────────
 Riot ID ──────────▶  Riot API → partie en cours
 « Regarder » ─────▶  choisit un agent libre ──────────▶  client LoL : lance le spectateur
                                                          OBS : stream WHIP
 lecture WHEP ◀──────────── MediaMTX ◀────────────────────────────┘
```

## Composants

| Dossier | Rôle | État |
|---|---|---|
| [`docker-compose.yml`](docker-compose.yml) | Environnement local : MediaMTX + API + app web | fonctionne |
| [`deploy/vps/`](deploy/vps/) | Production sur le VPS : Caddy partagé, API, MediaMTX | en ligne |
| [`web/`](web/) | App mobile Vue 3 : recherche Riot ID, partie en cours, lecteur WebRTC (client WHEP minimal) | fonctionne ; « Regarder » demande la partie à l'API, qui la confie à un agent libre, puis lit son flux |
| [`agent/`](agent/) | Agent Windows en Go : client LoL (LCU) + OBS, UI et API locales ([README](agent/README.md)) | pris en main par l'API relais (`central_url`) ; lancement du spectateur à fiabiliser |
| [`api/`](api/) | API relais en Go : Riot ID → compte → partie en cours (clé Riot côté serveur, cache) | recherche, relais agents/sessions (en mémoire : une seule réplique) |
| [`tools/webrtccheck/`](tools/webrtccheck/) | Diagnostic sans OBS : publie un faux flux H264 (WHIP), le relit (WHEP) | `MTX_BEARER=agent:<mdp> go run ./tools/webrtccheck` (publie via Tailscale, lit en public) |
| Infra | Terraform (Scaleway) puis Kubernetes pour API, front et MediaMTX | à faire |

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

## Déploiement (VPS)

En ligne sur **https://lol.upsilon-hub.com**, derrière le Caddy partagé du VPS : app web, API relais
et MediaMTX (`/mtx`, flux WebRTC sur le port 8189 UDP/TCP public).

```bash
deploy/vps/deploy.sh register   # une seule fois : réseau, branchement Caddy, .env
deploy/vps/deploy.sh            # build web + API, envoi, (re)démarrage, reload Caddy, vérifications
```

Les agents publient **via Tailscale uniquement** vers `http://100.126.172.117:8889/<pc>/whip` avec le
jeton `agent:<mot de passe>` (dans `~/lol-mobile-watch/.env` sur le VPS) ; la lecture est publique
(`https://lol.upsilon-hub.com/mtx/<pc>/whep`).
**Configuration MediaMTX (OBS, jeton, droits, dépannage) : [`docs/mediamtx.md`](docs/mediamtx.md).**
Runbook (règles du VPS, secrets, rollback) : [`deploy/vps/README_LOL_MOBILE_WATCH.md`](deploy/vps/README_LOL_MOBILE_WATCH.md),
copié sur le VPS dans `~/lol-mobile-watch/`.

## Agent Windows

```bash
cd agent && make test windows       # → agent/bin/lmw-agent.exe (compilé depuis Linux)
```

Sur le PC : client League connecté, OBS ≥ 30 avec le serveur WebSocket activé et une scène
`Spectateur`, puis l'agent lancé **dans la session utilisateur** (pas via SSH).
UI et API locales sur `http://127.0.0.1:8765`.

## Feuille de route

1. Valider l'agent sur un vrai PC (lancement du spectateur via LCU, stream OBS).
2. API relais : Riot ID → PUUID → partie en cours (`spectator-v5`), registre des agents
   (inscription par jeton, WebSocket sortant), attribution d'un agent libre, URL WHEP au mobile.
3. App mobile : recherche Riot ID, détail de la partie, écran d'attente puis lecteur.
4. Infra : Terraform sur Scaleway, Kubernetes (API, front, MediaMTX sur un nœud à IP publique,
   le Load Balancer Scaleway ne gérant pas l'UDP), HTTPS, TURN, auth MediaMTX déléguée à l'API.

## Limites connues

- Site et API publics sans authentification ni limite de requêtes (à durcir) : la clé Riot de
  développement peut être épuisée par n'importe qui.
- MediaMTX du VPS : publication réservée au tailnet + jeton, lecture ouverte. Le MediaMTX local (compose)
  n'a aucune authentification : réservé au développement.
- Le spectateur Riot a environ 3 min de retard, non réductible.
- Un PC agent = une partie à la fois ; le compte LoL du PC ne peut pas jouer pendant ce temps.
- Clé Riot de développement : expire toutes les 24 h, 100 requêtes / 2 min ; `featured-games` lui est refusé (403).
- Certains réseaux filtrent les domaines Riot (connexion réinitialisée au TLS) : l'API doit tourner sur un réseau qui les laisse passer.

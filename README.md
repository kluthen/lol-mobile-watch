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
| [`docker-compose.yml`](docker-compose.yml) | MediaMTX (WHIP en entrée, WHEP en lecture) + app web | fonctionne en local |
| [`web/`](web/) | App mobile Vue 3 : recherche Riot ID, partie en cours, lecteur WebRTC (client WHEP minimal) | fonctionne ; « Regarder » ouvre le flux configuré, sans attribution d'agent |
| [`agent/`](agent/) | Agent Windows en Go : client LoL (LCU) + OBS, UI et API locales ([README](agent/README.md)) | testé sous Linux avec un faux client LoL ; à valider sur Windows |
| [`api/`](api/) | API relais en Go : Riot ID → compte → partie en cours (clé Riot côté serveur, cache) | recherche faite ; agents et sessions à faire |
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

## Déploiement (VPS, accès Tailscale)

L'app web et l'API tournent sur le VPS derrière son Caddy partagé :
**http://vps-5718ad52.tail7b2df4.ts.net** (nom MagicDNS, accessible depuis le tailnet).
MediaMTX reste sur `armenelos` (`http://100.78.85.1:8889`, injecté via `config.json`).

```bash
deploy/vps/deploy.sh register   # une seule fois : réseau, branchement Caddy, .env
deploy/vps/deploy.sh            # build web + API, envoi, redémarrage de lmw-api, reload Caddy
```

Runbook (règles du VPS, rollback, accès réellement filtré) : [`deploy/vps/README_LOL_MOBILE_WATCH.md`](deploy/vps/README_LOL_MOBILE_WATCH.md),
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

- Le VPS ne filtre que l'IPv4 publique : derrière Docker, Caddy voit les clients Tailscale et IPv6
  publics avec la même adresse. Un vrai « Tailscale uniquement » passera par `tailscale serve` ou une auth.
- Pas d'authentification sur MediaMTX : tout le réseau peut publier et lire. À restreindre
  (`authInternalUsers`, ou auth JWT délivrée par l'API) avant toute exposition hors LAN/Tailscale.
- Le spectateur Riot a environ 3 min de retard, non réductible.
- Un PC agent = une partie à la fois ; le compte LoL du PC ne peut pas jouer pendant ce temps.
- Clé Riot de développement : expire toutes les 24 h, 100 requêtes / 2 min ; `featured-games` lui est refusé (403).
- Certains réseaux filtrent les domaines Riot (connexion réinitialisée au TLS) : l'API doit tourner sur un réseau qui les laisse passer.

# lmw-agent — agent spectateur Windows

Lance le spectateur LoL via le client League local (LCU) et diffuse la partie avec OBS
(WHIP) vers MediaMTX. Interface web + API locales sur `http://127.0.0.1:8765`.

```
API / UI locale ──▶ agent ──▶ LCU  (lockfile → POST /lol-spectator/v1/spectate/launch, amis seulement)
                         └──▶ OBS  (obs-websocket v5 : WHIP, scène, start/stop)  ──WHIP──▶ MediaMTX
```

## Build (depuis Linux)

```bash
make test        # vet (linux + windows) + tests
make windows     # bin/lmw-agent.exe
```

## Configuration

Créée avec les valeurs par défaut au premier lancement :
`%APPDATA%\lmw-agent\config.json` (Windows), `~/.config/lmw-agent/config.json` (Linux),
ou `-config <fichier>`.

| Clé | Défaut | Rôle |
|---|---|---|
| `listen` | `127.0.0.1:8765` | UI + API locales |
| `api_token` | vide | jeton `Authorization: Bearer` exigé pour les requêtes non-loopback (sans jeton : loopback uniquement) |
| `agent_id` | nom du PC | identité, et chemin MediaMTX par défaut |
| `lol_dir` | auto | dossier League (contient `lockfile`) ; auto via `RiotClientInstalls.json` |
| `obs_ws_url` / `obs_password` | `ws://127.0.0.1:4455` / vide | obs-websocket |
| `obs_scene` | `Spectateur` | scène construite puis sélectionnée avant chaque stream (vide = scène inchangée, rien construit) |
| `mediamtx_url` / `mediamtx_bearer` | `http://100.126.172.117:8889` / vide | cible WHIP `<url>/<path>/whip` (VPS : **via Tailscale uniquement**) ; jeton `agent:<mot de passe>` (sur le VPS : `MTX_AUTHINTERNALUSERS_0_PASS` dans `~/lol-mobile-watch/.env`) |
| `mediamtx_public_url` | `https://lol.upsilon-hub.com/mtx` | URL de lecture affichée (`<url>/<path>/whep`) ; vide = `mediamtx_url` |
| `stream_path` | `agent_id` | chemin MediaMTX |
| `central_url` / `central_token` | vide | API relais (ex. `https://lol.upsilon-hub.com`) et son jeton d'agents (`AGENT_TOKEN`) : l'agent y envoie son statut toutes les 3 s et y attend ses commandes (`watch`, `stop`) ; vide = API locale seulement |

Quand l'API relais choisit un relais vidéo (déploiement Kubernetes), la commande `watch` porte son
adresse : l'agent y publie à la place de `mediamtx_url` et `mediamtx_public_url`, avec le même
`mediamtx_bearer`. Valeurs pour Kapsule : [`../k8s/README.md`](../k8s/README.md).

L'état on/off est mémorisé dans `state.json` à côté de la config (désactivé au premier lancement).

## Scène OBS construite par l'agent

Avant chaque stream (et avec `lmw-agent -setup-obs`, qui s'arrête ensuite), l'agent complète la
scène `obs_scene` par obs-websocket, sans rien recréer de ce qui existe :

- la scène, si elle manque ;
- l'entrée `lmw-jeu` : capture de jeu limitée à la fenêtre de League
  (`League of Legends (TM) Client:RiotWindowClass:League of Legends.exe`, reconnue par
  l'exécutable), ajustée à la taille de la toile ; ses réglages sont réimposés à chaque fois ;
- les autres captures d'écran, de fenêtre ou de jeu de cette scène sont masquées (pas
  supprimées) : un autre jeu au premier plan ne part plus dans le flux. Les autres sources
  (images, textes) restent telles quelles.

Le son reste celui de l'audio du bureau d'OBS. Si la construction échoue (OBS sous Linux, sans
capture de jeu), l'agent l'écrit dans le journal et utilise la scène telle qu'elle est.

Vérifié le 2026-12-15 sur OBS 33.0.1 (obs-websocket 5.7.6) : la scène faite à la main reçoit
`lmw-jeu`, l'ancienne « Capture de jeu » plein écran est masquée, une deuxième exécution ne
change rien.

## API

| Méthode | Chemin | Corps | Effet |
|---|---|---|---|
| GET | `/api/status` | – | activé, LoL dispo (+phase), OBS dispo (+stream), session |
| POST | `/api/enabled` | `{"enabled": true}` | active/désactive (désactiver arrête la session) |
| POST | `/api/watch` | `{"platform":"EUW1","game_id":123,"encryption_key":"…","stream_path":"opt"}` | lance spectateur + stream |
| POST | `/api/stop` | `{}` | arrête le stream et ferme le jeu |

Codes : 400 requête invalide · 409 désactivé / session en cours · 503 LoL ou OBS indisponible · 502 échec en cours de lancement.

## Dev sous Linux

```bash
make linux fakelcu
bin/fakelcu -dir /tmp/fakelol &          # écrit /tmp/fakelol/lockfile
# config : "lol_dir": "/tmp/fakelol" ; OBS Linux avec obs-websocket activé pour le reste
bin/lmw-agent -config /tmp/lmw.json
```

## Sur le PC Windows

- OBS doit tourner **dans la session utilisateur** (pas lancé par SSH), WebSocket activé.
- L'agent aussi (raccourci `shell:startup` ou tâche planifiée « à l'ouverture de session ») :
  lancé via SSH, `taskkill` et la capture OBS ne verraient pas la session graphique.

## Vérifié sur une vraie machine (2026-11-06, client 16.22)

- `POST /lol-gameflow/v1/watch/launch` avec les arguments de `SpectatorArgs` démarre bien le
  jeu (processus `League of Legends.exe` dans la session utilisateur en ~4 s), mais le jeu
  quitte après ~130 s : `ReplayDownloader: download disabled due to errors fetching data chunks`
  puis « chargement des données échoué ». Pourtant `spectator.euw1.lol.pvp.net:8080` répond
  depuis le PC et depuis le VPS (version, `getGameMetaData`, chunks : HTTP 200) et
  `spectator-consumer.euw1.lol.pvp.net:80` ne répond pas. Piste : lancer un visionnage depuis
  l'interface du client et recopier la ligne de commande du jeu (`Logs\GameLogs\*\*_r3dlog.txt`,
  ligne `Command Line:`). `gameflow-phase` reste `None` pendant le visionnage.
- `POST /lol-spectator/v1/spectate/launch` (puuid seul) refuse : « spectator key is missing ».
  La clé de chiffrement de spectator-v5 reste donc nécessaire.
- `POST /lol-spectator/v3/buddy/spectate` (disponibilité) : le serveur Riot répond 410 Gone.
- `GET /lol-summoner/v1/alias/lookup?gameName=&tagLine=` fonctionne (puuid au format client).

## Nouvel essai (2026-12-01, client 16.23)

- Même échec : partie Challenger EUW en cours depuis ~4 min, le jeu démarre puis
  `ReplayDownloader: download disabled due to errors fetching data chunks` à ~109 s, puis la
  boîte « Chargement des données spectateur impossible ». Le processus reste vivant tant qu'on
  ne clique pas OK : le statut « streaming » de l'agent ne garantit donc pas une image valide.
- Nouvelle piste : le r3dlog répète `LCURemotingClient: Unable to connect to app process` du
  début à la fin. Le jeu lancé par `watch/launch` ne parvient pas à joindre le client.
- La chaîne vidéo fonctionne de bout en bout : OBS → WHIP → MediaMTX du VPS (chemin
  `bastienbureau`, H264 + Opus) → https://lol.upsilon-hub.com/?path=bastienbureau.
- Exploitation à distance par SSH : lancer les programmes graphiques via des tâches planifiées
  en ouverture de session « Interactive » (tâches `lmw-agent`, `lmw-obs`, `lmw-league`). Sous
  Windows 11 avec Windows Terminal par défaut, un programme console lancé ainsi meurt
  (0xC000013A) : passer par `conhost.exe --headless` ou `Start-Process -WindowStyle Hidden`.
- OBS après un arrêt brutal (reboot, kill) reste bloqué sur « Détection d'un crash d'OBS
  Studio », WebSocket non chargé, malgré `--disable-shutdown-check`. Effacer
  `%APPDATA%\obs-studio\.sentinel\run_*` avant de le lancer quand il ne tourne pas.
- VAN 57 après réinstallation de Vanguard : redémarrer Windows.

## Bout en bout via l'API relais (2026-12-04)

- « Regarder » (ici `POST /api/watch` avec le `watch` d'une partie Challenger EUW en cours) →
  l'API confie la partie à l'agent `bastienbureau` → spectateur + OBS → MediaMTX de la VM
  Scaleway, chemin `euw1-<gameId>` : session `streaming` 2 s après la demande, flux lu sur
  https://lol.upsilon-hub.com.
- Le spectateur tient cette fois : jeu vivant après 200 s et plus, vue de la partie en direct à
  l'écran, sans l'erreur « errors fetching data chunks » des essais de novembre et du
  2026-12-01 (le r3dlog s'arrête à `Fetch MetaData Phase`, sans erreur). Cause de l'ancien
  échec non identifiée : à surveiller.
- La capture « plein écran quelconque » d'OBS prend la fenêtre plein écran au premier plan : si
  quelqu'un utilise le PC (autre jeu), c'est elle qui part dans le flux.
- Le même jour, 1 lancement sur 3 a de nouveau échoué sur « errors fetching data chunks » (à
  107 s ; même dans les lancements réussis, « Replay connection ready » n'arrive qu'à ~95 s).
  OBS continuait alors de diffuser l'écran, session toujours « streaming ». Depuis, l'agent
  surveille le jeu lancé : dès que son r3dlog signale l'échec (ou `GAMESTATE_EXIT`), ou que le
  processus a disparu passé 30 s, il coupe le stream, ferme le jeu (et sa boîte d'erreur) et
  passe la session en erreur ; l'API relais la termine et l'app affiche l'échec.

## Caméra : suivre un joueur (Replay API, essai du 2026-12-04)

- `EnableReplayApi=1` dans `Config\game.cfg` (section `[General]`, lu au lancement du jeu) ouvre
  `https://127.0.0.1:2999` (certificat auto-signé) **aussi en spectateur live**, dès le
  chargement de la partie. Sauvegarde du fichier d'origine : `game.cfg.bak-20261204-replayapi`.
- `GET /liveclientdata/playerlist` : les 10 joueurs (`team` ORDER/CHAOS, `championName`,
  `riotId`, `summonerName`). Joueur au nom masqué : `riotId` = `#`, `summonerName` = le nom du
  champion.
- `POST /replay/render` `{"selectionName": "<nom>", "cameraAttached": true}` : la caméra suit
  ce joueur (panneau du bas à gauche + position de caméra qui le suit). `<nom>` = `summonerName`
  **sans le `#tag`** (`SSO Axel`, ou `Nidalee` pour un nom masqué). Le nom complet avec tag et
  le nom de champion d'un joueur au nom visible sont acceptés (200) mais ne sélectionnent rien :
  relire `GET /replay/render` → `selectionName` pour vérifier.
- Utilisé depuis : avant chaque lancement l'agent met `EnableReplayApi=1` dans `game.cfg`, puis
  applique le joueur demandé (dans `watch`, ou la commande `follow` du service central) dès que
  la partie tourne, en retrouvant le joueur par Riot ID puis par champion (clé Data Dragon,
  comparée à `rawChampionName`) ; la session indique `following` (sélection prise) ou
  `follow_error`.
- Même essai : jeu tué volontairement → l'agent a coupé le stream et passé la session en
  erreur en 3 s, l'API a envoyé `stop`, agent de nouveau prêt.

## Amis seulement (2026-12-14, patch 16.24)

- Le jeu refuse désormais la clé de spectator-v5 : `grid spectating requires -SpectatorKey and
  -TargetPuuid`. La clé n'est donnée que dans la présence des amis (`/lol-chat/v1/friends`,
  `lol.spectatorKey`, avec `lol.gameId`).
- L'agent cherche un ami de son compte dans la partie demandée et lance
  `POST /lol-spectator/v1/spectate/launch` avec `puuid` et `spectatorKey`. Sans ami dans la
  partie, la session passe en erreur. **Chaque compte de PC agent doit être ami avec les joueurs
  regardés.**

- Fermer le jeu spectateur laisse le client en phase `Reconnect` (`Already in gameflow` au
  lancement suivant). Aucune commande de sortie trouvée : l'agent redémarre alors le client
  (`/process-control/v1/process/quit`, puis le Riot Client le relance, ~20 s), seulement après
  un spectateur qu'il a lui-même lancé.

## À vérifier sur une vraie machine

- Comportement d'OBS quand le stream démarre avant que la fenêtre du jeu existe (avec `lmw-jeu`,
  l'image doit être noire jusqu'à ce que la fenêtre de League apparaisse, puis la capture
  s'accroche : pas encore vu pendant une vraie partie regardée).

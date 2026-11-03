# lmw-agent — agent spectateur Windows

Lance le spectateur LoL via le client League local (LCU) et diffuse la partie avec OBS
(WHIP) vers MediaMTX. Interface web + API locales sur `http://127.0.0.1:8765`.

```
API / UI locale ──▶ agent ──▶ LCU  (lockfile → POST /lol-gameflow/v1/watch/launch)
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
| `spectator_host` | `spectator.{platform}.lol.pvp.net:8080` | serveur spectateur |
| `obs_ws_url` / `obs_password` | `ws://127.0.0.1:4455` / vide | obs-websocket |
| `obs_scene` | `Spectateur` | scène sélectionnée avant le stream (vide = inchangée) |
| `mediamtx_url` / `mediamtx_bearer` | `http://100.126.172.117:8889` / vide | cible WHIP `<url>/<path>/whip` (VPS : **via Tailscale uniquement**) ; jeton `agent:<mot de passe>` (sur le VPS : `MTX_AUTHINTERNALUSERS_0_PASS` dans `~/lol-mobile-watch/.env`) |
| `mediamtx_public_url` | `https://lol.upsilon-hub.com/mtx` | URL de lecture affichée (`<url>/<path>/whep`) ; vide = `mediamtx_url` |
| `stream_path` | `agent_id` | chemin MediaMTX |
| `central_url` / `enrollment_token` | vide | service central (pas encore implémenté) |

L'état on/off est mémorisé dans `state.json` à côté de la config (désactivé au premier lancement).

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

## À vérifier sur une vraie machine

- `POST /lol-gameflow/v1/watch/launch` et le format des arguments.
- Comportement d'OBS quand le stream démarre avant que la fenêtre du jeu existe.

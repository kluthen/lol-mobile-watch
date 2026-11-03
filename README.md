# Screen → mobile (OBS → MediaMTX → Vue/WebRTC)

```
OBS ──WHIP──▶ MediaMTX :8889 ──WHEP──▶ navigateur mobile (app Vue, :8090)
              (UDP 8189 pour le média WebRTC)
```

## Lancer

```bash
docker compose up -d --build        # mediamtx (réseau host) + app web (port 8090)
```

Dev de l'app : `cd web && npm install && npm run dev` → http://<ip-pc>:5173

## OBS (Paramètres → Stream)

- Service : **WHIP**
- Serveur : `http://localhost:8889/live/whip`
- Bearer token : vide

Paramètres → Sortie (mode avancé), pour une latence minimale :
- Encodeur x264 (ou matériel), débit CBR 3000–6000 kbps
- Intervalle d'images clés : **1 s**
- Preset `veryfast`, profil `baseline`/`main`, tune `zerolatency`

Source : *Capture d'écran (PipeWire)* sous Wayland. Puis « Démarrer le streaming ».

## Mobile

Ouvrir `http://<ip-pc>:8090` (même Wi-Fi, ou IP Tailscale).
Options d'URL : `?path=autre` (nom du flux), `?server=http://hote:8889`.
La vidéo démarre muette (règle d'autoplay mobile) : bouton 🔇 pour le son.

Vérifier que le flux est publié : `curl -s localhost:9997/v3/paths/list`

## Notes

- Pas d'authentification : n'importe qui sur le réseau peut publier/lire.
  À restreindre via `authInternalUsers` si exposé au-delà du LAN.
- Le pare-feu doit laisser passer TCP 8889, TCP 8090 et **UDP 8189**.

# MediaMTX — comment nos flux circulent

> **Attention** : ce document décrit le déploiement sur le VPS, **retiré depuis**. Les principes
> (WHIP, WHEP, média WebRTC, jeton) restent valables ; les adresses, non. Sur Kapsule, il y a
> plusieurs relais, choisis par l'API à chaque session : [`../k8s/README.md`](../k8s/README.md).

MediaMTX est le serveur vidéo du projet. Il **reçoit** le flux de chaque PC agent (OBS, protocole
WHIP) et le **redistribue** aux téléphones (protocole WHEP). Tout est en **WebRTC** : pas de
réencodage, environ 1 s de latence en plus des ~3 min imposées par le spectateur Riot.

Il tourne sur le VPS, dans le conteneur `lmw-mediamtx`, derrière le Caddy partagé.

> **En une phrase** : on **publie via Tailscale** (`http://100.126.172.117:8889`) avec le jeton
> `agent:<mot de passe>`, et **tout le monde lit** via `https://lol.upsilon-hub.com/mtx`.

---

## 1. Vue d'ensemble

```
                     PUBLICATION (agents)                              LECTURE (téléphones)
                     ────────────────────                              ────────────────────

 PC Windows du groupe                                                   Navigateur mobile
 OBS ──── WHIP (HTTP) ─── tailnet ───┐                    ┌──── WHEP (HTTPS) ──── lol.upsilon-hub.com/mtx
   │      jeton agent:<mdp>          │                    │                          (Caddy, certificat Let's Encrypt)
   │                                 ▼                    │
   │                       100.126.172.117:8889 ──▶  lmw-mediamtx  ◀── lmw-mediamtx:8889 ◀── Caddy
   │                       (IP Tailscale du VPS)          ▲
   │                                                      │
   └──────── média WebRTC (UDP 8189, TCP en secours) ─────┴──────── média WebRTC (UDP 8189) ───── téléphone
                                    51.210.178.153:8189 (IP publique du VPS)
```

Deux choses circulent séparément :

| | Rôle | Par où |
|---|---|---|
| **Signalisation** (WHIP / WHEP) | Une requête HTTP qui négocie la connexion (échange d'offres SDP). C'est là qu'on vérifie le jeton et l'origine. | Publication : IP Tailscale du VPS, port 8889. Lecture : `https://lol.upsilon-hub.com/mtx`. |
| **Média** (vidéo + son) | Le flux lui-même, chiffré (DTLS/SRTP), autorisé seulement pour une session négociée juste avant. | `51.210.178.153:8189` en **UDP** (TCP en secours), pour tout le monde. |

---

## 2. Les adresses à connaître

Remplace `<path>` par le nom du flux : en pratique l'`agent_id` du PC (ex. `bastienbureau`).
Lettres, chiffres, `-` et `_` uniquement.

| Usage | URL | Qui |
|---|---|---|
| Publier (OBS / agent) | `http://100.126.172.117:8889/<path>/whip` | PC **connecté à Tailscale**, avec le jeton |
| Lire (navigateur, outils) | `https://lol.upsilon-hub.com/mtx/<path>/whep` | tout le monde |
| Regarder dans l'app | `https://lol.upsilon-hub.com/?path=<path>` | tout le monde |

Le jeton de publication est `agent:<mot de passe>`. Le mot de passe n'est écrit **qu'à un seul
endroit**, le `.env` du VPS :

```bash
ssh vps 'grep ^MTX_AUTHINTERNALUSERS_0_PASS ~/lol-mobile-watch/.env'
#   MTX_AUTHINTERNALUSERS_0_PASS=xxxxxxxx   →   jeton : agent:xxxxxxxx
```

Ne le colle jamais dans git, un ticket ou une conversation partagée.

---

## 3. Qui a le droit de faire quoi

| Action | Conditions | Si ce n'est pas le cas |
|---|---|---|
| **Publier** | arriver par le port Tailscale **et** présenter le jeton `agent:<mdp>` | `401 authentication error` |
| **Lire** | aucune (il suffit de connaître le `<path>`) | `404` si personne ne publie sur ce chemin |

Vérifié le 2026-11-03 :

| Tentative de publication | Résultat |
|---|---|
| `https://lol.upsilon-hub.com/mtx/…/whip` sans jeton | 401 |
| `https://lol.upsilon-hub.com/mtx/…/whip` **avec** le bon jeton | **401** (pas par Tailscale) |
| `http://100.126.172.117:8889/…/whip` sans jeton | 401 |
| `http://100.126.172.117:8889/…/whip` avec le bon jeton | acceptée |
| `51.210.178.153:8889` (IP publique) | port fermé |

### Pourquoi « par Tailscale » se vérifie comme ça

On ne peut pas simplement autoriser les IP `100.x` de Tailscale : Docker masque l'adresse des
clients. Ce que MediaMTX voit réellement :

| Connexion | Adresse vue par MediaMTX |
|---|---|
| via le port lié à l'IP Tailscale (`100.126.172.117:8889`) | `10.0.6.1`, la passerelle du réseau `caddy_lol-mobile-watch` |
| via Caddy (`/mtx`) | `10.0.6.2`, l'adresse de Caddy |

Le port 8889 n'est publié **que** sur l'IP Tailscale du VPS, donc seul le tailnet peut l'atteindre.
L'utilisateur `agent` est autorisé uniquement depuis `10.0.6.1/32`, et MediaMTX ne fait confiance à
aucun en-tête `X-Forwarded-For` : impossible de se faire passer pour cette adresse en passant par
Caddy. La valeur `10.0.6.1/32` est recalculée par `deploy.sh` à chaque déploiement, à partir de la
passerelle réelle du réseau.

---

## 4. Configurer OBS

### Prérequis sur le PC

- **Tailscale** installé et connecté au tailnet du groupe.
- **OBS ≥ 30** (le service WHIP est apparu dans OBS 30).

### Test manuel (sans l'agent)

**Paramètres → Stream**

| Champ | Valeur |
|---|---|
| Service | `WHIP` |
| Serveur | `http://100.126.172.117:8889/<path>/whip` |
| Bearer Token | `agent:<mot de passe>` |

**Paramètres → Sortie** (mode avancé, onglet Streaming)

| Réglage | Valeur | Pourquoi |
|---|---|---|
| Encodeur | NVIDIA NVENC H.264 (ou x264) | H.264 est lu par tous les mobiles, iOS compris |
| Contrôle du débit | CBR | débit stable, pas de pics |
| Débit | 4000–6000 kbps | 4000 si des spectateurs sont en 4G |
| Intervalle d'images clés | **1 s** | le téléphone démarre la vidéo à la prochaine image clé |
| Profil | `baseline` | le plus compatible en WebRTC |
| B-frames | 0 | WebRTC ne les gère pas |
| Tuning | Faible latence (NVENC) / `zerolatency` (x264) | |

**Paramètres → Vidéo** : sortie 1280×720 à 60 i/s, ou 1920×1080 à 30 i/s.

L'audio passe automatiquement en Opus : rien à régler.

Puis **Démarrer le streaming** et ouvrir `https://lol.upsilon-hub.com/?path=<path>` sur un téléphone.

### Avec l'agent

L'agent configure lui-même le serveur WHIP d'OBS (via obs-websocket) à chaque visionnage : on ne
remplit **pas** Paramètres → Stream. Il faut :

1. Dans OBS : **Outils → Paramètres du serveur WebSocket**, activé, port `4455`, avec mot de passe ;
   et une scène `Spectateur` contenant une source **Capture de jeu**.
2. Dans `%APPDATA%\lmw-agent\config.json` :

   ```json
   {
     "agent_id": "bastienbureau",
     "obs_password": "<mot de passe WebSocket d'OBS>",
     "mediamtx_url": "http://100.126.172.117:8889",
     "mediamtx_public_url": "https://lol.upsilon-hub.com/mtx",
     "mediamtx_bearer": "agent:<mot de passe MediaMTX>"
   }
   ```

   `mediamtx_url` et `mediamtx_public_url` ont déjà ces valeurs par défaut ; `stream_path` vaut
   `agent_id` s'il est vide.

---

## 5. Ce qui est déployé

Tout est versionné dans `deploy/vps/` et copié sur le VPS dans `~/lol-mobile-watch/`.

| Fichier | Contenu |
|---|---|
| [`deploy/vps/mediamtx.yml`](../deploy/vps/mediamtx.yml) | configuration MediaMTX (sans secret) |
| [`deploy/vps/compose.yaml`](../deploy/vps/compose.yaml) | conteneur `lmw-mediamtx` (et `lmw-api`) |
| [`deploy/vps/lol-mobile-watch.caddy`](../deploy/vps/lol-mobile-watch.caddy) | route `/mtx/*` dans le Caddy partagé |
| `~/lol-mobile-watch/.env` (VPS uniquement) | les secrets et l'IP autorisée |

### `mediamtx.yml`, les réglages qui comptent

| Réglage | Valeur | Rôle |
|---|---|---|
| `rtsp`, `rtmp`, `hls`, `srt`, `moq`, `api`… | `no` | seul WebRTC est actif : moins de surface, moins de ports |
| `webrtcAddress` | `:8889` | signalisation WHIP/WHEP (jamais 8080 ni 3000 : bloqués par le pare-feu du VPS) |
| `webrtcLocalUDPAddress` / `webrtcLocalTCPAddress` | `:8189` | un seul port pour tout le média, en UDP et en TCP de secours |
| `webrtcIPsFromInterfaces` | `no` | les adresses internes du conteneur sont inutiles aux clients |
| `webrtcAdditionalHosts` | `51.210.178.153` | la seule adresse annoncée aux clients pour le média |
| `webrtcTrustedProxies` | absent | `X-Forwarded-For` ignoré (voir §3) |
| `authInternalUsers` | `agent` → `publish` ; `any` → `read` | publication protégée, lecture ouverte |

### Variables du `.env` (VPS)

| Variable | Rôle | Qui la fixe |
|---|---|---|
| `MTX_AUTHINTERNALUSERS_0_PASS` | mot de passe de publication (utilisateur `agent`) | généré une fois par `deploy.sh`, modifiable à la main |
| `MTX_AUTHINTERNALUSERS_0_IPS` | origine autorisée pour publier (`10.0.6.1/32`) | recalculé par `deploy.sh` à chaque déploiement |
| `RIOT_API` | clé Riot (pour `lmw-api`, pas MediaMTX) | à la main |

MediaMTX lit toute variable `MTX_…` comme une surcharge de son fichier de configuration :
`MTX_AUTHINTERNALUSERS_0_PASS` remplace le `pass` du premier utilisateur. Dans `mediamtx.yml`,
les valeurs de remplacement (`change-me-in-env`, `255.255.255.255/32`) ne laissent publier
personne si une variable manque.

### Conteneur `lmw-mediamtx`

- Image `bluenviron/mediamtx:1.21.3` (version fixée).
- Système de fichiers en lecture seule, aucune capacité Linux, 256 Mo maximum.
- Ports publiés : `100.126.172.117:8889/tcp` (publication, tailnet), `8189/udp` et `8189/tcp` (média, public).
- Réseau `caddy_lol-mobile-watch`, partagé uniquement avec Caddy et `lmw-api`.

### Côté Caddy

```caddy
handle_path /mtx/* {
    reverse_proxy lmw-mediamtx:8889 {
        header_down Location "^/" "/mtx/"
    }
}
```

Caddy retire le préfixe `/mtx` à l'aller. Au retour, il le remet dans l'en-tête `Location` qui
désigne la session WebRTC, pour que la fermeture de session (`DELETE`) arrive bien à MediaMTX.

---

## 6. Opérations courantes

Toutes les commandes sur le VPS se lancent depuis `~/lol-mobile-watch`, pour ne toucher que nos
conteneurs. Règles du VPS partagé : `~/README_SHARED_CADDY.md` et
[`deploy/vps/README_LOL_MOBILE_WATCH.md`](../deploy/vps/README_LOL_MOBILE_WATCH.md).

| Besoin | Commande |
|---|---|
| Voir qui publie ou lit | `ssh vps 'cd ~/lol-mobile-watch && docker compose logs --tail 50 mediamtx'` |
| Redémarrer MediaMTX seul | `ssh vps 'cd ~/lol-mobile-watch && docker compose restart mediamtx'` |
| Changer le mot de passe de publication | éditer `MTX_AUTHINTERNALUSERS_0_PASS` dans `~/lol-mobile-watch/.env`, puis `docker compose up -d mediamtx`, puis mettre à jour `mediamtx_bearer` sur **chaque** PC agent |
| Modifier `mediamtx.yml` | dans le dépôt, puis `deploy/vps/deploy.sh` |
| Redéployer tout | `deploy/vps/deploy.sh` (depuis le dépôt) |

Dans les logs, `created by 10.0.6.1` correspond à une publication via Tailscale, et
`created by 10.0.6.2` à une lecture via Caddy.

---

## 7. Vérifier que tout marche

### Test complet sans OBS

[`tools/webrtccheck`](../tools/webrtccheck/) publie un faux flux H.264 via Tailscale, le relit en
public, puis ferme les deux sessions. À lancer depuis un poste du tailnet :

```bash
export MTX_BEARER="agent:$(ssh vps "grep '^MTX_AUTHINTERNALUSERS_0_PASS=' ~/lol-mobile-watch/.env | cut -d= -f2-")"
go run ./tools/webrtccheck -path test-$(hostname)
```

Résultat attendu :

```
WHIP 201, session: http://100.126.172.117:8889/test-…/whip/<id>
publication: ICE connecté
WHEP 201, session: https://lol.upsilon-hub.com/mtx/test-…/whep/<id>
lecture: ICE connecté
lecture: piste reçue video/H264
lecture: 120 paquets RTP reçus en 4s
DELETE session lecture -> 200
DELETE session publication -> 200
OK
```

Si le DNS local ne connaît pas encore `lol.upsilon-hub.com` : `-resolve lol.upsilon-hub.com=51.210.178.153`.

### Contrôles rapides avec curl

```bash
B=https://lol.upsilon-hub.com/mtx
# publication sans jeton → 401
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/sdp' --data 'v=0' $B/x/whip
# lecture d'un flux absent → 404 (MediaMTX répond)
curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/sdp' --data 'v=0' $B/x/whep
# chemins publiés en ce moment (depuis le VPS)
ssh vps 'cd ~/lol-mobile-watch && docker compose logs --since 10m mediamtx | grep -E "is publishing|is reading"'
```

---

## 8. Dépannage

| Symptôme | Cause probable | Que faire |
|---|---|---|
| OBS : « impossible de se connecter » | le PC n'est pas sur Tailscale, ou mauvaise URL | `tailscale status` sur le PC ; vérifier `http://100.126.172.117:8889/<path>/whip` (http, pas https) |
| OBS ou agent : **401** | jeton faux ou absent, ou publication tentée via `lol.upsilon-hub.com` | jeton = `agent:` + mot de passe ; publier uniquement via l'IP Tailscale |
| Téléphone : « Aucun flux publié sur … » | personne ne publie sur ce `<path>`, ou faute de frappe | comparer le `?path=` et le chemin côté OBS ou agent |
| Téléphone : connexion OK mais **écran noir** | le média ne passe pas (UDP 8189 bloqué par le réseau du téléphone) | essayer en Wi-Fi ou 4G ; le secours TCP 8189 existe, un serveur TURN est prévu plus tard |
| La vidéo met du temps à apparaître | intervalle d'images clés trop long | régler OBS sur **1 s** |
| Image saccadée, pixellisée | débit trop élevé pour le réseau du spectateur | baisser à 4000 kbps, ou passer en 720p |
| Ça marchait, plus rien en publication après une recréation du réseau Docker | la passerelle a changé | relancer `deploy/vps/deploy.sh` (recalcule `MTX_AUTHINTERNALUSERS_0_IPS`) |

---

## 9. Limites actuelles et suite prévue

- **Lecture ouverte** : qui connaît un `<path>` peut regarder. Prévu : jetons de lecture courts
  délivrés par l'API (`authMethod: jwt` de MediaMTX).
- **Un seul mot de passe** pour tous les agents. Prévu : un identifiant par PC, délivré à
  l'inscription auprès du service central.
- **Pas de serveur TURN** : sur certains réseaux qui bloquent l'UDP et le TCP 8189, la vidéo ne
  passera pas.
- **Bande passante** : chaque spectateur consomme environ le débit d'OBS (4–6 Mbit/s) en sortie du VPS.
- **Développement local** : le `docker-compose.yml` à la racine lance un MediaMTX **sans aucune
  authentification**, à réserver au poste de développement.

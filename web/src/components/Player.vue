<script setup>
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { WhepClient, StreamOfflineError } from '../whep.js'
import { config } from '../config.js'
import { getSession, followPlayer, followTarget } from '../api.js'
import { championIcon, championKey, championName } from '../ddragon.js'

const props = defineProps({
  initialPath: { type: String, default: '' },
  // Relay session behind this stream ("Watch"): followed for its progress, and kept alive.
  sessionId: { type: String, default: '' },
  // Relay chosen for that session; wins over the settings below.
  relayUrl: { type: String, default: '' },
  // The game (participants), for choosing whom the camera follows.
  game: { type: Object, default: null },
})
const emit = defineEmits(['back'])

const params = new URLSearchParams(location.search)
const LS_KEY = 'screen-viewer:path'

// MediaMTX: the session's relay, else ?server=http://host:8889, else /config.json, else this
// host on :8889.
const server = props.relayUrl || params.get('server') || config.mediamtx_url
const path = ref(props.initialPath || params.get('path') || safeGet(LS_KEY) || 'live')

const video = ref(null)
const stage = ref(null)
const status = ref('idle') // idle | connecting | playing | offline | lost | error
const errorMsg = ref('')
const muted = ref(true)
const showUi = ref(true)

let client = null
let retryTimer = null
let hideTimer = null
let stopped = false

const whepUrl = computed(() => `${server.replace(/\/$/, '')}/${path.value}/whep`)

// --- relay session ---
const session = ref(null)
let sessionTimer = null
const sessionOver = computed(() => ['error', 'ended'].includes(session.value?.state))

async function followSession() {
  clearTimeout(sessionTimer)
  if (!props.sessionId || stopped) return
  try {
    session.value = await getSession(props.sessionId)
  } catch (e) {
    session.value = { state: 'error', error: e.status === 404 ? 'session expirée' : e.message }
  }
  if (sessionOver.value) {
    clearTimeout(retryTimer) // the stream will not come (back)
    return
  }
  // While playing, asking now and then is what keeps the session alive on the relay.
  sessionTimer = setTimeout(followSession, status.value === 'playing' ? 15000 : 3000)
}

const sessionLabel = computed(() => {
  const s = session.value
  if (!s) return ''
  return {
    pending: 'Demande envoyée au PC spectateur…',
    starting: 'Le PC spectateur lance la partie… (jusqu’à une minute)',
    error: `Échec : ${s.error || 'erreur inconnue'}`,
    ended: `Session terminée${s.error ? ' : ' + s.error : ''}`,
  }[s.state] || ''
})

const playerLabel = computed(() => ({
  idle: 'En attente',
  connecting: 'Connexion…',
  playing: 'En direct',
  offline: `Aucun flux publié sur « ${path.value} » — en attente d'OBS…`,
  lost: 'Connexion WebRTC perdue — reconnexion…',
  error: errorMsg.value || 'Erreur',
})[status.value])

const label = computed(() => (status.value !== 'playing' && sessionLabel.value) || playerLabel.value)

// --- camera: whom it follows (shared by everyone watching this game; the last tap wins) ---
const teams = computed(() => {
  const ps = props.game?.participants || []
  return [100, 200].map((id) => ({ id, players: ps.filter((p) => p.team_id === id) }))
})
const followError = ref('')

function isFollowed(p) {
  const f = session.value?.follow
  if (!f) return false
  return f.riot_id ? f.riot_id === p.riot_id : f.champion === championKey(p.champion_id)
}
// requested → the game took it ("following") or could not ("follow_error")
const followState = computed(() => {
  const s = session.value
  if (!s?.follow) return ''
  if (s.follow_error) return 'error'
  return s.following ? 'on' : 'pending'
})

async function follow(p) {
  if (!props.sessionId || sessionOver.value) return
  followError.value = ''
  try {
    session.value = await followPlayer(props.sessionId, followTarget(p, championKey(p.champion_id)))
    // Check soon whether the game took it.
    clearTimeout(sessionTimer)
    sessionTimer = setTimeout(followSession, 2000)
  } catch (e) {
    followError.value = e.message
  }
  poke()
}

function safeGet(k) { try { return localStorage.getItem(k) } catch { return null } }
function safeSet(k, v) { try { localStorage.setItem(k, v) } catch {} }

function scheduleRetry(ms = 2000) {
  clearTimeout(retryTimer)
  if (!stopped && !sessionOver.value) retryTimer = setTimeout(connect, ms)
}

async function connect() {
  clearTimeout(retryTimer)
  await client?.stop()
  status.value = 'connecting'
  client = new WhepClient(whepUrl.value, {
    onTrack: (stream) => {
      if (video.value.srcObject !== stream) video.value.srcObject = stream
    },
    onState: (s) => {
      if (s === 'connected') status.value = 'playing'
      else if (s === 'failed' || s === 'disconnected' || s === 'closed') {
        status.value = 'lost'
        scheduleRetry()
      }
    },
  })
  try {
    await client.start()
  } catch (e) {
    if (e instanceof StreamOfflineError) {
      status.value = 'offline'
    } else {
      status.value = 'error'
      errorMsg.value = e.message
    }
    scheduleRetry(3000)
  }
}

function toggleMute() {
  muted.value = !muted.value
  video.value.muted = muted.value
  if (!muted.value) video.value.play().catch(() => {})
}

async function toggleFullscreen() {
  const el = stage.value
  if (document.fullscreenElement || document.webkitFullscreenElement) {
    ;(document.exitFullscreen || document.webkitExitFullscreen).call(document)
    return
  }
  if (el.requestFullscreen) {
    await el.requestFullscreen().catch(() => {})
    screen.orientation?.lock?.('landscape').catch(() => {})
  } else if (video.value.webkitEnterFullscreen) {
    video.value.webkitEnterFullscreen() // iOS Safari
  }
}

function poke() {
  showUi.value = true
  clearTimeout(hideTimer)
  hideTimer = setTimeout(() => { if (status.value === 'playing') showUi.value = false }, 3000)
}

function changePath() {
  const p = prompt('Nom du flux (path MediaMTX)', path.value)
  if (p && p.trim()) path.value = p.trim()
}

watch(path, (p) => { safeSet(LS_KEY, p); connect() })

function onVisibility() {
  // Mobile browsers kill connections and throttle timers in background: catch up on return.
  if (document.visibilityState !== 'visible') return
  followSession()
  if (status.value !== 'playing' && !sessionOver.value) connect()
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  connect()
  followSession()
  poke()
})

onBeforeUnmount(() => {
  stopped = true
  clearTimeout(retryTimer)
  clearTimeout(hideTimer)
  clearTimeout(sessionTimer)
  document.removeEventListener('visibilitychange', onVisibility)
  client?.stop()
})
</script>

<template>
  <div ref="stage" class="stage" @click="poke">
    <video ref="video" autoplay playsinline muted />

    <div v-if="status !== 'playing'" class="overlay">
      <div class="spinner" v-if="['connecting', 'offline', 'lost'].includes(status) && !sessionOver" />
      <p>{{ label }}</p>
      <small>{{ whepUrl }}</small>
    </div>

    <div v-if="sessionId && game && !sessionOver" class="follow" :class="{ hidden: !showUi }" @click.stop="poke">
      <div v-for="t in teams" :key="t.id" class="side" :class="'t' + t.id">
        <button v-for="p in t.players" :key="p.puuid || p.riot_id + p.champion_id"
                :class="{ on: isFollowed(p), [followState]: isFollowed(p) }"
                :title="(p.riot_id || 'Joueur') + ' — ' + championName(p.champion_id)"
                @click.stop="follow(p)">
          <img v-if="championIcon(p.champion_id)" :src="championIcon(p.champion_id)" :alt="championName(p.champion_id)" />
          <span v-else>{{ championName(p.champion_id).slice(0, 2) }}</span>
        </button>
      </div>
      <small v-if="followError || session?.follow_error" class="ferr">
        Caméra : {{ followError || session.follow_error }}
      </small>
    </div>

    <div class="bar" :class="{ hidden: !showUi }">
      <span class="badge" :class="status">
        <i /> {{ status === 'playing' ? 'LIVE' : label }}
      </span>
      <button @click.stop="emit('back')" title="Retour à la recherche">‹</button>
      <span class="spacer" />
      <button @click.stop="changePath" :title="'Flux : ' + path">⚙︎ {{ path }}</button>
      <button @click.stop="connect" title="Reconnecter">⟳</button>
      <button @click.stop="toggleMute" :title="muted ? 'Activer le son' : 'Couper le son'">
        {{ muted ? '🔇' : '🔊' }}
      </button>
      <button @click.stop="toggleFullscreen" title="Plein écran">⛶</button>
    </div>
  </div>
</template>

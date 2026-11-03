<script setup>
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { WhepClient, StreamOfflineError } from '../whep.js'
import { config } from '../config.js'

const props = defineProps({ initialPath: { type: String, default: '' } })
const emit = defineEmits(['back'])

const params = new URLSearchParams(location.search)
const LS_KEY = 'screen-viewer:path'

// MediaMTX: ?server=http://host:8889, else /config.json, else this host on :8889.
const server = params.get('server') || config.mediamtx_url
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

const label = computed(() => ({
  idle: 'En attente',
  connecting: 'Connexion…',
  playing: 'En direct',
  offline: `Aucun flux publié sur « ${path.value} » — en attente d'OBS…`,
  lost: 'Connexion WebRTC perdue — reconnexion…',
  error: errorMsg.value || 'Erreur',
})[status.value])

function safeGet(k) { try { return localStorage.getItem(k) } catch { return null } }
function safeSet(k, v) { try { localStorage.setItem(k, v) } catch {} }

function scheduleRetry(ms = 2000) {
  clearTimeout(retryTimer)
  if (!stopped) retryTimer = setTimeout(connect, ms)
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
  // Mobile browsers kill connections in background; reconnect on return.
  if (document.visibilityState === 'visible' && status.value !== 'playing') connect()
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  connect()
  poke()
})

onBeforeUnmount(() => {
  stopped = true
  clearTimeout(retryTimer)
  clearTimeout(hideTimer)
  document.removeEventListener('visibilitychange', onVisibility)
  client?.stop()
})
</script>

<template>
  <div ref="stage" class="stage" @click="poke">
    <video ref="video" autoplay playsinline muted />

    <div v-if="status !== 'playing'" class="overlay">
      <div class="spinner" v-if="['connecting', 'offline', 'lost'].includes(status)" />
      <p>{{ label }}</p>
      <small>{{ whepUrl }}</small>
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

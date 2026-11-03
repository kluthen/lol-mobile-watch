<script setup>
import { ref, onMounted } from 'vue'
import Search from './components/Search.vue'
import Player from './components/Player.vue'
import { loadDataDragon } from './ddragon.js'

// ?path=xxx opens the player directly (as before).
const params = new URLSearchParams(location.search)
const view = ref(params.has('path') ? 'player' : 'search')
const streamPath = ref(params.get('path') || '')

function get(k, d) { try { return localStorage.getItem(k) ?? d } catch { return d } }

// Until the relay picks an agent, "Watch" opens the stream of the configured agent path.
function onWatch(game) {
  console.info('watch request for agent', game.watch)
  streamPath.value = get('screen-viewer:path', 'live')
  view.value = 'player'
}

onMounted(loadDataDragon)
</script>

<template>
  <Search v-if="view === 'search'" @watch="onWatch" />
  <Player v-else :initial-path="streamPath" @back="view = 'search'" />
</template>

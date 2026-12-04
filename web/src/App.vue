<script setup>
import { ref, onMounted } from 'vue'
import Search from './components/Search.vue'
import Player from './components/Player.vue'
import { loadDataDragon } from './ddragon.js'

// ?path=xxx opens the player directly on a stream, without a relay session.
const params = new URLSearchParams(location.search)
const view = ref(params.has('path') ? 'player' : 'search')
const streamPath = ref(params.get('path') || '')
const sessionId = ref('')

// "Watch" got a relay session: play its stream; the player follows the session.
function onWatch(session) {
  streamPath.value = session.stream_path
  sessionId.value = session.id
  view.value = 'player'
}

function onBack() {
  sessionId.value = ''
  view.value = 'search'
}

onMounted(loadDataDragon)
</script>

<template>
  <Search v-if="view === 'search'" @watch="onWatch" />
  <Player v-else :initial-path="streamPath" :session-id="sessionId" @back="onBack" />
</template>

<script setup>
import { computed, ref, onMounted, onBeforeUnmount } from 'vue'
import { championName, championIcon, championKey, queueName } from '../ddragon.js'
import { startWatch, followTarget } from '../api.js'

const props = defineProps({
  game: { type: Object, required: true },
  highlight: { type: String, default: '' }, // puuid of the searched player
})
const emit = defineEmits(['watch'])

const now = ref(Date.now())
let timer
onMounted(() => { timer = setInterval(() => (now.value = Date.now()), 1000) })
onBeforeUnmount(() => clearInterval(timer))

const duration = computed(() => {
  const g = props.game
  // gameStartTime is 0 while players are loading.
  const secs = g.game_start_time > 0 ? Math.max(0, Math.floor((now.value - g.game_start_time) / 1000)) : g.game_length
  if (g.game_start_time === 0 && !secs) return 'Chargement…'
  const m = Math.floor(secs / 60), s = String(secs % 60).padStart(2, '0')
  return `${m}:${s}`
})

const teams = computed(() => {
  const by = { 100: [], 200: [] }
  for (const p of props.game.participants) (by[p.team_id] ||= []).push(p)
  return [
    { id: 100, label: 'Équipe bleue', players: by[100] },
    { id: 200, label: 'Équipe rouge', players: by[200] },
  ]
})

// "Watch": the relay picks a Windows agent (or joins the stream of this game already running),
// with the camera on the searched player.
const starting = ref(false)
const watchError = ref('')
async function watchGame() {
  watchError.value = ''
  starting.value = true
  const me = props.game.participants.find((p) => p.puuid && p.puuid === props.highlight)
  const req = { ...props.game.watch }
  if (me) req.follow = followTarget(me, championKey(me.champion_id))
  try {
    emit('watch', { session: await startWatch(req), game: props.game })
  } catch (e) {
    watchError.value = e.status === 503 ? 'Aucun PC spectateur libre pour le moment, réessayez plus tard.' : e.message
  } finally {
    starting.value = false
  }
}

const watchJSON = computed(() => JSON.stringify(props.game.watch))
const copied = ref(false)
async function copyWatch() {
  try {
    await navigator.clipboard.writeText(watchJSON.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    prompt('Copier pour l’agent :', watchJSON.value)
  }
}
</script>

<template>
  <article class="game card">
    <header class="game-head">
      <div>
        <strong>{{ queueName(game.queue_id, game.game_mode) }}</strong>
        <div class="muted">{{ game.platform }} · partie {{ game.game_id }}</div>
      </div>
      <span class="clock">⏱ {{ duration }}</span>
    </header>

    <div class="teams">
      <section v-for="t in teams" :key="t.id" class="team" :class="'t' + t.id">
        <h4>{{ t.label }}</h4>
        <ul>
          <li v-for="p in t.players" :key="p.puuid || p.riot_id" :class="{ me: p.puuid && p.puuid === highlight }">
            <img v-if="championIcon(p.champion_id)" :src="championIcon(p.champion_id)" :alt="championName(p.champion_id)" loading="lazy" />
            <span v-else class="noicon" />
            <span class="who">
              <span class="name">{{ p.riot_id || (p.bot ? 'Bot' : 'Joueur') }}</span>
              <span class="champ">{{ championName(p.champion_id) }}</span>
            </span>
          </li>
        </ul>
      </section>
    </div>

    <footer class="game-actions">
      <button class="primary" :disabled="starting" @click="watchGame">{{ starting ? 'Demande…' : 'Regarder' }}</button>
      <button class="ghost" @click="copyWatch">{{ copied ? 'Copié ✓' : 'Copier pour l’agent' }}</button>
    </footer>
    <p v-if="watchError" class="alert">{{ watchError }}</p>
  </article>
</template>

<script setup>
import { ref, onMounted, watch } from 'vue'
import { findPlayer, parseRiotId } from '../api.js'
import { profileIcon } from '../ddragon.js'
import GameCard from './GameCard.vue'

const emit = defineEmits(['watch'])

const PLATFORMS = [
  ['EUW1', 'Europe Ouest'], ['EUN1', 'Europe Nord & Est'], ['TR1', 'Turquie'], ['RU', 'Russie'], ['ME1', 'Moyen-Orient'],
  ['NA1', 'Amérique du Nord'], ['BR1', 'Brésil'], ['LA1', 'Amérique latine Nord'], ['LA2', 'Amérique latine Sud'],
  ['KR', 'Corée'], ['JP1', 'Japon'], ['OC1', 'Océanie'], ['SG2', 'Singapour'], ['TW2', 'Taïwan'], ['VN2', 'Vietnam'],
]

const get = (k, d) => { try { return localStorage.getItem(k) ?? d } catch { return d } }
const set = (k, v) => { try { localStorage.setItem(k, v) } catch {} }
const getList = (k) => { try { return JSON.parse(localStorage.getItem(k)) || [] } catch { return [] } }

const platform = ref(get('lmw:platform', 'EUW1'))
const riotId = ref(get('lmw:last', ''))
const recent = ref(getList('lmw:recent'))
const loading = ref(false)
const error = ref('')
const result = ref(null)

watch(platform, (p) => set('lmw:platform', p))

async function search(id = riotId.value) {
  error.value = ''
  result.value = null
  const parsed = parseRiotId(id)
  if (!parsed) { error.value = 'Format attendu : Nom#TAG (ex. Faker#KR1)'; return }
  riotId.value = `${parsed.gameName}#${parsed.tagLine}`
  loading.value = true
  try {
    result.value = await findPlayer(platform.value, parsed.gameName, parsed.tagLine)
    set('lmw:last', riotId.value)
    recent.value = [riotId.value, ...recent.value.filter((r) => r !== riotId.value)].slice(0, 6)
    set('lmw:recent', JSON.stringify(recent.value))
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}

onMounted(() => { if (riotId.value && new URLSearchParams(location.search).has('q')) search() })
</script>

<template>
  <main class="page">
    <h1 class="brand">LoL <span>Mobile Watch</span></h1>

    <form class="card search" @submit.prevent="search()">
      <label class="field">
        <span>Riot ID</span>
        <input v-model="riotId" placeholder="Nom#TAG" autocomplete="off" autocapitalize="off"
               spellcheck="false" enterkeyhint="search" />
      </label>
      <label class="field">
        <span>Serveur</span>
        <select v-model="platform">
          <option v-for="[v, l] in PLATFORMS" :key="v" :value="v">{{ v }} — {{ l }}</option>
        </select>
      </label>
      <button class="primary" :disabled="loading">{{ loading ? 'Recherche…' : 'Rechercher' }}</button>
      <div v-if="recent.length" class="chips">
        <button v-for="r in recent" :key="r" type="button" class="chip" @click="search(r)">{{ r }}</button>
      </div>
    </form>

    <p v-if="error" class="alert">{{ error }}</p>

    <template v-if="result">
      <section class="card player">
        <img v-if="profileIcon(result.player.profile_icon_id)" :src="profileIcon(result.player.profile_icon_id)" alt="" />
        <div class="grow">
          <strong>{{ result.player.game_name }}<span class="muted">#{{ result.player.tag_line }}</span></strong>
          <div class="muted small">
            {{ result.player.platform }}<template v-if="result.player.summoner_level"> · niveau {{ result.player.summoner_level }}</template>
          </div>
        </div>
        <span class="status" :class="{ live: result.in_game }">
          <i /> {{ result.in_game ? 'En partie' : 'Pas en partie' }}
        </span>
      </section>

      <GameCard v-if="result.game" :game="result.game" :highlight="result.player.puuid" @watch="emit('watch', $event)" />
      <p v-else class="muted center">
        Aucune partie en cours. <button class="link" @click="search()">Rafraîchir</button>
      </p>
    </template>
  </main>
</template>

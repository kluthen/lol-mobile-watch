// Data Dragon (Riot's public static data CDN, no key): champion names and icons.
// Failure is non-fatal: the UI falls back to champion ids.
import { ref } from 'vue'

const CDN = 'https://ddragon.leagueoflegends.com'
const LS_KEY = 'ddragon:champions:v1'

export const ddVersion = ref('')
export const champions = ref({}) // key (numeric id as string) → { id, name }

let loading = null

function loadCache() {
  try {
    const c = JSON.parse(localStorage.getItem(LS_KEY))
    if (c?.version && c?.champions) {
      ddVersion.value = c.version
      champions.value = c.champions
    }
  } catch {}
}

export function loadDataDragon() {
  if (loading) return loading
  loadCache()
  loading = (async () => {
    try {
      const versions = await (await fetch(`${CDN}/api/versions.json`)).json()
      const v = versions[0]
      if (v === ddVersion.value && Object.keys(champions.value).length) return
      const data = (await (await fetch(`${CDN}/cdn/${v}/data/fr_FR/champion.json`)).json()).data
      const map = {}
      for (const c of Object.values(data)) map[c.key] = { id: c.id, name: c.name }
      ddVersion.value = v
      champions.value = map
      try { localStorage.setItem(LS_KEY, JSON.stringify({ version: v, champions: map })) } catch {}
    } catch {
      // offline or blocked: keep cache / ids
    }
  })()
  return loading
}

export function championName(id) {
  return champions.value[String(id)]?.name || `Champion ${id}`
}

// Data Dragon champion id ("MonkeyKing" for Wukong): how the game names it internally.
export function championKey(id) {
  return champions.value[String(id)]?.id || ''
}

export function championIcon(id) {
  const c = champions.value[String(id)]
  return c && ddVersion.value ? `${CDN}/cdn/${ddVersion.value}/img/champion/${c.id}.png` : ''
}

export function profileIcon(id) {
  return id && ddVersion.value ? `${CDN}/cdn/${ddVersion.value}/img/profileicon/${id}.png` : ''
}

const QUEUES = {
  0: 'Partie personnalisée', 400: 'Normale (draft)', 420: 'Classée Solo/Duo', 430: 'Normale (aveugle)',
  440: 'Classée Flex', 450: 'ARAM', 490: 'Partie rapide', 700: 'Clash', 900: 'URF', 1700: 'Arena',
  1900: 'URF', 830: 'Coop vs IA', 840: 'Coop vs IA', 850: 'Coop vs IA',
}

export function queueName(queueId, gameMode) {
  return QUEUES[queueId] || gameMode || `File ${queueId}`
}

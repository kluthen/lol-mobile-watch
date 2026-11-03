// Relay API calls (served under /api by the same origin: Vite proxy in dev, nginx in prod).

async function request(path) {
  let res
  try {
    res = await fetch(path, { headers: { Accept: 'application/json' } })
  } catch {
    throw new Error('API injoignable')
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(data?.error || `Erreur HTTP ${res.status}`)
  return data
}

// riotId: "Nom#TAG"
export function parseRiotId(riotId) {
  const i = riotId.lastIndexOf('#')
  if (i < 0) return null
  const gameName = riotId.slice(0, i).trim()
  const tagLine = riotId.slice(i + 1).trim()
  return gameName && tagLine ? { gameName, tagLine } : null
}

export function findPlayer(platform, gameName, tagLine) {
  const p = encodeURIComponent
  return request(`/api/players/${p(platform)}/${p(gameName)}/${p(tagLine)}`)
}

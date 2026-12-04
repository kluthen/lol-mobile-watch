// Relay API calls (served under /api by the same origin: Vite proxy in dev, nginx in prod).

async function request(path, { method = 'GET', body } = {}) {
  let res
  try {
    res = await fetch(path, {
      method,
      headers: { Accept: 'application/json', ...(body && { 'Content-Type': 'application/json' }) },
      body: body && JSON.stringify(body),
    })
  } catch {
    throw new Error('API injoignable')
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err = new Error(data?.error || `Erreur HTTP ${res.status}`)
    err.status = res.status
    throw err
  }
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

// Asks the relay for a stream of this game (game.watch): joins the session already running
// for it, or has a free Windows agent start one. Returns the session ({id, stream_path, state…}).
export function startWatch(watch) {
  return request('/api/watch', { method: 'POST', body: watch })
}

// A participant as a camera target for the relay.
export function followTarget(participant, championKey) {
  const t = {}
  if (participant.riot_id) t.riot_id = participant.riot_id
  if (championKey) t.champion = championKey
  return t
}

// Points the session's camera at a player (shared stream: the last request wins).
export function followPlayer(id, target) {
  return request(`/api/sessions/${encodeURIComponent(id)}/follow`, { method: 'POST', body: target })
}

// Session progress; calling it also tells the relay someone is still watching.
export function getSession(id) {
  return request(`/api/sessions/${encodeURIComponent(id)}`)
}

// {online, ready}: Windows agents connected, and free for a new game.
export function agentAvailability() {
  return request('/api/agents')
}

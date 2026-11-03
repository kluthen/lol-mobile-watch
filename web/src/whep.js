// Minimal WHEP client (WebRTC-HTTP Egress Protocol) for MediaMTX.
// Non-trickle: we wait for ICE gathering, then POST a full offer.

export class StreamOfflineError extends Error {}

function waitIceGathering(pc, timeoutMs = 2000) {
  if (pc.iceGatheringState === 'complete') return Promise.resolve()
  return new Promise((resolve) => {
    const done = () => {
      pc.removeEventListener('icegatheringstatechange', check)
      clearTimeout(timer)
      resolve()
    }
    const check = () => pc.iceGatheringState === 'complete' && done()
    const timer = setTimeout(done, timeoutMs)
    pc.addEventListener('icegatheringstatechange', check)
  })
}

export class WhepClient {
  constructor(url, { onTrack, onState } = {}) {
    this.url = url
    this.onTrack = onTrack
    this.onState = onState
    this.pc = null
    this.sessionUrl = null
  }

  async start() {
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' })
    this.pc = pc
    pc.addTransceiver('video', { direction: 'recvonly' })
    pc.addTransceiver('audio', { direction: 'recvonly' })
    pc.ontrack = (e) => this.onTrack?.(e.streams[0] ?? new MediaStream([e.track]))
    pc.onconnectionstatechange = () => this.onState?.(pc.connectionState)

    await pc.setLocalDescription(await pc.createOffer())
    await waitIceGathering(pc)

    const res = await fetch(this.url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/sdp' },
      body: pc.localDescription.sdp,
    })
    if (res.status === 404) throw new StreamOfflineError('Stream offline')
    if (res.status !== 201) throw new Error(`WHEP ${res.status}: ${await res.text()}`)

    const loc = res.headers.get('Location')
    if (loc) this.sessionUrl = new URL(loc, this.url).toString()

    await pc.setRemoteDescription({ type: 'answer', sdp: await res.text() })
  }

  async stop() {
    const { pc, sessionUrl } = this
    this.pc = null
    this.sessionUrl = null
    if (pc) {
      pc.ontrack = pc.onconnectionstatechange = null
      pc.close()
    }
    if (sessionUrl) fetch(sessionUrl, { method: 'DELETE' }).catch(() => {})
  }
}

// Runtime config, read from /config.json when the host provides one (VPS, k8s ConfigMap).
// Without it (local compose, Vite dev), MediaMTX is assumed on the page's host, port 8889.
export const config = {
  mediamtx_url: `${location.protocol}//${location.hostname}:8889`,
}

export async function loadConfig() {
  try {
    const res = await fetch('/config.json', { cache: 'no-store' })
    if (res.ok && (res.headers.get('content-type') || '').includes('json')) {
      Object.assign(config, await res.json())
    }
  } catch {}
}

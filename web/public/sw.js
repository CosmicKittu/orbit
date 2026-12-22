// Keeps the last seen pages and answers, so Orbit opens even when its service
// is stopped. The network always wins when it responds.
const CACHE = "orbit-v1"

self.addEventListener("install", () => self.skipWaiting())
self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      for (const key of await caches.keys()) if (key !== CACHE) await caches.delete(key)
      await self.clients.claim()
    })()
  )
})

self.addEventListener("fetch", (event) => {
  const { request } = event
  const url = new URL(request.url)
  if (request.method !== "GET" || url.origin !== location.origin) return
  // A stale health check or export would be misleading.
  if (url.pathname.startsWith("/api/")) return
  const fixed = url.pathname.startsWith("/_next/static/")
  event.respondWith(fixed ? cacheFirst(request) : networkFirst(request))
})

async function cacheFirst(request) {
  const cache = await caches.open(CACHE)
  const hit = await cache.match(request)
  if (hit) return hit
  const res = await fetch(request)
  if (res.ok) await cache.put(request, res.clone())
  return res
}

async function networkFirst(request) {
  const cache = await caches.open(CACHE)
  try {
    const res = await fetch(request)
    if (res.ok) await cache.put(request, res.clone())
    return res
  } catch (error) {
    const hit = await cache.match(request, { ignoreSearch: true })
    if (hit) return hit
    if (request.mode === "navigate") {
      const home = await cache.match("/")
      if (home) return home
    }
    throw error
  }
}

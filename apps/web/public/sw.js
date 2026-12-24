const CACHE_NAME = 'oasis-shell-v11';
const MAX_CACHE_ENTRIES = 80;

self.addEventListener('install', () => {
  self.skipWaiting();
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))),
      )
      .then(() => self.clients.claim()),
  );
});

async function trimCache(cache) {
  const keys = await cache.keys();
  if (keys.length <= MAX_CACHE_ENTRIES) return;
  const excess = keys.length - MAX_CACHE_ENTRIES;
  for (let i = 0; i < excess; i++) {
    await cache.delete(keys[i]);
  }
}

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Never intercept backend APIs, downloads, MCP, install script, or the SW itself.
  if (
    url.pathname.startsWith('/api/') ||
    url.pathname.startsWith('/downloads/') ||
    url.pathname === '/mcp' ||
    url.pathname.startsWith('/mcp/') ||
    url.pathname === '/install.sh' ||
    url.pathname === '/sw.js'
  ) {
    return;
  }

  // Immutable hashed assets, self-hosted coin logos, and brand SVGs: Cache-First.
  if (
    url.pathname.startsWith('/assets/') ||
    url.pathname.startsWith('/coins/') ||
    (url.pathname.startsWith('/oasis-') && url.pathname.endsWith('.svg'))
  ) {
    event.respondWith(
      caches.open(CACHE_NAME).then(async (cache) => {
        const hit = await cache.match(req);
        if (hit) return hit;
        const resp = await fetch(req);
        if (resp && resp.status === 200 && !(resp.headers.get('content-type') || '').includes('text/html')) {
          cache.put(req, resp.clone()).then(() => trimCache(cache)).catch(() => undefined);
        }
        return resp;
      }),
    );
    return;
  }

  // Navigation shell (/ and SPA routes): Stale-While-Revalidate.
  if (req.mode === 'navigate' || url.pathname === '/') {
    const shellReq = new Request('/', { credentials: 'same-origin' });
    event.respondWith(
      caches.open(CACHE_NAME).then(async (cache) => {
        const cached = await cache.match(shellReq);
        const networkPromise = fetch(req)
          .then((resp) => {
            if (resp && resp.status === 200 && (resp.headers.get('content-type') || '').includes('text/html')) {
              cache.put(shellReq, resp.clone()).catch(() => undefined);
            }
            return resp;
          })
          .catch(() => null);

        if (cached) {
          event.waitUntil(networkPromise);
          return cached;
        }
        const net = await networkPromise;
        return net || Response.error();
      }),
    );
  }
});

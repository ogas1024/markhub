// MarkHub lightweight PWA service worker.
// Security invariant (F-AUTH-4): NEVER cache /api/*, /mcp, /healthz, or authenticated responses.
const CACHE_NAME = "markhub-shell-v1";
const SHELL_ASSETS = [
  "/manifest.webmanifest",
  "/icons/icon.svg",
  "/icons/icon-192.png",
  "/icons/icon-512.png",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) => cache.addAll(SHELL_ASSETS))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.method !== "GET") return;

  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;

  // Strictly bypass cache for API, MCP, thumbnails, and health checks.
  if (
    url.pathname.startsWith("/api/") ||
    url.pathname === "/api" ||
    url.pathname === "/mcp" ||
    url.pathname === "/healthz"
  ) {
    return;
  }

  // Immutable Vite hashed assets and static icons: cache-first with network backfill.
  if (
    url.pathname.startsWith("/assets/") ||
    url.pathname.startsWith("/icons/") ||
    url.pathname === "/manifest.webmanifest"
  ) {
    event.respondWith(
      caches.open(CACHE_NAME).then(async (cache) => {
        const cached = await cache.match(request);
        if (cached) {
          if (url.pathname === "/manifest.webmanifest") {
            event.waitUntil(
              fetch(request)
                .then((fresh) => {
                  if (fresh.ok) return cache.put(request, fresh.clone());
                })
                .catch(() => undefined),
            );
          }
          return cached;
        }
        const response = await fetch(request);
        if (response.ok) {
          await cache.put(request, response.clone());
        }
        return response;
      }),
    );
    return;
  }

  // HTML navigations: network-first (never store potentially auth-sensitive HTML).
  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request).catch(
        () =>
          new Response(
            '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Offline</title><style>body{font-family:system-ui,sans-serif;display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0;background:#fafafa;color:#27272a}main{max-width:340px;padding:24px;border:1px solid #e4e4e7;border-radius:12px;background:#fff;text-align:center}h1{font-size:15px;margin:0 0 8px}p{font-size:13px;color:#71717a;margin:0}</style></head><body><main><h1>当前处于离线状态</h1><p>请恢复网络连接后重试。</p></main></body></html>',
            { status: 503, headers: { "Content-Type": "text/html; charset=utf-8" } },
          ),
      ),
    );
  }
});

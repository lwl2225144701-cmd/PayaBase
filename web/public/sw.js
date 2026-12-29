// PayaBase minimal Service Worker for standalone PWA installability.
// Explicitly bypasses /api/*, /health, non-GET requests, and SSE streams.
self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Never intercept or cache API calls, health checks, or SSE streams.
  if (url.pathname.startsWith("/api/") || url.pathname === "/health") return;
  const accept = req.headers.get("accept") || "";
  if (accept.includes("text/event-stream")) return;

  // Network-only passthrough keeps standalone window installable without stale caches.
  event.respondWith(fetch(req));
});

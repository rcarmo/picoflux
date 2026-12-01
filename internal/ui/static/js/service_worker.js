
// Incrementing OFFLINE_VERSION will kick off the install event and force
// previously cached resources to be updated from the network.
const OFFLINE_VERSION = 2;
const CACHE_NAME = "offline-" + OFFLINE_VERSION;

async function refreshOfflineFallback() {
    const cache = await caches.open(CACHE_NAME);
    // Bypass the HTTP cache because the user's theme is rendered into /offline.
    await cache.add(new Request(OFFLINE_URL, { cache: "reload", credentials: "same-origin" }));
}

self.addEventListener("install", (event) => {
    event.waitUntil(refreshOfflineFallback());

    // Force the waiting service worker to become the active service worker.
    self.skipWaiting();
});

self.addEventListener("activate", event => {
    event.waitUntil((async () => {
        const names = await caches.keys();
        await Promise.all(names.filter(name => name.startsWith("offline-") && name !== CACHE_NAME).map(name => caches.delete(name)));
        await self.clients.claim();
    })());
});

self.addEventListener("message", (event) => {
    if (event.data?.type !== "REFRESH_OFFLINE") return;
    event.waitUntil((async () => {
        await refreshOfflineFallback();
        event.ports[0]?.postMessage({type: "OFFLINE_REFRESHED"});
    })());
});

self.addEventListener("fetch", (event) => {
    if (navigator.onLine === false && event.request.mode === "navigate") {
        event.respondWith((async () => {
            const cache = await caches.open(CACHE_NAME);
            return await cache.match(OFFLINE_URL);
        })());
    }
});

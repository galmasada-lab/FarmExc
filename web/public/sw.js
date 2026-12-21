/*
 * FarmExc offline worker. Pages: network first, the last copy when offline. Built assets
 * (/_next/static/, fonts, icons) never change under the same name: cache first. API calls,
 * other sites and anything but GET are never touched, so prices and deals are always live.
 */
const CACHE = "farmexc-v1";
const START = [
  "/",
  "/farmers/",
  "/board/",
  "/markets/official/",
  "/manifest.webmanifest",
  "/icons/icon-192.png",
];

self.addEventListener("install", (e) => {
  e.waitUntil(
    caches
      .open(CACHE)
      .then((c) => c.addAll(START))
      .catch(() => undefined)
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys.filter((k) => k !== CACHE).map((k) => caches.delete(k)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

const immutable = (p) =>
  p.startsWith("/_next/static/") ||
  p.startsWith("/icons/") ||
  /\.(woff2?|svg|png)$/.test(p);

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || url.pathname.startsWith("/api/"))
    return;

  if (immutable(url.pathname)) {
    e.respondWith(
      caches.match(req).then(
        (hit) =>
          hit ||
          fetch(req).then((res) => {
            if (res.ok) {
              const copy = res.clone();
              caches.open(CACHE).then((c) => c.put(req, copy));
            }
            return res;
          }),
      ),
    );
    return;
  }

  if (req.mode === "navigate") {
    e.respondWith(
      fetch(req)
        .then((res) => {
          if (res.ok) {
            const copy = res.clone();
            caches.open(CACHE).then((c) => c.put(req, copy));
          }
          return res;
        })
        .catch(() =>
          caches
            .match(req)
            .then((hit) => hit || caches.match("/farmers/"))
            .then((hit) => hit || Response.error()),
        ),
    );
  }
});

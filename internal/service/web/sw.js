// The site's service worker (Core 0.123.0), which lets a browser install the
// site as an app (with /manifest.webmanifest).
//
// It keeps nothing: no page, file or answer of the site is ever stored, so
// nothing private stays on the device and nothing can go stale. It only
// steps in when opening a page fails because the device is offline, and
// shows a short page saying so instead of the browser's error.

const OFFLINE_PAGE = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Offline</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, sans-serif; }
  body { margin: 0; min-height: 100vh; display: grid; place-items: center; text-align: center; padding: 24px; box-sizing: border-box; }
  h1 { font-size: 1.4rem; margin: 0 0 8px; }
  p { margin: 0 0 16px; opacity: .8; }
  a { color: inherit; font-weight: 600; }
</style>
</head>
<body>
<main>
  <h1>You're offline</h1>
  <p>This page needs a connection. It opens again as soon as you're back online.</p>
  <p><a href="">Try again</a></p>
</main>
</body>
</html>`;

self.addEventListener('install', () => self.skipWaiting());

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    // Pages load as fast as without a worker: the browser starts the request while the worker wakes.
    if (self.registration.navigationPreload) await self.registration.navigationPreload.enable();
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', event => {
  const request = event.request;
  // Only opening a page; everything else (the API, files, pictures, scripts) goes to the network untouched.
  if (request.mode !== 'navigate' || request.method !== 'GET') return;
  event.respondWith((async () => {
    try {
      const preloaded = await event.preloadResponse;
      if (preloaded) return preloaded;
      return await fetch(request);
    } catch {
      return new Response(OFFLINE_PAGE, {
        status: 503,
        headers: {
          'Content-Type': 'text/html; charset=utf-8',
          'Cache-Control': 'no-store',
          'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'",
        },
      });
    }
  })());
});

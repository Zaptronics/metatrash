# Core 0.125.0: install the site as an app

Prepared 2026-12-07 by Claude (thread "Fix back button and make Collumii installable"). Tier: Core (an installable
site is what anyone running their own instance wants too; the brand's icons and colours come from the edition).
Built on Core 0.122.0 (a039321, branch backnav); goes with Slate Viewer 0.75.0 (browser Back/Forward). In Company
0.96.112, after Core 0.123.0 (live editing) and 0.124.0 (rename release 1).

- `internal/service/app_install.go` (new): `serveInstall`, before `serveAsset` in the public dispatcher (`http.go`).
  - `/manifest.webmanifest` (`application/manifest+json`, 1 hour cache): `id`, `start_url`, `scope` = basePath + `/`,
    `name`/`short_name` = brand name, `description` = home description, `display: standalone`, `theme_color`,
    `background_color`, icons `/assets/app-icon-192.png`, `/assets/app-icon-512.png` and, when the brand has one,
    `/assets/app-icon-maskable.png` (`purpose: maskable`).
  - `/sw.js` (`text/javascript`, `no-cache`, at the top so its scope is the whole site).
  - Icons: the brand's, else Core's `web/app-icon-192.png` / `web/app-icon-512.png` (Slate Viewer's app icon).
- `internal/service/web/sw.js` (new): no Cache API, no storage. Navigation preload on; for GET page loads it returns
  the network answer and only on a network failure a built-in "You're offline / Try again" page (503, its own CSP).
  Every other request (API, files, assets, POSTs) is not touched. To switch it off later, serve a sw.js that calls
  `self.registration.unregister()`.
- `internal/service/web/app-start.js`: registers `/sw.js` (scope `/`) after load, where the browser has service
  workers.
- `internal/service/app_http.go`: the app page links the manifest and adds `theme-color`, `mobile-web-app-capable`,
  `apple-mobile-web-app-capable`, `apple-mobile-web-app-title`; `appCSP` adds `manifest-src 'self'` (without it the
  page's `default-src 'none'` blocks the manifest). Workers stay under `script-src 'self'`; no `worker-src`.
- `extension/brand.go` + `internal/service/brand.go`: Brand `AppIcon192`, `AppIcon512`, `MaskableIcon`, `ThemeColor`,
  `BackgroundColor`, validated (PNG, at most 256 KiB; #rrggbb).

**Config / database**: none. Apache must pass `/manifest.webmanifest` and `/sw.js` to the service like every other
path (it does: the vhost proxies everything).

**Tested** (cloud): `go test ./...` all pass (internal/service without MariaDB). With a local server built from this
plus Viewer 0.74.0's (now 0.75.0) website build (MariaDB for the site API): Chrome loads the manifest (no CSP error), registers the
service worker with scope `/` and it becomes active; `curl` shows the manifest and the `sw.js` headers.

**Checks after release** (on the server):

```bash
curl -s https://collumii.com/manifest.webmanifest | python3 -B -m json.tool
curl -sI https://collumii.com/sw.js | grep -i -E 'content-type|cache-control'
curl -s -o /dev/null -w '%{http_code} %{content_type}\n' https://collumii.com/assets/app-icon-512.png
curl -s https://collumii.com/ | grep -E 'rel="manifest"|theme-color'
```

In Chrome: DevTools → Application → Manifest shows no errors and "Installable"; the address bar offers Install.

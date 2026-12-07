package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"metatrash.com/metatrash/extension"
)

// The site can be installed as an app (0.123.0): every app page links the
// manifest, which names the site, its icons and colours, and the service
// worker is at the top of the site and keeps nothing.
func TestInstallableApp(t *testing.T) {
	get := func(h *httpAdapter, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		if !h.serveInstall(w, httptest.NewRequest("GET", "https://metatrash.com"+path, nil)) {
			t.Fatalf("%s not answered", path)
		}
		return w
	}
	manifest := func(h *httpAdapter) map[string]any {
		w := get(h, "/manifest.webmanifest")
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/manifest+json" {
			t.Fatalf("manifest: %d %q", w.Code, w.Header().Get("Content-Type"))
		}
		var m map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	core := &httpAdapter{service: &Service{}}
	m := manifest(core)
	for key, want := range map[string]any{"name": "Metatrash", "short_name": "Metatrash", "start_url": "/", "scope": "/", "id": "/", "display": "standalone", "theme_color": coreThemeColor, "background_color": coreBackgroundColor, "description": siteHomeDescription} {
		if m[key] != want {
			t.Errorf("Core manifest %s = %v, want %v", key, m[key], want)
		}
	}
	icons, _ := m["icons"].([]any)
	if len(icons) != 2 {
		t.Fatalf("Core icons: %v", icons)
	}
	for _, size := range []string{"192", "512"} {
		w := get(core, "/assets/app-icon-"+size+".png")
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
			t.Errorf("Core icon %s: %d", size, w.Code)
		}
	}
	if w := get(core, "/assets/app-icon-maskable.png"); w.Code != 404 {
		t.Errorf("Core maskable icon: %d, want 404", w.Code)
	}

	sw := get(core, "/sw.js")
	if sw.Code != 200 || sw.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || sw.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js: %d %q %q", sw.Code, sw.Header().Get("Content-Type"), sw.Header().Get("Cache-Control"))
	}
	// The worker must never store the site's pages or answers.
	for _, banned := range []string{"caches.", "cache.put", "indexedDB", "localStorage"} {
		if strings.Contains(sw.Body.String(), banned) {
			t.Errorf("sw.js uses %s", banned)
		}
	}
	w := httptest.NewRecorder()
	core.serveInstall(w, httptest.NewRequest("POST", "https://metatrash.com/sw.js", nil))
	if w.Code != 405 {
		t.Errorf("POST sw.js: %d", w.Code)
	}
	if core.serveInstall(httptest.NewRecorder(), httptest.NewRequest("GET", "https://metatrash.com/assets/slate.js", nil)) {
		t.Error("serveInstall answered slate.js")
	}

	branded := &httpAdapter{service: &Service{brand: &extension.Brand{Name: "Collumii", Description: "People and agents.",
		AppIcon192: []byte("\x89PNG 192"), AppIcon512: []byte("\x89PNG 512"), MaskableIcon: []byte("\x89PNG m"),
		ThemeColor: "#147D78", BackgroundColor: "#F7F4ED"}}, basePath: "/site"}
	m = manifest(branded)
	for key, want := range map[string]any{"name": "Collumii", "start_url": "/site/", "scope": "/site/", "theme_color": "#147D78", "background_color": "#F7F4ED", "description": "People and agents."} {
		if m[key] != want {
			t.Errorf("branded manifest %s = %v, want %v", key, m[key], want)
		}
	}
	icons, _ = m["icons"].([]any)
	if len(icons) != 3 || icons[2].(map[string]any)["purpose"] != "maskable" || icons[2].(map[string]any)["src"] != "/site/assets/app-icon-maskable.png" {
		t.Fatalf("branded icons: %v", icons)
	}
	for path, want := range map[string]string{"/assets/app-icon-192.png": "\x89PNG 192", "/assets/app-icon-512.png": "\x89PNG 512", "/assets/app-icon-maskable.png": "\x89PNG m"} {
		if w := get(branded, path); w.Code != 200 || w.Body.String() != want {
			t.Errorf("branded %s: %d %q", path, w.Code, w.Body.String())
		}
	}

	page := httptest.NewRecorder()
	branded.writeAppPage(page, &appBuild{Entry: "assets/main.js"}, appPage{Space: "public", File: "about.md", Title: "about.md", Address: "/spaces/public/"})
	for _, want := range []string{`<link rel="manifest" href="/site/manifest.webmanifest">`, `<meta name="theme-color" content="#147D78">`, `<meta name="apple-mobile-web-app-title" content="Collumii">`} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("app page lacks %q", want)
		}
	}
	if !strings.Contains(page.Header().Get("Content-Security-Policy"), "manifest-src 'self'") {
		t.Errorf("app page CSP blocks the manifest: %s", page.Header().Get("Content-Security-Policy"))
	}
	if !strings.Contains(string(appStartJS), "serviceWorker.register(") {
		t.Error("app-start.js doesn't register the service worker")
	}
}

package service

import (
	_ "embed"
	"encoding/json"
	"net/http"
)

// Installing the site as an app (Core 0.123.0). A browser offers to install
// a site that names itself in a web app manifest and has a service worker:
// phones put it on the home screen and open it full screen, computers open
// it in a window of its own. The manifest is /manifest.webmanifest, linked
// from every app page; the service worker is /sw.js, registered by
// app-start.js. The worker keeps nothing (web/sw.js): it only shows a short
// "you're offline" page when a page can't be opened.
//
// An edition's Brand gives the name, icons and colours; Core uses its own.

//go:embed web/sw.js
var serviceWorkerJS []byte

// Core's app icons (Slate Viewer's app icon), 192 and 512 px.
var (
	//go:embed web/app-icon-192.png
	appIcon192PNG []byte
	//go:embed web/app-icon-512.png
	appIcon512PNG []byte
)

// Core's installed-app colours: a plain light title bar and splash screen.
const (
	coreThemeColor      = "#ffffff"
	coreBackgroundColor = "#ffffff"
)

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

// appManifestJSON is the site's web app manifest. It opens at the home
// page, which goes on to the place the person was last (site.ts), and
// covers the whole site.
func (h *httpAdapter) appManifestJSON() []byte {
	base := h.basePath + "/"
	name := h.service.brandName()
	theme, background := coreThemeColor, coreBackgroundColor
	icons := []manifestIcon{
		{Src: h.basePath + "/assets/app-icon-192.png", Sizes: "192x192", Type: "image/png", Purpose: "any"},
		{Src: h.basePath + "/assets/app-icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "any"},
	}
	if b := h.service.brand; b != nil {
		if b.ThemeColor != "" {
			theme = b.ThemeColor
		}
		if b.BackgroundColor != "" {
			background = b.BackgroundColor
		}
		if len(b.MaskableIcon) > 0 {
			icons = append(icons, manifestIcon{Src: h.basePath + "/assets/app-icon-maskable.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"})
		}
	}
	data, _ := json.MarshalIndent(map[string]any{
		"id":               base,
		"name":             name,
		"short_name":       name,
		"description":      h.homeDescription(),
		"start_url":        base,
		"scope":            base,
		"display":          "standalone",
		"theme_color":      theme,
		"background_color": background,
		"icons":            icons,
	}, "", "  ")
	return data
}

// themeColor is the installed app's title bar colour, for the app page's
// <meta name="theme-color">.
func (h *httpAdapter) themeColor() string {
	if b := h.service.brand; b != nil && b.ThemeColor != "" {
		return b.ThemeColor
	}
	return coreThemeColor
}

// serveInstall answers the manifest, the service worker and the app icons.
func (h *httpAdapter) serveInstall(w http.ResponseWriter, r *http.Request) bool {
	var data []byte
	var kind string
	b := h.service.brand
	switch r.URL.Path {
	case "/manifest.webmanifest":
		data, kind = h.appManifestJSON(), "application/manifest+json"
		w.Header().Set("Cache-Control", "public, max-age=3600")
	case "/sw.js":
		// At the top of the site, so it may look after every page. Browsers
		// check it for a new version on each visit when it isn't cached.
		data, kind = serviceWorkerJS, "text/javascript; charset=utf-8"
		w.Header().Set("Cache-Control", "no-cache")
	case "/assets/app-icon-192.png":
		data, kind = appIcon192PNG, "image/png"
		if b != nil && len(b.AppIcon192) > 0 {
			data = b.AppIcon192
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
	case "/assets/app-icon-512.png":
		data, kind = appIcon512PNG, "image/png"
		if b != nil && len(b.AppIcon512) > 0 {
			data = b.AppIcon512
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
	case "/assets/app-icon-maskable.png":
		if b == nil || len(b.MaskableIcon) == 0 {
			sendError(w, missing())
			return true
		}
		data, kind = b.MaskableIcon, "image/png"
		w.Header().Set("Cache-Control", "public, max-age=86400")
	default:
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		sendError(w, problem(405, "invalid_request", "Use GET or HEAD."))
		return true
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

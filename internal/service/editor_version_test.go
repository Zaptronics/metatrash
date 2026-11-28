package service

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"metatrash.com/metatrash"
)

// 0.106.0 (small ideas item 15): the app page links slate.js and slate.css
// with ?v=<hash>; that address may be cached for a year, any other is
// checked again each time and can answer 304.
func TestSlateVersionedAddresses(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), "../../config/spaces.example.json", "", filepath.Join(dir, "data"), metatrash.SpaceAGENTS)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		r.RemoteAddr = "127.0.0.1:12345"
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	adapter := &httpAdapter{service: s}
	page := httptest.NewRecorder()
	adapter.writeAppPage(page, &appBuild{Entry: "assets/main.js"}, appPage{Space: "public", File: "about.md", Title: "about.md", Address: "/spaces/public/"})
	body := page.Body.String()
	for name, data := range map[string][]byte{"slate.js": slateJS, "slate.css": slateCSS} {
		hash := editorVersion(data)
		if len(hash) != 16 {
			t.Fatalf("%s hash %q", name, hash)
		}
		address := "/assets/" + name + "?v=" + hash
		if !strings.Contains(body, address) {
			t.Fatalf("app page lacks %s:\n%s", address, body)
		}
		w := get(address)
		if w.Code != 200 || w.Body.Len() != len(data) || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Header().Get("ETag") != `"`+hash+`"` {
			t.Fatalf("%s: %d %d bytes %q %q", address, w.Code, w.Body.Len(), w.Header().Get("Cache-Control"), w.Header().Get("ETag"))
		}
		for _, other := range []string{"/assets/" + name, "/assets/" + name + "?v=0123456789abcdef"} {
			w := get(other)
			if w.Code != 200 || w.Body.Len() != len(data) || w.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("%s: %d %q", other, w.Code, w.Header().Get("Cache-Control"))
			}
		}
		if w := get("/assets/"+name, "If-None-Match", `"`+hash+`"`); w.Code != 304 || w.Body.Len() != 0 {
			t.Fatalf("%s If-None-Match: %d %d bytes", name, w.Code, w.Body.Len())
		}
		if w := get("/assets/"+name, "If-None-Match", `"old"`); w.Code != 200 {
			t.Fatalf("%s old ETag: %d", name, w.Code)
		}
		if editorVersion(data) != hash {
			t.Fatalf("%s hash changed", name)
		}
	}
	if editorVersion(nil) != "" {
		t.Fatal("no file has a version")
	}
	if strings.Contains(body, `slate.js"`) || strings.Contains(body, `slate.css"`) {
		t.Fatal("app page still links an unversioned Slate file")
	}
}

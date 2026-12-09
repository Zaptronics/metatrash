package service

import (
	"net/url"
	"strings"
	"testing"
)

// The app page shows Markdown other people wrote on the same page as the
// account's settings (0.79.0), so its CSP is the backstop if Slate ever lets
// markup through. This fails if the policy loosens.
func TestAppCSP(t *testing.T) {
	policy := appCSP("abc123")
	directives := map[string]string{}
	for _, part := range strings.Split(policy, ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		if _, dup := directives[fields[0]]; dup {
			t.Fatalf("directive %s twice: %s", fields[0], policy)
		}
		directives[fields[0]] = strings.Join(fields[1:], " ")
	}
	want := map[string]string{
		"default-src":     "'none'",
		"script-src":      "'self'",
		"base-uri":        "'none'",
		"frame-ancestors": "'none'",
		"form-action":     "'self'",
		"connect-src":     "'self'",
		"manifest-src":    "'self'",
		// 0.127.0: the site's own sound and video, and two video players.
		"media-src": "'self' blob:",
		"frame-src": "https://www.youtube-nocookie.com/embed/ https://player.vimeo.com/video/",
	}
	for name, value := range want {
		if directives[name] != value {
			t.Errorf("%s is %q, want %q", name, directives[name], value)
		}
	}
	// Plugins, workers, other scripts and any frame but the two players fall
	// back to default-src 'none' (child-src would cover frames and workers).
	for _, name := range []string{"script-src-elem", "script-src-attr", "child-src", "object-src", "worker-src"} {
		if v, ok := directives[name]; ok {
			t.Errorf("%s must not be set (it would override default-src 'none'): %q", name, v)
		}
	}
	for _, bad := range []string{"unsafe-eval", "wasm-unsafe-eval", "strict-dynamic", "unsafe-hashes", "*", "http:"} {
		for name, value := range directives {
			for _, token := range strings.Fields(value) {
				if strings.Trim(token, "'") == bad && !(name == "style-src-attr" && bad == "unsafe-inline") {
					t.Errorf("%s allows %s", name, token)
				}
			}
		}
	}
	if strings.Contains(directives["script-src"], "unsafe-inline") || strings.Contains(directives["style-src"], "unsafe-inline") {
		t.Errorf("inline script or style elements allowed: %s", policy)
	}
	// Each frame source is one player's https address with a path: never a
	// whole site, a wildcard or a scheme on its own.
	for _, source := range strings.Fields(directives["frame-src"]) {
		u, err := url.Parse(source)
		if err != nil || u.Scheme != "https" || strings.Contains(u.Host, "*") || len(u.Path) < 2 || !strings.HasSuffix(u.Path, "/") {
			t.Errorf("frame-src source %q is not one player's https path", source)
		}
	}
	if !strings.Contains(directives["style-src"], "'nonce-abc123'") {
		t.Errorf("style nonce missing: %s", directives["style-src"])
	}
}

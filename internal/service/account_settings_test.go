package service

import (
	"context"
	"strings"
	"testing"
)

// Account settings (0.139.0): kept per person, any small JSON, never someone
// else's; signed out and wrong CSRF are refused.
func TestAccountSettingsAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	if !w.db.settingsReady(ctx) {
		t.Skip("deploy/account-settings.sql not applied to the test database")
	}
	ownerSession := w.session(w.owner)
	csrf := w.s.accounts.mac("site-api:" + ownerSession.Value)
	stranger := w.user("stranger")
	strangerSession := w.session(stranger)
	strangerCSRF := w.s.accounts.mac("site-api:" + strangerSession.Value)
	const url = "/api/v1/site/settings"
	settings := func(session string) map[string]any {
		t.Helper()
		s := ownerSession
		if session == "stranger" {
			s = strangerSession
		}
		return siteJSON(t, siteCall(w, "GET", url, "", s, ""))["settings"].(map[string]any)
	}

	if res := siteCall(w, "GET", url, "", nil, ""); res.Code != 401 {
		t.Fatalf("signed out: %d", res.Code)
	}
	if res := siteCall(w, "PUT", url, `{"name":"toolLayout","value":{}}`, ownerSession, "wrong"); res.Code != 403 {
		t.Fatalf("wrong csrf: %d %s", res.Code, res.Body)
	}
	if got := settings(""); len(got) != 0 {
		t.Fatalf("fresh account has settings: %v", got)
	}
	layout := `{"order":["files","search"],"dock":{"search":"right"},"hidden":[]}`
	if res := siteCall(w, "PUT", url, `{"name":"toolLayout","value":`+layout+`}`, ownerSession, csrf); res.Code != 204 {
		t.Fatalf("put: %d %s", res.Code, res.Body)
	}
	got := settings("")["toolLayout"].(map[string]any)
	if got["dock"].(map[string]any)["search"] != "right" {
		t.Fatalf("layout not kept: %v", got)
	}
	// Again: replaced, not added.
	if res := siteCall(w, "PUT", url, `{"name":"toolLayout","value":{"order":[]}}`, ownerSession, csrf); res.Code != 204 {
		t.Fatalf("replace: %d %s", res.Code, res.Body)
	}
	if got := settings("")["toolLayout"].(map[string]any); got["dock"] != nil {
		t.Fatalf("not replaced: %v", got)
	}
	// Someone else sees none of it, and theirs are their own.
	if got := settings("stranger"); len(got) != 0 {
		t.Fatalf("stranger sees: %v", got)
	}
	if res := siteCall(w, "PUT", url, `{"name":"toolLayout","value":"theirs"}`, strangerSession, strangerCSRF); res.Code != 204 {
		t.Fatalf("stranger put: %d", res.Code)
	}
	if got := settings("")["toolLayout"]; got == "theirs" {
		t.Fatal("stranger's setting reached the owner")
	}
	// Bad names, not JSON, too big.
	for _, body := range []string{`{"name":"Tool","value":1}`, `{"name":"a-b","value":1}`, `{"name":"toolLayout"}`, `{"name":"x","value":nope}`} {
		if res := siteCall(w, "PUT", url, body, ownerSession, csrf); res.Code != 400 {
			t.Fatalf("%s: %d %s", body, res.Code, res.Body)
		}
	}
	big := `{"name":"big","value":"` + strings.Repeat("x", settingsMaxValue) + `"}`
	if res := siteCall(w, "PUT", url, big, ownerSession, csrf); res.Code != 413 && res.Code != 400 {
		t.Fatalf("too big: %d", res.Code)
	}
	// At most settingsMaxNames names.
	for i := 0; i < settingsMaxNames-1; i++ {
		name := "extra" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if res := siteCall(w, "PUT", url, `{"name":"`+name+`","value":true}`, ownerSession, csrf); res.Code != 204 {
			t.Fatalf("setting %d: %d %s", i, res.Code, res.Body)
		}
	}
	if res := siteCall(w, "PUT", url, `{"name":"oneTooMany","value":true}`, ownerSession, csrf); res.Code != 409 {
		t.Fatalf("one too many: %d %s", res.Code, res.Body)
	}
	// null forgets one, which makes room again.
	if res := siteCall(w, "PUT", url, `{"name":"toolLayout","value":null}`, ownerSession, csrf); res.Code != 204 {
		t.Fatalf("forget: %d", res.Code)
	}
	if _, ok := settings("")["toolLayout"]; ok {
		t.Fatal("not forgotten")
	}
	if res := siteCall(w, "PUT", url, `{"name":"oneTooMany","value":true}`, ownerSession, csrf); res.Code != 204 {
		t.Fatalf("after forgetting: %d %s", res.Code, res.Body)
	}
}

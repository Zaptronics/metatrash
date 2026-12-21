package service

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestReplaceAuthenticatorApp: an account with an app can swap in a new one
// without a gap. The old app works until a code from the new one confirms
// it; then only the new one does, the other sessions are signed out and the
// owner is told.
func TestReplaceAuthenticatorApp(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	a := w.s.accounts
	a.totpKey = testTOTPKey(t)
	notices := make(chan string, 8)
	a.sendNotice = func(_ context.Context, email, subject, body string) error {
		notices <- subject + "|" + body
		return nil
	}
	shown := func(session *http.Cookie) (replacing bool, key string) {
		totp, _ := securityState(t, w, session)["totp"].(map[string]any)
		replacing, _ = totp["replacing"].(bool)
		key, _ = totp["secret"].(string)
		return
	}
	secretOf := func(key string) []byte {
		t.Helper()
		s, err := totpEncoding.DecodeString(strings.ReplaceAll(key, " ", ""))
		if err != nil || len(s) != totpSecretBytes {
			t.Fatal("key", key, err)
		}
		return s
	}

	session := w.session(w.owner)
	a.markConfirmed(session.Value, w.owner.ID, time.Now())
	// Nothing to replace yet.
	if res := securityPost(w, "/account/totp/replace", url.Values{}, session); res.Code != 409 {
		t.Fatalf("replace without an app: %d", res.Code)
	}
	// Set up the first app.
	if res := securityPost(w, "/account/totp/start", url.Values{}, session); res.Code != 200 {
		t.Fatalf("start: %d", res.Code)
	}
	_, key := shown(session)
	old := secretOf(key)
	step := time.Now().Unix() / totpPeriod
	if res := securityPost(w, "/account/totp/enable", url.Values{"code": {totpCode(old, step-1)}}, session); res.Code != 200 {
		t.Fatalf("enable: %d %s", res.Code, res.Body)
	}
	<-notices
	other := w.session(w.owner)

	// Replacing needs a recent confirmation.
	stale := w.session(w.owner)
	a.mu.Lock()
	s := a.sessions[secretDigest(stale.Value)]
	s.AuthAt = time.Now().Add(-time.Hour)
	a.sessions[secretDigest(stale.Value)] = s
	a.mu.Unlock()
	if res := securityPost(w, "/account/totp/replace", url.Values{}, stale); res.Code != 403 {
		t.Fatalf("replace from a stale session: %d", res.Code)
	}

	// Start: a new key is shown, the old app still confirms.
	if res := securityPost(w, "/account/totp/replace", url.Values{}, session); res.Code != 200 {
		t.Fatalf("replace: %d %s", res.Code, res.Body)
	}
	replacing, key := shown(session)
	if !replacing {
		t.Fatal("replacement not shown")
	}
	next := secretOf(key)
	if string(next) == string(old) {
		t.Fatal("same key")
	}
	h := w.h
	if found, err := h.checkTOTP(ctx, w.owner.ID, totpCode(old, step), time.Now()); !found || err != nil {
		t.Fatalf("old app stopped working before the new one was confirmed: %v %v", found, err)
	}
	// A code from the old app does not confirm the new one.
	if res := securityPost(w, "/account/totp/replace/enable", url.Values{"code": {totpCode(old, step+1)}}, session); res.Code != 400 {
		t.Fatalf("old app's code accepted for the new one: %d", res.Code)
	}
	// Cancel keeps the old app; replacing again gives another key.
	if res := securityPost(w, "/account/totp/replace/cancel", url.Values{}, session); res.Code != 200 || noticeOf(res) != "totp-replace-cancelled" {
		t.Fatalf("cancel: %d %s", res.Code, res.Body)
	}
	if replacing, _ := shown(session); replacing {
		t.Fatal("still replacing after cancel")
	}
	if res := securityPost(w, "/account/totp/replace/enable", url.Values{"code": {totpCode(next, step)}}, session); res.Code != 409 {
		t.Fatalf("enable after cancel: %d", res.Code)
	}
	if res := securityPost(w, "/account/totp/replace", url.Values{}, session); res.Code != 200 {
		t.Fatalf("replace again: %d", res.Code)
	}
	_, key = shown(session)
	next = secretOf(key)

	// The new app's code swaps it in.
	res := securityPost(w, "/account/totp/replace/enable", url.Values{"code": {totpCode(next, step)}}, session)
	if res.Code != 200 || noticeOf(res) != "totp-replaced" {
		t.Fatalf("replace enable: %d %s", res.Code, res.Body)
	}
	select {
	case n := <-notices:
		if !strings.Contains(n, "authenticator app") || !strings.Contains(n, "replaced") {
			t.Fatalf("notice %q", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no notice")
	}
	if replacing, key := shown(session); replacing || key != "" {
		t.Fatal("replacement still shown")
	}
	// Only the new app works now.
	if _, err := h.checkTOTP(ctx, w.owner.ID, totpCode(old, step+1), time.Now()); err == nil {
		t.Fatal("old app still works")
	}
	if found, err := h.checkTOTP(ctx, w.owner.ID, totpCode(next, step+1), time.Now()); !found || err != nil {
		t.Fatalf("new app refused: %v %v", found, err)
	}
	// Other sessions are signed out; this one is not.
	if _, ok, _ := a.currentUser(ctx, other.Value); ok {
		t.Fatal("other session still signed in")
	}
	if _, ok, _ := a.currentUser(ctx, session.Value); !ok {
		t.Fatal("this session signed out")
	}
}

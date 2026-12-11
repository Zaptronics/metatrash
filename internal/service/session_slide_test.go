package service

import (
	"context"
	"testing"
	"time"
)

// A sign-in lasts while it is used (0.131.0): each recorded use pushes its end
// to sessionLifetime later, never past sessionMaxLifetime from signing in.
func TestSessionSlides(t *testing.T) {
	signedIn := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := accountSession{Created: signedIn, Expires: signedIn.Add(24 * time.Hour)}
	if got := slidExpiry(s, signedIn.Add(20*time.Hour)); !got.Equal(signedIn.Add(20*time.Hour + sessionLifetime)) {
		t.Errorf("used after 20 hours: ends %v", got)
	}
	if got := slidExpiry(s, signedIn.Add(sessionMaxLifetime-time.Hour)); !got.Equal(signedIn.Add(sessionMaxLifetime)) {
		t.Errorf("used near the limit: ends %v, want the limit", got)
	}
	late := accountSession{Created: signedIn, Expires: signedIn.Add(sessionMaxLifetime + time.Hour)}
	if got := slidExpiry(late, signedIn.Add(time.Hour)); !got.Equal(late.Expires) {
		t.Errorf("an end never moves earlier: %v", got)
	}

	ctx := context.Background()
	svc, _, store := testAccounts(t)
	a := svc.accounts
	user, err := store.FindOrCreate(ctx, "person@example.com")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	token, err := a.startSessionLocked(ctx, user.ID, time.Now())
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	key := secretDigest(token)
	// Signed in two days ago with the old 24 hours, last used an hour ago: the
	// next request keeps it.
	a.mu.Lock()
	old := a.sessions[key]
	old.Created = time.Now().Add(-48 * time.Hour)
	old.Expires = time.Now().Add(time.Minute)
	old.LastUsed = time.Now().Add(-time.Hour)
	a.sessions[key] = old
	a.mu.Unlock()
	if _, ok, err := a.currentUser(ctx, token); err != nil || !ok {
		t.Fatalf("session not found: %v %v", ok, err)
	}
	a.mu.Lock()
	now := a.sessions[key]
	a.mu.Unlock()
	if want := time.Now().Add(sessionLifetime - time.Minute); now.Expires.Before(want) {
		t.Fatalf("a used session ends %v, want about a week from now", now.Expires)
	}
	// Unused past its end: gone.
	a.mu.Lock()
	gone := a.sessions[key]
	gone.Expires = time.Now().Add(-time.Second)
	a.sessions[key] = gone
	a.mu.Unlock()
	if _, ok, _ := a.currentUser(ctx, token); ok {
		t.Fatal("an ended session still signs in")
	}
}

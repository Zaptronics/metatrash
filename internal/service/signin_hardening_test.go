package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// slowSignUpStore holds FindOrCreate until release closes, like a slow
// database during sign-in.
type slowSignUpStore struct {
	*memoryAccountStore
	entered, release chan struct{}
}

func (s *slowSignUpStore) FindOrCreate(ctx context.Context, email string) (userAccount, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.memoryAccountStore.FindOrCreate(ctx, email)
}

// F4 for the sign-in paths: checking an emailed code holds the accounts lock
// only while it reads and spends the code; the account lookup and storing
// the session do not, so one slow sign-in no longer stalls every request.
func TestVerifyReleasesLockDuringAccountLookup(t *testing.T) {
	s, code, store := testAccounts(t)
	a := s.accounts
	browser := strings.Repeat("c", 64)
	if err := a.issue(context.Background(), browser, "slowsignin@example.com"); err != nil {
		t.Fatal(err)
	}
	slow := &slowSignUpStore{memoryAccountStore: store, entered: make(chan struct{}), release: make(chan struct{})}
	a.store = slow
	done := make(chan error)
	go func() {
		_, _, _, err := a.verify(context.Background(), browser, *code)
		done <- err
	}()
	<-slow.entered
	other := make(chan int)
	go func() { other <- a.otherSessions("nobody", "x", time.Now()) }()
	select {
	case <-other:
	case <-time.After(2 * time.Second):
		t.Fatal("accounts lock held during the sign-in's account lookup")
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The code is spent: a second try fails.
	if _, _, _, err := a.verify(context.Background(), browser, *code); err == nil {
		t.Fatal("code used twice")
	}
}

// startSession keeps the per-account bound when it no longer holds the lock
// across the database: the ninth sign-in ends the oldest session.
func TestStartSessionBoundsWithoutLock(t *testing.T) {
	s, _, _ := testAccounts(t)
	a := s.accounts
	now := time.Now()
	var first string
	for i := 0; i < maxUserSessions+1; i++ {
		token, err := a.startSession(context.Background(), "u-bound", now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = token
		}
	}
	n := 0
	a.mu.Lock()
	for _, s := range a.sessions {
		if s.UserID == "u-bound" {
			n++
		}
	}
	_, kept := a.sessions[secretDigest(first)]
	a.mu.Unlock()
	if n != maxUserSessions || kept {
		t.Fatalf("sessions %d, oldest kept %v", n, kept)
	}
}

// F7: attempt budgets outlive a restart. What was spent is saved and read
// back; ended windows are not.
func TestRateLimitsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	store := newRateStore(dir)
	l := limiter{buckets: map[string]bucket{}}
	rule := allowance{"totp:day:test", 3, 86400}
	for i := 0; i < 3; i++ {
		if err := l.take(rule); err != nil {
			t.Fatal(err)
		}
	}
	l.buckets["old"] = bucket{count: 9, until: time.Now().Unix() - 1}
	if err := store.save(&l, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, rateFileName))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("file %v %v", info, err)
	}
	// Nothing changed: no write.
	if err := os.Remove(filepath.Join(dir, rateFileName)); err != nil {
		t.Fatal(err)
	}
	if err := store.save(&l, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, rateFileName)); !os.IsNotExist(err) {
		t.Fatal("saved with nothing changed")
	}
	if err := store.save(&l, time.Now(), true); err != nil {
		t.Fatal(err)
	}

	restarted := limiter{buckets: map[string]bucket{}}
	newRateStore(dir).load(&restarted, time.Now())
	if !restarted.full(rule) {
		t.Fatal("spent budget came back fresh after a restart")
	}
	if _, ok := restarted.buckets["old"]; ok {
		t.Fatal("ended window loaded")
	}
	// A damaged file is set aside, not fatal.
	if err := os.WriteFile(filepath.Join(dir, rateFileName), []byte("{nonsense"), 0600); err != nil {
		t.Fatal(err)
	}
	fresh := limiter{buckets: map[string]bucket{}}
	newRateStore(dir).load(&fresh, time.Now())
	if len(fresh.buckets) != 0 {
		t.Fatal("damaged file loaded")
	}
}

// Sign-up floods can't stop sign-ins: with the day's sign-up budget spent,
// an address with an account still gets its code, and a new address gets
// the same page as always (so it says nothing about which addresses have
// accounts) but no email.
func TestSignInCodesOutliveSignUpFlood(t *testing.T) {
	s, code, store := testAccounts(t)
	h := &httpAdapter{service: s}
	if _, err := store.FindOrCreate(context.Background(), "member@example.com"); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://metatrash.com"+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", "https://metatrash.com")
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		if !h.serveAccounts(w, r, "203.0.113.9") {
			t.Fatal("route not handled")
		}
		return w
	}
	send := func(email string) *httptest.ResponseRecorder {
		t.Helper()
		page := call("GET", "/login", nil)
		browser := page.Result().Cookies()[0]
		return call("POST", "/login/send", loginSendForm(t, page.Body.String(), email), browser)
	}
	// Spend the day's sign-up budget.
	b := s.rates.buckets[codeMailBudget.key]
	b.count, b.until = codeMailBudget.limit, time.Now().Unix()+3600
	s.rates.buckets[codeMailBudget.key] = b

	*code = ""
	if w := send("member@example.com"); w.Code != 303 || *code == "" {
		t.Fatalf("existing account's code not sent: %d", w.Code)
	}
	*code = ""
	w := send("newcomer@example.com")
	if w.Code != 303 || *code != "" {
		t.Fatalf("new address: %d, code sent %v", w.Code, *code != "")
	}
	if s.rates.buckets[signInMailBudget.key].count != 1 {
		t.Fatal("sign-in code not charged to the sign-in budget")
	}
}

// A clean restart keeps what was waiting: an emailed code (and its attempt
// count), spent challenges and an app connection half way through. The file
// is used once; after a crash (no file), older challenges are refused.
func TestSignInStateSurvivesCleanRestart(t *testing.T) {
	dir := t.TempDir()
	secret, err := loadAccountSecret(dir)
	if err != nil || len(secret) != 32 {
		t.Fatal(err)
	}
	if again, err := loadAccountSecret(dir); err != nil || string(again) != string(secret) {
		t.Fatal("secret changed between starts", err)
	}
	if info, _ := os.Stat(filepath.Join(dir, accountSecretFile)); info.Mode().Perm() != 0600 {
		t.Fatal("secret readable by others")
	}

	now := time.Now()
	settings, err := (&oauthConfig{Enabled: true}).settings()
	if err != nil {
		t.Fatal(err)
	}
	before, _, _ := testAccounts(t)
	before.dataDir = dir
	a := before.accounts
	a.challenges["browser-key"] = loginChallenge{Email: "wait@example.com", Digest: "d", Expires: now.Add(5 * time.Minute), Attempts: 2, Ready: true}
	a.challenges["gone"] = loginChallenge{Email: "old@example.com", Expires: now.Add(-time.Second)}
	a.powUsed = map[string]time.Time{"spent-body": now.Add(time.Minute)}
	o := newOAuthServer(settings, "https://metatrash.com")
	o.pending["browser"] = &oauthPending{ID: "p1", Client: oauthClient{ID: "https://claude.ai/client", Name: "Claude", Host: "claude.ai"}, RedirectURI: "https://claude.ai/cb", Challenge: "c", Resource: "https://metatrash.com/mcp/account", Expires: now.Add(5 * time.Minute)}
	o.codes["code"] = &oauthCode{GrantID: "g", UserID: "u", Expires: now.Add(time.Minute), Used: true}
	before.oauthServer = o
	before.saveSignInState(now)

	after, _, _ := testAccounts(t)
	after.dataDir = dir
	after.restoreSignInState(after.accounts, now)
	b := after.accounts
	if c, ok := b.challenges["browser-key"]; !ok || c.Attempts != 2 || !c.Ready {
		t.Fatalf("waiting code lost: %+v", c)
	}
	if _, ok := b.challenges["gone"]; ok {
		t.Fatal("expired code restored")
	}
	if _, ok := b.powUsed["spent-body"]; !ok {
		t.Fatal("spent challenge forgotten")
	}
	if b.replayFloor != 0 {
		t.Fatal("clean restart refuses older challenges")
	}
	o2 := newOAuthServer(settings, "https://metatrash.com")
	o2.restore(after.restoredOAuth)
	if p := o2.pending["browser"]; p == nil || p.ID != "p1" || p.Client.Name != "Claude" {
		t.Fatal("app connection in progress lost")
	}
	if c := o2.codes["code"]; c == nil || !c.Used {
		t.Fatal("spent authorization code came back unspent")
	}
	if _, err := os.Stat(filepath.Join(dir, signInStateFile)); !os.IsNotExist(err) {
		t.Fatal("state file kept: it could be used twice")
	}

	// No file (a crash): challenges issued before the start are refused.
	crashed, _, _ := testAccounts(t)
	crashed.dataDir = dir
	crashed.restoreSignInState(crashed.accounts, now)
	if !crashed.accounts.beforeReplayFloor(now.Unix()-1) || crashed.accounts.beforeReplayFloor(now.Unix()) {
		t.Fatal("replay floor not set after a start without saved state")
	}
}

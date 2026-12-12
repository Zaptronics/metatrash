package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Several accounts in one browser (0.137.0): signing in keeps the account
// before signed in, the menu switches and signs one out, Sign out signs out
// all, and a browser holds at most maxBrowserAccounts.
func TestBrowserAccounts(t *testing.T) {
	s, _, store := testAccounts(t)
	h := &httpAdapter{service: s, publicOrigin: "https://metatrash.com"}
	a := s.accounts
	people := map[string]string{} // name -> token of its newest session
	session := func(name string) string {
		t.Helper()
		user, err := store.FindOrCreate(t.Context(), name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		token, _ := randomHex(32)
		a.mu.Lock()
		a.sessions[secretDigest(token)] = accountSession{UserID: user.ID, Created: time.Now(), Expires: time.Now().Add(time.Hour)}
		a.mu.Unlock()
		people[name] = token
		return token
	}
	alive := func(token string) bool {
		_, ok, _ := a.peekUser(t.Context(), token)
		return ok
	}
	// jar is the browser: its two account cookies.
	type jar struct{ current, others string }
	request := func(b jar, method, target, body string) *http.Request {
		r := httptest.NewRequest(method, "https://metatrash.com"+target, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if b.current != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: b.current})
		}
		if b.others != "" {
			r.AddCookie(&http.Cookie{Name: accountsCookie, Value: b.others})
		}
		return r
	}
	update := func(b jar, w *httptest.ResponseRecorder) jar {
		for _, c := range w.Result().Cookies() {
			value := c.Value
			if c.MaxAge < 0 {
				value = ""
			}
			switch c.Name {
			case sessionCookie:
				b.current = value
			case accountsCookie:
				b.others = value
			}
		}
		return b
	}
	signIn := func(b jar, name string) jar {
		t.Helper()
		token := session(name)
		w := httptest.NewRecorder()
		h.keepSignedIn(w, request(b, "POST", "/login/verify", ""), token, b.current)
		return update(b, w)
	}

	var b jar
	b = signIn(b, "ann")
	if b.current != people["ann"] || b.others != "" {
		t.Fatalf("first sign-in: %+v", b)
	}
	b = signIn(b, "bob")
	if b.current != people["bob"] || b.others != people["ann"] || !alive(people["ann"]) {
		t.Fatalf("second sign-in: %+v", b)
	}
	// Signing in to an account already here replaces its older session.
	oldAnn := people["ann"]
	b = signIn(b, "ann")
	if b.current != people["ann"] || b.others != people["bob"] || alive(oldAnn) {
		t.Fatalf("ann again: %+v alive=%v", b, alive(oldAnn))
	}
	// At most five; the sixth signs out the one used longest ago (bob).
	for _, name := range []string{"cat", "dan", "eve", "fay"} {
		b = signIn(b, name)
	}
	if got := strings.Split(b.others, "."); b.current != people["fay"] || len(got) != maxBrowserAccounts-1 || alive(people["bob"]) || strings.Contains(b.others, people["bob"]) {
		t.Fatalf("cap: %+v", b)
	}

	call := func(b jar, action, account string) (jar, browserAccountsAnswer, int) {
		t.Helper()
		r := request(b, "POST", "/api/v1/site/accounts/"+action, `{"account":"`+account+`"}`)
		user, signedIn, _ := a.currentUser(t.Context(), b.current)
		w := httptest.NewRecorder()
		h.serveBrowserAccounts(w, r, user, signedIn, b.current, action)
		var out browserAccountsAnswer
		if w.Code == 200 {
			out = decodeAnswer(t, w)
		}
		return update(b, w), out, w.Code
	}
	names := func(out browserAccountsAnswer) string {
		var n []string
		for _, x := range out.Accounts {
			n = append(n, x.Account)
		}
		return strings.Join(n, ",")
	}

	// Switching swaps the cookies only: every session stays signed in, and
	// the account left goes first among the others.
	b, out, code := call(b, "switch", "cat")
	if code != 200 || b.current != people["cat"] || out.Account != "cat" || names(out) != "fay,eve,dan,ann" {
		t.Fatalf("switch: %d %+v %s", code, out, names(out))
	}
	for _, name := range []string{"ann", "cat", "dan", "eve", "fay"} {
		if !alive(people[name]) {
			t.Fatalf("%s signed out by switching", name)
		}
	}
	// Only accounts signed in here: bob's session ended, gil never was.
	for _, name := range []string{"bob", "gil"} {
		if _, _, code := call(b, "switch", name); code != 404 {
			t.Fatalf("switch to %s: %d", name, code)
		}
	}
	// Signing out one account that isn't in use.
	b, out, _ = call(b, "signout", "eve")
	if b.current != people["cat"] || alive(people["eve"]) || names(out) != "fay,dan,ann" {
		t.Fatalf("sign out eve: %+v %s", b, names(out))
	}
	// Signing out the account in use: the one used just before takes over.
	b, out, _ = call(b, "signout", "cat")
	if b.current != people["fay"] || alive(people["cat"]) || out.Account != "fay" || names(out) != "dan,ann" {
		t.Fatalf("sign out cat: %+v %+v", b, out)
	}

	// Add another account: the sign-in page while signed in, which keeps
	// the account in use.
	login := func(b jar, method, path string, form url.Values) *httptest.ResponseRecorder {
		r := request(b, method, path, "")
		if form != nil {
			r = httptest.NewRequest(method, "https://metatrash.com"+path, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", "https://metatrash.com")
			for _, c := range []*http.Cookie{{Name: sessionCookie, Value: b.current}, {Name: accountsCookie, Value: b.others}} {
				if c.Value != "" {
					r.AddCookie(c)
				}
			}
		}
		w := httptest.NewRecorder()
		if !h.serveAccounts(w, r, "test-client") {
			t.Fatalf("%s not handled", path)
		}
		return w
	}
	w := login(b, "GET", "/login/another", nil)
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "data-adding-account") || !strings.Contains(body, "fay@example.com") || !strings.Contains(body, "Add another account") {
		t.Fatalf("add another: %d\n%s", w.Code, body)
	}
	// Signed out it is the ordinary sign-in page.
	if w := login(jar{}, "GET", "/login/another", nil); w.Code != 200 || strings.Contains(w.Body.String(), "data-adding-account") {
		t.Fatalf("signed-out add another: %d", w.Code)
	}

	// Sign out (the menu's, and the old pages' form) signs out them all.
	csrf := a.mac("logout:" + b.current)
	w = login(b, "POST", "/logout", url.Values{"csrf": {csrf}})
	after := update(b, w)
	if w.Code != 303 || after.current != "" || after.others != "" {
		t.Fatalf("sign out all: %d %+v", w.Code, after)
	}
	for _, name := range []string{"ann", "dan", "fay"} {
		if alive(people[name]) {
			t.Fatalf("%s still signed in after Sign out", name)
		}
	}

	// A tampered cookie: junk, repeats and the current token are dropped.
	r := request(jar{current: people["fay"], others: "nope." + people["ann"] + "." + people["ann"] + "." + people["fay"]}, "GET", "/", "")
	if got := h.otherTokens(r, people["fay"]); len(got) != 1 || got[0] != people["ann"] {
		t.Fatalf("tampered: %v", got)
	}
	// A page of another account still signed in here learns that another
	// tab switched, rather than that it is out of date.
	g := session("gus")
	r = request(jar{current: session("hal"), others: g}, "POST", "/api/v1/site/spaces/x/files", "")
	r.Header.Set(siteCSRFHeader, h.siteCSRF(g))
	if !h.switchedElsewhere(r, people["hal"]) {
		t.Fatal("switch in another tab not recognised")
	}
	r.Header.Set(siteCSRFHeader, h.siteCSRF(people["ann"]))
	if h.switchedElsewhere(r, people["hal"]) {
		t.Fatal("a stranger's token counted")
	}
}

// Microsoft and Google send the browser back from their own site, without
// the Strict cookies: the new session waits for the next request from this
// site, which keeps the accounts already signed in (0.137.0).
func TestSignInFromAnotherSiteKeepsAccounts(t *testing.T) {
	s, _, store := testAccounts(t)
	h := &httpAdapter{service: s, publicOrigin: "https://metatrash.com"}
	a := s.accounts
	session := func(name string) string {
		user, _ := store.FindOrCreate(t.Context(), name+"@example.com")
		token, _ := randomHex(32)
		a.mu.Lock()
		a.sessions[secretDigest(token)] = accountSession{UserID: user.ID, Created: time.Now(), Expires: time.Now().Add(time.Hour)}
		a.mu.Unlock()
		return token
	}
	ann, bob, cat := session("ann"), session("bob"), session("cat")
	// The identity provider's redirect: cross-site, no cookies.
	r := httptest.NewRequest("GET", "https://metatrash.com/microsoft/callback", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.startSession(w, r, cat)
	var waiting *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie || c.Name == accountsCookie {
			t.Fatalf("cross-site answer set %s", c.Name)
		}
		if c.Name == waitingCookie {
			waiting = c
		}
	}
	if waiting == nil || waiting.Value != cat || waiting.SameSite != http.SameSiteStrictMode || waiting.MaxAge != 300 {
		t.Fatalf("waiting cookie: %+v", waiting)
	}
	// The next request from this site carries everything.
	r = httptest.NewRequest("GET", "https://metatrash.com/login", nil)
	for _, c := range []*http.Cookie{{Name: sessionCookie, Value: bob}, {Name: accountsCookie, Value: ann}, {Name: waitingCookie, Value: cat}, {Name: "theme", Value: "dark"}} {
		r.AddCookie(c)
	}
	w = httptest.NewRecorder()
	r = h.takeWaitingSession(w, r)
	if got := cookieToken(r, sessionCookie); got != cat {
		t.Fatal("this request doesn't use the new account")
	}
	if c, _ := r.Cookie(accountsCookie); c == nil || c.Value != bob+"."+ann {
		t.Fatalf("accounts on this request: %v", c)
	}
	if c, _ := r.Cookie("theme"); c == nil {
		t.Fatal("other cookies lost")
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == waitingCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("waiting cookie kept")
	}
	// Same-site (Google's popup-less flows, tests): straight in.
	r = httptest.NewRequest("POST", "https://metatrash.com/login/x", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cat})
	w = httptest.NewRecorder()
	dan := session("dan")
	h.startSession(w, r, dan)
	got := map[string]string{}
	for _, c := range w.Result().Cookies() {
		got[c.Name] = c.Value
	}
	if got[sessionCookie] != dan || got[accountsCookie] != cat {
		t.Fatalf("same-site start: %v", got)
	}
}

func decodeAnswer(t *testing.T, w *httptest.ResponseRecorder) browserAccountsAnswer {
	t.Helper()
	var out browserAccountsAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s", w.Body)
	}
	return out
}

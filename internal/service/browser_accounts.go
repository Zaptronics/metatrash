package service

import (
	"context"
	"crypto/hmac"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Several accounts in one browser (0.137.0). Like Google, a browser can stay
// signed in to up to maxBrowserAccounts accounts and switch between them from
// the account menu. Each account keeps its own ordinary session: its own
// token, its own sign-in time for the ten-minute confirm (stepUpWindow), its
// own row on the account's Security page, its own expiry. The session cookie
// still holds the account the pages use; the accounts cookie holds the
// tokens of the others, most recently used first. Switching swaps a token
// between the two cookies and changes nothing on the server. Both cookies are
// __Host-, HttpOnly and SameSite=Strict, so pages never see the tokens.

// accountsCookie holds the browser's other signed-in sessions, tokens joined
// by ".".
const accountsCookie = "__Host-metatrash-accounts"

// waitingCookie holds a session started by a sign-in that came back from
// another site (Microsoft, Google), whose request carried none of the
// browser's Strict cookies, so it could not see the accounts signed in
// already. The next request from this site takes it (takeWaitingSession).
const waitingCookie = "__Host-metatrash-adding"

// maxBrowserAccounts is how many accounts one browser may be signed in to at
// once, the one in use included.
const maxBrowserAccounts = 5

func (h *httpAdapter) accountsCookieName() string {
	if h.basePath == "" {
		return accountsCookie
	}
	return accountsCookie + "-" + secretDigest(h.basePath)[:16]
}

func (h *httpAdapter) waitingCookieName() string {
	if h.basePath == "" {
		return waitingCookie
	}
	return waitingCookie + "-" + secretDigest(h.basePath)[:16]
}

// startSession is extension.BrowserSessions.StartSession: keepSignedIn when
// the request carries the browser's cookies. A request from another site
// (the identity provider sending the browser back) carries none of them:
// setting the session cookie there would lose the account signed in before
// and the accounts cookie, so the session waits in waitingCookie (Strict,
// five minutes) for the next request from this site.
func (h *httpAdapter) startSession(w http.ResponseWriter, r *http.Request, token string) {
	current := cookieToken(r, h.sessionCookieName())
	if current == "" && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		accountCookie(w, h.waitingCookieName(), token, 300)
		return
	}
	h.keepSignedIn(w, r, token, current)
}

// takeWaitingSession starts a waiting session (startSession) on the first
// request from this site, and answers r as if it carried the new cookies,
// so that request already uses the account just signed in.
func (h *httpAdapter) takeWaitingSession(w http.ResponseWriter, r *http.Request) *http.Request {
	token := cookieToken(r, h.waitingCookieName())
	if token == "" || h.service.accounts == nil {
		return r
	}
	accountCookie(w, h.waitingCookieName(), "", -1)
	if _, ok, err := h.service.accounts.peekUser(r.Context(), token); err != nil || !ok {
		return r
	}
	h.keepSignedIn(w, r, token, cookieToken(r, h.sessionCookieName()))
	return requestWithCookies(r, w, h.sessionCookieName(), h.accountsCookieName())
}

// otherTokens reads the accounts cookie: well-formed tokens only, no
// repeats, none equal to the session in use, at most maxBrowserAccounts-1.
func (h *httpAdapter) otherTokens(r *http.Request, current string) []string {
	cookie, err := r.Cookie(h.accountsCookieName())
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{current: true}
	for _, token := range strings.Split(cookie.Value, ".") {
		if len(out) == maxBrowserAccounts-1 {
			break
		}
		if digestPattern.MatchString(token) && !seen[token] {
			seen[token] = true
			out = append(out, token)
		}
	}
	return out
}

func (h *httpAdapter) setOtherTokens(w http.ResponseWriter, tokens []string) {
	if len(tokens) == 0 {
		accountCookie(w, h.accountsCookieName(), "", -1)
		return
	}
	accountCookie(w, h.accountsCookieName(), strings.Join(tokens, "."), int(sessionMaxLifetime/time.Second))
}

// peekUser is currentUser without counting as a use: listing an account in
// the menu must not keep its session alive.
func (a *accounts) peekUser(ctx context.Context, token string) (userAccount, bool, error) {
	if token == "" {
		return userAccount{}, false, nil
	}
	now := time.Now()
	a.mu.Lock()
	session, ok := a.sessions[secretDigest(token)]
	a.mu.Unlock()
	if !ok || !now.Before(session.Expires) {
		return userAccount{}, false, nil
	}
	return a.store.ByID(ctx, session.UserID)
}

// browserAccount is one signed-in account of this browser that the pages
// are not using, for the account menu.
type browserAccount struct {
	Account string `json:"account"`
	Email   string `json:"email"`
}

type liveToken struct {
	token string
	user  userAccount
}

// liveOthers is the browser's other sessions that are still signed in, in
// cookie order. A session that ended (signed out elsewhere, expired) drops
// out; err is set only when an account could not be read at all.
func (h *httpAdapter) liveOthers(ctx context.Context, r *http.Request, current string) ([]liveToken, error) {
	var out []liveToken
	for _, token := range h.otherTokens(r, current) {
		user, ok, err := h.service.accounts.peekUser(ctx, token)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, liveToken{token, user})
		}
	}
	return out, nil
}

// keepSignedIn starts token as the session the pages use, in place of
// previous, which stays signed in among the browser's other accounts. A
// session of the same account as token ends (signing in again replaces it),
// and past maxBrowserAccounts the account used longest ago is signed out.
// Every way of signing in ends here, including the extensions' (Microsoft,
// Google) through extension.HTTP.StartSession.
func (h *httpAdapter) keepSignedIn(w http.ResponseWriter, r *http.Request, token, previous string) {
	a := h.service.accounts
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	newUser, _, _ := a.peekUser(ctx, token)
	candidates := append([]string{previous}, h.otherTokens(r, previous)...)
	var keep []string
	for _, t := range candidates {
		if t == "" || t == token {
			continue
		}
		user, ok, err := a.peekUser(ctx, t)
		if err != nil {
			// Can't tell whose it is just now: keep it, the menu checks again.
			keep = append(keep, t)
			continue
		}
		if !ok {
			continue
		}
		if newUser.ID != "" && user.ID == newUser.ID {
			a.endSession(t)
			continue
		}
		keep = append(keep, t)
	}
	for len(keep) > maxBrowserAccounts-1 {
		a.endSession(keep[len(keep)-1])
		keep = keep[:len(keep)-1]
	}
	accountCookie(w, h.sessionCookieName(), token, int(sessionMaxLifetime/time.Second))
	if _, err := r.Cookie(h.accountsCookieName()); len(keep) > 0 || err == nil {
		h.setOtherTokens(w, keep)
	}
}

// signOutAll ends this browser's session and every other account signed in
// here: Sign out in the account menu, and the old account pages' Sign out.
func (h *httpAdapter) signOutAll(w http.ResponseWriter, r *http.Request, browser, session string) {
	for _, t := range h.otherTokens(r, session) {
		h.service.accounts.endSession(t)
	}
	h.setOtherTokens(w, nil)
	h.service.accounts.signOut(w, browser, session)
	if h.basePath != "" {
		accountCookie(w, h.sessionCookieName(), "", -1)
	}
}

// browserAccountsAnswer is what switching and signing one account out
// answer: where the browser stands now.
type browserAccountsAnswer struct {
	SignedIn bool             `json:"signedIn"`
	Account  string           `json:"account,omitempty"`
	Accounts []browserAccount `json:"accounts"`
}

// serveBrowserAccounts answers POST /api/v1/site/accounts/switch and
// /api/v1/site/accounts/signout with {"account": name}: the account to use,
// or to sign out of in this browser. The site API already checked the
// Origin and, signed in, the page's CSRF header.
func (h *httpAdapter) serveBrowserAccounts(w http.ResponseWriter, r *http.Request, user userAccount, signedIn bool, token, action string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		sendError(w, problem(405, "invalid_request", "Use POST."))
		return
	}
	if action != "switch" && action != "signout" {
		sendError(w, missing())
		return
	}
	var in struct {
		Account string `json:"account"`
	}
	if err := readJSONBody(w, r, 1024, &in); err != nil {
		sendError(w, err)
		return
	}
	a := h.service.accounts
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	others, err := h.liveOthers(ctx, r, token)
	if err != nil {
		sendError(w, problem(503, "unavailable", "Your accounts are temporarily unavailable."))
		return
	}
	pick := -1
	for i, o := range others {
		if accountName(o.user) == in.Account {
			pick = i
			break
		}
	}
	current := signedIn && accountName(user) == in.Account
	if pick < 0 && !current {
		sendError(w, problem(404, "not_found", "That account isn't signed in in this browser."))
		return
	}
	rest := make([]string, 0, len(others))
	for i, o := range others {
		if i != pick {
			rest = append(rest, o.token)
		}
	}
	switch {
	case action == "switch" && current:
		// Already in use: nothing to change.
	case action == "switch":
		// The account in use joins the others, first: it was used last.
		if signedIn {
			rest = append([]string{token}, rest...)
		}
		accountCookie(w, h.sessionCookieName(), others[pick].token, int(sessionMaxLifetime/time.Second))
		h.setOtherTokens(w, rest)
		user, signedIn, token = others[pick].user, true, others[pick].token
	case current:
		// Signing out of the account in use: the one used most recently
		// before it takes over, or the browser is signed out.
		a.endSession(token)
		a.mu.Lock()
		delete(a.challenges, confirmKey(token))
		a.mu.Unlock()
		if len(others) > 0 {
			next := others[0]
			accountCookie(w, h.sessionCookieName(), next.token, int(sessionMaxLifetime/time.Second))
			h.setOtherTokens(w, rest[1:])
			user, signedIn, token = next.user, true, next.token
		} else {
			accountCookie(w, h.sessionCookieName(), "", -1)
			h.setOtherTokens(w, nil)
			user, signedIn, token = userAccount{}, false, ""
		}
	default:
		a.endSession(others[pick].token)
		h.setOtherTokens(w, rest)
	}
	out := browserAccountsAnswer{SignedIn: signedIn, Accounts: []browserAccount{}}
	if signedIn {
		out.Account = accountName(user)
	}
	now, _ := h.liveOthers(ctx, requestWithCookies(r, w, h.accountsCookieName()), token)
	for _, o := range now {
		out.Accounts = append(out.Accounts, browserAccount{Account: accountName(o.user), Email: o.user.Email})
	}
	sendJSON(w, 200, out)
}

// requestWithCookies is r as the next request will send it: the named
// cookies as just set on w (removed when w removes them).
func requestWithCookies(r *http.Request, w http.ResponseWriter, names ...string) *http.Request {
	set := map[string]*http.Cookie{}
	for _, line := range w.Header().Values("Set-Cookie") {
		if c, err := http.ParseSetCookie(line); err == nil {
			set[c.Name] = c
		}
	}
	clone := r.Clone(r.Context())
	clone.Header.Del("Cookie")
	for _, c := range r.Cookies() {
		if _, changed := set[c.Name]; !changed || !slices.Contains(names, c.Name) {
			clone.AddCookie(c)
		}
	}
	for _, name := range names {
		if c, ok := set[name]; ok && c.MaxAge >= 0 && c.Value != "" {
			clone.AddCookie(&http.Cookie{Name: name, Value: c.Value})
		}
	}
	return clone
}

// switchedElsewhere tells a page whose CSRF header doesn't match the
// session in use whether it belongs to another account still signed in
// here: another tab switched accounts under it.
func (h *httpAdapter) switchedElsewhere(r *http.Request, token string) bool {
	sent := []byte(r.Header.Get(siteCSRFHeader))
	if len(sent) == 0 {
		return false
	}
	for _, t := range h.otherTokens(r, token) {
		if hmac.Equal(sent, []byte(h.siteCSRF(t))) {
			return true
		}
	}
	return false
}

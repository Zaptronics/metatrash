package service

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The site API (0.72.0) is the REST resource again for the signed-in
// browser, so the website can run Slate Viewer's UI: the session cookie
// instead of an OAuth token, the same handlers behind it.
//
//	GET  /api/v1/site/session                           who is signed in, the CSRF token, their spaces
//	POST /api/v1/site/logout                            sign this browser out (0.78.0)
//	*    /api/v1/site/account[/...]                     the Settings dialog (0.79.0, site_account.go)
//	GET  /api/v1/site/submissions[?id=ID]               forms sent from all spaces (0.95.22, forms_account.go)
//	GET  /api/v1/site/todo                              what waits in each space (0.95.22)
//	*    /api/v1/site/spaces/public/{resource}          the public space
//	*    /api/v1/site/spaces/{owner}/{slug}/{resource}  an owned space
//
// {resource} is file, files, history, search, edit, move, append, export,
// content (GET, and PUT to upload a file from 0.95.8), acknowledgements,
// submissions or reviews, as on /api/v1/account, and rerun (0.101.0, rerun.go)
// only here. GitHub pull/push/pending
// and configure stay with the OAuth resource for now.
//
// A person signed in on the site has their own access: the owner can change
// a space, a member as their permission allows (the one mtsync uses), and
// anyone, signed in or not, may read a space its owner made readable on the
// web. Writes need a signed-in session, a same-origin Origin header and the
// session's CSRF token in X-Metatrash-CSRF. The cookie is SameSite=Strict
// and writes other than an upload must be application/json, so these are a
// second and third lock (an upload's custom CSRF header already needs a
// same-origin page: another site's form cannot send it).

const siteCSRFHeader = "X-Metatrash-CSRF"

// siteAppName is the app recorded on changes made through the website.
const siteAppName = "Metatrash website"

type siteRequestKey struct{}

// siteRequest is true for a request through the site API, which may use the
// resources kept in the account database, as the OAuth resource may.
func siteRequest(ctx context.Context) bool {
	v, _ := ctx.Value(siteRequestKey{}).(bool)
	return v
}

// siteResources are the REST resources the site API offers, by method.
var siteResources = map[string]string{
	"file": "GET, PUT, DELETE", "files": "GET", "history": "GET", "search": "GET", "links": "GET", "find": "GET", "tags": "GET", "graph": "GET", "export": "GET", "export-note": "POST",
	"edit": "POST", "move": "POST", "append": "POST",
	"content": "GET, PUT", "acknowledgements": "GET, POST", "submissions": "GET, POST", "reviews": "POST",
	"activity": "GET", "email": "GET", "query": "POST", "notices": "GET, POST",
	"data-sources": "GET", "schema": "GET", "sql": "POST", "table-lock": "POST", "databases": "GET, POST",
	"rerun": "POST", "failed-runs": "POST", "from-template": "POST", "today": "POST", "import": "POST", "vault-report": "GET", "properties": "GET", "folder": "DELETE", "convert": "GET, POST", "reconvert": "POST", "deleted": "GET", "restore": "POST", "usage": "GET", "wipe-history": "GET, POST", "times": "GET",
	"publishing": "GET, POST",
}

// siteSpace is one space in the session answer.
type siteSpace struct {
	Space  string `json:"space"`
	Name   string `json:"name"`
	Owner  string `json:"owner"`
	Access string `json:"access"`
	// Owned is a space the person owns; Web one anyone can read on the website.
	Owned bool `json:"owned,omitempty"`
	Web   bool `json:"web,omitempty"`
	// PrivateSpace is the person's own solo space (0.108.0, solo_spaces.go):
	// only theirs, never shared.
	PrivateSpace bool `json:"privateSpace,omitempty"`
}

type siteSession struct {
	SignedIn bool   `json:"signedIn"`
	Account  string `json:"account,omitempty"`
	// NeedsUsername: the account has no username yet, so Account is made
	// from its email address (0.149.0: the site app's getting started).
	NeedsUsername bool `json:"needsUsername,omitempty"`
	// Email is the person's own address, for forms' @email defaults
	// (0.95.19).
	Email  string      `json:"email,omitempty"`
	CSRF   string      `json:"csrf,omitempty"`
	Spaces []siteSpace `json:"spaces"`
	// Waiting counts the invitations and ownership offers waiting for the
	// person, for the space picker; 0 when they can't be read just now.
	Waiting int `json:"waiting,omitempty"`
	// Docs is the address of the site's documentation (docsSpace in
	// accounts.json), for the space picker, whoever asks (0.95.22).
	Docs string `json:"docs,omitempty"`
	// DocsSpace is that space's owner/slug (0.111.1), so the space picker
	// can keep the docs under Help and out of the spaces people visited.
	DocsSpace string `json:"docsSpace,omitempty"`
	// Accounts are the other accounts signed in in this browser, which the
	// account menu switches to (0.137.0); MaxAccounts is how many accounts
	// one browser may hold, this one included.
	Accounts    []browserAccount `json:"accounts"`
	MaxAccounts int              `json:"maxAccounts,omitempty"`
}

func (h *httpAdapter) siteCSRF(token string) string {
	return h.service.accounts.mac("site-api:" + token)
}

// accountName is how a person shows in history: their username, or their
// email address before the @ when they have none.
func accountName(user userAccount) string {
	if user.Username != "" {
		return user.Username
	}
	return emailName(user.Email)
}

func (h *httpAdapter) serveSiteAPI(w http.ResponseWriter, r *http.Request, client string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if h.service.accounts == nil || h.service.ownedDB == nil {
		sendError(w, missing())
		return
	}
	if !strings.EqualFold(r.Host, h.publicHost) {
		sendError(w, problem(403, "forbidden", "Use the configured site address."))
		return
	}
	// Only this site's own pages call it. A browser names the page's origin
	// on every write and on cross-origin reads; Sec-Fetch-Site says the same
	// where the browser sends it. "none" is the person opening the address
	// themselves (typed or bookmarked), which is fine for reading.
	origins := r.Header.Values("Origin")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if len(origins) > 1 || len(origins) == 1 && origins[0] != h.publicOrigin || !read && len(origins) == 0 {
		sendError(w, problem(403, "forbidden", "Unrecognized origin."))
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && !(read && site == "none") {
		sendError(w, problem(403, "forbidden", "Unrecognized origin."))
		return
	}
	token := cookieToken(r, h.sessionCookieName())
	lookup, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	user, signedIn, err := h.service.accounts.currentUser(lookup, token)
	cancel()
	if err != nil {
		sendError(w, problem(503, "unavailable", "Your account is temporarily unavailable."))
		return
	}
	// The account in use ended (signed out in another tab, expired) while
	// others are still signed in here: the page's next look at the session
	// takes the one used most recently, as signing that account out would.
	if !signedIn && read && strings.TrimPrefix(r.URL.Path, "/api/v1/site/") == "session" {
		lookup, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		others, _ := h.liveOthers(lookup, r, token)
		cancel()
		if len(others) > 0 {
			token, user, signedIn = others[0].token, others[0].user, true
			accountCookie(w, h.sessionCookieName(), token, int(sessionMaxLifetime/time.Second))
			rest := make([]string, 0, len(others)-1)
			for _, o := range others[1:] {
				rest = append(rest, o.token)
			}
			h.setOtherTokens(w, rest)
		}
	}
	limitKey := "site:" + client
	if signedIn {
		limitKey = "site:user:" + user.ID
	}
	if err := h.service.rates.reserve(allowance{limitKey, 600, 60}); err != nil {
		sendError(w, err)
		return
	}
	// A dashboard card's query is a POST only to carry its body: it reads,
	// with the same access as reading the files, so a visitor to a space
	// shared on the web sees its dashboards (0.99.2). It still needs the
	// site's Origin above; signed out there is no session to forge. A SQL
	// card's POST .../sql is the same (0.114.0): signed out, a change is
	// still refused, by the write access its SQL needs.
	readingPost := r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/query") || strings.HasSuffix(r.URL.Path, "/sql"))
	// Switching to or signing out of another account of this browser works
	// signed out too (the Origin checks above stand in for CSRF there).
	browserAccounts := strings.HasPrefix(r.URL.Path, "/api/v1/site/accounts/")
	if !read {
		if !signedIn {
			if !readingPost && !browserAccounts {
				message := "Sign in to change files."
				if strings.HasSuffix(r.URL.Path, "/notices") {
					message = "Sign in to acknowledge this notice."
				}
				if strings.HasSuffix(r.URL.Path, "/export-note") {
					message = "Sign in to export notes as Word, PDF or HTML."
				}
				sendError(w, problem(401, "unauthorized", message))
				return
			}
		} else if !hmac.Equal([]byte(r.Header.Get(siteCSRFHeader)), []byte(h.siteCSRF(token))) {
			if h.switchedElsewhere(r, token) {
				sendError(w, problem(409, "account_switched", "You switched to "+accountName(user)+" in another tab. Reload this page to carry on as "+accountName(user)+"."))
				return
			}
			sendError(w, problem(403, "forbidden", "The page is out of date. Reload it and try again."))
			return
		}
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/site/")
	if rest == "session" {
		if !read {
			w.Header().Set("Allow", "GET")
			sendError(w, problem(405, "invalid_request", "Use GET."))
			return
		}
		if r.URL.RawQuery != "" {
			sendError(w, invalid("Unknown query parameter."))
			return
		}
		value, err := h.siteSession(r.Context(), user, signedIn, token)
		if err != nil {
			sendError(w, err)
			return
		}
		// The browser's other signed-in accounts, for the account menu.
		value.Accounts = []browserAccount{}
		if others, err := h.liveOthers(r.Context(), r, token); err == nil {
			for _, o := range others {
				value.Accounts = append(value.Accounts, browserAccount{Account: accountName(o.user), Email: o.user.Email})
			}
		}
		value.MaxAccounts = maxBrowserAccounts
		sendJSON(w, 200, value)
		return
	}
	if rest == "logout" {
		// The app's account menu. Its page sends Origin: null on a plain
		// form post (no-referrer), so it signs out here, with the token.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			sendError(w, problem(405, "invalid_request", "Use POST."))
			return
		}
		// Sign out means every account signed in in this browser, as on
		// Google: a shared computer is left signed out (0.137.0).
		h.signOutAll(w, r, cookieToken(r, loginCookie), token)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if browserAccounts {
		h.serveBrowserAccounts(w, r, user, signedIn, token, strings.TrimPrefix(rest, "accounts/"))
		return
	}
	if rest == "account" || strings.HasPrefix(rest, "account/") {
		h.serveSiteAccount(w, r, user, signedIn, token, client, strings.TrimPrefix(rest, "account"))
		return
	}
	if rest == "settings" {
		// Settings kept with the account (0.139.0, account_settings.go).
		h.serveAccountSettings(w, r, user, signedIn)
		return
	}
	if rest == "working" {
		// The person's unsaved files (0.119.0, working_files.go).
		h.serveWorkingList(w, r, user, signedIn)
		return
	}
	if rest == "submissions" || rest == "todo" {
		h.serveSiteForms(w, r, user, signedIn, client, rest)
		return
	}
	parts := strings.Split(rest, "/")
	if parts[0] != "spaces" || len(parts) < 3 || len(parts) > 4 {
		sendError(w, missing())
		return
	}
	space, resource := parts[1], parts[2]
	if len(parts) == 4 {
		space, resource = parts[1]+"/"+parts[2], parts[3]
	}
	if resource == "working" && spaceRefPattern.MatchString(space) {
		// Unsaved changes (0.119.0, working_files.go): checks its own access.
		h.serveSpaceWorking(w, r, user, signedIn, space)
		return
	}
	if resource == "data" && spaceRefPattern.MatchString(space) {
		// Changing notes' properties without Editing (0.148.0,
		// data_changes.go): checks its own access.
		h.serveSpaceData(w, r, user, signedIn, space, client)
		return
	}
	if resource == "live" && spaceRefPattern.MatchString(space) {
		// Live editing (0.123.0, live_documents.go): checks its own access.
		h.serveSpaceLive(w, r, user, signedIn, space)
		return
	}
	allow, ok := siteResources[resource]
	if !ok || !spaceRefPattern.MatchString(space) {
		sendError(w, missing())
		return
	}
	if !strings.Contains(allow, r.Method) {
		w.Header().Set("Allow", allow)
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
		return
	}

	ctx := withAccessNote(context.WithValue(r.Context(), siteRequestKey{}, true))
	if signedIn {
		ctx = h.service.siteUserContext(ctx, user, space, client)
	}
	r = r.WithContext(ctx)
	h.serveRESTOperation(w, r, resource, "", func(write bool) (*repository, string, error) {
		return h.service.siteSpaceAccess(r.Context(), user, signedIn, space, client, write)
	})
}

// siteSession answers GET /api/v1/site/session.
func (h *httpAdapter) siteSession(ctx context.Context, user userAccount, signedIn bool, token string) (siteSession, error) {
	out := siteSession{Spaces: []siteSpace{}}
	if docs := h.docsSpace(); docs != "" {
		out.Docs = "/docs/"
		out.DocsSpace = docs
	}
	// Anyone may change the public space, but the site asks them to sign in first.
	public := "read_only"
	if signedIn {
		public = "read_write"
	}
	names := make([]string, 0, len(h.service.config.Spaces))
	for name, sc := range h.service.config.Spaces {
		if sc.Visibility == "public" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		title := name
		if name == "public" && h.service.config.Spaces["public"].Title != "" {
			title = h.service.config.Spaces["public"].Title
		}
		out.Spaces = append(out.Spaces, siteSpace{Space: name, Name: title, Access: public})
	}
	if !signedIn {
		return out, nil
	}
	out.SignedIn, out.Account, out.Email, out.CSRF = true, accountName(user), user.Email, h.siteCSRF(token)
	out.NeedsUsername = user.Username == ""
	spaces, err := h.service.ownedDB.accessibleSpaces(ctx, user)
	if err != nil {
		return siteSession{}, problem(503, "unavailable", "Your spaces are temporarily unavailable.")
	}
	for _, s := range spaces {
		if s.Owner == "" {
			continue
		}
		access := "read_only"
		if s.CanWrite {
			access = "read_write"
		} else if s.CanChangeData {
			access = levelReadData
		}
		out.Spaces = append(out.Spaces, siteSpace{Space: s.Owner + "/" + s.Slug, Name: s.Name, Owner: s.Owner, Access: access, Owned: s.Owned, Web: s.Web, PrivateSpace: s.Solo})
	}
	// The count is a hint on the picker's Settings link: a failure leaves it out.
	if invitations, _, err := h.accountMemberships(ctx, user); err == nil {
		if offers, err := h.service.ownedDB.transferOffers(ctx, user.ID, time.Now()); err == nil {
			out.Waiting = len(invitations) + len(offers)
		}
	}
	return out, nil
}

// siteSpaceAccess is the access check for the site API: the public space by
// its own rules (reading only when signed out), an owned space by ownership,
// active membership and the member's permission, or by being readable on the
// web. Like agentSpaceAccess it runs before quotas and Git, and returns the
// canonical owner/slug.
func (s *Service) siteSpaceAccess(ctx context.Context, user userAccount, signedIn bool, space, client string, write bool) (*repository, string, error) {
	return s.siteSpaceLevel(ctx, user, signedIn, space, client, write, nil)
}

// siteSpaceLevelByID is siteSpaceLevel for a space known by its ID: the
// person's level there now, "" for none. Like every door it adds the
// space to the request's clearance list (clearance.go).
func (s *Service) siteSpaceLevelByID(ctx context.Context, user userAccount, spaceID string) (string, error) {
	if s.ownedDB == nil || !idPattern.MatchString(spaceID) {
		return "", missing()
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var username, slug string
	err := s.ownedDB.db.QueryRowContext(lookup, `SELECT COALESCE(u.username, ''), s.slug FROM metatrash_spaces s JOIN metatrash_users u ON u.user_id = s.owner_user_id WHERE s.space_id = ?`, spaceID).Scan(&username, &slug)
	if err == sql.ErrNoRows || err == nil && username == "" {
		return "", missing()
	}
	if err != nil {
		return "", fmt.Errorf("site authorization unavailable")
	}
	level := ""
	if _, _, err := s.siteSpaceLevel(ctx, user, true, username+"/"+slug, "", false, &level); err != nil {
		return "", err
	}
	return level, nil
}

// siteSpaceLevel is siteSpaceAccess; with level set it stores the access
// level there instead of refusing a write or reserving an operation.
func (s *Service) siteSpaceLevel(ctx context.Context, user userAccount, signedIn bool, space, client string, write bool, level *string) (*repository, string, error) {
	notFound := problem(404, "not_found", "Space not found.")
	if !signedIn {
		// Signed out, a private space and a missing one look the same.
		notFound = problem(401, "unauthorized", "Sign in to read this space: it is not shared on the web.")
	}
	if write && !signedIn {
		return nil, "", problem(401, "unauthorized", "Sign in to change files.")
	}
	if sc, configured := s.config.Spaces[space]; configured {
		if sc.Visibility != "public" {
			return nil, "", notFound
		}
		// Everyone in the public space is an outsider (public_access.go).
		noteOutsider(ctx)
		if level != nil {
			// Anyone signed in may change the public space (0.119.1: the
			// working files routes ask for the level and got none, so
			// autosave was refused there).
			*level = "read_only"
			if signedIn {
				*level = "read_write"
			}
			return s.repos[space], space, nil
		}
		if err := s.Access(space, "", client, write); err != nil {
			return nil, "", err
		}
		return s.repos[space], space, nil
	}
	owner, slug, full := strings.Cut(space, "/")
	if !full || len(owner) > 32 || len(slug) > 48 || !usernamePattern.MatchString(owner) || !usernamePattern.MatchString(slug) {
		return nil, "", notFound
	}
	viewer := ""
	if signedIn {
		viewer = user.ID
	}
	const base = `SELECT s.space_id, COALESCE(u.username, ''), s.slug, s.owner_user_id, s.visibility, m.status, m.agent_permission FROM metatrash_spaces s JOIN metatrash_users u ON u.user_id = s.owner_user_id LEFT JOIN metatrash_memberships m ON m.space_id = s.space_id AND m.user_id = ? WHERE s.provisioning_state = 'ready' AND `
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var spaceID, username, currentSlug, ownerID, visibility string
	var status, permission sql.NullString
	scan := func(row *sql.Row) error {
		return row.Scan(&spaceID, &username, &currentSlug, &ownerID, &visibility, &status, &permission)
	}
	err := scan(s.ownedDB.db.QueryRowContext(lookup, base+`u.username = ? AND s.slug = ?`, viewer, owner, slug))
	if err == sql.ErrNoRows {
		// The address the space had before a transfer still names it.
		var aliasID string
		var found bool
		if aliasID, found, err = s.ownedDB.spaceByAlias(lookup, owner, slug); err == nil && !found {
			err = sql.ErrNoRows
		}
		if found {
			err = scan(s.ownedDB.db.QueryRowContext(lookup, base+`s.space_id = ?`, viewer, aliasID))
		}
	}
	if err == sql.ErrNoRows {
		return nil, "", notFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("site authorization unavailable")
	}
	acting := signedIn && s.ownedDB.actsFor(lookup, user.ID, ownerID)
	if signedIn && !acting {
		// An extension may decide this owner's spaces (SpaceLevels): a
		// membership then only lowers its level.
		if status, permission, err = s.ownedDB.memberAccess(lookup, user.ID, ownerID, spaceID, status, permission); err != nil {
			if visibility != spaceWeb {
				return nil, "", err
			}
			status, permission = sql.NullString{}, sql.NullString{}
		}
	}
	access := ""
	switch {
	case acting:
		access = "read_write"
	case status.Valid && status.String == "suspended":
		return nil, "", problem(403, "forbidden", "Your access to this space is suspended by its owner.")
	case status.Valid && status.String == "active":
		access = memberLevel(permission.String)
	case visibility == spaceWeb:
		access = "read_only"
		noteOutsider(ctx)
	default:
		return nil, "", notFound
	}
	if signedIn {
		// An extension may hold the space back (SpaceGate); a space
		// readable on the web stays readable.
		if err := s.ownedDB.gateFor(lookup, user.ID, ownerID); err != nil {
			if visibility != spaceWeb {
				return nil, "", err
			}
			access = "read_only"
			noteOutsider(ctx)
		}
	}
	repo := s.ownedRepository(spaceID)
	if repo == nil {
		return nil, "", notFound
	}
	clearSpace(ctx, spaceID, access)
	if level != nil {
		// SpaceAccessFor (0.108.0) wants the level, not an operation.
		*level = access
	} else {
		if write && access != "read_write" {
			return nil, "", problem(403, "forbidden", "You can read this space but not change it.")
		}
		if err := s.reserveOwnedOperation(spaceID, client, write); err != nil {
			return nil, "", err
		}
	}
	name := spaceID
	if username != "" {
		name = username + "/" + currentSlug
	}
	return repo, name, nil
}

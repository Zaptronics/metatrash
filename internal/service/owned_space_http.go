package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	pathpkg "path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type accountSpace struct {
	ID, Name, Slug, URL string
	Ready               bool
	// Web is set when anyone may read the space in the website's explorer.
	Web bool
	// Timezone is the space's own time zone; "" uses the server's.
	Timezone string
}

func (h *httpAdapter) sessionCookieName() string {
	if h.basePath == "" {
		return sessionCookie
	}
	return sessionCookie + "-" + secretDigest(h.basePath)[:16]
}

func (h *httpAdapter) ownedSpaceURL(username, slug string) string {
	// Both segments have already passed the persisted ASCII validation rules.
	return h.basePath + "/spaces/" + username + "/" + slug + "/"
}

func (h *httpAdapter) accountSpaces(ctx context.Context, user userAccount) ([]accountSpace, error) {
	if h.service.ownedDB == nil {
		return nil, fmt.Errorf("owned spaces unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	zones, err := h.service.ownedDB.spaceTimezones(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	rows, err := h.service.ownedDB.db.QueryContext(ctx, "SELECT "+ownedSpaceColumns+" FROM metatrash_spaces WHERE owner_user_id = ? AND provisioning_state IN ('provisioning', 'ready') ORDER BY created_at, space_id", user.ID)
	if err != nil {
		return nil, fmt.Errorf("cannot list owned spaces")
	}
	defer rows.Close()
	spaces := []accountSpace{}
	for rows.Next() {
		space, err := scanOwnedSpace(rows)
		if err != nil {
			return nil, err
		}
		item := accountSpace{ID: space.ID, Name: space.Name, Slug: space.Slug, Ready: space.State == "ready" && h.service.ownedRepository(space.ID) != nil, Web: space.Visibility == spaceWeb, Timezone: zones[space.ID]}
		if item.Ready && user.Username != "" {
			item.URL = h.ownedSpaceURL(user.Username, space.Slug)
		}
		spaces = append(spaces, item)
	}
	return spaces, rows.Err()
}

// docsSpace is the owner/slug of the space shown under /docs/, or "" when
// none is configured (or accounts are off).
func (h *httpAdapter) docsSpace() string {
	if h.service.accounts == nil || h.service.ownedDB == nil {
		return ""
	}
	return h.service.accounts.config.DocsSpace
}

// serveDocs shows the configured docs space under /docs/ as part of the site,
// without the space's own name and header. It is the same read-only explorer,
// but only while the space is readable on the web: otherwise, and for anything
// missing, /docs/ is simply not found, signed in or not, members included.
func (h *httpAdapter) serveDocs(w http.ResponseWriter, r *http.Request, client string) bool {
	// /llms.txt, where AI tools look first, is the docs' llms.txt.
	if r.URL.Path != "/docs" && !strings.HasPrefix(r.URL.Path, "/docs/") && r.URL.Path != "/llms.txt" {
		return false
	}
	ref := h.docsSpace()
	if ref == "" {
		return false
	}
	owner, slug, _ := strings.Cut(ref, "/")
	path, hasPath := strings.CutPrefix(r.URL.Path, "/docs/")
	if r.URL.Path == "/llms.txt" {
		path, hasPath = "llms.txt", true
	}
	h.serveSpacePage(w, r, client, owner, slug, path, hasPath, h.basePath+"/docs/", true)
	return true
}

// Every private document request resolves the current human account and checks
// its immutable ID against current ownership or active membership before Git reads.
// A space its owner made readable on the web ("web") is also shown, read-only,
// to anyone, signed in or not. There is no bearer-key or public Dispatch path
// into this handler, and agents' access does not depend on it.
func (h *httpAdapter) serveOwnedBrowser(w http.ResponseWriter, r *http.Request, client string) bool {
	if !strings.HasPrefix(r.URL.Path, "/spaces/") || r.URL.Path == "/spaces/public" || strings.HasPrefix(r.URL.Path, "/spaces/public/") {
		return false
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/spaces/"), "/", 3)
	if len(parts) < 2 {
		parts = append(parts, "")
	}
	path := ""
	if len(parts) == 3 {
		path = parts[2]
	}
	h.serveSpacePage(w, r, client, parts[0], parts[1], path, len(parts) == 3, h.ownedSpaceURL(parts[0], parts[1]), false)
	return true
}

// reloadFromSitePage reloads the address it was served at, from this site.
const reloadFromSitePage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex"><meta http-equiv="refresh" content="0"><title>Opening… — Metatrash</title></head><body><p>Opening… <a href="">Continue</a></p></body></html>`

// serveSpacePage renders one file of an owned space in the read-only explorer.
// root is the URL of the space's top folder; hasPath is false for the bare
// space URL without its trailing slash. docs selects the /docs/ rules above.
func (h *httpAdapter) serveSpacePage(w http.ResponseWriter, r *http.Request, client, owner, slug, path string, hasPath bool, root string, docs bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// noindex until the page itself is known to be indexable (errors,
	// redirects and members-only pages keep it).
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; style-src-attr 'unsafe-inline'; script-src 'self'; connect-src 'self'; img-src 'self' https: data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		sendError(w, problem(405, "invalid_request", "Use GET or HEAD."))
		return
	}
	if h.service.accounts == nil || h.service.ownedDB == nil {
		sendError(w, missing())
		return
	}
	if !strings.EqualFold(r.Host, h.publicHost) {
		sendError(w, problem(403, "forbidden", "Use the configured site address."))
		return
	}
	// ?raw serves an image file itself, for the pictures in a document, and
	// ?format=md (or Accept: text/markdown) a file's text as it is.
	raw := r.URL.RawQuery == "raw"
	asked := r.URL.RawQuery == markdownQuery
	// ?export on the space's top folder downloads the whole space as a zip,
	// for its owner and members (0.65.0).
	export := r.URL.RawQuery == "export"
	// ?download sends any file as an attachment, and ?export on a folder
	// (path/) that folder as a zip, for anyone who may read the space
	// (0.110.0): the Download item in the site app's Files menu.
	download := r.URL.RawQuery == "download"
	if r.URL.RawQuery != "" && !raw && !asked && !export && !download {
		if browsing(r, false) {
			h.leaveMissingPage(w, r, "")
			return
		}
		sendError(w, missing())
		return
	}
	markdown := asked || r.URL.RawQuery == "" && prefersMarkdown(r.Header.Get("Accept"))
	if len(slug) > 48 || !usernamePattern.MatchString(slug) || len(owner) > 32 || !usernamePattern.MatchString(owner) {
		if browsing(r, markdown || raw || export || download) {
			h.leaveMissingPage(w, r, "")
			return
		}
		sendError(w, missing())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	// The docs pages are the same for everyone, so they never look at the
	// visitor's account.
	var user userAccount
	var signedIn bool
	if !docs {
		var err error
		user, signedIn, err = h.service.accounts.currentUser(ctx, cookieToken(r, h.sessionCookieName()))
		if err != nil {
			sendError(w, problem(503, "unavailable", "Your account is temporarily unavailable."))
			return
		}
	}
	viewer := ""
	if signedIn {
		viewer = user.ID
	}
	var member bool
	const columns = "SELECT " + ownedSpaceColumns + ", (owner_user_id = ? OR EXISTS (SELECT 1 FROM metatrash_memberships m WHERE m.space_id = metatrash_spaces.space_id AND m.user_id = ? AND m.status = 'active')) FROM metatrash_spaces WHERE "
	space, err := scanOwnedSpace(h.service.ownedDB.db.QueryRowContext(ctx, columns+"owner_user_id = (SELECT user_id FROM metatrash_users WHERE username = ?) AND slug = ? AND provisioning_state = 'ready'", viewer, viewer, owner, slug), &member)
	moved := false
	if err == sql.ErrNoRows {
		// The address the space had before a transfer: the docs pages carry
		// on from it, and website links go to the current address, but only
		// for someone who may see the space there.
		id, found, aliasErr := h.service.ownedDB.spaceByAlias(ctx, owner, slug)
		switch {
		case aliasErr != nil:
			err = aliasErr
		case found:
			space, err = scanOwnedSpace(h.service.ownedDB.db.QueryRowContext(ctx, columns+"space_id = ? AND provisioning_state = 'ready'", viewer, viewer, id), &member)
			moved = err == nil
		}
	}
	if err != nil && err != sql.ErrNoRows {
		sendError(w, problem(503, "unavailable", "Your space is temporarily unavailable."))
		return
	}
	if err == nil && signedIn && space.OwnerID != user.ID && !h.service.ownedDB.actsFor(ctx, user.ID, space.OwnerID) {
		// An extension may decide this owner's spaces (SpaceLevels): then
		// its level, lowered by a membership, decides instead.
		level, managed, levelErr := h.service.ownedDB.levelOf(ctx, h.service.ownedDB.db, user.ID, space.OwnerID, space.ID)
		switch {
		case levelErr != nil && space.Visibility != spaceWeb:
			h.sendGateRefusal(w, r, user, levelErr, markdown || raw || export || download)
			return
		case levelErr != nil:
			member = false
		case managed:
			member = level != ""
		}
	} else if err == nil && !member && signedIn {
		member = h.service.ownedDB.actsFor(ctx, user.ID, space.OwnerID)
	}
	if err == nil && member && signedIn {
		// An extension may hold the space back (SpaceGate). Readable on the
		// web, it is shown as to anyone; otherwise the person is told why.
		if gateErr := h.service.ownedDB.gateFor(ctx, user.ID, space.OwnerID); gateErr != nil {
			member = false
			if space.Visibility != spaceWeb {
				h.sendGateRefusal(w, r, user, gateErr, markdown || raw || export || download)
				return
			}
		}
	}
	if err == sql.ErrNoRows || (!member && space.Visibility != spaceWeb) {
		// Signed out: always the sign-in page, so a private space's existence
		// is not revealed. The docs pages never ask anyone to sign in.
		if !signedIn && !docs && (markdown || raw && r.Header.Get("Sec-Fetch-Mode") != "navigate") {
			// A program asking for the file itself (web_fetch, configure)
			// gets a refusal rather than the sign-in page, which it would
			// otherwise keep as the file (0.61.0). A browser opening a
			// link (HTML, or ?raw in the address bar) still goes to sign in.
			sendError(w, problem(401, "unauthorized", "Sign in to read this space: it is not shared on the web."))
			return
		}
		if !signedIn && !docs {
			// The session cookie is SameSite=Strict, so a link from another
			// site or a PDF arrives without it even when this browser is
			// signed in. Reload once from this site, which sends it, before
			// sending the browser to sign in. The reload is same-origin, so
			// it cannot loop, and it keeps the link's #fragment.
			if cookieToken(r, h.sessionCookieName()) == "" && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(brandText(h.service.brandName(), reloadFromSitePage)))
				}
				return
			}
			h.redirectToLogin(w, r)
			return
		}
		if browsing(r, markdown || raw || export || download) {
			h.leaveMissingPage(w, r, "")
			return
		}
		sendError(w, missing())
		return
	}
	repo := h.service.ownedRepository(space.ID)
	if repo != nil {
		// Members change files through the site API (its own door); the
		// pages and files here only read, except for the owner's.
		level := "read_only"
		if signedIn && (space.OwnerID == user.ID || h.service.ownedDB.actsFor(ctx, user.ID, space.OwnerID)) {
			level = "read_write"
		}
		clearSpace(ctx, space.ID, level)
	}
	if repo == nil {
		if browsing(r, markdown || raw || export || download) {
			h.leaveMissingPage(w, r, "")
			return
		}
		sendError(w, missing())
		return
	}
	if moved && !docs {
		var current string
		if err := h.service.ownedDB.db.QueryRowContext(ctx, "SELECT username FROM metatrash_users WHERE user_id = ? AND username IS NOT NULL", space.OwnerID).Scan(&current); err != nil {
			sendError(w, problem(503, "unavailable", "Your space is temporarily unavailable."))
			return
		}
		target := h.ownedSpaceURL(current, space.Slug)
		if hasPath {
			target += (&url.URL{Path: path}).EscapedPath()
		}
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		// Permanent: the old address stays reserved for this space, and
		// search engines move a web-readable space's pages to the new one.
		// (Cache-Control: no-store, set above, still applies: the space can
		// move again, or come back to this address.)
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	if !hasPath {
		target := root
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
		return
	}
	if export && path != "" && (docs || !strings.HasSuffix(path, "/")) {
		sendError(w, missing())
		return
	}
	if export && path == "" {
		// A space readable on the web is still downloaded by members only.
		if docs || !member {
			sendError(w, missing())
			return
		}
		// serveExport knows only ?virtual=list.
		r.URL.RawQuery = ""
		h.serveExport(w, r, repo, owner+"/"+space.Slug, "")
		return
	}
	defaulted := path == ""
	if defaulted {
		path = "README.md"
	}
	folder, isFolder := strings.CutSuffix(path, "/")
	if !validPath(folder) || (raw || download) && isFolder {
		sendError(w, invalid("Invalid path."))
		return
	}
	if err := h.service.reserveOwnedOperation(space.ID, client, false); err != nil {
		sendError(w, err)
		return
	}
	_, files, err := repo.snapshot(ctx, "")
	if err != nil {
		sendError(w, err)
		return
	}
	if defaulted {
		path = repo.homePage(ctx, files)
	}
	title := space.Name
	if docs {
		title = brandText(h.service.brandName(), "Metatrash docs")
	}
	if isFolder {
		if export {
			if !hasFilesUnder(files, folder) {
				sendError(w, missing())
				return
			}
			r.URL.RawQuery = ""
			h.serveExport(w, r, repo, owner+"/"+space.Slug, folder)
			return
		}
		if browsing(r, markdown) && !hasFilesUnder(files, folder) {
			h.leaveMissingPage(w, r, spaceHomeFor(files, repo.homePage(ctx, files), path, root))
			return
		}
		serveFolder(w, r, repo, files, folder, title, h.publicOrigin, root, markdown)
		return
	}
	if folder, name := splitFolder(path); name == "llms.txt" && !raw {
		h.serveLLMS(w, r, repo, files, path, folder, title, root)
		return
	}
	file, exists := files[path]
	if !exists {
		if !raw && redirectToFolder(w, r, files, path, root) {
			return
		}
		if browsing(r, markdown || raw || download) {
			h.leaveMissingPage(w, r, spaceHomeFor(files, repo.homePage(ctx, files), path, root))
			return
		}
		sendError(w, missing())
		return
	}
	if download {
		if file.Virtual != nil {
			h.streamVirtual(w, r, repo, path, *file.Virtual, file.Virtual.Type, false)
			return
		}
		h.serveDownload(w, r, repo, path, file.Blob)
		return
	}
	if file.Record != nil && (raw || markdown) {
		readerID := ""
		if signedIn {
			readerID = user.ID
		}
		h.serveRecordPage(w, r, repo, path, *file.Record, readerID)
		return
	}
	if file.Virtual != nil {
		if raw || markdown {
			h.serveVirtual(w, r, repo, path, *file.Virtual, raw)
			return
		}
	} else if raw {
		h.serveRawFile(w, r, repo, path, file.Blob)
		return
	}
	// A virtual file's text, if any, is its ?format=md (serveVirtual).
	hasText := file.Virtual != nil || file.Record != nil
	if file.Virtual == nil && file.Record == nil {
		content, err := repo.blob(ctx, file.Blob)
		if err != nil {
			sendError(w, err)
			return
		}
		if markdown && serveSource(w, r, path, content) {
			return
		}
		if asked {
			sendError(w, problem(404, "not_found", "This file is not text, so it has no Markdown."))
			return
		}
		hasText = isMarkdownPath(path) || utf8.Valid(content)
	}
	// Docs pages are all indexable; a web-readable space only in its top folder.
	noIndex := !docs && (space.Visibility != spaceWeb || !indexable(path))
	build := h.frontendEntry("src/main.ts")
	if build == nil {
		sendError(w, problem(404, "not_found", "The site app is not in this build of Metatrash."))
		return
	}
	if !noIndex {
		w.Header().Del("X-Robots-Tag")
	}
	escaped := (&url.URL{Path: path}).EscapedPath()
	markdownAlternate(w, root+escaped)
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		return
	}
	page := appPage{Space: owner + "/" + space.Slug, File: path, Title: pathpkg.Base(path) + " — " + title, Address: root, NoIndex: noIndex}
	if hasText {
		page.Markdown = root + escaped + "?" + markdownQuery
	}
	h.writeAppPage(w, build, page)
}

// serveLLMS sends a folder's llms.txt (path): its own file if it has one,
// else the list of its Markdown pages. The caller has checked the visitor
// may read the space.
func (h *httpAdapter) serveLLMS(w http.ResponseWriter, r *http.Request, repo *repository, files map[string]record, path, folder, title, root string) {
	if file, ok := files[path]; ok {
		content, err := repo.blob(r.Context(), file.Blob)
		if err != nil {
			sendError(w, err)
			return
		}
		if !serveSource(w, r, path, content) {
			sendError(w, missing())
		}
		return
	}
	if folder != "" {
		found := false
		for p := range files {
			if strings.HasPrefix(p, folder+"/") {
				found = true
				break
			}
		}
		if !found {
			sendError(w, missing())
			return
		}
		title += ": " + folder + "/"
	}
	sendText(w, r, "text/plain; charset=utf-8", llmsText(title, h.publicOrigin+root, files, folder))
}

// rawImageTypes are the files ?raw serves, by extension: pictures only, so a
// space's HTML or scripts never run on this site.
var rawImageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".svg": "image/svg+xml",
}

// serveRawFile sends a picture, sound or video file of a space as itself
// (path?raw), so a document's pictures show and its clips play on its page
// as they do in Slate Viewer (clips 0.127.0, media.go). Other files answer
// 404 here. The caller has checked the visitor may read the space.
func (h *httpAdapter) serveRawFile(w http.ResponseWriter, r *http.Request, repo *repository, path, blob string) {
	kind, ok := rawImageTypes[strings.ToLower(pathpkg.Ext(path))]
	media, clip := rawMediaType(path)
	if !ok && !clip {
		sendError(w, missing())
		return
	}
	content, err := repo.blob(r.Context(), blob)
	if err != nil {
		sendError(w, err)
		return
	}
	if clip {
		serveMedia(w, r, media, blob, bytes.NewReader(content))
		return
	}
	// An SVG opened on its own runs nothing: no scripts, no other origin.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}

// serveDownload sends a file of a space as an attachment (path?download,
// 0.110.0), whatever it holds: the browser saves it and never shows it on
// this site. The caller has checked the visitor may read the space.
func (h *httpAdapter) serveDownload(w http.ResponseWriter, r *http.Request, repo *repository, path, blob string) {
	content, err := repo.blob(r.Context(), blob)
	if err != nil {
		sendError(w, err)
		return
	}
	downloadHeaders(w, pathpkg.Base(path), "application/octet-stream", int64(len(content)), false)
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}

// sendGateRefusal answers a space an extension holds back (SpaceGate, 0.95.25).
// A person opening it in the browser gets a page saying why, with the way to
// fix it (sign-in settings, or signing out to sign in another way); programs
// and file requests get the JSON error as before.
func (h *httpAdapter) sendGateRefusal(w http.ResponseWriter, r *http.Request, user userAccount, gateErr error, file bool) {
	var p *Error
	if file || !errors.As(gateErr, &p) || !wantsPage(r) {
		sendError(w, gateErr)
		return
	}
	title := "This space needs another sign-in"
	session := cookieToken(r, h.sessionCookieName())
	page := oauthPage{Mode: "notice", Title: title, Message: p.Message, Email: user.Email}
	if session != "" {
		page.LogoutCSRF = h.service.accounts.mac("logout:" + session)
	}
	h.renderOAuth(w, p.Status, page, "")
}

// wantsPage reports whether a request is a person's browser opening a page,
// as opposed to a program or a script fetching data.
func wantsPage(r *http.Request) bool {
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// browsing reports whether r is a person opening a page in the browser's
// address bar (0.108.1): a navigation that asks for neither the file's
// Markdown nor its bytes. Programs (web_fetch, configure, scripts) don't
// send Sec-Fetch-Mode: navigate, so they still get the 404 they can act on.
func browsing(r *http.Request, file bool) bool {
	return !file && r.Header.Get("Sec-Fetch-Mode") == "navigate"
}

// hasFilesUnder reports whether files holds anything in folder.
func hasFilesUnder(files map[string]record, folder string) bool {
	prefix := folder + "/"
	for path := range files {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// spaceHomeFor is where a missing page in a readable space sends the
// browser (0.108.1): the space's own top folder, which opens its home page,
// when that page is there and isn't the one that's missing; else "" (the
// site's place to start).
func spaceHomeFor(files map[string]record, home, path, root string) string {
	if _, ok := files[home]; !ok || home == path {
		return ""
	}
	return root
}

// leaveMissingPage answers a browser whose page isn't there (a deleted file,
// a space that went away or that this account can't open) with a page that
// says so and offers a way on (0.125.1; 0.108.1 redirected instead, which
// left people unsure what had happened, and the public space still sent
// the bare JSON 404 a program gets). home is the space's top folder when its
// home page is there and isn't the missing page, else "". The page is a 404,
// so the site app never remembers it as the place to come back to. Signed
// out, a private space still asks for sign-in first (the caller handles
// that), so this reveals nothing new.
func (h *httpAdapter) leaveMissingPage(w http.ResponseWriter, r *http.Request, home string) {
	email := ""
	if h.service.accounts != nil {
		if user, signedIn, err := h.service.accounts.currentUser(r.Context(), cookieToken(r, h.sessionCookieName())); err == nil && signedIn {
			email = user.Email
		}
	}
	page := oauthPage{
		Mode:    "missing",
		Title:   "This page isn't here",
		Message: "It may have been moved, renamed or deleted, or the link may be wrong.",
		HomeURL: home,
		Email:   email,
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	h.renderOAuth(w, http.StatusNotFound, page, "")
}

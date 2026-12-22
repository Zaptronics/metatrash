package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type httpAdapter struct {
	service      *Service
	schema       []byte
	proxies      []*net.IPNet
	mcp          http.Handler
	mcpAccount   http.Handler
	basePath     string
	publicOrigin string
	publicHost   string
	ingress      IngressLimits
	// oauth is nil unless accounts are enabled with oauth.enabled.
	oauth *oauthServer
	// github is nil unless accounts are enabled with github.enabled.
	github *githubServer
	// uploads are the open upload tickets (0.117.0, mcp_upload.go).
	uploads uploadTickets
}

func (s *Service) Handler(schema []byte, trustedProxies []string, publicURLs ...string) (http.Handler, error) {
	publicURL := "https://metatrash.com"
	if len(publicURLs) > 0 {
		publicURL = publicURLs[0]
	}
	return s.HandlerWithIngressLimits(schema, trustedProxies, publicURL, nil)
}

// IngressLimits bounds all HTTP requests in fixed one-minute windows.
// Both values must be positive; per-client admission cannot exceed the global limit.
type IngressLimits struct {
	GlobalPerMinute int
	ClientPerMinute int
}

// HandlerWithIngressLimits snapshots a trusted composition policy. Nil retains
// the standard limits. Request data and space configuration cannot change it.
func (s *Service) HandlerWithIngressLimits(schema []byte, trustedProxies []string, publicURL string, limits *IngressLimits) (http.Handler, error) {
	policy := IngressLimits{GlobalPerMinute: 2400, ClientPerMinute: 240}
	if limits != nil {
		policy = *limits
		if policy.GlobalPerMinute <= 0 || policy.ClientPerMinute <= 0 || policy.ClientPerMinute > policy.GlobalPerMinute {
			return nil, fmt.Errorf("ingress limits must be positive and client must not exceed global")
		}
	}
	h := &httpAdapter{service: s, schema: append([]byte(nil), schema...), ingress: policy}
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return nil, fmt.Errorf("public URL must be an HTTPS origin with an optional plain path prefix")
	}
	h.basePath = strings.TrimSuffix(u.Path, "/")
	for _, segment := range strings.Split(strings.TrimPrefix(h.basePath, "/"), "/") {
		if h.basePath == "" {
			break
		}
		if segment == "" || segment == "." || segment == ".." {
			return nil, fmt.Errorf("invalid public URL path prefix")
		}
		for _, c := range segment {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return nil, fmt.Errorf("public URL path supports letters, digits, hyphens and underscores")
			}
		}
	}
	h.publicHost = strings.ToLower(u.Host)
	h.publicOrigin = "https://" + h.publicHost
	if s.accounts != nil && s.accounts.config.Origin != h.publicOrigin {
		return nil, fmt.Errorf("account origin must match public URL origin (without path)")
	}
	for _, value := range trustedProxies {
		_, subnet, err := net.ParseCIDR(value)
		if err != nil {
			return nil, err
		}
		h.proxies = append(h.proxies, subnet)
	}
	if s.accounts != nil && s.accounts.oauth != nil {
		h.oauth = newOAuthServer(*s.accounts.oauth, h.publicOrigin+h.basePath)
		h.oauth.restore(s.restoredOAuth)
		s.restoredOAuth = nil
		s.oauthServer = h.oauth
	}
	if s.accounts != nil && s.accounts.github != nil {
		h.github = newGitHubServer(s.accounts.github)
	}
	h.mcp, err = h.mcpHandler(schema, false)
	if err != nil {
		return nil, err
	}
	if h.oauth != nil {
		h.mcpAccount, err = h.mcpHandler(schema, true)
		if err != nil {
			return nil, err
		}
	}
	s.configurationFrozen = true
	return h, nil
}

func (h *httpAdapter) trusted(ip net.IP) bool {
	for _, subnet := range h.proxies {
		if subnet.Contains(ip) {
			return true
		}
	}
	return false
}

func (h *httpAdapter) client(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if ip == nil {
		return "unknown"
	}
	if h.trusted(ip) {
		chain := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		for i := len(chain) - 1; i >= 0; i-- {
			next := net.ParseIP(strings.TrimSpace(chain[i]))
			if next == nil {
				break
			}
			ip = next
			if !h.trusted(ip) {
				break
			}
		}
	}
	return ip.String()
}

func sendJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if list, ok := value.(ListResult); ok && list.RetryAfterSeconds > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(list.RetryAfterSeconds))
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func sendError(w http.ResponseWriter, err error) {
	var p *Error
	if !errors.As(err, &p) {
		log.Printf("request failed: %v", err)
		p = problem(500, "internal_error", "Service operation failed.")
	}
	if p.RetryAfterSeconds > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(p.RetryAfterSeconds))
	}
	if p.Status == 401 {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	sendJSON(w, p.Status, struct {
		Error *Error `json:"error"`
	}{p})
}

// permissionsPolicy turns off the browser features no Metatrash page uses. A
// form's photo field is a file input, which this doesn't affect.
const permissionsPolicy = "camera=(), microphone=(), geolocation=(), usb=(), serial=(), hid=(), bluetooth=(), midi=(), magnetometer=(), gyroscope=(), accelerometer=(), display-capture=()"

func (h *httpAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	// Browser hardening on every answer (0.100.1): no page here uses the
	// camera, microphone, location or other device APIs, and another
	// site's window can't keep a handle on ours (popups we open, such as a
	// payment provider's, still work).
	w.Header().Set("Permissions-Policy", permissionsPolicy)
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
	// 0.122.0 (ZAP scan 2026-12-07): no other site may show our answers in a
	// frame (pages that say DENY or frame-ancestors 'none' keep that), and
	// browsers keep to HTTPS for a year. The site is always served over HTTPS
	// (publicOrigin); a browser ignores the header on plain HTTP.
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	// Every request starts with an empty clearance list; the doors to a
	// space add to it (clearance.go).
	r = r.WithContext(withClearance(r.Context()))
	client := h.client(r)
	// A separate ingress ceiling covers discovery, malformed routes, and authentication attempts.
	if err := h.service.rates.reserve(allowance{"ingress", h.ingress.GlobalPerMinute, 60}, allowance{"ingress:" + client, h.ingress.ClientPerMinute, 60}); err != nil {
		sendError(w, err)
		return
	}
	if len(r.RequestURI) > 4096 {
		sendError(w, invalid("Request URL too long."))
		return
	}
	// Credentials never belong in URLs (MCP authorization spec): refuse a key
	// query parameter on every route rather than risk it reaching logs or links.
	if credentialInQuery(r.URL.RawQuery) {
		sendError(w, invalid("Credentials belong in the Authorization header, never in the URL."))
		return
	}
	// A sign-in that came back from another site (Microsoft, Google) left
	// its session waiting (0.137.0): the first request from this site, which
	// carries the browser's Strict cookies, keeps the account signed in
	// before beside it.
	r = h.takeWaitingSession(w, r)
	// The public space at its own address (0.149.0, public_address.go).
	var answered bool
	if r, answered = h.publicAlias(w, r); answered {
		return
	}
	// Go resolves the public module directly from its canonical repository.
	if r.URL.Path == "/metatrash" && r.URL.RawQuery == "go-get=1" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, `<!doctype html><html><head><meta name="go-import" content="metatrash.com/metatrash git https://github.com/davezap/metatrash"></head></html>`)
		}
		return
	}
	if r.URL.Path == "/mcp" {
		h.serveMCP(w, r)
		return
	}
	if r.URL.Path == "/mcp/account" {
		h.serveMCPAccount(w, r)
		return
	}
	if h.serveExtensionRoute(w, r, "public", r.URL.Path, userAccount{}, "") || h.serveOAuth(w, r, client) || h.serveGitHub(w, r, client) || h.serveEmailInbound(w, r, client) || h.serveInstall(w, r) || h.serveAsset(w, r) || h.serveApp(w, r, client) || h.serveAccounts(w, r, client) || h.serveBrowser(w, r, client) || h.serveDocs(w, r, client) || h.serveOwnedBrowser(w, r, client) {
		return
	}
	if r.URL.Path == "/api/v1/spaces/public/recent" {
		h.serveRecent(w, r, client)
		return
	}
	// Health is for direct loopback checks, never requests forwarded by Apache.
	// Reject forwarding headers regardless of configured proxy trust.
	if r.URL.Path == "/healthz" {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() || len(r.Header.Values("X-Forwarded-For")) > 0 || len(r.Header.Values("Forwarded")) > 0 || len(r.Header.Values("X-Forwarded-Host")) > 0 {
			sendError(w, missing())
			return
		}
	}
	if r.URL.Path == "/healthz" || r.URL.Path == "/api/v1/tool-schema.json" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			sendError(w, problem(405, "invalid_request", "Use GET."))
			return
		}
		if r.URL.Path == "/healthz" {
			sendJSON(w, 200, map[string]string{"status": "ok"})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(h.schema)
		return
	}
	if r.URL.Path == "/api/v1/account" || strings.HasPrefix(r.URL.Path, "/api/v1/account/") {
		h.serveAccountREST(w, r, client)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/site/") {
		h.serveSiteAPI(w, r, client)
		return
	}
	if r.URL.Path == uploadPath {
		h.serveUpload(w, r, client)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/records/") {
		h.serveRecordRoute(w, r, client)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "spaces" {
		sendError(w, missing())
		return
	}
	space := parts[3]
	key := ""
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(auth) == 2 && strings.EqualFold(auth[0], "Bearer") {
		key = auth[1]
	}
	r = r.WithContext(withAuthor(r.Context(), keyAuthor(key)))
	h.serveRESTOperation(w, r, parts[4], "", func(write bool) (*repository, string, error) {
		if err := h.service.Access(space, key, client, write); err != nil {
			return nil, "", err
		}
		return h.service.repos[space], space, nil
	})
}

// serveRESTOperation maps one REST route to an operation, runs the
// transport's access check once (before quotas and Git) and dispatches to the
// repository that check admitted, under the canonical space name it returns.
// On the OAuth resource, metadataPath is set and an insufficient_scope denial
// carries an RFC 6750 challenge. The site API passes no metadataPath but marks
// its requests (siteRequest).
func (h *httpAdapter) serveRESTOperation(w http.ResponseWriter, r *http.Request, resource, metadataPath string, access func(write bool) (*repository, string, error)) {
	op, allow := "", "GET"
	// The OAuth resource and the site API may use what the account database keeps.
	accountResource := metadataPath != "" || siteRequest(r.Context())
	switch resource {
	case "file":
		allow = "GET, PUT, DELETE"
		if r.Method == "GET" {
			op = "read"
		} else if r.Method == "PUT" {
			op = "write"
		} else if r.Method == "DELETE" {
			op = "delete"
		}
	case "files":
		if r.Method == "GET" {
			op = "list"
		}
	case "history":
		if r.Method == "GET" {
			op = "history"
		}
	case "search":
		if r.Method == "GET" {
			op = "search"
		}
	case "links":
		// The files linking to a file or folder (0.116.0, links.go).
		if r.Method == "GET" {
			op = "links"
		}
	case "find", "tags":
		// The file finder and the Tags list (0.129.0, finder.go).
		if r.Method == "GET" {
			op = resource
		}
	case "graph":
		// The graph of notes and links (0.141.0, graph.go).
		if r.Method == "GET" {
			op = "graph"
		}
	case "data-sources":
		// Data sources (0.112.0, data_sources.go).
		if r.Method == "GET" {
			op = "list_data_sources"
		}
	case "schema":
		if r.Method == "GET" {
			op = "get_schema"
		}
	case "sql":
		// execute_sql (0.112.0), sent as JSON: a read, or a change to the
		// space's database.
		allow = "POST"
		if r.Method == "POST" {
			op = "execute_sql"
		}
	case "databases":
		// A space's databases; its owner adds and removes them (0.112.0).
		allow = "GET, POST"
		if r.Method == "GET" {
			op = "list_databases"
		} else if r.Method == "POST" {
			op = "manage_database"
		}
	case "table-lock":
		// A person locks or releases a database table against agents
		// (0.112.0).
		allow = "POST"
		if r.Method == "POST" {
			op = "table_lock"
		}
	case "edit":
		allow = "POST"
		if r.Method == "POST" {
			op = "edit"
		}
	case "export":
		if r.Method == "GET" {
			op = "export"
		}
	case "folder":
		// Deleting a whole folder (0.107.0, folder_delete.go).
		allow = "DELETE"
		if r.Method == "DELETE" {
			op = "deleteFolder"
		}
	case "move", "append":
		allow = "POST"
		if r.Method == "POST" {
			op = resource
		}
	case "notices":
		// Dashboard notices (0.99.0), kept with acknowledgements.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "GET, POST"
		if r.Method == "GET" || r.Method == "POST" {
			op = resource
		}
	case "acknowledgements", "submissions":
		// Kept in the account database, so only the OAuth resource offers them.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "GET, POST"
		if r.Method == "GET" || r.Method == "POST" {
			op = resource
		}
	case "export-note":
		// A note as Word, PDF or HTML (0.143.0, export_note.go). A POST
		// only to carry the text: it reads.
		allow = "POST"
		if r.Method == "POST" {
			op = "exportNote"
		}
	case "from-template":
		// A new file from a template (0.103.0, templates.go).
		allow = "POST"
		if r.Method == "POST" {
			op = "fromTemplate"
		}
	case "today":
		// Today's daily note, made when missing (0.130.0, daily.go).
		allow = "POST"
		if r.Method == "POST" {
			op = "today"
		}
	case "import":
		// An Obsidian vault from a zip (0.131.0, obsidian_import.go).
		allow = "POST"
		if r.Method == "POST" {
			op = "import"
		}
	case "vault-report":
		// What to look at in an imported vault (0.131.0, vault_report.go).
		if r.Method == "GET" {
			op = "vaultReport"
		}
	case "properties":
		// Declared and used note properties (0.132.0, properties.go).
		if r.Method == "GET" {
			op = "properties"
		}
	case "times":
		// When each file in a folder last changed (0.138.0, file_times.go).
		if r.Method == "GET" {
			op = "times"
		}
	case "query":
		// A dashboard card's query (0.99.0): a read, sent as JSON.
		allow = "POST"
		if r.Method == "POST" {
			op = resource
		}
	case "reviews":
		// Reviews of filed form copies (0.50.0), kept in the account database.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = resource
		}
	case "content":
		// Virtual files (0.60.0) exist only in owned spaces.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "GET, PUT"
		if r.Method == "GET" {
			op = "content"
		} else if r.Method == "PUT" {
			op = "upload"
		}
	case "activity":
		// Conversions, agent jobs and presence (0.95.9, activity.go), in
		// owned spaces.
		if !accountResource {
			sendError(w, missing())
			return
		}
		if r.Method == "GET" {
			op = "activity"
		}
	case "convert":
		// Convert a virtual file again with Docling (0.109.0,
		// docling_fresh.go), in owned spaces: POST starts, GET says how it goes.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "GET, POST"
		if r.Method == "POST" {
			op = "convert"
		} else if r.Method == "GET" {
			op = "convertStatus"
		}
	case "reconvert":
		// Write a converted page again from its original (0.134.0,
		// converted_pages.go), in owned spaces.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = "reconvert"
		}
	case "deleted", "usage":
		// Deleted files and the space's usage split (0.134.0,
		// space_history.go), in owned spaces.
		if !accountResource {
			sendError(w, missing())
			return
		}
		if r.Method == "GET" {
			op = resource
		}
	case "restore":
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = "restore"
		}
	case "wipe-history":
		// The owner wipes history before a date (0.134.0): the website only.
		if !siteRequest(r.Context()) {
			sendError(w, missing())
			return
		}
		allow = "GET, POST"
		if r.Method == "GET" || r.Method == "POST" {
			op = "wipeHistory"
		}
	case "publishing":
		// What sharing the space on the web shows (0.121.0,
		// public_access.go): the website, for the space's owner.
		if !siteRequest(r.Context()) {
			sendError(w, missing())
			return
		}
		allow = "GET, POST"
		if r.Method == "GET" || r.Method == "POST" {
			op = "publishing"
		}
	case "failed-runs":
		// Try failed folder action runs again, or dismiss them (0.153.0,
		// failed_runs.go): the website only.
		if !siteRequest(r.Context()) {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = "failedRuns"
		}
	case "rerun":
		// Run a folder action again on its files (0.101.0, rerun.go): the
		// website only.
		if !siteRequest(r.Context()) {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = resource
		}
	case "email":
		// A folder's email address (0.97.0), for the space's owner.
		if !accountResource {
			sendError(w, missing())
			return
		}
		if r.Method == "GET" {
			op = "email"
		}
	case "configure":
		// A virtual file's source and refresh (0.60.2).
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if r.Method == "POST" {
			op = "configure"
		}
	case "pull", "push", "pending":
		// GitHub folders exist only in owned spaces, so only the OAuth resource offers these.
		if !accountResource {
			sendError(w, missing())
			return
		}
		allow = "POST"
		if resource == "pending" {
			allow = "GET"
		}
		if r.Method == allow {
			op = resource
		}
	default:
		sendError(w, missing())
		return
	}
	if op == "" {
		w.Header().Set("Allow", allow)
		sendError(w, problem(405, "invalid_request", "Unsupported method."))
		return
	}
	// execute_sql needs write access only for a change, so its body is
	// read first.
	var sqlText, sqlDatabase string
	var page *sqlPage
	if op == "execute_sql" {
		if r.URL.RawQuery != "" {
			sendError(w, invalid("Unknown query parameter."))
			return
		}
		var in struct {
			SQL      string `json:"sql"`
			Database string `json:"database"`
			// Read refuses a change: a dashboard card's SQL only reads.
			Read bool `json:"read"`
			// Page asks for one page of a read, for a grid card (0.114.0).
			Page *sqlPage `json:"page"`
		}
		if err := readJSONBody(w, r, maxSQLText+1024, &in); err != nil {
			if err == errBadBody {
				err = invalid(`Send {"sql": "..."}: one SELECT over the space's data sources, or one change to its database (docs/data-sources.md).`)
			}
			sendError(w, err)
			return
		}
		sqlText, sqlDatabase, page = in.SQL, in.Database, in.Page
		if page != nil && !in.Read {
			sendError(w, invalid(`A page is for a read: send "read": true with it.`))
			return
		}
		if in.Read && sqlNeedsWrite(sqlText) {
			sendError(w, problem(400, "sql_error", "SQL: a dashboard card only reads; send one SELECT."))
			return
		}
	}
	write := op == "write" || op == "edit" || op == "append" || op == "move" || op == "delete" || op == "deleteFolder" || op == "pull" || op == "push" || op == "reviews" || op == "upload" || op == "configure" || op == "rerun" || op == "failedRuns" || op == "fromTemplate" || op == "today" || op == "import" || op == "convert" || op == "reconvert" || op == "restore" || op == "wipeHistory" && r.Method == "POST" || op == "table_lock" || op == "manage_database" || op == "execute_sql" && sqlNeedsWrite(sqlText) || op == "publishing" && r.Method == "POST"
	repo, space, err := access(write)
	if err != nil {
		var p *Error
		if metadataPath != "" && errors.As(err, &p) && p.Code == "insufficient_scope" {
			h.oauthChallenge(w, metadataPath, p)
			return
		}
		sendError(w, err)
		return
	}
	// A connected app's switches on the space (app_abilities.go).
	if err := needAbility(r.Context(), opAbility(op, r.URL.Query().Get("path"), sqlText, r.Method)); err != nil {
		sendError(w, err)
		return
	}
	if isOutsider(r.Context()) && (op == "history" || op == "deleted" || op == "usage" || op == "times" || r.URL.Query().Has("revision")) {
		// History is the members' unless the space opens it (public_access.go).
		p, err := h.service.publicSettings(r.Context(), repo)
		if err != nil {
			sendError(w, err)
			return
		}
		if !p.historyOpen() {
			sendError(w, historyRefused())
			return
		}
	}
	switch op {
	case "publishing":
		h.servePublishing(w, r, repo, space)
		return
	case "query":
		h.serveQuery(w, r, repo, space)
		return
	case "execute_sql":
		// Each client's SQL a minute (0.142.0), fewer for web visitors.
		perMinute := sqlPerMinute
		if isOutsider(r.Context()) {
			perMinute = sqlOutsiderPerMinute
		}
		if err := h.service.rates.take(allowance{"sql:" + h.client(r), perMinute, 60}); err != nil {
			sendError(w, err)
			return
		}
		if page != nil {
			h.serveSQLPage(w, r, repo, space, sqlText, page)
			return
		}
		h.serveSQL(w, r, repo, space, sqlDatabase, sqlText)
		return
	case "table_lock":
		h.serveTableLock(w, r, repo, space)
		return
	case "list_databases", "manage_database":
		h.serveDatabases(w, r, repo, space, op == "manage_database")
		return
	case "notices":
		h.serveNotices(w, r, repo, space)
		return
	case "acknowledgements":
		h.serveAcknowledgements(w, r, repo, space, access)
		return
	case "submissions":
		h.serveSubmissions(w, r, repo, space)
		return
	case "reviews":
		h.serveReviews(w, r, repo)
		return
	case "pull", "push":
		h.serveGitHubPost(w, r, op, repo, space)
		return
	case "pending":
		h.servePending(w, r, repo, space)
		return
	case "export":
		h.serveExport(w, r, repo, space, "")
		return
	case "content", "upload":
		h.serveContent(w, r, repo, space, op == "upload")
		return
	case "configure":
		h.serveConfigure(w, r, repo, space)
		return
	case "activity":
		h.serveActivity(w, r, repo, space)
		return
	case "email":
		h.serveEmailAddress(w, r, repo)
		return
	case "rerun":
		h.serveRerun(w, r, repo)
		return
	case "failedRuns":
		h.serveFailedRuns(w, r, repo)
		return
	case "convert", "convertStatus":
		h.serveConvert(w, r, repo)
		return
	case "reconvert":
		h.serveReconvert(w, r, repo)
		return
	case "deleted":
		h.serveDeleted(w, r, repo, space)
		return
	case "restore":
		h.serveRestore(w, r, repo, space)
		return
	case "usage":
		h.serveUsage(w, r, repo, space)
		return
	case "wipeHistory":
		h.serveWipeHistory(w, r, repo)
		return
	case "fromTemplate":
		h.serveFromTemplate(w, r, repo, space)
		return
	case "exportNote":
		h.serveExportNote(w, r, repo, space)
		return
	case "today":
		h.serveToday(w, r, repo, space)
		return
	case "import":
		h.serveImport(w, r, repo, space)
		return
	case "vaultReport":
		h.serveVaultReport(w, r, repo, space)
		return
	case "properties":
		h.serveProperties(w, r, repo, space)
		return
	case "times":
		h.serveTimes(w, r, repo, space)
		return
	}
	in, err := parseQuery(r.URL.RawQuery, op)
	if err != nil {
		sendError(w, err)
		return
	}
	if write {
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || kind != "application/json" {
			sendError(w, problem(415, "invalid_request", "Use application/json."))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, repo.limits.MaxRequestBytes)
		b, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				sendError(w, problem(413, "payload_too_large", "Request exceeds the byte limit."))
			} else {
				sendError(w, invalid("Could not read body."))
			}
			return
		}
		if err = parseBody(b, op, &in); err != nil {
			sendError(w, err)
			return
		}
	}
	h.service.liveFlush(r.Context(), repo, space, op, in)
	value, err := h.service.dispatchRepository(r.Context(), repo, space, op, in)
	if err != nil {
		sendError(w, err)
		return
	}
	if list, ok := value.(ListResult); ok && isOutsider(r.Context()) {
		// Tells the site app whether to offer History (public_access.go).
		if p, err := h.service.publicSettings(r.Context(), repo); err == nil && !p.historyOpen() {
			no := false
			list.History = &no
			value = list
		}
	}
	status := 200
	if result, ok := value.(WriteResult); ok && result.Created {
		status = 201
	}
	sendJSON(w, status, value)
}

// serveGitHubPost handles POST .../pull with {"folder": "site/"} and
// POST .../push with {"folder", "message", "ifInState"?}.
func (h *httpAdapter) serveGitHubPost(w http.ResponseWriter, r *http.Request, op string, repo *repository, space string) {
	allowLong(w, githubPushTimeout+time.Minute)
	if r.URL.RawQuery != "" {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		sendError(w, problem(415, "invalid_request", "Use application/json."))
		return
	}
	limit := int64(4096)
	if op == "push" {
		limit = 64 * 1024
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		sendError(w, problem(413, "payload_too_large", "Request exceeds the byte limit."))
		return
	}
	var body struct {
		Folder    string  `json:"folder"`
		Message   *string `json:"message"`
		IfInState *string `json:"ifInState"`
	}
	if !validUnicodeJSON(b) || noDuplicateKeys(b) != nil || strictJSON(b, &body) != nil || body.Folder == "" || (op == "pull" && (body.Message != nil || body.IfInState != nil)) || (op == "push" && body.Message == nil) {
		if op == "pull" {
			sendError(w, invalid(`Send {"folder": "<GitHub folder>"}.`))
		} else {
			sendError(w, invalid(`Send {"folder": "<GitHub folder>", "message": "<commit message>"}, optionally with "ifInState".`))
		}
		return
	}
	var value any
	if op == "pull" {
		value, err = h.service.pull(r.Context(), repo, space, body.Folder)
	} else {
		identity, ok := r.Context().Value(mcpIdentityKey{}).(mcpIdentity)
		if !ok || identity.oauth == nil {
			sendError(w, problem(401, "unauthorized", "Missing transport credentials."))
			return
		}
		var author pushAuthor
		if author, err = h.service.pushAuthorFor(r.Context(), *identity.oauth); err == nil {
			ifInState := ""
			if body.IfInState != nil {
				ifInState = *body.IfInState
			}
			value, err = h.service.push(r.Context(), repo, space, body.Folder, *body.Message, ifInState, author)
		}
	}
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, value)
}

// maxTransferTime bounds one request that moves a whole virtual file (up to
// 100 MB) or a space's export.
const maxTransferTime = 30 * time.Minute

// allowLong lets one request run past the server's read and write timeouts
// (cmd/metatrash: 15 and 45 seconds), for whole-file transfers and GitHub
// pulls and pushes. A writer that cannot (a test recorder) is left alone.
func allowLong(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(d)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

// serveExport handles GET .../export: the space at its head as a zip, for
// backups. It costs one read plus the export allowances, since one export
// reads every file: one client cannot use up a space's exports alone.
//
// folder, when not empty, sends only that folder (see exportZip), named after it (0.110.0).
func (h *httpAdapter) serveExport(w http.ResponseWriter, r *http.Request, repo *repository, space, folder string) {
	allowLong(w, maxTransferTime)
	// virtual=list leaves virtual files' content out (0.60.1): the zip then
	// holds their pointers, and the manifest lists them.
	listOnly := r.URL.RawQuery == "virtual=list"
	if r.URL.RawQuery != "" && !listOnly {
		sendError(w, invalid("Unknown query parameter."))
		return
	}
	if err := h.service.rates.reserve(allowance{"export:" + space, exportsPerSpace, exportWindow}, allowance{"export:" + space + ":" + h.client(r), exportsPerClient, exportWindow}); err != nil {
		sendError(w, err)
		return
	}
	var content exportContent
	timeout := 30 * time.Second
	if store, _ := h.service.spaceFiles(); store != nil && repo.owned && repo.id != "" && !listOnly {
		timeout = 30 * time.Minute
		content = func(ctx context.Context, v VirtualInfo) (io.ReadCloser, error) {
			body, _, err := h.service.openVirtual(ctx, repo, v)
			return body, err
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	// The zip is built in a temporary file beside the repository (on the
	// data volume), so binaries are not held in memory and a failure part way
	// is still an error response.
	tmp, err := os.CreateTemp(filepath.Dir(repo.path), ".export-*.zip")
	if err != nil {
		sendError(w, err)
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	state, err := repo.exportZip(ctx, space, tmp, content, folder)
	if err != nil {
		sendError(w, err)
		return
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+exportFileName(exportName(space, folder), state, time.Now())+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Metatrash-State", state)
	w.WriteHeader(200)
	_, _ = io.Copy(w, tmp)
}

// Exports per space, and per client of a space, in each ten minutes.
const exportsPerSpace, exportsPerClient, exportWindow = 60, 10, 600

// servePending handles GET .../pending?folder=site/.
func (h *httpAdapter) servePending(w http.ResponseWriter, r *http.Request, repo *repository, space string) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 1 || len(q["folder"]) != 1 || q.Get("folder") == "" {
		sendError(w, invalid("Use ?folder=<GitHub folder>."))
		return
	}
	value, err := h.service.pending(r.Context(), repo, space, q.Get("folder"))
	if err != nil {
		sendError(w, err)
		return
	}
	sendJSON(w, 200, value)
}

// credentialInQuery reports a key or access_token parameter, including
// percent-encoded names and semicolon-separated pairs.
func credentialInQuery(raw string) bool {
	for _, pair := range strings.FieldsFunc(raw, func(r rune) bool { return r == '&' || r == ';' }) {
		name, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "key" || name == "access_token" {
			return true
		}
	}
	return false
}

func parseQuery(raw, op string) (Input, error) {
	in := Input{Limit: 50}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return in, invalid("Invalid query.")
	}
	allowed := map[string]bool{}
	switch op {
	case "read":
		allowed["path"], allowed["revision"], allowed["startLine"], allowed["lineCount"], allowed["ifBlob"] = true, true, true, true, true
	case "search":
		for _, k := range []string{"query", "prefix", "regex", "ignoreCase", "context", "limit", "revision", "rank"} {
			allowed[k] = true
		}
	case "write", "delete", "deleteFolder":
		allowed["path"] = true
	case "links":
		allowed["path"], allowed["revision"], allowed["unlinked"] = true, true, true
	case "find":
		allowed["query"], allowed["path"], allowed["limit"], allowed["hidden"] = true, true, true, true
	case "tags":
		allowed["hidden"] = true
	case "graph":
		allowed["prefix"], allowed["hidden"] = true, true
	case "list_data_sources":
		allowed["prefix"] = true
	case "get_schema":
		allowed["source"] = true
	case "list":
		allowed["prefix"], allowed["limit"], allowed["cursor"], allowed["blobs"], allowed["after"], allowed["since"] = true, true, true, true, true, true
	case "history":
		allowed["id"], allowed["limit"], allowed["cursor"], allowed["offset"] = true, true, true, true
	}
	for k, values := range q {
		if !allowed[k] || len(values) != 1 {
			return in, invalid("Unknown or duplicate query parameter.")
		}
	}
	in.Path, in.Revision, in.Prefix, in.ID, in.Cursor, in.IfBlob = q.Get("path"), q.Get("revision"), q.Get("prefix"), q.Get("id"), q.Get("cursor"), q.Get("ifBlob")
	if _, ok := q["revision"]; ok && !hashPattern.MatchString(in.Revision) {
		return in, invalid("Invalid revision.")
	}
	if value, ok := q["after"]; ok {
		if !hashPattern.MatchString(value[0]) || q.Get("cursor") != "" {
			return in, invalid("after must be a state, without cursor.")
		}
		in.After = value[0]
	}
	if value, ok := q["since"]; ok {
		if !hashPattern.MatchString(value[0]) || q.Get("cursor") != "" {
			return in, invalid("since must be a state, without cursor.")
		}
		in.Since = value[0]
	}
	in.Query = q.Get("query")
	if value, ok := q["source"]; ok {
		in.Source = &value[0]
	}
	for name, target := range map[string]*bool{"regex": &in.Regex, "ignoreCase": &in.IgnoreCase, "rank": &in.Rank, "hidden": &in.Hidden, "unlinked": &in.Unlinked} {
		if value, ok := q[name]; ok {
			if value[0] != "true" && value[0] != "false" {
				return in, invalid(name + " must be true or false.")
			}
			*target = value[0] == "true"
		}
	}
	for name, target := range map[string]*int{"startLine": &in.StartLine, "lineCount": &in.LineCount, "context": &in.Context} {
		if value, ok := q[name]; ok {
			n, err := strconv.Atoi(value[0])
			if err != nil || n < 0 || (name != "context" && n < 1) {
				return in, invalid(name + " must be a whole number (startLine and lineCount at least 1).")
			}
			*target = n
		}
	}
	if value, ok := q["blobs"]; ok {
		if value[0] != "true" {
			return in, invalid("blobs must be true.")
		}
		in.Blobs = true
	}
	// offset starts history that many entries back (newest first), for
	// clients that page without keeping a cursor.
	if value, ok := q["offset"]; ok {
		n, err := strconv.Atoi(value[0])
		if err != nil || n < 0 || n > maxHistoryOffset || q.Get("cursor") != "" {
			return in, invalid(fmt.Sprintf("offset must be 0..%d, without cursor.", maxHistoryOffset))
		}
		in.Offset = n
	}
	if _, ok := q["limit"]; ok {
		in.Limit, err = strconv.Atoi(q.Get("limit"))
		top := 100
		switch op {
		case "search":
			top = maxSearchLimit
		case "find":
			top = findMaxLimit
		case "list":
			top = maxListLimit
		}
		if err != nil || in.Limit < 1 || in.Limit > top {
			return in, invalid(fmt.Sprintf("limit must be 1..%d.", top))
		}
	} else if in.Rank {
		in.Limit = 0 // rank counts files, with its own default
	} else if op == "find" {
		in.Limit = findDefaultLimit
	}
	return in, nil
}

func parseBody(b []byte, op string, in *Input) error {
	if !validUnicodeJSON(b) {
		return invalid("Body must contain valid UTF-8/Unicode.")
	}
	allowed := map[string]bool{"ifInState": true, "strict": true}
	// REST write, move and delete keep the whole-space check unless the body
	// says strict: false: sync clients up to mtsync 0.39.0 take a write's
	// newState as a state they agree with entirely.
	in.Strict = op != "edit"
	if op == "edit" {
		allowed["path"], allowed["edits"] = true, true
	} else if op == "append" {
		allowed = map[string]bool{"path": true, "text": true, "line": true, "ifBlob": true}
	} else if op == "write" {
		allowed["text"], allowed["createOnly"] = true, true
	} else if op == "move" {
		allowed["from"], allowed["to"], allowed["updateLinks"] = true, true, true
	}
	d := json.NewDecoder(bytes.NewReader(b))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return invalid("Expected a JSON object.")
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return invalid("Invalid JSON.")
		}
		key, ok := token.(string)
		if !ok || !allowed[key] || seen[key] {
			return invalid("Unknown or duplicate body field.")
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return invalid("Invalid or null body field.")
		}
	}
	if _, err := d.Token(); err != nil {
		return invalid("Invalid JSON.")
	}
	if op == "edit" {
		var body struct {
			Path      string `json:"path"`
			Edits     []Edit `json:"edits"`
			IfInState string `json:"ifInState"`
			Strict    bool   `json:"strict"`
		}
		if err := strictJSON(b, &body); err != nil {
			return invalid(`Send {"path", "edits": [{"oldText", "newText", "replaceAll"?}], "ifInState"?, "strict"?}.`)
		}
		in.Path, in.Edits, in.IfInState, in.Strict = body.Path, body.Edits, body.IfInState, body.Strict
		return nil
	}
	if op == "append" {
		var body struct {
			Path   string  `json:"path"`
			Text   *string `json:"text"`
			Line   int     `json:"line"`
			IfBlob string  `json:"ifBlob"`
		}
		if err := strictJSON(b, &body); err != nil {
			return invalid(`Send {"path", "text", "line"?, "ifBlob"?}.`)
		}
		in.Path, in.Text, in.Line, in.IfBlob, in.Strict = body.Path, body.Text, body.Line, body.IfBlob, false
		return nil
	}
	if err := strictJSON(b, in); err != nil {
		return invalid("Invalid body fields.")
	}
	return nil
}

// encoding/json replaces invalid surrogate escapes; reject them rather than changing stored text.
func validUnicodeJSON(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		i++
		if i >= len(b) {
			return false
		}
		if b[i] != 'u' {
			continue
		}
		if i+4 >= len(b) {
			return false
		}
		n, err := strconv.ParseUint(string(b[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if n >= 0xDC00 && n <= 0xDFFF {
			return false
		}
		if n >= 0xD800 && n <= 0xDBFF {
			if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(string(b[i+3:i+7]), 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}

package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The upload tool (0.117.0) lets an agent on /mcp/account put a file that
// is not text, such as a picture or a PDF, into a space as a virtual file.
// The write tool takes text only.
//
// A small file can come inside the call as base64 (content). For anything
// else the tool hands out a one-time upload ticket: a secret the agent
// sends, with the file, as the bearer credential of one PUT to
// /api/v1/uploads. The ticket is bound to the connection (grant), the
// space, the path and ifInState it was asked for; it lasts 15 minutes and
// works once. The PUT checks the connection's access to the space again,
// so a connection revoked or narrowed in the meantime can't use it. Only
// the ticket's SHA-256 is kept, in memory: a restart forgets every ticket.
const (
	uploadTicketLife     = 15 * time.Minute
	maxUploadTicketGrant = 20    // open tickets per connection
	maxUploadTickets     = 10000 // open tickets on the server
	uploadTicketPrefix   = "mtu_"
	uploadPath           = "/api/v1/uploads"
)

type uploadTicket struct {
	id        oauthIdentity
	space     string
	path      string
	ifInState string
	media     string
	expires   time.Time
}

// uploadTickets holds the open tickets by the hex SHA-256 of their secret.
// The zero value is ready to use.
type uploadTickets struct {
	mu      sync.Mutex
	tickets map[string]uploadTicket
}

func (u *uploadTickets) sweep(now time.Time) {
	for k, t := range u.tickets {
		if !now.Before(t.expires) {
			delete(u.tickets, k)
		}
	}
}

// issue stores t and returns its secret.
func (u *uploadTickets) issue(t uploadTicket, now time.Time) (string, error) {
	secret, err := randomHex(32)
	if err != nil {
		return "", err
	}
	secret = uploadTicketPrefix + secret
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.tickets == nil {
		u.tickets = map[string]uploadTicket{}
	}
	u.sweep(now)
	if len(u.tickets) >= maxUploadTickets {
		return "", problem(503, "unavailable", "Too many uploads are waiting; try again in a few minutes.")
	}
	open := 0
	for _, other := range u.tickets {
		if other.id.GrantID == t.id.GrantID {
			open++
		}
	}
	if open >= maxUploadTicketGrant {
		return "", problem(429, "rate_limited", fmt.Sprintf("This connection already has %d unused upload tickets; use them or wait until they expire (15 minutes).", maxUploadTicketGrant))
	}
	t.expires = now.Add(uploadTicketLife)
	u.tickets[ticketDigest(secret)] = t
	return secret, nil
}

// take removes and returns the ticket for secret, if it is open.
func (u *uploadTickets) take(secret string, now time.Time) (uploadTicket, bool) {
	if !strings.HasPrefix(secret, uploadTicketPrefix) || len(secret) != len(uploadTicketPrefix)+64 {
		return uploadTicket{}, false
	}
	digest := ticketDigest(secret)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sweep(now)
	for k, t := range u.tickets {
		if subtle.ConstantTimeCompare([]byte(k), []byte(digest)) == 1 {
			delete(u.tickets, k)
			return t, true
		}
	}
	return uploadTicket{}, false
}

func ticketDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// uploadAnswer is the upload tool's answer when it hands out a ticket.
type uploadAnswer struct {
	UploadURL string            `json:"uploadUrl"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt string            `json:"expiresAt"`
	MaxBytes  int64             `json:"maxBytes"`
	// Example is for curl (Linux, macOS, Git Bash; curl.exe on Windows);
	// ExamplePowerShell for Windows PowerShell, where curl means something else.
	Example           string `json:"example"`
	ExamplePowerShell string `json:"examplePowerShell"`
	Note              string `json:"note"`
}

// mcpUpload is the upload tool on /mcp/account:
// {space, path, ifInState, content?, type?}.
func (h *httpAdapter) mcpUpload(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	identity, ok := ctx.Value(mcpIdentityKey{}).(mcpIdentity)
	if !ok || identity.oauth == nil {
		return mcpFailure(problem(401, "unauthorized", "Missing transport credentials.")), nil
	}
	raw := req.Params.Arguments
	var args struct {
		Space     string  `json:"space"`
		Path      string  `json:"path"`
		IfInState string  `json:"ifInState"`
		Content   *string `json:"content"`
		Type      string  `json:"type"`
	}
	usage := invalid("upload takes space, path and ifInState, with content (base64) for a small file, and optionally type.")
	if !validUnicodeJSON(raw) || noDuplicateKeys(raw) != nil || strictJSON(raw, &args) != nil || args.Space == "" {
		return mcpFailure(usage), nil
	}
	if !validPath(args.Path) || isFolderFile(args.Path) {
		return mcpFailure(invalid("A valid path for an ordinary file is required.")), nil
	}
	if !hashPattern.MatchString(args.IfInState) {
		return mcpFailure(invalid("ifInState must be a commit hash from read/list.")), nil
	}
	if len(args.Type) > 100 || strings.ContainsAny(args.Type, "\r\n") {
		return mcpFailure(invalid("type is a media type such as image/png.")), nil
	}
	ctx = withAppGrant(ctx)
	repo, space, err := h.service.agentSpaceAccess(ctx, *identity.oauth, args.Space, identity.client, true)
	if err == nil {
		err = needAbility(ctx, abWriteFiles)
	}
	if err != nil {
		return mcpFailure(err), nil
	}
	if err := h.service.virtualUploadReady(repo, args.Path); err != nil {
		return mcpFailure(err), nil
	}
	if args.Content != nil {
		if int64(len(raw)) > repo.limits.MaxRequestBytes {
			return mcpFailure(problem(413, "payload_too_large", fmt.Sprintf("content is limited to the space's request size (%d KB of arguments); leave content out to get an upload address for a larger file.", repo.limits.MaxRequestBytes>>10))), nil
		}
		body, err := base64.StdEncoding.DecodeString(*args.Content)
		if err != nil {
			return mcpFailure(invalid("content must be standard base64.")), nil
		}
		return mcpValue(h.storeUpload(ctx, repo, space, args.Path, args.IfInState, args.Type, bytes.NewReader(body)))
	}
	if err := h.service.rates.reserve(allowance{"oauth:upload:" + identity.oauth.GrantID, 60, 600}); err != nil {
		return mcpFailure(err), nil
	}
	now := time.Now()
	secret, err := h.uploads.issue(uploadTicket{id: *identity.oauth, space: args.Space, path: args.Path, ifInState: args.IfInState, media: args.Type}, now)
	if err != nil {
		return mcpFailure(err), nil
	}
	target := h.publicOrigin + h.basePath + uploadPath
	answer := uploadAnswer{
		UploadURL:         target,
		Method:            http.MethodPut,
		Headers:           map[string]string{"Authorization": "Bearer " + secret},
		ExpiresAt:         now.Add(uploadTicketLife).UTC().Format(time.RFC3339),
		MaxBytes:          maxVirtualBytes,
		Example:           fmt.Sprintf("curl -sS -X PUT -H 'Authorization: Bearer %s' --data-binary @FILE '%s'", secret, target),
		ExamplePowerShell: fmt.Sprintf("Invoke-RestMethod -Method Put -Uri '%s' -Headers @{Authorization = 'Bearer %s'} -InFile 'FILE'", target, secret),
		Note: fmt.Sprintf("Run one example from a shell or code tool on a computer that has the file and can reach %s, with FILE replaced by its path; "+
			"the answer is the same as write's. The ticket works once, for %s in %s, until %s. "+
			"A cloud sandbox often can't reach %s: if the PUT can't connect, run it on the person's own computer, "+
			"or for a small file (up to about %d KB) call upload again with the file in content as base64 instead.",
			h.publicOrigin, args.Path, space, now.Add(uploadTicketLife).UTC().Format(time.RFC3339), h.publicOrigin, practicalInlineBytes(repo.limits.MaxRequestBytes)>>10),
	}
	return mcpValue(answer, nil)
}

// storeUpload spools body and stores it at path as a virtual file. The
// caller limits body's size.
func (h *httpAdapter) storeUpload(ctx context.Context, repo *repository, space, path, ifInState, media string, body io.Reader) (WriteResult, error) {
	spooled, err := spoolUpload(uploadDir(repo), body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return WriteResult{}, problem(413, "payload_too_large", "A virtual file holds at most 100 MB.")
		}
		return WriteResult{}, invalid("Could not read body.")
	}
	defer spooled.close()
	return h.service.putVirtualUpload(ctx, repo, space, path, ifInState, spooled, media)
}

// serveUpload handles PUT /api/v1/uploads: the file for an upload ticket,
// with the ticket as the bearer credential.
func (h *httpAdapter) serveUpload(w http.ResponseWriter, r *http.Request, client string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if h.service.ownedDB == nil || r.URL.Path != uploadPath {
		sendError(w, missing())
		return
	}
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", "PUT")
		sendError(w, problem(405, "invalid_request", "Use PUT."))
		return
	}
	if r.URL.RawQuery != "" {
		sendError(w, invalid("The upload address takes no query parameters."))
		return
	}
	// Tools send no Origin; a web page never needs this address.
	if len(r.Header.Values("Origin")) > 0 {
		sendError(w, problem(403, "forbidden", "Unrecognized origin."))
		return
	}
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(auth) != 2 || !strings.EqualFold(auth[0], "Bearer") {
		sendError(w, problem(401, "unauthorized", "Send the upload ticket as Authorization: Bearer <ticket>."))
		return
	}
	ticket, ok := h.uploads.take(auth[1], time.Now())
	if !ok {
		sendError(w, problem(401, "unauthorized", "This upload ticket is unknown, used or expired; call upload again for a new one."))
		return
	}
	// The connection must still exist and still reach the space.
	if !h.service.grantLive(r.Context(), ticket.id) {
		sendError(w, problem(401, "unauthorized", "The connection that asked for this upload no longer exists."))
		return
	}
	ctx := context.WithValue(withAppGrant(r.Context()), mcpIdentityKey{}, mcpIdentity{client: client, oauth: &ticket.id})
	authorCtx := ctx
	ctx = withAuthor(ctx, func() changeAuthor { return h.service.oauthAuthor(authorCtx, ticket.id, false) })
	repo, space, err := h.service.agentSpaceAccess(ctx, ticket.id, ticket.space, client, true)
	if err == nil {
		err = needAbility(ctx, abWriteFiles)
	}
	if err != nil {
		sendError(w, err)
		return
	}
	media := ticket.media
	if media == "" {
		media = r.Header.Get("Content-Type")
	}
	allowLong(w, maxTransferTime)
	ctx, cancel := context.WithTimeout(ctx, maxTransferTime)
	defer cancel()
	result, err := h.storeUpload(ctx, repo, space, ticket.path, ticket.ifInState, media, http.MaxBytesReader(w, r.Body, maxVirtualBytes))
	if err != nil {
		sendError(w, err)
		return
	}
	status := 200
	if result.Created {
		status = 201
	}
	sendJSON(w, status, result)
}

// grantLive reports whether the connection behind id still exists and has
// not expired.
func (s *Service) grantLive(ctx context.Context, id oauthIdentity) bool {
	if s.ownedDB == nil {
		return false
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var one int
	err := s.ownedDB.db.QueryRowContext(lookup, `SELECT 1 FROM metatrash_oauth_grants WHERE grant_id = ? AND user_id = ? AND expires_at > ?`, id.GrantID, id.UserID, time.Now().Unix()).Scan(&one)
	return err == nil
}

// practicalInlineCap bounds the size the upload answer suggests sending as
// base64 in content (0.119.2). The space's request limit allows far more, but
// an agent has to write every base64 character into its own tool call, so a
// few hundred KB is what works in practice.
const practicalInlineCap = 300 << 10

func practicalInlineBytes(maxRequest int64) int64 {
	if n := maxRequest * 3 / 4; n < practicalInlineCap {
		return n
	}
	return practicalInlineCap
}

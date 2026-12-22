package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Convert again (0.109.0): the website's Convert to Markdown asks for a
// fresh Docling conversion of one virtual file. Docling's Markdown is kept
// by content hash and converter, so the same PDF otherwise always gets its
// first result, and a file that failed rests for a day (or for good after
// three tries). A fresh conversion skips the stored Markdown and the rest,
// replaces the Markdown when it succeeds, and reports how it went:
//
//	POST .../convert?path=<file>   start (202): queued or converting
//	GET  .../convert?path=<file>   queued, converting, converted, failed or idle
//
// Each person may ask freshPerHour times an hour, so nobody ties up the
// converter; the queue's bound still applies.

const (
	freshPerHour  = 20
	freshKeptFor  = time.Hour
	freshKeptMost = 1000
)

// freshResult is how a fresh conversion ended.
type freshResult struct {
	state, why, reason string
	at                 time.Time
}

// ConvertStatus is the convert route's answer.
type ConvertStatus struct {
	Path string `json:"path"`
	// State is queued, converting, converted, failed or idle (nothing asked
	// for lately).
	State   string `json:"state"`
	Message string `json:"message"`
	// Reason is why it failed in a word, as in activity.
	Reason string `json:"reason,omitempty"`
	Since  string `json:"since,omitempty"`
}

// doclingReason sorts a conversion error for people (activity Reason).
func doclingReason(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	var soon doclingRetrySoon
	switch {
	case strings.Contains(msg, "not reachable"):
		return "unreachable"
	case errors.As(err, &soon):
		return "busy"
	case strings.Contains(msg, "took longer than"):
		return "timeout"
	case msg == "no text" || strings.Contains(msg, "no text"):
		return "no_text"
	case strings.Contains(msg, "stored copy is missing") || strings.Contains(msg, "missing from storage") || strings.Contains(msg, "could not be fetched") || strings.Contains(msg, "space-files bucket"):
		return "missing_content"
	case strings.Contains(msg, "too large") || strings.Contains(msg, "too big"):
		return "too_big"
	}
	return "error"
}

// freshFinished records a fresh conversion's end. Callers hold q.mu.
func (q *doclingQueue) freshFinished(key string, err error, now time.Time) {
	for k, r := range q.freshDone {
		if now.Sub(r.at) > freshKeptFor {
			delete(q.freshDone, k)
		}
	}
	if len(q.freshDone) >= freshKeptMost {
		q.freshDone = map[string]freshResult{}
	}
	if err == nil {
		q.freshDone[key] = freshResult{state: "converted", at: now}
		return
	}
	q.freshDone[key] = freshResult{state: "failed", why: err.Error(), reason: doclingReason(err), at: now}
}

// enqueueFresh queues a fresh conversion of v; false when the queue is full.
func (q *doclingQueue) enqueueFresh(r *repository, v VirtualInfo) bool {
	key := q.key(r, v)
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.freshDone, key)
	if q.pending[key] {
		// Queued or converting already: it runs fresh (or once more). Queued
		// in the background lane, a copy goes in the urgent one too.
		q.freshWant[key] = true
		if q.running[key].IsZero() && !q.urgentQueued[key] {
			select {
			case q.urgent <- doclingJob{r: r, info: v, key: key, urgent: true}:
				q.urgentQueued[key] = true
			default:
			}
		}
		return true
	}
	select {
	case q.urgent <- doclingJob{r: r, info: v, key: key, fresh: true, urgent: true}:
		q.urgentQueued[key] = true
		q.pending[key] = true
		q.queuedAt[key] = time.Now()
		return true
	default:
		return false
	}
}

// convertible says why v can't be converted, nil when it can.
func (q *doclingQueue) convertible(r *repository, path string, v VirtualInfo) *Error {
	format, ok := doclingFormats[v.Type]
	if version, _ := q.identity(); ok && format.picture && !doclingConverts(version, format.ext) {
		ok = false // pictures only with a converter that reads them
	}
	if !ok {
		return problem(415, "not_convertible", fmt.Sprintf("%s can't be converted to Markdown: Docling reads PDF, Word, PowerPoint and Excel files, and this is %s.", pathBase(path), typeWords(v.Type)))
	}
	version, ident := q.identity()
	if ident == "" {
		return problem(503, "docling_unreachable", "The converter isn't answering just now. Try again in a few minutes.")
	}
	if !doclingConverts(version, format.ext) {
		return problem(415, "not_convertible", fmt.Sprintf("This server's converter doesn't read %s files yet.", format.label))
	}
	if v.Size > q.settings.maxBytes {
		return problem(413, "too_big", fmt.Sprintf("%s is %s; the converter takes files up to %s.", pathBase(path), humanBytes(v.Size), humanBytes(q.settings.maxBytes)))
	}
	if !r.owned || !idPattern.MatchString(r.id) || !objectHashPattern.MatchString(v.SHA256) {
		return problem(415, "not_convertible", "This file can't be converted here.")
	}
	if !q.handles(r, v) {
		// A converter extension taking only some spaces (Converter.Spaces).
		return problem(415, "not_convertible", "Documents in this space aren't converted yet.")
	}
	return nil
}

func pathBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func typeWords(media string) string {
	switch {
	case strings.HasPrefix(media, "image/"):
		return "a picture"
	case strings.HasPrefix(media, "video/"):
		return "a video"
	case strings.HasPrefix(media, "audio/"):
		return "a sound file"
	case media == "application/zip":
		return "a zip file"
	case media == "":
		return "a file of unknown type"
	}
	return "a " + media + " file"
}

// status is a fresh conversion's state for v at path. Callers hold q.mu.
func (q *doclingQueue) status(key, path string, now time.Time) ConvertStatus {
	out := ConvertStatus{Path: path, State: "idle", Message: "Nothing is being converted."}
	switch {
	case !q.running[key].IsZero():
		out.State, out.Since, out.Message = "converting", stamp(q.running[key]), "Converting to Markdown with Docling."
	case q.pending[key]:
		out.State, out.Since, out.Message = "queued", stamp(q.queuedAt[key]), "Waiting for the converter."
	default:
		if r, ok := q.freshDone[key]; ok && now.Sub(r.at) <= freshKeptFor {
			out.State, out.Since, out.Reason = r.state, stamp(r.at), r.reason
			out.Message = "Converted."
			if r.state == "failed" {
				out.Message = "Docling couldn't convert it: " + r.why + "."
			}
		}
	}
	return out
}

// convertAgain starts a fresh conversion of the file at path for userID.
func (s *Service) convertAgain(ctx context.Context, r *repository, path, userID string, start bool) (ConvertStatus, error) {
	q := s.docling()
	if q == nil {
		return ConvertStatus{}, problem(503, "docling_unavailable", "This server doesn't run Docling, so files keep the text read from them when they were stored.")
	}
	if !validPath(path) {
		return ConvertStatus{}, invalid("path must be a file's path.")
	}
	_, files, err := r.snapshot(ctx, "")
	if err != nil {
		return ConvertStatus{}, err
	}
	f, ok := files[path]
	if !ok {
		return ConvertStatus{}, problem(404, "not_found", "File or revision not found.")
	}
	if f.Virtual == nil {
		return ConvertStatus{}, problem(415, "not_convertible", pathBase(path)+" is already text, so there is nothing to convert.")
	}
	v := *f.Virtual
	if refused := q.convertible(r, path, v); refused != nil {
		return ConvertStatus{}, refused
	}
	key := q.key(r, v)
	now := time.Now()
	if start {
		q.mu.Lock()
		recent := q.freshUse[userID][:0]
		for _, at := range q.freshUse[userID] {
			if now.Sub(at) < time.Hour {
				recent = append(recent, at)
			}
		}
		if len(recent) >= freshPerHour {
			q.freshUse[userID] = recent
			q.mu.Unlock()
			return ConvertStatus{}, problem(429, "rate_limited", fmt.Sprintf("You've asked for %d conversions in the last hour, the most allowed. Try again later.", freshPerHour))
		}
		if len(q.freshUse) > 10000 {
			q.freshUse = map[string][]time.Time{}
		}
		q.freshUse[userID] = append(recent, now)
		q.mu.Unlock()
		if !q.enqueueFresh(r, v) {
			return ConvertStatus{}, problem(503, "docling_busy", "The converter has a long queue just now. Try again in a few minutes.")
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.status(key, path, now), nil
}

// serveConvert is GET and POST .../convert?path=.
func (h *httpAdapter) serveConvert(w http.ResponseWriter, r *http.Request, repo *repository) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 1 || len(q["path"]) != 1 {
		sendError(w, invalid("Only ?path=<file> is accepted."))
		return
	}
	identity, _ := r.Context().Value(mcpIdentityKey{}).(mcpIdentity)
	author, ok := authorOf(r.Context())
	if identity.oauth == nil || identity.oauth.UserID == "" || !ok || author.Kind != "person" {
		sendError(w, problem(403, "forbidden", "Only a person signed in can ask for a file to be converted again, because it takes the converter's time."))
		return
	}
	start := r.Method == http.MethodPost
	value, err := h.service.convertAgain(r.Context(), repo, q.Get("path"), identity.oauth.UserID, start)
	if err != nil {
		sendError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	code := 200
	if start {
		code = 202
	}
	sendJSON(w, code, value)
}

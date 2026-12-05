package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 0.117.0: agents upload files that are not text with the upload tool,
// inline (base64) or through a one-time upload ticket.
func TestMCPUpload(t *testing.T) {
	w := newOAuthWorld(t)
	settings := testAgentSettings(t)
	objects := &memoryObjects{objects: map[string][]byte{}}
	settings.downloads = objects
	runner, err := newAgentRunner(w.s, settings, &memoryJobStore{jobs: map[string]agentJob{}})
	if err != nil {
		t.Fatal(err)
	}
	w.s.agents.Store(runner)
	t.Cleanup(func() { w.s.agents.Store(nil) })
	token := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	state := func() string {
		return w.tool(token, "list", map[string]any{"space": w.ownedName}, "")["state"].(string)
	}
	put := func(target, ticket string, body []byte, header map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", target, bytes.NewReader(body))
		r.RemoteAddr = "198.51.100.7:1"
		if ticket != "" {
			r.Header.Set("Authorization", "Bearer "+ticket)
		}
		for k, v := range header {
			r.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		w.h.ServeHTTP(res, r)
		return res
	}

	// Inline: a small picture in the call.
	got := w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "pics/inline.png", "ifInState": state(), "content": base64.StdEncoding.EncodeToString(testPNG)}, "")
	if file, _ := got["file"].(map[string]any); got["created"] != true || file == nil || file["virtual"] == nil {
		t.Fatalf("inline upload: %v", got)
	}
	if objects.puts == 0 {
		t.Fatal("inline upload stored nothing")
	}
	w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "pics/bad.png", "ifInState": state(), "content": "not base64!"}, "invalid_request")
	w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "pics/AGENTS.md", "ifInState": state(), "content": ""}, "invalid_request")
	w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "pics/x.png", "ifInState": "nope"}, "invalid_request")
	// The public space keeps no virtual files.
	w.tool(token, "upload", map[string]any{"space": "public", "path": "x.png", "ifInState": state()}, "forbidden")

	// A ticket: the answer says where to PUT the file.
	pdf := []byte("%PDF-1.4\n\x00binary PDF content")
	answer := w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/report.pdf", "ifInState": state()}, "")
	target, _ := answer["uploadUrl"].(string)
	headers, _ := answer["headers"].(map[string]any)
	ticket := strings.TrimPrefix(headers["Authorization"].(string), "Bearer ")
	if !strings.HasSuffix(target, "/api/v1/uploads") || answer["method"] != "PUT" || !strings.HasPrefix(ticket, uploadTicketPrefix) || !strings.Contains(answer["example"].(string), ticket) || !strings.Contains(answer["examplePowerShell"].(string), ticket) || !strings.Contains(answer["note"].(string), "content as base64") || strings.Contains(target, ticket) {
		t.Fatalf("ticket answer: %v", answer)
	}
	// Only the ticket's digest is kept.
	w.h.uploads.mu.Lock()
	for k := range w.h.uploads.tickets {
		if strings.Contains(k, ticket) || strings.Contains(ticket, k) {
			t.Error("ticket kept in clear")
		}
	}
	w.h.uploads.mu.Unlock()
	// Refused before the ticket is spent: a browser's Origin, a query,
	// GET, no or a wrong ticket.
	if res := put(target, ticket, pdf, map[string]string{"Origin": "https://evil.example"}); res.Code != 403 {
		t.Errorf("with Origin: %d", res.Code)
	}
	if res := put(target+"?path=x", ticket, pdf, nil); res.Code != 400 {
		t.Errorf("with query: %d", res.Code)
	}
	if res := put(target, "", pdf, nil); res.Code != 401 {
		t.Errorf("no ticket: %d", res.Code)
	}
	if res := put(target, uploadTicketPrefix+strings.Repeat("0", 64), pdf, nil); res.Code != 401 {
		t.Errorf("wrong ticket: %d", res.Code)
	}
	r := httptest.NewRequest("GET", target, nil)
	r.RemoteAddr = "198.51.100.7:1"
	res := httptest.NewRecorder()
	w.h.ServeHTTP(res, r)
	if res.Code != 405 {
		t.Errorf("GET: %d", res.Code)
	}
	res = put(target, ticket, pdf, map[string]string{"Content-Type": "application/octet-stream"})
	var stored WriteResult
	if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &stored) != nil || stored.File.Path != "docs/report.pdf" || stored.File.Virtual == nil || stored.File.Virtual.Type != "application/pdf" {
		t.Fatalf("ticket upload: %d %s", res.Code, res.Body)
	}
	// The change is the agent's.
	history := w.tool(token, "history", map[string]any{"space": w.ownedName, "id": stored.File.ID}, "")
	if b, _ := json.Marshal(history); !strings.Contains(string(b), `"agent"`) {
		t.Errorf("history: %s", b)
	}
	// A ticket works once.
	if res := put(target, ticket, pdf, nil); res.Code != 401 {
		t.Errorf("ticket reused: %d", res.Code)
	}

	// A stale ifInState fails at the PUT, and spends the ticket.
	old := state()
	w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/report.pdf", "ifInState": old, "content": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n\x00v2"))}, "")
	answer = w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/report.pdf", "ifInState": old}, "")
	ticket = strings.TrimPrefix(answer["headers"].(map[string]any)["Authorization"].(string), "Bearer ")
	if res := put(target, ticket, pdf, nil); res.Code != 409 {
		t.Errorf("stale ticket upload: %d %s", res.Code, res.Body)
	}

	// An expired ticket.
	answer = w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/late.pdf", "ifInState": state()}, "")
	ticket = strings.TrimPrefix(answer["headers"].(map[string]any)["Authorization"].(string), "Bearer ")
	w.h.uploads.mu.Lock()
	for k, tk := range w.h.uploads.tickets {
		tk.expires = time.Now().Add(-time.Second)
		w.h.uploads.tickets[k] = tk
	}
	w.h.uploads.mu.Unlock()
	if res := put(target, ticket, pdf, nil); res.Code != 401 {
		t.Errorf("expired ticket: %d", res.Code)
	}

	// A connection revoked after asking can't use its ticket.
	answer = w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/revoked.pdf", "ifInState": state()}, "")
	ticket = strings.TrimPrefix(answer["headers"].(map[string]any)["Authorization"].(string), "Bearer ")
	if _, err := w.db.db.ExecContext(context.Background(), "DELETE FROM metatrash_oauth_grants WHERE user_id = ?", w.owner.ID); err != nil {
		t.Fatal(err)
	}
	if res := put(target, ticket, pdf, nil); res.Code != 401 {
		t.Errorf("revoked connection: %d %s", res.Code, res.Body)
	}

	// Read-only connections get no ticket.
	readOnly := w.connect(w.owner, map[string]string{w.ownedID: "read_only"}, "")
	w.tool(readOnly, "upload", map[string]any{"space": w.ownedName, "path": "docs/ro.pdf", "ifInState": strings.Repeat("0", 40)}, "insufficient_scope")

	// Open tickets per connection are capped.
	token = w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	s := state()
	for i := 0; i < maxUploadTicketGrant; i++ {
		w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/many.pdf", "ifInState": s}, "")
	}
	w.tool(token, "upload", map[string]any{"space": w.ownedName, "path": "docs/many.pdf", "ifInState": s}, "rate_limited")
}

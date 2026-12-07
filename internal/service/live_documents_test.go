package service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Live editing (0.123.0): editors share one copy of a file, the service
// orders their changes, keeps them before it answers, commits them on the
// autosave timer with everyone named, and merges changes made outside.
func TestLiveDocumentsAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	if !w.db.liveReady(ctx) {
		t.Skip("deploy/account-live-documents.sql not applied to the test database")
	}
	writePrivateReadme(w)
	ownerSession := w.session(w.owner)
	csrf := w.s.accounts.mac("site-api:" + ownerSession.Value)
	member := w.user("member")
	memberSession := w.session(member)
	memberCSRF := w.s.accounts.mac("site-api:" + memberSession.Value)
	joined0 := time.Now().UnixMilli()
	if _, err := w.db.db.Exec("INSERT INTO metatrash_memberships (space_id, user_id, role, status, joined_at, updated_at, agent_permission) VALUES (?, ?, 'member', 'active', ?, ?, 'read_write')", w.ownedID, member.ID, joined0, joined0); err != nil {
		t.Fatal(err)
	}
	stranger := w.user("stranger")
	strangerSession := w.session(stranger)
	strangerCSRF := w.s.accounts.mac("site-api:" + strangerSession.Value)
	live := "/api/v1/site/spaces/" + w.ownedName + "/live?path=README.md"
	owned := "/api/v1/site/spaces/" + w.ownedName

	read := func() (string, string) {
		t.Helper()
		out := siteJSON(t, siteCall(w, "GET", owned+"/file?path=README.md", "", ownerSession, ""))
		return out["state"].(string), out["file"].(map[string]any)["text"].(string)
	}
	push := func(session string, version int64, changes string, want int) map[string]any {
		t.Helper()
		cookie, token := ownerSession, csrf
		if session == "member" {
			cookie, token = memberSession, memberCSRF
		}
		body := `{"clientID": "` + session + `", "version": ` + strconv.FormatInt(version, 10) + `, "changes": [` + changes + `]}`
		res := siteCall(w, "POST", live, body, cookie, token)
		if res.Code != want {
			t.Fatalf("push %s at %d: %d %s", changes, version, res.Code, res.Body)
		}
		return siteJSON(t, res)
	}
	pull := func(version int64, seen string) map[string]any {
		t.Helper()
		res := siteCall(w, "GET", live+"&client=owner&version="+strconv.FormatInt(version, 10)+"&seen="+seen, "", ownerSession, "")
		if res.Code != 200 {
			t.Fatalf("pull %d: %d %s", version, res.Code, res.Body)
		}
		return siteJSON(t, res)
	}
	doc := func() *liveDocument {
		w.s.live.mu.Lock()
		defer w.s.live.mu.Unlock()
		return w.s.live.docs[liveKey{w.ownedID, "README.md"}]
	}

	// Only signed-in people who may change the space, with the site's CSRF.
	if res := siteCall(w, "GET", live, "", nil, ""); res.Code != 401 {
		t.Fatalf("signed out: %d", res.Code)
	}
	if res := siteCall(w, "GET", live, "", strangerSession, ""); res.Code != 404 {
		t.Fatalf("stranger: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "POST", live, `{"commit": true}`, strangerSession, strangerCSRF); res.Code != 404 {
		t.Fatalf("stranger post: %d", res.Code)
	}
	if res := siteCall(w, "POST", live, `{"commit": true}`, ownerSession, ""); res.Code != 403 {
		t.Fatalf("no CSRF: %d", res.Code)
	}

	// Joining starts the document from the file.
	state0, text0 := read()
	joined := siteJSON(t, siteCall(w, "GET", live, "", ownerSession, ""))
	if joined["version"] != float64(0) || joined["text"] != text0 || joined["baseState"] != state0 || joined["pending"] != false {
		t.Fatalf("join: %v", joined)
	}
	end := len(newLiveDoc(text0))

	// Changes on the current version are taken, in order; ones on an old
	// version are refused until the editor catches up.
	push("owner", 0, `[`+strconv.Itoa(end)+`,[0,"","Owner was here."]]`, 200)
	res := siteCall(w, "POST", live, `{"clientID": "member", "version": 0, "changes": [[[0,"Hi "],`+strconv.Itoa(end)+`]]}`, memberSession, memberCSRF)
	if res.Code != 409 || !strings.Contains(res.Body.String(), "version_mismatch") {
		t.Fatalf("old version: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "POST", live, `{"clientID": "member", "version": 1, "changes": [[3]]}`, memberSession, memberCSRF); res.Code != 400 {
		t.Fatalf("change that doesn't fit: %d %s", res.Code, res.Body)
	}
	got := pull(0, "")
	ups := got["updates"].([]any)
	if len(ups) != 1 || ups[0].(map[string]any)["clientID"] != "owner" || got["pending"] != true {
		t.Fatalf("pull: %v", got)
	}
	push("member", 1, `[[0,"Hi "],`+strconv.Itoa(end+len("\nOwner was here."))+`]`, 200)
	want := "Hi " + text0 + "\nOwner was here."
	if d := doc(); d.doc.String() != want || d.version != 2 {
		t.Fatalf("live text: %q", d.doc.String())
	}
	// Not in the space yet.
	if _, text := read(); text != text0 {
		t.Fatalf("written before the timer: %q", text)
	}

	// A fetch waits for the next change.
	now := pull(2, "")
	done := make(chan map[string]any)
	go func() { done <- pull(2, now["seen"].(string)) }()
	time.Sleep(100 * time.Millisecond)
	push("member", 2, `[`+strconv.Itoa(len(newLiveDoc(want)))+`,[0,"!"]]`, 200)
	select {
	case got := <-done:
		if ups := got["updates"].([]any); len(ups) != 1 || ups[0].(map[string]any)["version"] != float64(3) {
			t.Fatalf("waited pull: %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting fetch was not woken")
	}
	want += "!"

	// Everything acknowledged is in the database: a fresh start of the
	// document (as after a restart) has the same text and version.
	d := doc()
	d.commitMu.Lock()
	d.mu.Lock()
	w.s.live.mu.Lock()
	delete(w.s.live.docs, d.key)
	w.s.live.mu.Unlock()
	d.closed = true
	close(d.done)
	d.mu.Unlock()
	d.commitMu.Unlock()
	again, err := w.s.liveOpen(ctx, d.repo, w.ownedID, w.ownedName, "README.md", false)
	if err != nil || again == nil || again.doc.String() != want || again.version != 3 || !again.pending || len(again.authors) != 2 {
		t.Fatalf("reloaded: %+v %v", again, err)
	}

	// The timer's commit writes it as the first to change it, with the
	// other as co-author.
	if err := w.s.commitLive(ctx, doc(), false); err != nil {
		t.Fatal(err)
	}
	state1, text1 := read()
	if text1 != want || doc().pending || doc().baseState != state1 {
		t.Fatalf("after commit: %q %+v", text1, doc())
	}
	id := siteJSON(t, siteCall(w, "GET", owned+"/file?path=README.md", "", ownerSession, ""))["file"].(map[string]any)["id"].(string)
	history := siteJSON(t, siteCall(w, "GET", owned+"/history?id="+id, "", ownerSession, ""))
	by := history["entries"].([]any)[0].(map[string]any)["by"].(map[string]any)
	if by["name"] != accountName(w.owner) || by["app"] != siteAppName || len(by["with"].([]any)) != 1 || by["with"].([]any)[0] != accountName(member) {
		t.Fatalf("history author: %v", by)
	}

	// An agent's change reaches the editors as a change from the service.
	token := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	w.tool(token, "edit", map[string]any{"space": w.ownedName, "path": "README.md", "edits": []map[string]any{{"oldText": "Owner was here.", "newText": "An agent was here too."}}, "ifInState": state1}, "")
	w.s.liveOutside(doc())
	want = strings.Replace(want, "Owner was here.", "An agent was here too.", 1)
	got = pull(3, "")
	if ups := got["updates"].([]any); len(ups) != 1 || ups[0].(map[string]any)["clientID"] != liveServerClient || doc().doc.String() != want || got["pending"] != false {
		t.Fatalf("agent's change: %v %q", got, doc().doc.String())
	}

	// An agent reading the file sees live changes: its read commits them.
	v := doc().version
	push("owner", v, `[[0,"# "],`+strconv.Itoa(len(newLiveDoc(want)))+`]`, 200)
	want = "# " + want
	agentRead := w.tool(token, "read", map[string]any{"space": w.ownedName, "path": "README.md"}, "")
	if text := agentRead["file"].(map[string]any)["text"]; text != want || doc().pending {
		t.Fatalf("agent read: %q", text)
	}

	// A clash with a change outside stops the commits until someone
	// chooses; "theirs" takes the file's text.
	v = doc().version
	push("owner", v, `[[1,"%"],`+strconv.Itoa(len(newLiveDoc(want))-1)+`]`, 200)
	stateNow, _ := read()
	outside := "!" + want[1:]
	if _, err := w.s.dispatchRepository(ctx, doc().repo, w.ownedID, "write", Input{Path: "README.md", Text: &outside, IfInState: stateNow}); err != nil {
		t.Fatal(err)
	}
	w.s.liveOutside(doc())
	if d := doc(); !d.conflict || !d.pending {
		t.Fatalf("clash: %+v", d)
	}
	if err := w.s.commitLive(ctx, doc(), false); err != nil {
		t.Fatal(err)
	}
	if _, text := read(); text != outside {
		t.Fatalf("the timer wrote over a clash: %q", text)
	}
	if res := siteCall(w, "POST", live, `{"resolve": "theirs"}`, ownerSession, csrf); res.Code != 200 {
		t.Fatalf("resolve theirs: %d %s", res.Code, res.Body)
	}
	if d := doc(); d.conflict || d.pending || d.doc.String() != outside {
		t.Fatalf("after theirs: %+v", d)
	}

	// Ctrl+S commits at once.
	v = doc().version
	push("member", v, `[`+strconv.Itoa(len(newLiveDoc(outside)))+`,[0,"","Saved now."]]`, 200)
	if res := siteCall(w, "POST", live, `{"commit": true}`, memberSession, memberCSRF); res.Code != 200 {
		t.Fatalf("commit: %d %s", res.Code, res.Body)
	}
	if _, text := read(); text != outside+"\nSaved now." {
		t.Fatalf("Ctrl+S: %q", text)
	}

	// Cursors show to the others.
	if res := siteCall(w, "POST", live, `{"clientID": "member", "cursor": {"version": `+strconv.FormatInt(doc().version, 10)+`, "anchor": 2, "head": 4}}`, memberSession, memberCSRF); res.Code != 200 {
		t.Fatalf("cursor: %d %s", res.Code, res.Body)
	}
	people := pull(doc().version, "")["people"].([]any)
	foundMember := false
	for _, p := range people {
		p := p.(map[string]any)
		foundMember = foundMember || p["clientID"] == "member" && p["name"] == accountName(member) && p["head"] == float64(4)
	}
	if !foundMember {
		t.Fatalf("people: %v", people)
	}
	if res := siteCall(w, "POST", live, `{"clientID": "member", "cursor": {"version": 0, "anchor": 0, "head": 0}}`, ownerSession, csrf); res.Code != 403 {
		t.Fatalf("someone else's editor: %d", res.Code)
	}

	// At most liveMaxClients editors at once.
	for i := 0; i < liveMaxClients; i++ {
		body := `{"clientID": "extra` + strconv.Itoa(i) + `", "cursor": {"version": 0, "anchor": 0, "head": 0}}`
		res := siteCall(w, "POST", live, body, ownerSession, csrf)
		if i < liveMaxClients-2 && res.Code != 200 || i >= liveMaxClients-2 && res.Code != 409 {
			t.Fatalf("editor %d: %d %s", i, res.Code, res.Body)
		}
	}

	// An editor too far behind starts again.
	if res := siteCall(w, "GET", live+"&client=owner&version=999", "", ownerSession, ""); res.Code != 410 {
		t.Fatalf("ahead of the document: %d", res.Code)
	}

	// A move outside ends the document and says where the file went.
	stateNow, _ = read()
	w.tool(token, "move", map[string]any{"space": w.ownedName, "from": "README.md", "to": "MOVED.md", "ifInState": stateNow}, "")
	w.s.liveOutside(doc())
	if doc() != nil {
		t.Fatal("document kept after a move")
	}
	got = pull(0, "")
	if got["closed"] != "idle" {
		t.Fatalf("after the move: %v", got)
	}
	var count int
	if err := w.db.db.QueryRow("SELECT COUNT(*) FROM metatrash_live_updates").Scan(&count); err != nil || count != 0 {
		t.Fatalf("changes left: %d %v", count, err)
	}
}

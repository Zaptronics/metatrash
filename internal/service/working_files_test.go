package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Working files (0.119.0): autosave and private drafts on the website. The
// rows are kept per person, committed as that person on the timer, and never
// written over a change someone else made meanwhile.
func TestWorkingFilesAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := context.Background()
	if !w.db.workingReady(ctx) {
		t.Skip("deploy/account-working-files.sql not applied to the test database")
	}
	writePrivateReadme(w)
	ownerSession := w.session(w.owner)
	csrf := w.s.accounts.mac("site-api:" + ownerSession.Value)
	stranger := w.user("stranger")
	strangerSession := w.session(stranger)
	strangerCSRF := w.s.accounts.mac("site-api:" + strangerSession.Value)
	owned := "/api/v1/site/spaces/" + w.ownedName
	key := workingKey{w.owner.ID, w.ownedName, "README.md"}

	read := func() (string, string) {
		t.Helper()
		out := siteJSON(t, siteCall(w, "GET", owned+"/file?path=README.md", "", ownerSession, ""))
		return out["state"].(string), out["file"].(map[string]any)["text"].(string)
	}
	put := func(text, mode, state string, fresh bool, wantCode int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"text": text, "mode": mode, "ifInState": state, "fresh": fresh})
		res := siteCall(w, "PUT", owned+"/working?path=README.md", string(body), ownerSession, csrf)
		if res.Code != wantCode {
			t.Fatalf("put %q: %d %s", text, res.Code, res.Body)
		}
		if wantCode != 200 {
			return nil
		}
		return siteJSON(t, res)
	}
	get := func() map[string]any {
		t.Helper()
		return siteJSON(t, siteCall(w, "GET", owned+"/working?path=README.md", "", ownerSession, ""))
	}
	list := func() []any {
		t.Helper()
		return siteJSON(t, siteCall(w, "GET", "/api/v1/site/working", "", ownerSession, ""))["files"].([]any)
	}

	// Signed out, and someone without access, are refused.
	if res := siteCall(w, "GET", "/api/v1/site/working", "", nil, ""); res.Code != 401 {
		t.Fatalf("signed-out list: %d", res.Code)
	}
	state0, text0 := read()
	body := `{"text": "x", "mode": "autosave", "ifInState": "` + state0 + `"}`
	if res := siteCall(w, "PUT", owned+"/working?path=README.md", body, strangerSession, strangerCSRF); res.Code != 404 {
		t.Fatalf("stranger put: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "PUT", owned+"/working?path=README.md", body, ownerSession, ""); res.Code != 403 {
		t.Fatalf("no CSRF: %d", res.Code)
	}
	if res := siteCall(w, "PUT", owned+"/working?path=README.md", `{"text": "x", "mode": "sometimes", "ifInState": "`+state0+`"}`, ownerSession, csrf); res.Code != 400 {
		t.Fatalf("bad mode: %d", res.Code)
	}
	if got := get(); got["pending"] != false {
		t.Fatalf("nothing kept yet: %v", got)
	}

	// Autosave: the text is kept at once, based on the state it was read at.
	if out := put("# Private space\n\nOne.\n", "autosave", state0, true, 200); out["pending"] != true || out["mode"] != "autosave" {
		t.Fatalf("first put: %v", out)
	}
	if got := get(); got["text"] != "# Private space\n\nOne.\n" || got["baseText"] != text0 || got["baseState"] != state0 {
		t.Fatalf("kept row: %v", got)
	}
	if files := list(); len(files) != 1 || files[0].(map[string]any)["path"] != "README.md" || files[0].(map[string]any)["unavailable"] != nil {
		t.Fatalf("list: %v", files)
	}
	// Not yet in the space.
	if _, text := read(); text != text0 {
		t.Fatalf("written before the timer: %q", text)
	}

	// The timer's commit writes it as the person, and the row goes clean.
	row, err := w.s.commitWorking(ctx, key, false)
	if err != nil {
		t.Fatal(err)
	}
	state1, text1 := read()
	if text1 != "# Private space\n\nOne.\n" || row.Pending || row.BaseState != state1 {
		t.Fatalf("after commit: %q %+v", text1, row)
	}
	id := siteJSON(t, siteCall(w, "GET", owned+"/file?path=README.md", "", ownerSession, ""))["file"].(map[string]any)["id"].(string)
	history := siteJSON(t, siteCall(w, "GET", owned+"/history?id="+id, "", ownerSession, ""))
	if by := history["entries"].([]any)[0].(map[string]any)["by"].(map[string]any); by["name"] != accountName(w.owner) || by["kind"] != "person" || by["app"] != siteAppName {
		t.Fatalf("history author: %v", by)
	}
	if files := list(); len(files) != 0 {
		t.Fatalf("clean row listed: %v", files)
	}

	// The editor hasn't heard of that commit yet and sends its old state:
	// the row carries on from its own commit, so this is no conflict.
	put("# Private space\n\nOne. Two.\n", "autosave", state0, false, 200)
	if row, err = w.s.commitWorking(ctx, key, false); err != nil || row.Pending || row.Conflict {
		t.Fatalf("second commit: %+v %v", row, err)
	}
	state2, text2 := read()
	if text2 != "# Private space\n\nOne. Two.\n" {
		t.Fatalf("second commit text: %q", text2)
	}

	// Someone else changes the file; autosave does not write over it.
	put("# Private space\n\nOne. Two. Three.\n", "autosave", state2, false, 200)
	token := w.connect(w.owner, map[string]string{w.ownedID: "read_write"}, "")
	w.tool(token, "write", map[string]any{"space": w.ownedName, "path": "README.md", "text": "# Theirs\n", "ifInState": state2}, "")
	if _, err := w.s.commitWorking(ctx, key, false); err == nil {
		t.Fatal("commit over someone else's change")
	}
	if _, text := read(); text != "# Theirs\n" {
		t.Fatalf("their change written over: %q", text)
	}
	got := get()
	if got["conflict"] != true || !strings.Contains(got["note"].(string), "changed since") || got["text"] != "# Private space\n\nOne. Two. Three.\n" {
		t.Fatalf("conflict row: %v", got)
	}
	// The timer leaves a stopped row alone; more typing keeps it stopped.
	put("# Private space\n\nOne. Two. Three. Four.\n", "autosave", state2, false, 200)
	if row, err := w.s.commitWorking(ctx, key, false); err != nil || !row.Conflict {
		t.Fatalf("timer on a stopped row: %+v %v", row, err)
	}
	// Ctrl+S on it is refused the same way, so the website compares.
	if res := siteCall(w, "POST", owned+"/working?path=README.md", `{"commit": true}`, ownerSession, csrf); res.Code != 409 {
		t.Fatalf("Ctrl+S over theirs: %d %s", res.Code, res.Body)
	}

	// The person reads the file again (Use Theirs, a merge): fresh starts the
	// row over from what they read.
	state3, _ := read()
	if out := put("# Theirs\n\nMine too.\n", "draft", state3, true, 200); out["conflict"] != nil || out["mode"] != "draft" {
		t.Fatalf("fresh put: %v", out)
	}
	// Drafts aren't committed by the timer ...
	if _, err := w.s.commitWorking(ctx, key, false); err != nil {
		t.Fatal(err)
	}
	if _, text := read(); text != "# Theirs\n" {
		t.Fatalf("draft committed by the timer: %q", text)
	}
	// ... but Ctrl+S (or Save) commits one.
	res := siteCall(w, "POST", owned+"/working?path=README.md", `{"commit": true}`, ownerSession, csrf)
	if res.Code != 200 {
		t.Fatalf("Ctrl+S: %d %s", res.Code, res.Body)
	}
	state4, text4 := read()
	if out := siteJSON(t, res); out["newState"] != state4 || text4 != "# Theirs\n\nMine too.\n" {
		t.Fatalf("Ctrl+S answer: %v %q", out, text4)
	}

	// A draft is the person's own: discarded from the list route.
	put("# Theirs\n\nDraft.\n", "draft", state4, false, 200)
	if files := list(); len(files) != 1 || files[0].(map[string]any)["mode"] != "draft" {
		t.Fatalf("draft listed: %v", files)
	}
	if res := siteCall(w, "DELETE", "/api/v1/site/working?space="+w.ownedName+"&path=README.md", "", ownerSession, csrf); res.Code != 204 {
		t.Fatalf("discard: %d %s", res.Code, res.Body)
	}
	if got := get(); got["pending"] != false {
		t.Fatalf("after discard: %v", got)
	}

	// Rows waiting for the timer are found again after a restart.
	put("# Theirs\n\nAfter restart.\n", "autosave", state4, true, 200)
	due, err := w.db.dueWorkingFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range due {
		found = found || d.workingKey == key
	}
	if !found {
		t.Fatalf("due rows: %+v", due)
	}
	// And the timer itself commits it.
	w.s.scheduleWorkingAfter(key, 0)
	for i := 0; ; i++ {
		if got := get(); got["pending"] == false {
			break
		}
		if i == 100 {
			t.Fatal("the timer did not commit")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, text := read(); text != "# Theirs\n\nAfter restart.\n" {
		t.Fatalf("timer commit: %q", text)
	}
	state4, _ = read()

	// Each person keeps at most workingMaxFiles unsaved files.
	for i := 0; i < workingMaxFiles; i++ {
		k := workingKey{w.owner.ID, w.ownedName, "filler/" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".md"}
		if err := w.db.insertWorking(ctx, workingFile{workingKey: k, Mode: "draft", Pending: true, CreatedAt: 1, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	other := `{"text": "x", "mode": "draft", "ifInState": "` + state4 + `"}`
	if res := siteCall(w, "PUT", owned+"/working?path=README.md", other, ownerSession, csrf); res.Code != 200 {
		t.Fatalf("an existing row still saves: %d %s", res.Code, res.Body)
	}
	w.tool(token, "write", map[string]any{"space": w.ownedName, "path": "other.md", "text": "# Other\n", "ifInState": state4}, "")
	state5, _ := read()
	if res := siteCall(w, "PUT", owned+"/working?path=other.md", `{"text": "x", "mode": "draft", "ifInState": "`+state5+`"}`, ownerSession, csrf); res.Code != 409 || !strings.Contains(res.Body.String(), "limit_reached") {
		t.Fatalf("over the limit: %d %s", res.Code, res.Body)
	}

	// The public space (a spaces.json space) keeps and commits working files
	// too (0.119.1: it was refused as read only).
	pub := "/api/v1/site/spaces/public"
	ps := siteJSON(t, siteCall(w, "GET", pub+"/file?path=AGENTS.md", "", strangerSession, ""))
	pstate, ptext := ps["state"].(string), ps["file"].(map[string]any)["text"].(string)
	pbody, _ := json.Marshal(map[string]any{"text": ptext + "\nautosaved in public\n", "mode": "draft", "ifInState": pstate})
	if res := siteCall(w, "PUT", pub+"/working?path=AGENTS.md", string(pbody), strangerSession, strangerCSRF); res.Code != 200 {
		t.Fatalf("public put: %d %s", res.Code, res.Body)
	}
	if res := siteCall(w, "POST", pub+"/working?path=AGENTS.md", `{"commit": true}`, strangerSession, strangerCSRF); res.Code != 200 {
		t.Fatalf("public commit: %d %s", res.Code, res.Body)
	}
	after := siteJSON(t, siteCall(w, "GET", pub+"/file?path=AGENTS.md", "", strangerSession, ""))
	if !strings.Contains(after["file"].(map[string]any)["text"].(string), "autosaved in public") {
		t.Fatal("public commit did not write the file")
	}
	if res := siteCall(w, "PUT", pub+"/working?path=AGENTS.md", string(pbody), nil, ""); res.Code != 401 {
		t.Fatalf("signed-out public put: %d", res.Code)
	}
}

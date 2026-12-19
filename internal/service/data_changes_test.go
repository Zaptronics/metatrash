package service

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func dataValues(t *testing.T, set map[string]any) ([]string, map[string]dataValue) {
	t.Helper()
	raw := map[string]json.RawMessage{}
	for k, v := range set {
		b, _ := json.Marshal(v)
		raw[k] = b
	}
	order, values, _, err := dataChanges(raw, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return order, values
}

// setNoteProperties writes front matter as Slate's setProperties does
// (Slate src/properties.js), so a change made by the service reads the
// same as one made in the editor.
func TestSetNoteProperties(t *testing.T) {
	cases := []struct {
		name, text string
		set        map[string]any
		remove     []string
		want       string
	}{
		{"replace keeps the rest", "---\ntitle: Tap\nstatus: open # left\ntags: [a, b]\n---\n# Body\n- [ ] task\n", map[string]any{"status": "done"}, nil, "---\ntitle: Tap\nstatus: done\ntags: [a, b]\n---\n# Body\n- [ ] task\n"},
		{"add at end in name order", "---\ntitle: Tap\n---\nBody\n", map[string]any{"due": "2026-12-24", "b": 2}, nil, "---\ntitle: Tap\nb: 2\ndue: 2026-12-24\n---\nBody\n"},
		{"no front matter", "Body\n", map[string]any{"done": true}, nil, "---\ndone: true\n---\nBody\n"},
		{"remove with nested lines", "---\na: 1\nlist:\n  - x\n  - y\nb: 2\n---\nBody", nil, []string{"list"}, "---\na: 1\nb: 2\n---\nBody"},
		{"remove last key drops front matter", "---\na: 1\n---\n\nBody\n", nil, []string{"a"}, "Body\n"},
		{"crlf kept", "---\r\na: 1\r\n---\r\nBody\r\n", map[string]any{"a": "two words"}, nil, "---\r\na: two words\r\n---\r\nBody\r\n"},
		{"quotes what YAML would misread", "---\n---\n", map[string]any{"x": "yes", "y": "a: b", "z": "- dash", "w": ""}, nil, "---\nw:\nx: \"yes\"\ny: \"a: b\"\nz: \"- dash\"\n---\n"},
		{"list with comma one per line", "", map[string]any{"who": []any{"Smith, J", "Lee"}}, nil, "---\nwho:\n  - Smith, J\n  - Lee\n---\n"},
		{"list inline", "x\n", map[string]any{"tags": []any{"a", "b c"}}, nil, "---\ntags: [a, b c]\n---\nx\n"},
		{"quoted key", "---\n\"my key\": 1\n---\n", map[string]any{"my key": 2}, nil, "---\nmy key: 2\n---\n"},
		{"bom kept", "\ufeff---\na: 1\n---\nB", map[string]any{"a": 3}, nil, "\ufeff---\na: 3\n---\nB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			order, values := dataValues(t, c.set)
			if got := setNoteProperties(c.text, order, values, c.remove); got != c.want {
				t.Fatalf("got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestDataChecks(t *testing.T) {
	for p, want := range map[string]bool{
		"Jobs/Fix tap.md": true, "a.MD": true, "AGENTS.md": false, "Jobs/AGENTS.md": false,
		"Jobs/x.base": false, ".mt.assets/a.md": false, "Jobs/.mt.json": false, "../a.md": false, "a.canvas": false,
	} {
		if dataNotePath(p) != want {
			t.Errorf("dataNotePath(%q) = %v", p, !want)
		}
	}
	if dataRefusal("---\nform: Leave\n---\n") == "" || dataRefusal("---\nform: Leave\nsubmittedAt: 2026-01-01\n---\n") == "" || dataRefusal("---\nproperties:\n  a: text\n---\n") == "" {
		t.Fatal("forms, filed copies and templates must be refused")
	}
	if dataRefusal("---\nstatus: open\n---\nBody") != "" || dataRefusal("plain") != "" {
		t.Fatal("plain notes are allowed")
	}
	if _, _, _, err := dataChanges(map[string]json.RawMessage{"a": []byte(`{"x":1}`)}, nil, true); err == nil {
		t.Fatal("objects are not values")
	}
	if _, _, _, err := dataChanges(map[string]json.RawMessage{"a\nb": []byte(`1`)}, nil, true); err == nil {
		t.Fatal("a name with a line break")
	}
	if _, _, _, err := dataChanges(map[string]json.RawMessage{"a": []byte(`1`)}, []string{"a"}, true); err == nil {
		t.Fatal("set and removed")
	}
	if lowerLevel("read_write", levelReadData) != levelReadData || lowerLevel(levelReadData, "read_only") != "read_only" || lowerLevel("", "read_write") != "" || lowerLevel("bogus", "read_write") != "" {
		t.Fatal("lowerLevel order")
	}
	if memberLevel("") != "read_only" || memberLevel(levelReadData) != levelReadData {
		t.Fatal("memberLevel")
	}
}

// A member with read_data changes notes' properties through the data route
// and nothing else; their apps only read.
func TestDataChangesAgainstDatabase(t *testing.T) {
	w := newOAuthWorld(t)
	ctx := t.Context()
	ownerSession, memberSession := w.session(w.member), w.session(w.owner)
	ownerCSRF := w.s.accounts.mac("site-api:" + ownerSession.Value)
	csrf := w.s.accounts.mac("site-api:" + memberSession.Value)
	joined := "/api/v1/site/spaces/" + w.joinName
	put := func(path, text string) {
		t.Helper()
		state := siteJSON(t, siteCall(w, "GET", joined+"/files", "", ownerSession, ""))["state"].(string)
		body, _ := json.Marshal(map[string]any{"text": text, "ifInState": state})
		if res := siteCall(w, "PUT", joined+"/file?path="+url.QueryEscape(path), string(body), ownerSession, ownerCSRF); res.Code != 200 && res.Code != 201 {
			t.Fatalf("seed %s: %d %s", path, res.Code, res.Body)
		}
	}
	read := func(path string) string {
		t.Helper()
		return siteJSON(t, siteCall(w, "GET", joined+"/file?path="+url.QueryEscape(path), "", ownerSession, ""))["file"].(map[string]any)["text"].(string)
	}
	data := func(session any, body string, want int) map[string]any {
		t.Helper()
		s, c := memberSession, csrf
		if session == "owner" {
			s, c = ownerSession, ownerCSRF
		}
		res := siteCall(w, "POST", joined+"/data", body, s, c)
		if res.Code != want {
			t.Fatalf("data %s: %d %s", body, res.Code, res.Body)
		}
		if want != 200 {
			return nil
		}
		return siteJSON(t, res)
	}
	setLevel := func(level string) {
		t.Helper()
		if _, err := w.db.db.ExecContext(ctx, "UPDATE metatrash_memberships SET agent_permission = ? WHERE space_id = ? AND user_id = ?", level, w.joinID, w.owner.ID); err != nil {
			t.Fatal(err)
		}
	}
	put("Jobs/Fix tap.md", "---\ntitle: Fix tap\nstatus: open\n---\n# Fix tap\nBody stays.\n")
	put("Jobs/Leave.md", "---\nform: Leave\n---\nName: [text name]\n")
	put("Jobs/Filed.md", "---\nform: Leave\nsubmittedAt: 2026-12-01\nstatus: waiting\n---\n")
	put("Jobs/Tpl.md", "---\nproperties:\n  owner: text read-only\n  status: choice open | done\n---\n")
	put("Jobs/.mt.json", `{"templates": ["Tpl.md"]}`+"\n")

	// Reading only: refused.
	setLevel("read_only")
	data(nil, `{"action":"properties","path":"Jobs/Fix tap.md","set":{"status":"done"}}`, 403)

	setLevel(levelReadData)
	session := siteJSON(t, siteCall(w, "GET", "/api/v1/site/session", "", memberSession, ""))
	found := false
	for _, sp := range session["spaces"].([]any) {
		if m := sp.(map[string]any); m["space"] == w.joinName {
			found = m["access"] == levelReadData
		}
	}
	if !found {
		t.Fatalf("session should say read_data: %v", session["spaces"])
	}
	out := data(nil, `{"action":"properties","path":"Jobs/Fix tap.md","set":{"status":"done","due":"2026-12-24"}}`, 200)
	if out["changed"] != true || read("Jobs/Fix tap.md") != "---\ntitle: Fix tap\nstatus: done\ndue: 2026-12-24\n---\n# Fix tap\nBody stays.\n" {
		t.Fatalf("changed: %v %q", out, read("Jobs/Fix tap.md"))
	}
	data(nil, `{"action":"properties","path":"Jobs/Fix tap.md","remove":["due"]}`, 200)
	if strings.Contains(read("Jobs/Fix tap.md"), "due") {
		t.Fatal("due not removed")
	}
	// Every other write route stays closed.
	state := siteJSON(t, siteCall(w, "GET", joined+"/files", "", memberSession, ""))["state"].(string)
	if res := siteCall(w, "PUT", joined+"/file?path=Jobs/Fix%20tap.md", `{"text":"gone\n","ifInState":"`+state+`"}`, memberSession, csrf); res.Code != 403 {
		t.Fatalf("PUT by read_data: %d", res.Code)
	}
	if res := siteCall(w, "DELETE", joined+"/file?path=Jobs/Fix%20tap.md&ifInState="+state, "", memberSession, csrf); res.Code != 403 {
		t.Fatalf("DELETE by read_data: %d", res.Code)
	}
	// Forms, filed copies, templates, reserved and read-only keys, non-notes.
	for _, body := range []string{
		`{"action":"properties","path":"Jobs/Leave.md","set":{"x":"1"}}`,
		`{"action":"properties","path":"Jobs/Filed.md","set":{"status":"approved"}}`,
		`{"action":"properties","path":"Jobs/Tpl.md","set":{"x":"1"}}`,
		`{"action":"properties","path":"Jobs/Fix tap.md","set":{"form":"Sneaky"}}`,
		`{"action":"properties","path":"Jobs/Fix tap.md","set":{"submittedAt":"2026-01-01"}}`,
		`{"action":"properties","path":"Jobs/Fix tap.md","set":{"owner":"me"}}`,
		`{"action":"create","folder":"Jobs/","name":"New","properties":{"form":"x"}}`,
	} {
		data(nil, body, 403)
	}
	for _, body := range []string{
		`{"action":"properties","path":"Jobs/.mt.json","set":{"x":"1"}}`,
		`{"action":"properties","path":"AGENTS.md","set":{"x":"1"}}`,
		`{"action":"properties","path":"Jobs/Fix tap.md","set":{"x":{"y":1}}}`,
		`{"action":"properties","path":"Jobs/Fix tap.md"}`,
		`{"action":"create","folder":"Jobs/","name":"../evil","properties":{}}`,
		`{"action":"create","folder":".mt.assets/","name":"x","properties":{}}`,
		`{"action":"rename","path":"Jobs/Fix tap.md"}`,
	} {
		data(nil, body, 400)
	}
	// A new note holds only its properties.
	out = data(nil, `{"action":"create","folder":"Jobs/","name":"Paint fence","properties":{"status":"open"}}`, 200)
	if out["path"] != "Jobs/Paint fence.md" || out["created"] != true || read("Jobs/Paint fence.md") != "---\nstatus: open\n---\n" {
		t.Fatalf("create: %v", out)
	}
	data(nil, `{"action":"create","folder":"Jobs/","name":"Paint fence","properties":{}}`, 409)

	// Editors use the route without the read_data limits.
	data("owner", `{"action":"properties","path":"Jobs/Filed.md","set":{"status":"approved"}}`, 200)

	// The member's apps only read.
	setLevel(levelReadData)
	spaces, err := w.db.accessibleSpaces(ctx, w.owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, sp := range spaces {
		if sp.ID == w.joinID && (sp.CanWrite || !sp.CanChangeData) {
			t.Fatalf("joined space: %+v", sp)
		}
	}
	if err := w.db.setMemberAgentPermission(ctx, w.member.ID, w.joinID, w.owner.ID, levelReadData); err != nil {
		t.Fatalf("owner sets read_data: %v", err)
	}
}

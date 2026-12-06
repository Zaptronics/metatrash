package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A reset makes the public space a copy of an owned space: files, folder
// settings without actions, virtual files' content and databases, with a
// history of one commit; visitors' changes go at the next reset.
func TestSpaceReset(t *testing.T) {
	w, _, objects, _ := webWorld(t)
	ctx := context.Background()
	s, src := w.s, w.repo
	pub := s.repos["public"]
	if pub == nil {
		t.Fatal("no public space")
	}
	if got := pub.filesID(); got != "c-public" {
		t.Fatalf("public filesID %q", got)
	}
	pubDo := func(op string, in Input, code string) any {
		t.Helper()
		head, err := pub.head(ctx)
		if err != nil {
			t.Fatal(err)
		}
		in.IfInState = head
		value, err := s.dispatchRepository(ctx, pub, "public", op, in)
		if code == "" && err != nil {
			t.Fatalf("%s %s: %v", op, in.Path, err)
		}
		if code != "" && (err == nil || err.(*Error).Code != code) {
			t.Fatalf("%s %s: want %s, got %v", op, in.Path, code, err)
		}
		return value
	}
	pubFiles := func() map[string]record {
		t.Helper()
		_, files, err := pub.snapshot(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	// The source: pages, a folder with an action, a picture and a Word file,
	// and a database table.
	w.write("about.md", "# Grandiose Bridges\n")
	w.write(".metatrash.json", `{"purpose":"Demo","home":"about.md","actions":[{"name":"desk","on":"inbox/*.md","do":"Answer it."}]}`)
	head, _ := src.head(ctx)
	pic, err := s.putVirtual(ctx, src, src.id, "Marketing/logo.png", head, testPNG, "image/png", "", "")
	if err != nil {
		t.Fatal(err)
	}
	head, _ = src.head(ctx)
	doc, err := s.putVirtual(ctx, src, src.id, "Company/policy.docx", head, testDocx(t), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	srcDB, err := s.databases.get(databaseKey(src), "main", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`CREATE TABLE orders (ref TEXT, qty INTEGER); INSERT INTO orders VALUES ('Q2001', 3)`); err != nil {
		t.Fatal(err)
	}

	// The public space before: a visitor's page and table.
	junk := "trashed\n"
	pubDo("write", Input{Path: "junk.md", Text: &junk}, "")
	pubDB, err := s.databases.get(databaseKey(pub), "main", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pubDB.Exec(`CREATE TABLE graffiti (x TEXT)`); err != nil {
		t.Fatal(err)
	}

	result, err := s.resetFrom(ctx, pub, src, "dave/hr", false)
	if err != nil {
		t.Fatal(err)
	}
	_, srcFiles, _ := src.snapshot(ctx, "")
	if result.Files != len(srcFiles) || result.Virtual != 2 || result.Copied < 3 || result.Databases != 1 {
		t.Fatalf("result %+v (source has %d files)", result, len(srcFiles))
	}
	files := pubFiles()
	if len(files) != len(srcFiles) {
		t.Errorf("public has %d files, source %d", len(files), len(srcFiles))
	}
	if _, ok := files["junk.md"]; ok {
		t.Error("the visitor's page survived")
	}
	for p, f := range srcFiles {
		if g, ok := files[p]; !ok || g.ID != f.ID {
			t.Errorf("%s missing or with another ID", p)
		}
	}
	// Settings keep everything but the actions.
	root := pubDo("read", Input{Path: ".metatrash.json"}, "").(ReadResult).File.Text
	var settings map[string]any
	if err := json.Unmarshal([]byte(root), &settings); err != nil || settings["actions"] != nil || settings["purpose"] != "Demo" || settings["home"] != "about.md" {
		t.Errorf("root settings %q", root)
	}
	// Virtual files read in the public space, from its own copy.
	for _, v := range []*VirtualInfo{pic.File.Virtual, doc.File.Virtual} {
		if _, ok := objects.objects["files/c-public/"+v.SHA256]; !ok {
			t.Errorf("%s not copied", v.SHA256[:12])
		}
	}
	if got := pubDo("read", Input{Path: "Company/policy.docx"}, "").(ReadResult); !strings.Contains(got.File.Text, "| Kind | Days |") {
		t.Errorf("docx read %+v", got)
	}
	if got := pubDo("read", Input{Path: "Marketing/logo.png", Images: true}, "").(ReadResult); got.image == nil {
		t.Errorf("picture read %+v", got)
	}
	// The public space's web addresses send the copies (0.120.0): ?raw for
	// a page's pictures, ?download, and the Word file's text as Markdown.
	h := &httpAdapter{service: s}
	web := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "https://metatrash.com"+target, nil)
		res := httptest.NewRecorder()
		if !h.serveBrowser(res, r, "192.0.2.13") {
			t.Fatalf("%s not served", target)
		}
		return res
	}
	if res := web("/spaces/public/Marketing/logo.png?raw"); res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || !bytes.Equal(res.Body.Bytes(), testPNG) || !strings.HasPrefix(res.Header().Get("Content-Disposition"), "inline") {
		t.Errorf("raw picture %d %v", res.Code, res.Header())
	}
	if res := web("/spaces/public/Company/policy.docx?download"); res.Code != 200 || !strings.HasPrefix(res.Header().Get("Content-Disposition"), "attachment") || res.Body.Len() == 0 {
		t.Errorf("download %d %v", res.Code, res.Header())
	}
	if res := web("/spaces/public/Company/policy.docx?format=md"); res.Code != 200 || !strings.Contains(res.Body.String(), "| Kind | Days |") {
		t.Errorf("docx markdown %d %q", res.Code, res.Body.String())
	}
	if res := web("/spaces/public/about.md?raw"); res.Code != 404 {
		t.Errorf("raw page %d", res.Code)
	}
	if res := web("/spaces/public/Marketing/?raw"); res.Code != 400 {
		t.Errorf("raw folder %d", res.Code)
	}
	if res := web("/spaces/public/about.md?raw&x=1"); res.Code != 400 {
		t.Errorf("unknown query %d", res.Code)
	}

	// Notices and forms show there as not done yet; acknowledging and
	// sending are refused with a reason (0.120.0).
	call := func(method, target, body string, serve func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		res := httptest.NewRecorder()
		serve(res, r)
		return res
	}
	notices := func(w http.ResponseWriter, r *http.Request) { h.serveNotices(w, r, pub, "public") }
	if res := call("GET", "/api/v1/site/spaces/public/notices?paths=about.md", "", notices); res.Code != 200 || !strings.Contains(res.Body.String(), `"kind":"notice"`) || strings.Contains(res.Body.String(), `"done":true`) {
		t.Errorf("public notices %d %s", res.Code, res.Body.String())
	}
	if res := call("POST", "/api/v1/site/spaces/public/notices", `{"path":"about.md","blob":"x"}`, notices); res.Code != 403 || !strings.Contains(res.Body.String(), "demo space") {
		t.Errorf("public acknowledge %d %s", res.Code, res.Body.String())
	}
	submissions := func(w http.ResponseWriter, r *http.Request) { h.serveSubmissions(w, r, pub, "public") }
	if res := call("POST", "/api/v1/site/spaces/public/submissions", `{"path":"about.md","answers":{}}`, submissions); res.Code != 403 || !strings.Contains(res.Body.String(), "demo space") {
		t.Errorf("public form send %d %s", res.Code, res.Body.String())
	}

	// One commit; the reset record says where from.
	out, err := git(ctx, pub.path, "", nil, "rev-list", "--count", "--all")
	if err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Errorf("history %q %v", out, err)
	}
	if last := s.lastReset(ctx, pub); last.IsZero() || time.Since(last) > time.Minute {
		t.Errorf("last reset %v", last)
	}
	// Databases: the source's table, not the visitor's.
	pubDB, err = s.databases.get(databaseKey(pub), "main", false)
	if err != nil || pubDB == nil {
		t.Fatalf("public database %v", err)
	}
	var qty int
	if err := pubDB.QueryRow(`SELECT qty FROM orders WHERE ref = 'Q2001'`).Scan(&qty); err != nil || qty != 3 {
		t.Errorf("orders %d %v", qty, err)
	}
	if err := pubDB.QueryRow(`SELECT COUNT(*) FROM graffiti`).Scan(&qty); err == nil {
		t.Error("the visitor's table survived")
	}

	// Visitors play: pages and the root settings can change; uploads stay
	// refused.
	note := "hello\n"
	pubDo("write", Input{Path: "Company/visitor.md", Text: &note}, "")
	changed := strings.Replace(root, "Demo", "Trashed", 1)
	pubDo("write", Input{Path: ".metatrash.json", Text: &changed}, "")
	pubDo("delete", Input{Path: "Marketing/logo.png"}, "")
	if err := s.virtualUploadReady(pub, "Marketing/new.png"); err == nil || err.(*Error).Code != "forbidden" {
		t.Errorf("upload in the public space: %v", err)
	}

	// The next reset puts it all back and copies nothing again.
	puts := objects.puts
	again, err := s.resetFrom(ctx, pub, src, "dave/hr", false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Copied != 0 || objects.puts != puts {
		t.Errorf("second reset copied %d objects", again.Copied)
	}
	files = pubFiles()
	if _, ok := files["Company/visitor.md"]; ok {
		t.Error("the visitor's page survived the second reset")
	}
	if _, ok := files["Marketing/logo.png"]; !ok {
		t.Error("the deleted picture is not back")
	}
	if got := pubDo("read", Input{Path: ".metatrash.json"}, "").(ReadResult).File.Text; got != root {
		t.Errorf("root settings not put back: %q", got)
	}

	// The sweep keeps what the space names and removes the rest.
	stray := "files/c-public/" + strings.Repeat("e", 64)
	objects.objects[stray] = []byte("left by nobody")
	swept, err := sweepSpace(ctx, pub, objects, time.Now())
	if err != nil || swept.Removed != 1 {
		t.Errorf("sweep %+v %v", swept, err)
	}
	if _, ok := objects.objects["files/c-public/"+pic.File.Virtual.SHA256]; !ok {
		t.Error("the sweep removed content the space names")
	}

	// With history (0.120.0): the source's commits, then the reset's.
	count := func(repo *repository) int {
		t.Helper()
		out, err := git(ctx, repo.path, "", nil, "rev-list", "--count", branch)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
		return n
	}
	srcHead, _ := src.head(ctx)
	if _, err := s.resetFrom(ctx, pub, src, "dave/hr", true); err != nil {
		t.Fatal(err)
	}
	if got, want := count(pub), count(src)+1; got != want || want < 4 {
		t.Errorf("history reset has %d commits, want %d", got, want)
	}
	if out, err := git(ctx, pub.path, "", nil, "rev-parse", branch+"^"); err != nil || strings.TrimSpace(string(out)) != srcHead {
		t.Errorf("reset commit's parent %q %v, want %s", out, err, srcHead)
	}
	if got := pubDo("read", Input{Path: ".metatrash.json"}, "").(ReadResult).File.Text; got != root {
		t.Errorf("history reset settings %q", got)
	}
	if res := web("/spaces/public/Marketing/logo.png?raw"); res.Code != 200 {
		t.Errorf("picture after history reset %d", res.Code)
	}

	// A fresh history for the source: one commit, the same files and IDs,
	// the old repository kept.
	s.resets.dir = filepath.Join(t.TempDir(), "resets")
	wiped, err := s.wipeHistory(ctx, src, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	backup := wiped.Backup
	if count(src) != 1 || wiped.After != 1 || wiped.Before < 4 {
		t.Errorf("fresh history: %d commits, %+v", count(src), wiped)
	}
	_, freshFiles, err := src.snapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for p, f := range srcFiles {
		if g, ok := freshFiles[p]; !ok || g.ID != f.ID || g.Blob != f.Blob {
			t.Errorf("%s changed in the fresh history", p)
		}
	}
	// A file the wipe's one commit doesn't name has no history yet: an empty
	// answer, not "File or revision not found" (0.120.0).
	if hist, err := s.dispatchRepository(ctx, src, "owner/space", "history", Input{ID: freshFiles["about.md"].ID}); err != nil || len(hist.(HistoryResult).Entries) != 0 {
		t.Errorf("history after the wipe: %+v %v", hist, err)
	}
	if _, err := s.dispatchRepository(ctx, src, "owner/space", "history", Input{ID: strings.Repeat("f", len(freshFiles["about.md"].ID))}); err == nil {
		t.Error("history of an unknown ID answered")
	}
	if out, err := git(ctx, backup, "", nil, "rev-parse", branch); err != nil || strings.TrimSpace(string(out)) != srcHead {
		t.Errorf("backup head %q %v", out, err)
	}
	if got := w.read("about.md"); got != "# Grandiose Bridges\n" {
		t.Errorf("about.md after fresh history %q", got)
	}
	w.write("about.md", "# Grandiose Bridges Ltd\n")
	if count(src) != 2 {
		t.Errorf("a write after the fresh history: %d commits", count(src))
	}

	// Only an owned space into a spaces.json space.
	if _, err := s.resetFrom(ctx, src, pub, "public", false); err == nil {
		t.Error("reset into an owned space")
	}
}

func TestSpaceResetSetting(t *testing.T) {
	for _, c := range []struct {
		reset SpaceReset
		ok    bool
	}{
		{SpaceReset{From: "dave-zap/grandiose-bridges", Every: "day 03:00", Timezone: "Pacific/Auckland"}, true},
		{SpaceReset{From: "dave-zap/grandiose-bridges", Every: "weekday 03:00"}, true},
		{SpaceReset{From: "grandiose-bridges", Every: "day 03:00"}, false},
		{SpaceReset{From: "dave-zap/Grandiose", Every: "day 03:00"}, false},
		{SpaceReset{From: "dave-zap/grandiose-bridges", Every: "nightly"}, false},
		{SpaceReset{From: "dave-zap/grandiose-bridges", Every: "day 03:00", Timezone: "Mars/Olympus"}, false},
	} {
		if err := c.reset.check(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.reset, err)
		}
	}

	// spaces.json takes it on a configured space.
	dir := t.TempDir()
	b, err := os.ReadFile("../../config/spaces.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	public := raw["spaces"].(map[string]any)["public"].(map[string]any)
	public["reset"] = map[string]any{"from": "dave-zap/grandiose-bridges", "every": "day 03:00", "timezone": "Pacific/Auckland"}
	b, _ = json.Marshal(raw)
	path := filepath.Join(dir, "spaces.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := loadConfig(path, "")
	if err != nil || c.Spaces["public"].Reset == nil || c.Spaces["public"].Reset.Every != "day 03:00" {
		t.Fatalf("config %+v %v", c.Spaces["public"], err)
	}
	public["reset"] = map[string]any{"from": "dave-zap/grandiose-bridges", "every": "nightly"}
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadConfig(path, ""); err == nil || !strings.Contains(err.Error(), "invalid reset: public") {
		t.Errorf("bad reset accepted: %v", err)
	}

	// The console's ask is a file in <data>/resets.
	if err := RequestSpaceReset(dir, "public"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resets", "public.now")); err != nil {
		t.Error(err)
	}
	if err := RequestSpaceReset(dir, "../x"); err == nil {
		t.Error("bad name accepted")
	}
}

func TestNextReset(t *testing.T) {
	nz, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Skip(err)
	}
	sched, _ := parseEvery("day 03:00")
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, nz)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	now := at("2026-12-06 10:00")
	// Never reset: the next 03:00.
	if got := nextReset(sched, nz, time.Time{}, now); !got.Equal(at("2026-12-07 03:00")) {
		t.Errorf("never: %v", got)
	}
	// Reset this morning: tomorrow.
	if got := nextReset(sched, nz, at("2026-12-06 03:00"), now); !got.Equal(at("2026-12-07 03:00")) {
		t.Errorf("this morning: %v", got)
	}
	// Down at 03:00 today: straight away (the missed time).
	if got := nextReset(sched, nz, at("2026-12-05 03:00"), now); !got.After(now.Add(-24*time.Hour)) || got.After(now) {
		t.Errorf("missed: %v", got)
	}
}
